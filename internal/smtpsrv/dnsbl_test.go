package smtpsrv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
)

type smtpDNSBLResolver struct {
	queries []string
	answers map[string][]net.IP
	fail    map[string]error
	err     error
	block   bool
}

func (r *smtpDNSBLResolver) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	r.queries = append(r.queries, network+" "+host)
	if r.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err := r.fail[host]; err != nil {
		return nil, err
	}
	if r.err != nil {
		return nil, r.err
	}
	if ips, ok := r.answers[host]; ok {
		return ips, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func newDNSBLSession(submission bool, ip net.IP, zones []string, resolver *smtpDNSBLResolver, timeout time.Duration) *session {
	sess := &session{b: &backend{s: &Server{
		cfg:           config.Config{Hostname: "mail.test", DNSBLZones: zones},
		db:            &recordingSMTPStore{locals: map[string]bool{"bob@example.com": true, "carol@example.com": true}},
		dnsblResolver: resolver,
		dnsblTimeout:  timeout,
	}, submission: submission}, isTLS: true, remoteIP: ip}
	if submission {
		sess.authed = "alice@example.com"
	}
	return sess
}

func captureDNSBLLogs(t *testing.T) *bytes.Buffer {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(old) })
	return &logs
}

func ipv4DNSBLHost(zone string) string {
	return fmt.Sprintf("%d.%d.%d.%d.%s.", 9, 113, 0, 203, zone)
}

func TestInboundSMTPDNSBLRejectsListedIPs(t *testing.T) {
	const ipv6 = "1.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.0.8.b.d.0.1.0.0.2"
	ipv4 := ipv4DNSBLHost("bl.example.test")
	tests := []struct {
		name    string
		ip      net.IP
		zones   []string
		answers map[string][]net.IP
		want    []string
	}{
		{"ipv4", net.ParseIP("203.0.113.9"), []string{"bl.example.test"},
			map[string][]net.IP{ipv4: {net.ParseIP("8.8.8.8"), net.ParseIP("127.0.0.2")}},
			[]string{"ip4 " + ipv4}},
		{"ipv4 mapped", net.ParseIP("::ffff:203.0.113.9"), []string{"bl.example.test"},
			map[string][]net.IP{ipv4: {net.ParseIP("127.0.0.2")}},
			[]string{"ip4 " + ipv4}},
		{"ipv6 nibble", net.ParseIP("2001:db8::1"), []string{"first.example.test", "bl.example.test"},
			map[string][]net.IP{ipv6 + ".bl.example.test.": {net.ParseIP("127.0.0.3")}},
			[]string{"ip4 " + ipv6 + ".first.example.test.", "ip4 " + ipv6 + ".bl.example.test."}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &smtpDNSBLResolver{answers: tc.answers}
			err := newDNSBLSession(false, tc.ip, tc.zones, resolver, 0).Mail("alice@example.com", nil)
			var smtpErr *smtp.SMTPError
			if !errors.As(err, &smtpErr) || smtpErr.Code != 550 || !strings.Contains(smtpErr.Message, "bl.example.test") {
				t.Fatalf("Mail() error = %v, want 550 naming bl.example.test", err)
			}
			if strings.Join(resolver.queries, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("queries = %v, want %v", resolver.queries, tc.want)
			}
		})
	}
}

func TestInboundSMTPDNSBLSkipsIneligibleAndDisabled(t *testing.T) {
	tests := []struct {
		name       string
		ip         net.IP
		zones      []string
		submission bool
	}{
		{"disabled", net.ParseIP("203.0.113.9"), nil, false},
		{"loopback", net.ParseIP("127.0.0.1"), []string{"bl.example.test"}, false},
		{"ipv6 loopback", net.ParseIP("::1"), []string{"bl.example.test"}, false},
		{"private", net.ParseIP("10.0.0.1"), []string{"bl.example.test"}, false},
		{"ipv6 private", net.ParseIP("fc00::1"), []string{"bl.example.test"}, false},
		{"multicast", net.ParseIP("224.0.0.1"), []string{"bl.example.test"}, false},
		{"invalid", net.IP{1, 2, 3}, []string{"bl.example.test"}, false},
		{"submission", net.ParseIP("203.0.113.9"), []string{"bl.example.test"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resolver := &smtpDNSBLResolver{answers: map[string][]net.IP{ipv4DNSBLHost("bl.example.test"): {net.ParseIP("127.0.0.2")}}}
			if err := newDNSBLSession(tc.submission, tc.ip, tc.zones, resolver, 0).Mail("alice@example.com", nil); err != nil {
				t.Fatalf("Mail() error = %v, want nil", err)
			}
			if len(resolver.queries) != 0 {
				t.Fatalf("DNSBL queries = %v, want none", resolver.queries)
			}
		})
	}
}

func TestInboundSMTPDNSBLAcceptsNXDOMAINAndQueriesOncePerTransaction(t *testing.T) {
	resolver := &smtpDNSBLResolver{}
	sess := newDNSBLSession(false, net.ParseIP("203.0.113.9"), []string{"bl.example.test"}, resolver, 0)
	if err := sess.Mail("alice@example.com", nil); err != nil {
		t.Fatalf("Mail() error = %v", err)
	}
	for _, to := range []string{"bob@example.com", "carol@example.com"} {
		if err := sess.Rcpt(to, nil); err != nil {
			t.Fatalf("Rcpt(%s) error = %v", to, err)
		}
	}
	if len(resolver.queries) != 1 || resolver.queries[0] != "ip4 "+ipv4DNSBLHost("bl.example.test") {
		t.Fatalf("queries = %v, want one absolute query", resolver.queries)
	}
}

func TestInboundSMTPDNSBLFailsOpenAndLogs(t *testing.T) {
	tests := []struct {
		name     string
		resolver *smtpDNSBLResolver
		zones    []string
		timeout  time.Duration
		wantLog  string
	}{
		{"lookup error", &smtpDNSBLResolver{err: errors.New("dns unavailable")}, nil, 0, "dnsbl lookup failed"},
		{"provider error", &smtpDNSBLResolver{answers: map[string][]net.IP{ipv4DNSBLHost("bl.example.test"): {net.ParseIP("127.255.255.254")}}}, nil, 0, "provider error"},
		{"public answer", &smtpDNSBLResolver{answers: map[string][]net.IP{ipv4DNSBLHost("bl.example.test"): {net.ParseIP("8.8.8.8")}}}, nil, 0, "untrusted answer"},
		{"timeout", &smtpDNSBLResolver{block: true}, []string{"first.example.test", "second.example.test"}, 10 * time.Millisecond, "dnsbl lookup failed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureDNSBLLogs(t)
			zones := tc.zones
			if zones == nil {
				zones = []string{"bl.example.test"}
			}
			start := time.Now()
			if err := newDNSBLSession(false, net.ParseIP("203.0.113.9"), zones, tc.resolver, tc.timeout).Mail("alice@example.com", nil); err != nil {
				t.Fatalf("Mail() error = %v, want fail-open", err)
			}
			if tc.timeout > 0 && time.Since(start) > time.Second {
				t.Fatalf("timeout lookup took %v", time.Since(start))
			}
			if len(tc.resolver.queries) != 1 {
				t.Fatalf("queries = %v, want 1", tc.resolver.queries)
			}
			if !strings.Contains(logs.String(), tc.wantLog) || !strings.Contains(logs.String(), zones[0]) {
				t.Fatalf("log = %q, want %q and zone %s", logs.String(), tc.wantLog, zones[0])
			}
		})
	}
}

func TestInboundSMTPDNSBLContinuesAfterZoneError(t *testing.T) {
	first, second := ipv4DNSBLHost("first.example.test"), ipv4DNSBLHost("second.example.test")
	logs := captureDNSBLLogs(t)
	resolver := &smtpDNSBLResolver{
		fail:    map[string]error{first: errors.New("servfail")},
		answers: map[string][]net.IP{second: {net.ParseIP("127.0.0.2")}},
	}
	err := newDNSBLSession(false, net.ParseIP("203.0.113.9"), []string{"first.example.test", "second.example.test"}, resolver, time.Second).Mail("alice@example.com", nil)
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 550 || !strings.Contains(smtpErr.Message, "second.example.test") || strings.Contains(smtpErr.Message, "first.example.test") {
		t.Fatalf("Mail() error = %v, want 550 naming second.example.test", err)
	}
	if want := []string{"ip4 " + first, "ip4 " + second}; strings.Join(resolver.queries, "|") != strings.Join(want, "|") {
		t.Fatalf("queries = %v, want %v", resolver.queries, want)
	}
	if logText := logs.String(); !strings.Contains(logText, "dnsbl lookup failed ip=203.0.113.9: first.example.test: servfail") {
		t.Fatalf("log = %q, want first-zone anomaly without healthy-zone error label", logText)
	}
}
