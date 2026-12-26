package webapi

import (
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/store"
)

func TestParseRestoredMessagePath(t *testing.T) {
	cases := []struct {
		path       string
		wantOK     bool
		wantEmail  string
		wantRel    string
		wantFolder string
	}{
		{
			path: "alice@example.com/new/msg.eml", wantOK: true,
			wantEmail: "alice@example.com", wantRel: "new/msg.eml", wantFolder: "INBOX",
		},
		{
			path: "alice@example.com/cur/msg.eml", wantOK: true,
			wantEmail: "alice@example.com", wantRel: "cur/msg.eml", wantFolder: "INBOX",
		},
		{
			path: "alice@example.com/INBOX/cur/msg.eml", wantOK: true,
			wantEmail: "alice@example.com", wantRel: "INBOX/cur/msg.eml", wantFolder: "INBOX",
		},
		{
			path: "alice@example.com/.Sent/new/msg.eml", wantOK: true,
			wantEmail: "alice@example.com", wantRel: ".Sent/new/msg.eml", wantFolder: "Sent",
		},
		{path: "alice@example.com/tmp/partial.eml", wantOK: false},
		{path: "alice@example.com/INBOX/tmp/partial.eml", wantOK: false},
		{path: "alice@example.com/INBOX/cur/nested/msg.eml", wantOK: false},
		{path: "alice/INBOX/cur/msg.eml", wantOK: false},
		{path: "alice@example.com/./cur/msg.eml", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			got, ok := parseRestoredMessagePath(tc.path)
			if ok != tc.wantOK {
				t.Fatalf("parseRestoredMessagePath(%q) ok = %v, want %v", tc.path, ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if got.email != tc.wantEmail || got.relPath != tc.wantRel || got.folder != tc.wantFolder {
				t.Fatalf("parseRestoredMessagePath(%q) = %+v", tc.path, got)
			}
		})
	}
}

func TestNeedsRestoreIndexRefreshInvalidatesRestoredSummaries(t *testing.T) {
	cachedAt := time.Now()
	base := store.MessageMeta{
		Folder:    "INBOX",
		RelPath:   "cur/msg.eml",
		Sender:    "Alice <alice@example.com>",
		Subject:   "hello",
		Flags:     []string{`\Seen`},
		SizeBytes: 128,
	}
	flags := []string{`\Seen`}
	if needsRestoreIndexRefresh(base, "INBOX", 128, base.Sender, base.Subject, flags) {
		t.Fatal("identical metadata with an empty summary cache should stay unchanged")
	}

	cases := []struct {
		name   string
		mutate func(*store.MessageMeta)
		folder string
		size   int64
		flags  []string
	}{
		{name: "cached summary timestamp", mutate: func(m *store.MessageMeta) { m.SummaryCachedAt = &cachedAt }},
		{name: "cached summary text", mutate: func(m *store.MessageMeta) { m.Summary = "preview" }},
		{name: "cached attachment marker", mutate: func(m *store.MessageMeta) { m.HasAttachment = true }},
		{name: "folder changed", folder: "Sent"},
		{name: "size changed", size: 129},
		{name: "flags changed", flags: []string{`\Seen`, `\Flagged`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			existing := base
			if tc.mutate != nil {
				tc.mutate(&existing)
			}
			folder := tc.folder
			if folder == "" {
				folder = base.Folder
			}
			size := tc.size
			if size == 0 {
				size = base.SizeBytes
			}
			wantFlags := tc.flags
			if wantFlags == nil {
				wantFlags = flags
			}
			if !needsRestoreIndexRefresh(existing, folder, size, base.Sender, base.Subject, wantFlags) {
				t.Fatal("restored message should refresh the index row")
			}
		})
	}
}
