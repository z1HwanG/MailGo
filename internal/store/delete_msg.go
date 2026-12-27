package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var ErrMessageNotFound = errors.New("message not found")

// DeleteMessageByUID removes a message by numeric UID and owner, returning its relative path.
func (d *DB) DeleteMessageByUID(ctx context.Context, owner string, id int64) (string, error) {
	var rel string
	err := d.Pool.QueryRow(ctx, `DELETE FROM messages WHERE owner_email=$1 AND id=$2 RETURNING relpath`, owner, id).Scan(&rel)
	return rel, err
}

// GetMessageByUID fetches a single message row for a user.
func (d *DB) GetMessageByUID(ctx context.Context, owner string, id int64) (MessageMeta, error) {
	var m MessageMeta
	err := d.Pool.QueryRow(ctx, `SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date FROM messages WHERE owner_email=$1 AND id=$2`, owner, id).
		Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Flags, &m.SizeBytes, &m.InternalDate)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, errors.Join(ErrMessageNotFound, err)
	}
	return m, err
}

// ListAllUserMessages returns all indexed messages for a user across folders.
func (d *DB) ListAllUserMessages(ctx context.Context, owner string) ([]MessageMeta, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, owner_email, folder, relpath, sender, subject, flags, size_bytes, internal_date,
		summary, has_attachment, summary_cached_at FROM messages WHERE owner_email=$1`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageMeta
	for rows.Next() {
		var m MessageMeta
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Sender, &m.Subject, &m.Flags,
			&m.SizeBytes, &m.InternalDate, &m.Summary, &m.HasAttachment, &m.SummaryCachedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
