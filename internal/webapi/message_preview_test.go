package webapi

import (
	"strings"
	"testing"
)

func TestParseMessageSummaryStripsLeadingPreviewHeaderBlock(t *testing.T) {
	body := strings.Join([]string{
		`From: "Alice" <alice@example.com>`,
		`To: Bob <bob@example.net>,`,
		`  Carol <carol@example.org>`,
		`Subject: Forwarded status`,
		`  folded continuation`,
		`Date: Wed, 30 Dec 2026 09:00:00 +0000`,
		`Message-ID: <forwarded@example.com>`,
		`MIME-Version: 1.0`,
		`Content-Type: text/plain; charset=utf-8`,
		``,
		`Actual body starts here. Second sentence.`,
	}, "\r\n")
	raw := strings.Join([]string{
		`From: Sender <sender@example.com>`,
		`To: Receiver <receiver@example.com>`,
		`Subject: Preview test`,
		`MIME-Version: 1.0`,
		`Content-Type: text/plain; charset=utf-8`,
		``,
		body,
	}, "\r\n")
	got, err := parseMessageSummary(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse summary: %v", err)
	}
	if got.Subject != "Preview test" {
		t.Fatalf("subject = %q", got.Subject)
	}
	if got.Preview != "Actual body starts here. Second sentence." {
		t.Fatalf("preview = %q", got.Preview)
	}
	for _, token := range []string{"Forwarded status", "Message-ID", "alice@example.com"} {
		if strings.Contains(got.Preview, token) {
			t.Fatalf("preview kept stripped header token %q: %q", token, got.Preview)
		}
	}
}

func TestParseMessageSummaryStripsHTMLPreviewHeaderBlock(t *testing.T) {
	raw := strings.Join([]string{
		`From: Sender <sender@example.com>`,
		`To: Receiver <receiver@example.com>`,
		`Subject: HTML preview test`,
		`MIME-Version: 1.0`,
		`Content-Type: text/html; charset=utf-8`,
		``,
		`<p>From: Alice &lt;alice@example.com&gt;</p><p>To: Bob &lt;bob@example.net&gt;</p><p>Subject: Forwarded</p><p></p><p>HTML body starts here.</p>`,
	}, "\r\n")
	got, err := parseMessageSummary(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parse summary: %v", err)
	}
	if got.Preview != "HTML body starts here." {
		t.Fatalf("preview = %q", got.Preview)
	}
}

func TestSummarizePreviewPreservesUncertainText(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "normal body with later header-like lines",
			body: "Hello team,\n\nPlease see below.\nFrom: Alice\nTo: Bob\n\nThanks.",
			want: "Hello team, Please see below. From: Alice To: Bob Thanks.",
		},
		{
			name: "forwarded quote",
			body: "> From: Alice\n> To: Bob\n> Quoted body",
			want: "> From: Alice > To: Bob > Quoted body",
		},
		{
			name: "single line from with blank line",
			body: "From: Alice\n\nActual body",
			want: "From: Alice Actual body",
		},
		{
			name: "single line from only",
			body: "From: Alice",
			want: "From: Alice",
		},
		{
			name: "header block without separator",
			body: "From: Alice\nTo: Bob\nSubject: Hi\nActual body",
			want: "From: Alice To: Bob Subject: Hi Actual body",
		},
		{
			name: "header block without body",
			body: "From: Alice\nTo: Bob\nSubject: Hi\n\n   \n",
			want: "From: Alice To: Bob Subject: Hi",
		},
		{
			name: "unrecognized header field",
			body: "From: Alice\nNote: not a standard header\n\nBody",
			want: "From: Alice Note: not a standard header Body",
		},
		{
			name: "confident folded header block",
			body: "From: Alice\nTo: Bob,\n  Carol\nSubject: Hi\n\nActual body",
			want: "Actual body",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := summarizePreview(tc.body); got != tc.want {
				t.Fatalf("summarizePreview(%q) = %q, want %q", tc.body, got, tc.want)
			}
		})
	}
}

func TestSummarizePreviewStripsHeadersBeforeLimit(t *testing.T) {
	longBody := strings.Repeat("界", 120)
	got := summarizePreview("From: Alice\nTo: Bob\nSubject: Long\n\n" + longBody)
	want := strings.Repeat("界", 110) + "…"
	if got != want {
		t.Fatalf("preview runes = %d, want 111 including ellipsis; got %q", len([]rune(got)), got)
	}
	if len([]rune(got)) != 111 || !strings.HasSuffix(got, "…") || strings.Contains(got, "Alice") {
		t.Fatalf("unexpected limited preview: %q", got)
	}
	plain := summarizePreview(strings.Repeat("a", 120))
	if plain != strings.Repeat("a", 110)+"…" {
		t.Fatalf("plain limited preview = %q", plain)
	}
}
