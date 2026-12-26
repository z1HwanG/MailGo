package notify

import (
	"context"
	"reflect"
	"testing"
)

type memorySettingsStore struct {
	values map[string]string
	writes []map[string]string
}

func newMemorySettingsStore(values map[string]string) *memorySettingsStore {
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return &memorySettingsStore{values: copied}
}

func (m *memorySettingsStore) GetSettings(context.Context) (map[string]string, error) {
	copied := make(map[string]string, len(m.values))
	for key, value := range m.values {
		copied[key] = value
	}
	return copied, nil
}

func (m *memorySettingsStore) SetSettings(_ context.Context, values map[string]string) error {
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
		m.values[key] = value
	}
	m.writes = append(m.writes, copied)
	return nil
}

func TestSaveAndLoadConfigMapping(t *testing.T) {
	store := newMemorySettingsStore(nil)
	configs := []Config{
		{Enabled: true, Provider: ProviderBark, BarkURL: " https://api.day.app/bark "},
		{Enabled: false, Provider: ProviderFeishu, FeishuURL: " https://open.feishu.cn/hook ", FeishuSecret: " feishu-secret "},
		{Enabled: false, Provider: ProviderTelegram, TelegramToken: " telegram-token ", TelegramChat: " 12345 "},
		{Enabled: false, Provider: ProviderWebhook, WebhookURL: " https://example.com/hook "},
		{Enabled: false, Provider: ProviderWecom, WecomURL: " https://qyapi.weixin.qq.com/hook "},
		{Enabled: true, Provider: ProviderDingtalk, Name: " 自定义通知 ", DingtalkURL: " https://oapi.dingtalk.com/hook ", DingtalkSecret: " ding-secret "},
	}
	if err := SaveChannelsConfig(context.Background(), store, configs); err != nil {
		t.Fatalf("SaveChannelsConfig: %v", err)
	}
	got, err := LoadChannels(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadChannels: %v", err)
	}
	want := []Config{
		{Enabled: true, Provider: ProviderBark, Name: "Bark", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
		{Enabled: false, Provider: ProviderFeishu, Name: "飞书", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
		{Enabled: false, Provider: ProviderTelegram, Name: "Telegram", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
		{Enabled: false, Provider: ProviderWebhook, Name: "Webhook", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
		{Enabled: false, Provider: ProviderWecom, Name: "企业微信", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
		{Enabled: true, Provider: ProviderDingtalk, Name: "自定义通知", BarkURL: "https://api.day.app/bark", FeishuURL: "https://open.feishu.cn/hook", FeishuSecret: "feishu-secret", TelegramToken: "telegram-token", TelegramChat: "12345", WebhookURL: "https://example.com/hook", WecomURL: "https://qyapi.weixin.qq.com/hook", DingtalkURL: "https://oapi.dingtalk.com/hook", DingtalkSecret: "ding-secret"},
	}
	// Only the first enabled channel is mirrored into the legacy name; other channels keep defaults.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip config = %+v, want %+v", got, want)
	}

	legacy, err := LoadConfig(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if !legacy.Enabled || legacy.Provider != ProviderBark || legacy.Name != "Bark" {
		t.Fatalf("legacy view = %+v", legacy)
	}

	if err := SaveConfig(context.Background(), store, Config{Provider: ProviderWecom, WecomURL: "https://qyapi.weixin.qq.com/hook2"}); err != nil {
		t.Fatalf("SaveConfig default name: %v", err)
	}
	if store.values[channelNameKey(ProviderWecom)] != "企业微信" {
		t.Fatalf("default provider name = %q, want 企业微信", store.values[channelNameKey(ProviderWecom)])
	}
}

func TestClearConfigOnlyClearsTargetChannel(t *testing.T) {
	initial := map[string]string{
		KeyEnabled:          "true",
		KeyProvider:         ProviderWebhook,
		KeyName:             "我的通知",
		KeyBarkURL:          "https://api.day.app/bark",
		KeyFeishuURL:        "https://open.feishu.cn/hook",
		KeyFeishuSecret:     "feishu-secret",
		KeyTelegramToken:    "telegram-token",
		KeyTelegramChatID:   "12345",
		KeyWebhookURL:       "https://example.com/hook",
		KeyWecomURL:         "https://qyapi.weixin.qq.com/hook",
		KeyDingtalkURL:      "https://oapi.dingtalk.com/hook",
		KeyDingtalkSecret:   "ding-secret",
		"notify_bark_group": "family",
		"notify_bark_sound": "bell",
	}
	store := newMemorySettingsStore(initial)
	if err := ClearConfig(context.Background(), store, ProviderFeishu); err != nil {
		t.Fatalf("ClearConfig: %v", err)
	}
	if len(store.writes) != 1 {
		t.Fatalf("ClearConfig writes = %#v", store.writes)
	}
	for key, want := range initial {
		switch key {
		case KeyFeishuURL, KeyFeishuSecret, channelEnabledKey(ProviderFeishu), channelNameKey(ProviderFeishu):
			if store.values[key] != "" {
				t.Fatalf("%s = %q, want empty", key, store.values[key])
			}
			continue
		case KeyEnabled, KeyProvider, KeyName:
			continue
		}
		if store.values[key] != want {
			t.Fatalf("%s changed from %q to %q", key, want, store.values[key])
		}
	}
	if store.values[KeyEnabled] != "true" {
		t.Fatalf("legacy enabled should stay true while another channel is enabled, got %q", store.values[KeyEnabled])
	}
}

func TestClearConfigBarkPreservesExtraBarkFields(t *testing.T) {
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:          "true",
		KeyProvider:         ProviderWebhook,
		KeyName:             "我的通知",
		KeyBarkURL:          "https://api.day.app/bark",
		"notify_bark_group": "family",
		"notify_bark_sound": "bell",
		KeyWebhookURL:       "https://example.com/hook",
	})
	if err := ClearConfig(context.Background(), store, ProviderBark); err != nil {
		t.Fatalf("ClearConfig: %v", err)
	}
	if store.values["notify_bark_group"] != "family" || store.values["notify_bark_sound"] != "bell" {
		t.Fatalf("other Bark fields were cleared: %#v", store.values)
	}
	if store.values[channelEnabledKey(ProviderBark)] != "false" || store.values[KeyEnabled] != "true" {
		t.Fatalf("clear state = %#v", store.values)
	}
	channels, err := LoadChannels(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range channels {
		if ch.Provider == ProviderBark && ch.Enabled {
			t.Fatal("bark should be disabled after clear")
		}
	}
}

func TestClearConfigActiveProviderDisablesAndClearsName(t *testing.T) {
	store := newMemorySettingsStore(map[string]string{
		KeyEnabled:        "true",
		KeyProvider:       ProviderTelegram,
		KeyName:           "自定义 Telegram",
		KeyTelegramToken:  "telegram-token",
		KeyTelegramChatID: "12345",
		KeyBarkURL:        "https://api.day.app/bark",
		KeyFeishuURL:      "https://open.feishu.cn/hook",
		KeyWebhookURL:     "https://example.com/hook",
	})
	if err := ClearConfig(context.Background(), store, ProviderTelegram); err != nil {
		t.Fatalf("ClearConfig: %v", err)
	}
	loaded, err := LoadConfig(context.Background(), store)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.Enabled || loaded.Provider != ProviderTelegram || loaded.Name != "Telegram" {
		t.Fatalf("active channel state = %+v", loaded)
	}
	if loaded.TelegramToken != "" || loaded.TelegramChat != "" {
		t.Fatalf("telegram credentials not cleared: %+v", loaded)
	}
	if loaded.BarkURL == "" || loaded.FeishuURL == "" || loaded.WebhookURL == "" {
		t.Fatalf("other channels were cleared: %+v", loaded)
	}
}

func TestClearConfigRejectsUnknownProvider(t *testing.T) {
	store := newMemorySettingsStore(map[string]string{KeyBarkURL: "https://api.day.app/bark"})
	if err := ClearConfig(context.Background(), store, "unknown"); err == nil {
		t.Fatal("unknown provider must fail")
	}
	if len(store.writes) != 0 {
		t.Fatalf("invalid provider wrote settings: %#v", store.writes)
	}
}
