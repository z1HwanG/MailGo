package backup

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type flagsExporter struct {
	rows int
}

func (e flagsExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{
		"users":     {{"email": "alice@example.com", "quota_bytes": float64(5 << 30)}},
		"mailboxes": {{"owner_email": "alice@example.com", "name": "EmptyFolder"}},
	}, nil
}

func (e flagsExporter) WriteMessageFlagsJSONL(_ context.Context, w io.Writer) error {
	_, err := w.Write([]byte(`{"owner_email":"alice@example.com","relpath":"INBOX/cur/a:2,S","flags":["\\Answered","\\Seen"]}` + "\n"))
	return err
}

func TestBackupAndRestoreMutualExclusionAndFlagRoundTrip(t *testing.T) {
	mailDir := t.TempDir()
	rel := filepath.FromSlash("alice@example.com/INBOX/cur/a:2,S")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(mailDir, rel)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mailDir, rel), []byte("Subject: hi\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: flagsExporter{}, AllowPlaintext: true}
	legacySvc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true}
	legacyInfo, err := legacySvc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if legacyFlags, err := legacySvc.ReadMessageFlags(legacyInfo.Name); err != nil || legacyFlags != nil {
		t.Fatalf("backup without flags exporter should return nil flags, got %+v, %v", legacyFlags, err)
	}

	release, err := svc.AcquireRestore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		info Info
		err  error
	}
	backupDone := make(chan result, 1)
	go func() {
		info, err := svc.Create(context.Background())
		backupDone <- result{info: info, err: err}
	}()
	select {
	case <-backupDone:
		t.Fatal("backup completed while restore held the shared gate")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case got := <-backupDone:
		if got.err != nil {
			t.Fatalf("backup after release: %v", got.err)
		}
		flagRows, err := svc.ReadMessageFlags(got.info.Name)
		if err != nil || len(flagRows) != 1 || len(flagRows[0].Flags) != 2 || flagRows[0].Flags[0] != `\Answered` {
			t.Fatalf("ReadMessageFlags = %+v, err=%v", flagRows, err)
		}
		rows, err := svc.ReadCoreRows(got.info.Name)
		if err != nil || len(rows["mailboxes"]) != 1 {
			t.Fatalf("mailboxes export = %+v, err=%v", rows["mailboxes"], err)
		}
		if gotQuota := rows["users"][0]["quota_bytes"]; gotQuota != float64(5<<30) {
			t.Fatalf("quota_bytes round-trip = %v", gotQuota)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("backup did not proceed after restore release")
	}

	// Reverse direction: an in-flight backup blocks a restore gate acquisition.
	releaseCreate, err := svc.acquireGate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	if _, err := svc.AcquireRestore(ctx); err == nil {
		t.Fatal("restore gate acquired while backup held the gate")
	}
	releaseCreate()
}

func TestPruneWaitsForRestoreGateAndReleases(t *testing.T) {
	svc := &Service{Dir: t.TempDir()}
	base := time.Now().Add(-time.Hour)
	for i, name := range []string{"backup-1.zip", "backup-2.zip", "backup-3.zip"} {
		path := filepath.Join(svc.Dir, name)
		if err := os.WriteFile(path, []byte("z"), 0o600); err != nil {
			t.Fatal(err)
		}
		stamp := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}

	release, err := svc.AcquireRestore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	type pruneResult struct {
		removed []string
		err     error
	}
	done := make(chan pruneResult, 1)
	go func() {
		removed, err := svc.Prune(1)
		done <- pruneResult{removed: removed, err: err}
	}()
	select {
	case <-done:
		release()
		t.Fatal("prune ran while restore held the shared gate")
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(filepath.Join(svc.Dir, "backup-1.zip")); err != nil {
		release()
		t.Fatalf("prune deleted files before gate release: %v", err)
	}
	release()
	select {
	case got := <-done:
		if got.err != nil || len(got.removed) != 2 {
			t.Fatalf("prune after release = %+v, err=%v", got.removed, got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("prune deadlocked after restore released the gate")
	}
	// Gate must still be reacquirable (no leaked permit).
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	releaseAgain, err := svc.AcquireRestore(ctx)
	if err != nil {
		t.Fatalf("reacquire gate after prune: %v", err)
	}
	releaseAgain()
}
