// Package store wraps PostgreSQL access using pgxpool.
package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"crypto/rand"
	"encoding/base64"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

//go:embed migrations/001_init.sql
var initSQL string

//go:embed migrations/002_auth_dkim.sql
var authDKIMSQL string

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
	_, err := d.Pool.Exec(ctx, authDKIMSQL)
	return err
}

// Close shuts down the connection pool.
func (d *DB) Close() { d.Pool.Close() }

// HashPassword hashes a password with Argon2id and a random 16-byte salt.
func HashPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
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
		return string(got) == string(want)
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
func (d *DB) IsLocalUser(ctx context.Context, email string) bool {
	var one int
	err := d.Pool.QueryRow(ctx, `SELECT 1 FROM users WHERE email=$1`, strings.ToLower(email)).Scan(&one)
	return err == nil
}

// RecordMessage registers delivered metadata after the Maildir file is on disk.
func (d *DB) RecordMessage(ctx context.Context, owner, relpath, from string, to []string, size int64) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO messages (owner_email, relpath, sender, recipients, size_bytes)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (owner_email, relpath) DO NOTHING`,
		strings.ToLower(owner), relpath, from, to, size)
	return err
}

// UpdateMessageHeaderIndex stores parsed subject/sender metadata for search.
func (d *DB) UpdateMessageHeaderIndex(ctx context.Context, owner, relpath, sender, subject string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET sender=$3, subject=$4 WHERE owner_email=$1 AND relpath=$2`,
		owner, relpath, sender, subject)
	return err
}

// Enqueue stores an outbound message file reference for background delivery.
func (d *DB) Enqueue(ctx context.Context, sender string, recipients []string, spoolPath string) error {
	_, err := d.Pool.Exec(ctx, `INSERT INTO outbound_queue (sender, recipients, spool_path) VALUES ($1,$2,$3)`, sender, recipients, spoolPath)
	return err
}

// QueueItem is one pending outbound job.
type QueueItem struct {
	ID         int64
	Sender     string
	Recipients []string
	SpoolPath  string
	Attempts   int
}

// ClaimPending leases due jobs atomically. The lease moves next_attempt_at forward so a
// crashed worker's jobs become claimable again instead of being lost or double-sent.
func (d *DB) ClaimPending(ctx context.Context, limit int) ([]QueueItem, error) {
	rows, err := d.Pool.Query(ctx, `UPDATE outbound_queue SET next_attempt_at = now() + interval '15 minutes'
		WHERE id IN (
			SELECT id FROM outbound_queue
			WHERE NOT done AND next_attempt_at <= now()
			ORDER BY next_attempt_at LIMIT $1 FOR UPDATE SKIP LOCKED
		)
		RETURNING id, sender, recipients, spool_path, attempts`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []QueueItem
	for rows.Next() {
		var it QueueItem
		if err := rows.Scan(&it.ID, &it.Sender, &it.Recipients, &it.SpoolPath, &it.Attempts); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// MarkResult records delivery success or schedules a retry with backoff.
func (d *DB) MarkResult(ctx context.Context, id int64, attempts int, lastErr string, done bool, retrySecs int) error {
	if done {
		_, err := d.Pool.Exec(ctx, `UPDATE outbound_queue SET done=true, attempts=$2, last_error=$3 WHERE id=$1`, id, attempts, lastErr)
		return err
	}
	_, err := d.Pool.Exec(ctx, `UPDATE outbound_queue SET attempts=$2, last_error=$3,
		next_attempt_at = now() + ($4::int * interval '1 second') WHERE id=$1`, id, attempts, lastErr, retrySecs)
	return err
}

// UpdateQueueRecipients narrows a pending job's recipients after partial delivery so retries
// never re-send to recipients that already received the message. Column semantics are unchanged.
func (d *DB) UpdateQueueRecipients(ctx context.Context, id int64, recipients []string) error {
	if recipients == nil {
		recipients = []string{}
	}
	_, err := d.Pool.Exec(ctx, `UPDATE outbound_queue SET recipients=$2 WHERE id=$1`, id, recipients)
	return err
}

// ExportCoreTables returns JSON rows for backup; reindexable messages table is intentionally excluded.
func (d *DB) ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any)
	for _, table := range []string{"domains", "users", "settings"} {
		rows, err := d.Pool.Query(ctx, `SELECT * FROM `+pgx.Identifier{table}.Sanitize())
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
	return out, nil
}

// DecodeExport decodes the JSON file produced by ExportCoreTables.
func DecodeExport(r io.Reader) (map[string][]map[string]any, error) {
	var m map[string][]map[string]any
	err := json.NewDecoder(r).Decode(&m)
	return m, err
}
