package smtpsrv

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/maildir"
)

func TestTemporarySMTPErrorUses451(t *testing.T) {
	err := temporarySMTPError("test", errors.New("database unavailable"))
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 451 {
		t.Fatalf("temporarySMTPError() = %#v, want SMTP 451", err)
	}
}

func TestWriteSpoolFileDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "q-message.eml")
	if err := writeSpoolFile(path, []byte("first")); err != nil {
		t.Fatalf("write first spool: %v", err)
	}
	if err := writeSpoolFile(path, []byte("second")); err == nil {
		t.Fatal("writeSpoolFile unexpectedly overwrote an existing spool")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read spool: %v", err)
	}
	if string(got) != "first" {
		t.Fatalf("spool content = %q, want first", got)
	}
}

func TestUniqueRecipientsNormalizesAndDeduplicates(t *testing.T) {
	got := uniqueRecipients([]string{
		" Alice@Example.com ", "alice@example.com", "BOB@example.net", "",
	})
	want := []string{"alice@example.com", "bob@example.net"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uniqueRecipients = %v, want %v", got, want)
	}
}

func TestDeliverSpoolFileStreamsIntoSentMailbox(t *testing.T) {
	spoolPath := filepath.Join(t.TempDir(), "message.eml")
	raw := []byte("From: alice@example.com\r\nTo: alice@example.com\r\nSubject: local\r\n\r\nlocal body\r\n")
	if err := os.WriteFile(spoolPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	mailStore := &maildir.Store{Root: t.TempDir()}
	rel, size, err := deliverSpoolFile(mailStore, "alice@example.com", "Sent", spoolPath)
	if err != nil {
		t.Fatalf("deliverSpoolFile: %v", err)
	}
	if size != int64(len(raw)) {
		t.Fatalf("size = %d, want %d", size, len(raw))
	}
	rc, err := mailStore.Open("alice@example.com", rel)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("Sent copy = %q, err=%v", got, err)
	}
}
