package store

import (
	"context"
	"errors"
)

// CheckUserCredentials returns isAdmin and error when credentials do not match.
func (d *DB) CheckUserCredentials(ctx context.Context, email, password string) (bool, error) {
	var hash string
	var isAdmin bool
	err := d.Pool.QueryRow(ctx, `SELECT password_hash, is_admin FROM users WHERE email=$1`, email).Scan(&hash, &isAdmin)
	if err != nil || !verifyPassword(hash, password) {
		return false, errors.New("invalid credentials")
	}
	return isAdmin, nil
}

// DeleteFolderMessages removes all rows of a folder (used during full restore).
func (d *DB) ClearMessages(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `DELETE FROM messages`)
	return err
}

// RestoreCoreRows re-inserts exported domains and users from a backup archive.
func (d *DB) RestoreCoreRows(ctx context.Context, rows map[string][]map[string]any) error {
	for _, u := range rows["users"] {
		email, _ := u["email"].(string)
		hash, _ := u["password_hash"].(string)
		isAdmin, _ := u["is_admin"].(bool)
		if email == "" || hash == "" {
			continue
		}
		if _, err := d.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin) VALUES ($1,$2,$3)
			ON CONFLICT (email) DO UPDATE SET password_hash=EXCLUDED.password_hash, is_admin=EXCLUDED.is_admin`, email, hash, isAdmin); err != nil {
			return err
		}
	}
	for _, dom := range rows["domains"] {
		name, _ := dom["name"].(string)
		if name == "" {
			continue
		}
		if _, err := d.Pool.Exec(ctx, `INSERT INTO domains (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name); err != nil {
			return err
		}
	}
	return nil
}
