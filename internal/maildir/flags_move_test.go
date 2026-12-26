package maildir

import (
	"strings"
	"testing"
)

func TestSyncFlagsAndMoveFile(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, _, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	rel, err = s.SyncFlags("alice@example.com", rel, []string{`\Seen`, `\Flagged`}, true)
	if err != nil {
		t.Fatal(err)
	}
	flags := FlagsFromRelPath(rel)
	if !hasFlagStr(flags, `\Seen`) || !hasFlagStr(flags, `\Flagged`) {
		t.Fatalf("expected seen+flagged from %s, got %v", rel, flags)
	}
	newRel, err := s.MoveFile("alice@example.com", rel, "Archive")
	if err != nil {
		t.Fatal(err)
	}
	rc, err := s.Open("alice@example.com", newRel)
	if err != nil {
		t.Fatalf("open moved message: %v", err)
	}
	_ = rc.Close()
	if _, err := s.Open("alice@example.com", rel); err == nil {
		t.Fatalf("old path should no longer exist")
	}
	if err := s.RemoveFolder("alice@example.com", "Archive"); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveFolder("alice@example.com", "INBOX"); err == nil {
		t.Fatal("INBOX must not be removable")
	}
}
