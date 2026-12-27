package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestPostgresMailboxUIDNextTrigger(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect PostgreSQL: %v", err)
	}
	defer conn.Close(context.Background())

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin transaction: %v", err)
	}
	defer tx.Rollback(context.Background())

	schema := fmt.Sprintf("mailgo_uidnext_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := tx.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+schema); err != nil {
		t.Fatalf("set isolated search_path: %v", err)
	}
	if _, err := tx.Exec(ctx, initSQL); err != nil {
		t.Fatalf("apply initial schema: %v", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}

	const owner = "uidnext@example.com"
	const inboxUIDValidity int64 = 420001
	if _, err := tx.Exec(ctx, `INSERT INTO mailboxes (owner_email, name, uidvalidity)
		VALUES ($1, 'INBOX', $2)`, owner, inboxUIDValidity); err != nil {
		t.Fatalf("insert legacy mailbox: %v", err)
	}
	insertUIDNextMessage(t, ctx, tx, owner, "INBOX", "INBOX/cur/legacy-1:2,", 100)
	inboxMax := insertUIDNextMessage(t, ctx, tx, owner, "INBOX", "INBOX/cur/legacy-2:2,", 100)
	archiveMax := insertUIDNextMessage(t, ctx, tx, owner, "Archive", "Archive/cur/legacy:2,", 100)

	if _, err := tx.Exec(ctx, mailboxUIDNextSQL); err != nil {
		t.Fatalf("apply UIDNEXT migration: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "INBOX", inboxMax, inboxUIDValidity)
	assertUIDNextState(t, ctx, tx, owner, "Archive", archiveMax, -1)
	assertMigrationCount(t, ctx, tx, 1)

	if _, err := tx.Exec(ctx, mailboxUIDNextSQL); err != nil {
		t.Fatalf("reapply UIDNEXT migration: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "INBOX", inboxMax, inboxUIDValidity)
	assertMigrationCount(t, ctx, tx, 1)

	inboxNext := insertUIDNextMessage(t, ctx, tx, owner, "INBOX", "INBOX/cur/new:2,", 120)
	assertUIDNextState(t, ctx, tx, owner, "INBOX", inboxNext, inboxUIDValidity)

	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE id = $1`, inboxNext); err != nil {
		t.Fatalf("delete highest UID: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "INBOX", inboxNext, inboxUIDValidity)
	var persistedNext int64
	if err := tx.QueryRow(ctx, `SELECT last_uid + 1 FROM mailboxes WHERE owner_email = $1 AND name = 'INBOX'`, owner).Scan(&persistedNext); err != nil {
		t.Fatalf("read persisted UIDNEXT: %v", err)
	}
	if persistedNext != inboxNext+1 {
		t.Fatalf("UIDNEXT after deleting highest UID = %d, want %d", persistedNext, inboxNext+1)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE owner_email = $1 AND folder = 'INBOX'`, owner); err != nil {
		t.Fatalf("empty INBOX: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "INBOX", inboxNext, inboxUIDValidity)

	afterEmpty := insertUIDNextMessage(t, ctx, tx, owner, "INBOX", "INBOX/cur/after-empty:2,", 130)
	assertUIDNextState(t, ctx, tx, owner, "INBOX", afterEmpty, inboxUIDValidity)

	sentID := insertUIDNextMessage(t, ctx, tx, owner, "Sent", "Sent/cur/first:2,", 140)
	assertUIDNextState(t, ctx, tx, owner, "Sent", sentID, -1)

	if _, err := tx.Exec(ctx, `UPDATE messages SET folder = 'Projects', relpath = 'Projects/cur/moved:2,'
		WHERE owner_email = $1 AND id = $2`, owner, afterEmpty); err != nil {
		t.Fatalf("move message to new folder: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "Projects", afterEmpty, -1)
	assertUIDNextState(t, ctx, tx, owner, "INBOX", afterEmpty, inboxUIDValidity)

	restoreID := insertUIDNextMessage(t, ctx, tx, owner, "INBOX", "INBOX/cur/restore:2,", 150)
	var upsertedID int64
	if err := tx.QueryRow(ctx, `INSERT INTO messages (owner_email, folder, relpath, size_bytes)
		VALUES ($1, 'Documents', 'INBOX/cur/restore:2,', 160)
		ON CONFLICT (owner_email, relpath) DO UPDATE SET folder = EXCLUDED.folder
		RETURNING id`, owner).Scan(&upsertedID); err != nil {
		t.Fatalf("restore message into another folder: %v", err)
	}
	if upsertedID != restoreID {
		t.Fatalf("restore changed message id = %d, want %d", upsertedID, restoreID)
	}
	assertUIDNextState(t, ctx, tx, owner, "Documents", restoreID, -1)

	if _, err := tx.Exec(ctx, `UPDATE messages SET folder = 'Projects', relpath = 'Projects/cur/older:2,'
		WHERE owner_email = $1 AND id = $2`, owner, archiveMax); err != nil {
		t.Fatalf("move older message into higher-UID folder: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "Projects", afterEmpty, -1)
	assertUIDNextState(t, ctx, tx, owner, "Archive", archiveMax, -1)

	if _, err := tx.Exec(ctx, `DELETE FROM messages WHERE id = $1`, afterEmpty); err != nil {
		t.Fatalf("delete moved highest project message: %v", err)
	}
	assertUIDNextState(t, ctx, tx, owner, "Projects", afterEmpty, -1)
}

func insertUIDNextMessage(t *testing.T, ctx context.Context, tx pgx.Tx, owner, folder, relpath string, size int64) int64 {
	t.Helper()
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO messages (owner_email, folder, relpath, size_bytes)
		VALUES ($1, $2, $3, $4) RETURNING id`, owner, folder, relpath, size).Scan(&id); err != nil {
		t.Fatalf("insert message into %s: %v", folder, err)
	}
	return id
}

func assertUIDNextState(t *testing.T, ctx context.Context, tx pgx.Tx, owner, folder string, wantLastUID, wantUIDValidity int64) {
	t.Helper()
	var lastUID, uidValidity int64
	if err := tx.QueryRow(ctx, `SELECT last_uid, uidvalidity FROM mailboxes WHERE owner_email = $1 AND name = $2`,
		owner, folder).Scan(&lastUID, &uidValidity); err != nil {
		t.Fatalf("read mailbox %s: %v", folder, err)
	}
	if lastUID != wantLastUID {
		t.Fatalf("%s last_uid = %d, want %d", folder, lastUID, wantLastUID)
	}
	if wantUIDValidity >= 0 && uidValidity != wantUIDValidity {
		t.Fatalf("%s uidvalidity = %d, want %d", folder, uidValidity, wantUIDValidity)
	}
	if wantUIDValidity < 0 && uidValidity <= 0 {
		t.Fatalf("%s uidvalidity = %d, want positive", folder, uidValidity)
	}
}

func assertMigrationCount(t *testing.T, ctx context.Context, tx pgx.Tx, want int) {
	t.Helper()
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if count != want {
		t.Fatalf("migration count = %d, want %d", count, want)
	}
}
