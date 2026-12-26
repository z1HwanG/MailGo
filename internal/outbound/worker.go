// Package outbound delivers queued mail to remote MX hosts or a configured relay.
package outbound

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	netmail "net/mail"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	smtpclient "github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Worker polls the PostgreSQL outbound_queue and sends mail over a single worker loop.
type Worker struct {
	cfg      config.Config
	db       *store.DB
	mail     *maildir.Store
	notifier *notify.Notifier
	wake     chan struct{}
}

// New creates a single-worker outbound loop (gentle on a 2-core host and remote MXs).
func New(cfg config.Config, db *store.DB) *Worker {
	return &Worker{cfg: cfg, db: db, wake: make(chan struct{}, 1)}
}

// EnableLocalDelivery lets the queue deliver local recipients directly so mixed
// local+remote web submissions are atomic at enqueue time and never half-delivered.
func (w *Worker) EnableLocalDelivery(mailStore *maildir.Store, notifier *notify.Notifier) {
	w.mail = mailStore
	w.notifier = notifier
}

// Notify wakes the worker so newly queued mail is attempted promptly.
func (w *Worker) Notify() {
	if w.wake == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	w.tick(ctx)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
			w.tick(ctx)
		case <-ticker.C:
			w.tick(ctx)
		}
	}
}

func (w *Worker) tick(ctx context.Context) {
	items, err := w.db.ClaimPending(ctx, 5)
	if err != nil {
		log.Printf("queue claim failed: %v", err)
		return
	}
	for _, it := range items {
		itemCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		remaining, permFailed, err := w.deliver(itemCtx, it)
		cancel()
		if len(remaining) == 0 {
			_ = os.Remove(it.SpoolPath)
			note := combineErrText(err, permFailed)
			if merr := w.db.MarkResult(ctx, it.ID, it.Attempts+1, note, true, 0); merr != nil {
				log.Printf("queue mark delivered failed for #%d: %v", it.ID, merr)
			}
			continue
		}
		attempts := it.Attempts + 1
		errMsg := combineErrText(err, permFailed)
		if attempts >= 10 {
			if merr := w.db.UpdateQueueRecipients(ctx, it.ID, remaining); merr != nil {
				log.Printf("queue update recipients failed for #%d: %v", it.ID, merr)
			}
			if merr := w.db.MarkResult(ctx, it.ID, attempts, errMsg, true, 0); merr != nil {
				log.Printf("queue mark failed for #%d: %v", it.ID, merr)
			}
		} else {
			if merr := w.db.UpdateQueueRecipients(ctx, it.ID, remaining); merr != nil {
				log.Printf("queue update recipients failed for #%d: %v", it.ID, merr)
			}
			if merr := w.db.MarkResult(ctx, it.ID, attempts, errMsg, false, retryDelay(attempts)); merr != nil {
				log.Printf("queue reschedule failed for #%d: %v", it.ID, merr)
			}
		}
	}
}

func combineErrText(err error, permFailed map[string]string) string {
	var parts []string
	if err != nil {
		parts = append(parts, err.Error())
	}
	for rcpt, reason := range permFailed {
		parts = append(parts, rcpt+": "+reason)
	}
	sort.Strings(parts)
	return strings.Join(parts, "; ")
}

func retryDelay(attempts int) int {
	switch {
	case attempts <= 1:
		return 60
	case attempts == 2:
		return 5 * 60
	case attempts == 3:
		return 15 * 60
	case attempts == 4:
		return 30 * 60
	default:
		return 60 * 60
	}
}

// deliver returns the recipients that still need retry plus permanently rejected recipients.
// Already-delivered recipients are never returned, preventing duplicate mail on retries.
func (w *Worker) deliver(ctx context.Context, it store.QueueItem) (remaining []string, permFailed map[string]string, err error) {
	permFailed = map[string]string{}
	normalized := make([]string, 0, len(it.Recipients))
	for _, rcpt := range it.Recipients {
		addr, nerr := normalizeAddress(rcpt)
		if nerr != nil {
			permFailed[rcpt] = nerr.Error()
			continue
		}
		normalized = append(normalized, addr)
	}
	delivered := map[string]bool{}
	if w.mail != nil {
		rawData, rerr := os.ReadFile(it.SpoolPath)
		if rerr != nil {
			// Keep all unprocessed recipients pending; never treat a read error as delivered.
			return remainingRecipients(normalized, delivered, permFailed), permFailed, rerr
		}
		var remoteList []string
		var localErrs []error
		for _, addr := range normalized {
			if permFailed[addr] != "" || delivered[addr] {
				continue
			}
			if w.db.IsLocalUser(ctx, addr) {
				if lerr := w.deliverLocal(ctx, it, addr, rawData); lerr != nil {
					// Transient local delivery failure: keep pending for retry.
					localErrs = append(localErrs, fmt.Errorf("%s: %w", addr, lerr))
					continue
				}
				delivered[addr] = true
			} else {
				remoteList = append(remoteList, addr)
			}
		}
		normalized = remoteList
		if len(normalized) == 0 {
			return nil, permFailed, errors.Join(localErrs...)
		}
		if len(localErrs) > 0 {
			// Keep local errors in err result so last_error reflects them even if remote delivery succeeds.
			defer func() {
				err = errors.Join(err, errors.Join(localErrs...))
			}()
		}
	}
	if w.cfg.RelayHost != "" {
		batchErr := w.deliverBatch(ctx, it, normalized, w.cfg.RelayHost, w.cfg.RelayPort, true, delivered, permFailed)
		return remainingRecipients(normalized, delivered, permFailed), permFailed, batchErr
	}
	byDomain := map[string][]string{}
	for _, addr := range normalized {
		d := domainOf(addr)
		byDomain[d] = append(byDomain[d], addr)
	}
	var errs []error
	for domain, rcpts := range byDomain {
		mxRecords, err := net.DefaultResolver.LookupMX(ctx, domain)
		if err != nil || len(mxRecords) == 0 {
			if err == nil {
				err = errors.New("no MX records found for " + domain)
			}
			errs = append(errs, err)
			continue
		}
		sort.SliceStable(mxRecords, func(i, j int) bool { return mxRecords[i].Pref < mxRecords[j].Pref })
		var domainErrs []error
		domainOK := false
		for _, mx := range mxRecords {
			host := mx.Host
			pending := remainingRecipients(rcpts, delivered, permFailed)
			if len(pending) == 0 {
				domainOK = true
				break
			}
			batchErr := w.deliverBatch(ctx, it, pending, host, 25, false, delivered, permFailed)
			if len(remainingRecipients(pending, delivered, permFailed)) == 0 {
				domainOK = true
				break
			}
			if batchErr != nil {
				domainErrs = append(domainErrs, batchErr)
			}
		}
		if !domainOK && len(domainErrs) > 0 {
			errs = append(errs, domainErrs[len(domainErrs)-1])
		}
	}
	return remainingRecipients(normalized, delivered, permFailed), permFailed, errors.Join(errs...)
}

func (w *Worker) deliverLocal(ctx context.Context, it store.QueueItem, rcpt string, raw []byte) error {
	if _, err := w.db.EnsureMailbox(ctx, rcpt, "INBOX"); err != nil {
		return err
	}
	rel, size, err := w.mail.Deliver(rcpt, "INBOX", strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	if err := w.db.RecordMessage(ctx, rcpt, rel, it.Sender, []string{rcpt}, size); err != nil {
		_ = w.mail.Remove(rcpt, rel)
		return err
	}
	if w.notifier != nil {
		w.notifier.NotifyNewMail(rcpt, raw)
	}
	return nil
}

func remainingRecipients(all []string, delivered map[string]bool, permFailed map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range all {
		if !delivered[a] && permFailed[a] == "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

func (w *Worker) deliverBatch(ctx context.Context, it store.QueueItem, recipients []string, host string, port int, relay bool, delivered map[string]bool, permFailed map[string]string) error {
	dialer := &net.Dialer{Timeout: 20 * time.Second}
	addr := net.JoinHostPort(host, itoa(port))
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var c *smtpclient.Client
	if relay {
		c, err = smtpclient.NewClientStartTLS(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		c = smtpclient.NewClient(conn)
	}
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if err := c.Hello(w.cfg.Hostname); err != nil {
		return err
	}
	if relay && w.cfg.RelayUsername != "" {
		if err := c.Auth(sasl.NewPlainClient("", w.cfg.RelayUsername, w.cfg.RelayPassword)); err != nil {
			return err
		}
	}
	if err := c.Mail(it.Sender, nil); err != nil {
		return err
	}
	var accepted []string
	var rejected map[string]string
	rejected = map[string]string{}
	for _, rcpt := range recipients {
		if rcptErr := c.Rcpt(rcpt, nil); rcptErr != nil {
			var se *smtpclient.SMTPError
			if errors.As(rcptErr, &se) && se.Code >= 500 && se.Code < 600 {
				rejected[rcpt] = rcptErr.Error()
				permFailed[rcpt] = rcptErr.Error()
				continue
			}
			// Temporary 4xx or network failure for this RCPT: keep it pending and try next MX.
			_ = c.Close()
			return rcptErr
		}
		accepted = append(accepted, rcpt)
	}
	if len(accepted) == 0 {
		if len(rejected) > 0 {
			return nil
		}
		return errors.New("no recipients")
	}
	f, err := os.Open(it.SpoolPath)
	if err != nil {
		return err
	}
	defer f.Close()
	wc, err := c.Data()
	if err != nil {
		return err
	}
	_, err = io.Copy(wc, f)
	if closeErr := wc.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		for _, a := range accepted {
			delivered[a] = true
		}
	}
	_ = c.Quit()
	return err
}

func domainOf(addr string) string {
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == '@' {
			return addr[i+1:]
		}
	}
	return addr
}

func normalizeAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if addr, err := netmail.ParseAddress(raw); err == nil {
		raw = addr.Address
	}
	raw = strings.ToLower(raw)
	if !strings.Contains(raw, "@") || strings.ContainsAny(raw, " \t\r\n<>") {
		return "", errors.New("收件人地址无效: " + raw)
	}
	return raw, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := [12]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
