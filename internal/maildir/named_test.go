package maildir

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDeliverNamedIdempotentAndConcurrent(t *testing.T) {
	root := t.TempDir()
	store := &Store{Root: root}
	const name = "mailgo-dsn-0123456789abcdef0123456789abcdef.mailgo"
	const first = "Subject: first\r\nMessage-ID: <bounce-test@mail.test>\r\n\r\nfirst body\r\n"
	rel1, size1, existed, err := store.DeliverNamed("alice@example.com", "INBOX", name, strings.NewReader(first))
	if err != nil || existed || size1 != int64(len(first)) {
		t.Fatalf("first DeliverNamed = rel %q size %d existed %v err %v", rel1, size1, existed, err)
	}
	rel2, size2, existed, err := store.DeliverNamed("alice@example.com", "INBOX", name, strings.NewReader("different"))
	if err != nil || !existed || rel2 != rel1 || size2 != size1 {
		t.Fatalf("existing DeliverNamed = rel %q size %d existed %v err %v", rel2, size2, existed, err)
	}
	rc, err := store.Open("alice@example.com", rel1)
	if err != nil {
		t.Fatal(err)
	}
	data, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil || string(data) != first {
		t.Fatalf("existing file was overwritten: %q err=%v", data, readErr)
	}

	const n = 8
	type result struct {
		rel  string
		size int64
	}
	results := make(chan result, n)
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			content := strings.Repeat("x", i+10) + first
			r, sz, _, derr := store.DeliverNamed("bob@example.com", "INBOX", name, strings.NewReader(content))
			if derr != nil {
				errs <- derr
				return
			}
			results <- result{rel: r, size: sz}
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent DeliverNamed error: %v", err)
	}
	rels := map[string]bool{}
	var finalSize int64
	for r := range results {
		rels[r.rel] = true
		if finalSize == 0 {
			finalSize = r.size
		} else if r.size != finalSize {
			t.Fatalf("concurrent DeliverNamed sizes disagree: %d vs %d", r.size, finalSize)
		}
	}
	if len(rels) != 1 {
		t.Fatalf("concurrent DeliverNamed returned paths = %v, want one", rels)
	}
	newFiles, err := os.ReadDir(filepath.Join(root, "bob@example.com", "new"))
	if err != nil || len(newFiles) != 1 {
		t.Fatalf("bob new files = %d err=%v, want 1", len(newFiles), err)
	}
	tmpFiles, err := os.ReadDir(filepath.Join(root, "bob@example.com", "tmp"))
	if err != nil || len(tmpFiles) != 0 {
		t.Fatalf("bob tmp files left = %d err=%v", len(tmpFiles), err)
	}
	rc, err = store.Open("bob@example.com", rels0(rels))
	if err != nil {
		t.Fatal(err)
	}
	finalData, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if int64(len(finalData)) != finalSize {
		t.Fatalf("final file length = %d, reported size %d", len(finalData), finalSize)
	}
	matched := false
	for i := 0; i < n; i++ {
		if string(finalData) == strings.Repeat("x", i+10)+first {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("final file is partial or corrupted: %q", finalData)
	}
}

func rels0(rels map[string]bool) string {
	for r := range rels {
		return r
	}
	return ""
}

func TestDeliverNamedWithoutHardLinksLeavesNoPartialFile(t *testing.T) {
	root := t.TempDir()
	store := &Store{Root: root}
	orig := linkFile
	linkFile = func(oldname, newname string) error {
		return errors.New("operation not supported")
	}
	t.Cleanup(func() { linkFile = orig })

	const name = "mailgo-dsn-fedcba9876543210fedcba9876543210.mailgo"
	_, _, _, err := store.DeliverNamed("alice@example.com", "INBOX", name, strings.NewReader("Subject: complete\r\n\r\nbody\r\n"))
	if !errors.Is(err, ErrAtomicPublishUnsupported) {
		t.Fatalf("DeliverNamed without hard links error = %v, want ErrAtomicPublishUnsupported", err)
	}
	newDir := filepath.Join(root, "alice@example.com", "new")
	if entries, readErr := os.ReadDir(newDir); readErr != nil || len(entries) != 0 {
		t.Fatalf("new/ entries after unsupported publish = %d err=%v, want 0", len(entries), readErr)
	}
	tmpDir := filepath.Join(root, "alice@example.com", "tmp")
	if entries, readErr := os.ReadDir(tmpDir); readErr != nil || len(entries) != 0 {
		t.Fatalf("tmp/ entries after unsupported publish = %d err=%v, want 0", len(entries), readErr)
	}

	// Retrying after the filesystem becomes usable must publish the complete file once.
	linkFile = orig
	rel, size, existed, err := store.DeliverNamed("alice@example.com", "INBOX", name, strings.NewReader("Subject: complete\r\n\r\nbody\r\n"))
	if err != nil || existed || rel != "new/"+name || size == 0 {
		t.Fatalf("retry DeliverNamed = rel %q size %d existed %v err %v", rel, size, existed, err)
	}
	if entries, readErr := os.ReadDir(newDir); readErr != nil || len(entries) != 1 {
		t.Fatalf("new/ entries after retry = %d err=%v, want 1", len(entries), readErr)
	}
}
