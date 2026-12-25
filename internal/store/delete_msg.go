package store

import "context"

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
	return m, err
}

// ListAllUserMessages returns all indexed messages for a user across folders.
func (d *DB) ListAllUserMessages(ctx context.Context, owner string) ([]MessageMeta, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date FROM messages WHERE owner_email=$1`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MessageMeta
	for rows.Next() {
		var m MessageMeta
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Flags, &m.SizeBytes, &m.InternalDate); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ListUsers returns all local accounts for the admin page.
func (d *DB) ListUsers(ctx context.Context) ([]map[string]any, error) {
	rows, err := d.Pool.Query(ctx, `SELECT email, is_admin, quota_bytes FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var email string
		var isAdmin bool
		var quota int64
		if err := rows.Scan(&email, &isAdmin, &quota); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"email": email, "is_admin": isAdmin, "quota_bytes": quota})
	}
	return out, rows.Err()
}
