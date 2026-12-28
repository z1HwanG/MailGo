package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestQuotaAllowsBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name        string
		used        int64
		pending     int64
		message     int64
		quota       int64
		wantAllowed bool
	}{
		{name: "below", used: 2, pending: 3, message: 4, quota: 10, wantAllowed: true},
		{name: "equal", used: 2, pending: 3, message: 5, quota: 10, wantAllowed: true},
		{name: "above", used: 2, pending: 3, message: 6, quota: 10, wantAllowed: false},
		{name: "already over quota", used: 11, message: 0, quota: 10, wantAllowed: false},
		{name: "pending exceeds remaining", used: 2, pending: 9, message: 0, quota: 10, wantAllowed: false},
		{name: "legacy unlimited", used: 100, pending: 100, message: 100, quota: 0, wantAllowed: true},
		{name: "negative message", used: 0, pending: 0, message: -1, quota: 10, wantAllowed: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := quotaAllows(tc.used, tc.pending, tc.message, tc.quota); got != tc.wantAllowed {
				t.Fatalf("quotaAllows(%d, %d, %d, %d) = %v, want %v",
					tc.used, tc.pending, tc.message, tc.quota, got, tc.wantAllowed)
			}
		})
	}
}

func TestQuotaExceededErrorMatchesSentinel(t *testing.T) {
	err := &QuotaExceededError{Recipient: "bob@example.com", MessageBytes: 12, QuotaBytes: 10}
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("QuotaExceededError does not match ErrQuotaExceeded: %v", err)
	}
}

func TestEnqueueWithQuotaPostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	tag := fmt.Sprintf("quota-%d-%d", os.Getpid(), time.Now().UnixNano())
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM outbound_queue WHERE sender LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM users WHERE email LIKE $1`, tag+"%")
	}()

	spoolDir := t.TempDir()
	newUser := func(suffix string, quota, used int64) string {
		t.Helper()
		email := tag + "-" + suffix + "@example.com"
		if _, err := db.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, quota_bytes, used_bytes, status)
			VALUES ($1,$2,$3,$4,'active')`, email, HashPassword("test-pass"), quota, used); err != nil {
			t.Fatalf("insert user %s: %v", email, err)
		}
		return email
	}
	writeSpool := func(name string, messageBytes int64) string {
		t.Helper()
		path := filepath.Join(spoolDir, name)
		if err := os.WriteFile(path, make([]byte, messageBytes), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	enqueue := func(email string, messageBytes int64, name string) error {
		return db.EnqueueWithQuota(ctx, tag+"@example.com", []string{email}, writeSpool(name, messageBytes), messageBytes)
	}

	boundary := newUser("boundary", 10, 0)
	if err := enqueue(boundary, 5, "below.eml"); err != nil {
		t.Fatalf("below quota: %v", err)
	}
	if err := enqueue(boundary, 6, "over-pending.eml"); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("over pending quota error = %v, want ErrQuotaExceeded", err)
	}
	if err := enqueue(boundary, 5, "equal.eml"); err != nil {
		t.Fatalf("equal quota: %v", err)
	}
	if err := enqueue(boundary, 1, "over-total.eml"); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("over total quota error = %v, want ErrQuotaExceeded", err)
	}

	used := newUser("used", 10, 7)
	if err := enqueue(used, 3, "used-equal.eml"); err != nil {
		t.Fatalf("used equal quota: %v", err)
	}
	if err := enqueue(used, 1, "used-over.eml"); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("used over quota error = %v, want ErrQuotaExceeded", err)
	}

	legacy := newUser("legacy", 0, 100)
	if err := enqueue(legacy, 64, "legacy.eml"); err != nil {
		t.Fatalf("legacy unlimited quota: %v", err)
	}

	uppercase := newUser("uppercase", 10, 0)
	uppercasePendingPath := writeSpool("uppercase-pending.eml", 6)
	if _, err := db.Pool.Exec(ctx, `INSERT INTO outbound_queue (sender, recipients, original_recipients, spool_path)
		VALUES ($1,$2,$2,$3)`, tag+"@example.com", []string{strings.ToUpper(uppercase)}, uppercasePendingPath); err != nil {
		t.Fatalf("insert legacy uppercase queue row: %v", err)
	}
	if err := enqueue(uppercase, 5, "uppercase-new.eml"); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("legacy uppercase pending quota error = %v, want ErrQuotaExceeded", err)
	}

	selfOver := newUser("self-over", 9, 0)
	selfOverPath := writeSpool("self-over.eml", 5)
	if err := db.EnqueueWithQuotaWithSentCopy(ctx, selfOver, []string{selfOver}, selfOverPath, 5); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("self-send below two-copy boundary error = %v, want ErrQuotaExceeded", err)
	}
	selfEqual := newUser("self-equal", 10, 0)
	selfEqualPath := writeSpool("self-equal.eml", 5)
	if err := db.EnqueueWithQuotaWithSentCopy(ctx, selfEqual, []string{selfEqual}, selfEqualPath, 5); err != nil {
		t.Fatalf("self-send at two-copy boundary: %v", err)
	}
	selfInbox := newUser("self-inbox", 5, 0)
	selfInboxPath := writeSpool("self-inbox.eml", 5)
	if err := db.EnqueueWithQuota(ctx, selfInbox, []string{selfInbox}, selfInboxPath, 5); err != nil {
		t.Fatalf("single inbox boundary: %v", err)
	}

	concurrent := newUser("concurrent", 10, 0)
	type result struct {
		err error
	}
	concurrentPaths := []string{
		writeSpool("concurrent-0.eml", 6),
		writeSpool("concurrent-1.eml", 6),
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- result{err: db.EnqueueWithQuota(ctx, tag+"@example.com", []string{concurrent}, concurrentPaths[i], 6)}
		}(i)
	}
	wg.Wait()
	close(results)
	successes, quotaFailures := 0, 0
	for result := range results {
		switch {
		case result.err == nil:
			successes++
		case errors.Is(result.err, ErrQuotaExceeded):
			quotaFailures++
		default:
			t.Fatalf("concurrent enqueue error: %v", result.err)
		}
	}
	if successes != 1 || quotaFailures != 1 {
		t.Fatalf("concurrent results: successes=%d quota_failures=%d, want 1 and 1", successes, quotaFailures)
	}
	var queued int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbound_queue
		WHERE NOT done AND $1 = ANY(recipients)`, concurrent).Scan(&queued); err != nil {
		t.Fatalf("count concurrent queue rows: %v", err)
	}
	if queued != 1 {
		t.Fatalf("concurrent queued rows = %d, want 1", queued)
	}
}
