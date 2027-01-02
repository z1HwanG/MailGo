package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func openSessionRevocationTestDB(t *testing.T) *DB {
	t.Helper()
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("session_revoke_%d_%d", os.Getpid(), time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := admin.Exec(cleanupCtx, `DROP SCHEMA `+quoted+` CASCADE`); err != nil {
			t.Errorf("drop isolated schema: %v", err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := &DB{Pool: pool}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate isolated schema: %v", err)
	}
	return db
}

func TestSessionRevocationPostgres(t *testing.T) {
	db := openSessionRevocationTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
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
	insertUser := func(name, password string, admin bool) string {
		email := name + "@example.com"
		exec("insert user", `INSERT INTO users (email, password_hash, is_admin, status)
			VALUES ($1,$2,$3,'active')`, email, HashPassword(password), admin)
		return email
	}
	newSession := func(email string) string {
		t.Helper()
		token, err := db.CreateWebSession(ctx, email)
		must(err, "create session")
		return token
	}
	checkSession := func(token string, wantOK bool, wantEmail string) {
		t.Helper()
		session, ok, err := db.GetWebSession(ctx, token)
		must(err, "get session")
		if ok != wantOK || (wantOK && wantEmail != "" && session.Email != wantEmail) {
			t.Fatalf("session = %+v, ok=%v; want ok=%v email=%q", session, ok, wantOK, wantEmail)
		}
	}
	passwordWorks := func(email, password string) bool {
		t.Helper()
		var hash string
		must(db.Pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email=$1`, email).Scan(&hash), "read password hash")
		return verifyPassword(hash, password)
	}
	userIsAdmin := func(email string) bool {
		t.Helper()
		var isAdmin bool
		must(db.Pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE email=$1`, email).Scan(&isAdmin), "read admin flag")
		return isAdmin
	}
	userStatus := func(email string) string {
		t.Helper()
		var status string
		must(db.Pool.QueryRow(ctx, `SELECT status FROM users WHERE email=$1`, email).Scan(&status), "read status")
		return status
	}
	userExists := func(email string) bool {
		t.Helper()
		var exists bool
		must(db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, email).Scan(&exists), "check user")
		return exists
	}

	alice := insertUser("alice", "alice-old-123", false)
	keep := newSession(alice)
	other := newSession(alice)
	if err := db.ChangeUserPasswordKeepingSession(ctx, alice, "wrong-password", "new-password-456", keep); err == nil {
		t.Fatal("wrong current password accepted")
	}
	checkSession(keep, true, "")
	checkSession(other, true, "")
	must(db.ChangeUserPasswordKeepingSession(ctx, alice, "alice-old-123", "new-password-456", keep), "change password keeping session")
	checkSession(keep, true, "")
	checkSession(other, false, "")
	if passwordWorks(alice, "alice-old-123") || !passwordWorks(alice, "new-password-456") {
		t.Fatal("password change verification failed")
	}
	last := newSession(alice)
	must(db.ChangeUserPassword(ctx, alice, "new-password-456", "third-password-789"), "change password revoke all")
	checkSession(keep, false, "")
	checkSession(last, false, "")
	if !passwordWorks(alice, "third-password-789") {
		t.Fatal("default password change failed")
	}

	admin := insertUser("admin", "admin-old-123", true)
	target := insertUser("target", "target-old-456", false)
	targetToken1 := newSession(target)
	targetToken2 := newSession(target)
	adminSession := newSession(admin)
	ok, err := db.SetWebSessionMailbox(ctx, adminSession, target)
	must(err, "admin switch mailbox")
	if !ok {
		t.Fatal("admin switch rejected")
	}
	must(db.AdminResetPassword(ctx, target, "target-new-456"), "admin reset password")
	checkSession(targetToken1, false, "")
	checkSession(targetToken2, false, "")
	checkSession(adminSession, true, admin)
	if !passwordWorks(target, "target-new-456") {
		t.Fatal("admin password reset failed")
	}
	adminKeep := newSession(admin)
	adminOther := newSession(admin)
	must(db.AdminResetPasswordKeepingSession(ctx, admin, "admin-new-456", adminKeep), "admin self reset keeping session")
	checkSession(adminKeep, true, "")
	checkSession(adminOther, false, "")
	checkSession(adminSession, false, "")
	if !passwordWorks(admin, "admin-new-456") {
		t.Fatal("admin self reset failed")
	}

	roleUser := insertUser("role", "role-old-123", false)
	roleToken := newSession(roleUser)
	ok, err = db.SetWebSessionMailbox(ctx, adminKeep, roleUser)
	must(err, "admin switch to role user")
	if !ok {
		t.Fatal("admin switch to role user rejected")
	}
	must(db.SetUserAdmin(ctx, roleUser, true), "promote role user")
	checkSession(roleToken, false, "")
	checkSession(adminKeep, true, admin)
	if !userIsAdmin(roleUser) {
		t.Fatal("role promotion did not persist")
	}
	roleToken2 := newSession(roleUser)
	must(db.SetUserAdmin(ctx, roleUser, true), "no-op promote")
	checkSession(roleToken2, true, "")
	must(db.SetUserAdmin(ctx, roleUser, false), "demote role user")
	checkSession(roleToken2, false, "")
	if userIsAdmin(roleUser) {
		t.Fatal("role demotion did not persist")
	}

	statusUser := insertUser("status", "status-old-123", false)
	statusToken := newSession(statusUser)
	ok, err = db.SetWebSessionMailbox(ctx, adminKeep, statusUser)
	must(err, "admin switch to status user")
	if !ok {
		t.Fatal("admin switch to status user rejected")
	}
	must(db.SetUserStatus(ctx, statusUser, "disabled"), "disable user")
	checkSession(statusToken, false, "")
	checkSession(adminKeep, true, admin)
	if userStatus(statusUser) != "disabled" {
		t.Fatal("disable did not persist")
	}
	must(db.SetUserStatus(ctx, statusUser, "active"), "re-enable user")
	checkSession(statusToken, false, "")
	if userStatus(statusUser) != "active" {
		t.Fatal("re-enable did not persist")
	}

	deleteUser := insertUser("delete", "delete-old-123", false)
	deleteToken := newSession(deleteUser)
	ok, err = db.SetWebSessionMailbox(ctx, adminKeep, deleteUser)
	must(err, "admin switch to delete user")
	if !ok {
		t.Fatal("admin switch to delete user rejected")
	}
	must(db.DeleteUser(ctx, deleteUser), "delete user")
	checkSession(deleteToken, false, "")
	checkSession(adminKeep, true, admin)
	if userExists(deleteUser) {
		t.Fatal("deleted user still exists")
	}

	failPass := insertUser("fail-pass", "fail-pass-old-123", false)
	failPassKeep := newSession(failPass)
	failPassOther := newSession(failPass)
	failReset := insertUser("fail-reset", "reset-old-123", false)
	failResetToken := newSession(failReset)
	failRole := insertUser("fail-role", "role-old-123", false)
	failRoleToken := newSession(failRole)
	failStatus := insertUser("fail-status", "status-old-123", false)
	failStatusToken := newSession(failStatus)
	failDelete := insertUser("fail-delete", "delete-old-123", false)
	failDeleteToken := newSession(failDelete)

	exec("create failure function", `CREATE FUNCTION test_fail_session_revoke() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'injected session revocation failure';
END
$$`)
	exec("create failure trigger", `CREATE TRIGGER test_fail_session_revoke_trigger
		BEFORE UPDATE ON web_sessions FOR EACH ROW EXECUTE FUNCTION test_fail_session_revoke()`)
	injected := func(err error, msg string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "injected session revocation failure") {
			t.Fatalf("%s: got %v, want injected revocation failure", msg, err)
		}
	}

	injected(db.ChangeUserPasswordKeepingSession(ctx, failPass, "fail-pass-old-123", "fail-new-456", failPassKeep), "password change")
	if !passwordWorks(failPass, "fail-pass-old-123") || passwordWorks(failPass, "fail-new-456") {
		t.Fatal("password change did not roll back")
	}
	checkSession(failPassKeep, true, "")
	checkSession(failPassOther, true, "")

	injected(db.AdminResetPassword(ctx, failReset, "reset-new-456"), "admin reset")
	if !passwordWorks(failReset, "reset-old-123") || passwordWorks(failReset, "reset-new-456") {
		t.Fatal("admin reset did not roll back")
	}
	checkSession(failResetToken, true, "")

	injected(db.SetUserAdmin(ctx, failRole, true), "role change")
	if userIsAdmin(failRole) {
		t.Fatal("role change did not roll back")
	}
	checkSession(failRoleToken, true, "")

	injected(db.SetUserStatus(ctx, failStatus, "disabled"), "disable")
	if userStatus(failStatus) != "active" {
		t.Fatal("disable did not roll back")
	}
	checkSession(failStatusToken, true, "")

	injected(db.DeleteUser(ctx, failDelete), "delete")
	if !userExists(failDelete) {
		t.Fatal("delete did not roll back")
	}
	checkSession(failDeleteToken, true, "")
}
