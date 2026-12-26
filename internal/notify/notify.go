// Package notify sends new-mail notifications to Bark, Feishu, Telegram or a generic webhook.
package notify

import (
	"bytes"
	"context"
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
	"time"

	"github.com/emersion/go-message/mail"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Setting keys stored in the settings table.
const (
	KeyEnabled        = "notify_enabled"
	KeyProvider       = "notify_provider"
	KeyBarkURL        = "notify_bark_url"
	KeyFeishuURL      = "notify_feishu_url"
	KeyTelegramToken  = "notify_telegram_token"
	KeyTelegramChatID = "notify_telegram_chat_id"
	KeyWebhookURL     = "notify_webhook_url"
	ProviderBark      = "bark"
	ProviderFeishu    = "feishu"
	ProviderTelegram  = "telegram"
	ProviderWebhook   = "webhook"
)

// Config holds notification settings.
type Config struct {
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"`
	BarkURL       string `json:"bark_url"`
	FeishuURL     string `json:"feishu_url"`
	TelegramToken string `json:"telegram_token"`
	TelegramChat  string `json:"telegram_chat_id"`
	WebhookURL    string `json:"webhook_url"`
}

// LoadConfig reads notification settings from the database.
func LoadConfig(ctx context.Context, db *store.DB) (Config, error) {
	values, err := db.GetSettings(ctx)
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Enabled:       values[KeyEnabled] == "true",
		Provider:      values[KeyProvider],
		BarkURL:       values[KeyBarkURL],
		FeishuURL:     values[KeyFeishuURL],
		TelegramToken: values[KeyTelegramToken],
		TelegramChat:  values[KeyTelegramChatID],
		WebhookURL:    values[KeyWebhookURL],
	}
	if cfg.Provider == "" {
		cfg.Provider = ProviderBark
	}
	return cfg, nil
}

// SaveConfig persists notification settings.
func SaveConfig(ctx context.Context, db *store.DB, cfg Config) error {
	return db.SetSettings(ctx, map[string]string{
		KeyEnabled:        fmt.Sprintf("%t", cfg.Enabled),
		KeyProvider:       cfg.Provider,
		KeyBarkURL:        strings.TrimSpace(cfg.BarkURL),
		KeyFeishuURL:      strings.TrimSpace(cfg.FeishuURL),
		KeyTelegramToken:  strings.TrimSpace(cfg.TelegramToken),
		KeyTelegramChatID: strings.TrimSpace(cfg.TelegramChat),
		KeyWebhookURL:     strings.TrimSpace(cfg.WebhookURL),
	})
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
	default:
		return errors.New("不支持的通知渠道")
	}
	return nil
}

// Notifier sends notifications using settings stored in PostgreSQL.
type Notifier struct {
	db     *store.DB
	client *http.Client
}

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

func (n *Notifier) notifyNewMail(ctx context.Context, mail NewMail) error {
	cfg, err := LoadConfig(ctx, n.db)
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return nil
	}
	if err := ValidateConfig(cfg); err != nil {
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
	return n.send(ctx, cfg, title, body, extra)
}

// SendTest sends a test notification with the currently configured provider.
func (n *Notifier) SendTest(ctx context.Context) error {
	if n == nil || n.db == nil {
		return errors.New("通知服务未初始化")
	}
	cfg, err := LoadConfig(ctx, n.db)
	if err != nil {
		return err
	}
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
		payload := map[string]any{"msg_type": "text", "content": map[string]any{"text": title + "\n" + body}}
		resp, err := n.postJSON(ctx, cfg.FeishuURL, payload, nil)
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
	resp, err := n.client.Do(req)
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
