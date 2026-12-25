package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStaticPagesAndAuthGuard(t *testing.T) {
	s := &Server{sess: newSessions()}
	mux := s.Handler()
	for _, tc := range []struct{ path, wantSub string }{
		{"/", "MailGO"},
		{"/app.js", "doLogin"},
		{"/style.css", ".login-card"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantSub) {
			t.Fatalf("GET %s: status=%d body_missing=%v", tc.path, rec.Code, !strings.Contains(rec.Body.String(), tc.wantSub))
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/messages", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/messages, got %d", rec.Code)
	}
}
