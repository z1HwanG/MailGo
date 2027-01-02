package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrSendRateLimited identifies a rejected send that exceeded the account's hourly limit.
var ErrSendRateLimited = errors.New("send rate limit exceeded")

// SendRateLimitError reports the account and configured hourly limit that rejected a send.
type SendRateLimitError struct {
	Account string
	Limit   int
}

func (e *SendRateLimitError) Error() string {
	return fmt.Sprintf("send rate limit exceeded for %s: limit %d per hour", e.Account, e.Limit)
}

func (e *SendRateLimitError) Unwrap() error {
	return ErrSendRateLimited
}

const (
	maxAuditEmailRunes = 320
	maxAuditIPRunes    = 64
)

// NormalizeLoginEmail trims, lowercases, and bounds an account identifier before it is used
// for audit rows or sliding-window throttle lookups. Bounding avoids oversized btree keys.
func NormalizeLoginEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	runes := []rune(email)
	if len(runes) > maxAuditEmailRunes {
		return string(runes[:maxAuditEmailRunes])
	}
	return email
}

func normalizeAuditIP(ip string) string {
	ip = strings.TrimSpace(ip)
	runes := []rune(ip)
	if len(runes) > maxAuditIPRunes {
		return string(runes[:maxAuditIPRunes])
	}
	return ip
}

// RecordLoginAttempt appends an authentication audit row (result is "failed" or "success").
func (d *DB) RecordLoginAttempt(ctx context.Context, ip, email, result string) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO login_attempts (ip, email, result) VALUES ($1,$2,$3)`,
		normalizeAuditIP(ip), NormalizeLoginEmail(email), result)
	return err
}

// RecentFailedLoginsByIP counts failed attempts from an IP within the sliding window.
func (d *DB) RecentFailedLoginsByIP(ctx context.Context, ip string, window time.Duration) (int, error) {
	ip = normalizeAuditIP(ip)
	if ip == "" {
		return 0, nil
	}
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts
		WHERE result='failed' AND ip=$1 AND created_at > now() - ($2 * interval '1 second')`,
		ip, window.Seconds()).Scan(&n)
	return n, err
}

// RecentFailedLoginsByAccount counts failed attempts for an account within the sliding window.
func (d *DB) RecentFailedLoginsByAccount(ctx context.Context, email string, window time.Duration) (int, error) {
	email = NormalizeLoginEmail(email)
	if email == "" {
		return 0, nil
	}
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts
		WHERE result='failed' AND email=$1 AND created_at > now() - ($2 * interval '1 second')`,
		email, window.Seconds()).Scan(&n)
	return n, err
}

// PruneAuthSecurityData removes expired authentication audit, send-limit, and Webmail
// session rows. The server maintenance loop runs it at startup and every 6 hours.
func (d *DB) PruneAuthSecurityData(ctx context.Context) error {
	if _, err := d.Pool.Exec(ctx, `DELETE FROM login_attempts WHERE created_at < now() - interval '30 days'`); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `DELETE FROM send_events WHERE created_at < now() - interval '7 days'`); err != nil {
		return err
	}
	if _, err := d.Pool.Exec(ctx, `DELETE FROM web_sessions ws
		WHERE ws.expires_at <= now()
		   OR ws.revoked_at IS NOT NULL
		   OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id = ws.user_id AND u.status='active')`); err != nil {
		return err
	}
	_, err := d.Pool.Exec(ctx, `UPDATE web_sessions ws SET selected_user_id=NULL
		WHERE ws.selected_user_id IS NOT NULL
		  AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = ws.selected_user_id AND u.status='active')`)
	return err
}

// checkAndRecordSendTx enforces the per-account hourly send limit inside an existing
// transaction. A transaction-scoped advisory lock serializes concurrent sends for the same
// account across protocols and instances. The send event is only durable when the caller's
// transaction commits, so failed deliveries or quota errors never consume quota.
func checkAndRecordSendTx(ctx context.Context, tx pgx.Tx, account string, limit int) error {
	if limit <= 0 {
		return nil
	}
	account = NormalizeLoginEmail(account)
	if account == "" {
		return errors.New("send rate limit requires an account")
	}
	var locked int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM (SELECT pg_advisory_xact_lock(hashtextextended($1, 0))) AS send_lock`, account).Scan(&locked); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM send_events
		WHERE account=$1 AND created_at > now() - interval '1 hour'`, account).Scan(&n); err != nil {
		return err
	}
	if n >= limit {
		return &SendRateLimitError{Account: account, Limit: limit}
	}
	_, err := tx.Exec(ctx, `INSERT INTO send_events (account) VALUES ($1)`, account)
	return err
}
