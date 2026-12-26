package webapi

import (
	"context"
	"net"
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
