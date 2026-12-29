package smtpsrv

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type durabilityStore struct {
	commitErr error
}

func (s *durabilityStore) CheckPassword(context.Context, string, string) bool { return true }

func (s *durabilityStore) IsLocalUser(context.Context, string) (bool, error) { return true, nil }

func (s *durabilityStore) CommitDelivery(context.Context, []store.DeliveryMessage, *store.DeliveryEnqueue) error {
	return s.commitErr
}

func countMaildirFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk maildir: %v", err)
	}
	return n
}

func runSubmissionData(t *testing.T, commitErr error) (*maildir.Store, string, error) {
	t.Helper()
	mailStore := &maildir.Store{Root: t.TempDir()}
	spoolDir := t.TempDir()
	srv := &Server{
		cfg:      configForTest(),
		db:       &durabilityStore{commitErr: commitErr},
		mail:     mailStore,
		spoolDir: spoolDir,
	}
	sess := &session{
		b:      &backend{s: srv, submission: true},
		isTLS:  true,
		authed: "alice@example.com",
		from:   "alice@example.com",
		rcpts:  []string{"bob@example.com"},
	}
	raw := "From: alice@example.com\r\nTo: bob@example.com\r\nSubject: durability\r\n\r\nbody\r\n"
	return mailStore, spoolDir, sess.Data(strings.NewReader(raw))
}

func TestAcceptedMessageStoredBeforeCommitFailureReturns451(t *testing.T) {
	mailStore, spoolDir, err := runSubmissionData(t, errors.New("database unavailable"))
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 451 {
		t.Fatalf("Data() error = %v, want SMTP 451", err)
	}
	if n := countMaildirFiles(t, mailStore.Root); n != 0 {
		t.Fatalf("commit failure left %d Maildir files, want 0 orphans", n)
	}
	if entries, _ := filepath.Glob(filepath.Join(spoolDir, "*")); len(entries) != 0 {
		t.Fatalf("commit failure left spool files: %v", entries)
	}
}

func TestCommitSuccessKeepsDeliveredFiles(t *testing.T) {
	mailStore, _, err := runSubmissionData(t, nil)
	if err != nil {
		t.Fatalf("Data() error = %v, want nil", err)
	}
	if n := countMaildirFiles(t, mailStore.Root); n == 0 {
		t.Fatal("successful commit persisted no Maildir files")
	}
}

func configForTest() config.Config { return config.Config{Hostname: "mail.test"} }
