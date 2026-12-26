package webapi

import (
	"bytes"
	"strings"
	"testing"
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
