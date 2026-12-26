package smtpsrv

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/emersion/go-smtp"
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
