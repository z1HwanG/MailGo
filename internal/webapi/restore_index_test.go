package webapi

import "testing"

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
