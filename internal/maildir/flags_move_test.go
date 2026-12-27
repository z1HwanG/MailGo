package maildir

import (
	"os"
	"path/filepath"
	"runtime"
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

func TestSyncFlagsFailureKeepsCallerPath(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, _, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("alice@example.com", rel); err != nil {
		t.Fatal(err)
	}
	newRel, err := s.SyncFlags("alice@example.com", rel, []string{`\Seen`}, true)
	if err == nil {
		t.Fatal("expected sync flags to fail for missing file")
	}
	if newRel != "" {
		t.Fatalf("failed sync must not return a path, got %q", newRel)
	}
	if _, err := s.Open("alice@example.com", rel); !os.IsNotExist(err) {
		t.Fatalf("expected missing message path, got %v", err)
	}
}

func TestSyncFlagsRequiresSourceEvenWhenNameMatches(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, _, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	rel, err = s.SyncFlags("alice@example.com", rel, []string{`\Seen`}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("alice@example.com", rel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncFlags("alice@example.com", rel, []string{`\Seen`}, true); err == nil {
		t.Fatal("SyncFlags must fail when the source file is missing")
	}
}

func TestStageRemoveRestoreAndPurge(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, _, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	staged, err := s.StageRemove("alice@example.com", rel)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(staged, "tmp/.mailgo-delete-") {
		t.Fatalf("unexpected staged path %q", staged)
	}
	if _, err := s.Open("alice@example.com", rel); !os.IsNotExist(err) {
		t.Fatalf("original path should be absent after staging, got %v", err)
	}
	if err := s.MovePath("alice@example.com", staged, rel); err != nil {
		t.Fatalf("restore staged file: %v", err)
	}
	rc, err := s.Open("alice@example.com", rel)
	if err != nil {
		t.Fatalf("restored file is unreadable: %v", err)
	}
	_ = rc.Close()
	staged, err = s.StageRemove("alice@example.com", rel)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Purge("alice@example.com", staged); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Open("alice@example.com", staged); !os.IsNotExist(err) {
		t.Fatalf("purged staged file still exists: %v", err)
	}
}

func TestPurgeIgnoresMissingStagedFile(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	if err := s.Purge("alice@example.com", "tmp/.mailgo-delete-missing"); err != nil {
		t.Fatalf("purge of already missing staged file failed: %v", err)
	}
}

func TestSyncFlagsRefusesExistingTarget(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, _, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	full := filepath.Join(s.UserDir("alice@example.com"), filepath.FromSlash(rel))
	sep := ":"
	if runtime.GOOS == "windows" {
		sep = ";"
	}
	target := filepath.Join(filepath.Dir(full), filepath.Base(full)+sep+"2,S")
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncFlags("alice@example.com", rel, []string{`\Seen`}, true); err == nil {
		t.Fatal("SyncFlags must refuse to overwrite an existing target path")
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatalf("source file missing after refused rename: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("existing target file missing after refused rename: %v", err)
	}
}
