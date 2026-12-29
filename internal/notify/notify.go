// Package notify sends new-mail notifications to Bark, Feishu, Telegram or a generic webhook.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-message/mail"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Setting keys stored in the settings table.
const (
	KeyEnabled        = "notify_enabled"
	KeyProvider       = "notify_provider"
	KeyName           = "notify_name"
	KeyBarkURL        = "notify_bark_url"
	KeyFeishuURL      = "notify_feishu_url"
	KeyFeishuSecret   = "notify_feishu_secret"
	KeyTelegramToken  = "notify_telegram_token"
	KeyTelegramChatID = "notify_telegram_chat_id"
	KeyWebhookURL     = "notify_webhook_url"
	KeyWecomURL       = "notify_wecom_url"
	KeyDingtalkURL    = "notify_dingtalk_url"
	KeyDingtalkSecret = "notify_dingtalk_secret"
	ProviderBark      = "bark"
	ProviderFeishu    = "feishu"
	ProviderTelegram  = "telegram"
	ProviderWebhook   = "webhook"
	ProviderWecom     = "wecom"
	ProviderDingtalk  = "dingtalk"
)

var providerNames = map[string]string{
	ProviderBark:     "Bark",
	ProviderFeishu:   "飞书",
	ProviderTelegram: "Telegram",
	ProviderWebhook:  "Webhook",
	ProviderWecom:    "企业微信",
	ProviderDingtalk: "钉钉",
}

// Config holds notification settings.
type Config struct {
	Enabled        bool   `json:"enabled"`
	Provider       string `json:"provider"`
	Name           string `json:"name"`
	BarkURL        string `json:"bark_url"`
	FeishuURL      string `json:"feishu_url"`
	FeishuSecret   string `json:"feishu_secret"`
	TelegramToken  string `json:"telegram_token"`
	TelegramChat   string `json:"telegram_chat_id"`
	WebhookURL     string `json:"webhook_url"`
	WecomURL       string `json:"wecom_url"`
	DingtalkURL    string `json:"dingtalk_url"`
	DingtalkSecret string `json:"dingtalk_secret"`
}

// SettingsStore is the subset of persistent storage used by notification settings.
type SettingsStore interface {
	GetSettings(ctx context.Context) (map[string]string, error)
	SetSettings(ctx context.Context, values map[string]string) error
}

var providerSettingKeys = map[string][]string{
	ProviderBark:     {KeyBarkURL},
	ProviderFeishu:   {KeyFeishuURL, KeyFeishuSecret},
	ProviderTelegram: {KeyTelegramToken, KeyTelegramChatID},
	ProviderWebhook:  {KeyWebhookURL},
	ProviderWecom:    {KeyWecomURL},
	ProviderDingtalk: {KeyDingtalkURL, KeyDingtalkSecret},
}

var supportedProviders = []string{
	ProviderBark, ProviderFeishu, ProviderTelegram,
	ProviderWebhook, ProviderWecom, ProviderDingtalk,
}

// SupportedProviders returns all supported provider identifiers in display order.
func SupportedProviders() []string {
	out := make([]string, len(supportedProviders))
	copy(out, supportedProviders)
	return out
}

// IsSupportedProvider reports whether provider is a known notification channel.
func IsSupportedProvider(provider string) bool {
	_, ok := providerSettingKeys[provider]
	return ok
}

func channelEnabledKey(provider string) string { return "notify_enabled_" + provider }
func channelNameKey(provider string) string    { return "notify_name_" + provider }

func defaultProviderName(provider string) string {
	if name, ok := providerNames[provider]; ok {
		return name
	}
	return provider
}

func channelsFromSettings(values map[string]string) []Config {
	legacyEnabled := strings.TrimSpace(strings.ToLower(values[KeyEnabled])) == "true"
	legacyProvider := values[KeyProvider]
	if legacyProvider == "" {
		legacyProvider = ProviderBark
	}
	legacyName := strings.TrimSpace(values[KeyName])
	channels := make([]Config, 0, len(supportedProviders))
	for _, provider := range supportedProviders {
		enabled := legacyEnabled && legacyProvider == provider
		if raw, ok := values[channelEnabledKey(provider)]; ok {
			enabled = strings.TrimSpace(strings.ToLower(raw)) == "true"
		}
		name := strings.TrimSpace(values[channelNameKey(provider)])
		if name == "" {
			if legacyProvider == provider && legacyName != "" {
				name = legacyName
			} else {
				name = defaultProviderName(provider)
			}
		}
		channels = append(channels, Config{
			Enabled:        enabled,
			Provider:       provider,
			Name:           name,
			BarkURL:        strings.TrimSpace(values[KeyBarkURL]),
			FeishuURL:      strings.TrimSpace(values[KeyFeishuURL]),
			FeishuSecret:   strings.TrimSpace(values[KeyFeishuSecret]),
			TelegramToken:  strings.TrimSpace(values[KeyTelegramToken]),
			TelegramChat:   strings.TrimSpace(values[KeyTelegramChatID]),
			WebhookURL:     strings.TrimSpace(values[KeyWebhookURL]),
			WecomURL:       strings.TrimSpace(values[KeyWecomURL]),
			DingtalkURL:    strings.TrimSpace(values[KeyDingtalkURL]),
			DingtalkSecret: strings.TrimSpace(values[KeyDingtalkSecret]),
		})
	}
	return channels
}

// LoadChannels reads every supported channel with its own enabled flag and name.
// Settings saved before per-channel keys existed only enable the legacy active provider.
func LoadChannels(ctx context.Context, db SettingsStore) ([]Config, error) {
	values, err := db.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	return channelsFromSettings(values), nil
}

// LoadConfig returns a legacy-compatible view of notification settings.
// Enabled reports whether any channel is enabled and Provider selects a primary channel.
func LoadConfig(ctx context.Context, db SettingsStore) (Config, error) {
	values, err := db.GetSettings(ctx)
	if err != nil {
		return Config{}, err
	}
	return legacyView(channelsFromSettings(values), values[KeyProvider]), nil
}

func legacyView(channels []Config, preferredProvider string) Config {
	anyEnabled := false
	primary := -1
	for i, ch := range channels {
		if !ch.Enabled {
			continue
		}
		anyEnabled = true
		if primary == -1 {
			primary = i
		}
		if ch.Provider == preferredProvider {
			primary = i
			break
		}
	}
	if primary == -1 {
		for i, ch := range channels {
			if ch.Provider == preferredProvider {
				primary = i
				break
			}
		}
	}
	if primary == -1 {
		primary = 0
	}
	out := channels[primary]
	out.Enabled = anyEnabled
	return out
}

func legacyMirror(channels []Config, preferred string) (string, string, string) {
	preferredEnabled := false
	firstEnabled := ""
	firstName := ""
	preferredName := ""
	for _, ch := range channels {
		if !ch.Enabled {
			continue
		}
		if firstEnabled == "" {
			firstEnabled = ch.Provider
			firstName = ch.Name
		}
		if ch.Provider == preferred {
			preferredEnabled = true
			preferredName = ch.Name
		}
	}
	if preferredEnabled {
		return "true", preferred, preferredName
	}
	if firstEnabled != "" {
		return "true", firstEnabled, firstName
	}
	if preferred == "" || !IsSupportedProvider(preferred) {
		preferred = ProviderBark
	}
	return "false", preferred, defaultProviderName(preferred)
}

func providerFieldValues(cfg Config, provider string) map[string]string {
	switch provider {
	case ProviderBark:
		return map[string]string{KeyBarkURL: cfg.BarkURL}
	case ProviderFeishu:
		return map[string]string{KeyFeishuURL: cfg.FeishuURL, KeyFeishuSecret: cfg.FeishuSecret}
	case ProviderTelegram:
		return map[string]string{KeyTelegramToken: cfg.TelegramToken, KeyTelegramChatID: cfg.TelegramChat}
	case ProviderWebhook:
		return map[string]string{KeyWebhookURL: cfg.WebhookURL}
	case ProviderWecom:
		return map[string]string{KeyWecomURL: cfg.WecomURL}
	case ProviderDingtalk:
		return map[string]string{KeyDingtalkURL: cfg.DingtalkURL, KeyDingtalkSecret: cfg.DingtalkSecret}
	default:
		return nil
	}
}

// SaveChannelConfig persists one channel's enabled state, name and credentials
// without overwriting other channels' credentials or enabled states.
// Legacy global keys are mirrored so an older binary rolled back on top still sends.
func SaveChannelConfig(ctx context.Context, db SettingsStore, cfg Config) error {
	return SaveChannelsConfig(ctx, db, []Config{cfg})
}

// SaveChannelsConfig persists multiple channels in one transaction, merging
// each channel's fields into the existing settings so omitted channels stay intact.
func SaveChannelsConfig(ctx context.Context, db SettingsStore, configs []Config) error {
	if len(configs) == 0 {
		return nil
	}
	cleaned := make([]Config, len(configs))
	for i, cfg := range configs {
		if cfg.Provider == "" {
			cfg.Provider = ProviderBark
		}
		cfg = trimConfig(cfg)
		if !IsSupportedProvider(cfg.Provider) {
			return errors.New("不支持的通知渠道")
		}
		if cfg.Name == "" {
			cfg.Name = defaultProviderName(cfg.Provider)
		}
		if cfg.Enabled {
			if err := ValidateConfig(cfg); err != nil {
				return err
			}
		}
		cleaned[i] = cfg
	}
	values, err := db.GetSettings(ctx)
	if err != nil {
		return err
	}
	merged := make(map[string]string, len(values)+len(cleaned)*3)
	for k, v := range values {
		merged[k] = v
	}
	updates := make(map[string]string, len(cleaned)*5+3)
	preferred := values[KeyProvider]
	for _, cfg := range cleaned {
		enabledVal := fmt.Sprintf("%t", cfg.Enabled)
		merged[channelEnabledKey(cfg.Provider)] = enabledVal
		merged[channelNameKey(cfg.Provider)] = cfg.Name
		updates[channelEnabledKey(cfg.Provider)] = enabledVal
		updates[channelNameKey(cfg.Provider)] = cfg.Name
		for k, v := range providerFieldValues(cfg, cfg.Provider) {
			merged[k] = v
			updates[k] = v
		}
		if cfg.Provider == preferred || preferred == "" {
			preferred = cfg.Provider
		}
	}
	legacyEnabled, legacyProvider, legacyName := legacyMirror(channelsFromSettings(merged), preferred)
	updates[KeyEnabled] = legacyEnabled
	updates[KeyProvider] = legacyProvider
	updates[KeyName] = legacyName
	return db.SetSettings(ctx, updates)
}

// SaveConfig saves one channel identified by cfg.Provider. Legacy callers that
// pass all provider fields only update the fields of cfg.Provider.
func SaveConfig(ctx context.Context, db SettingsStore, cfg Config) error {
	return SaveChannelConfig(ctx, db, cfg)
}

// trimConfig normalizes whitespace on provider fields.
func trimConfig(cfg Config) Config {
	return Config{
		Enabled:        cfg.Enabled,
		Provider:       cfg.Provider,
		Name:           strings.TrimSpace(cfg.Name),
		BarkURL:        strings.TrimSpace(cfg.BarkURL),
		FeishuURL:      strings.TrimSpace(cfg.FeishuURL),
		FeishuSecret:   strings.TrimSpace(cfg.FeishuSecret),
		TelegramToken:  strings.TrimSpace(cfg.TelegramToken),
		TelegramChat:   strings.TrimSpace(cfg.TelegramChat),
		WebhookURL:     strings.TrimSpace(cfg.WebhookURL),
		WecomURL:       strings.TrimSpace(cfg.WecomURL),
		DingtalkURL:    strings.TrimSpace(cfg.DingtalkURL),
		DingtalkSecret: strings.TrimSpace(cfg.DingtalkSecret),
	}
}

// ClearConfig clears one channel's credentials, disables it and resets its custom
// name. Other channels keep their saved values and enabled states.
func ClearConfig(ctx context.Context, db SettingsStore, provider string) error {
	keys, ok := providerSettingKeys[provider]
	if !ok {
		return errors.New("不支持的通知渠道")
	}
	values, err := db.GetSettings(ctx)
	if err != nil {
		return err
	}
	merged := make(map[string]string, len(values)+len(keys)+3)
	for k, v := range values {
		merged[k] = v
	}
	updates := make(map[string]string, len(keys)+6)
	for _, key := range keys {
		updates[key] = ""
		merged[key] = ""
	}
	updates[channelEnabledKey(provider)] = "false"
	updates[channelNameKey(provider)] = ""
	merged[channelEnabledKey(provider)] = "false"
	merged[channelNameKey(provider)] = ""
	legacyEnabled, legacyProvider, legacyName := legacyMirror(channelsFromSettings(merged), values[KeyProvider])
	updates[KeyEnabled] = legacyEnabled
	updates[KeyProvider] = legacyProvider
	updates[KeyName] = legacyName
	return db.SetSettings(ctx, updates)
}

// ValidateConfig checks provider-specific required fields.
func ValidateConfig(cfg Config) error {
	switch cfg.Provider {
	case ProviderBark:
		if strings.TrimSpace(cfg.BarkURL) == "" {
			return errors.New("请填写 Bark 推送地址")
		}
	case ProviderFeishu:
		if strings.TrimSpace(cfg.FeishuURL) == "" {
			return errors.New("请填写飞书机器人 Webhook 地址")
		}
	case ProviderTelegram:
		if strings.TrimSpace(cfg.TelegramToken) == "" || strings.TrimSpace(cfg.TelegramChat) == "" {
			return errors.New("请填写 Telegram Bot Token 和 Chat ID")
		}
	case ProviderWebhook:
		if strings.TrimSpace(cfg.WebhookURL) == "" {
			return errors.New("请填写 Webhook 地址")
		}
	case ProviderWecom:
		if strings.TrimSpace(cfg.WecomURL) == "" {
			return errors.New("请填写企业微信机器人 Webhook 地址")
		}
	case ProviderDingtalk:
		if strings.TrimSpace(cfg.DingtalkURL) == "" {
			return errors.New("请填写钉钉机器人 Webhook 地址")
		}
	default:
		return errors.New("不支持的通知渠道")
	}
	return nil
}

// Notifier sends notifications using settings stored in PostgreSQL.
type Notifier struct {
	db     SettingsStore
	client *http.Client
}

var (
	securityAlertMu   sync.Mutex
	securityAlertLast = map[string]time.Time{}
)

// New creates a notifier bound to the settings database.
func New(db *store.DB) *Notifier {
	return &Notifier{db: db, client: &http.Client{Timeout: 12 * time.Second}}
}

// NewMail describes one incoming message for notification text.
type NewMail struct {
	Mailbox string
	From    string
	Subject string
	Preview string
}

// NotifyNewMail parses the raw message and dispatches a notification asynchronously.
func (n *Notifier) NotifyNewMail(mailbox string, raw []byte) {
	if n == nil || n.db == nil {
		return
	}
	from, subject, preview := summarize(raw)
	mail := NewMail{Mailbox: mailbox, From: from, Subject: subject, Preview: preview}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := n.notifyNewMail(ctx, mail); err != nil {
			log.Printf("notify new mail failed: %v", err)
		}
	}()
}

// NotifySecurityAlert dispatches a security alert such as an exceeded send limit asynchronously.
// Repeats for the same event and account within one minute are suppressed to avoid alert storms.
func (n *Notifier) NotifySecurityAlert(event, account string, limit int) {
	if n == nil || n.db == nil {
		return
	}
	now := time.Now()
	key := event + "\x00" + account
	securityAlertMu.Lock()
	if last, ok := securityAlertLast[key]; ok && now.Sub(last) < time.Minute {
		securityAlertMu.Unlock()
		return
	}
	for k, sentAt := range securityAlertLast {
		if now.Sub(sentAt) >= time.Minute {
			delete(securityAlertLast, k)
		}
	}
	securityAlertLast[key] = now
	securityAlertMu.Unlock()

	title := "MailGO security alert"
	body := fmt.Sprintf("event=%q account=%q limit=%d", event, account, limit)
	extra := map[string]any{"event": event, "account": account, "limit": limit}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		channels, err := LoadChannels(ctx, n.db)
		if err != nil {
			log.Printf("notify security alert load channels failed: %v", err)
			return
		}
		enabled := make([]Config, 0, len(channels))
		for _, cfg := range channels {
			if cfg.Enabled {
				enabled = append(enabled, cfg)
			}
		}
		if err := n.sendAll(ctx, enabled, title, body, extra); err != nil {
			log.Printf("notify security alert failed: %v", err)
		}
	}()
}

func (n *Notifier) notifyNewMail(ctx context.Context, mail NewMail) error {
	channels, err := LoadChannels(ctx, n.db)
	if err != nil {
		return err
	}
	subject := strings.TrimSpace(mail.Subject)
	if subject == "" {
		subject = "(无主题)"
	}
	title := "MailGO 新邮件：" + subject
	body := "邮箱：" + mail.Mailbox + "\n发件人：" + mail.From + "\n主题：" + subject
	if strings.TrimSpace(mail.Preview) != "" {
		body += "\n\n" + mail.Preview
	}
	extra := map[string]any{
		"event": "new_mail", "mailbox": mail.Mailbox, "from": mail.From,
		"subject": subject, "preview": mail.Preview,
	}
	enabled := make([]Config, 0, len(channels))
	for _, cfg := range channels {
		if cfg.Enabled {
			enabled = append(enabled, cfg)
		}
	}
	return n.sendAll(ctx, enabled, title, body, extra)
}

func (n *Notifier) sendAll(ctx context.Context, channels []Config, title, body string, extra map[string]any) error {
	_, err := n.sendAllCount(ctx, channels, title, body, extra)
	return err
}

// sendAllCount keeps the bounded parallel dispatch and error aggregation of sendAll
// while also reporting how many channels actually succeeded. Operational alerts need
// that count to distinguish partial delivery from complete failure.
func (n *Notifier) sendAllCount(ctx context.Context, channels []Config, title, body string, extra map[string]any) (int, error) {
	if len(channels) == 0 {
		return 0, nil
	}
	succeeded := make([]bool, len(channels))
	errs := make([]error, len(channels))
	var wg sync.WaitGroup
	for i, cfg := range channels {
		wg.Add(1)
		go func(i int, cfg Config) {
			defer wg.Done()
			if err := ValidateConfig(cfg); err != nil {
				errs[i] = fmt.Errorf("%s: %w", cfg.Provider, err)
				return
			}
			if err := n.send(ctx, cfg, title, body, extra); err != nil {
				errs[i] = fmt.Errorf("%s: %w", cfg.Provider, err)
				return
			}
			succeeded[i] = true
		}(i, cfg)
	}
	wg.Wait()
	okCount := 0
	for _, ok := range succeeded {
		if ok {
			okCount++
		}
	}
	return okCount, errors.Join(errs...)
}

// SendTest sends a test notification with the currently configured provider.
func (n *Notifier) SendTest(ctx context.Context, cfg Config) error {
	if n == nil {
		return errors.New("通知服务未初始化")
	}
	cfg = trimConfig(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return err
	}
	return n.send(ctx, cfg, "MailGO 测试通知", "这是一条来自 MailGO 的测试消息，说明通知配置已生效。", map[string]any{"event": "test"})
}

func (n *Notifier) send(ctx context.Context, cfg Config, title, body string, extra map[string]any) error {
	switch cfg.Provider {
	case ProviderBark:
		payload := map[string]any{"title": title, "body": body, "group": "MailGO", "level": "active"}
		resp, err := n.postJSON(ctx, cfg.BarkURL, payload, nil)
		if err != nil {
			return err
		}
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(resp, &r) == nil && r.Code != 0 && r.Code != 200 {
			return fmt.Errorf("Bark 返回错误 %d: %s", r.Code, r.Message)
		}
		return nil
	case ProviderFeishu:
		endpoint := strings.TrimSpace(cfg.FeishuURL)
		payload := map[string]any{"msg_type": "text", "content": map[string]any{"text": title + "\n" + body}}
		if cfg.FeishuSecret != "" {
			ts := fmt.Sprintf("%d", time.Now().Unix())
			mac := hmac.New(sha256.New, []byte(ts+"\n"+cfg.FeishuSecret))
			mac.Write(nil)
			payload["timestamp"] = ts
			payload["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		resp, err := n.postJSON(ctx, endpoint, payload, nil)
		if err != nil {
			return err
		}
		var r struct {
			Code       int    `json:"code"`
			Msg        string `json:"msg"`
			StatusCode int    `json:"StatusCode"`
		}
		if json.Unmarshal(resp, &r) == nil && (r.Code != 0 || r.StatusCode != 0) {
			return fmt.Errorf("飞书返回错误 %d: %s", r.Code, r.Msg)
		}
		return nil
	case ProviderTelegram:
		endpoint := "https://api.telegram.org/bot" + cfg.TelegramToken + "/sendMessage"
		payload := map[string]any{"chat_id": cfg.TelegramChat, "text": title + "\n" + body, "disable_web_page_preview": true}
		resp, err := n.postJSON(ctx, endpoint, payload, nil)
		if err != nil {
			return err
		}
		var r struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
		}
		if json.Unmarshal(resp, &r) == nil && !r.OK {
			return fmt.Errorf("Telegram 返回错误: %s", r.Description)
		}
		return nil
	case ProviderWebhook:
		payload := map[string]any{"event": "new_mail", "title": title, "text": body}
		for k, v := range extra {
			payload[k] = v
		}
		_, err := n.postJSON(ctx, cfg.WebhookURL, payload, nil)
		return err
	case ProviderWecom:
		payload := map[string]any{"msgtype": "text", "text": map[string]any{"content": title + "\n" + body}}
		resp, err := n.postJSON(ctx, cfg.WecomURL, payload, nil)
		if err != nil {
			return err
		}
		var r struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if json.Unmarshal(resp, &r) == nil && r.ErrCode != 0 {
			return fmt.Errorf("企业微信返回错误 %d: %s", r.ErrCode, r.ErrMsg)
		}
		return nil
	case ProviderDingtalk:
		endpoint := strings.TrimSpace(cfg.DingtalkURL)
		if cfg.DingtalkSecret != "" {
			ts := fmt.Sprintf("%d", time.Now().UnixMilli())
			mac := hmac.New(sha256.New, []byte(cfg.DingtalkSecret))
			mac.Write([]byte(ts + "\n" + cfg.DingtalkSecret))
			sign := url.QueryEscape(base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			sep := "?"
			if strings.Contains(endpoint, "?") {
				sep = "&"
			}
			endpoint += sep + "timestamp=" + ts + "&sign=" + sign
		}
		payload := map[string]any{"msgtype": "text", "text": map[string]any{"content": title + "\n" + body}}
		resp, err := n.postJSON(ctx, endpoint, payload, nil)
		if err != nil {
			return err
		}
		var r struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if json.Unmarshal(resp, &r) == nil && r.ErrCode != 0 {
			return fmt.Errorf("钉钉返回错误 %d: %s", r.ErrCode, r.ErrMsg)
		}
		return nil
	default:
		return errors.New("不支持的通知渠道")
	}
}

func (n *Notifier) postJSON(ctx context.Context, endpoint string, payload any, headers map[string]string) ([]byte, error) {
	endpoint = strings.TrimSpace(endpoint)
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("通知地址无效，仅支持 http/https")
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := n.client
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("通知渠道返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}

func summarize(raw []byte) (from, subject, preview string) {
	from = "(未知发件人)"
	subject = "(无主题)"
	var htmlBody string
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return from, subject, ""
	}
	if addrs, err := mr.Header.AddressList("From"); err == nil && len(addrs) > 0 {
		from = addrs[0].Address
		if addrs[0].Name != "" {
			from = addrs[0].Name + " <" + addrs[0].Address + ">"
		}
	} else if v := strings.TrimSpace(mr.Header.Get("From")); v != "" {
		from = v
	}
	if v, err := mr.Header.Subject(); err == nil && strings.TrimSpace(v) != "" {
		subject = strings.TrimSpace(v)
	}
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		if h, ok := p.Header.(*mail.InlineHeader); ok {
			ct, _, _ := h.ContentType()
			if strings.HasPrefix(strings.ToLower(ct), "text/plain") {
				data, _ := io.ReadAll(io.LimitReader(p.Body, 4000))
				preview = strings.TrimSpace(string(data))
				break
			}
			if strings.HasPrefix(strings.ToLower(ct), "text/html") && htmlBody == "" {
				data, _ := io.ReadAll(io.LimitReader(p.Body, 8000))
				htmlBody = string(data)
				continue
			}
		}
		_, _ = io.Copy(io.Discard, p.Body)
	}
	if preview == "" && htmlBody != "" {
		text := htmlTagRe.ReplaceAllString(htmlBody, " ")
		preview = strings.TrimSpace(stdhtml.UnescapeString(text))
	}
	if runes := []rune(preview); len(runes) > 300 {
		preview = string(runes[:300]) + "…"
	}
	return from, subject, preview
}

var htmlTagRe = regexp.MustCompile(`(?s)<[^>]*>`)
