package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSendProviders(t *testing.T) {
	cases := []struct {
		provider string
		cfg      func(url string) Config
		check    func(t *testing.T, payload map[string]any)
	}{
		{
			provider: ProviderBark,
			cfg:      func(url string) Config { return Config{Provider: ProviderBark, BarkURL: url} },
			check: func(t *testing.T, payload map[string]any) {
				if payload["title"] == "" || payload["body"] == "" || payload["group"] != "MailGO" {
					t.Fatalf("unexpected bark payload: %v", payload)
				}
			},
		},
		{
			provider: ProviderFeishu,
			cfg:      func(url string) Config { return Config{Provider: ProviderFeishu, FeishuURL: url} },
			check: func(t *testing.T, payload map[string]any) {
				if payload["msg_type"] != "text" {
					t.Fatalf("unexpected feishu payload: %v", payload)
				}
			},
		},
		{
			provider: ProviderWebhook,
			cfg:      func(url string) Config { return Config{Provider: ProviderWebhook, WebhookURL: url} },
			check: func(t *testing.T, payload map[string]any) {
				if payload["event"] != "new_mail" || payload["mailbox"] != "bob@example.com" || payload["subject"] != "hi" {
					t.Fatalf("unexpected webhook payload: %v", payload)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			var got map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if err := json.Unmarshal(body, &got); err != nil {
					t.Errorf("decode payload: %v", err)
				}
				_, _ = w.Write([]byte(`{"ok":true}`))
			}))
			defer srv.Close()
			n := &Notifier{client: srv.Client()}
			extra := map[string]any{"event": "new_mail", "mailbox": "bob@example.com", "from": "alice@example.com", "subject": "hi", "preview": "hello"}
			if err := n.send(context.Background(), tc.cfg(srv.URL), "MailGO 新邮件：hi", "正文", extra); err != nil {
				t.Fatalf("send: %v", err)
			}
			tc.check(t, got)
		})
	}
}

func TestSendRejectsBadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer srv.Close()
	n := &Notifier{client: srv.Client()}
	err := n.send(context.Background(), Config{Provider: ProviderWebhook, WebhookURL: srv.URL}, "t", "b", nil)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected HTTP 403 error, got %v", err)
	}
}

func TestSendRejectsProviderErrorBody(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		body     string
		cfg      func(url string) Config
	}{
		{
			name:     "bark",
			provider: ProviderBark,
			body:     `{"code":400,"message":"bad device key"}`,
			cfg:      func(url string) Config { return Config{Provider: ProviderBark, BarkURL: url} },
		},
		{
			name:     "feishu",
			provider: ProviderFeishu,
			body:     `{"code":19021,"msg":"sign match fail"}`,
			cfg:      func(url string) Config { return Config{Provider: ProviderFeishu, FeishuURL: url} },
		},
		{
			name:     "feishu-status-code",
			provider: ProviderFeishu,
			body:     `{"StatusCode":19024,"StatusMessage":"Key Words Not Found"}`,
			cfg:      func(url string) Config { return Config{Provider: ProviderFeishu, FeishuURL: url} },
		},
		{
			name:     "telegram",
			provider: ProviderTelegram,
			body:     `{"ok":false,"description":"Bad Request: chat not found"}`,
			cfg: func(url string) Config {
				return Config{Provider: ProviderTelegram, TelegramToken: "token", TelegramChat: "1"}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			n := &Notifier{client: srv.Client()}
			cfg := tc.cfg(srv.URL)
			if cfg.Provider == ProviderTelegram {
				n.client.Transport = rewriteHostTransport{base: srv.Client().Transport, target: srv.URL}
			}
			if err := n.send(context.Background(), cfg, "t", "b", nil); err == nil {
				t.Fatalf("expected provider error for %s", tc.provider)
			}
		})
	}
}

type rewriteHostTransport struct {
	base   http.RoundTripper
	target string
}

func (rt rewriteHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	target, err := url.Parse(rt.target)
	if err != nil {
		return nil, err
	}
	clone.URL.Scheme = target.Scheme
	clone.URL.Host = target.Host
	return rt.base.RoundTrip(clone)
}

func TestSummarize(t *testing.T) {
	raw := "From: Alice <alice@example.com>\r\nTo: bob@example.net\r\nSubject: Hello\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nhello world\r\n"
	from, subject, preview := summarize([]byte(raw))
	if from != "Alice <alice@example.com>" || subject != "Hello" || preview != "hello world" {
		t.Fatalf("summarize = %q %q %q", from, subject, preview)
	}
}

func TestValidateConfig(t *testing.T) {
	if err := ValidateConfig(Config{Provider: ProviderTelegram, TelegramToken: "t"}); err == nil {
		t.Fatal("telegram without chat id must fail")
	}
	if err := ValidateConfig(Config{Provider: ProviderBark, BarkURL: "https://api.day.app/key"}); err != nil {
		t.Fatalf("valid bark config rejected: %v", err)
	}
	if err := ValidateConfig(Config{Provider: "unknown"}); err == nil {
		t.Fatal("unknown provider must fail")
	}
}

func TestSummarizeHTMLEmailPreview(t *testing.T) {
	raw := "From: <news@example.com>\r\nSubject: 周报\r\nMIME-Version: 1.0\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<div><style>.x{color:red}</style><p>Hello <b>HTML</b></p></div>\r\n"
	_, subject, preview := summarize([]byte(raw))
	if subject != "周报" {
		t.Fatalf("subject = %q", subject)
	}
	if !strings.Contains(preview, "Hello") || !strings.Contains(preview, "HTML") || strings.Contains(preview, "<") {
		t.Fatalf("unexpected HTML preview: %q", preview)
	}
}
