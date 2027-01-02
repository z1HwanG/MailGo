package webapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/z1HwanG/MailGo/internal/store"
)

// SessionStore is a minimal test-only implementation of sessionStore.
type SessionStore struct {
	mu sync.Mutex
	m  map[string]sessionEntry
}

func newSessions() *SessionStore { return &SessionStore{m: make(map[string]sessionEntry)} }

func (s *SessionStore) createSession(_ context.Context, account string) (string, error) {
	return s.create(account, account, false), nil
}

func (s *SessionStore) getSession(_ context.Context, token string) (sessionEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[token]
	return e, ok, nil
}

func (s *SessionStore) setSessionMailbox(_ context.Context, token, email string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[token]
	if !ok {
		return false, nil
	}
	e.email = email
	s.m[token] = e
	return true, nil
}

func (s *SessionStore) dropSession(_ context.Context, token string) error {
	s.mu.Lock()
	delete(s.m, token)
	s.mu.Unlock()
	return nil
}

func (s *SessionStore) create(account, email string, isAdmin bool) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	s.mu.Lock()
	s.m[token] = sessionEntry{account: account, email: email, isAdmin: isAdmin}
	s.mu.Unlock()
	return token
}

func TestSessionStoreFailsClosedWithoutDatabase(t *testing.T) {
	s := &Server{sess: newDBSessions(&store.DB{})}
	h := s.Handler()
	for _, tc := range []struct {
		method, path string
		csrf         bool
	}{
		{http.MethodGet, "/api/me", false},
		{http.MethodPost, "/api/logout", true},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.csrf {
			req.Header.Set("X-Requested-With", "XMLHttpRequest")
		}
		req.AddCookie(&http.Cookie{Name: "session", Value: "test-token"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "test-token") {
			t.Fatalf("%s %s: status=%d body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}
