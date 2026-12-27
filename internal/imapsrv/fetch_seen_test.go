package imapsrv

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestFetchNonPeekMarksSeenAfterMessageOpen(t *testing.T) {
	const email = "alice@example.com"
	root := t.TempDir()
	relPath := "INBOX/cur/unseen.eml"
	raw := []byte("Subject: unseen\r\nFrom: sender@example.com\r\n\r\nbody line\r\n")
	writeRawMessage(t, root, relPath, raw)

	files := &maildir.Store{Root: root}
	metadata := &imapTestMetadata{
		rows: map[int64]store.MessageMeta{
			1: {ID: 1, OwnerEmail: email, Folder: "INBOX", RelPath: relPath, Flags: []string{}, SizeBytes: int64(len(raw))},
		},
		nextID: 100,
	}
	s := &session{
		s: &Server{
			mail:     files,
			messages: mailstore.New(metadata, files),
		},
		email:    email,
		selected: "INBOX",
	}
	h := startPipeFetchHarnessWithSession(t, s, metadata.rows[1], false)

	resp := h.fetch("a1 FETCH 1 BODY[]\r\n")
	digest := sha256.Sum256(raw)
	wantLiteral := fmt.Sprintf("[LITERAL n=%d sha256=%s]", len(raw), hex.EncodeToString(digest[:]))
	if !bytes.Contains(resp, []byte(wantLiteral)) {
		t.Fatalf("non-PEEK fetch did not return the complete message: %q", resp)
	}
	if !bytes.Contains(resp, []byte("a1 OK")) {
		t.Fatalf("non-PEEK fetch failed: %q", resp)
	}

	entries, err := os.ReadDir(filepath.Join(root, email, "INBOX", "cur"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), "2,S") {
		t.Fatalf("expected renamed seen message, got %v", entries)
	}
	row := metadata.rows[1]
	if metadata.updateCalls != 1 || !containsFlag(row.Flags, imap.FlagSeen) {
		t.Fatalf("expected persisted seen flag, got %v after %d updates", row.Flags, metadata.updateCalls)
	}
	if filepath.Base(filepath.FromSlash(row.RelPath)) != entries[0].Name() {
		t.Fatalf("expected metadata path to follow renamed file, got %q", row.RelPath)
	}
}
