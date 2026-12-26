package webapi

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"sync"
	"time"
)

type sessionEntry struct {
	account   string
	email     string
	isAdmin   bool
	expiresAt time.Time
}

// SessionStore keeps short-lived in-memory web sessions (no JWT secret persistence required).
// Restarting the process simply prompts users to log in again; nothing is written to disk.
type SessionStore struct {
	mu sync.Mutex
	m  map[string]sessionEntry
}

func newSessions() *SessionStore { return &SessionStore{m: make(map[string]sessionEntry)} }

func (s *SessionStore) create(account, email string, isAdmin bool) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, e := range s.m {
		if now.After(e.expiresAt) {
			delete(s.m, k)
		}
	}
	s.m[token] = sessionEntry{account: account, email: email, isAdmin: isAdmin, expiresAt: now.Add(7 * 24 * time.Hour)}
	return token
}

func (s *SessionStore) setMailbox(token, email string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.m[token]; ok {
		e.email = email
		s.m[token] = e
	}
}

func (s *SessionStore) get(token string) (sessionEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[token]
	if !ok || time.Now().After(e.expiresAt) {
		if ok {
			delete(s.m, token)
		}
		return sessionEntry{}, false
	}
	return e, true
}

func (s *SessionStore) drop(token string) {
	s.mu.Lock()
	delete(s.m, token)
	s.mu.Unlock()
}

// dropOthersByAccount revokes all sessions of an account except keepToken (the current browser).
func (s *SessionStore) dropOthersByAccount(account, keepToken string) {
	account = strings.ToLower(strings.TrimSpace(account))
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, e := range s.m {
		if token != keepToken && e.account == account {
			delete(s.m, token)
		}
	}
}

// dropByAccount invalidates sessions owned by an account. Admin sessions that were
// switched into the account's mailbox fall back to their own login mailbox.
func (s *SessionStore) dropByAccount(email string) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, e := range s.m {
		if e.account == email {
			delete(s.m, token)
			continue
		}
		if e.email == email && e.account != "" {
			e.email = e.account
			s.m[token] = e
		}
	}
}
