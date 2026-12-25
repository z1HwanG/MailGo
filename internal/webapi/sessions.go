package webapi

import (
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"
)

type sessionEntry struct {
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

func (s *SessionStore) create(email string, isAdmin bool) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[token] = sessionEntry{email: email, isAdmin: isAdmin, expiresAt: time.Now().Add(7 * 24 * time.Hour)}
	return token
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
