package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/z1HwanG/MailGo/internal/maildir"
)

var ErrMaildirPathChanged = errors.New("maildir path changed")

// CheckUserCredentials returns isAdmin, account status and error when credentials do not match.
// A successful active login best-effort upgrades a verified legacy hash to PHC without
// failing authentication if the write fails.
func (d *DB) CheckUserCredentials(ctx context.Context, email, password string) (bool, string, error) {
	var hash string
	var isAdmin bool
	var status string
	err := d.Pool.QueryRow(ctx, `SELECT password_hash, is_admin, status FROM users WHERE email=$1`, email).Scan(&hash, &isAdmin, &status)
	if err != nil {
		return false, "", errors.New("invalid credentials")
	}
	ok, upgraded := verifyPasswordAndUpgrade(hash, password)
	if !ok {
		return false, "", errors.New("invalid credentials")
	}
	if status == "active" && upgraded != "" {
		d.upgradePasswordHash(ctx, email, hash, upgraded)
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
			quota, hasQuota := positiveQuotaBytes(u["quota_bytes"])
			if _, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin, status, quota_bytes)
				VALUES ($1,$2,$3,$4,CASE WHEN $6::boolean THEN $5::bigint ELSE 1073741824 END)
				ON CONFLICT (email) DO UPDATE SET password_hash=EXCLUDED.password_hash, is_admin=EXCLUDED.is_admin, status=EXCLUDED.status,
				quota_bytes=CASE WHEN $6::boolean THEN $5::bigint ELSE users.quota_bytes END`,
				email, hash, isAdmin, status, quota, hasQuota); err != nil {
				return err
			}
		}
		for _, mb := range rows["mailboxes"] {
			owner, _ := mb["owner_email"].(string)
			name, _ := mb["name"].(string)
			if owner == "" || name == "" || strings.ContainsAny(owner, `/\`) || owner == "." || owner == ".." {
				continue
			}
			if _, err := maildir.SanitizeFolder(name); err != nil {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO mailboxes (owner_email, name, uidvalidity) VALUES ($1,$2,$3)
				ON CONFLICT (owner_email, name) DO NOTHING`, owner, name, newUIDValidity()); err != nil {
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

func positiveQuotaBytes(v any) (int64, bool) {
	var quota int64
	switch n := v.(type) {
	case float64:
		quota = int64(n)
	case int64:
		quota = n
	}
	return quota, quota > 0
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

func escapeLikePattern(value string) string {
	return strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		`_`, `\_`,
	).Replace(value)
}

func folderMessageWhere(owner, folder string, f MessageFilter) (string, []any) {
	where := `owner_email=$1 AND folder=$2`
	args := []any{owner, folder}
	if f.Unread {
		where += ` AND NOT ('\Seen' = ANY(flags))`
	}
	if f.Starred {
		where += ` AND '\Flagged' = ANY(flags)`
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+escapeLikePattern(q)+"%")
		idx := strconv.Itoa(len(args))
		condition := ` ILIKE $` + idx + ` ESCAPE E'\\'`
		where += ` AND (subject` + condition + ` OR sender` + condition + `)`
	}
	return where, args
}

// QueryFolderMessages returns one page of matching messages plus the total match count.
func (d *DB) QueryFolderMessages(ctx context.Context, owner, folder string, f MessageFilter) ([]MessageMeta, int, error) {
	where, args := folderMessageWhere(owner, folder, f)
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
	rows, err := d.Pool.Query(ctx, `SELECT id, owner_email, folder, relpath, sender, subject, flags, size_bytes, internal_date,
		summary, has_attachment, summary_cached_at
		FROM messages WHERE `+where+` ORDER BY id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []MessageMeta{}
	for rows.Next() {
		var m MessageMeta
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Sender, &m.Subject, &m.Flags,
			&m.SizeBytes, &m.InternalDate, &m.Summary, &m.HasAttachment, &m.SummaryCachedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// PendingMessageSummary identifies an indexed message whose preview cache still needs to be filled.
type PendingMessageSummary struct {
	ID        int64
	RelPath   string
	SizeBytes int64
	Sender    string
	Subject   string
}

// MessageSummaryCacheUpdate stores the parsed preview and attachment marker for one message.
type MessageSummaryCacheUpdate struct {
	ID            int64
	SizeBytes     int64
	OldSender     string
	OldSubject    string
	Sender        string
	Subject       string
	UpdateHeaders bool
	Summary       string
	HasAttachment bool
}

// ListMessagesNeedingSummary returns legacy or newly delivered rows whose preview cache is empty.
func (d *DB) ListMessagesNeedingSummary(ctx context.Context, owner string, limit int) ([]PendingMessageSummary, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := d.Pool.Query(ctx, `SELECT id, relpath, size_bytes, sender, subject
		FROM messages
		WHERE owner_email=$1 AND summary_cached_at IS NULL
		ORDER BY id ASC LIMIT $2`, owner, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingMessageSummary
	for rows.Next() {
		var item PendingMessageSummary
		if err := rows.Scan(&item.ID, &item.RelPath, &item.SizeBytes, &item.Sender, &item.Subject); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdateMessageSummaryCaches fills preview metadata in one transaction. Header columns are only
// replaced after a successful parse so unreadable files never erase existing search metadata.
func (d *DB) UpdateMessageSummaryCaches(ctx context.Context, owner string, updates []MessageSummaryCacheUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, update := range updates {
		if _, err := tx.Exec(ctx, `UPDATE messages SET
				sender=CASE WHEN $4 THEN $5 ELSE sender END,
				subject=CASE WHEN $4 THEN $6 ELSE subject END,
				summary=$7,
				has_attachment=$8,
				summary_cached_at=now(),
				header_cached_at=CASE WHEN $4 THEN now() ELSE header_cached_at END
			WHERE id=$1 AND owner_email=$2 AND size_bytes=$3 AND summary_cached_at IS NULL
				AND (NOT $4 OR (sender=$9 AND subject=$10))`,
			update.ID, owner, update.SizeBytes, update.UpdateHeaders, update.Sender, update.Subject,
			update.Summary, update.HasAttachment, update.OldSender, update.OldSubject); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// PendingMessageHeader identifies a message whose sender/subject search metadata is not cached.
type PendingMessageHeader struct {
	ID        int64
	RelPath   string
	SizeBytes int64
	Sender    string
	Subject   string
}

// MessageHeaderUpdate updates search headers without overwriting concurrent changes.
type MessageHeaderUpdate struct {
	ID         int64
	SizeBytes  int64
	OldSender  string
	OldSubject string
	NewSender  string
	NewSubject string
}

// ListMessagesNeedingHeaders returns a resumable batch of rows still missing search headers.
func (d *DB) ListMessagesNeedingHeaders(ctx context.Context, owner, folder string, afterID int64, limit int) ([]PendingMessageHeader, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := d.Pool.Query(ctx, `SELECT id, relpath, size_bytes, sender, subject
		FROM messages
		WHERE owner_email=$1 AND folder=$2 AND id>$3 AND header_cached_at IS NULL
		ORDER BY id ASC LIMIT $4`, owner, folder, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingMessageHeader
	for rows.Next() {
		var item PendingMessageHeader
		if err := rows.Scan(&item.ID, &item.RelPath, &item.SizeBytes, &item.Sender, &item.Subject); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// UpdateMessageHeaders fills sender/subject metadata in one transaction with optimistic checks.
func (d *DB) UpdateMessageHeaders(ctx context.Context, owner string, updates []MessageHeaderUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, update := range updates {
		if _, err := tx.Exec(ctx, `UPDATE messages
			SET sender=$4, subject=$5, header_cached_at=now()
			WHERE id=$1 AND owner_email=$2 AND size_bytes=$3
				AND header_cached_at IS NULL AND sender=$6 AND subject=$7`,
			update.ID, owner, update.SizeBytes, update.NewSender, update.NewSubject,
			update.OldSender, update.OldSubject); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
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

// MoveMessageRelIfPath updates folder and relpath only while the row still matches
// the source Maildir location read before the file move.
func (d *DB) MoveMessageRelIfPath(ctx context.Context, owner string, id int64, folder, newRel, expectedFolder, expectedRel string) error {
	if _, err := d.EnsureMailbox(ctx, owner, folder); err != nil {
		return err
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE messages SET folder=$3, relpath=$4
		WHERE owner_email=$1 AND id=$2 AND folder=$5 AND relpath=$6`,
		owner, id, folder, newRel, expectedFolder, expectedRel)
	if err != nil {
		return err
	}
	return stalePathError(tag, id)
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
	return d.ChangeUserPasswordKeepingSession(ctx, email, oldPassword, newPassword, "")
}

// ChangeUserPasswordKeepingSession changes the password and revokes the account's other
// sessions in one transaction, keeping keepToken when provided.
func (d *DB) ChangeUserPasswordKeepingSession(ctx context.Context, email, oldPassword, newPassword, keepToken string) error {
	if len(newPassword) < 8 {
		return errors.New("新密码长度至少为 8 位")
	}
	email = strings.ToLower(strings.TrimSpace(email))
	var userID int
	var hash string
	err := d.Pool.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE email=$1`, email).Scan(&userID, &hash)
	if err != nil || !verifyPassword(hash, oldPassword) {
		return errors.New("当前密码不正确")
	}
	newHash := HashPassword(newPassword)
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2
			WHERE id=$1 AND email=$3 AND password_hash=$4`, userID, newHash, email, hash)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("当前密码不正确")
		}
		return revokeOtherWebSessionsTx(ctx, tx, email, keepToken)
	})
}

// UserUsage returns total indexed bytes and message count for a mailbox owner.
func (d *DB) UserUsage(ctx context.Context, owner string) (int64, int, error) {
	var used int64
	var count int
	err := d.Pool.QueryRow(ctx, `SELECT used_bytes, message_count FROM users WHERE email=$1`, owner).Scan(&used, &count)
	return used, count, err
}

// UserQuota returns the configured mailbox storage quota in bytes.
func (d *DB) UserQuota(ctx context.Context, email string) (int64, error) {
	var q int64
	err := d.Pool.QueryRow(ctx, `SELECT quota_bytes FROM users WHERE email=$1`, email).Scan(&q)
	return q, err
}

// UpdateMessageRelAndFlagsIfPath persists flags only while the message still has the expected Maildir path.
func (d *DB) UpdateMessageRelAndFlagsIfPath(ctx context.Context, owner string, id int64, newRel string, flags []string, expectedRel string) error {
	if flags == nil {
		flags = []string{}
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE messages SET relpath=$3, flags=$4
		WHERE owner_email=$1 AND id=$2 AND relpath=$5`,
		owner, id, newRel, flags, expectedRel)
	if err != nil {
		return err
	}
	return stalePathError(tag, id)
}

func stalePathError(tag pgconn.CommandTag, id int64) error {
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w for message %d", ErrMaildirPathChanged, id)
	}
	return nil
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
