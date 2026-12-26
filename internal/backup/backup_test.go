package backup

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeExporter struct{}

func (fakeExporter) ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

func TestCreateListVerify(t *testing.T) {
	mailDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(mailDir, "alice"), 0o700)
	_ = os.WriteFile(filepath.Join(mailDir, "alice", "msg.eml"), []byte("Subject: test\r\n\r\nhi"), 0o600)
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	list, err := svc.List()
	if err != nil || len(list) != 1 || list[0].Name != info.Name {
		t.Fatalf("list mismatch: %v %v", list, err)
	}
	m, err := svc.Verify(info.Name)
	if err != nil || len(m.Files) != 2 {
		t.Fatalf("verify: %v files=%d", err, len(m.Files))
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	names := []string{
		"backup-20260101-000000.zip",
		"backup-20260102-000000.zip",
		"backup-20260103-000000.zip",
		"backup-20260104-000000.zip",
	}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: dir}
	removed, err := svc.Prune(2)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(removed) != 2 {
		t.Fatalf("expected 2 removed, got %v", removed)
	}
	for _, keep := range names[2:] {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("newest backup %s should remain: %v", keep, err)
		}
	}
	for _, gone := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("old backup %s should be removed", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatalf("unrelated file should remain: %v", err)
	}
}

func TestSchedulerCreatesAndPrunes(t *testing.T) {
	mailDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(mailDir, "alice"), 0o700)
	_ = os.WriteFile(filepath.Join(mailDir, "alice", "msg.eml"), []byte("Subject: test\r\n\r\nhi"), 0o600)
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go svc.RunScheduler(ctx, 25*time.Millisecond, 2)

	deadline := time.Now().Add(3 * time.Second)
	for {
		items, err := svc.List()
		if err == nil && len(items) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduler did not create backups in time: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(120 * time.Millisecond)
	cancel()
	time.Sleep(20 * time.Millisecond)
	items, err := svc.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) == 0 || len(items) > 2 {
		t.Fatalf("expected 1-2 retained backups, got %d", len(items))
	}
}

func TestRestoreMaildirStreamsFiles(t *testing.T) {
	mailDir := t.TempDir()
	msgPath := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	want := []byte("Subject: restored\r\n\r\nhello")
	if err := os.WriteFile(msgPath, want, 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	restoreRoot := t.TempDir()
	dest := filepath.Join(restoreRoot, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	stats, err := svc.RestoreMaildir(info.Name, restoreRoot)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if stats.FilesRestored != 1 || stats.FilesFailed != 0 || stats.BytesRestored != int64(len(want)) {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	wantPath := "alice@example.com/INBOX/cur/msg.eml"
	if len(stats.RestoredPaths) != 1 || stats.RestoredPaths[0] != wantPath {
		t.Fatalf("RestoredPaths = %v, want [%s]", stats.RestoredPaths, wantPath)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(want) {
		t.Fatalf("restored content = %q, %v", got, err)
	}
	rows, err := svc.ReadCoreRows(info.Name)
	if err != nil || len(rows["users"]) != 1 {
		t.Fatalf("core rows = %v, %v", rows, err)
	}
}

func TestRestoreMaildirRejectsTraversalAndContinues(t *testing.T) {
	backupDir := t.TempDir()
	archivePath := filepath.Join(backupDir, "unsafe.zip")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range map[string]string{
		"maildir/alice@example.com/INBOX/cur/good.eml": "good",
		"maildir/../escape.txt":                        "bad",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	dest := filepath.Join(parent, "maildir")
	svc := &Service{Dir: backupDir}
	stats, err := svc.RestoreMaildir("unsafe.zip", dest)
	if err == nil || !strings.Contains(err.Error(), "invalid restore path") {
		t.Fatalf("expected invalid path error, got %v", err)
	}
	if stats.FilesRestored != 1 || stats.FilesFailed != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("path traversal wrote outside restore root: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "alice@example.com", "INBOX", "cur", "good.eml"))
	if err != nil || string(got) != "good" {
		t.Fatalf("safe file was not restored: %q, %v", got, err)
	}
}

func TestVerifyRejectsMissingAndUnexpectedEntries(t *testing.T) {
	mailDir := t.TempDir()
	msgPath := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msgPath, []byte("Subject: verify\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	original, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		name     string
		skip     string
		extra    string
		wantText string
	}{
		{name: "missing-mail.zip", skip: "maildir/alice@example.com/INBOX/cur/msg.eml", wantText: "archive missing"},
		{name: "missing-core.zip", skip: "database/core.json", wantText: "archive missing"},
		{name: "extra-entry.zip", extra: "maildir/alice@example.com/INBOX/cur/extra.eml", wantText: "unexpected archive entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rewriteArchive(t, filepath.Join(svc.Dir, original.Name), filepath.Join(svc.Dir, tc.name), tc.skip, tc.extra)
			if _, err := svc.Verify(tc.name); err == nil || !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("Verify(%s) error = %v, want text %q", tc.name, err, tc.wantText)
			}
		})
	}
}

func rewriteArchive(t *testing.T, srcPath, destPath, skip, extra string) {
	t.Helper()
	src, err := zip.OpenReader(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dest, err := os.Create(destPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(dest)
	for _, entry := range src.File {
		if entry.Name == skip {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(entry.Name)
		if err != nil {
			rc.Close()
			t.Fatal(err)
		}
		if _, err := io.Copy(w, rc); err != nil {
			rc.Close()
			t.Fatal(err)
		}
		if err := rc.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if extra != "" {
		w, err := zw.Create(extra)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("unexpected")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dest.Close(); err != nil {
		t.Fatal(err)
	}
}
