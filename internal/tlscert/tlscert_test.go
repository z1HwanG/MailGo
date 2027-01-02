package tlscert

import (
	"bytes"
	"crypto/tls"
	"log"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/testpki"
)

// handshakeSerial performs a real TLS handshake without SNI and returns the served serial.
func handshakeSerial(t *testing.T, cfg *tls.Config) int64 {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	defer clientConn.Close()
	srv := tls.Server(serverConn, cfg)
	cli := tls.Client(clientConn, &tls.Config{InsecureSkipVerify: true}) // empty ServerName sends no SNI
	done := make(chan error, 1)
	go func() { done <- srv.Handshake() }()
	_ = cli.SetDeadline(time.Now().Add(5 * time.Second))
	if err := cli.Handshake(); err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	certs := cli.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		t.Fatal("handshake returned no peer certificate")
	}
	now := time.Now()
	if now.Before(certs[0].NotBefore) || now.After(certs[0].NotAfter) {
		t.Fatalf("peer certificate not valid now: NotBefore=%v NotAfter=%v", certs[0].NotBefore, certs[0].NotAfter)
	}
	return certs[0].SerialNumber.Int64()
}

func TestReloaderServesUpdatedCertificateOnHandshake(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := testpki.WritePair(t, dir, 1, time.Now().Add(24*time.Hour).Truncate(time.Second))
	r, err := NewWithInterval(certPath, keyPath, ReloadInterval)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.now = func() time.Time { return now }
	cfg := r.TLSConfig()
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion = %x, want TLS 1.2", cfg.MinVersion)
	}
	if got := handshakeSerial(t, cfg); got != 1 {
		t.Fatalf("initial serial = %d, want 1", got)
	}
	initialNotAfter := r.NotAfter()

	expires := time.Now().Add(72 * time.Hour).Truncate(time.Second)
	testpki.WritePair(t, dir, 2, expires)
	now = now.Add(ReloadInterval - time.Second)
	if got := handshakeSerial(t, cfg); got != 1 {
		t.Fatalf("serial within interval = %d, want 1", got)
	}
	now = now.Add(time.Second)
	if got := handshakeSerial(t, cfg); got != 2 {
		t.Fatalf("serial after interval = %d, want 2", got)
	}
	if got := r.NotAfter(); !got.Equal(expires) || got.Equal(initialNotAfter) {
		t.Fatalf("NotAfter = %v, want %v", got, expires)
	}
}

func TestReloaderKeepsLastGoodOnFailureAndRecovers(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := testpki.WritePair(t, dir, 1, time.Now().Add(24*time.Hour).Truncate(time.Second))
	r, err := NewWithInterval(certPath, keyPath, ReloadInterval)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r.now = func() time.Time { return now }
	cfg := r.TLSConfig()
	if got := handshakeSerial(t, cfg); got != 1 {
		t.Fatalf("initial serial = %d, want 1", got)
	}
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	check := func(want int64, msg string) {
		t.Helper()
		now = now.Add(ReloadInterval)
		if got := handshakeSerial(t, cfg); got != want {
			t.Fatalf("%s: serial = %d, want %d", msg, got, want)
		}
	}

	if err := os.WriteFile(certPath, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(1, "corrupt certificate")
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	check(1, "missing key")
	_, otherKey := testpki.WritePair(t, t.TempDir(), 9, time.Now().Add(24*time.Hour).Truncate(time.Second))
	testpki.WritePair(t, dir, 2, time.Now().Add(72*time.Hour).Truncate(time.Second))
	keyBytes, err := os.ReadFile(otherKey)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	check(1, "mismatched key")
	if !strings.Contains(logs.String(), "security: tls certificate reload failed") {
		t.Fatalf("missing security log: %q", logs.String())
	}

	expires := time.Now().Add(72 * time.Hour).Truncate(time.Second)
	testpki.WritePair(t, dir, 2, expires)
	check(2, "recovered pair")
	if got := r.NotAfter(); !got.Equal(expires) {
		t.Fatalf("NotAfter = %v, want %v", got, expires)
	}
	if !strings.Contains(logs.String(), "reload succeeded after failure") {
		t.Fatalf("missing recovery log: %q", logs.String())
	}
}
