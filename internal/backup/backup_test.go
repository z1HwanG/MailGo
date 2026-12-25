package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
