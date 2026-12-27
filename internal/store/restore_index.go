package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// MessageIndexEntry describes one rebuilt Maildir index row for restore.
type MessageIndexEntry struct {
	Folder    string
	RelPath   string
	Flags     []string
	SizeBytes int64
	Sender    string
	Subject   string
}

const (
	restoreIndexBatchSize = 500
	upsertMessageIndexSQL = `INSERT INTO messages
		(owner_email, folder, relpath, sender, subject, flags, size_bytes, header_cached_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,now())
		ON CONFLICT (owner_email, relpath) DO UPDATE SET
			folder=EXCLUDED.folder,
			sender=EXCLUDED.sender,
			subject=EXCLUDED.subject,
			flags=EXCLUDED.flags,
			size_bytes=EXCLUDED.size_bytes,
			summary='',
			has_attachment=false,
			summary_cached_at=NULL,
			header_cached_at=now()`
)

// UpsertMessageIndexes writes restored Maildir metadata for one owner in batched statements
// inside a single transaction. Existing rows keep their id and have the cached summary
// invalidated even when size and headers are unchanged, because the restored file content may
// differ. Restored headers were just parsed, so the header cache is refreshed as well. Usage
// counters stay owned by the database triggers: inserts increment them once and conflict
// updates only adjust the size delta.
func (d *DB) UpsertMessageIndexes(ctx context.Context, owner string, entries []MessageIndexEntry) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	for start := 0; start < len(entries); start += restoreIndexBatchSize {
		end := start + restoreIndexBatchSize
		if end > len(entries) {
			end = len(entries)
		}
		batch := &pgx.Batch{}
		for _, entry := range entries[start:end] {
			flags := entry.Flags
			if flags == nil {
				flags = []string{}
			}
			folder := entry.Folder
			if folder == "" {
				folder = "INBOX"
			}
			batch.Queue(`INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
				VALUES ($1,$2,$3,0)
				ON CONFLICT (owner_email, name) DO NOTHING`, owner, folder, newUIDValidity())
			batch.Queue(upsertMessageIndexSQL, owner, folder, entry.RelPath, entry.Sender, entry.Subject, flags, entry.SizeBytes)
			batch.Queue(`UPDATE mailboxes SET last_uid=id
				WHERE owner_email=$1 AND name=$2
				  AND last_uid < (SELECT id FROM messages WHERE owner_email=$1 AND relpath=$3)`,
				owner, folder, entry.RelPath)
		}
		results := tx.SendBatch(ctx, batch)
		for i := start; i < end; i++ {
			if _, err := results.Exec(); err != nil {
				_ = results.Close()
				return err
			}
		}
		if err := results.Close(); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
