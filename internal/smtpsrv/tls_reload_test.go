package smtpsrv

import (
	"crypto/tls"
	"net"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/testpki"
	"github.com/z1HwanG/MailGo/internal/tlscert"
)

func TestSMTPSTARTTLSUsesReloadedCertificate(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := testpki.WritePair(t, dir, 1, time.Now().Add(24*time.Hour).Truncate(time.Second))
	reloader, err := tlscert.NewWithInterval(certPath, keyPath, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{cfg: config.Config{Hostname: "mail.test"}, tlsCfg: reloader.TLSConfig()}
	for _, serial := range []int64{1, 2} {
		if serial == 2 {
			testpki.WritePair(t, dir, serial, time.Now().Add(48*time.Hour).Truncate(time.Second))
		}
		if got := smtpSTARTTLSSerial(t, s); got != serial {
			t.Fatalf("SMTP STARTTLS serial = %d, want %d", got, serial)
		}
	}
}

func smtpSTARTTLSSerial(t *testing.T, s *Server) int64 {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	srv := s.newSMTPServer(false)
	ln := newPipeListener(serverConn)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	defer func() {
		_ = clientConn.Close()
		_ = ln.Close()
		_ = srv.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for SMTP server to stop")
		}
	}()
	_ = clientConn.SetDeadline(time.Now().Add(5 * time.Second))
	client, err := smtp.NewClientStartTLS(clientConn, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Hello("mail.test"); err != nil {
		t.Fatal(err)
	}
	state, ok := client.TLSConnectionState()
	if !ok || len(state.PeerCertificates) == 0 {
		t.Fatal("SMTP STARTTLS returned no peer certificate")
	}
	return state.PeerCertificates[0].SerialNumber.Int64()
}
