package mailauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/dkim"
)

type fakeResolver struct {
	txt map[string][]string
	ip  map[string][]net.IP
	mx  map[string][]*net.MX
}

func (f fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	if values, ok := f.txt[strings.ToLower(name)]; ok {
		return values, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func (f fakeResolver) LookupIP(_ context.Context, _, host string) ([]net.IP, error) {
	if values, ok := f.ip[strings.ToLower(host)]; ok {
		return values, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func (f fakeResolver) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if values, ok := f.mx[strings.ToLower(name)]; ok {
		return values, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func TestSPFAndDMARC(t *testing.T) {
	resolver := fakeResolver{
		txt: map[string][]string{
			"example.com":        {"v=spf1 ip4:192.0.2.0/24 include:_spf.example.net ~all"},
			"_spf.example.net":   {"v=spf1 ip4:198.51.100.10 -all"},
			"_dmarc.example.com": {"v=DMARC1; p=reject; adkim=r; aspf=r"},
			"_dmarc.example.net": {"v=DMARC1; p=none"},
		},
	}
	raw := []byte("From: Alice <alice@example.com>\r\nTo: bob@example.net\r\nSubject: hi\r\n\r\nhello\r\n")
	ctx := context.Background()

	pass := CheckWithResolver(ctx, resolver, raw, net.ParseIP("192.0.2.5"), "mx.example.com", "alice@example.com")
	if pass.SPF != "pass" {
		t.Fatalf("expected spf pass, got %+v", pass)
	}
	if pass.DKIM != "none" {
		t.Fatalf("expected dkim none, got %+v", pass)
	}
	if pass.DMARC != "pass" || pass.DMARCPolicy != "reject" {
		t.Fatalf("expected dmarc pass via aligned spf, got %+v", pass)
	}

	fail := CheckWithResolver(ctx, resolver, raw, net.ParseIP("203.0.113.9"), "mx.example.com", "alice@example.com")
	if fail.SPF != "softfail" {
		t.Fatalf("expected spf softfail, got %+v", fail)
	}
	if fail.DMARC != "fail" || fail.DMARCPolicy != "reject" {
		t.Fatalf("expected dmarc fail, got %+v", fail)
	}
	if !strings.Contains(fail.Header("mailgo.example"), "dmarc=fail") {
		t.Fatalf("unexpected auth header: %s", fail.Header("mailgo.example"))
	}
}

func TestResultRejectsDMARC(t *testing.T) {
	tests := []struct {
		name   string
		result Result
		sender string
		want   bool
	}{
		{"reject failure", Result{DMARC: "fail", DMARCPolicy: "reject"}, "alice@example.com", true},
		{"case insensitive", Result{DMARC: "FAIL", DMARCPolicy: "Reject"}, "alice@example.com", true},
		{"empty sender", Result{DMARC: "fail", DMARCPolicy: "reject"}, "", false},
		{"null sender", Result{DMARC: "fail", DMARCPolicy: "reject"}, "<>", false},
		{"quarantine", Result{DMARC: "fail", DMARCPolicy: "quarantine"}, "alice@example.com", false},
		{"none policy", Result{DMARC: "fail", DMARCPolicy: "none"}, "alice@example.com", false},
		{"dmarc pass", Result{DMARC: "pass", DMARCPolicy: "reject"}, "alice@example.com", false},
		{"temperror", Result{DMARC: "temperror"}, "alice@example.com", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.result.RejectsDMARC(tc.sender); got != tc.want {
				t.Fatalf("RejectsDMARC(%q) = %v, want %v (result=%+v)", tc.sender, got, tc.want, tc.result)
			}
		})
	}
}

func TestDKIMVerificationAndTamper(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "dkim.pem")
	pemData := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyPath, pemData, 0o600); err != nil {
		t.Fatal(err)
	}
	signer, err := dkim.LoadSigner(keyPath, "example.com", "sel")
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Alice <alice@example.com>\r\nTo: bob@example.net\r\nSubject: signed\r\nDate: Mon, 25 Dec 2026 00:00:00 +0000\r\n\r\nhello world\r\n")
	signed, err := signer.Sign(raw, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	resolver := fakeResolver{
		txt: map[string][]string{
			"sel._domainkey.example.com": {"v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der)},
			"example.com":                {"v=spf1 ip4:192.0.2.0/24 -all"},
			"_dmarc.example.com":         {"v=DMARC1; p=reject"},
		},
	}
	ctx := context.Background()
	ok := CheckWithResolver(ctx, resolver, signed, net.ParseIP("192.0.2.5"), "mx.example.com", "alice@example.com")
	if ok.DKIM != "pass" || ok.DKIMDomain != "example.com" {
		t.Fatalf("expected dkim pass, got %+v", ok)
	}
	if ok.DMARC != "pass" {
		t.Fatalf("expected dmarc pass, got %+v", ok)
	}
	annotated := Annotate(signed, ok, "mailgo.example")
	if !strings.HasPrefix(string(annotated), "Authentication-Results: mailgo.example; spf=pass") {
		t.Fatalf("unexpected annotation: %s", strings.SplitN(string(annotated), "\r\n", 2)[0])
	}

	tampered := strings.Replace(string(signed), "hello world", "hello evil!", 1)
	bad := CheckWithResolver(ctx, resolver, []byte(tampered), net.ParseIP("192.0.2.5"), "mx.example.com", "alice@example.com")
	if bad.DKIM != "fail" {
		t.Fatalf("expected tampered dkim fail, got %+v", bad)
	}
}
