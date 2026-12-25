package smtpsrv

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/example/mail-server/internal/dkim"
	"github.com/example/mail-server/internal/maildir"
	"github.com/example/mail-server/internal/store"
)

// Injector lets non-SMTP entry points (such as the Webmail UI) submit mail into the same pipeline.
type Injector struct {
	Mail     *maildir.Store
	DB       *store.DB
	SpoolDir string
	DKIM     *dkim.Signer
}

// SubmitFromWeb delivers local recipients directly, queues remote recipients, and saves a Sent copy.
func (in *Injector) SubmitFromWeb(ctx context.Context, sender string, recipients []string, raw []byte) error {
	_ = os.MkdirAll(in.SpoolDir, 0o700)
	var outbound []string
	for _, rcpt := range recipients {
		if in.DB.IsLocalUser(ctx, rcpt) {
			rel, size, err := in.Mail.Deliver(rcpt, "INBOX", strings.NewReader(string(raw)))
			if err != nil {
				return err
			}
			if err := in.DB.RecordMessage(ctx, rcpt, rel, sender, []string{rcpt}, size); err != nil {
				return err
			}
		} else {
			outbound = append(outbound, rcpt)
		}
	}
	// Always save to sender's Sent folder with \Seen.
	rel, size, err := in.Mail.Deliver(sender, "Sent", strings.NewReader(string(raw)))
	if err == nil {
		_, _ = in.DB.InsertMessageAt(ctx, sender, "Sent", rel, []string{`\Seen`}, size)
	}
	if len(outbound) > 0 {
		if in.DKIM != nil {
			if signed, serr := in.DKIM.Sign(raw, domainOf(sender)); serr == nil {
				raw = signed
			}
		}
		f, err := os.CreateTemp(in.SpoolDir, "q-web-*.eml")
		if err != nil {
			return err
		}
		if _, err := f.Write(raw); err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			return err
		}
		_ = f.Close()
		if err := in.DB.Enqueue(ctx, sender, outbound, f.Name()); err != nil {
			_ = os.Remove(f.Name())
			return err
		}
	}
	_ = fmt.Sprintf
	_ = filepath.Base
	return nil
}
