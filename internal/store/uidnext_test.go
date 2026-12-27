package store

import (
	"strings"
	"testing"
)

func TestInsertMessageAtQueryAdvancesLastUIDAtomically(t *testing.T) {
	query := insertMessageAtSQL
	for _, want := range []string{
		"INSERT INTO mailboxes",
		"INSERT INTO messages",
		"ON CONFLICT (owner_email, relpath) DO UPDATE",
		"m.last_uid < inserted.id",
		"RETURNING inserted.id",
	} {
		if !strings.Contains(query, want) {
			t.Fatalf("InsertMessageAt query missing %q", want)
		}
	}
}

func TestMigration006IsExpandOnlyAndBackfillsExistingMaxUID(t *testing.T) {
	sql := MailboxUIDNextMigrationSQL()
	if !strings.Contains(sql, "ADD COLUMN IF NOT EXISTS last_uid BIGINT NOT NULL DEFAULT 0") {
		t.Fatal("migration must add last_uid without dropping or renaming existing columns")
	}
	if strings.Contains(sql, "DROP ") || strings.Contains(sql, "RENAME ") {
		t.Fatal("migration must not contain destructive schema changes")
	}
	if !strings.Contains(sql, "MAX(id) AS max_uid") {
		t.Fatal("migration must backfill persisted UIDs from existing messages")
	}
}
