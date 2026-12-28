package store

import (
	"context"
	"encoding/json"
	"io"
)

type messageFlagRecord struct {
	OwnerEmail string   `json:"owner_email"`
	RelPath    string   `json:"relpath"`
	Flags      []string `json:"flags"`
}

// WriteMessageFlagsJSONL writes compact persisted flag metadata without buffering all rows.
func (d *DB) WriteMessageFlagsJSONL(ctx context.Context, w io.Writer) error {
	rows, err := d.Pool.Query(ctx, `SELECT owner_email, relpath, flags FROM messages ORDER BY owner_email, relpath`)
	if err != nil {
		return err
	}
	defer rows.Close()
	enc := json.NewEncoder(w)
	for rows.Next() {
		var row messageFlagRecord
		if err := rows.Scan(&row.OwnerEmail, &row.RelPath, &row.Flags); err != nil {
			return err
		}
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return rows.Err()
}
