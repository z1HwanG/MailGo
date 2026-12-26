package webapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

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
