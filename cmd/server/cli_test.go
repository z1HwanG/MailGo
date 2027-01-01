package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
)

type cliFakeExporter struct{}

func (cliFakeExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{
		"users":   {{"email": "alice@example.com"}},
		"domains": {{"name": "example.com"}},
	}, nil
}

func createCLIEncryptedArchive(t *testing.T, key string) string {
	t.Helper()
	mailDir := t.TempDir()
	msg := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msg, []byte("Subject: cli\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &backup.Service{
		Dir: t.TempDir(), Maildir: mailDir, Export: cliFakeExporter{}, EncryptionKey: key,
	}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create synthetic encrypted archive: %v", err)
	}
	return filepath.Join(svc.Dir, info.Name)
}

func createLegacyArchiveWithoutSnapshot(t *testing.T) string {
	t.Helper()
	core := []byte(`{"users":[],"domains":[]}`)
	sum := sha256.Sum256(core)
	manifest, err := json.Marshal(backup.Manifest{
		Version: "1",
		Files:   map[string]string{"database/core.json": hex.EncodeToString(sum[:])},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "legacy.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range map[string][]byte{"database/core.json": core, "manifest.json": manifest} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestBackupExtractConfigCLIWithSyntheticArchive(t *testing.T) {
	const key = "correct horse battery staple cli key"
	const adminSecret = "cli-admin-secret-value"
	const dbSecret = "cli-db-secret-value"
	t.Setenv("MAIL_HOSTNAME", "recover.example.test")
	t.Setenv("DATABASE_URL", "postgres://user:"+dbSecret+"@db/mailgo")
	t.Setenv("ADMIN_TOKEN", adminSecret)
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	archivePath := createCLIEncryptedArchive(t, key)

	// The offline subcommand must work without DATABASE_URL or ADMIN_TOKEN.
	t.Setenv("DATABASE_URL", "")
	t.Setenv("ADMIN_TOKEN", "")
	outPath := filepath.Join(t.TempDir(), "runtime-config.json")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"backup-extract-config", archivePath, outPath}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("cli exit = %d stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("cli success wrote stderr: %q", stderr.String())
	}
	if strings.Contains(stdout.String(), adminSecret) || strings.Contains(stdout.String(), dbSecret) || strings.Contains(stdout.String(), key) {
		t.Fatalf("cli stdout leaked secret material: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), outPath) {
		t.Fatalf("cli stdout missing output path: %q", stdout.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read extracted config: %v", err)
	}
	if strings.Contains(string(data), key) {
		t.Fatal("extracted snapshot contains archive encryption key")
	}
	var snapshot config.RuntimeConfigSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatalf("decode extracted snapshot: %v", err)
	}
	if snapshot.Format != config.RuntimeSnapshotFormat || !snapshot.SecretsIncluded {
		t.Fatalf("snapshot metadata = %+v", snapshot)
	}
	if snapshot.Values["MAIL_HOSTNAME"] != "recover.example.test" || snapshot.Values["ADMIN_TOKEN"] != adminSecret || snapshot.Values["DATABASE_URL"] == "" {
		t.Fatalf("snapshot values = %+v", snapshot.Values)
	}
	if _, ok := snapshot.Values["BACKUP_ENCRYPTION_KEY"]; ok {
		t.Fatal("snapshot must never include BACKUP_ENCRYPTION_KEY")
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(outPath)
		if err != nil {
			t.Fatal(err)
		}
		if perm := st.Mode().Perm(); perm != 0o600 {
			t.Fatalf("output mode = %o, want 600", perm)
		}
	}
}

func TestBackupExtractConfigBinaryEntrypoint(t *testing.T) {
	const key = "correct horse battery staple binary key"
	const adminSecret = "binary-admin-secret"
	t.Setenv("MAIL_HOSTNAME", "binary.example.test")
	t.Setenv("ADMIN_TOKEN", adminSecret)
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	archivePath := createCLIEncryptedArchive(t, key)

	exe := filepath.Join(t.TempDir(), "mailgo")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	buildCtx, buildCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer buildCancel()
	build := exec.CommandContext(buildCtx, "go", "build", "-o", exe, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/server binary: %v\n%s", err, out)
	}
	baseEnv := []string{"BACKUP_ENCRYPTION_KEY=" + key}
	if path := os.Getenv("PATH"); path != "" {
		baseEnv = append(baseEnv, "PATH="+path)
	}
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		baseEnv = append(baseEnv, "SystemRoot="+sysRoot)
	}
	runBinary := func(env []string, args ...string) (int, string, string) {
		t.Helper()
		runCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(runCtx, exe, args...)
		cmd.Env = env
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				t.Fatalf("run binary %v: %v", args, err)
			}
		}
		return code, stdout.String(), stderr.String()
	}

	outPath := filepath.Join(t.TempDir(), "runtime-config.json")
	code, stdout, stderr := runBinary(baseEnv, "backup-extract-config", archivePath, outPath)
	if code != 0 || stderr != "" {
		t.Fatalf("binary extract code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stdout, adminSecret) || strings.Contains(stdout, key) {
		t.Fatalf("binary stdout leaked secret: %q", stdout)
	}
	data, err := os.ReadFile(outPath)
	if err != nil || !strings.Contains(string(data), adminSecret) || strings.Contains(string(data), key) {
		t.Fatalf("binary extracted snapshot invalid: err=%v", err)
	}

	code, stdout, stderr = runBinary(nil, "unknown-command")
	if code != 2 || stderr == "" || strings.Contains(stderr, "DATABASE_URL") {
		t.Fatalf("unknown command code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runBinary(nil, "backup-extract-config")
	if code != 2 || stderr == "" || strings.Contains(stderr, "DATABASE_URL") {
		t.Fatalf("bad args code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestBackupExtractConfigPlaintextSnapshot(t *testing.T) {
	const adminSecret = "plain-snapshot-admin-secret"
	t.Setenv("MAIL_HOSTNAME", "plain.example.test")
	t.Setenv("ADMIN_TOKEN", adminSecret)
	t.Setenv("BACKUP_ENCRYPTION_KEY", "")
	mailDir := t.TempDir()
	msg := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msg, []byte("Subject: plain\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &backup.Service{Dir: t.TempDir(), Maildir: mailDir, Export: cliFakeExporter{}, AllowPlaintext: true}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create synthetic plaintext archive: %v", err)
	}
	if info.Encrypted || !strings.HasSuffix(info.Name, ".zip") {
		t.Fatalf("plaintext backup info = %+v", info)
	}
	archivePath := filepath.Join(svc.Dir, info.Name)
	outPath := filepath.Join(t.TempDir(), "runtime-config.json")
	var stdout, stderr bytes.Buffer
	code := runCLI([]string{"backup-extract-config", archivePath, outPath}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("plaintext extract code=%d stderr=%q", code, stderr.String())
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot config.RuntimeConfigSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.SecretsIncluded || snapshot.Values["MAIL_HOSTNAME"] != "plain.example.test" {
		t.Fatalf("plaintext snapshot = %+v", snapshot)
	}
	if strings.Contains(string(data), adminSecret) || strings.Contains(stdout.String(), adminSecret) {
		t.Fatal("plaintext snapshot extraction leaked a secret")
	}
}

func TestBackupExtractConfigCLIErrorsDoNotCreateOrOverwrite(t *testing.T) {
	const key = "correct horse battery staple cli key"
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	archivePath := createCLIEncryptedArchive(t, key)

	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := runCLI(args, &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	t.Run("argument errors", func(t *testing.T) {
		for _, args := range [][]string{
			nil,
			{"unknown-command"},
			{"backup-extract-config"},
			{"backup-extract-config", archivePath},
			{"backup-extract-config", archivePath, "a", "b"},
		} {
			code, _, stderr := run(args...)
			if code != 2 || stderr == "" {
				t.Fatalf("args %v: code=%d stderr=%q, want usage error exit 2", args, code, stderr)
			}
		}
	})

	t.Run("existing output is not overwritten", func(t *testing.T) {
		outPath := filepath.Join(t.TempDir(), "existing.json")
		if err := os.WriteFile(outPath, []byte("keep-existing"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := run("backup-extract-config", archivePath, outPath)
		if code == 0 || !strings.Contains(stderr, "already exists") {
			t.Fatalf("existing output: code=%d stderr=%q", code, stderr)
		}
		data, err := os.ReadFile(outPath)
		if err != nil || string(data) != "keep-existing" {
			t.Fatalf("existing output changed: %q, %v", data, err)
		}
	})

	t.Run("missing key", func(t *testing.T) {
		t.Setenv("BACKUP_ENCRYPTION_KEY", "")
		outPath := filepath.Join(t.TempDir(), "out.json")
		code, stdout, stderr := run("backup-extract-config", archivePath, outPath)
		if code == 0 || !strings.Contains(stderr, "BACKUP_ENCRYPTION_KEY") {
			t.Fatalf("missing key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if _, err := os.Stat(outPath); !os.IsNotExist(err) {
			t.Fatalf("missing key created output: %v", err)
		}
		t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	})

	t.Run("wrong key", func(t *testing.T) {
		t.Setenv("BACKUP_ENCRYPTION_KEY", "wrong key wrong key wrong key")
		outPath := filepath.Join(t.TempDir(), "out.json")
		code, stdout, stderr := run("backup-extract-config", archivePath, outPath)
		if code == 0 || !strings.Contains(stderr, "decryption failed") {
			t.Fatalf("wrong key: code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		if strings.Contains(stderr, "wrong key wrong key wrong key") {
			t.Fatalf("stderr leaked key: %q", stderr)
		}
		if _, err := os.Stat(outPath); !os.IsNotExist(err) {
			t.Fatalf("wrong key created output: %v", err)
		}
		t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	})

	t.Run("invalid archive path types", func(t *testing.T) {
		outPath := filepath.Join(t.TempDir(), "out.json")
		textPath := filepath.Join(t.TempDir(), "not-an-archive.txt")
		if err := os.WriteFile(textPath, []byte("plain"), 0o600); err != nil {
			t.Fatal(err)
		}
		dirPath := filepath.Join(t.TempDir(), "directory.zip")
		if err := os.Mkdir(dirPath, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{textPath, dirPath} {
			code, _, stderr := run("backup-extract-config", path, outPath)
			if code == 0 || stderr == "" {
				t.Fatalf("invalid archive %s: code=%d stderr=%q", path, code, stderr)
			}
			if _, err := os.Stat(outPath); !os.IsNotExist(err) {
				t.Fatalf("invalid archive %s created output: %v", path, err)
			}
		}
	})

	t.Run("legacy archive without snapshot", func(t *testing.T) {
		legacyPath := createLegacyArchiveWithoutSnapshot(t)
		outPath := filepath.Join(t.TempDir(), "out.json")
		code, _, stderr := run("backup-extract-config", legacyPath, outPath)
		if code == 0 || !strings.Contains(stderr, "snapshot missing") {
			t.Fatalf("legacy archive: code=%d stderr=%q", code, stderr)
		}
		if _, err := os.Stat(outPath); !os.IsNotExist(err) {
			t.Fatalf("legacy archive created output: %v", err)
		}
	})

	t.Run("corrupt and truncated archive", func(t *testing.T) {
		raw, err := os.ReadFile(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		corrupt := append([]byte(nil), raw...)
		corrupt[len(corrupt)-1] ^= 0x01
		corruptPath := filepath.Join(t.TempDir(), "corrupt.zip.enc")
		if err := os.WriteFile(corruptPath, corrupt, 0o600); err != nil {
			t.Fatal(err)
		}
		truncatedPath := filepath.Join(t.TempDir(), "truncated.zip.enc")
		if err := os.WriteFile(truncatedPath, raw[:len(raw)-5], 0o600); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{corruptPath, truncatedPath} {
			outPath := filepath.Join(t.TempDir(), "out.json")
			code, _, stderr := run("backup-extract-config", path, outPath)
			if code == 0 || !strings.Contains(stderr, "decryption failed") {
				t.Fatalf("bad archive %s: code=%d stderr=%q", path, code, stderr)
			}
			if _, err := os.Stat(outPath); !os.IsNotExist(err) {
				t.Fatalf("bad archive %s created output: %v", path, err)
			}
		}
	})
}
