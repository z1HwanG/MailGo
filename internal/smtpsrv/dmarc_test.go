package smtpsrv

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/mailauth"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type dmarcTestStore struct {
	durabilityStore
	commits int
}

func (s *dmarcTestStore) CommitDelivery(ctx context.Context, messages []store.DeliveryMessage, outbound *store.DeliveryEnqueue) error {
	s.commits++
	return s.durabilityStore.CommitDelivery(ctx, messages, outbound)
}

func runDMARCData(t *testing.T, enforce, submission bool, from string, result mailauth.Result) (*maildir.Store, *dmarcTestStore, string, int, error) {
	t.Helper()
	mailStore := &maildir.Store{Root: t.TempDir()}
	spoolDir := t.TempDir()
	db := &dmarcTestStore{}
	calls := 0
	srv := &Server{
		cfg:      config.Config{Hostname: "mail.test", DMARCEnforce: enforce},
		db:       db,
		mail:     mailStore,
		spoolDir: spoolDir,
		mailAuthCheck: func(context.Context, []byte, net.IP, string, string) mailauth.Result {
			calls++
			return result
		},
	}
	sess := &session{
		b:        &backend{s: srv, submission: submission},
		isTLS:    true,
		remoteIP: net.ParseIP("203.0.113.9"),
	}
	if submission {
		sess.authed = "alice@example.com"
	}
	if err := sess.Mail(from, nil); err != nil {
		t.Fatalf("Mail: %v", err)
	}
	sess.rcpts = []string{"bob@example.com"}
	err := sess.Data(strings.NewReader("From: Alice <alice@example.com>\r\nTo: bob@example.com\r\nSubject: dmarc\r\n\r\nbody\r\n"))
	return mailStore, db, spoolDir, calls, err
}

func deliveredMessage(t *testing.T, root string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(root, "bob@example.com", "new", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("delivered messages = %v, want 1", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInboundDMARCEnforcement(t *testing.T) {
	rejectFail := mailauth.Result{SPF: "fail", DKIM: "none", DMARC: "fail", DMARCPolicy: "reject", FromDomain: "example.com"}
	passReject := mailauth.Result{SPF: "pass", DKIM: "pass", DMARC: "pass", DMARCPolicy: "reject", FromDomain: "example.com"}
	quarantineFail := mailauth.Result{SPF: "fail", DKIM: "none", DMARC: "fail", DMARCPolicy: "quarantine", FromDomain: "example.com"}
	noneFail := mailauth.Result{SPF: "fail", DKIM: "none", DMARC: "fail", DMARCPolicy: "none", FromDomain: "example.com"}
	tests := []struct {
		name       string
		enforce    bool
		submission bool
		from       string
		result     mailauth.Result
		wantCode   int
		wantAuth   string
	}{
		{"disabled annotates", false, false, "alice@example.com", rejectFail, 0, "dmarc=fail header.from=example.com (p=REJECT)"},
		{"enabled rejects", true, false, "alice@example.com", rejectFail, 550, ""},
		{"empty sender allowed", true, false, "", rejectFail, 0, "dmarc=fail header.from=example.com (p=REJECT)"},
		{"null sender allowed", true, false, "<>", rejectFail, 0, "dmarc=fail header.from=example.com (p=REJECT)"},
		{"pass allowed", true, false, "alice@example.com", passReject, 0, "dmarc=pass header.from=example.com (p=REJECT)"},
		{"quarantine annotates", true, false, "alice@example.com", quarantineFail, 0, "dmarc=fail header.from=example.com (p=QUARANTINE)"},
		{"none annotates", true, false, "alice@example.com", noneFail, 0, "dmarc=fail header.from=example.com (p=NONE)"},
		{"submission unaffected", true, true, "alice@example.com", rejectFail, 0, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mailStore, db, spoolDir, calls, err := runDMARCData(t, tc.enforce, tc.submission, tc.from, tc.result)
			wantCalls := 1
			if tc.submission {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Fatalf("mailauth calls = %d, want %d", calls, wantCalls)
			}
			if tc.wantCode != 0 {
				var smtpErr *smtp.SMTPError
				if !errors.As(err, &smtpErr) || smtpErr.Code != tc.wantCode {
					t.Fatalf("Data() error = %v, want SMTP %d", err, tc.wantCode)
				}
				if db.commits != 0 {
					t.Fatalf("rejected message committed %d deliveries", db.commits)
				}
				if n := countMaildirFiles(t, mailStore.Root); n != 0 {
					t.Fatalf("rejected message wrote %d Maildir files", n)
				}
				if entries, _ := os.ReadDir(spoolDir); len(entries) != 0 {
					t.Fatalf("rejected message left spool files: %v", entries)
				}
				return
			}
			if err != nil {
				t.Fatalf("Data() error = %v, want nil", err)
			}
			if db.commits != 1 {
				t.Fatalf("delivery commits = %d, want 1", db.commits)
			}
			if entries, _ := os.ReadDir(spoolDir); len(entries) != 0 {
				t.Fatalf("accepted local message left spool files: %v", entries)
			}
			if tc.submission {
				return
			}
			msg := deliveredMessage(t, mailStore.Root)
			if !strings.HasPrefix(msg, "Authentication-Results: mail.test;") {
				t.Fatalf("delivered message missing Authentication-Results: %q", strings.SplitN(msg, "\r\n", 2)[0])
			}
			if !strings.Contains(msg, tc.wantAuth) {
				t.Fatalf("delivered Authentication-Results missing %q", tc.wantAuth)
			}
		})
	}
}
