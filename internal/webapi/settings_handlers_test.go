package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
)

func TestBackupSettingsReportEncryptionMode(t *testing.T) {
	for _, tc := range []struct {
		name string
		svc  *backup.Service
		want string
	}{
		{"encrypted", &backup.Service{EncryptionKey: "backup encryption key value"}, backup.EncryptionModeEncrypted},
		{"plaintext", &backup.Service{AllowPlaintext: true}, backup.EncryptionModePlaintext},
		{"blocked", &backup.Service{}, backup.EncryptionModeBlocked},
	} {
		payload := (&Server{backups: tc.svc}).backupSchedulePayload(backup.Schedule{Interval: time.Hour, Keep: 3})
		if got, _ := payload["encryption_mode"].(string); got != tc.want {
			t.Fatalf("%s: encryption_mode = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAdminCreateBackupRefusesWithoutEncryptionKey(t *testing.T) {
	s := &Server{backups: &backup.Service{Dir: t.TempDir(), Maildir: t.TempDir(), Export: opsStaticExporter{}}}
	rec := httptest.NewRecorder()
	s.adminCreateBackup(rec, httptest.NewRequest(http.MethodPost, "/api/admin/backups", nil))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "BACKUP_ENCRYPTION_KEY") {
		t.Fatalf("response %q must explain how to configure the key", rec.Body.String())
	}
}

func TestBackupSettingsRejectsMissingFields(t *testing.T) {
	cases := []string{
		`{"keep":7}`,
		`{"interval_seconds":86400}`,
		`{}`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPut, "/api/admin/backup-settings", strings.NewReader(body))
		rec := httptest.NewRecorder()
		(&Server{}).adminPutBackupSettings(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s status = %d, want 400", body, rec.Code)
		}
	}
}

func TestGenerateInviteCode(t *testing.T) {
	code, err := generateInviteCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 12 {
		t.Fatalf("code length = %d, want 12", len(code))
	}
	for _, r := range code {
		if !strings.ContainsRune(inviteCodeAlphabet, r) {
			t.Fatalf("unexpected character %q in %q", r, code)
		}
	}
}

func TestGenerateInviteRejectsNegativeUses(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/admin/registration/invite", strings.NewReader(`{"uses":-1}`))
	rec := httptest.NewRecorder()
	(&Server{}).adminGenerateInvite(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestInviteRemaining(t *testing.T) {
	if got := inviteRemaining(0, 5); got != nil {
		t.Fatalf("unlimited remaining = %v, want nil", got)
	}
	if got := inviteRemaining(5, 2); got != 3 {
		t.Fatalf("remaining = %v, want 3", got)
	}
	if got := inviteRemaining(5, 9); got != 0 {
		t.Fatalf("exhausted remaining = %v, want 0", got)
	}
}
