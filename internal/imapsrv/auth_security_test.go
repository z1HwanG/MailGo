package imapsrv

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestRemoteIPFromAddr(t *testing.T) {
	cases := []struct {
		name string
		addr net.Addr
		want string
	}{
		{name: "nil", addr: nil, want: ""},
		{name: "ipv4", addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 993}, want: "203.0.113.7"},
		{name: "ipv6", addr: &net.TCPAddr{IP: net.ParseIP("2001:db8::1"), Port: 993}, want: "2001:db8::1"},
		{name: "host port", addr: &net.TCPAddr{IP: net.ParseIP("198.51.100.4"), Port: 143}, want: "198.51.100.4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := remoteIPFromAddr(tc.addr); got != tc.want {
				t.Fatalf("remoteIPFromAddr(%v) = %q, want %q", tc.addr, got, tc.want)
			}
		})
	}
}

func TestIMAPLoginAuditUsesPeerIPAndThrottlesPostgres(t *testing.T) {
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
	tag := fmt.Sprintf("imapauth-%d-%d", os.Getpid(), time.Now().UnixNano())
	email := tag + "@example.com"
	ip := fmt.Sprintf("198.51.100.%d", time.Now().UnixNano()%200+1)
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM login_attempts WHERE email=$1 OR ip=$2`, email, ip)
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM users WHERE email=$1`, email)
	}()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, status) VALUES ($1,$2,'active')`,
		email, store.HashPassword("correct-pass")); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	srv := New(config.Config{}, db, &maildir.Store{Root: t.TempDir()}, nil)
	sess := &session{s: srv, remoteIP: ip}

	if err := sess.Login(email, "wrong-pass"); !errors.Is(err, imapserver.ErrAuthFailed) {
		t.Fatalf("wrong pass Login error = %v, want ErrAuthFailed", err)
	}
	var recorded, accountFailures, ipFailures int
	if err := db.Pool.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE email=$1 AND ip=$2 AND result='failed'),
		count(*) FILTER (WHERE email=$1 AND result='failed'),
		count(*) FILTER (WHERE ip=$2 AND result='failed')
		FROM login_attempts`, email, ip).Scan(&recorded, &accountFailures, &ipFailures); err != nil {
		t.Fatalf("query login_attempts: %v", err)
	}
	if recorded != 1 {
		t.Fatalf("IMAP failed login rows with peer ip = %d, want 1", recorded)
	}
	for i := 1; i < 10; i++ {
		if err := db.RecordLoginAttempt(ctx, ip, email, "failed"); err != nil {
			t.Fatalf("seed failure %d: %v", i, err)
		}
	}
	err = sess.Login(email, "correct-pass")
	var imapErr *imap.Error
	if !errors.As(err, &imapErr) || imapErr.Type != imap.StatusResponseTypeNo || imapErr.Code != imap.ResponseCodeUnavailable {
		t.Fatalf("throttled IMAP Login error = %v, want NO [UNAVAILABLE]", err)
	}
}
