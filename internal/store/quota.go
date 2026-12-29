package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrQuotaExceeded identifies a Webmail local-delivery quota rejection.
var ErrQuotaExceeded = errors.New("mailbox quota exceeded")

// QuotaExceededError reports the mailbox and byte counts that rejected a send.
type QuotaExceededError struct {
	Recipient    string
	UsedBytes    int64
	PendingBytes int64
	MessageBytes int64
	QuotaBytes   int64
}

func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf(
		"mailbox quota exceeded for %s: %d bytes used, %d bytes pending, %d-byte message, quota %d bytes",
		e.Recipient, e.UsedBytes, e.PendingBytes, e.MessageBytes, e.QuotaBytes,
	)
}

func (e *QuotaExceededError) Unwrap() error {
	return ErrQuotaExceeded
}

// EnqueueWithQuota atomically verifies local-recipient capacity and enqueues a Webmail message.
// It counts one local Inbox copy per queue recipient.
// Pending queue files count against quota until the worker records local delivery.
func (d *DB) EnqueueWithQuota(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64) error {
	return d.enqueueWithQuota(ctx, sender, recipients, spoolPath, messageBytes, false, 0)
}

// EnqueueWithQuotaWithSentCopy also reserves the separate Sent copy when the sender is
// one of the deduplicated local recipients.
func (d *DB) EnqueueWithQuotaWithSentCopy(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64) error {
	return d.enqueueWithQuota(ctx, sender, recipients, spoolPath, messageBytes, true, 0)
}

// EnqueueWithQuotaWithSentCopyAndSendLimit atomically enforces the sender's hourly send
// limit in the same transaction as quota checks and the outbound queue insert.
func (d *DB) EnqueueWithQuotaWithSentCopyAndSendLimit(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64, sendLimit int) error {
	return d.enqueueWithQuota(ctx, sender, recipients, spoolPath, messageBytes, true, sendLimit)
}

func (d *DB) enqueueWithQuota(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64, accountSentCopy bool, sendLimit int) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := checkAndRecordSendTx(ctx, tx, sender, sendLimit); err != nil {
		return err
	}
	if err := enqueueWithQuotaTx(ctx, tx, sender, recipients, spoolPath, messageBytes, accountSentCopy); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func enqueueWithQuotaTx(ctx context.Context, tx pgx.Tx, sender string, recipients []string, spoolPath string, messageBytes int64, accountSentCopy bool) error {
	if messageBytes < 0 {
		return errors.New("message size must not be negative")
	}

	uniqueRecipients := make([]string, 0, len(recipients))
	seen := make(map[string]bool, len(recipients))
	for _, recipient := range recipients {
		recipient = strings.ToLower(strings.TrimSpace(recipient))
		if recipient == "" || seen[recipient] {
			continue
		}
		seen[recipient] = true
		uniqueRecipients = append(uniqueRecipients, recipient)
	}

	rows, err := tx.Query(ctx, `SELECT email, quota_bytes, used_bytes
		FROM users
		WHERE lower(email) = ANY($1::text[])
		ORDER BY lower(email)
		FOR UPDATE`, uniqueRecipients)
	if err != nil {
		return err
	}
	type quotaState struct {
		email      string
		quotaBytes int64
		usedBytes  int64
	}
	var localUsers []quotaState
	for rows.Next() {
		var state quotaState
		if err := rows.Scan(&state.email, &state.quotaBytes, &state.usedBytes); err != nil {
			rows.Close()
			return err
		}
		localUsers = append(localUsers, state)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	localEmails := make([]string, 0, len(localUsers))
	for _, state := range localUsers {
		if state.quotaBytes > 0 {
			localEmails = append(localEmails, strings.ToLower(state.email))
		}
	}
	pendingByRecipient, err := pendingQuotaBytes(ctx, tx, localEmails)
	if err != nil {
		return err
	}
	for _, state := range localUsers {
		recipient := strings.ToLower(state.email)
		pendingBytes := pendingByRecipient[recipient]
		incomingBytes := messageBytes
		if accountSentCopy &&
			recipient == strings.ToLower(strings.TrimSpace(sender)) &&
			seen[recipient] {
			if messageBytes > (1<<63-1)/2 {
				return errors.New("message size overflow")
			}
			incomingBytes += messageBytes
		}
		if !quotaAllows(state.usedBytes, pendingBytes, incomingBytes, state.quotaBytes) {
			return &QuotaExceededError{
				Recipient:    recipient,
				UsedBytes:    state.usedBytes,
				PendingBytes: pendingBytes,
				MessageBytes: incomingBytes,
				QuotaBytes:   state.quotaBytes,
			}
		}
	}

	_, err = tx.Exec(ctx, `INSERT INTO outbound_queue (sender, recipients, original_recipients, spool_path)
		VALUES ($1,$2,$2,$3)`, sender, uniqueRecipients, spoolPath)
	return err
}

func pendingQuotaBytes(ctx context.Context, tx pgx.Tx, recipients []string) (map[string]int64, error) {
	totals := make(map[string]int64, len(recipients))
	if len(recipients) == 0 {
		return totals, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT lower(btrim(queued.recipient)), q.spool_path
		FROM outbound_queue AS q
		CROSS JOIN LATERAL unnest(q.recipients) AS queued(recipient)
		WHERE NOT q.done
		  AND EXISTS (
		      SELECT 1
		      FROM unnest(q.recipients) AS pending(recipient)
		      WHERE lower(btrim(pending.recipient)) = ANY($1::text[])
		  )
		  AND lower(btrim(queued.recipient)) = ANY($1::text[])`, recipients)
	if err != nil {
		return nil, err
	}
	type pendingFile struct {
		recipient string
		path      string
	}
	var files []pendingFile
	for rows.Next() {
		var file pendingFile
		if err := rows.Scan(&file.recipient, &file.path); err != nil {
			rows.Close()
			return nil, err
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for _, file := range files {
		info, err := os.Stat(file.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("stat pending spool %s: %w", file.path, err)
		}
		totals[file.recipient] += info.Size()
	}
	return totals, nil
}

func quotaAllows(usedBytes, pendingBytes, messageBytes, quotaBytes int64) bool {
	// Existing rows with a non-positive quota have always been displayed without a limit.
	if quotaBytes <= 0 {
		return true
	}
	if usedBytes < 0 {
		usedBytes = 0
	}
	if pendingBytes < 0 {
		pendingBytes = 0
	}
	if messageBytes < 0 || usedBytes > quotaBytes {
		return false
	}
	remaining := quotaBytes - usedBytes
	if pendingBytes > remaining {
		return false
	}
	return messageBytes <= remaining-pendingBytes
}
