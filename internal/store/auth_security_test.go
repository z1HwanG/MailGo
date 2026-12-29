package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func openAuthTestDB(t *testing.T) *DB {
	t.Helper()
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
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(db.Close)
	return db
}

func writeAuthTestSpool(t *testing.T, dir, name string, size int) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAuthAuditPostgres(t *testing.T) {
	db := openAuthTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tag := fmt.Sprintf("authaudit-%d-%d", os.Getpid(), time.Now().UnixNano())
	email := tag + "@example.com"
	ip := fmt.Sprintf("198.51.100.%d", time.Now().UnixNano()%200+1)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM login_attempts WHERE email LIKE $1 OR ip=$2`, tag+"%", ip)
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM send_events WHERE account LIKE $1`, tag+"%")
	})

	for i := 0; i < 3; i++ {
		if err := db.RecordLoginAttempt(ctx, ip, email, "failed"); err != nil {
			t.Fatalf("record failed attempt: %v", err)
		}
	}
	if err := db.RecordLoginAttempt(ctx, ip, email, "success"); err != nil {
		t.Fatalf("record success attempt: %v", err)
	}
	if n, err := db.RecentFailedLoginsByAccount(ctx, email, 10*time.Minute); err != nil || n != 3 {
		t.Fatalf("account failures = %d, %v; want 3", n, err)
	}
	if n, err := db.RecentFailedLoginsByIP(ctx, ip, 10*time.Minute); err != nil || n != 3 {
		t.Fatalf("ip failures = %d, %v; want 3", n, err)
	}
	if n, err := db.RecentFailedLoginsByIP(ctx, "", 10*time.Minute); err != nil || n != 0 {
		t.Fatalf("empty ip failures = %d, %v; want 0", n, err)
	}
	var total int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts WHERE email=$1`, email).Scan(&total); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if total != 4 {
		t.Fatalf("audit rows = %d, want 4 (3 failed + 1 success)", total)
	}

	// Oversized identifiers are bounded before they reach the audit index and throttle queries.
	longEmail := email + strings.Repeat("x", 4000)
	if err := db.RecordLoginAttempt(ctx, ip, longEmail, "failed"); err != nil {
		t.Fatalf("record oversized identifier: %v", err)
	}
	if n, err := db.RecentFailedLoginsByAccount(ctx, longEmail, 10*time.Minute); err != nil || n != 1 {
		t.Fatalf("normalized oversized account failures = %d, %v; want 1", n, err)
	}
	var storedLen int
	if err := db.Pool.QueryRow(ctx, `SELECT char_length(email) FROM login_attempts WHERE email LIKE $1 AND result='failed' ORDER BY id DESC LIMIT 1`, tag+"%").Scan(&storedLen); err != nil {
		t.Fatalf("read normalized email length: %v", err)
	}
	if storedLen > maxAuditEmailRunes {
		t.Fatalf("stored audit email length = %d, want <= %d", storedLen, maxAuditEmailRunes)
	}

	// Periodically pruned audit and send-limit rows older than the retention windows are removed.
	if _, err := db.Pool.Exec(ctx, `INSERT INTO login_attempts (created_at, ip, email, result)
		VALUES (now() - interval '40 days', $1, $2, 'failed')`, ip, tag+"-old@example.com"); err != nil {
		t.Fatalf("insert old login attempt: %v", err)
	}
	if _, err := db.Pool.Exec(ctx, `INSERT INTO send_events (created_at, account)
		VALUES (now() - interval '8 days', $1)`, tag+"-send-old@example.com"); err != nil {
		t.Fatalf("insert old send event: %v", err)
	}
	if err := db.PruneAuthSecurityData(ctx); err != nil {
		t.Fatalf("prune auth security data: %v", err)
	}
	var oldAttempts, oldSends int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts WHERE email=$1`, tag+"-old@example.com").Scan(&oldAttempts); err != nil {
		t.Fatalf("count old login attempts: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM send_events WHERE account=$1`, tag+"-send-old@example.com").Scan(&oldSends); err != nil {
		t.Fatalf("count old send events: %v", err)
	}
	if oldAttempts != 0 || oldSends != 0 {
		t.Fatalf("pruned rows remaining: login_attempts=%d send_events=%d, want 0 and 0", oldAttempts, oldSends)
	}
	if n, err := db.RecentFailedLoginsByAccount(ctx, email, 10*time.Minute); err != nil || n != 3 {
		t.Fatalf("recent failures after prune = %d, %v; want 3", n, err)
	}
}

func TestSendLimitCrossProtocolPostgres(t *testing.T) {
	db := openAuthTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tag := fmt.Sprintf("sendlimit-%d-%d", os.Getpid(), time.Now().UnixNano())
	account := tag + "@example.com"
	spoolDir := t.TempDir()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM send_events WHERE account LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM outbound_queue WHERE sender LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM messages WHERE owner_email LIKE $1`, tag+"%")
	})

	// Web enqueue and SMTP mixed local/remote delivery share the same per-account hourly quota.
	err := db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, account, []string{"remote@example.net"},
		writeAuthTestSpool(t, spoolDir, "web-1.eml", 1), 1, 2)
	if err != nil {
		t.Fatalf("web send 1 failed: %v", err)
	}
	rel := "smtp-" + tag
	err = db.CommitDeliveryWithSendLimit(ctx,
		[]DeliveryMessage{{Owner: account, Folder: "Sent", RelPath: rel, Sender: account, Recipients: []string{"local@example.net"}, SizeBytes: 1}},
		&DeliveryEnqueue{Sender: account, Recipients: []string{"remote@example.net"}, SpoolPath: writeAuthTestSpool(t, spoolDir, "smtp-2.eml", 1)},
		account, 2)
	if err != nil {
		t.Fatalf("smtp send 2 failed: %v", err)
	}
	err = db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, account, []string{"remote@example.net"},
		writeAuthTestSpool(t, spoolDir, "web-3.eml", 1), 1, 2)
	var limitErr *SendRateLimitError
	if !errors.As(err, &limitErr) || !errors.Is(err, ErrSendRateLimited) {
		t.Fatalf("third send error = %v, want SendRateLimitError", err)
	}
	if limitErr.Account != account || limitErr.Limit != 2 {
		t.Fatalf("limit error = %+v, want account %s limit 2", limitErr, account)
	}
	var queued, messages int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbound_queue WHERE sender=$1`, account).Scan(&queued); err != nil {
		t.Fatalf("count outbound: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1`, account).Scan(&messages); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if queued != 2 || messages != 1 {
		t.Fatalf("after rejected third send: queued=%d messages=%d, want 2 and 1", queued, messages)
	}
	// A zero limit disables enforcement.
	if err := db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, account, []string{"remote@example.net"},
		writeAuthTestSpool(t, spoolDir, "web-unlimited.eml", 1), 1, 0); err != nil {
		t.Fatalf("disabled limit send failed: %v", err)
	}
}

func TestSendLimitRollbackAndConcurrencyPostgres(t *testing.T) {
	db := openAuthTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tag := fmt.Sprintf("sendconc-%d-%d", os.Getpid(), time.Now().UnixNano())
	quotaAccount := tag + "-quota@example.com"
	concAccount := tag + "-conc@example.com"
	spoolDir := t.TempDir()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, quota_bytes, used_bytes, status)
		VALUES ($1,$2,$3,$4,'active')`, quotaAccount, HashPassword("test-pass"), 1, 0); err != nil {
		t.Fatalf("insert quota user: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM send_events WHERE account LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM outbound_queue WHERE sender LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM messages WHERE owner_email LIKE $1`, tag+"%")
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM users WHERE email LIKE $1`, tag+"%")
	})

	// A quota rejection after the send event insert must roll the event back.
	err := db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, quotaAccount, []string{quotaAccount},
		writeAuthTestSpool(t, spoolDir, "quota-over.eml", 10), 10, 1)
	if !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("over-quota send error = %v, want ErrQuotaExceeded", err)
	}
	var events int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM send_events WHERE account=$1`, quotaAccount).Scan(&events); err != nil {
		t.Fatalf("count rolled back send events: %v", err)
	}
	if events != 0 {
		t.Fatalf("quota rollback left %d send events, want 0", events)
	}
	if err := db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, quotaAccount, []string{quotaAccount},
		writeAuthTestSpool(t, spoolDir, "quota-fit.eml", 0), 0, 1); err != nil {
		t.Fatalf("send after rolled-back quota failure failed: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM send_events WHERE account=$1`, quotaAccount).Scan(&events); err != nil {
		t.Fatalf("count committed send events: %v", err)
	}
	if events != 1 {
		t.Fatalf("committed send events = %d, want 1", events)
	}

	const (
		limit   = 3
		workers = 12
	)
	var successes, limited, smtpSuccess int32
	errs := make(chan error, workers)
	paths := make([]string, workers)
	for i := 0; i < workers; i++ {
		paths[i] = writeAuthTestSpool(t, spoolDir, fmt.Sprintf("conc-%d.eml", i), 1)
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			path := paths[i]
			var sendErr error
			if i%2 == 0 {
				sendErr = db.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, concAccount,
					[]string{"remote@example.net"}, path, 1, limit)
			} else {
				rel := fmt.Sprintf("conc-%d-%s", i, tag)
				sendErr = db.CommitDeliveryWithSendLimit(ctx,
					[]DeliveryMessage{{Owner: concAccount, Folder: "Sent", RelPath: rel, Sender: concAccount, Recipients: []string{"remote@example.net"}, SizeBytes: 1}},
					&DeliveryEnqueue{Sender: concAccount, Recipients: []string{"remote@example.net"}, SpoolPath: path},
					concAccount, limit)
			}
			switch {
			case sendErr == nil:
				atomic.AddInt32(&successes, 1)
				if i%2 != 0 {
					atomic.AddInt32(&smtpSuccess, 1)
				}
			case errors.Is(sendErr, ErrSendRateLimited):
				atomic.AddInt32(&limited, 1)
			default:
				errs <- sendErr
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent send error: %v", err)
	}
	if successes != limit || limited != workers-limit {
		t.Fatalf("concurrent results: successes=%d limited=%d, want %d and %d", successes, limited, limit, workers-limit)
	}
	var queued, messages int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM send_events WHERE account=$1`, concAccount).Scan(&events); err != nil {
		t.Fatalf("count send events: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbound_queue WHERE sender=$1`, concAccount).Scan(&queued); err != nil {
		t.Fatalf("count outbound rows: %v", err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1`, concAccount).Scan(&messages); err != nil {
		t.Fatalf("count message rows: %v", err)
	}
	if events != limit || queued != limit || messages != int(smtpSuccess) {
		t.Fatalf("concurrent persisted state: events=%d queued=%d messages=%d, want %d, %d, %d",
			events, queued, messages, limit, limit, smtpSuccess)
	}
}
