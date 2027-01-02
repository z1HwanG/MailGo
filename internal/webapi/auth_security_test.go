package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/smtpsrv"
	"github.com/z1HwanG/MailGo/internal/store"
)

type rateLimitedInjectorStore struct {
	calls int
}

func (s *rateLimitedInjectorStore) Enqueue(context.Context, string, []string, string) error {
	return nil
}

func (s *rateLimitedInjectorStore) EnqueueWithQuota(context.Context, string, []string, string, int64) error {
	return nil
}

func (s *rateLimitedInjectorStore) EnqueueWithQuotaWithSentCopy(context.Context, string, []string, string, int64) error {
	return nil
}

func (s *rateLimitedInjectorStore) EnqueueWithQuotaWithSentCopyAndSendLimit(context.Context, string, []string, string, int64, int) error {
	s.calls++
	return &store.SendRateLimitError{Account: "alice@example.com", Limit: 100}
}

func (s *rateLimitedInjectorStore) InsertMessageAt(context.Context, string, string, string, []string, int64) (uint32, error) {
	return 1, nil
}

func TestSendRateLimitedReturns429BeforeDraftDelete(t *testing.T) {
	// s.db is intentionally nil: if the handler reached deleteDraftByID after a rate-limit
	// rejection (draft_id=5), this test would panic instead of preserving the draft.
	db := &rateLimitedInjectorStore{}
	sess := newSessions()
	srv := &Server{
		cfg:  config.Config{SendLimitPerHour: 100},
		sess: sess,
		inject: &smtpsrv.Injector{
			Mail:     &maildir.Store{Root: t.TempDir()},
			DB:       db,
			SpoolDir: t.TempDir(),
		},
	}
	token := sess.create("alice@example.com", "alice@example.com", false)
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(
		`{"to":["bob@example.net"],"subject":"limit","text":"body","draft_id":5}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "session", Value: token})
	rec := httptest.NewRecorder()

	srv.send(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("send status = %d, want 429; body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.Contains(body["error"], "上限") {
		t.Fatalf("error message = %q, want clear rate-limit message", body["error"])
	}
	if db.calls != 1 {
		t.Fatalf("limited enqueue calls = %d, want 1", db.calls)
	}
}

func TestLoginDBThrottleAndAuditPostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := store.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	tag := "webauth-" + time.Now().Format("20060102150405.000000000")
	throttledEmail := tag + "-throttled@example.com"
	auditEmail := tag + "-audit@example.com"
	suffix := 201 + int(time.Now().UnixNano()%50)
	ip := fmt.Sprintf("198.51.100.%d", suffix)
	ip2 := fmt.Sprintf("198.51.100.%d", 201+(suffix-201+1)%50)
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM login_attempts WHERE email LIKE $1 OR ip IN ($2,$3)`, tag+"%", ip, ip2)
	}()
	for i := 0; i < 10; i++ {
		if err := db.RecordLoginAttempt(ctx, ip, throttledEmail, "failed"); err != nil {
			t.Fatalf("seed failed attempt %d: %v", i, err)
		}
	}
	srv := &Server{
		db:   db,
		sess: newSessions(),
		cfg:  config.Config{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}},
	}
	login := func(email, ip, peer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/login",
			strings.NewReader(`{"email":"`+email+`","password":"wrong-pass"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = peer
		req.Header.Set("X-Real-IP", ip)
		rec := httptest.NewRecorder()
		srv.login(rec, req)
		return rec
	}
	if rec := login(throttledEmail, ip, "10.0.0.1:1234"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled login status = %d, want 429; body=%s", rec.Code, rec.Body.String())
	}
	if rec := login(auditEmail, ip2, "10.0.0.1:1234"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("failed login status = %d, want 401; body=%s", rec.Code, rec.Body.String())
	}
	var audited int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM login_attempts
		WHERE email=$1 AND ip=$2 AND result='failed'`, auditEmail, ip2).Scan(&audited); err != nil {
		t.Fatalf("query login audit: %v", err)
	}
	if audited != 1 {
		t.Fatalf("web login audit rows = %d, want 1 with trusted client ip", audited)
	}
}
