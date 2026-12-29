package smtpsrv

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type loginRecord struct {
	ip, email, result string
}

type rateLimitedStore struct {
	durabilityStore
	locals         map[string]bool
	passwordOK     bool
	failByIP       int
	failByAccount  int
	ipErr          error
	accountErr     error
	recordErr      error
	limitErr       error
	limitedCalls   int
	lastAccount    string
	lastLimit      int
	lastMessages   []store.DeliveryMessage
	lastOutbound   *store.DeliveryEnqueue
	recordedLogins []loginRecord
}

func (s *rateLimitedStore) CheckPassword(context.Context, string, string) bool { return s.passwordOK }

func (s *rateLimitedStore) IsLocalUser(_ context.Context, email string) (bool, error) {
	if s.locals == nil {
		return true, nil
	}
	return s.locals[email], nil
}

func (s *rateLimitedStore) RecentFailedLoginsByIP(context.Context, string, time.Duration) (int, error) {
	return s.failByIP, s.ipErr
}

func (s *rateLimitedStore) RecentFailedLoginsByAccount(context.Context, string, time.Duration) (int, error) {
	return s.failByAccount, s.accountErr
}

func (s *rateLimitedStore) RecordLoginAttempt(_ context.Context, ip, email, result string) error {
	if s.recordErr != nil {
		return s.recordErr
	}
	s.recordedLogins = append(s.recordedLogins, loginRecord{ip: ip, email: email, result: result})
	return nil
}

func (s *rateLimitedStore) CommitDeliveryWithSendLimit(_ context.Context, messages []store.DeliveryMessage, outbound *store.DeliveryEnqueue, account string, limit int) error {
	s.limitedCalls++
	s.lastAccount = account
	s.lastLimit = limit
	s.lastMessages = append([]store.DeliveryMessage(nil), messages...)
	s.lastOutbound = outbound
	return s.limitErr
}

func plainAuth(sess *session, username, password string) error {
	mech, err := sess.Auth("PLAIN")
	if err != nil {
		return err
	}
	_, done, err := mech.Next([]byte("\x00" + username + "\x00" + password))
	if err != nil {
		return err
	}
	if !done {
		return errors.New("plain auth did not finish")
	}
	return nil
}

func newAuthTestSession(store *rateLimitedStore) *session {
	srv := &Server{cfg: config.Config{Hostname: "mail.test"}, db: store}
	return &session{
		b:        &backend{s: srv, submission: true},
		isTLS:    true,
		remoteIP: net.ParseIP("203.0.113.7"),
	}
}

func TestSMTPAuthThrottleAndAudit(t *testing.T) {
	t.Run("ip throttle returns temporary 451", func(t *testing.T) {
		db := &rateLimitedStore{failByIP: 20, passwordOK: true}
		sess := newAuthTestSession(db)
		err := plainAuth(sess, "alice@example.com", "correct")
		var smtpErr *smtp.SMTPError
		if !errors.As(err, &smtpErr) || smtpErr.Code != 451 {
			t.Fatalf("auth error = %v, want SMTP 451", err)
		}
		if len(db.recordedLogins) != 0 || sess.authed != "" {
			t.Fatalf("throttled auth changed state: recorded=%v authed=%q", db.recordedLogins, sess.authed)
		}
	})
	t.Run("account throttle returns temporary 451", func(t *testing.T) {
		db := &rateLimitedStore{failByAccount: 10, passwordOK: true}
		sess := newAuthTestSession(db)
		err := plainAuth(sess, "alice@example.com", "correct")
		var smtpErr *smtp.SMTPError
		if !errors.As(err, &smtpErr) || smtpErr.Code != 451 {
			t.Fatalf("auth error = %v, want SMTP 451", err)
		}
	})
	t.Run("failed auth records peer ip without password", func(t *testing.T) {
		db := &rateLimitedStore{passwordOK: false}
		sess := newAuthTestSession(db)
		err := plainAuth(sess, " Alice@Example.com ", "wrong-secret")
		if err != smtp.ErrAuthFailed {
			t.Fatalf("auth error = %v, want smtp.ErrAuthFailed", err)
		}
		if len(db.recordedLogins) != 1 {
			t.Fatalf("recorded logins = %v, want one failed entry", db.recordedLogins)
		}
		got := db.recordedLogins[0]
		if got.ip != "203.0.113.7" || got.email != "alice@example.com" || got.result != "failed" {
			t.Fatalf("recorded login = %+v", got)
		}
		if strings.Contains(got.email, "secret") || strings.Contains(got.ip, "secret") {
			t.Fatal("audit entry leaked password material")
		}
	})
	t.Run("successful auth records peer ip", func(t *testing.T) {
		db := &rateLimitedStore{passwordOK: true}
		sess := newAuthTestSession(db)
		if err := plainAuth(sess, "Alice@Example.com", "correct"); err != nil {
			t.Fatalf("auth failed: %v", err)
		}
		if sess.authed != "alice@example.com" {
			t.Fatalf("authed = %q, want normalized email", sess.authed)
		}
		if len(db.recordedLogins) != 1 || db.recordedLogins[0].result != "success" || db.recordedLogins[0].ip != "203.0.113.7" {
			t.Fatalf("recorded logins = %+v", db.recordedLogins)
		}
	})
	t.Run("audit write failure does not block valid auth", func(t *testing.T) {
		db := &rateLimitedStore{passwordOK: true, recordErr: errors.New("database unavailable")}
		sess := newAuthTestSession(db)
		if err := plainAuth(sess, "alice@example.com", "correct"); err != nil {
			t.Fatalf("auth should not fail on audit write error: %v", err)
		}
	})
}

func TestSubmissionReturns452WhenSendRateLimited(t *testing.T) {
	mailStore := &maildir.Store{Root: t.TempDir()}
	spoolDir := t.TempDir()
	db := &rateLimitedStore{
		locals:   map[string]bool{"bob@example.com": true},
		limitErr: &store.SendRateLimitError{Account: "alice@example.com", Limit: 100},
	}
	srv := &Server{
		cfg:      config.Config{Hostname: "mail.test", SendLimitPerHour: 100},
		db:       db,
		mail:     mailStore,
		spoolDir: spoolDir,
	}
	sess := &session{
		b:      &backend{s: srv, submission: true},
		isTLS:  true,
		authed: "alice@example.com",
		from:   "alice@example.com",
		rcpts:  []string{"bob@example.com", "remote@example.net"},
	}
	err := sess.Data(strings.NewReader("Subject: limited\r\n\r\nbody\r\n"))
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 452 {
		t.Fatalf("Data() error = %v, want SMTP 452", err)
	}
	if db.limitedCalls != 1 || db.lastAccount != "alice@example.com" || db.lastLimit != 100 {
		t.Fatalf("limited commit calls=%d account=%q limit=%d", db.limitedCalls, db.lastAccount, db.lastLimit)
	}
	if len(db.lastMessages) != 2 || db.lastOutbound == nil || len(db.lastOutbound.Recipients) != 1 {
		t.Fatalf("mixed delivery commit = %d messages, outbound %+v; want Inbox+Sent and remote queue", len(db.lastMessages), db.lastOutbound)
	}
	if n := countMaildirFiles(t, mailStore.Root); n != 0 {
		t.Fatalf("rate-limited submission wrote %d Maildir files", n)
	}
	if entries, _ := filepath.Glob(filepath.Join(spoolDir, "*")); len(entries) != 0 {
		t.Fatalf("rate-limited submission left spool files: %v", entries)
	}
}

func TestSubmissionPassesSendLimitToAtomicCommit(t *testing.T) {
	mailStore := &maildir.Store{Root: t.TempDir()}
	spoolDir := t.TempDir()
	db := &rateLimitedStore{locals: map[string]bool{"bob@example.com": true}}
	srv := &Server{
		cfg:      config.Config{Hostname: "mail.test", SendLimitPerHour: 100},
		db:       db,
		mail:     mailStore,
		spoolDir: spoolDir,
	}
	sess := &session{
		b:      &backend{s: srv, submission: true},
		isTLS:  true,
		authed: "alice@example.com",
		from:   "alice@example.com",
		rcpts:  []string{"bob@example.com", "remote@example.net"},
	}
	if err := sess.Data(strings.NewReader("Subject: ok\r\n\r\nbody\r\n")); err != nil {
		t.Fatalf("Data() error = %v", err)
	}
	if db.limitedCalls != 1 || db.lastAccount != "alice@example.com" || db.lastLimit != 100 {
		t.Fatalf("limited commit calls=%d account=%q limit=%d", db.limitedCalls, db.lastAccount, db.lastLimit)
	}
	if n := countMaildirFiles(t, mailStore.Root); n != 2 {
		t.Fatalf("successful mixed submission wrote %d Maildir files, want Inbox+Sent", n)
	}
	if entries, _ := filepath.Glob(filepath.Join(spoolDir, "*")); len(entries) != 1 {
		t.Fatalf("successful submission spool files = %v, want one outbound spool", entries)
	}
}

func TestSubmissionDisablesSendLimitWhenZero(t *testing.T) {
	db := &rateLimitedStore{locals: map[string]bool{"bob@example.com": true}}
	srv := &Server{
		cfg:      config.Config{Hostname: "mail.test", SendLimitPerHour: 0},
		db:       db,
		mail:     &maildir.Store{Root: t.TempDir()},
		spoolDir: t.TempDir(),
	}
	sess := &session{
		b:      &backend{s: srv, submission: true},
		isTLS:  true,
		authed: "alice@example.com",
		from:   "alice@example.com",
		rcpts:  []string{"bob@example.com"},
	}
	if err := sess.Data(strings.NewReader("Subject: ok\r\n\r\nbody\r\n")); err != nil {
		t.Fatalf("Data() error = %v", err)
	}
	if db.limitedCalls != 0 {
		t.Fatalf("disabled send limit called limited commit %d times, want 0", db.limitedCalls)
	}
}
