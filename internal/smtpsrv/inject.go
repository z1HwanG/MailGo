package smtpsrv

import (
	"context"
	"os"
	"strings"

	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
)

// InjectorStore is the persistence surface used by Webmail submission.
type InjectorStore interface {
	Enqueue(ctx context.Context, sender string, recipients []string, spoolPath string) error
	EnqueueWithQuota(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64) error
	EnqueueWithQuotaWithSentCopy(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64) error
	EnqueueWithQuotaWithSentCopyAndSendLimit(ctx context.Context, sender string, recipients []string, spoolPath string, messageBytes int64, sendLimit int) error
	InsertMessageAt(ctx context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error)
}

// Injector lets non-SMTP entry points (such as the Webmail UI) submit mail into the same pipeline.
type Injector struct {
	Mail     *maildir.Store
	DB       InjectorStore
	SpoolDir string
	DKIM     *dkim.Manager
	Notify   func()
	Notifier *notify.Notifier
}

// SubmitFromWeb queues all recipients atomically and saves a Sent copy.
func (in *Injector) SubmitFromWeb(ctx context.Context, sender string, recipients []string, raw []byte) error {
	return in.deliverFromWeb(ctx, sender, recipients, "Sent", true, true, raw, false, 0)
}

// DeliverFromWeb enqueues all recipients in a single spool job so local and remote delivery
// cannot diverge on enqueue failure, enforces local-recipient quota, and optionally saves a sender copy.
func (in *Injector) DeliverFromWeb(ctx context.Context, sender string, recipients []string, sentFolder string, seen bool, saveSent bool, raw []byte) error {
	return in.deliverFromWeb(ctx, sender, recipients, sentFolder, seen, saveSent, raw, true, 0)
}

// DeliverFromWebWithSendLimit is DeliverFromWeb plus the per-account hourly send limit,
// enforced in the same database transaction as the quota check and queue insert.
func (in *Injector) DeliverFromWebWithSendLimit(ctx context.Context, sender string, recipients []string, sentFolder string, seen bool, saveSent bool, raw []byte, sendLimit int) error {
	return in.deliverFromWeb(ctx, sender, recipients, sentFolder, seen, saveSent, raw, true, sendLimit)
}

func (in *Injector) deliverFromWeb(ctx context.Context, sender string, recipients []string, sentFolder string, seen bool, saveSent bool, raw []byte, enforceQuota bool, sendLimit int) error {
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
		var enqueueErr error
		if enforceQuota {
			enqueueErr = in.DB.EnqueueWithQuotaWithSentCopyAndSendLimit(ctx, sender, queueList, f.Name(), int64(len(raw)), sendLimit)
		} else {
			enqueueErr = in.DB.Enqueue(ctx, sender, queueList, f.Name())
		}
		if enqueueErr != nil {
			_ = os.Remove(f.Name())
			return enqueueErr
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
