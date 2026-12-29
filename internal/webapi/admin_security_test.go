package webapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/z1HwanG/MailGo/internal/config"
)

func TestAdminTokenRotationAcceptsMultipleTokens(t *testing.T) {
	s := &Server{cfg: config.Config{AdminTokens: []string{"old-token", "new-token"}}, sess: newSessions()}
	for _, token := range []string{"old-token", "new-token"} {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/stats", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if !s.hasAdminToken(req) {
			t.Fatalf("token %q should be accepted", token)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/stats", nil)
	req.Header.Set("Authorization", "Bearer removed-token")
	if s.hasAdminToken(req) {
		t.Fatal("removed token must be rejected")
	}
}

func TestAdminAllowIPsBlocksAndAllows(t *testing.T) {
	prefix := netip.MustParsePrefix("10.0.0.0/8")
	s := &Server{cfg: config.Config{AdminTokens: []string{"tok"}, AdminAllowIPs: []netip.Prefix{prefix}}, sess: newSessions()}
	handler := s.admin(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	cases := []struct {
		remote string
		want   int
	}{
		{remote: "10.1.2.3:1234", want: http.StatusNoContent},
		{remote: "192.0.2.10:1234", want: http.StatusForbidden},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/admin/stats", nil)
		req.RemoteAddr = tc.remote
		req.Header.Set("Authorization", "Bearer tok")
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("remote %s: status = %d, want %d", tc.remote, rec.Code, tc.want)
		}
	}
}

func TestAdminAllowIPsUsesConfiguredTrustedProxy(t *testing.T) {
	prefix := netip.MustParsePrefix("10.0.0.0/8")
	trustedProxy := netip.MustParsePrefix("127.0.0.0/8")
	s := &Server{cfg: config.Config{
		AdminTokens:    []string{"tok"},
		AdminAllowIPs:  []netip.Prefix{prefix},
		TrustedProxies: []netip.Prefix{trustedProxy},
	}, sess: newSessions()}
	handler := s.admin(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/api/admin/stats", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Real-IP", "10.1.2.3")
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("trusted proxy status = %d, want 204 (admin allowlist saw real client IP)", rec.Code)
	}

	direct := &Server{cfg: config.Config{AdminTokens: []string{"tok"}, AdminAllowIPs: []netip.Prefix{prefix}}, sess: newSessions()}
	directHandler := direct.admin(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	req = httptest.NewRequest(http.MethodGet, "/api/admin/stats", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Real-IP", "10.1.2.3")
	req.Header.Set("Authorization", "Bearer tok")
	rec = httptest.NewRecorder()
	directHandler(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("untrusted forwarded header status = %d, want 403 (proxy peer itself is not allowlisted)", rec.Code)
	}
}
