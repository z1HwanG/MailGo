package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type indexCheckerExporter struct {
	check func(owner, relpath string) (bool, error)
	calls int
}

func (e *indexCheckerExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

func (e *indexCheckerExporter) HasMessageIndex(_ context.Context, owner, relpath string) (bool, error) {
	e.calls++
	return e.check(owner, relpath)
}

func writeBackupTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCreateFiltersUnindexedDedicatedDsnFilesOnly(t *testing.T) {
	const dsn = "mailgo-dsn-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.mailgo"
	mailDir := t.TempDir()
	writeBackupTestFile(t, mailDir, "alice@example.com/new/ordinary-1.eml", "Subject: ordinary 1\r\n\r\nbody")
	writeBackupTestFile(t, mailDir, "alice@example.com/new/ordinary-2.eml", "Subject: ordinary 2\r\n\r\nbody")
	writeBackupTestFile(t, mailDir, "alice@example.com/new/mailgo-dsn-not-hex.mailgo", "Subject: similar\r\n\r\nbody")
	writeBackupTestFile(t, mailDir, "alice@example.com/new/"+dsn, "Subject: pending\r\n\r\nbody")
	writeBackupTestFile(t, mailDir, "alice@example.com/.Archive/new/"+dsn+";2,S", "Subject: delivered\r\n\r\nbody")
	checker := &indexCheckerExporter{check: func(owner, relpath string) (bool, error) {
		switch {
		case owner == "alice@example.com" && relpath == "new/"+dsn:
			return false, nil
		case owner == "alice@example.com" && relpath == ".Archive/new/"+dsn+";2,S":
			return true, nil
		default:
			t.Fatalf("unexpected index check owner=%q relpath=%q", owner, relpath)
			return false, nil
		}
	}}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: checker}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	if checker.calls != 2 {
		t.Fatalf("index checks = %d, want only the two exact DSN files", checker.calls)
	}
	m, err := svc.Verify(info.Name)
	if err != nil {
		t.Fatalf("verify backup: %v", err)
	}
	maildirEntries := map[string]bool{}
	for name := range m.Files {
		if strings.HasPrefix(name, "maildir/") {
			maildirEntries[strings.TrimPrefix(name, "maildir/")] = true
		}
	}
	for _, want := range []string{
		"alice@example.com/new/ordinary-1.eml",
		"alice@example.com/new/ordinary-2.eml",
		"alice@example.com/new/mailgo-dsn-not-hex.mailgo",
		"alice@example.com/.Archive/new/" + dsn + ";2,S",
	} {
		if !maildirEntries[want] {
			t.Fatalf("archive missing %s: %v", want, maildirEntries)
		}
	}
	if maildirEntries["alice@example.com/new/"+dsn] {
		t.Fatal("archive included unindexed dedicated DSN file")
	}
}

func TestCreateFailsExplicitlyOnIndexCheckErrorOrMissingChecker(t *testing.T) {
	const dsn = "mailgo-dsn-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.mailgo"
	for _, tc := range []struct {
		name    string
		export  Exporter
		wantErr string
	}{
		{
			name: "checker error",
			export: &indexCheckerExporter{check: func(owner, relpath string) (bool, error) {
				return false, errors.New("database unavailable")
			}},
			wantErr: "database unavailable",
		},
		{
			name:    "missing checker",
			export:  fakeExporter{},
			wantErr: "cannot check message index",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mailDir := t.TempDir()
			writeBackupTestFile(t, mailDir, "alice@example.com/new/"+dsn, "Subject: pending\r\n\r\nbody")
			backupDir := t.TempDir()
			svc := &Service{Dir: backupDir, Maildir: mailDir, Export: tc.export}
			if _, err := svc.Create(context.Background()); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Create error = %v, want containing %q", err, tc.wantErr)
			}
			entries, err := os.ReadDir(backupDir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("failed backup left archive files: %d err=%v", len(entries), err)
			}
		})
	}
}
