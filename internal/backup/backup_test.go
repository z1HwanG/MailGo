package backup

import (
	"context"
	"os"
	"path/filepath"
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
