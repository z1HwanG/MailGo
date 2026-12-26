package webapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/notify"
)

func TestAdminPutNotifyValidatesChannelPayloadsBeforeStorage(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: `{"provider":`},
		{name: "unsupported provider", body: `{"provider":"unknown","enabled":false}`},
		{name: "enabled missing bark url", body: `{"provider":"bark","enabled":true}`},
		{name: "enabled missing telegram chat", body: `{"provider":"telegram","enabled":true,"telegram_token":"t"}`},
		{name: "empty channels list", body: `{"channels":[]}`},
		{name: "duplicate channel in batch", body: `{"channels":[{"provider":"bark","enabled":false},{"provider":"bark","enabled":false}]}`},
		{name: "batch has invalid enabled channel", body: `{"channels":[{"provider":"webhook","enabled":false},{"provider":"wecom","enabled":true}]}`},
		{name: "batch has unknown channel", body: `{"channels":[{"provider":"sms","enabled":false}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/admin/notify", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			(&Server{}).adminPutNotify(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestValidateChannelConfigAllowsDisabledIncompleteDraft(t *testing.T) {
	for _, p := range []string{"bark", "feishu", "telegram", "webhook", "wecom", "dingtalk"} {
		cfg := notify.Config{Provider: p, Enabled: false}
		if err := validateChannelConfig(&cfg); err != nil {
			t.Fatalf("disabled draft %s should pass validation: %v", p, err)
		}
	}
}

func TestAdminDeleteNotifyRejectsInvalidProvider(t *testing.T) {
	for _, body := range []string{`{}`, `{"provider":"unknown"}`, `not-json`} {
		req := httptest.NewRequest(http.MethodDelete, "/api/admin/notify", strings.NewReader(body))
		rec := httptest.NewRecorder()
		(&Server{}).adminDeleteNotify(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400", body, rec.Code)
		}
	}
}

func TestAdminTestNotifyValidatesDraftBeforeSending(t *testing.T) {
	cases := []string{
		`{"provider":"unknown"}`,
		`{"channel":{"provider":"bark"}}`,
		`{"provider":"telegram","telegram_token":"tok"}`,
		`{"broken":`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/admin/notify/test", strings.NewReader(body))
		rec := httptest.NewRecorder()
		(&Server{}).adminTestNotify(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400", body, rec.Code)
		}
	}
}

func TestNotifyChannelsResponseJSONIncludesLegacyFields(t *testing.T) {
	channels := []notify.Config{
		{Enabled: true, Provider: notify.ProviderBark, Name: "Bark", BarkURL: "https://api.day.app/k"},
		{Enabled: true, Provider: notify.ProviderWebhook, Name: "Webhook", WebhookURL: "https://example.com/hook"},
	}
	okFlag := true
	resp := notifyChannelsResponse{Config: channels[0], OK: &okFlag, Channels: channels}
	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["ok"] != true || decoded["enabled"] != true || decoded["provider"] != "bark" {
		t.Fatalf("legacy fields missing from response: %s", data)
	}
	list, ok := decoded["channels"].([]any)
	if !ok || len(list) != 2 {
		t.Fatalf("channels list = %v", decoded["channels"])
	}
}
