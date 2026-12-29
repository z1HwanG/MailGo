package smtpsrv

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type fakeInjectorStore struct {
	quotaErr        error
	quotaCalls      int
	sentQuotaCalls  int
	quotaBytes      int64
	quotaRecipients []string
	sendLimit       int
	enqueueCalls    int
	insertCalls     int
}

func (s *fakeInjectorStore) Enqueue(context.Context, string, []string, string) error {
	s.enqueueCalls++
	return nil
}

func (s *fakeInjectorStore) EnqueueWithQuota(_ context.Context, _ string, recipients []string, _ string, messageBytes int64) error {
	return s.recordQuota(recipients, messageBytes)
}

func (s *fakeInjectorStore) EnqueueWithQuotaWithSentCopy(_ context.Context, _ string, recipients []string, _ string, messageBytes int64) error {
	s.sentQuotaCalls++
	return s.recordQuota(recipients, messageBytes)
}

func (s *fakeInjectorStore) EnqueueWithQuotaWithSentCopyAndSendLimit(_ context.Context, _ string, recipients []string, _ string, messageBytes int64, sendLimit int) error {
	s.sentQuotaCalls++
	s.sendLimit = sendLimit
	return s.recordQuota(recipients, messageBytes)
}

func (s *fakeInjectorStore) recordQuota(recipients []string, messageBytes int64) error {
	s.quotaCalls++
	s.quotaBytes = messageBytes
	s.quotaRecipients = append([]string(nil), recipients...)
	return s.quotaErr
}

func (s *fakeInjectorStore) InsertMessageAt(context.Context, string, string, string, []string, int64) (uint32, error) {
	s.insertCalls++
	return 1, nil
}

func TestDeliverFromWebQuotaFailureDoesNotEnqueueOrSaveSent(t *testing.T) {
	db := &fakeInjectorStore{quotaErr: &store.QuotaExceededError{
		Recipient: "bob@example.com", MessageBytes: 64, QuotaBytes: 32,
	}}
	mailStore := &maildir.Store{Root: t.TempDir()}
	spoolDir := t.TempDir()
	notified := 0
	injector := &Injector{
		Mail: mailStore, DB: db, SpoolDir: spoolDir,
		Notify: func() { notified++ },
	}
	raw := []byte("From: alice@example.com\r\nTo: bob@example.com\r\nSubject: quota\r\n\r\nbody\r\n")

	err := injector.DeliverFromWeb(context.Background(), "alice@example.com", []string{"bob@example.com"}, "Sent", true, true, raw)
	if !errors.Is(err, store.ErrQuotaExceeded) {
		t.Fatalf("DeliverFromWeb error = %v, want ErrQuotaExceeded", err)
	}
	if db.quotaCalls != 1 || db.sentQuotaCalls != 1 || db.quotaBytes != int64(len(raw)) {
		t.Fatalf("quota calls=%d sent-copy calls=%d bytes=%d, want one call with %d bytes",
			db.quotaCalls, db.sentQuotaCalls, db.quotaBytes, len(raw))
	}
	if db.enqueueCalls != 0 || db.insertCalls != 0 || notified != 0 {
		t.Fatalf("quota failure side effects: enqueue=%d sent=%d notified=%d", db.enqueueCalls, db.insertCalls, notified)
	}
	entries, err := os.ReadDir(spoolDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("quota failure left %d spool files", len(entries))
	}
}

func TestSubmitFromWebDoesNotUseWebmailQuotaGate(t *testing.T) {
	db := &fakeInjectorStore{}
	mailStore := &maildir.Store{Root: t.TempDir()}
	injector := &Injector{Mail: mailStore, DB: db, SpoolDir: t.TempDir()}
	raw := []byte("From: alice@example.com\r\nTo: bob@example.com\r\nSubject: submit\r\n\r\nbody\r\n")

	if err := injector.SubmitFromWeb(context.Background(), "alice@example.com", []string{"bob@example.com"}, raw); err != nil {
		t.Fatalf("SubmitFromWeb: %v", err)
	}
	if db.quotaCalls != 0 || db.enqueueCalls != 1 || db.insertCalls != 1 {
		t.Fatalf("SubmitFromWeb calls: quota=%d enqueue=%d sent=%d", db.quotaCalls, db.enqueueCalls, db.insertCalls)
	}
}

func TestDeliverFromWebRequestsSentCopyQuotaAccountingForSelfRecipient(t *testing.T) {
	db := &fakeInjectorStore{}
	injector := &Injector{Mail: &maildir.Store{Root: t.TempDir()}, DB: db, SpoolDir: t.TempDir()}
	raw := []byte("From: bob@example.com\r\nTo: bob@example.com\r\nSubject: self\r\n\r\nbody\r\n")

	err := injector.DeliverFromWeb(
		context.Background(),
		"bob@example.com",
		[]string{"bob@example.com", " Bob@Example.com "},
		"Sent",
		true,
		false,
		raw,
	)
	if err != nil {
		t.Fatalf("DeliverFromWeb: %v", err)
	}
	if db.quotaCalls != 1 || db.sentQuotaCalls != 1 || db.quotaBytes != int64(len(raw)) {
		t.Fatalf("quota calls=%d sent-copy calls=%d bytes=%d, want sent-copy accounting for %d bytes",
			db.quotaCalls, db.sentQuotaCalls, db.quotaBytes, len(raw))
	}
	if len(db.quotaRecipients) != 1 || db.quotaRecipients[0] != "bob@example.com" {
		t.Fatalf("quota recipients = %v, want one deduplicated inbox recipient", db.quotaRecipients)
	}
	if db.insertCalls != 0 {
		t.Fatalf("DeliverFromWeb unexpectedly saved a Sent copy: %d", db.insertCalls)
	}
}

func TestDeliverFromWebWithSendLimitPropagatesLimitAndRollsBackSpool(t *testing.T) {
	db := &fakeInjectorStore{quotaErr: &store.SendRateLimitError{Account: "alice@example.com", Limit: 100}}
	injector := &Injector{Mail: &maildir.Store{Root: t.TempDir()}, DB: db, SpoolDir: t.TempDir()}
	raw := []byte("From: alice@example.com\r\nTo: bob@example.com\r\nSubject: limited\r\n\r\nbody\r\n")
	err := injector.DeliverFromWebWithSendLimit(
		context.Background(), "alice@example.com", []string{"bob@example.com"}, "Sent", true, true, raw, 100,
	)
	if !errors.Is(err, store.ErrSendRateLimited) {
		t.Fatalf("DeliverFromWebWithSendLimit error = %v, want ErrSendRateLimited", err)
	}
	if db.sendLimit != 100 || db.sentQuotaCalls != 1 || db.insertCalls != 0 {
		t.Fatalf("send limit=%d sent-copy calls=%d inserts=%d, want 100, 1, 0", db.sendLimit, db.sentQuotaCalls, db.insertCalls)
	}
	if entries, err := os.ReadDir(injector.SpoolDir); err != nil || len(entries) != 0 {
		t.Fatalf("rate-limited web send left spool files=%d err=%v", len(entries), err)
	}
}
