package webapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/z1HwanG/MailGo/internal/backup"
)

func TestAdminDownloadBackupKeepsEncryptedCiphertext(t *testing.T) {
	dir := t.TempDir()
	const name = "backup-20260101-000000-deadbeef.zip.enc"
	ciphertext := []byte("ciphertext-only-bytes")
	if err := os.WriteFile(filepath.Join(dir, name), ciphertext, 0o600); err != nil {
		t.Fatal(err)
	}
	srv := &Server{backups: &backup.Service{Dir: dir}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+name+"/download", nil)
	req.SetPathValue("name", name)
	rec := httptest.NewRecorder()
	srv.adminDownloadBackup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("encrypted download content-type = %q, want application/octet-stream", got)
	}
	if got := rec.Body.String(); got != string(ciphertext) {
		t.Fatalf("download body changed ciphertext: %q", got)
	}

	plainName := "backup-20260101-000000-deadbeef.zip"
	if err := os.WriteFile(filepath.Join(dir, plainName), []byte("PK\x03\x04plain"), 0o600); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+plainName+"/download", nil)
	req.SetPathValue("name", plainName)
	rec = httptest.NewRecorder()
	srv.adminDownloadBackup(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("plaintext download status=%d type=%q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
