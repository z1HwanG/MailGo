package webapi

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestSplitRecipientsQuotedCommaAndSemicolon(t *testing.T) {
	got := splitRecipients(`Alice <alice@example.com>, "Doe, John" <john@example.com>, alice@example.com; Bob <bob@example.org>`)
	want := []string{"alice@example.com", "john@example.com", "bob@example.org"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("splitRecipients = %#v, want %#v", got, want)
	}
}

func TestParseSendFormQuotedRecipientsAndInvalidInput(t *testing.T) {
	rec := httptest.NewRecorder()
	// Rebuild multipart body to exercise the form path used by buildComposeForm.
	boundary := "recip-boundary"
	multipartBody := "--" + boundary + "\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\n" +
		`Alice <alice@example.com>, "Doe, John" <john@example.com>` +
		"\r\n--" + boundary + "--\r\n"
	mReq := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(multipartBody))
	mReq.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	in, _, err := (&Server{}).parseSendForm(rec, mReq)
	if err != nil {
		t.Fatalf("parseSendForm: %v", err)
	}
	if !reflect.DeepEqual(in.To, []string{"alice@example.com", "john@example.com"}) {
		t.Fatalf("To = %#v", in.To)
	}

	badReq := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(
		"--"+boundary+"\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\nnot-an-address, good@example.com\r\n--"+boundary+"--\r\n"))
	badReq.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	if _, _, err := (&Server{}).parseSendForm(httptest.NewRecorder(), badReq); err == nil || !strings.Contains(err.Error(), "收件人地址格式无效") {
		t.Fatalf("invalid recipient error = %v", err)
	}
}

func TestDraftRecipientRoundTripKeepsHalfTypedAndQuotedTokens(t *testing.T) {
	rawTo := `Alice <alice@example.com>, "Doe, John" <john@example.com>, half@`
	draftReq := httptest.NewRequest(http.MethodPost, "/api/drafts", strings.NewReader(
		"--b\r\nContent-Disposition: form-data; name=\"to\"\r\n\r\n"+rawTo+"\r\n--b--\r\n"))
	draftReq.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	in, _, err := (&Server{}).parseComposeForm(httptest.NewRecorder(), draftReq, false)
	if err != nil {
		t.Fatalf("draft form should allow in-progress recipient: %v", err)
	}
	if !strings.Contains(strings.Join(in.To, ", "), "half@") || len(in.To) != 3 {
		t.Fatalf("draft To tokens = %#v", in.To)
	}
	raw, err := buildRichOutboundMessage("me@example.com", outboundOptions{To: in.To, Subject: "draft", Text: "body"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err := parseMessageParts(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	// Re-run through the same fallback openDraft uses in the UI.
	toField := view.To
	if toField == "" {
		t.Fatal("half-typed draft To header was lost on parse")
	}
	if !strings.Contains(toField, "john@example.com") {
		t.Fatalf("quoted comma recipient missing after round trip: %q", toField)
	}
}
