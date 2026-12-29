package webapi

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emersion/go-message/mail"
)

func TestStaticPagesAndAuthGuard(t *testing.T) {
	s := &Server{sess: newSessions()}
	mux := s.Handler()
	for _, tc := range []struct{ path, wantSub string }{
		{"/", "MailGO"},
		{"/app.js", "safeEmailHTML"},
		{"/style.css", ".login-card"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantSub) {
			t.Fatalf("GET %s: status=%d body_missing=%v", tc.path, rec.Code, !strings.Contains(rec.Body.String(), tc.wantSub))
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/messages", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /api/messages, got %d", rec.Code)
	}
}

func TestVersionEndpoint(t *testing.T) {
	s := &Server{sess: newSessions()}
	req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/version status = %d", rec.Code)
	}
	if got := rec.Body.String(); !strings.Contains(got, `"version"`) {
		t.Fatalf("GET /api/version body = %q", got)
	}
}

func TestBuildOutboundMessageWithAttachments(t *testing.T) {
	attachments := []outAttachment{
		{Filename: "测试 文件.txt", ContentType: "text/plain", Data: []byte("attachment text\n")},
		{Filename: "data.bin", ContentType: "application/octet-stream", Data: []byte{0, 1, 2, 255}},
	}
	raw, err := buildOutboundMessage("alice@example.com", []string{"bob@example.net"}, "带附件的邮件", "正文第一行\n第二行", attachments)
	if err != nil {
		t.Fatalf("build message: %v", err)
	}
	view, err := parseMessageParts(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if view.Subject != "带附件的邮件" || !strings.Contains(view.Body, "正文第一行") {
		t.Fatalf("unexpected message view: %+v", view)
	}
	if len(view.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %+v", view.Attachments)
	}
	if view.Attachments[0].Filename != "测试 文件.txt" || view.Attachments[1].Filename != "data.bin" {
		t.Fatalf("unexpected attachment metadata: %+v", view.Attachments)
	}
	mr, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("open message: %v", err)
	}
	got := map[string][]byte{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("next part: %v", err)
		}
		if filename, _, ok := attachmentMeta(part); ok {
			data, _ := io.ReadAll(part.Body)
			got[filename] = data
			continue
		}
		_, _ = io.Copy(io.Discard, part.Body)
	}
	if string(got["测试 文件.txt"]) != "attachment text\n" {
		t.Fatalf("unexpected text attachment: %q", got["测试 文件.txt"])
	}
	if !bytes.Equal(got["data.bin"], attachments[1].Data) {
		t.Fatalf("binary attachment changed: %v", got["data.bin"])
	}
}

func TestBuildSimpleMessage(t *testing.T) {
	raw, err := buildOutboundMessage("alice@example.com", []string{"bob@example.net"}, "hello", "line1\nline2", nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err := parseMessageParts(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if view.Subject != "hello" || !strings.Contains(view.Body, "line1") || len(view.Attachments) != 0 {
		t.Fatalf("unexpected simple message: %+v", view)
	}
}

func TestParseMessageWithHTMLBody(t *testing.T) {
	raw := strings.Join([]string{
		"From: Alice <alice@example.com>",
		"To: Bob <bob@example.net>",
		"Subject: HTML body",
		"MIME-Version: 1.0",
		`Content-Type: multipart/alternative; boundary="mailgo-test"`,
		"",
		"--mailgo-test",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"plain body",
		"--mailgo-test",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<p>Hello <strong>HTML</strong></p>",
		"--mailgo-test--",
		"",
	}, "\r\n")

	view, err := parseMessageParts(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if !strings.Contains(view.Body, "plain body") {
		t.Fatalf("plain body missing: %+v", view)
	}
	if !strings.Contains(view.HTML, "<strong>HTML</strong>") {
		t.Fatalf("HTML body missing: %+v", view)
	}
	if len(view.Attachments) != 0 {
		t.Fatalf("inline HTML must not be treated as an attachment: %+v", view.Attachments)
	}
}
