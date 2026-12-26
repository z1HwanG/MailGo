package webapi

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func TestBuildRichOutboundWithCcAndHTML(t *testing.T) {
	opts := outboundOptions{
		To:      []string{"bob@example.net"},
		Cc:      []string{"carol@example.com"},
		Subject: "季度报告",
		Text:    "纯文本摘要",
		HTML:    "<p>HTML <strong>正文</strong></p>",
	}
	raw, err := buildRichOutboundMessage("alice@example.com", opts, []outAttachment{
		{Filename: "report.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")},
	})
	if err != nil {
		t.Fatalf("build rich message: %v", err)
	}
	if strings.Contains(string(raw), "\nBcc:") {
		t.Fatalf("Bcc must never appear in message headers")
	}
	view, err := parseMessageParts(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse rich message: %v", err)
	}
	if !strings.Contains(view.Cc, "carol@example.com") {
		t.Fatalf("cc header missing: %+v", view.Cc)
	}
	if !strings.Contains(view.HTML, "<strong>正文</strong>") || view.Body != "纯文本摘要" {
		t.Fatalf("body parts mismatch: body=%q html=%q", view.Body, view.HTML)
	}
	if len(view.Attachments) != 1 || view.Attachments[0].Filename != "report.pdf" || view.Attachments[0].Size == 0 {
		t.Fatalf("attachment metadata mismatch: %+v", view.Attachments)
	}
}

func TestHTMLToPlainTextAndFlags(t *testing.T) {
	got := htmlToPlainText("<div style='display:none'>x</div><p>Hello <b>World</b></p><script>alert(1)</script><p>Next<br>line</p>")
	if strings.Contains(got, "alert") || !strings.Contains(got, "Hello World") || !strings.Contains(got, "Next") {
		t.Fatalf("unexpected html text conversion: %q", got)
	}
	flags := toggleFlag(nil, `\Flagged`, true)
	if !hasFlag(flags, `\Flagged`) || hasFlag(toggleFlag(flags, `\Flagged`, false), `\Flagged`) {
		t.Fatalf("toggleFlag failed: %v", flags)
	}
}

func TestParseGBKHTMLAfterUnknownCharsetPart(t *testing.T) {
	gbkHTML, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte("<div>你好，<b>HTML 正文</b>结尾</div>"))
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.Join([]string{
		"From: sender@example.com",
		"To: rcpt@example.com",
		"Subject: charset fallback",
		"MIME-Version: 1.0",
		`Content-Type: multipart/alternative; boundary="b"`,
		"",
		"--b",
		`Content-Type: text/plain; charset="x-unknown-charset"`,
		"",
		"fallback plain",
		"--b",
		`Content-Type: text/html; charset="gb2312"`,
		"Content-Transfer-Encoding: binary",
		"",
		string(gbkHTML),
		"--b--",
		"",
	}, "\r\n")
	view, err := parseMessageParts(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if !strings.Contains(view.HTML, "你好") || !strings.Contains(view.HTML, "HTML 正文") || !strings.Contains(view.HTML, "结尾") {
		t.Fatalf("GBK html not decoded or incomplete: %q", view.HTML)
	}
}

func TestParseTextPartTruncationFlag(t *testing.T) {
	large := strings.Repeat("a", maxTextPartBytes+128)
	raw := "Content-Type: text/plain; charset=utf-8\r\n\r\n" + large
	view, err := parseMessageParts(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !view.Truncated || len(view.Body) != maxTextPartBytes {
		t.Fatalf("expected truncated flag at %d bytes, got truncated=%v len=%d (%s)", maxTextPartBytes, view.Truncated, len(view.Body), fmt.Sprint(view.Truncated))
	}
}

func TestParseStopsOnMalformedTrailingPartAndKeepsBody(t *testing.T) {
	raw := strings.Join([]string{
		"From: sender@example.com",
		"Subject: partial",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="b"`,
		"",
		"--b",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"valid leading body",
		"--b",
		"MalformedHeaderWithoutColon",
		"",
		"broken",
		"--b--",
		"",
	}, "\r\n")
	done := make(chan parsedMessage, 1)
	go func() {
		view, _ := parseMessageParts(strings.NewReader(raw))
		done <- view
	}()
	select {
	case view := <-done:
		if !strings.Contains(view.Body, "valid leading body") {
			t.Fatalf("leading body lost on trailing parse error: %+v", view)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("parseMessageParts did not return on fatal trailing MIME error")
	}
}
