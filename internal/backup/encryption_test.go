package backup

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_BACKUP_UPLOAD_HELPER") == "1" {
		os.Exit(runUploadHookHelper())
	}
	os.Exit(m.Run())
}

func runUploadHookHelper() int {
	for _, secret := range []string{
		"ADMIN_TOKEN", "DATABASE_URL", "BACKUP_ENCRYPTION_KEY",
		"RELAY_PASSWORD", "BOOTSTRAP_ADMIN_PASSWORD", "UNLISTED_SECRET",
		"MAILGO_TEST_DATABASE_URL",
	} {
		if _, ok := os.LookupEnv(secret); ok {
			return 9
		}
	}
	if len(os.Args) != 2 {
		return 8
	}
	archivePath := os.Args[1]
	if !filepath.IsAbs(archivePath) {
		return 4
	}
	st, err := os.Stat(archivePath)
	if err != nil || !st.Mode().IsRegular() {
		return 5
	}
	mode := os.Getenv("BACKUP_UPLOAD_HELPER_MODE")
	switch mode {
	case "fail":
		fmt.Fprintln(os.Stderr, "SECRET_STDERR_SHOULD_NOT_LEAK")
		return 3
	case "sleep":
		time.Sleep(5 * time.Second)
		return 0
	case "remove_archive":
		_ = os.Remove(archivePath)
		return 0
	case "ops_race":
		lockPath := os.Getenv("BACKUP_UPLOAD_HELPER_LOCK")
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			_ = os.WriteFile(os.Getenv("BACKUP_UPLOAD_HELPER_START"), []byte("started"), 0o600)
			releasePath := os.Getenv("BACKUP_UPLOAD_HELPER_RELEASE")
			deadline := time.Now().Add(15 * time.Second)
			for {
				if _, statErr := os.Stat(releasePath); statErr == nil {
					break
				}
				if time.Now().After(deadline) {
					return 9
				}
				time.Sleep(10 * time.Millisecond)
			}
			if os.Getenv("BACKUP_UPLOAD_HELPER_A_RESULT") == "fail" {
				return 3
			}
			return 0
		}
		if os.Getenv("BACKUP_UPLOAD_HELPER_B_MODE") == "fail" {
			return 3
		}
		return 0
	case "encrypted":
		if !strings.HasSuffix(archivePath, EncryptedArchiveSuffix) {
			return 6
		}
		f, err := os.Open(archivePath)
		if err != nil {
			return 5
		}
		header := make([]byte, 8)
		_, readErr := f.Read(header)
		_ = f.Close()
		if readErr != nil || bytes.HasPrefix(header, []byte("PK")) {
			return 7
		}
		return 0
	default:
		return 0
	}
}

func uploadHelperEnv(mode string) []string {
	return []string{"GO_WANT_BACKUP_UPLOAD_HELPER=1", "BACKUP_UPLOAD_HELPER_MODE=" + mode}
}

func uploadHelperCommand(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func TestEncryptedBackupRoundTripStreamsAndRestores(t *testing.T) {
	const key = "correct horse battery staple backup key"
	mailDir := t.TempDir()
	payload := make([]byte, encryptedChunkSize*2+1234)
	if _, err := cryptorand.Read(payload); err != nil {
		t.Fatal(err)
	}
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/big.eml", string(payload))
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/small.eml", "Subject: top-secret-marker\r\n\r\nhello")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: flagsExporter{}, EncryptionKey: key}

	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create encrypted: %v", err)
	}
	if !info.Encrypted || !strings.HasSuffix(info.Name, EncryptedArchiveSuffix) {
		t.Fatalf("encrypted info = %+v, want .zip.enc", info)
	}
	raw, err := os.ReadFile(filepath.Join(svc.Dir, info.Name))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(raw, []byte("PK")) {
		t.Fatal("encrypted archive starts with plaintext ZIP magic")
	}
	if bytes.Contains(raw, []byte("top-secret-marker")) || bytes.Contains(raw, []byte("alice@example.com")) {
		t.Fatal("encrypted archive contains plaintext content")
	}
	if entries, err := filepath.Glob(filepath.Join(svc.Dir, "*")); err != nil || len(entries) != 3 {
		t.Fatalf("backup dir entries = %v, err=%v; want archive + upload status + ops status", entries, err)
	}

	m, err := svc.Verify(info.Name)
	if err != nil {
		t.Fatalf("verify encrypted: %v", err)
	}
	for _, want := range []string{"database/core.json", RuntimeConfigEntry, messageFlagsEntry, "maildir/alice@example.com/INBOX/cur/big.eml"} {
		if _, ok := m.Files[want]; !ok {
			t.Fatalf("encrypted manifest missing %s: %v", want, m.Files)
		}
	}
	rows, err := svc.ReadCoreRows(info.Name)
	if err != nil || len(rows["users"]) == 0 {
		t.Fatalf("ReadCoreRows encrypted = %v, %v", rows, err)
	}
	flags, err := svc.ReadMessageFlags(info.Name)
	if err != nil || len(flags) != 1 {
		t.Fatalf("ReadMessageFlags encrypted = %+v, %v", flags, err)
	}
	if _, err := svc.ReadRuntimeConfig(info.Name); err != nil {
		t.Fatalf("ReadRuntimeConfig encrypted: %v", err)
	}

	restoreRoot := t.TempDir()
	stats, err := svc.RestoreMaildir(info.Name, restoreRoot)
	if err != nil {
		t.Fatalf("restore encrypted: %v", err)
	}
	if stats.FilesRestored != 2 || stats.FilesFailed != 0 {
		t.Fatalf("encrypted restore stats = %+v", stats)
	}
	got, err := os.ReadFile(filepath.Join(restoreRoot, "alice@example.com", "INBOX", "cur", "big.eml"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("restored large file mismatch: len=%d err=%v", len(got), err)
	}
	if _, err := os.Stat(filepath.Join(restoreRoot, "config")); !os.IsNotExist(err) {
		t.Fatalf("restore should not write config snapshot into live tree: %v", err)
	}
	if list, err := svc.List(); err != nil || len(list) != 1 || !list[0].Encrypted || list[0].Upload.State != UploadStateDisabled {
		t.Fatalf("list encrypted = %+v, %v", list, err)
	}
}

func TestLegacyPlaintextArchiveStillWorksWithEncryptionKeyConfigured(t *testing.T) {
	const key = "correct horse battery staple backup key"
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/legacy.eml", "Subject: legacy\r\n\r\nplain")
	backupDir := t.TempDir()
	legacySvc := &Service{Dir: backupDir, Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true}
	if got := legacySvc.EncryptionMode(); got != EncryptionModePlaintext {
		t.Fatalf("plaintext mode = %s, want %s", got, EncryptionModePlaintext)
	}
	legacy, err := legacySvc.Create(context.Background())
	if err != nil {
		t.Fatalf("legacy create: %v", err)
	}
	if legacy.Encrypted || !strings.HasSuffix(legacy.Name, ".zip") {
		t.Fatalf("legacy info = %+v, want plaintext .zip", legacy)
	}
	encryptedSvc := &Service{Dir: backupDir, Maildir: mailDir, Export: fakeExporter{}, EncryptionKey: key, AllowPlaintext: true}
	if got := encryptedSvc.EncryptionMode(); got != EncryptionModeEncrypted {
		t.Fatalf("encrypted mode = %s, want %s", got, EncryptionModeEncrypted)
	}
	if _, err := encryptedSvc.Verify(legacy.Name); err != nil {
		t.Fatalf("verify legacy with key configured: %v", err)
	}
	// A host without a key refuses new archives but keeps the legacy one usable.
	blocked := &Service{Dir: backupDir, Maildir: mailDir, Export: fakeExporter{}}
	if got := blocked.EncryptionMode(); got != EncryptionModeBlocked {
		t.Fatalf("blocked mode = %s, want %s", got, EncryptionModeBlocked)
	}
	if _, err := blocked.Verify(legacy.Name); err != nil {
		t.Fatalf("verify legacy while new backups are blocked: %v", err)
	}
	if stats, err := blocked.RestoreMaildir(legacy.Name, t.TempDir()); err != nil || stats.FilesRestored != 1 {
		t.Fatalf("restore legacy while blocked: stats=%+v err=%v", stats, err)
	}
	if _, err := blocked.Create(context.Background()); err == nil {
		t.Fatal("blocked host must refuse a new archive")
	}
	if rows, err := encryptedSvc.ReadCoreRows(legacy.Name); err != nil || len(rows) == 0 {
		t.Fatalf("ReadCoreRows legacy = %v, %v", rows, err)
	}
	restoreRoot := t.TempDir()
	if stats, err := encryptedSvc.RestoreMaildir(legacy.Name, restoreRoot); err != nil || stats.FilesRestored != 1 {
		t.Fatalf("restore legacy with key configured: stats=%+v err=%v", stats, err)
	}
	encrypted, err := encryptedSvc.Create(context.Background())
	if err != nil {
		t.Fatalf("encrypted create beside legacy: %v", err)
	}
	list, err := encryptedSvc.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("mixed list = %+v, err=%v", list, err)
	}
	foundLegacy, foundEncrypted := false, false
	for _, item := range list {
		if item.Name == legacy.Name && !item.Encrypted {
			foundLegacy = true
		}
		if item.Name == encrypted.Name && item.Encrypted {
			foundEncrypted = true
		}
	}
	if !foundLegacy || !foundEncrypted {
		t.Fatalf("mixed list flags wrong: %+v", list)
	}
}

func TestEncryptedArchiveRejectsMissingWrongKeyCorruptionAndTruncation(t *testing.T) {
	const key = "correct horse battery staple backup key"
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: protected\r\n\r\nbody")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, EncryptionKey: key}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(svc.Dir, info.Name)
	original, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}

	missing := &Service{Dir: svc.Dir, EncryptionKey: "", UploadCommand: ""}
	if _, err := missing.Verify(info.Name); !errors.Is(err, ErrBackupEncryptionKeyMissing) || !strings.Contains(err.Error(), "BACKUP_ENCRYPTION_KEY") {
		t.Fatalf("missing key Verify error = %v", err)
	}
	if _, err := missing.ReadCoreRows(info.Name); !errors.Is(err, ErrBackupEncryptionKeyMissing) {
		t.Fatalf("missing key ReadCoreRows error = %v", err)
	}
	dest := t.TempDir()
	if _, err := missing.StageRestore(context.Background(), info.Name, dest); !errors.Is(err, ErrBackupEncryptionKeyMissing) {
		t.Fatalf("missing key StageRestore error = %v", err)
	}
	assertNoRestoreStaging(t, dest)

	wrong := &Service{Dir: svc.Dir, EncryptionKey: "wrong passphrase wrong passphrase"}
	if _, err := wrong.Verify(info.Name); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("wrong key Verify error = %v", err)
	}
	if _, err := wrong.ReadCoreRows(info.Name); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("wrong key ReadCoreRows error = %v", err)
	}
	if _, err := wrong.StageRestore(context.Background(), info.Name, dest); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("wrong key StageRestore error = %v", err)
	}
	assertNoRestoreStaging(t, dest)

	writeVariant := func(name string, data []byte) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(svc.Dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	corrupt := append([]byte(nil), original...)
	corrupt[encryptedHeaderSize+100] ^= 0x80
	corruptName := writeVariant("corrupt-data.zip.enc", corrupt)
	if _, err := svc.Verify(corruptName); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("corrupt data Verify error = %v", err)
	}
	corruptMeta := append([]byte(nil), original...)
	corruptMeta[len(corruptMeta)-1] ^= 0x01
	corruptMetaName := writeVariant("corrupt-meta.zip.enc", corruptMeta)
	if _, err := svc.Verify(corruptMetaName); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("corrupt metadata Verify error = %v", err)
	}
	truncatedName := writeVariant("truncated.zip.enc", original[:len(original)-10])
	if _, err := svc.Verify(truncatedName); !errors.Is(err, ErrBackupDecryptionFailed) || !strings.Contains(err.Error(), "truncated") {
		t.Fatalf("truncated Verify error = %v", err)
	}
	recordSize := encryptedChunkSize + encryptedTagSize
	truncatedChunkName := writeVariant("truncated-chunk.zip.enc", original[:len(original)-recordSize])
	if _, err := svc.Verify(truncatedChunkName); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("truncated full chunk Verify error = %v", err)
	}
	appended := append(append([]byte(nil), original...), make([]byte, recordSize)...)
	appendedName := writeVariant("appended.zip.enc", appended)
	if _, err := svc.Verify(appendedName); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("appended chunk Verify error = %v", err)
	}

	// A rejected encrypted restore must leave existing destination files untouched.
	dest = t.TempDir()
	existing := filepath.Join(dest, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(existing), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StageRestore(context.Background(), corruptName, dest); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("corrupt StageRestore error = %v", err)
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "existing" {
		t.Fatalf("existing data changed by failed restore: %q, %v", got, err)
	}
	assertNoRestoreStaging(t, dest)
}

func TestRuntimeConfigSnapshotPrivacy(t *testing.T) {
	const key = "correct horse battery staple backup key"
	t.Setenv("MAIL_HOSTNAME", "mail.example.test")
	t.Setenv("BACKUP_UPLOAD_TIMEOUT", "7m")
	t.Setenv("DATABASE_URL", "postgres://user:plaintext-db-pass@db/mailgo")
	t.Setenv("ADMIN_TOKEN", "plaintext-admin-token")
	t.Setenv("RELAY_PASSWORD", "plaintext-relay-pass")
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD", "plaintext-bootstrap-pass")
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	t.Setenv("UNLISTED_SECRET", "unlisted-secret-value")
	t.Setenv("MAILGO_TEST_DATABASE_URL", "test-db-secret-value")

	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: snapshot\r\n\r\nbody")
	plainSvc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true}
	plain, err := plainSvc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	plainSnap, err := plainSvc.ReadRuntimeConfig(plain.Name)
	if err != nil {
		t.Fatal(err)
	}
	if plainSnap.SecretsIncluded || plainSnap.Format != "mailgo-runtime-config-v1" {
		t.Fatalf("plaintext snapshot metadata = %+v", plainSnap)
	}
	if plainSnap.Values["MAIL_HOSTNAME"] != "mail.example.test" || plainSnap.Values["BACKUP_UPLOAD_TIMEOUT"] != "7m" {
		t.Fatalf("plaintext snapshot missing non-secret values: %+v", plainSnap.Values)
	}
	for _, secretKey := range []string{"DATABASE_URL", "ADMIN_TOKEN", "RELAY_PASSWORD", "BOOTSTRAP_ADMIN_PASSWORD", "BACKUP_ENCRYPTION_KEY", "UNLISTED_SECRET", "MAILGO_TEST_DATABASE_URL"} {
		if _, ok := plainSnap.Values[secretKey]; ok {
			t.Fatalf("plaintext snapshot leaked key %s", secretKey)
		}
	}
	plainRaw, err := os.ReadFile(filepath.Join(plainSvc.Dir, plain.Name))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{key, "plaintext-db-pass", "plaintext-admin-token", "plaintext-relay-pass", "plaintext-bootstrap-pass", "unlisted-secret-value", "test-db-secret-value"} {
		if bytes.Contains(plainRaw, []byte(secret)) {
			t.Fatalf("plaintext archive bytes contain secret %q", secret)
		}
	}

	encSvc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, EncryptionKey: key}
	enc, err := encSvc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encSnap, err := encSvc.ReadRuntimeConfig(enc.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !encSnap.SecretsIncluded {
		t.Fatalf("encrypted snapshot should include secrets: %+v", encSnap)
	}
	for _, secretKey := range []string{"DATABASE_URL", "ADMIN_TOKEN", "RELAY_PASSWORD", "BOOTSTRAP_ADMIN_PASSWORD"} {
		if encSnap.Values[secretKey] == "" {
			t.Fatalf("encrypted snapshot missing secret key %s", secretKey)
		}
	}
	for _, neverKey := range []string{"BACKUP_ENCRYPTION_KEY", "UNLISTED_SECRET", "MAILGO_TEST_DATABASE_URL"} {
		if _, ok := encSnap.Values[neverKey]; ok {
			t.Fatalf("encrypted snapshot must never include %s", neverKey)
		}
	}
	for _, value := range encSnap.Values {
		if strings.Contains(value, key) {
			t.Fatal("encrypted snapshot contains the backup encryption key")
		}
	}
	encRaw, err := os.ReadFile(filepath.Join(encSvc.Dir, enc.Name))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encRaw, []byte(key)) {
		t.Fatal("encrypted archive bytes contain the backup encryption key")
	}
	// Verification/reading never applies the snapshot to the live process configuration.
	t.Setenv("MAIL_HOSTNAME", "still-current.example")
	if _, err := encSvc.Verify(enc.Name); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("MAIL_HOSTNAME"); got != "still-current.example" {
		t.Fatalf("backup read changed live config: %q", got)
	}
}

func TestUploadHookSuccessFailureTimeoutAndEncryptedPath(t *testing.T) {
	const key = "correct horse battery staple backup key"
	t.Setenv("ADMIN_TOKEN", "parent-secret-admin-token")
	t.Setenv("DATABASE_URL", "postgres://user:parent-secret-db-pass@db/mailgo")
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: upload\r\n\r\nbody")
	exe := uploadHelperCommand(t)

	t.Run("success with plaintext archive", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true,
			UploadCommand: exe,
			uploadEnv:     uploadHelperEnv("ok"),
		}
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("create with upload success: %v", err)
		}
		if info.Upload.State != UploadStateSuccess || info.Upload.Error != "" {
			t.Fatalf("upload status = %+v, want success", info.Upload)
		}
		if _, err := svc.Verify(info.Name); err != nil {
			t.Fatalf("uploaded archive corrupted: %v", err)
		}
		list, err := svc.List()
		if err != nil || len(list) != 1 || list[0].Upload.State != UploadStateSuccess {
			t.Fatalf("list after upload success = %+v, %v", list, err)
		}
	})

	t.Run("success with encrypted ciphertext path", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, EncryptionKey: key,
			UploadCommand: exe,
			uploadEnv:     uploadHelperEnv("encrypted"),
		}
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("create encrypted with upload: %v", err)
		}
		if info.Upload.State != UploadStateSuccess || !info.Encrypted {
			t.Fatalf("encrypted upload status = %+v encrypted=%v", info.Upload, info.Encrypted)
		}
		if _, err := svc.Verify(info.Name); err != nil {
			t.Fatalf("encrypted uploaded archive corrupted: %v", err)
		}
	})

	t.Run("failure keeps local archive and sanitizes status", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true,
			UploadCommand: exe,
			uploadEnv:     uploadHelperEnv("fail"),
		}
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("upload failure should not fail backup creation: %v", err)
		}
		if info.Upload.State != UploadStateFailed || info.Upload.ExitCode == nil || *info.Upload.ExitCode != 3 {
			t.Fatalf("upload failure status = %+v", info.Upload)
		}
		if strings.Contains(info.Upload.Error, "SECRET") || strings.Contains(info.Upload.Error, exe) {
			t.Fatalf("unsanitized upload error: %q", info.Upload.Error)
		}
		if _, err := os.Stat(filepath.Join(svc.Dir, info.Name)); err != nil {
			t.Fatalf("failed upload lost local archive: %v", err)
		}
		if _, err := svc.Verify(info.Name); err != nil {
			t.Fatalf("failed upload corrupted local archive: %v", err)
		}
		sidecar, err := os.ReadFile(svc.uploadStatusPath(info.Name))
		if err != nil {
			t.Fatalf("read upload sidecar: %v", err)
		}
		if bytes.Contains(sidecar, []byte("SECRET_STDERR")) || bytes.Contains(sidecar, []byte("parent-secret")) {
			t.Fatalf("upload sidecar leaked sensitive data: %s", sidecar)
		}
	})

	t.Run("timeout marks failed without deleting archive", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true,
			UploadCommand: exe,
			UploadTimeout: 100 * time.Millisecond,
			uploadEnv:     uploadHelperEnv("sleep"),
		}
		start := time.Now()
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("timeout should not fail backup creation: %v", err)
		}
		if info.Upload.State != UploadStateFailed || !strings.Contains(info.Upload.Error, "timed out") {
			t.Fatalf("timeout upload status = %+v", info.Upload)
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("upload timeout took too long: %v", time.Since(start))
		}
		if _, err := svc.Verify(info.Name); err != nil {
			t.Fatalf("archive after timeout failed verify: %v", err)
		}
	})

	t.Run("archive removed during upload leaves no orphan sidecar", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true,
			UploadCommand: exe,
			uploadEnv:     uploadHelperEnv("remove_archive"),
		}
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("create with removing hook: %v", err)
		}
		if _, err := os.Stat(svc.uploadStatusPath(info.Name)); !os.IsNotExist(err) {
			t.Fatalf("orphan upload sidecar exists for removed archive: %v", err)
		}
	})

	t.Run("missing executable records start failure", func(t *testing.T) {
		svc := &Service{
			Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, AllowPlaintext: true,
			UploadCommand: filepath.Join(t.TempDir(), "missing-upload-hook"),
		}
		info, err := svc.Create(context.Background())
		if err != nil {
			t.Fatalf("missing hook should not fail backup: %v", err)
		}
		if info.Upload.State != UploadStateFailed || !strings.Contains(info.Upload.Error, "failed to start") {
			t.Fatalf("missing hook status = %+v", info.Upload)
		}
		if _, err := svc.Verify(info.Name); err != nil {
			t.Fatalf("archive after missing hook failed verify: %v", err)
		}
	})
}

func TestSchedulerRunsSameUploadHook(t *testing.T) {
	const key = "correct horse battery staple backup key"
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: scheduled\r\n\r\nbody")
	svc := &Service{
		Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}, EncryptionKey: key,
		UploadCommand: uploadHelperCommand(t),
		uploadEnv:     uploadHelperEnv("encrypted"),
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunScheduler(ctx, func(context.Context) (Schedule, error) {
			return Schedule{Interval: 30 * time.Millisecond, Keep: 1}, nil
		})
	}()
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			cancel()
			<-done
		})
	}
	defer stop()

	deadline := time.Now().Add(30 * time.Second)
	for {
		items, err := svc.List()
		if err == nil && len(items) > 0 && items[0].Encrypted && items[0].Upload.State == UploadStateSuccess {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduled backup upload did not succeed in time: %+v, %v", items, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
}

func TestEncryptedStreamChunkBoundariesAndNonFirstChunkCorruption(t *testing.T) {
	const key = "correct horse battery staple backup key"
	const chunkSize = 4096
	for _, size := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, chunkSize * 2} {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i)
		}
		path := filepath.Join(t.TempDir(), "stream.bin")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		ew, err := newEncryptedWriter(f, key, chunkSize, 10000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ew.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := ew.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		rf, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		st, err := rf.Stat()
		if err != nil {
			t.Fatal(err)
		}
		dra, err := newDecryptReaderAt(rf, st.Size(), key)
		if err != nil {
			t.Fatalf("size %d decrypt open: %v", size, err)
		}
		if dra.Size() != int64(size) {
			t.Fatalf("size %d declared size = %d", size, dra.Size())
		}
		if err := dra.verifyAll(); err != nil {
			t.Fatalf("size %d verifyAll: %v", size, err)
		}
		if size > 0 {
			got := make([]byte, size)
			n, err := dra.ReadAt(got, 0)
			if err != nil && !errors.Is(err, io.EOF) {
				t.Fatalf("size %d ReadAt: %v", size, err)
			}
			if n != size || !bytes.Equal(got, data) {
				t.Fatalf("size %d round-trip mismatch: n=%d", size, n)
			}
		}
		_ = rf.Close()
	}

	// Corrupt the second data chunk of a multi-chunk container: metadata still opens,
	// but full verification and reading the affected chunk must fail.
	path := filepath.Join(t.TempDir(), "multi.bin")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	ew, err := newEncryptedWriter(f, key, chunkSize, 10000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ew.Write(make([]byte, chunkSize*3)); err != nil {
		t.Fatal(err)
	}
	if err := ew.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	recordSize := chunkSize + encryptedTagSize
	raw[encryptedHeaderSize+int64(recordSize)+10] ^= 0x40
	corruptPath := filepath.Join(t.TempDir(), "multi-corrupt.bin")
	if err := os.WriteFile(corruptPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	rf, err := os.Open(corruptPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	dra, err := newDecryptReaderAt(rf, int64(len(raw)), key)
	if err != nil {
		t.Fatalf("metadata should still open before data chunk verification: %v", err)
	}
	if err := dra.verifyAll(); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("non-first chunk corruption verifyAll error = %v", err)
	}
	if _, err := dra.ReadAt(make([]byte, chunkSize), int64(chunkSize)); !errors.Is(err, ErrBackupDecryptionFailed) {
		t.Fatalf("non-first chunk corruption ReadAt error = %v", err)
	}
}

func TestPruneAndRemoveHandleEncryptedArchivesAndStatusSidecars(t *testing.T) {
	dir := t.TempDir()
	base := time.Now().Add(-time.Hour)
	names := []string{"backup-20260101-000000.zip.enc", "backup-20260102-000000.zip.enc", "backup-20260103-000000.zip.enc"}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("ciphertext"), 0o600); err != nil {
			t.Fatal(err)
		}
		stamp := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+uploadStatusSuffix), []byte(`{"state":"success"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc := &Service{Dir: dir}
	removed, err := svc.Prune(1)
	if err != nil || len(removed) != 2 {
		t.Fatalf("encrypted prune = %v, %v", removed, err)
	}
	for _, gone := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, gone+uploadStatusSuffix)); !os.IsNotExist(err) {
			t.Fatalf("pruned archive sidecar remains for %s", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, names[2])); err != nil {
		t.Fatalf("newest encrypted archive missing: %v", err)
	}
	if err := svc.Remove(names[2]); err != nil {
		t.Fatalf("remove encrypted archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, names[2]+uploadStatusSuffix)); !os.IsNotExist(err) {
		t.Fatal("remove left upload status sidecar")
	}
}
