package webapi

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/dkim"
)

func TestSplitRecipientsParsesDisplayNames(t *testing.T) {
	got := splitRecipients("Alice <Alice@Example.com>, bob@example.net; 张三 <zhang@example.org>")
	want := []string{"alice@example.com", "bob@example.net", "zhang@example.org"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitRecipients = %#v, want %#v", got, want)
	}
}

func TestRefreshMaildirFlagsUsesFileFlagsAndKeepsDatabaseFlags(t *testing.T) {
	got := refreshMaildirFlags(
		[]string{`\Answered`, `\Seen`, `\Flagged`},
		[]string{`\Seen`},
	)
	want := []string{`\Answered`, `\Seen`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("refreshMaildirFlags = %v, want %v", got, want)
	}
}

func TestSafeSpoolPath(t *testing.T) {
	dataDir := t.TempDir()
	server := &Server{cfg: config.Config{DataDir: dataDir}}
	valid := filepath.Join(dataDir, "spool", "queued.eml")
	if got, ok := server.safeSpoolPath(valid); !ok || got != filepath.Clean(valid) {
		t.Fatalf("safeSpoolPath(%q) = %q, %v", valid, got, ok)
	}
	outside := filepath.Join(dataDir, "spool", "..", "secret.eml")
	if _, ok := server.safeSpoolPath(outside); ok {
		t.Fatalf("safeSpoolPath accepted path outside spool: %q", outside)
	}
}

func TestValidateRegistrationEmail(t *testing.T) {
	local, domain, err := validateRegistrationEmail("Alice.Wu@Example.COM")
	if err != nil || local != "alice.wu" || domain != "example.com" {
		t.Fatalf("valid email rejected: %q %q %v", local, domain, err)
	}
	for _, bad := range []string{"postmaster@example.com", "ab@example.com", "a..b@example.com", "a b@example.com", "no-at-sign", "user@localhost"} {
		if _, _, err := validateRegistrationEmail(bad); err == nil {
			t.Fatalf("expected %q to be rejected", bad)
		}
	}
}

func TestClientIPUsesConfiguredTrustedProxyHeaders(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
	if got := clientIP(req, trusted); got != "2.2.2.2" {
		t.Fatalf("clientIP should use the proxy-appended XFF entry, got %q", got)
	}
	req.Header.Set("X-Real-IP", "3.3.3.3")
	if got := clientIP(req, trusted); got != "3.3.3.3" {
		t.Fatalf("clientIP should prefer X-Real-IP, got %q", got)
	}
}

func TestClientIPDefaultsToDirectPeer(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
	req.Header.Set("X-Real-IP", "3.3.3.3")
	if got := clientIP(req, nil); got != "10.0.0.1" {
		t.Fatalf("clientIP without trusted proxies = %q, want direct peer address", got)
	}

	req.RemoteAddr = "[::1]:1234"
	req.Header.Set("X-Real-IP", "not-an-ip")
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 2001:db8::7")
	if got := clientIP(req, []netip.Prefix{netip.MustParsePrefix("::1/128")}); got != "2001:db8::7" {
		t.Fatalf("clientIP from configured loopback proxy = %q, want normalized XFF entry", got)
	}
}

func TestClientIPRejectsUntrustedProxyHeaders(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	req.RemoteAddr = "203.0.113.9:1234"
	req.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
	req.Header.Set("X-Real-IP", "3.3.3.3")
	if got := clientIP(req, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}); got != "203.0.113.9" {
		t.Fatalf("clientIP from public peer = %q, want direct peer address", got)
	}
}

func TestValidateRegistrationPassword(t *testing.T) {
	if err := validateRegistrationPassword("abc12345", "alice"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	for _, bad := range []string{"short1", "allletters", "12345678", "alice"} {
		if err := validateRegistrationPassword(bad, "alice"); err == nil {
			t.Fatalf("expected password %q to be rejected", bad)
		}
	}
}

func TestRegLimiterCapsCreatesPerHour(t *testing.T) {
	var l regLimiter
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !l.allowCreate("1.2.3.4", now) {
			t.Fatalf("attempt %d should be allowed", i)
		}
		l.addCreate("1.2.3.4", now)
	}
	if l.allowCreate("1.2.3.4", now) {
		t.Fatal("fourth registration from same IP should be blocked")
	}
	if !l.allowCreate("5.6.7.8", now) {
		t.Fatal("other IP should not be affected")
	}
}

func TestRegLimiterLoginThrottle(t *testing.T) {
	var l regLimiter
	now := time.Now()
	for i := 0; i < 20; i++ {
		if !l.allowLogin("1.2.3.4", now) {
			t.Fatalf("failure %d should still be allowed", i)
		}
		l.addLoginFail("1.2.3.4", now)
	}
	if l.allowLogin("1.2.3.4", now) {
		t.Fatal("21st login attempt should be throttled")
	}
	if !l.allowLogin("5.6.7.8", now) {
		t.Fatal("other IP should not be throttled")
	}
	l.clearLoginFail("1.2.3.4")
	if !l.allowLogin("1.2.3.4", now) {
		t.Fatal("successful login should clear throttle")
	}
}

func TestSessionDropByAccountResetsSwitchedAdmin(t *testing.T) {
	s := newSessions()
	userTok := s.create("user@example.com", "user@example.com", false)
	adminTok := s.create("admin@example.com", "user@example.com", true)
	s.dropByAccount("user@example.com")
	if _, ok := s.get(userTok); ok {
		t.Fatal("deleted user's session must be revoked")
	}
	e, ok := s.get(adminTok)
	if !ok || e.email != "admin@example.com" || !e.isAdmin {
		t.Fatalf("admin session should fall back to own mailbox: %+v ok=%v", e, ok)
	}
}

func TestSessionDropOthersByAccount(t *testing.T) {
	s := newSessions()
	keep := s.create("admin@example.com", "admin@example.com", true)
	other := s.create("admin@example.com", "user@example.com", true)
	userTok := s.create("user@example.com", "user@example.com", false)
	s.dropOthersByAccount("admin@example.com", keep)
	if _, ok := s.get(keep); !ok {
		t.Fatal("current session must stay alive")
	}
	if _, ok := s.get(other); ok {
		t.Fatal("other session of same account must be revoked")
	}
	if _, ok := s.get(userTok); !ok {
		t.Fatal("unrelated account session must not be touched")
	}
}

func TestIsSecureRequestBehindProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://mailgo.internal/login", nil)
	if isSecureRequest(r) {
		t.Fatal("plain HTTP without proxy header must not be marked secure")
	}
	r.Header.Set("X-Forwarded-Proto", "https")
	if !isSecureRequest(r) {
		t.Fatal("X-Forwarded-Proto https should mark request secure")
	}
	r2 := httptest.NewRequest(http.MethodGet, "https://mail.example.com/login", nil)
	if !isSecureRequest(r2) {
		t.Fatal("direct TLS request must be secure")
	}
}

type fakeDNS struct {
	mx   map[string][]*net.MX
	txt  map[string][]string
	host map[string][]string
}

func (f fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if v, ok := f.mx[name]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name}
}

func (f fakeDNS) LookupTXT(_ context.Context, name string) ([]string, error) {
	if v, ok := f.txt[name]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name}
}

func (f fakeDNS) LookupHost(_ context.Context, host string) ([]string, error) {
	if v, ok := f.host[host]; ok {
		return v, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host}
}

func TestCheckDomainDNSPassesWithCompleteRecords(t *testing.T) {
	pemText, txt, err := dkim.GenerateKey(2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	mgr := dkim.NewManager(nil, func(domain string) (string, string, error) {
		return "mailgo", pemText, nil
	})
	s := &Server{
		cfg:  config.Config{Hostname: "mail.example.com"},
		dkim: mgr,
		dns: fakeDNS{
			mx: map[string][]*net.MX{"example.com": {{Host: "mail.example.com.", Pref: 10}}},
			txt: map[string][]string{
				"example.com":                   {"v=spf1 mx ~all"},
				"mailgo._domainkey.example.com": {txt},
				"_dmarc.example.com":            {"v=DMARC1; p=quarantine; rua=mailto:postmaster@example.com"},
			},
			host: map[string][]string{"mail.example.com": {"203.0.113.10"}},
		},
	}
	items := s.checkDomainDNS(context.Background(), "example.com")
	if len(items) != 5 {
		t.Fatalf("expected 5 checks, got %d", len(items))
	}
	for _, it := range items {
		if it.Status != "ok" {
			t.Errorf("check %s: status=%s detail=%s", it.Key, it.Status, it.Detail)
		}
	}
}

func TestCheckDomainDNSReportsMissingRecords(t *testing.T) {
	s := &Server{
		cfg: config.Config{Hostname: "mail.example.com"},
		dns: fakeDNS{mx: map[string][]*net.MX{}, txt: map[string][]string{}, host: map[string][]string{}},
	}
	items := s.checkDomainDNS(context.Background(), "example.com")
	for _, it := range items {
		if it.Status != "fail" {
			t.Errorf("check %s: expected fail, got %s", it.Key, it.Status)
		}
	}
}

func TestDKIMManagerSignsWithDomainKey(t *testing.T) {
	pemText, txt, err := dkim.GenerateKey(2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	mgr := dkim.NewManager(nil, func(domain string) (string, string, error) {
		if domain == "example.com" {
			return "mailgo", pemText, nil
		}
		return "", "", nil
	})
	raw := []byte("From: alice@example.com\r\nTo: bob@example.net\r\nSubject: hi\r\nDate: Mon, 01 Jan 2026 00:00:00 +0000\r\n\r\nhello\r\n")
	signed, err := mgr.Sign(raw, "example.com")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if !strings.Contains(string(signed), "DKIM-Signature:") || !strings.Contains(string(signed), "d=example.com") {
		t.Fatalf("missing DKIM signature header: %s", signed)
	}
	selector, pub, err := mgr.PublicKeyFor("example.com")
	if err != nil || selector != "mailgo" || pub != txt {
		t.Fatalf("PublicKeyFor = %q %q %v", selector, pub, err)
	}
	unsigned, err := mgr.Sign(raw, "other.example")
	if err != nil {
		t.Fatalf("sign other: %v", err)
	}
	if strings.Contains(string(unsigned), "DKIM-Signature:") {
		t.Fatal("domain without a key must not be signed with another domain's key")
	}
}
