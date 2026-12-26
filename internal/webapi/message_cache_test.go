package webapi

import (
	"io"
	"strings"
	"testing"
)

type repeatingReader struct {
	remaining int64
	value     byte
}

func (r *repeatingReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, io.EOF
	}
	n := int64(len(p))
	if n > r.remaining {
		n = r.remaining
	}
	for i := int64(0); i < n; i++ {
		p[i] = r.value
	}
	r.remaining -= n
	return int(n), nil
}

func TestParseMessagePartsReportsLargeAttachmentSize(t *testing.T) {
	const attachmentSize = int64(maxWebAttachmentBytes + 4096)
	prefix := strings.Join([]string{
		"From: Alice <alice@example.com>",
		"To: Bob <bob@example.net>",
		"Subject: Large attachment",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="mailgo-large"`,
		"",
		"--mailgo-large",
		"Content-Type: application/octet-stream",
		`Content-Disposition: attachment; filename="large.bin"`,
		"Content-Transfer-Encoding: binary",
		"",
		"",
	}, "\r\n")
	suffix := "\r\n--mailgo-large--\r\n"
	raw := io.MultiReader(
		strings.NewReader(prefix),
		&repeatingReader{remaining: attachmentSize, value: 'x'},
		strings.NewReader(suffix),
	)
	view, err := parseMessageParts(raw)
	if err != nil {
		t.Fatalf("parse message: %v", err)
	}
	if len(view.Attachments) != 1 {
		t.Fatalf("attachments = %+v, want one", view.Attachments)
	}
	if got := view.Attachments[0].Size; got != attachmentSize {
		t.Fatalf("attachment size = %d, want %d", got, attachmentSize)
	}
}

func TestParseMessageSummary(t *testing.T) {
	raw := strings.Join([]string{
		"From: Alice <alice@example.com>",
		"To: Bob <bob@example.net>",
		"Subject: 搜索缓存",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="mailgo-summary"`,
		"",
		"--mailgo-summary",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"  hello   cached\tpreview  ",
		"--mailgo-summary",
		"Content-Type: application/octet-stream",
		`Content-Disposition: attachment; filename="report.bin"`,
		"Content-Transfer-Encoding: base64",
		"",
		"Y2FjaGVk",
		"--mailgo-summary--",
		"",
	}, "\r\n")
	got, err := parseMessageSummary(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse summary: %v", err)
	}
	if got.Subject != "搜索缓存" || got.From != `"Alice" <alice@example.com>` {
		t.Fatalf("unexpected headers: %+v", got)
	}
	if got.Preview != "hello cached preview" {
		t.Fatalf("preview = %q", got.Preview)
	}
	if !got.HasAttachment {
		t.Fatal("attachment marker was not detected")
	}
}

func TestStreamAttachmentBodyDoesNotTruncate(t *testing.T) {
	const size = int64(64<<20 + 1)
	body := &repeatingReader{remaining: size, value: 'z'}
	if err := streamAttachmentBody(io.Discard, body); err != nil {
		t.Fatalf("stream attachment: %v", err)
	}
	if body.remaining != 0 {
		t.Fatalf("stream stopped with %d bytes unread", body.remaining)
	}
}
