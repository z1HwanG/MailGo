package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSessionStorePostgres(t *testing.T) {
	db := openAuthTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	must := func(err error, msg string) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", msg, err)
		}
	}
	exec := func(msg, sql string, args ...any) {
		t.Helper()
		_, err := db.Pool.Exec(ctx, sql, args...)
		must(err, msg)
	}
	expect := func(token string, wantOK bool, wantEmail string) WebSession {
		t.Helper()
		session, ok, err := db.GetWebSession(ctx, token)
		must(err, "get session")
		if ok != wantOK || (wantOK && wantEmail != "" && session.Email != wantEmail) {
			t.Fatalf("session = %+v, ok=%v; want ok=%v email=%q", session, ok, wantOK, wantEmail)
		}
		return session
	}
	tag := fmt.Sprintf("sessions-%d-%d", os.Getpid(), time.Now().UnixNano())
	alice, admin, disabled, recreated := tag+"-alice@example.com", tag+"-admin@example.com",
		tag+"-disabled@example.com", tag+"-recreated@example.com"
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM users WHERE email LIKE $1`, tag+"%")
	})
	for _, u := range []struct {
		email  string
		status string
		admin  bool
	}{
		{alice, "active", false},
		{admin, "active", true},
		{disabled, "disabled", false},
		{recreated, "active", false},
	} {
		exec("insert test user", `INSERT INTO users (email, password_hash, is_admin, status)
			VALUES ($1,'test',$2,$3)`, u.email, u.admin, u.status)
	}
	must(db.Migrate(ctx), "repeat migration")
	if _, err := db.CreateWebSession(ctx, disabled); !errors.Is(err, ErrSessionAccountUnavailable) {
		t.Fatalf("disabled account create error = %v", err)
	}

	aliceToken, err := db.CreateWebSession(ctx, alice)
	must(err, "create alice session")
	digest := sha256.Sum256([]byte(aliceToken))
	var stored []byte
	var ttlSeconds float64
	must(db.Pool.QueryRow(ctx, `SELECT token_hash, extract(epoch FROM expires_at - created_at)
		FROM web_sessions WHERE token_hash=$1`, digest[:]).Scan(&stored, &ttlSeconds), "read session row")
	if len(stored) != sha256.Size || string(stored) != string(digest[:]) || ttlSeconds < 604799 || ttlSeconds > 604801 {
		t.Fatalf("stored digest/TTL mismatch: len=%d ttl=%.0f", len(stored), ttlSeconds)
	}
	var row string
	must(db.Pool.QueryRow(ctx, `SELECT row_to_json(ws)::text FROM web_sessions ws WHERE token_hash=$1`, digest[:]).Scan(&row), "serialize session row")
	if strings.Contains(row, aliceToken) {
		t.Fatal("raw session token persisted")
	}

	db2 := openAuthTestDB(t)
	session, ok, err := db2.GetWebSession(ctx, aliceToken)
	must(err, "cross-connection session read")
	if !ok || session.Account != alice || session.Email != alice || session.IsAdmin || session.ExpiresAt.IsZero() {
		t.Fatalf("unexpected alice session: ok=%v session=%+v", ok, session)
	}
	export, err := db.ExportCoreTables(ctx)
	must(err, "export core tables")
	if _, exists := export["web_sessions"]; exists {
		t.Fatal("core backup export includes web_sessions")
	}
	exportJSON, err := json.Marshal(export)
	must(err, "marshal core export")
	if strings.Contains(string(exportJSON), aliceToken) {
		t.Fatal("raw session token exported")
	}

	adminToken, err := db.CreateWebSession(ctx, admin)
	must(err, "create admin session")
	ok, err = db.SetWebSessionMailbox(ctx, adminToken, alice)
	must(err, "admin switch mailbox")
	if !ok {
		t.Fatal("admin switch rejected")
	}
	if !expect(adminToken, true, alice).IsAdmin {
		t.Fatal("switched session is not admin")
	}
	for _, target := range []string{alice, admin} {
		if ok, err := db.SetWebSessionMailbox(ctx, aliceToken, target); ok || !errors.Is(err, ErrSessionNotAdmin) {
			t.Fatalf("non-admin switch = %v, %v", ok, err)
		}
	}
	if ok, err := db.SetWebSessionMailbox(ctx, adminToken, disabled); ok || !errors.Is(err, ErrSessionMailboxUnavailable) {
		t.Fatalf("inactive target switch = %v, %v", ok, err)
	}
	ok, err = db.SetWebSessionMailbox(ctx, adminToken, admin)
	must(err, "switch admin back to self")
	if !ok {
		t.Fatal("switch back to self rejected")
	}
	expect(adminToken, true, admin)
	ok, err = db.SetWebSessionMailbox(ctx, adminToken, alice)
	must(err, "switch admin to alice again")
	if !ok {
		t.Fatal("second admin switch rejected")
	}
	exec("demote admin", `UPDATE users SET is_admin=false WHERE email=$1`, admin)
	if expect(adminToken, true, admin).IsAdmin {
		t.Fatal("demoted session still reports admin")
	}
	exec("restore admin", `UPDATE users SET is_admin=true WHERE email=$1`, admin)

	must(db.RevokeWebSessionsByAccount(ctx, alice), "revoke account sessions")
	expect(aliceToken, false, "")
	expect(adminToken, true, admin)

	adminToken2, err := db.CreateWebSession(ctx, admin)
	must(err, "create second admin session")
	must(db.RevokeOtherWebSessions(ctx, admin, adminToken), "revoke other sessions")
	expect(adminToken, true, "")
	expect(adminToken2, false, "")

	revokedToken, err := db.CreateWebSession(ctx, recreated)
	must(err, "create revoke-test session")
	must(db.RevokeWebSession(ctx, revokedToken), "revoke session")
	must(db.RevokeWebSession(ctx, revokedToken), "repeat revoke session")
	var revokedAtSet bool
	must(db.Pool.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM web_sessions WHERE token_hash=$1`,
		sessionTokenHash(revokedToken)).Scan(&revokedAtSet), "read revocation timestamp")
	if !revokedAtSet {
		t.Fatal("revocation timestamp not set")
	}
	expect(revokedToken, false, "")

	expiredToken, err := db.CreateWebSession(ctx, recreated)
	must(err, "create expiring session")
	exec("expire session", `UPDATE web_sessions SET expires_at=now() - interval '1 second' WHERE token_hash=$1`,
		sessionTokenHash(expiredToken))
	validToken, err := db.CreateWebSession(ctx, recreated)
	must(err, "create valid session")
	expect(expiredToken, false, "")
	expect(validToken, true, "")

	disabledToken, err := db.CreateWebSession(ctx, alice)
	must(err, "create alice disable-test session")
	ok, err = db.SetWebSessionMailbox(ctx, adminToken, alice)
	must(err, "admin switch before disable")
	if !ok {
		t.Fatal("admin switch before disable rejected")
	}
	exec("disable alice", `UPDATE users SET status='disabled' WHERE email=$1`, alice)
	expect(disabledToken, false, "")
	expect(adminToken, true, admin)

	must(db.PruneAuthSecurityData(ctx), "prune auth security data")
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{"expired", expiredToken, 0},
		{"revoked", revokedToken, 0},
		{"disabled", disabledToken, 0},
		{"valid", validToken, 1},
		{"admin", adminToken, 1},
	} {
		var count int
		must(db.Pool.QueryRow(ctx, `SELECT count(*) FROM web_sessions WHERE token_hash=$1`,
			sessionTokenHash(tc.token)).Scan(&count), "count session rows")
		if count != tc.want {
			t.Fatalf("%s session rows = %d, want %d", tc.name, count, tc.want)
		}
	}
	var selectedNull bool
	must(db.Pool.QueryRow(ctx, `SELECT selected_user_id IS NULL FROM web_sessions WHERE token_hash=$1`,
		sessionTokenHash(adminToken)).Scan(&selectedNull), "read pruned selection")
	if !selectedNull {
		t.Fatal("prune did not clear disabled mailbox selection")
	}

	exec("delete recreated user", `DELETE FROM users WHERE email=$1`, recreated)
	expect(validToken, false, "")
	exec("recreate same-email user", `INSERT INTO users (email, password_hash, status) VALUES ($1,'test','active')`, recreated)
	expect(validToken, false, "")
	_, err = db.CreateWebSession(ctx, recreated)
	must(err, "create session for recreated user")
}
