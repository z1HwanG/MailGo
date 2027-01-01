package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/config"
)

func TestContentSecurityPolicyCoversUIAPIAndAdmin(t *testing.T) {
	s := &Server{cfg: config.Config{AdminTokens: []string{"admin-token"}}, sess: newSessions()}
	handler := s.Handler()

	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{path: "/", want: http.StatusOK},
		{path: "/app.js", want: http.StatusOK},
		{path: "/style.css", want: http.StatusOK},
		{path: "/icon.svg", want: http.StatusOK},
		{path: "/api/version", want: http.StatusOK},
		{path: "/api/admin/stats", want: http.StatusUnauthorized},
		{path: "/healthz", want: http.StatusOK},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("GET %s: status = %d, want %d", tc.path, rec.Code, tc.want)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
			t.Fatalf("GET %s CSP = %q, want %q", tc.path, got, contentSecurityPolicy)
		}
	}
}

func TestContentSecurityPolicyDirectives(t *testing.T) {
	directives := parseCSPDirectives(contentSecurityPolicy)
	assertValues := func(directive string, want ...string) {
		t.Helper()
		if got := directives[directive]; strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("%s = %q, want %q", directive, got, want)
		}
	}

	assertValues("default-src", "'none'")
	assertValues("script-src", "'self'")
	assertValues("style-src", "'self'", "'unsafe-inline'")
	assertValues("img-src", "'self'", "data:", "https:", "http:")
	assertValues("font-src", "'self'", "data:")
	assertValues("connect-src", "'self'")
	assertValues("frame-src", "'self'")
	assertValues("frame-ancestors", "'self'")
	assertValues("object-src", "'none'")
	assertValues("base-uri", "'none'")
	assertValues("form-action", "'self'")
}

func parseCSPDirectives(policy string) map[string][]string {
	directives := map[string][]string{}
	for _, directive := range strings.Split(policy, ";") {
		fields := strings.Fields(strings.TrimSpace(directive))
		if len(fields) == 0 {
			continue
		}
		directives[fields[0]] = fields[1:]
	}
	return directives
}
