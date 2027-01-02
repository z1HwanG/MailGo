package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const phcStoredPrefix = "$argon2id$v=19$m=65536,t=1,p=2$"

func storedPasswordHash(t *testing.T, db *DB, ctx context.Context, email string) string {
	t.Helper()
	var hash string
	if err := db.Pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE email=$1`, email).Scan(&hash); err != nil {
		t.Fatal("read stored password hash failed")
	}
	return hash
}

func requireStoredPHC(t *testing.T, db *DB, ctx context.Context, email string) string {
	t.Helper()
	hash := storedPasswordHash(t, db, ctx, email)
	if !strings.HasPrefix(hash, phcStoredPrefix) {
		t.Fatal("stored password hash is not canonical Argon2id PHC")
	}
	return hash
}

func TestPasswordHashMigrationPostgres(t *testing.T) {
	db := openAuthTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tag := fmt.Sprintf("phcmig-%d-%d", os.Getpid(), time.Now().UnixNano())
	legacy := legacyHashForTest(phcTestPassword)
	insert := func(email, hash, status string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, status) VALUES ($1,$2,$3)`, email, hash, status); err != nil {
			t.Fatal("insert test user failed")
		}
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.Pool.Exec(cleanupCtx, `DELETE FROM users WHERE email LIKE $1`, tag+"%")
	})

	active := tag + "-active@example.com"
	insert(active, legacy, "active")
	if db.CheckPassword(ctx, active, "wrong-password") || storedPasswordHash(t, db, ctx, active) != legacy {
		t.Fatal("failed SMTP/IMAP login accepted or modified the hash")
	}
	if !db.CheckPassword(ctx, active, phcTestPassword) {
		t.Fatal("legacy password rejected by CheckPassword")
	}
	upgraded := requireStoredPHC(t, db, ctx, active)
	if !verifyPassword(upgraded, phcTestPassword) {
		t.Fatal("upgraded PHC hash did not verify")
	}
	if !db.CheckPassword(ctx, active, phcTestPassword) || storedPasswordHash(t, db, ctx, active) != upgraded {
		t.Fatal("subsequent PHC login rewrote the hash")
	}

	web := tag + "-web@example.com"
	insert(web, legacy, "active")
	if _, status, err := db.CheckUserCredentials(ctx, web, "wrong-password"); err == nil || status != "" || storedPasswordHash(t, db, ctx, web) != legacy {
		t.Fatal("failed webmail login accepted or modified the hash")
	}
	if _, status, err := db.CheckUserCredentials(ctx, web, phcTestPassword); err != nil || status != "active" {
		t.Fatalf("active webmail login failed: status=%q err=%v", status, err)
	}
	requireStoredPHC(t, db, ctx, web)
	for _, state := range []string{"pending", "disabled"} {
		email := tag + "-" + state + "@example.com"
		insert(email, legacy, state)
		if db.CheckPassword(ctx, email, phcTestPassword) {
			t.Fatal("inactive SMTP/IMAP login succeeded")
		}
		if _, status, err := db.CheckUserCredentials(ctx, email, phcTestPassword); err != nil || status != state {
			t.Fatalf("inactive webmail login status=%q err=%v", status, err)
		}
		if storedPasswordHash(t, db, ctx, email) != legacy {
			t.Fatal("inactive login modified the hash")
		}
	}

	concurrent := tag + "-concurrent@example.com"
	insert(concurrent, legacy, "active")
	concurrentHash := HashPassword("concurrent-password")
	if _, err := db.Pool.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE email=$1`, concurrent, concurrentHash); err != nil {
		t.Fatal("simulate concurrent password change failed")
	}
	db.upgradePasswordHash(ctx, concurrent, legacy, HashPassword("stale-upgrade"))
	if storedPasswordHash(t, db, ctx, concurrent) != concurrentHash {
		t.Fatal("stale upgrade overwrote a concurrent password change")
	}
	disabledUpgrade := tag + "-disabled-upgrade@example.com"
	insert(disabledUpgrade, legacy, "disabled")
	db.upgradePasswordHash(ctx, disabledUpgrade, legacy, HashPassword("replacement-password"))
	if storedPasswordHash(t, db, ctx, disabledUpgrade) != legacy {
		t.Fatal("inactive account hash was upgraded")
	}

	retry := tag + "-retry@example.com"
	insert(retry, legacy, "active")
	canceled, cancelWrite := context.WithCancel(ctx)
	cancelWrite()
	db.upgradePasswordHash(canceled, retry, legacy, HashPassword("replacement-password"))
	if storedPasswordHash(t, db, ctx, retry) != legacy {
		t.Fatal("failed upgrade write changed the hash")
	}
	if !db.CheckPassword(ctx, retry, phcTestPassword) {
		t.Fatal("valid login failed after an upgrade write failure")
	}
	requireStoredPHC(t, db, ctx, retry)

	created := tag + "-created@example.com"
	if err := db.AddUser(ctx, created, "created-password-123", false); err != nil {
		t.Fatal("create user failed")
	}
	requireStoredPHC(t, db, ctx, created)
	if !db.CheckPassword(ctx, created, "created-password-123") {
		t.Fatal("created user login failed")
	}

	changed := tag + "-changed@example.com"
	insert(changed, legacy, "active")
	if err := db.ChangeUserPassword(ctx, changed, phcTestPassword, "new-password-456"); err != nil {
		t.Fatal("change password failed")
	}
	requireStoredPHC(t, db, ctx, changed)
	if !db.CheckPassword(ctx, changed, "new-password-456") || db.CheckPassword(ctx, changed, phcTestPassword) {
		t.Fatal("changed password verification failed")
	}
	if err := db.AdminResetPassword(ctx, changed, "reset-password-789"); err != nil {
		t.Fatal("reset password failed")
	}
	requireStoredPHC(t, db, ctx, changed)
	if !db.CheckPassword(ctx, changed, "reset-password-789") {
		t.Fatal("reset password login failed")
	}
	registered := tag + "-registered@example.com"
	if err := db.RegisterUser(ctx, registered, "register-password-123", "active"); err != nil {
		t.Fatal("register user failed")
	}
	requireStoredPHC(t, db, ctx, registered)
	if !db.CheckPassword(ctx, registered, "register-password-123") {
		t.Fatal("registered user login failed")
	}

	restored := tag + "-restored@example.com"
	rows := map[string][]map[string]any{"users": {{"email": restored, "password_hash": legacy, "is_admin": false, "status": "active"}}}
	if err := db.RestoreCoreRows(ctx, rows); err != nil {
		t.Fatal("restore legacy user failed")
	}
	if storedPasswordHash(t, db, ctx, restored) != legacy {
		t.Fatal("restore changed the legacy hash")
	}
	if !db.CheckPassword(ctx, restored, phcTestPassword) {
		t.Fatal("restored legacy hash did not verify")
	}
	requireStoredPHC(t, db, ctx, restored)
}
