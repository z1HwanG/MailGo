package store

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"sort"
	"time"
)

// MessageMeta is the row representation of a stored message for IMAP.
type MessageMeta struct {
	ID           int64
	OwnerEmail   string
	Folder       string
	RelPath      string
	Sender       string
	Subject      string
	Flags        []string
	SizeBytes    int64
	InternalDate time.Time
}

// EnsureMailbox registers a folder name and assigns a persistent UIDVALIDITY.
func (d *DB) EnsureMailbox(ctx context.Context, owner, folder string) (uint32, error) {
	var v uint32
	err := d.Pool.QueryRow(ctx, `INSERT INTO mailboxes (owner_email, name, uidvalidity)
		VALUES ($1,$2,$3) ON CONFLICT (owner_email, name) DO UPDATE SET name=EXCLUDED.name
		RETURNING uidvalidity`, owner, folder, newUIDValidity()).Scan(&v)
	return v, err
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

// InsertMessageAt stores a message into a named folder and returns its stable UID (row id).
func (d *DB) InsertMessageAt(ctx context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error) {
	if _, err := d.EnsureMailbox(ctx, owner, folder); err != nil {
		return 0, err
	}
	if flags == nil {
		flags = []string{}
	}
	var uid int64
	err := d.Pool.QueryRow(ctx, `INSERT INTO messages (owner_email, folder, relpath, flags, size_bytes)
		VALUES ($1,$2,$3,$4,$5) ON CONFLICT (owner_email, relpath) DO UPDATE SET size_bytes=EXCLUDED.size_bytes
		RETURNING id`, owner, folder, relpath, flags, size).Scan(&uid)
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
