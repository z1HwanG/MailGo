package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	bootstrapAdminSettingKey       = "bootstrap_admin_initialized"
	bootstrapAdminLockKey    int64 = 741986302
)

// BootstrapAdminResult reports what EnsureBootstrapAdmin did during startup.
type BootstrapAdminResult string

const (
	BootstrapAdminCreated            BootstrapAdminResult = "created"
	BootstrapAdminAlreadyInitialized BootstrapAdminResult = "already-initialized"
	BootstrapAdminExistingUsers      BootstrapAdminResult = "existing-users"
	BootstrapAdminNotConfigured      BootstrapAdminResult = "not-configured"
)

// EnsureBootstrapAdmin initializes the bootstrap administrator at most once for a
// brand-new database with no users. Existing accounts (including disabled or
// demoted admins) are never modified, and a persistent settings marker prevents
// recreating a deleted bootstrap admin on later restarts.
func (d *DB) EnsureBootstrapAdmin(ctx context.Context, email, password string) (BootstrapAdminResult, error) {
	return bootstrapAdminOnce(ctx, d.Pool.Begin, email, password)
}

func bootstrapAdminOnce(ctx context.Context, begin func(context.Context) (pgx.Tx, error), email, password string) (BootstrapAdminResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	configured := email != "" && password != ""

	tx, err := begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, bootstrapAdminLockKey); err != nil {
		return "", err
	}
	var initialized bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM settings WHERE key=$1)`, bootstrapAdminSettingKey).Scan(&initialized); err != nil {
		return "", err
	}
	if initialized {
		return BootstrapAdminAlreadyInitialized, nil
	}

	if _, err := tx.Exec(ctx, `LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return "", err
	}
	var usersExist bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users)`).Scan(&usersExist); err != nil {
		return "", err
	}
	if usersExist {
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,'1') ON CONFLICT (key) DO NOTHING`, bootstrapAdminSettingKey); err != nil {
			return "", err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", err
		}
		return BootstrapAdminExistingUsers, nil
	}

	if !configured {
		// Do not mark an empty database as initialized when credentials are absent:
		// configuring the bootstrap variables later must still allow first-time setup.
		return BootstrapAdminNotConfigured, nil
	}

	if _, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin) VALUES ($1,$2,true)`, email, HashPassword(password)); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO mailboxes (owner_email, name, uidvalidity) VALUES ($1,'INBOX',$2) ON CONFLICT (owner_email, name) DO NOTHING`, email, newUIDValidity()); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,'1') ON CONFLICT (key) DO NOTHING`, bootstrapAdminSettingKey); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return BootstrapAdminCreated, nil
}

// DomainInfo summarizes a domain and how many accounts belong to it.
type DomainInfo struct {
	Name                string    `json:"name"`
	CreatedAt           time.Time `json:"created_at"`
	UserCount           int       `json:"user_count"`
	RegistrationEnabled bool      `json:"registration_enabled"`
	DKIMEnabled         bool      `json:"dkim_enabled"`
	DKIMSelector        string    `json:"dkim_selector"`
}

// ListDomains returns configured local domains with account counts.
func (d *DB) ListDomains(ctx context.Context) ([]DomainInfo, error) {
	rows, err := d.Pool.Query(ctx, `WITH user_counts AS (
			SELECT lower(split_part(email, '@', 2)) AS domain, COUNT(*) AS user_count
			FROM users GROUP BY 1
		)
		SELECT d.name, d.created_at,
		d.registration_enabled, d.dkim_private_key <> '', d.dkim_selector,
		COALESCE(user_counts.user_count, 0)
		FROM domains d LEFT JOIN user_counts ON user_counts.domain = lower(d.name)
		ORDER BY d.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DomainInfo{}
	for rows.Next() {
		var di DomainInfo
		if err := rows.Scan(&di.Name, &di.CreatedAt, &di.RegistrationEnabled, &di.DKIMEnabled, &di.DKIMSelector, &di.UserCount); err != nil {
			return nil, err
		}
		out = append(out, di)
	}
	return out, rows.Err()
}

// DeleteDomain removes a domain when no user accounts still belong to it.
func (d *DB) DeleteDomain(ctx context.Context, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	var count int
	if err := d.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE lower(split_part(email, '@', 2))=$1`, name).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return errors.New("该域名下仍有邮箱用户，无法删除")
	}
	_, err := d.Pool.Exec(ctx, `DELETE FROM domains WHERE name=$1`, name)
	return err
}

// DeleteUser removes an account and its message/mailbox metadata.
func (d *DB) DeleteUser(ctx context.Context, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var lockedID int
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 FOR UPDATE`, email).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("用户不存在")
	}
	if err != nil {
		return err
	}
	if err := revokeWebSessionsByAccountTx(ctx, tx, email); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM users WHERE email=$1`, email)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("用户不存在")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE owner_email=$1`, email); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM mailboxes WHERE owner_email=$1`, email); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetUserAdmin updates admin privileges for a user.
func (d *DB) SetUserAdmin(ctx context.Context, email string, isAdmin bool) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET is_admin=$2 WHERE email=$1 AND is_admin <> $2`, email, isAdmin)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			return revokeWebSessionsByAccountTx(ctx, tx, email)
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, email).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("用户不存在")
		}
		return nil
	})
}

// UpdateUserQuota updates the mailbox quota in bytes.
func (d *DB) UpdateUserQuota(ctx context.Context, email string, quotaBytes int64) error {
	if quotaBytes <= 0 {
		return errors.New("配额必须大于 0")
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE users SET quota_bytes=$2 WHERE email=$1`, strings.ToLower(strings.TrimSpace(email)), quotaBytes)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("用户不存在")
	}
	return nil
}

// CountAdmins returns the number of administrator accounts.
func (d *DB) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE is_admin=true`).Scan(&n)
	return n, err
}

// ListUsers returns all local accounts with storage and message counts for the admin page.
func (d *DB) ListUsers(ctx context.Context) ([]map[string]any, error) {
	rows, err := d.Pool.Query(ctx, `SELECT u.email, u.is_admin, u.status, u.quota_bytes, u.created_at,
		u.used_bytes, u.message_count
		FROM users u ORDER BY u.email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var email string
		var isAdmin bool
		var status string
		var quota, used int64
		var count int
		var createdAt time.Time
		if err := rows.Scan(&email, &isAdmin, &status, &quota, &createdAt, &used, &count); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"email": email, "is_admin": isAdmin, "status": status, "quota_bytes": quota,
			"used_bytes": used, "message_count": count, "created_at": createdAt,
		})
	}
	return out, rows.Err()
}

// AddDomain registers a local mail domain idempotently.
func (d *DB) AddDomain(ctx context.Context, name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return errors.New("域名不能为空")
	}
	_, err := d.Pool.Exec(ctx, `INSERT INTO domains (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name)
	return err
}

// AdminResetPassword sets a new password for a user without requiring the old one.
func (d *DB) AdminResetPassword(ctx context.Context, email, newPassword string) error {
	return d.AdminResetPasswordKeepingSession(ctx, email, newPassword, "")
}

// AdminResetPasswordKeepingSession resets a password and revokes the account's other
// sessions in one transaction, keeping keepToken when provided.
func (d *DB) AdminResetPasswordKeepingSession(ctx context.Context, email, newPassword, keepToken string) error {
	if len(newPassword) < 8 {
		return errors.New("新密码长度至少为 8 位")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	newHash := HashPassword(newPassword)
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE email=$1`, email, newHash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("用户不存在")
		}
		if keepToken == "" {
			return revokeWebSessionsByAccountTx(ctx, tx, email)
		}
		return revokeOtherWebSessionsTx(ctx, tx, email, keepToken)
	})
}

// QueueEntry describes an outbound delivery job for the admin queue view.
type QueueEntry struct {
	ID                 int64     `json:"id"`
	Sender             string    `json:"sender"`
	Recipients         []string  `json:"recipients"`
	OriginalRecipients []string  `json:"original_recipients"`
	Attempts           int       `json:"attempts"`
	NextAttemptAt      time.Time `json:"next_attempt_at"`
	LastError          string    `json:"last_error"`
	Done               bool      `json:"done"`
	InProgress         bool      `json:"in_progress"`
	Outcome            string    `json:"outcome"`
	CanRetry           bool      `json:"can_retry"`
	CreatedAt          time.Time `json:"created_at"`
}

var (
	ErrQueueItemNotFound     = errors.New("队列任务不存在")
	ErrQueueItemActive       = errors.New("队列任务正在投递，请稍后操作")
	ErrQueueItemNotRetryable = errors.New("该队列任务没有可重投的收件人")
)

const queueRetryableSQL = `cardinality(recipients) > 0 AND (
	(NOT done AND (claimed_until IS NULL OR claimed_until <= now()))
	OR (done AND attempts >= 10 AND outcome IN ('failed', 'partial'))
)`

// ListQueue returns outbound queue jobs and summary counters.
func (d *DB) ListQueue(ctx context.Context, offset, limit int) ([]QueueEntry, map[string]int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := d.Pool.Query(ctx, `SELECT id, sender, recipients,
		CASE WHEN cardinality(original_recipients)=0 THEN recipients ELSE original_recipients END,
		attempts, next_attempt_at, last_error, done,
		CASE WHEN NOT done AND claimed_until IS NOT NULL AND claimed_until > now() THEN 'processing' ELSE outcome END,
		(NOT done AND claimed_until IS NOT NULL AND claimed_until > now()),
		(`+queueRetryableSQL+`), created_at
		FROM outbound_queue ORDER BY done ASC, next_attempt_at ASC, id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	items := []QueueEntry{}
	for rows.Next() {
		var q QueueEntry
		if err := rows.Scan(&q.ID, &q.Sender, &q.Recipients, &q.OriginalRecipients,
			&q.Attempts, &q.NextAttemptAt, &q.LastError, &q.Done, &q.Outcome,
			&q.InProgress, &q.CanRetry, &q.CreatedAt); err != nil {
			return nil, nil, err
		}
		items = append(items, q)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	var pending, retrying, inProgress, failed, partial, delivered, unknown int
	err = d.Pool.QueryRow(ctx, `SELECT
		COUNT(*) FILTER (WHERE NOT done AND (claimed_until IS NULL OR claimed_until <= now()) AND outcome <> 'retrying'),
		COUNT(*) FILTER (WHERE NOT done AND (claimed_until IS NULL OR claimed_until <= now()) AND outcome = 'retrying'),
		COUNT(*) FILTER (WHERE NOT done AND claimed_until IS NOT NULL AND claimed_until > now()),
		COUNT(*) FILTER (WHERE done AND outcome = 'failed'),
		COUNT(*) FILTER (WHERE done AND outcome = 'partial'),
		COUNT(*) FILTER (WHERE done AND outcome = 'delivered'),
		COUNT(*) FILTER (WHERE done AND outcome NOT IN ('failed', 'partial', 'delivered'))
		FROM outbound_queue`).Scan(&pending, &retrying, &inProgress, &failed, &partial, &delivered, &unknown)
	if err != nil {
		return nil, nil, err
	}
	return items, map[string]int{
		"pending": pending, "retrying": retrying, "in_progress": inProgress,
		"failed": failed, "partial": partial, "delivered": delivered, "unknown": unknown,
	}, nil
}

// RetryQueueItem re-queues a delivery job immediately.
func (d *DB) RetryQueueItem(ctx context.Context, id int64) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE outbound_queue
		SET done=false, next_attempt_at=now(), attempts=0, last_error='', outcome='retrying',
			claim_token='', claimed_until=NULL
		WHERE id=$1 AND `+queueRetryableSQL, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if existsErr := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM outbound_queue WHERE id=$1)`, id).Scan(&exists); existsErr != nil {
			return existsErr
		}
		if !exists {
			return ErrQueueItemNotFound
		}
		return ErrQueueItemNotRetryable
	}
	// Admin retry converges with bounce delivery: reject while a pending bounce is actively
	// claimed, otherwise cancel it as a suppressed tombstone (never delete a delivered trace
	// and never allow a later retry to create a second visible copy). Delivered/suppressed
	// tombstones remain so manual retry after delivery stays allowed without duplicate DSNs.
	var bounceStatus string
	var bounceActive bool
	err = tx.QueryRow(ctx, `SELECT status,
		(claim_token <> '' AND claimed_until IS NOT NULL AND claimed_until > now())
		FROM outbound_bounces WHERE queue_id=$1 FOR UPDATE`, id).Scan(&bounceStatus, &bounceActive)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil {
		if bounceStatus == "pending" {
			if bounceActive {
				return ErrQueueItemActive
			}
			if _, err := tx.Exec(ctx, `UPDATE outbound_bounces
				SET status='suppressed', claim_token='', claimed_until=NULL, updated_at=now()
				WHERE queue_id=$1`, id); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// QueueRetrySpool returns the source file path for a task that is eligible for retry.
func (d *DB) QueueRetrySpool(ctx context.Context, id int64) (string, error) {
	var spool string
	err := d.Pool.QueryRow(ctx, `SELECT spool_path FROM outbound_queue WHERE id=$1 AND `+queueRetryableSQL, id).Scan(&spool)
	if err == nil {
		return spool, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	exists, existsErr := d.queueItemExists(ctx, id)
	if existsErr != nil {
		return "", existsErr
	}
	if !exists {
		return "", ErrQueueItemNotFound
	}
	return "", ErrQueueItemNotRetryable
}

func (d *DB) queueItemExists(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM outbound_queue WHERE id=$1)`, id).Scan(&exists)
	return exists, err
}

// DeleteQueueItem removes a queue row and returns its spool path for cleanup.
func (d *DB) DeleteQueueItem(ctx context.Context, id int64) (string, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var spool string
	err = tx.QueryRow(ctx, `SELECT spool_path FROM outbound_queue
		WHERE id=$1 AND NOT (NOT done AND claimed_until IS NOT NULL AND claimed_until > now())
		FOR UPDATE`, id).Scan(&spool)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		var exists bool
		if existsErr := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM outbound_queue WHERE id=$1)`, id).Scan(&exists); existsErr != nil {
			return "", existsErr
		}
		if !exists {
			return "", ErrQueueItemNotFound
		}
		return "", ErrQueueItemActive
	}
	var bounceActive bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM outbound_bounces
		WHERE queue_id=$1 AND status='pending' AND claim_token <> ''
			AND claimed_until IS NOT NULL AND claimed_until > now())`, id).Scan(&bounceActive); err != nil {
		return "", err
	}
	if bounceActive {
		return "", ErrQueueItemActive
	}
	if _, err := tx.Exec(ctx, `DELETE FROM outbound_queue WHERE id=$1`, id); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return spool, nil
}

// ServerStats returns aggregate counters for the admin dashboard.
func (d *DB) ServerStats(ctx context.Context) (map[string]any, error) {
	var users, domains, messages int
	var queuePending, queueFailed int
	err := d.Pool.QueryRow(ctx, `SELECT
		(SELECT COUNT(*) FROM users),
		(SELECT COUNT(*) FROM domains),
		(SELECT COALESCE(SUM(message_count), 0) FROM users),
		COUNT(*) FILTER (WHERE NOT done),
		COUNT(*) FILTER (WHERE done AND outcome IN ('failed', 'partial'))
		FROM outbound_queue`).
		Scan(&users, &domains, &messages, &queuePending, &queueFailed)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"users": users, "domains": domains, "messages": messages,
		"queue_pending": queuePending, "queue_failed": queueFailed,
	}, nil
}
