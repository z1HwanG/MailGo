package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// MessageMeta is the row representation of a stored message for IMAP.
type MessageMeta struct {
	ID              int64
	OwnerEmail      string
	Folder          string
	RelPath         string
	Sender          string
	Subject         string
	Flags           []string
	SizeBytes       int64
	InternalDate    time.Time
	Summary         string
	HasAttachment   bool
	SummaryCachedAt *time.Time
}

// EnsureMailbox registers a folder name and assigns a persistent UIDVALIDITY.
func (d *DB) EnsureMailbox(ctx context.Context, owner, folder string) (uint32, error) {
	for attempt := 0; attempt < 3; attempt++ {
		var v uint32
		err := d.Pool.QueryRow(ctx, `INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
			VALUES ($1,$2,$3,(SELECT COALESCE(MAX(id),0) FROM messages WHERE owner_email=$1 AND folder=$2))
			ON CONFLICT (owner_email, name) DO UPDATE
			   SET last_uid = GREATEST(mailboxes.last_uid,
			       (SELECT COALESCE(MAX(id),0) FROM messages WHERE owner_email=$1 AND folder=$2))
			RETURNING uidvalidity`, owner, folder, newUIDValidity()).Scan(&v)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		err = d.Pool.QueryRow(ctx, `SELECT uidvalidity FROM mailboxes WHERE owner_email=$1 AND name=$2`, owner, folder).Scan(&v)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	return 0, errors.New("ensure mailbox: concurrent deletion")
}

func newUIDValidity() uint32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	v := binary.BigEndian.Uint32(b[:]) & 0x7fffffff
	if v == 0 {
		v = 1
	}
	return uint32(time.Now().Unix()%2000000000) + (v % 1000)
}

// MailboxUIDNext returns the persistent next-UID prediction for a mailbox. Existing
// rows are backfilled from their highest stored message so older databases never report
// a lower value after that message is deleted.
func (d *DB) MailboxUIDNext(ctx context.Context, owner, folder string) (int64, error) {
	var lastUID int64
	err := d.Pool.QueryRow(ctx, `SELECT last_uid FROM mailboxes WHERE owner_email=$1 AND name=$2`,
		owner, folder).Scan(&lastUID)
	if err != nil {
		return 0, err
	}
	return lastUID + 1, nil
}

// InsertMessageAt stores a message into a named folder and returns its stable UID (row id).
const insertMessageAtSQL = `WITH mailbox AS (
		INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
		VALUES ($1,$2,$3,0)
		ON CONFLICT (owner_email, name) DO NOTHING
	), inserted AS (
		INSERT INTO messages (owner_email, folder, relpath, flags, size_bytes)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (owner_email, relpath) DO UPDATE SET
			size_bytes=EXCLUDED.size_bytes,
			summary=CASE WHEN messages.size_bytes = EXCLUDED.size_bytes THEN messages.summary ELSE '' END,
			has_attachment=CASE WHEN messages.size_bytes = EXCLUDED.size_bytes THEN messages.has_attachment ELSE false END,
			summary_cached_at=CASE WHEN messages.size_bytes = EXCLUDED.size_bytes THEN messages.summary_cached_at ELSE NULL END,
			header_cached_at=CASE WHEN messages.size_bytes = EXCLUDED.size_bytes THEN messages.header_cached_at ELSE NULL END
		RETURNING id, folder
	), backfilled AS (
		INSERT INTO mailboxes (owner_email, name, uidvalidity, last_uid)
		SELECT inserted.owner_email, inserted.folder, $3, inserted.id
		  FROM inserted
		  LEFT JOIN mailboxes AS existing ON existing.owner_email=inserted.owner_email
		   AND existing.name=inserted.folder
		 WHERE existing.last_uid IS NULL
		ON CONFLICT (owner_email, name) DO NOTHING
	)
	UPDATE mailboxes AS m
	   SET last_uid = inserted.id
	  FROM inserted
	 WHERE m.owner_email = inserted.owner_email
	   AND m.name = inserted.folder
	   AND m.last_uid < inserted.id
	RETURNING inserted.id`

func (d *DB) InsertMessageAt(ctx context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error) {
	if flags == nil {
		flags = []string{}
	}
	var uid int64
	err := d.Pool.QueryRow(ctx, insertMessageAtSQL, owner, folder, newUIDValidity(), flags, size).Scan(&uid)
	return uint32(uid), err
}

// ListFolderMessages returns messages sorted by UID ascending (sequence order = UID order).
func (d *DB) ListFolderMessages(ctx context.Context, owner, folder string) ([]MessageMeta, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date
		FROM messages WHERE owner_email=$1 AND folder=$2 ORDER BY id ASC`, owner, folder)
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
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, rows.Err()
}

// FolderMessageStats is the lightweight folder snapshot used by IMAP IDLE/POLL.
type FolderMessageStats struct {
	Count  int
	MaxUID int64
}

// FolderMessageStats returns only message count and maximum UID for a folder.
func (d *DB) FolderMessageStats(ctx context.Context, owner, folder string) (FolderMessageStats, error) {
	var stats FolderMessageStats
	err := d.Pool.QueryRow(ctx, `SELECT COUNT(*), COALESCE(MAX(id), 0)
		FROM messages WHERE owner_email=$1 AND folder=$2`, owner, folder).Scan(&stats.Count, &stats.MaxUID)
	return stats, err
}

// ListFolderMessageIDs returns the folder's stable UIDs in sequence order.
func (d *DB) ListFolderMessageIDs(ctx context.Context, owner, folder string) ([]int64, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id FROM messages
		WHERE owner_email=$1 AND folder=$2 ORDER BY id ASC`, owner, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// MessageRange is an inclusive range used by IMAP sequence and UID queries.
type MessageRange struct {
	Start int64
	Stop  int64
}

// IndexedMessage pairs a message with its one-based sequence number in the folder.
type IndexedMessage struct {
	MessageMeta
	SeqNum uint32
}

// ListFolderMessagesBySeqRanges returns only the requested one-based sequence ranges.
func (d *DB) ListFolderMessagesBySeqRanges(ctx context.Context, owner, folder string, ranges []MessageRange) ([]IndexedMessage, error) {
	if len(ranges) == 0 {
		return nil, nil
	}
	var maxStop int64
	valid := make([]MessageRange, 0, len(ranges))
	for _, r := range ranges {
		if r.Start < 1 || r.Stop < r.Start {
			continue
		}
		if r.Stop > maxStop {
			maxStop = r.Stop
		}
		valid = append(valid, r)
	}
	if len(valid) == 0 {
		return nil, nil
	}
	args := []any{owner, folder, maxStop}
	clauses := make([]string, 0, len(valid))
	for _, r := range valid {
		args = append(args, r.Start, r.Stop)
		clauses = append(clauses, fmt.Sprintf("seq_num BETWEEN $%d AND $%d", len(args)-1, len(args)))
	}
	query := `WITH picked AS (
			SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date
			FROM messages
			WHERE owner_email=$1 AND folder=$2
			ORDER BY id ASC
			LIMIT $3
		), ranked AS (
			SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date,
				ROW_NUMBER() OVER (ORDER BY id ASC) AS seq_num
			FROM picked
		)
		SELECT id, owner_email, folder, relpath, flags, size_bytes, internal_date, seq_num
		FROM ranked
		WHERE (` + strings.Join(clauses, " OR ") + `)
		ORDER BY seq_num ASC`
	rows, err := d.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexedMessage
	for rows.Next() {
		var m MessageMeta
		var seq int64
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Flags,
			&m.SizeBytes, &m.InternalDate, &seq); err != nil {
			return nil, err
		}
		out = append(out, IndexedMessage{MessageMeta: m, SeqNum: uint32(seq)})
	}
	return out, rows.Err()
}

// ListFolderMessagesByUIDRanges filters rows by UID ranges while computing each row's
// folder sequence number from the complete ordered folder.
func (d *DB) ListFolderMessagesByUIDRanges(ctx context.Context, owner, folder string, ranges []MessageRange) ([]IndexedMessage, error) {
	if len(ranges) == 0 {
		return nil, nil
	}
	var maxStop int64
	valid := make([]MessageRange, 0, len(ranges))
	for _, r := range ranges {
		if r.Start < 1 || r.Stop < r.Start {
			continue
		}
		if r.Stop > maxStop {
			maxStop = r.Stop
		}
		valid = append(valid, r)
	}
	if len(valid) == 0 {
		return nil, nil
	}
	args := []any{owner, folder, maxStop}
	clauses := make([]string, 0, len(valid))
	for _, r := range valid {
		args = append(args, r.Start, r.Stop)
		clauses = append(clauses, fmt.Sprintf("m.id BETWEEN $%d AND $%d", len(args)-1, len(args)))
	}
	query := `WITH ranked AS (
		SELECT m.id, m.owner_email, m.folder, m.relpath, m.flags, m.size_bytes, m.internal_date,
			ROW_NUMBER() OVER (ORDER BY m.id ASC) AS seq_num
		FROM messages m
		WHERE m.owner_email=$1 AND m.folder=$2 AND m.id <= $3
	)
	SELECT m.id, m.owner_email, m.folder, m.relpath, m.flags, m.size_bytes, m.internal_date, m.seq_num
		FROM ranked m
		WHERE (` + strings.Join(clauses, " OR ") + `)
		ORDER BY m.id ASC`
	rows, err := d.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexedMessage
	for rows.Next() {
		var m MessageMeta
		var seq int64
		if err := rows.Scan(&m.ID, &m.OwnerEmail, &m.Folder, &m.RelPath, &m.Flags,
			&m.SizeBytes, &m.InternalDate, &seq); err != nil {
			return nil, err
		}
		out = append(out, IndexedMessage{MessageMeta: m, SeqNum: uint32(seq)})
	}
	return out, rows.Err()
}

// UpdateFlags applies set/add/del semantics to a message's flag slice.
func (d *DB) UpdateFlags(ctx context.Context, owner, relpath string, current []string, next []string) error {
	_ = current
	_, err := d.Pool.Exec(ctx, `UPDATE messages SET flags=$3 WHERE owner_email=$1 AND relpath=$2`, owner, relpath, next)
	return err
}

// DeleteMessageRow removes metadata after an EXPUNGE.
func (d *DB) DeleteMessageRow(ctx context.Context, owner, relpath string) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM messages WHERE owner_email=$1 AND relpath=$2`, owner, relpath)
	return err
}

// DistinctFolders returns folder names recorded for an owner.
func (d *DB) DistinctFolders(ctx context.Context, owner string) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT name FROM mailboxes WHERE owner_email=$1 ORDER BY name`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
