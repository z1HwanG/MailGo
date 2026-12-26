package webapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/z1HwanG/MailGo/internal/store"
)

func TestRegistrationOptionsKeepsAllDomainsWhenClosed(t *testing.T) {
	origSettings := loadRegistrationSettings
	origDomains := listPublicRegistrationDomains
	defer func() {
		loadRegistrationSettings = origSettings
		listPublicRegistrationDomains = origDomains
	}()
	loadRegistrationSettings = func(ctx context.Context, s *Server) (regSettings, error) {
		return regSettings{InviteCode: "invite-x", InviteLimit: 1, InviteUsed: 1, RequireApproval: true}, nil
	}
	listPublicRegistrationDomains = func(ctx context.Context, s *Server) ([]store.RegistrationDomain, error) {
		return []store.RegistrationDomain{
			{Name: "closed.example.com", RegistrationEnabled: false},
			{Name: "open.example.com", RegistrationEnabled: true},
		}, nil
	}

	req := httptest.NewRequest("GET", "/api/registration/options", nil)
	rec := httptest.NewRecorder()
	(&Server{}).registrationOptions(rec, req)
	if rec.Code != 200 {
		t.Fatalf("unexpected status: %d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["enabled"] != true || payload["invite_required"] != true || payload["approval_required"] != true {
		t.Fatalf("flags not preserved: %v", payload)
	}
	domains := payload["domains"].([]any)
	if len(domains) != 2 {
		t.Fatalf("expected all configured domains, got %v", domains)
	}
	first := domains[0].(map[string]any)
	if first["name"] != "closed.example.com" || first["registration_enabled"] != false || len(first) != 2 {
		t.Fatalf("unexpected public domain fields: %v", first)
	}

	listPublicRegistrationDomains = func(ctx context.Context, s *Server) ([]store.RegistrationDomain, error) {
		return []store.RegistrationDomain{{Name: "closed.example.com", RegistrationEnabled: false}}, nil
	}
	rec2 := httptest.NewRecorder()
	(&Server{}).registrationOptions(rec2, req)
	payload = nil
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["enabled"] != false || len(payload["domains"].([]any)) != 1 {
		t.Fatalf("all-closed state should still expose domain list with enabled=false: %v", payload)
	}
}
