package outbound

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/maildir"
)

func TestNormalizeAddress(t *testing.T) {
	cases := map[string]string{
		"Alice <Alice@Example.com>":         "alice@example.com",
		`"ryan wong" <z1hwang@foxmail.com>`: "z1hwang@foxmail.com",
		"<mail@z1.cn.eu.org>":               "mail@z1.cn.eu.org",
		" bob@example.net ":                 "bob@example.net",
	}
	for in, want := range cases {
		got, err := normalizeAddress(in)
		if err != nil || got != want {
			t.Errorf("normalizeAddress(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "not-an-address", "a b@example.com"} {
		if _, err := normalizeAddress(bad); err == nil {
			t.Errorf("normalizeAddress(%q) should fail", bad)
		}
	}
}

func TestRemainingRecipientsSkipsDeliveredAndPermFailed(t *testing.T) {
	all := []string{"a@example.com", "b@example.com", "c@example.com", "a@example.com"}
	delivered := map[string]bool{"a@example.com": true}
	perm := map[string]string{"b@example.com": "550 mailbox unavailable"}
	got := remainingRecipients(all, delivered, perm)
	want := []string{"c@example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remainingRecipients = %v, want %v", got, want)
	}
}

func TestDeliverLocalWritesMaildir(t *testing.T) {
	ms := &maildir.Store{Root: t.TempDir()}
	raw := []byte("From: bob@remote.test\r\nTo: alice@example.com\r\nSubject: local\r\n\r\nhello local\r\n")
	rel, size, err := ms.Deliver("alice@example.com", "INBOX", strings.NewReader(string(raw)))
	if err != nil || size == 0 {
		t.Fatalf("Deliver: rel=%s size=%d err=%v", rel, size, err)
	}
	rc, err := ms.Open("alice@example.com", rel)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	if !strings.Contains(string(data), "hello local") {
		t.Fatalf("unexpected content %q", data)
	}
}
