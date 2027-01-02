package webapi

import (
	"context"
	"errors"
	"time"

	"github.com/z1HwanG/MailGo/internal/store"
)

// sessionEntry is the resolved session identity used by Webmail handlers.
type sessionEntry struct {
	account   string
	email     string
	isAdmin   bool
	expiresAt time.Time
}

// sessionStore is backed by PostgreSQL in production; tests provide an in-memory fake.
type sessionStore interface {
	createSession(ctx context.Context, account string) (string, error)
	getSession(ctx context.Context, token string) (sessionEntry, bool, error)
	setSessionMailbox(ctx context.Context, token, email string) (bool, error)
	dropSession(ctx context.Context, token string) error
}

var errSessionStoreUnavailable = errors.New("session store unavailable")

type dbSessionStore struct{ db *store.DB }

func newDBSessions(db *store.DB) sessionStore { return dbSessionStore{db: db} }

func (s dbSessionStore) ready() error {
	if s.db == nil || s.db.Pool == nil {
		return errSessionStoreUnavailable
	}
	return nil
}

func (s dbSessionStore) createSession(ctx context.Context, account string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	return s.db.CreateWebSession(ctx, account)
}

func (s dbSessionStore) getSession(ctx context.Context, token string) (sessionEntry, bool, error) {
	if err := s.ready(); err != nil {
		return sessionEntry{}, false, err
	}
	ws, ok, err := s.db.GetWebSession(ctx, token)
	return sessionEntry{account: ws.Account, email: ws.Email, isAdmin: ws.IsAdmin, expiresAt: ws.ExpiresAt}, ok, err
}

func (s dbSessionStore) setSessionMailbox(ctx context.Context, token, email string) (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	return s.db.SetWebSessionMailbox(ctx, token, email)
}

func (s dbSessionStore) dropSession(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if err := s.ready(); err != nil {
		return err
	}
	return s.db.RevokeWebSession(ctx, token)
}
