package webapi

import (
	"bytes"
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

type countingReader struct {
	r         io.Reader
	bytesRead int64
}

func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	r.bytesRead += int64(n)
	return n, err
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

func TestMessageViewCacheReusesExactAttachmentSizes(t *testing.T) {
	const firstSize = 4096
	const secondSize = 1237
	firstPayload := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("a"), firstSize))
	secondPayload := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("b"), secondSize))
	raw := []byte(strings.Join([]string{
		"From: Alice <alice@example.com>",
		"To: Bob <bob@example.net>",
		"Subject: Cached attachments",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="mailgo-cache"`,
		"",
		"--mailgo-cache",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"plain body",
		"--mailgo-cache",
		"Content-Type: application/octet-stream",
		`Content-Disposition: attachment; filename="first.bin"`,
		"Content-Transfer-Encoding: base64",
		"",
		firstPayload,
		"--mailgo-cache",
		"Content-Type: application/octet-stream",
		`Content-Disposition: attachment; filename="second.bin"`,
		"Content-Transfer-Encoding: base64",
		"",
		secondPayload,
		"--mailgo-cache--",
		"",
	}, "\r\n"))
	messagePath := filepath.Join(t.TempDir(), "message.eml")
	if err := os.WriteFile(messagePath, raw, 0o600); err != nil {
		t.Fatalf("write message: %v", err)
	}
	identity, err := os.Stat(messagePath)
	if err != nil {
		t.Fatalf("stat message: %v", err)
	}

	cache := newMessageViewCache(4, 1<<20)
	key := messageViewCacheKey{owner: "alice@example.com", messageID: 41}
	parses := 0
	var bytesRead int64
	load := func() (parsedMessage, os.FileInfo, error) {
		parses++
		reader := &countingReader{r: bytes.NewReader(raw)}
		view, err := parseMessageParts(reader)
		bytesRead += reader.bytesRead
		return view, identity, err
	}

	first, err := cache.load(key, identity, load)
	if err != nil {
		t.Fatalf("load first view: %v", err)
	}
	if len(first.Attachments) != 2 ||
		first.Attachments[0].Size != firstSize ||
		first.Attachments[1].Size != secondSize {
		t.Fatalf("first attachment sizes = %+v; want %d and %d", first.Attachments, firstSize, secondSize)
	}
	if bytesRead < int64(len(raw)) {
		t.Fatalf("first load read %d bytes, want at least %d", bytesRead, len(raw))
	}
	firstBytesRead := bytesRead

	second, err := cache.load(key, identity, load)
	if err != nil {
		t.Fatalf("load cached view: %v", err)
	}
	if parses != 1 {
		t.Fatalf("parse count = %d, want 1", parses)
	}
	if bytesRead != firstBytesRead {
		t.Fatalf("total bytes read = %d, want %d from the first load only", bytesRead, firstBytesRead)
	}
	if len(second.Attachments) != 2 ||
		second.Attachments[0].Size != firstSize ||
		second.Attachments[1].Size != secondSize {
		t.Fatalf("cached attachment sizes = %+v; want %d and %d", second.Attachments, firstSize, secondSize)
	}
}

func TestMessageViewCacheIsolatesOwnersAndRejectsChangedFile(t *testing.T) {
	messagePath := filepath.Join(t.TempDir(), "message.eml")
	if err := os.WriteFile(messagePath, []byte("first"), 0o600); err != nil {
		t.Fatalf("write message: %v", err)
	}
	identity, err := os.Stat(messagePath)
	if err != nil {
		t.Fatalf("stat message: %v", err)
	}
	cache := newMessageViewCache(4, 1<<20)
	aliceKey := messageViewCacheKey{owner: "alice@example.com", messageID: 1}
	cache.put(aliceKey, identity, parsedMessage{Subject: "alice"})

	if _, ok := cache.get(messageViewCacheKey{owner: "bob@example.com", messageID: 1}, identity); ok {
		t.Fatal("cache returned an entry across mailbox owners")
	}
	if view, ok := cache.get(aliceKey, identity); !ok || view.Subject != "alice" {
		t.Fatalf("alice cache hit = %+v, %t; want cached subject", view, ok)
	}

	if err := os.WriteFile(messagePath, []byte("other"), 0o600); err != nil {
		t.Fatalf("replace message: %v", err)
	}
	changedTime := identity.ModTime().Add(2 * time.Second)
	if err := os.Chtimes(messagePath, changedTime, changedTime); err != nil {
		t.Fatalf("change message timestamp: %v", err)
	}
	changed, err := os.Stat(messagePath)
	if err != nil {
		t.Fatalf("stat replaced message: %v", err)
	}
	if _, ok := cache.get(aliceKey, changed); ok {
		t.Fatal("cache returned an entry for a changed Maildir file")
	}
}

func TestMessageViewCacheEnforcesEntryAndByteLimits(t *testing.T) {
	messagePath := filepath.Join(t.TempDir(), "message.eml")
	if err := os.WriteFile(messagePath, []byte("message"), 0o600); err != nil {
		t.Fatalf("write message: %v", err)
	}
	identity, err := os.Stat(messagePath)
	if err != nil {
		t.Fatalf("stat message: %v", err)
	}

	cache := newMessageViewCache(2, 1<<20)
	for id := int64(1); id <= 3; id++ {
		cache.put(messageViewCacheKey{owner: "alice@example.com", messageID: id}, identity, parsedMessage{Subject: "entry"})
	}
	if _, ok := cache.get(messageViewCacheKey{owner: "alice@example.com", messageID: 1}, identity); ok {
		t.Fatal("cache retained more than two entries")
	}
	if _, ok := cache.get(messageViewCacheKey{owner: "alice@example.com", messageID: 3}, identity); !ok {
		t.Fatal("cache evicted the newest entry")
	}

	byteLimited := newMessageViewCache(4, 1024)
	key := messageViewCacheKey{owner: "alice@example.com", messageID: 4}
	byteLimited.put(key, identity, parsedMessage{Body: strings.Repeat("x", 2048)})
	if _, ok := byteLimited.get(key, identity); ok {
		t.Fatal("cache retained an entry larger than its byte limit")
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
