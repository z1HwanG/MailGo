package maildir

import (
	"io"
	"runtime"
	"strings"
	"testing"
)

func TestDeliverAndFlags(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	rel, size, err := s.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nbody"))
	if err != nil || size == 0 {
		t.Fatalf("deliver failed: %v size=%d", err, size)
	}
	rc, err := s.Open("alice@example.com", rel)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !strings.Contains(string(data), "body") {
		t.Fatalf("unexpected content %q", data)
	}
	rel2, err := s.SetSeen("alice@example.com", rel, true)
	wantSuffix := ":2,S"
	if runtime.GOOS == "windows" {
		wantSuffix = ";2,S"
	}
	if err != nil || !strings.HasSuffix(rel2, wantSuffix) {
		t.Fatalf("flag rename failed: %q %v", rel2, err)
	}
	if _, err := s.Open("alice@example.com", "../../escape"); err == nil {
		t.Fatal("path traversal must be rejected")
	}
}
