// Package outbound delivers queued mail to remote MX hosts or a configured relay.
package outbound

import (
	"context"
	"crypto/tls"
	"errors"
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
	"github.com/z1HwanG/MailGo/internal/store"
)

// Worker polls the PostgreSQL outbound_queue and sends mail over a single worker loop.
type Worker struct {
	cfg  config.Config
	db   *store.DB
	wake chan struct{}
}

// New creates a single-worker outbound loop (gentle on a 2-core host and remote MXs).
func New(cfg config.Config, db *store.DB) *Worker {
	return &Worker{cfg: cfg, db: db, wake: make(chan struct{}, 1)}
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
		err := w.deliver(itemCtx, it)
		cancel()
		if err == nil {
			_ = os.Remove(it.SpoolPath)
			if merr := w.db.MarkResult(ctx, it.ID, it.Attempts+1, "", true, 0); merr != nil {
				log.Printf("queue mark delivered failed for #%d: %v", it.ID, merr)
			}
			continue
		}
		attempts := it.Attempts + 1
		backoff := retryDelay(attempts)
		if attempts >= 10 {
			if merr := w.db.MarkResult(ctx, it.ID, attempts, err.Error(), true, 0); merr != nil {
				log.Printf("queue mark failed for #%d: %v", it.ID, merr)
			}
		} else {
			if merr := w.db.MarkResult(ctx, it.ID, attempts, err.Error(), false, backoff); merr != nil {
				log.Printf("queue reschedule failed for #%d: %v", it.ID, merr)
			}
		}
	}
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

func (w *Worker) deliver(ctx context.Context, it store.QueueItem) error {
	recipients := make([]string, 0, len(it.Recipients))
	for _, rcpt := range it.Recipients {
		addr, err := normalizeAddress(rcpt)
		if err != nil {
			return err
		}
		recipients = append(recipients, addr)
	}
	if w.cfg.RelayHost != "" {
		return w.deliverBatch(ctx, it, recipients, w.cfg.RelayHost, w.cfg.RelayPort, true)
	}
	// Group recipients by domain so each domain's MX records are resolved once.
	byDomain := map[string][]string{}
	for _, addr := range recipients {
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
		delivered := false
		for _, mx := range mxRecords {
			host := mx.Host
			err = w.deliverBatch(ctx, it, rcpts, host, 25, false)
			if err == nil {
				delivered = true
				break
			}
			domainErrs = append(domainErrs, err)
		}
		if !delivered && len(domainErrs) > 0 {
			errs = append(errs, domainErrs[len(domainErrs)-1])
		}
	}
	return errors.Join(errs...)
}

func (w *Worker) deliverBatch(ctx context.Context, it store.QueueItem, recipients []string, host string, port int, relay bool) error {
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
	for _, rcpt := range recipients {
		if err := c.Rcpt(rcpt, nil); err != nil {
			return err
		}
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
