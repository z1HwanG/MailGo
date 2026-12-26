package smtpsrv

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
)

func TestSessionImplementsGoSmtpAuthSession(t *testing.T) {
	// Compile-time assertion is also in server.go; verify runtime interface too.
	var sess smtp.Session = &session{}
	if _, ok := sess.(smtp.AuthSession); !ok {
		t.Fatal("*session does not satisfy smtp.AuthSession at runtime")
	}
}

func TestAuthMechanismsRequireSubmissionAndTLS(t *testing.T) {
	for _, tc := range []struct {
		name       string
		submission bool
		isTLS      bool
		want       []string
	}{
		{name: "port 25 inbound plaintext", submission: false, isTLS: false, want: nil},
		{name: "port 25 inbound over TLS still has no AUTH", submission: false, isTLS: true, want: nil},
		{name: "587 submission before STARTTLS", submission: true, isTLS: false, want: nil},
		{name: "587 submission after STARTTLS", submission: true, isTLS: true, want: []string{sasl.Plain}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &session{b: &backend{submission: tc.submission}, isTLS: tc.isTLS}
			if got := s.AuthMechanisms(); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("AuthMechanisms() = %v, want %v", got, tc.want)
			}
			if len(tc.want) == 0 {
				if _, err := s.Auth(sasl.Plain); !errors.Is(err, smtp.ErrAuthUnsupported) {
					t.Fatalf("Auth(PLAIN) error = %v, want ErrAuthUnsupported", err)
				}
			} else {
				if _, err := s.Auth(sasl.Plain); err != nil {
					t.Fatalf("Auth(PLAIN) on TLS submission failed: %v", err)
				}
				if _, err := s.Auth("LOGIN"); !errors.Is(err, smtp.ErrAuthUnknownMechanism) {
					t.Fatalf("Auth(LOGIN) error = %v, want ErrAuthUnknownMechanism", err)
				}
			}
		})
	}
}

func TestNewSMTPServerNeverAllowsInsecureAuth(t *testing.T) {
	s := &Server{cfg: config.Config{Hostname: "mail.test"}} // tlsCfg nil must still disallow insecure AUTH
	for _, submission := range []bool{false, true} {
		srv := s.newSMTPServer(submission)
		if srv.AllowInsecureAuth {
			t.Fatalf("newSMTPServer(submission=%v) AllowInsecureAuth = true, want false", submission)
		}
		sess, err := srv.Backend.NewSession(nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := sess.(smtp.AuthSession); !ok {
			t.Fatal("NewSession result must implement smtp.AuthSession")
		}
	}
}

func TestAuthPlainServerCredentialFlow(t *testing.T) {
	s := &session{
		b:     &backend{submission: true},
		isTLS: true,
		checkPassword: func(_ context.Context, email, password string) bool {
			return email == "alice@mail.test" && password == "secret-pass"
		},
	}
	saslSrv, err := s.Auth(sasl.Plain)
	if err != nil {
		t.Fatal(err)
	}
	// Without initial response, PLAIN server first emits an empty challenge.
	challenge, done, err := saslSrv.Next(nil)
	if err != nil || done || len(challenge) != 0 {
		t.Fatalf("plain challenge step = (%q, %v, %v), want empty challenge", challenge, done, err)
	}
	if _, done, err := saslSrv.Next([]byte("\x00alice@mail.test\x00secret-pass")); err != nil || !done {
		t.Fatalf("valid PLAIN response failed: done=%v err=%v", done, err)
	}
	if s.authed != "alice@mail.test" {
		t.Fatalf("session authed = %q, want alice@mail.test", s.authed)
	}

	for _, tc := range []struct {
		name string
		resp []byte
	}{
		{name: "wrong password", resp: []byte("\x00alice@mail.test\x00wrong")},
		{name: "mismatched identity", resp: []byte("bob@mail.test\x00alice@mail.test\x00secret-pass")},
		{name: "malformed payload", resp: []byte("bad-payload")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := &session{
				b: &backend{submission: true}, isTLS: true,
				checkPassword: s.checkPassword,
			}
			srv, err := bad.Auth(sasl.Plain)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := srv.Next(tc.resp); err == nil {
				t.Fatal("expected authentication error")
			}
			if bad.authed != "" {
				t.Fatalf("failed auth set authed = %q", bad.authed)
			}
		})
	}
}

func TestTemporarySMTPErrorUses451(t *testing.T) {
	err := temporarySMTPError("test", errors.New("database unavailable"))
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 451 {
		t.Fatalf("temporarySMTPError() = %#v, want SMTP 451", err)
	}
}

func TestWriteSpoolFileDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q-message.eml")
	if err := writeSpoolFile(path, []byte("first")); err != nil {
		t.Fatalf("write first spool: %v", err)
	}
	if err := writeSpoolFile(path, []byte("second")); err == nil {
		t.Fatal("writeSpoolFile unexpectedly overwrote an existing spool")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read spool: %v", err)
	}
	if string(got) != "first" {
		t.Fatalf("spool content = %q, want first", got)
	}
}

func TestUniqueRecipientsNormalizesAndDeduplicates(t *testing.T) {
	got := uniqueRecipients([]string{
		" Alice@Example.com ", "alice@example.com", "BOB@example.net", "",
	})
	want := []string{"alice@example.com", "bob@example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uniqueRecipients = %v, want %v", got, want)
	}
}

func TestDeliverSpoolFileStreamsIntoSentMailbox(t *testing.T) {
	spoolPath := filepath.Join(t.TempDir(), "message.eml")
	raw := []byte("From: alice@example.com\r\nTo: alice@example.com\r\nSubject: local\r\n\r\nlocal body\r\n")
	if err := os.WriteFile(spoolPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	mailStore := &maildir.Store{Root: t.TempDir()}
	rel, size, err := deliverSpoolFile(mailStore, "alice@example.com", "Sent", spoolPath)
	if err != nil {
		t.Fatalf("deliverSpoolFile: %v", err)
	}
	if size != int64(len(raw)) {
		t.Fatalf("size = %d, want %d", size, len(raw))
	}
	rc, err := mailStore.Open("alice@example.com", rel)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("Sent copy = %q, err=%v", got, err)
	}
}
