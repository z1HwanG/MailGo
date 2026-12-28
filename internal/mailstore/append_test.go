package mailstore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendInsertFailureCleansDeliveredFileAndRetries(t *testing.T) {
	svc, meta, files, email, _ := newServiceFixture(t)
	meta.insertFailures = 1

	uidV, appended, err := svc.Append(context.Background(), email, "Archive", strings.NewReader("Subject: hi\r\n\r\nhello"), []string{`\Seen`})
	if err == nil {
		t.Fatal("expected APPEND database failure")
	}
	if uidV != 0 || appended.ID != 0 {
		t.Fatalf("failed APPEND returned data: uidV=%d appended=%+v", uidV, appended)
	}
	if len(meta.rows) != 1 {
		t.Fatalf("failed APPEND inserted metadata: %+v", meta.rows)
	}
	destFiles, err := filepath.Glob(filepath.Join(files.UserDir(email), ".Archive", "new", "*"))
	if err != nil || len(destFiles) != 0 {
		t.Fatalf("delivered files remain after insert failure: %v err=%v", destFiles, err)
	}

	uidV, appended, err = svc.Append(context.Background(), email, "Archive", strings.NewReader("Subject: hi\r\n\r\nhello"), []string{`\Seen`})
	if err != nil {
		t.Fatalf("retry APPEND failed: %v", err)
	}
	if uidV != 1 || appended.ID != 2 || appended.Folder != "Archive" || !hasFlag(appended.Flags, `\Seen`) {
		t.Fatalf("retry APPEND metadata inconsistent: uidV=%d appended=%+v", uidV, appended)
	}
	if meta.rows[appended.ID].RelPath != appended.RelPath {
		t.Fatalf("APPEND metadata path mismatch: %+v", meta.rows[appended.ID])
	}
	assertReadable(t, files, email, appended.RelPath)
	if _, err := os.Stat(filepath.Join(files.UserDir(email), filepath.FromSlash(appended.RelPath))); err != nil {
		t.Fatalf("appended file missing: %v", err)
	}
}

func TestAppendInsertErrorAfterCommitIsRecognized(t *testing.T) {
	svc, meta, files, email, _ := newServiceFixture(t)
	meta.insertCommitThenFailures = 1

	uidV, appended, err := svc.Append(context.Background(), email, "Archive", strings.NewReader("Subject: hi\r\n\r\nhello"), []string{`\Seen`})
	if err != nil {
		t.Fatalf("committed APPEND should be recognized, got error: %v", err)
	}
	if uidV != 1 || appended.ID != 2 || appended.Folder != "Archive" {
		t.Fatalf("committed APPEND metadata inconsistent: uidV=%d appended=%+v", uidV, appended)
	}
	if meta.rows[appended.ID].RelPath != appended.RelPath {
		t.Fatalf("committed APPEND row mismatch: %+v", meta.rows[appended.ID])
	}
	assertReadable(t, files, email, appended.RelPath)
}
