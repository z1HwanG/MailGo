// Package store wraps PostgreSQL access using pgxpool.
package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

//go:embed migrations/001_init.sql
var initSQL string

//go:embed migrations/002_auth_dkim.sql
var authDKIMSQL string

//go:embed migrations/003_queue_state.sql
var queueStateSQL string

//go:embed migrations/004_queue_outcome.sql
var queueOutcomeSQL string

//go:embed migrations/005_message_cache_stats.sql
var messageCacheStatsSQL string

//go:embed migrations/006_mailbox_uidnext.sql
var mailboxUIDNextSQL string

//go:embed migrations/007_auth_audit_and_limits.sql
var authAuditLimitsSQL string

//go:embed migrations/008_outbound_bounces.sql
var outboundBouncesSQL string

// DB provides repositories for accounts, metadata, and the outbound queue.
type DB struct {
	Pool *pgxpool.Pool
}

// Connect opens a bounded connection pool suitable for a 2 GiB host.
func Connect(ctx context.Context, url string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	if cfg.MaxConns > 8 {
		cfg.MaxConns = 8
	} else if cfg.MaxConns < 2 {
		cfg.MaxConns = 4
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{Pool: pool}, nil
}

// Migrate applies embedded forward-only DDL.
func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.Pool.Exec(ctx, initSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, authDKIMSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, queueStateSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, queueOutcomeSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, messageCacheStatsSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, mailboxUIDNextSQL); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, authAuditLimitsSQL); err != nil {
		return err
	}
	_, err := d.Pool.Exec(ctx, outboundBouncesSQL)
	return err
}

// Close shuts down the connection pool.
func (d *DB) Close() { d.Pool.Close() }

// HashPassword hashes a password with Argon2id and a random 16-byte salt.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, 1, 64*1024, 2, 32)
	return "argon2id$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)
}

func verifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) == 3 && parts[0] == "argon2id" {
		salt, err1 := base64.RawStdEncoding.DecodeString(parts[1])
		want, err2 := base64.RawStdEncoding.DecodeString(parts[2])
		if err1 != nil || err2 != nil {
			return false
		}
		got := argon2.IDKey([]byte(pw), salt, 1, 64*1024, 2, 32)
		return subtle.ConstantTimeCompare(got, want) == 1
	}
	// Legacy sha256 hex fallback is intentionally omitted; reset legacy accounts.
	return false
}

// AddUser inserts a local mailbox account, failing when the email already exists.
func (d *DB) AddUser(ctx context.Context, email, password string, isAdmin bool) error {
	tag, err := d.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin) VALUES ($1,$2,$3)
		ON CONFLICT (email) DO NOTHING`, strings.ToLower(email), HashPassword(password), isAdmin)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("该邮箱用户已存在")
	}
	return nil
}

// CheckPassword verifies login credentials for an existing local user.
func (d *DB) CheckPassword(ctx context.Context, email, password string) bool {
	var hash string
	err := d.Pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email=$1 AND status='active'`, strings.ToLower(email)).Scan(&hash)
	return err == nil && verifyPassword(hash, password)
}

// IsLocalUser reports whether an email belongs to a local account.
func (d *DB) IsLocalUser(ctx context.Context, email string) (bool, error) {
	var one int
	err := d.Pool.QueryRow(ctx, `SELECT 1 FROM users WHERE email=$1`, strings.ToLower(email)).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// RecordMessage registers delivered metadata after the Maildir file is on disk.
func (d *DB) RecordMessage(ctx context.Context, owner, relpath, from string, to []string, size int64) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO messages (owner_email, relpath, sender, recipients, size_bytes)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (owner_email, relpath) DO NOTHING`,
		strings.ToLower(owner), relpath, from, to, size)
	return err
}

// DeliveryMessage describes one locally delivered Maildir file committed with an SMTP transaction.
type DeliveryMessage struct {
	Owner      string
	Folder     string
	RelPath    string
	Sender     string
	Recipients []string
	Flags      []string
	SizeBytes  int64
}

// DeliveryEnqueue describes an outbound queue row committed with local SMTP deliveries.
type DeliveryEnqueue struct {
	Sender     string
	Recipients []string
	SpoolPath  string
}

// CommitDelivery records all local messages and an optional outbound job atomically.
func (d *DB) CommitDelivery(ctx context.Context, messages []DeliveryMessage, outbound *DeliveryEnqueue) error {
	return d.commitDelivery(ctx, messages, outbound, "", 0)
}

// CommitDeliveryWithSendLimit atomically enforces the account's hourly send limit together
// with local/remote delivery and outbound enqueue. A non-positive limit disables enforcement.
func (d *DB) CommitDeliveryWithSendLimit(ctx context.Context, messages []DeliveryMessage, outbound *DeliveryEnqueue, account string, sendLimit int) error {
	return d.commitDelivery(ctx, messages, outbound, account, sendLimit)
}

func (d *DB) commitDelivery(ctx context.Context, messages []DeliveryMessage, outbound *DeliveryEnqueue, account string, sendLimit int) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := checkAndRecordSendTx(ctx, tx, account, sendLimit); err != nil {
		return err
	}
	for _, message := range messages {
		folder := message.Folder
		if folder == "" {
			folder = "INBOX"
		}
		recipients := message.Recipients
		if recipients == nil {
			recipients = []string{}
		}
		flags := message.Flags
		if flags == nil {
			flags = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO messages
			(owner_email, folder, relpath, sender, recipients, flags, size_bytes)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (owner_email, relpath) DO NOTHING`,
			strings.ToLower(message.Owner), folder, message.RelPath, message.Sender,
			recipients, flags, message.SizeBytes); err != nil {
			return err
		}
	}
	if outbound != nil {
		recipients := outbound.Recipients
		if recipients == nil {
			recipients = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO outbound_queue
			(sender, recipients, original_recipients, spool_path, outcome)
			VALUES ($1,$2,$2,$3,'pending')`,
			outbound.Sender, recipients, outbound.SpoolPath); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// UpdateMessageHeaderIndex stores parsed subject/sender metadata for search.
func (d *DB) UpdateMessageHeaderIndex(ctx context.Context, owner, relpath, sender, subject string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET sender=$3, subject=$4, header_cached_at=now() WHERE owner_email=$1 AND relpath=$2`,
		owner, relpath, sender, subject)
	return err
}

// InsertMessageIndex creates a complete message index row in one operation.
// The boolean reports whether a new row was inserted instead of an existing row being kept.
func (d *DB) InsertMessageIndex(ctx context.Context, owner, folder, relpath string, flags []string, size int64, sender, subject string) (bool, error) {
	if flags == nil {
		flags = []string{}
	}
	tag, err := d.Pool.Exec(ctx, `INSERT INTO messages
		(owner_email, folder, relpath, sender, subject, flags, size_bytes, header_cached_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (owner_email, relpath) DO NOTHING`,
		owner, folder, relpath, sender, subject, flags, size)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// HasMessageIndex reports whether a committed message index row exists for owner and relpath.
func (d *DB) HasMessageIndex(ctx context.Context, owner, relpath string) (bool, error) {
	var exists bool
	err := d.Pool.QueryRow(ctx, `SELECT EXISTS(
		SELECT 1 FROM messages WHERE lower(owner_email)=lower($1) AND relpath=$2
	)`, owner, relpath).Scan(&exists)
	return exists, err
}

// UpdateMessageIndex refreshes all rebuildable metadata for an existing Maildir message.
func (d *DB) UpdateMessageIndex(ctx context.Context, owner, folder, relpath string, flags []string, size int64, sender, subject string) error {
	if flags == nil {
		flags = []string{}
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE messages SET folder=$3, flags=$4, size_bytes=$5, sender=$6, subject=$7,
		summary='', has_attachment=false, summary_cached_at=NULL, header_cached_at=now()
		WHERE owner_email=$1 AND relpath=$2`, owner, relpath, folder, flags, size, sender, subject)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("message index %s not found", relpath)
	}
	return nil
}

// Enqueue stores an outbound message file reference for background delivery.
func (d *DB) Enqueue(ctx context.Context, sender string, recipients []string, spoolPath string) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO outbound_queue (sender, recipients, original_recipients, spool_path) VALUES ($1,$2,$2,$3)`, sender, recipients, spoolPath)
	return err
}

// QueueItem is one pending outbound job.
type QueueItem struct {
	ID                  int64
	Sender              string
	Recipients          []string
	SpoolPath           string
	Attempts            int
	LastError           string
	ClaimToken          string
	Outcome             string
	HadDelivery         bool
	HadPermanentFailure bool
}

// ClaimPending leases due jobs atomically. The claim token identifies the worker that owns
// each delivery, and the lease expires so jobs from a crashed worker become claimable again.
func (d *DB) ClaimPending(ctx context.Context, limit int) ([]QueueItem, error) {
	return d.ClaimPendingExcluding(ctx, limit, nil)
}

// ClaimPendingExcluding leases due jobs while skipping jobs whose recipient domains are
// currently saturated. Candidate rows are limited before locking so claiming stays
// index-driven instead of ranking the entire due queue.
func (d *DB) ClaimPendingExcluding(ctx context.Context, limit int, excludedDomains []string) ([]QueueItem, error) {
	if limit <= 0 {
		return nil, nil
	}
	if excludedDomains == nil {
		excludedDomains = []string{}
	}
	tokenBytes := make([]byte, 16)
	rand.Read(tokenBytes)
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	rows, err := d.Pool.Query(ctx, `WITH picked AS (
			SELECT id
			FROM outbound_queue
			WHERE NOT done AND next_attempt_at <= now()
				AND (claimed_until IS NULL OR claimed_until <= now())
				AND NOT EXISTS (
					SELECT 1 FROM unnest(recipients) AS recipient
					WHERE lower(split_part(recipient, '@', 2)) = ANY($3::text[])
				)
			ORDER BY next_attempt_at ASC, id ASC
			LIMIT $1
		), locked AS (
			SELECT q.id
			FROM outbound_queue AS q
			JOIN picked AS p ON p.id = q.id
			WHERE NOT q.done
				AND (q.claimed_until IS NULL OR q.claimed_until <= now())
			FOR UPDATE OF q SKIP LOCKED
		)
		UPDATE outbound_queue AS q
		SET next_attempt_at = now() + interval '15 minutes',
			claimed_until = now() + interval '15 minutes',
			claim_token = $2
		FROM locked AS l
		WHERE q.id = l.id
		RETURNING q.id, q.sender, q.recipients, q.spool_path, q.attempts, q.claim_token,
			q.last_error, q.outcome, q.had_delivery, q.had_permanent_failure`, limit, token, excludedDomains)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QueueItem
	for rows.Next() {
		var it QueueItem
		if err := rows.Scan(&it.ID, &it.Sender, &it.Recipients, &it.SpoolPath, &it.Attempts,
			&it.ClaimToken, &it.LastError, &it.Outcome, &it.HadDelivery, &it.HadPermanentFailure); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// QueueResult is the durable outcome of one delivery attempt.
type QueueResult struct {
	Recipients          []string
	Attempts            int
	LastError           string
	Done                bool
	RetrySecs           int
	Outcome             string
	HadDelivery         bool
	HadPermanentFailure bool

	// Structured per-attempt failure details used for durable bounce generation.
	AttemptFailures      []RecipientFailure
	DeliveredRecipients  []string
	OriginalSubject      string
	OriginalMessageID    string
	AutoGenerated        bool
	LegacyFailureHistory bool
}

// UpdateQueueResult records a result only while the caller still owns the delivery claim.
// The queue result and any durable bounce snapshot are updated in one lease-protected transaction.
func (d *DB) UpdateQueueResult(ctx context.Context, id int64, claimToken string, result QueueResult) error {
	if result.Recipients == nil {
		result.Recipients = []string{}
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var sender string
	err = tx.QueryRow(ctx, `UPDATE outbound_queue SET recipients=$2, attempts=$3, last_error=$4, done=$5,
		outcome=$6, had_delivery=$7, had_permanent_failure=$8,
		next_attempt_at = CASE WHEN $5 THEN next_attempt_at ELSE now() + ($9::int * interval '1 second') END,
		claim_token='', claimed_until=NULL
		WHERE id=$1 AND claim_token=$10
		RETURNING sender`,
		id, result.Recipients, result.Attempts, result.LastError, result.Done,
		result.Outcome, result.HadDelivery, result.HadPermanentFailure,
		result.RetrySecs, claimToken).Scan(&sender)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("queue item %d claim lost", id)
	}
	if err != nil {
		return err
	}
	if err := updateBounceStateTx(ctx, tx, id, sender, result); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ExportCoreTables returns JSON rows for backup; reindexable messages table is intentionally excluded.
// All tables are read inside one repeatable-read, read-only transaction so the export is a
// consistent snapshot instead of three independent queries racing with live changes.
func (d *DB) ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error) {
	tx, err := d.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	out := make(map[string][]map[string]any)
	for _, table := range []string{"domains", "users", "settings", "mailboxes"} {
		rows, err := tx.Query(ctx, `SELECT * FROM `+pgx.Identifier{table}.Sanitize()+` ORDER BY 1`)
		if err != nil {
			return nil, err
		}
		descs := rows.FieldDescriptions()
		var list []map[string]any
		for rows.Next() {
			vals, err := rows.Values()
			if err != nil {
				rows.Close()
				return nil, err
			}
			m := make(map[string]any, len(descs))
			for i, fd := range descs {
				v := vals[i]
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				m[string(fd.Name)] = v
			}
			list = append(list, m)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		out[table] = list
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// DecodeExport decodes the JSON file produced by ExportCoreTables.
func DecodeExport(r io.Reader) (map[string][]map[string]any, error) {
	var m map[string][]map[string]any
	err := json.NewDecoder(r).Decode(&m)
	return m, err
}
