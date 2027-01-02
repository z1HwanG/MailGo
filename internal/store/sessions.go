package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const webSessionTTL = 7 * 24 * time.Hour

// WebSession is the resolved state of a persistent Webmail session.
type WebSession struct {
	Account   string
	Email     string
	IsAdmin   bool
	ExpiresAt time.Time
}

var (
	ErrSessionAccountUnavailable = errors.New("session account is unavailable")
	ErrSessionMailboxUnavailable = errors.New("session mailbox is unavailable")
	ErrSessionNotAdmin           = errors.New("session account is not an administrator")
)

func normalizeSessionEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func sessionTokenHash(token string) []byte { sum := sha256.Sum256([]byte(token)); return sum[:] }

// CreateWebSession creates a 7-day session for an active account and returns the raw token.
func (d *DB) CreateWebSession(ctx context.Context, account string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	tag, err := d.Pool.Exec(ctx, `INSERT INTO web_sessions (token_hash, user_id, expires_at)
		SELECT $1, id, now() + ($2 * interval '1 second')
		FROM users WHERE email=$3 AND status='active'`,
		sessionTokenHash(token), webSessionTTL.Seconds(), normalizeSessionEmail(account))
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", ErrSessionAccountUnavailable
	}
	return token, nil
}

// GetWebSession resolves a token using current status and admin permission.
func (d *DB) GetWebSession(ctx context.Context, token string) (WebSession, bool, error) {
	if token == "" {
		return WebSession{}, false, nil
	}
	var session WebSession
	err := d.Pool.QueryRow(ctx, `SELECT u.email, u.is_admin,
			CASE WHEN u.is_admin THEN COALESCE(sel.email, u.email) ELSE u.email END,
			ws.expires_at
		FROM web_sessions ws
		JOIN users u ON u.id = ws.user_id
		LEFT JOIN users sel ON sel.id = ws.selected_user_id AND sel.status = 'active'
		WHERE ws.token_hash = $1 AND ws.revoked_at IS NULL
		  AND ws.expires_at > now() AND u.status = 'active'`,
		sessionTokenHash(token)).Scan(&session.Account, &session.IsAdmin, &session.Email, &session.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebSession{}, false, nil
	}
	if err != nil {
		return WebSession{}, false, err
	}
	return session, true, nil
}

// SetWebSessionMailbox switches an active admin session to another active account.
func (d *DB) SetWebSessionMailbox(ctx context.Context, token, email string) (bool, error) {
	email = normalizeSessionEmail(email)
	if token == "" || email == "" {
		return false, nil
	}
	hash := sessionTokenHash(token)
	var account string
	var isAdmin bool
	err := d.Pool.QueryRow(ctx, `SELECT u.email, u.is_admin
		FROM web_sessions ws JOIN users u ON u.id = ws.user_id
		WHERE ws.token_hash = $1 AND ws.revoked_at IS NULL
		  AND ws.expires_at > now() AND u.status = 'active'`, hash).Scan(&account, &isAdmin)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !isAdmin {
		return false, ErrSessionNotAdmin
	}
	if email == account {
		tag, err := d.Pool.Exec(ctx, `UPDATE web_sessions ws SET selected_user_id=NULL
			FROM users u WHERE ws.token_hash=$1 AND ws.user_id=u.id AND u.is_admin
			  AND u.status='active' AND ws.revoked_at IS NULL AND ws.expires_at > now()`, hash)
		return err == nil && tag.RowsAffected() > 0, err
	}
	var targetID int
	err = d.Pool.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND status='active'`, email).Scan(&targetID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrSessionMailboxUnavailable
	}
	if err != nil {
		return false, err
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE web_sessions ws SET selected_user_id=$2
		FROM users u, users target
		WHERE ws.token_hash=$1 AND ws.user_id=u.id AND u.is_admin AND u.status='active'
		  AND target.id=$2 AND target.status='active'
		  AND ws.revoked_at IS NULL AND ws.expires_at > now()`, hash, targetID)
	return err == nil && tag.RowsAffected() > 0, err
}

// RevokeWebSession marks a session revoked; repeated revocation is idempotent.
func (d *DB) RevokeWebSession(ctx context.Context, token string) error {
	_, err := d.Pool.Exec(ctx, `UPDATE web_sessions
		SET revoked_at = COALESCE(revoked_at, now()) WHERE token_hash=$1`, sessionTokenHash(token))
	return err
}

// RevokeOtherWebSessions revokes all sessions of account except keepToken.
func (d *DB) RevokeOtherWebSessions(ctx context.Context, account, keepToken string) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		return revokeOtherWebSessionsTx(ctx, tx, account, keepToken)
	})
}

func revokeOtherWebSessionsTx(ctx context.Context, tx pgx.Tx, account, keepToken string) error {
	account = normalizeSessionEmail(account)
	var keepHash []byte
	if keepToken != "" {
		keepHash = sessionTokenHash(keepToken)
	}
	_, err := tx.Exec(ctx, `UPDATE web_sessions ws
		SET revoked_at = COALESCE(ws.revoked_at, now())
		FROM users u
		WHERE ws.user_id = u.id AND u.email = $1 AND ws.revoked_at IS NULL
		  AND ($2::bytea IS NULL OR ws.token_hash <> $2)`, account, keepHash)
	return err
}

// RevokeWebSessionsByAccount revokes an account's sessions and resets admin mailbox selections.
func (d *DB) RevokeWebSessionsByAccount(ctx context.Context, email string) error {
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		return revokeWebSessionsByAccountTx(ctx, tx, email)
	})
}

// revokeWebSessionsByAccountTx is transaction-scoped so later password, permission, or
// status updates can revoke sessions atomically with the user-row change.
func revokeWebSessionsByAccountTx(ctx context.Context, tx pgx.Tx, email string) error {
	email = normalizeSessionEmail(email)
	var userID int
	err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE web_sessions
		SET revoked_at = COALESCE(revoked_at, now())
		WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE web_sessions SET selected_user_id=NULL WHERE selected_user_id=$1`, userID)
	return err
}
