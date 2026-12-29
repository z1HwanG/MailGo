package outbound

import (
	"bytes"
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestBuildBounceMessageMultipartReport(t *testing.T) {
	b := &store.PendingBounce{
		QueueID:   42,
		BounceID:  "0123456789abcdef0123456789abcdef",
		Sender:    "Sender@Example.com",
		Subject:   "Original subject",
		MessageID: "<orig-42@example.net>",
		Outcome:   "partial",
		Failures: []store.RecipientFailure{
			{Recipient: "fail@example.net", Reason: "SMTP error 550: mailbox unavailable", Permanent: true},
			{Recipient: "temp@example.net", Reason: "SMTP error 450: try later", Permanent: false},
		},
	}
	raw := BuildBounceMessage(b, config.Config{Hostname: "mail.example.test"}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if strings.Contains(string(raw), "BODY-SECRET") || strings.Contains(string(raw), "attachment-secret") {
		t.Fatal("bounce leaked original body or attachment content")
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("parse bounce: %v", err)
	}
	wantID := "<bounce-0123456789abcdef0123456789abcdef@mail.example.test>"
	if msg.Header.Get("Message-ID") != wantID {
		t.Fatalf("deterministic Message-ID = %q", msg.Header.Get("Message-ID"))
	}
	if !strings.Contains(string(raw), `boundary="mailgo-bounce-0123456789abcdef0123456789abcdef"`) {
		t.Fatalf("deterministic boundary missing: %s", raw)
	}
	repeat := BuildBounceMessage(b, config.Config{Hostname: "mail.example.test"}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if !bytes.Equal(raw, repeat) {
		t.Fatal("bounce rendering is not deterministic for retries")
	}
	if msg.Header.Get("Auto-Submitted") != "auto-replied" || msg.Header.Get("X-Auto-Response-Suppress") != "All" {
		t.Fatalf("missing loop-prevention headers: %v", msg.Header)
	}
	if msg.Header.Get("To") != "<sender@example.com>" {
		t.Fatalf("To = %q", msg.Header.Get("To"))
	}
	mediaType, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/report" || params["report-type"] != "delivery-status" {
		t.Fatalf("Content-Type = %q (%v), want multipart/report; report-type=delivery-status", msg.Header.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	part1, err := mr.NextPart()
	if err != nil {
		t.Fatalf("read human part: %v", err)
	}
	human, _ := io.ReadAll(part1)
	if part1.Header.Get("Content-Type") == "" || !strings.Contains(string(human), "Original subject: Original subject") ||
		!strings.Contains(string(human), "Original message ID: <orig-42@example.net>") ||
		!strings.Contains(string(human), "fail@example.net: SMTP error 550: mailbox unavailable") ||
		!strings.Contains(string(human), "temp@example.net: SMTP error 450: try later") ||
		!strings.Contains(string(human), "Some recipients received the message") {
		t.Fatalf("human-readable part missing expected content:\n%s", human)
	}
	part2, err := mr.NextPart()
	if err != nil {
		t.Fatalf("read delivery-status part: %v", err)
	}
	status, _ := io.ReadAll(part2)
	if !strings.HasPrefix(part2.Header.Get("Content-Type"), "message/delivery-status") {
		t.Fatalf("second part type = %q", part2.Header.Get("Content-Type"))
	}
	statusText := string(status)
	for _, want := range []string{
		"Reporting-MTA: dns; mail.example.test",
		"Final-Recipient: rfc822; fail@example.net",
		"Final-Recipient: rfc822; temp@example.net",
		"Action: failed",
		"Status: 5.0.0",
		"Status: 4.4.0",
		"Diagnostic-Code: smtp; SMTP error 550: mailbox unavailable",
		"Diagnostic-Code: smtp; SMTP error 450: try later",
	} {
		if !strings.Contains(statusText, want) {
			t.Fatalf("delivery-status part missing %q:\n%s", want, statusText)
		}
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("expected exactly two report parts, err=%v", err)
	}

	failed := *b
	failed.Outcome = "failed"
	failedRaw := string(BuildBounceMessage(&failed, config.Config{Hostname: "mail.example.test"}, time.Now()))
	if !strings.Contains(failedRaw, "could not be delivered to one or more recipients") {
		t.Fatal("failed bounce missing readable failure wording")
	}
}

func TestBounceIdentityIsPersistentAndNotQueueIDBased(t *testing.T) {
	base := &store.PendingBounce{
		QueueID: 1, BounceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Sender: "sender@example.com", Outcome: "failed",
		Failures: []store.RecipientFailure{{Recipient: "bad@example.net", Reason: "550", Permanent: true}},
	}
	other := *base
	other.BounceID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	arrived := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rawA := BuildBounceMessage(base, config.Config{Hostname: "mail.one.test"}, arrived)
	rawB := BuildBounceMessage(&other, config.Config{Hostname: "mail.one.test"}, arrived)
	if bytes.Equal(rawA, rawB) || BounceFileName(base.BounceID) == BounceFileName(other.BounceID) {
		t.Fatal("same queue ID with different bounce identities rendered identical content/file")
	}
	if !strings.Contains(string(rawA), "Message-ID: <bounce-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa@mail.one.test>") {
		t.Fatalf("Message-ID does not use persisted identity:\n%s", rawA)
	}
	// Once render host is persisted, a later hostname change must not change content.
	base.RenderHost = "mail.one.test"
	retryHostChanged := BuildBounceMessage(base, config.Config{Hostname: "mail.two.test"}, arrived)
	if !bytes.Equal(rawA, retryHostChanged) {
		t.Fatal("hostname change altered persisted bounce content")
	}
}

func TestOriginalMailMetadataExtractsOnlyHeaders(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "msg.eml")
	raw := "Subject: =?utf-8?q?Original_Subject?=\r\nMessage-ID: <meta@example.net>\r\nAuto-Submitted: auto-replied\r\nX-Secret: hidden\r\n\r\nBODY-SECRET\r\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	subject, messageID, auto := originalMailMetadata(path)
	if subject != "Original Subject" || messageID != "<meta@example.net>" || !auto {
		t.Fatalf("metadata = %q %q %v", subject, messageID, auto)
	}
	if strings.Contains(subject+messageID, "BODY-SECRET") {
		t.Fatal("metadata leaked body")
	}
	if err := os.WriteFile(path, []byte("Subject: Normal\r\nMessage-ID: <normal@example.net>\r\nAuto-Submitted: no\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	subject, messageID, auto = originalMailMetadata(path)
	if subject != "Normal" || messageID != "<normal@example.net>" || auto {
		t.Fatalf("normal metadata = %q %q %v", subject, messageID, auto)
	}
	if err := os.WriteFile(path, []byte("Precedence: bulk\r\nSubject: List\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, auto := originalMailMetadata(path); !auto {
		t.Fatal("Precedence: bulk should be treated as auto-generated")
	}
	ctCases := []struct {
		name string
		ct   string
		want bool
	}{
		{name: "unquoted report-type", ct: "multipart/report; report-type=delivery-status; boundary=x", want: true},
		{name: "quoted report-type", ct: `multipart/report; report-type="delivery-status"; boundary="abc-1"`, want: true},
		{name: "folded mixed case", ct: "MULTIPART/REPORT;\r\n\treport-type=\"DELIVERY-STATUS\";\r\n boundary=\"fold-1\"", want: true},
		{name: "extra params and spaces", ct: `multipart/report ; charset="utf-8"; report-type = "delivery-status" ; boundary = "x=y"`, want: true},
		{name: "wrong report-type", ct: `multipart/report; report-type="delivery-notification"; boundary=x`, want: false},
		{name: "prefix suffix report-type", ct: `multipart/report; report-type=delivery-status-extra; boundary=x`, want: false},
		{name: "similar main type", ct: `multipart/reporting; report-type=delivery-status; boundary=x`, want: false},
		{name: "unrelated param value", ct: `text/plain; x-note="multipart/report; report-type=delivery-status"`, want: false},
		{name: "missing report-type", ct: `multipart/report; boundary=x`, want: false},
		{name: "malformed unclosed quote", ct: `multipart/report; report-type="delivery-status; boundary=x`, want: false},
		{name: "malformed bad param", ct: `multipart/report; report-type=delivery-status; =broken`, want: false},
	}
	for _, tc := range ctCases {
		t.Run(tc.name, func(t *testing.T) {
			raw := "Content-Type: " + tc.ct + "\r\nSubject: CT test\r\n\r\nbody\r\n"
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, auto := originalMailMetadata(path)
			if auto != tc.want {
				t.Fatalf("Content-Type %q auto = %v, want %v", tc.ct, auto, tc.want)
			}
		})
	}
	if s, m, a := originalMailMetadata(filepath.Join(dir, "missing.eml")); s != "" || m != "" || a {
		t.Fatalf("missing metadata = %q %q %v", s, m, a)
	}
}

func TestBuildAttemptFailuresUsesStructuredPermanentAndCurrentErrors(t *testing.T) {
	perm := map[string]string{"perm@example.net": "550 no such user"}
	remaining := []string{"temp@example.net", "other@example.net"}
	failures := buildAttemptFailures(perm, remaining, &testError{msg: "temp@example.net: 450 try later\nother@example.net: 451 busy"})
	if len(failures) != 3 {
		t.Fatalf("failures = %+v, want 3", failures)
	}
	byRcpt := map[string]store.RecipientFailure{}
	for _, f := range failures {
		byRcpt[f.Recipient] = f
	}
	if !byRcpt["perm@example.net"].Permanent || byRcpt["perm@example.net"].Reason != "550 no such user" {
		t.Fatalf("permanent failure = %+v", byRcpt["perm@example.net"])
	}
	if byRcpt["temp@example.net"].Permanent || byRcpt["temp@example.net"].Reason != "450 try later" {
		t.Fatalf("temp failure = %+v", byRcpt["temp@example.net"])
	}
	if byRcpt["other@example.net"].Reason != "451 busy" {
		t.Fatalf("other failure = %+v", byRcpt["other@example.net"])
	}
	if got := buildAttemptFailures(perm, nil, nil); len(got) != 1 || !got[0].Permanent {
		t.Fatalf("permanent-only failures = %+v", got)
	}

	// Unattributable temporary errors must use a generic reason rather than copying another
	// recipient's diagnostic text; semicolon-separated recipient reasons stay attributed.
	failures = buildAttemptFailures(perm, []string{"one@example.net", "two@example.net"},
		&testError{msg: "one@example.net: 450 try later; two@example.net: 451 busy"})
	byRcpt = map[string]store.RecipientFailure{}
	for _, f := range failures {
		byRcpt[f.Recipient] = f
	}
	if byRcpt["one@example.net"].Reason != "450 try later" || byRcpt["two@example.net"].Reason != "451 busy" {
		t.Fatalf("semicolon-separated reasons = %+v", byRcpt)
	}
	failures = buildAttemptFailures(perm, []string{"one@example.net", "two@example.net"},
		&testError{msg: "one@example.net: 450 try later\nconnection reset while contacting two@example.net"})
	byRcpt = map[string]store.RecipientFailure{}
	for _, f := range failures {
		byRcpt[f.Recipient] = f
	}
	if byRcpt["one@example.net"].Reason != "450 try later" {
		t.Fatalf("attributed reason = %+v", byRcpt["one@example.net"])
	}
	if byRcpt["two@example.net"].Reason != "delivery failed" {
		t.Fatalf("unattributed reason leaked text: %+v", byRcpt["two@example.net"])
	}
	if byRcpt["perm@example.net"].Reason != "550 no such user" {
		t.Fatalf("permanent reason contaminated: %+v", byRcpt["perm@example.net"])
	}
}

func TestSanitizeBounceTextStripsControlsAndKeepsValidUTF8(t *testing.T) {
	long := strings.Repeat("邮", 1000)
	got := sanitizeHeaderText("bad\x00\xff\r\n"+long, "")
	if strings.ContainsRune(got, 0) || strings.ContainsAny(got, "\r\n") {
		t.Fatalf("control characters remained: %q", got)
	}
	if len([]rune(got)) != 900 {
		t.Fatalf("rune length = %d, want 900", len([]rune(got)))
	}
	for _, r := range got {
		if r == '\uFFFD' {
			t.Fatal("invalid UTF-8 replacement remained in sanitized header")
		}
	}
	reason := sanitizeBounceReason("line1\r\nline2\x00" + strings.Repeat("x", 600))
	if strings.ContainsAny(reason, "\r\n\x00") || len([]rune(reason)) != 500 {
		t.Fatalf("reason sanitization = %q (len %d)", reason, len([]rune(reason)))
	}
	if rcpt := sanitizeBounceRecipient("bad\r\n<addr@example.net>\x00"); strings.ContainsAny(rcpt, "\r\n\x00") {
		t.Fatalf("recipient sanitization = %q", rcpt)
	}
}

func TestVerifyBounceFileRequiresExactCompleteContent(t *testing.T) {
	store := &maildir.Store{Root: t.TempDir()}
	w := &Worker{mail: store}
	expected := []byte("Subject: bounce\r\nMessage-ID: <bounce-id@mail.test>\r\n\r\nfull body\r\n")
	rel, _, _, err := store.DeliverNamed("alice@example.com", "INBOX", "mailgo-dsn-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.mailgo", bytes.NewReader(expected))
	if err != nil {
		t.Fatal(err)
	}
	size, exists, match, err := w.verifyBounceFile("alice@example.com", rel, expected)
	if err != nil || !exists || !match || size != int64(len(expected)) {
		t.Fatalf("verify full = size %d exists %v match %v err %v", size, exists, match, err)
	}
	for name, content := range map[string][]byte{
		"zero-byte": {},
		"half":      expected[:len(expected)/2],
		"mismatch":  bytes.Replace(expected, []byte("full body"), []byte("other bod"), 1),
	} {
		path := store.UserDir("alice@example.com")
		if err := os.WriteFile(filepath.Join(path, filepath.FromSlash(rel)), content, 0o600); err != nil {
			t.Fatal(err)
		}
		size, exists, match, err := w.verifyBounceFile("alice@example.com", rel, expected)
		if err != nil || !exists || match || size != int64(len(content)) {
			t.Fatalf("%s verify = size %d exists %v match %v err %v", name, size, exists, match, err)
		}
	}
	if _, exists, match, err := w.verifyBounceFile("alice@example.com", "new/missing.mailgo", expected); err != nil || exists || match {
		t.Fatalf("missing verify = exists %v match %v err %v", exists, match, err)
	}
}

func TestLegacyFailureHistoryProductionEntry(t *testing.T) {
	if legacyFailureHistory(store.QueueItem{}) {
		t.Fatal("fresh job marked as legacy failure history")
	}
	if !legacyFailureHistory(store.QueueItem{HadPermanentFailure: true}) {
		t.Fatal("prior permanent failure not treated as legacy history")
	}
	if !legacyFailureHistory(store.QueueItem{Outcome: "partial"}) {
		t.Fatal("prior partial outcome not treated as legacy history")
	}
}

func TestProcessPendingBouncesExitsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := &Worker{db: &store.DB{}, mail: &maildir.Store{}}
	w.processPendingBounces(ctx)
}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }
