package smtpsrv

import (
	"context"
	"os"
	"strings"

	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Injector lets non-SMTP entry points (such as the Webmail UI) submit mail into the same pipeline.
type Injector struct {
	Mail     *maildir.Store
	DB       *store.DB
	SpoolDir string
	DKIM     *dkim.Manager
	Notify   func()
	Notifier *notify.Notifier
}

// SubmitFromWeb queues all recipients atomically and saves a Sent copy.
func (in *Injector) SubmitFromWeb(ctx context.Context, sender string, recipients []string, raw []byte) error {
	return in.DeliverFromWeb(ctx, sender, recipients, "Sent", true, true, raw)
}

// DeliverFromWeb enqueues all recipients in a single spool job so local and remote delivery
// cannot diverge on enqueue failure, and optionally saves a sender copy.
func (in *Injector) DeliverFromWeb(ctx context.Context, sender string, recipients []string, sentFolder string, seen bool, saveSent bool, raw []byte) error {
	_ = os.MkdirAll(in.SpoolDir, 0o700)
	var queueList []string
	seenLocal := map[string]bool{}
	for _, rcpt := range recipients {
		rcpt = strings.ToLower(strings.TrimSpace(rcpt))
		if rcpt == "" || seenLocal[rcpt] {
			continue
		}
		seenLocal[rcpt] = true
		queueList = append(queueList, rcpt)
	}
	if len(queueList) > 0 {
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
		if err := in.DB.Enqueue(ctx, sender, queueList, f.Name()); err != nil {
			_ = os.Remove(f.Name())
			return err
		}
		if in.Notify != nil {
			in.Notify()
		}
	}
	if saveSent && sentFolder != "" {
		rel, size, err := in.Mail.Deliver(sender, sentFolder, strings.NewReader(string(raw)))
		if err != nil {
			return err
		}
		var flags []string
		if seen {
			flags = append(flags, `\Seen`)
		}
		if _, err := in.DB.InsertMessageAt(ctx, sender, sentFolder, rel, flags, size); err != nil {
			_ = in.Mail.Remove(sender, rel)
			return err
		}
	}
	return nil
}
