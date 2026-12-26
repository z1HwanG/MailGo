package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func findChannel(t *testing.T, channels []Config, provider string) Config {
	t.Helper()
	for _, ch := range channels {
		if ch.Provider == provider {
			return ch
		}
	}
	t.Fatalf("channel %s not found", provider)
	return Config{}
}

func TestLoadChannelsLegacySingleProviderFallback(t *testing.T) {
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:      "true",
		KeyProvider:     ProviderFeishu,
		KeyFeishuURL:    "https://open.feishu.cn/legacy-hook",
		KeyBarkURL:      "https://api.day.app/old-bark",
		"unrelated_key": "keep",
	})
	channels, err := LoadChannels(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadChannels: %v", err)
	}
	for _, ch := range channels {
		wantEnabled := ch.Provider == ProviderFeishu
		if ch.Enabled != wantEnabled {
			t.Fatalf("legacy channel %s enabled = %v, want %v", ch.Provider, ch.Enabled, wantEnabled)
		}
	}
	legacy, err := LoadConfig(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !legacy.Enabled || legacy.Provider != ProviderFeishu || legacy.FeishuURL != "https://open.feishu.cn/legacy-hook" {
		t.Fatalf("legacy config = %+v", legacy)
	}

	store.values[KeyEnabled] = "false"
	legacy, err = LoadConfig(context.Background(), store)
	if err != nil || legacy.Enabled {
		t.Fatalf("legacy disabled config = %+v, err=%v", legacy, err)
	}
}

func TestPerChannelEnabledKeysOverrideLegacyFlags(t *testing.T) {
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:                         "true",
		KeyProvider:                        ProviderBark,
		KeyBarkURL:                         "https://api.day.app/bark",
		channelEnabledKey(ProviderBark):    "false",
		channelEnabledKey(ProviderWebhook): "true",
		KeyWebhookURL:                      "https://example.com/hook",
	})
	channels, err := LoadChannels(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	if findChannel(t, channels, ProviderBark).Enabled {
		t.Fatal("explicit per-channel disabled flag must override legacy enabled=true")
	}
	if !findChannel(t, channels, ProviderWebhook).Enabled {
		t.Fatal("explicit per-channel enabled flag must be respected")
	}
}

func TestSaveChannelsConfigPreservesUnlistedChannelsAndLegacyMirror(t *testing.T) {
	ctx := context.Background()
	store := newMemorySettingsStore(nil)
	err := SaveChannelsConfig(ctx, store, []Config{
		{Enabled: true, Provider: ProviderBark, BarkURL: "https://api.day.app/bark"},
		{Enabled: true, Provider: ProviderWebhook, WebhookURL: "https://example.com/hook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if store.values[KeyEnabled] != "true" {
		t.Fatalf("legacy enabled mirror = %q, want true", store.values[KeyEnabled])
	}

	// Disabling bark and clearing its name must not touch webhook or feishu credentials.
	if err := SaveChannelConfig(ctx, store, Config{Enabled: false, Provider: ProviderBark, Name: "停用的 Bark"}); err != nil {
		t.Fatal(err)
	}
	if store.values[KeyBarkURL] != "" {
		t.Fatalf("expected empty bark URL to clear stored value, got %q", store.values[KeyBarkURL])
	}
	channels, err := LoadChannels(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if findChannel(t, channels, ProviderBark).Enabled {
		t.Fatal("bark should be disabled")
	}
	if !findChannel(t, channels, ProviderWebhook).Enabled {
		t.Fatal("webhook must remain enabled after disabling bark")
	}
	legacy, err := LoadConfig(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if !legacy.Enabled || legacy.Provider != ProviderWebhook {
		t.Fatalf("legacy mirror should point to remaining enabled channel: %+v", legacy)
	}

	// Saving a new channel only writes its own credentials.
	if err := SaveChannelConfig(ctx, store, Config{Enabled: true, Provider: ProviderFeishu, FeishuURL: "https://open.feishu.cn/hook"}); err != nil {
		t.Fatal(err)
	}
	if store.values[KeyWebhookURL] != "https://example.com/hook" {
		t.Fatalf("saving feishu overwrote webhook URL: %q", store.values[KeyWebhookURL])
	}
	if err := SaveChannelConfig(ctx, store, Config{Enabled: true, Provider: ProviderWecom}); err == nil {
		t.Fatal("enabled channel with missing credentials must fail validation")
	}
}

func TestClearConfigSwitchesLegacyMirrorToRemainingEnabledChannel(t *testing.T) {
	ctx := context.Background()
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:    "true",
		KeyProvider:   ProviderWebhook,
		KeyWebhookURL: "https://example.com/hook",
		KeyWecomURL:   "https://qyapi.weixin.qq.com/hook",
	})
	if err := SaveChannelConfig(ctx, store, Config{Enabled: true, Provider: ProviderWecom, WecomURL: "https://qyapi.weixin.qq.com/hook"}); err != nil {
		t.Fatal(err)
	}
	if err := ClearConfig(ctx, store, ProviderWebhook); err != nil {
		t.Fatal(err)
	}
	channels, err := LoadChannels(ctx, store)
	if err != nil {
		t.Fatal(err)
	}
	if findChannel(t, channels, ProviderWebhook).Enabled || store.values[KeyWebhookURL] != "" {
		t.Fatalf("cleared webhook state: %+v", channels)
	}
	if !findChannel(t, channels, ProviderWecom).Enabled {
		t.Fatal("wecom must remain enabled after clearing webhook")
	}
	if store.values[KeyEnabled] != "true" || store.values[KeyProvider] != ProviderWecom {
		t.Fatalf("legacy mirror after clear = enabled:%q provider:%q", store.values[KeyEnabled], store.values[KeyProvider])
	}

	if err := ClearConfig(ctx, store, ProviderWecom); err != nil {
		t.Fatal(err)
	}
	if store.values[KeyEnabled] != "false" {
		t.Fatalf("legacy enabled should become false when all channels cleared, got %q", store.values[KeyEnabled])
	}
}

func TestNotifyNewMailFansOutToAllEnabledChannels(t *testing.T) {
	var webhookHits atomic.Int32
	slowDelay := 150 * time.Millisecond
	// Enabled and healthy: Bark.
	barkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(slowDelay)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer barkSrv.Close()
	// Enabled and failing: must not block or prevent other channels.
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webhookHits.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	// Another enabled healthy channel: WeCom.
	wecomSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(slowDelay)
		_, _ = w.Write([]byte(`{"errcode":0}`))
	}))
	defer wecomSrv.Close()
	// Configured but disabled: must not receive notifications.
	var disabledHits atomic.Int32
	disabledSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		disabledHits.Add(1)
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer disabledSrv.Close()

	store := newMemorySettingsStore(nil)
	err := SaveChannelsConfig(context.Background(), store, []Config{
		{Enabled: true, Provider: ProviderBark, BarkURL: barkSrv.URL},
		{Enabled: true, Provider: ProviderWebhook, WebhookURL: failSrv.URL},
		{Enabled: true, Provider: ProviderWecom, WecomURL: wecomSrv.URL},
		{Enabled: false, Provider: ProviderDingtalk, DingtalkURL: disabledSrv.URL},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Ensure disabled Dingtalk points to disabledSrv (SaveChannelConfig wrote DingtalkURL too).
	if store.values[KeyDingtalkURL] != disabledSrv.URL {
		t.Fatalf("dingtalk url not saved: %q", store.values[KeyDingtalkURL])
	}

	n := &Notifier{db: store, client: &http.Client{Timeout: 2 * time.Second}}
	start := time.Now()
	err = n.notifyNewMail(context.Background(), NewMail{Mailbox: "bob@example.com", From: "alice@example.com", Subject: "hi", Preview: "hello"})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "webhook") || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected aggregated webhook 500 error, got %v", err)
	}
	// Two healthy channels sleep 150ms each; serial execution of all would exceed 450ms.
	if elapsed > 400*time.Millisecond {
		t.Fatalf("dispatch appears serial: took %v", elapsed)
	}
	if webhookHits.Load() != 1 {
		t.Fatalf("failing webhook hits = %d, want 1", webhookHits.Load())
	}
	if disabledHits.Load() != 0 {
		t.Fatalf("disabled channel received %d notifications", disabledHits.Load())
	}
}

func TestNotifyNewMailNoEnabledChannelsSkipsSend(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200})
	}))
	defer srv.Close()
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:                      "false",
		KeyBarkURL:                      srv.URL,
		channelEnabledKey(ProviderBark): "false",
	})
	n := &Notifier{db: store, client: srv.Client()}
	if err := n.notifyNewMail(context.Background(), NewMail{Mailbox: "a@b.c"}); err != nil {
		t.Fatalf("notifyNewMail with no enabled channels: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("unexpected HTTP calls when all disabled: %d", hits.Load())
	}
}

func TestSendTestWorksWithoutStoredDB(t *testing.T) {
	var received bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = true
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer srv.Close()
	n := &Notifier{client: srv.Client()}
	if err := n.SendTest(context.Background(), Config{Provider: ProviderBark, BarkURL: srv.URL}); err != nil {
		t.Fatalf("SendTest draft: %v", err)
	}
	if !received {
		t.Fatal("test server did not receive notification")
	}
}
