package store

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// CheckUserCredentials returns isAdmin, account status and error when credentials do not match.
func (d *DB) CheckUserCredentials(ctx context.Context, email, password string) (bool, string, error) {
	var hash string
	var isAdmin bool
	var status string
	err := d.Pool.QueryRow(ctx, `SELECT password_hash, is_admin, status FROM users WHERE email=$1`, email).Scan(&hash, &isAdmin, &status)
	if err != nil || !verifyPassword(hash, password) {
		return false, "", errors.New("invalid credentials")
	}
	return isAdmin, status, nil
}

// DeleteFolderMessages removes all rows of a folder (used during full restore).
func (d *DB) ClearMessages(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM messages`)
	return err
}

// RestoreCoreRows re-inserts exported domains and users from a backup archive.
func (d *DB) RestoreCoreRows(ctx context.Context, rows map[string][]map[string]any) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		for _, u := range rows["users"] {
			email, _ := u["email"].(string)
			hash, _ := u["password_hash"].(string)
			isAdmin, _ := u["is_admin"].(bool)
			status, _ := u["status"].(string)
			if status == "" {
				status = "active"
			}
			if email == "" || hash == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin, status) VALUES ($1,$2,$3,$4)
				ON CONFLICT (email) DO UPDATE SET password_hash=EXCLUDED.password_hash, is_admin=EXCLUDED.is_admin, status=EXCLUDED.status`, email, hash, isAdmin, status); err != nil {
				return err
			}
		}
		for _, dom := range rows["domains"] {
			name, _ := dom["name"].(string)
			regEnabled, _ := dom["registration_enabled"].(bool)
			dkimSelector, _ := dom["dkim_selector"].(string)
			dkimKey, _ := dom["dkim_private_key"].(string)
			_, hasDKIM := dom["dkim_private_key"]
			if name == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO domains (name, registration_enabled, dkim_selector, dkim_private_key) VALUES ($1,$2,$3,$4)
				ON CONFLICT (name) DO UPDATE SET registration_enabled=EXCLUDED.registration_enabled,
				dkim_selector=CASE WHEN $5 THEN EXCLUDED.dkim_selector ELSE domains.dkim_selector END,
				dkim_private_key=CASE WHEN $5 THEN EXCLUDED.dkim_private_key ELSE domains.dkim_private_key END`,
				name, regEnabled, dkimSelector, dkimKey, hasDKIM); err != nil {
				return err
			}
		}
		for _, s := range rows["settings"] {
			key, _ := s["key"].(string)
			value, _ := s["value"].(string)
			if key == "" {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// FolderStat summarizes total and unseen message counts for one mailbox.
type FolderStat struct {
	Total  int `json:"total"`
	Unseen int `json:"unseen"`
}

// FolderStats returns message and unread counts grouped by folder.
func (d *DB) FolderStats(ctx context.Context, owner string) (map[string]FolderStat, error) {
	rows, err := d.Pool.Query(ctx, `SELECT folder, COUNT(*),
		COUNT(*) FILTER (WHERE NOT ('\Seen' = ANY(flags))) FROM messages WHERE owner_email=$1 GROUP BY folder`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]FolderStat{}
	for rows.Next() {
		var name string
		var st FolderStat
		if err := rows.Scan(&name, &st.Total, &st.Unseen); err != nil {
			return nil, err
		}
		out[name] = st
	}
	return out, rows.Err()
}

// MessageFilter holds optional filters for listing a folder.
type MessageFilter struct {
	Query   string
	Unread  bool
	Starred bool
	Offset  int
	Limit   int
}

// QueryFolderMessages returns one page of matching messages plus the total match count.
func (d *DB) QueryFolderMessages(ctx context.Context, owner, folder string, f MessageFilter) ([]MessageMeta, int, error) {
	where := `owner_email=$1 AND folder=$2`
	args := []any{owner, folder}
	if f.Unread {
		where += ` AND NOT ('\Seen' = ANY(flags))`
	}
	if f.Starred {
		where += ` AND '\Flagged' = ANY(flags)`
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+q+"%")
		idx := strconv.Itoa(len(args))
		where += ` AND (subject ILIKE $` + idx + ` OR sender ILIKE $` + idx + ` OR relpath ILIKE $` + idx + `)`
	}
	var total int
	if err := d.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM messages WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}
	args = append(args, limit, offset)
	rows, err := d.Pool.Query(ctx, `SELECT id, owner_email, folder, relpath, sender, subject, flags, size_bytes, internal_date
		FROM messages WHERE `+where+` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []MessageMeta{}
	for rows.Next() {
		var m MessageMeta
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Sender, &m.Subject, &m.Flags, &m.SizeBytes, &m.InternalDate); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// UpdateFlagsForIDs applies a flag operation to messages owned by owner.
func (d *DB) UpdateFlagsForIDs(ctx context.Context, owner string, ids []int64, op, flag string) error {
	if len(ids) == 0 {
		return nil
	}
	var clause string
	switch op {
	case "add":
		clause = `flags = ARRAY(SELECT DISTINCT unnest(array_append(flags, $3::text)))`
	case "del":
		clause = `flags = ARRAY(SELECT unnest(flags) EXCEPT SELECT $3::text)`
	case "set":
		clause = `flags = $3::text[]`
	default:
		return errors.New("unsupported flag operation")
	}
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET `+clause+` WHERE owner_email=$1 AND id = ANY($2::bigint[])`, owner, ids, flag)
	return err
}

// MoveMessageRel updates folder and relpath after the file moved on disk.
func (d *DB) MoveMessageRel(ctx context.Context, owner string, id int64, folder, newRel string) error {
	if _, err := d.EnsureMailbox(ctx, owner, folder); err != nil {
		return err
	}
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET folder=$3, relpath=$4 WHERE owner_email=$1 AND id=$2`, owner, id, folder, newRel)
	return err
}

// DeleteMessagesByIDs deletes message rows and returns their relative paths.
func (d *DB) DeleteMessagesByIDs(ctx context.Context, owner string, ids []int64) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `DELETE FROM messages WHERE owner_email=$1 AND id = ANY($2::bigint[]) RETURNING relpath`, owner, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rels []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		rels = append(rels, r)
	}
	return rels, rows.Err()
}

// ChangeUserPassword verifies the current password and replaces it with a new hash.
func (d *DB) ChangeUserPassword(ctx context.Context, email, oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("新密码长度至少为 8 位")
	}
	var hash string
	err := d.Pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email=$1`, email).Scan(&hash)
	if err != nil || !verifyPassword(hash, oldPassword) {
		return errors.New("当前密码不正确")
	}
	_, err = d.Pool.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE email=$1`, email, HashPassword(newPassword))
	return err
}

// UserUsage returns total indexed bytes and message count for a mailbox owner.
func (d *DB) UserUsage(ctx context.Context, owner string) (int64, int, error) {
	var used int64
	var count int
	err := d.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(size_bytes),0), COUNT(*) FROM messages WHERE owner_email=$1`, owner).Scan(&used, &count)
	return used, count, err
}

// UserQuota returns the configured mailbox storage quota in bytes.
func (d *DB) UserQuota(ctx context.Context, email string) (int64, error) {
	var q int64
	err := d.Pool.QueryRow(ctx, `SELECT quota_bytes FROM users WHERE email=$1`, email).Scan(&q)
	return q, err
}

// UpdateMessageRelAndFlags persists a Maildir filename change and flag update atomically by ID.
func (d *DB) UpdateMessageRelAndFlags(ctx context.Context, owner string, id int64, newRel string, flags []string) error {
	if flags == nil {
		flags = []string{}
	}
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET relpath=$3, flags=$4 WHERE owner_email=$1 AND id=$2`, owner, id, newRel, flags)
	return err
}

// DeleteFolderMailbox removes a custom folder's mailbox entry and its message rows.
func (d *DB) DeleteFolderMailbox(ctx context.Context, owner, folder string) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `DELETE FROM messages WHERE owner_email=$1 AND folder=$2 RETURNING relpath`, owner, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rels []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return nil, err
		}
		rels = append(rels, r)
	}
	rows.Close()
	_, err = d.Pool.Exec(ctx, `DELETE FROM mailboxes WHERE owner_email=$1 AND name=$2`, owner, folder)
	return rels, err
}
