package imapsrv

import (
	"bufio"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/testpki"
	"github.com/z1HwanG/MailGo/internal/tlscert"
)

func TestIMAPUsesReloadedCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := testpki.WritePair(t, dir, 1, time.Now().Add(24*time.Hour).Truncate(time.Second))
	reloader, err := tlscert.NewWithInterval(certPath, keyPath, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := New(config.Config{}, nil, nil, reloader.TLSConfig())
	for _, serial := range []int64{1, 2} {
		if serial == 2 {
			testpki.WritePair(t, dir, serial, time.Now().Add(48*time.Hour).Truncate(time.Second))
		}
		for _, implicit := range []bool{false, true} {
			if got := imapHandshakeSerial(t, s, implicit); got != serial {
				t.Fatalf("implicitTLS=%v serial = %d, want %d", implicit, got, serial)
			}
		}
	}
}

func imapHandshakeSerial(t *testing.T, s *Server, implicit bool) int64 {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	ln := &singlePipeListener{conn: serverConn, done: make(chan struct{})}
	var serveLn net.Listener = ln
	if implicit {
		serveLn = tls.NewListener(s.limitListener(ln, true), s.tlsCfg)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.serve(serveLn, implicit)
	}()
	defer func() {
		_ = clientConn.Close()
		_ = serveLn.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for IMAP server to stop")
		}
	}()
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))
	var state tls.ConnectionState
	if implicit {
		tc := tls.Client(clientConn, &tls.Config{InsecureSkipVerify: true})
		if err := tc.Handshake(); err != nil {
			t.Fatal(err)
		}
		state = tc.ConnectionState()
	} else {
		br := bufio.NewReader(clientConn)
		if _, err := br.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(clientConn, "a0 STARTTLS\r\n"); err != nil {
			t.Fatal(err)
		}
		line, err := br.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, "a0 OK") {
			t.Fatalf("STARTTLS response = %q err=%v", line, err)
		}
		tc := tls.Client(clientConn, &tls.Config{InsecureSkipVerify: true})
		if err := tc.Handshake(); err != nil {
			t.Fatal(err)
		}
		state = tc.ConnectionState()
	}
	if len(state.PeerCertificates) == 0 {
		t.Fatal("IMAP handshake returned no peer certificate")
	}
	return state.PeerCertificates[0].SerialNumber.Int64()
}
