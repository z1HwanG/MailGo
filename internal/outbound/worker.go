// Package outbound delivers queued mail to remote MX hosts or a configured relay.
package outbound

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"os"
	"time"

	"github.com/emersion/go-sasl"
	smtpclient "github.com/emersion/go-smtp"
	"github.com/example/mail-server/internal/config"
	"github.com/example/mail-server/internal/store"
)

// Worker polls the PostgreSQL outbound_queue and sends mail over a single worker loop.
type Worker struct {
	cfg config.Config
	db  *store.DB
}

// New creates a single-worker outbound loop (gentle on a 2-core host and remote MXs).
func New(cfg config.Config, db *store.DB) *Worker {
	return &Worker{cfg: cfg, db: db}
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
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
		err := w.deliver(ctx, it)
		if err == nil {
			_ = os.Remove(it.SpoolPath)
			_ = w.db.MarkResult(ctx, it.ID, it.Attempts+1, "", true, 0)
			continue
		}
		attempts := it.Attempts + 1
		backoff := 60 << min(attempts, 6)
		if attempts >= 10 {
			_ = w.db.MarkResult(ctx, it.ID, attempts, err.Error(), true, 0)
		} else {
			_ = w.db.MarkResult(ctx, it.ID, attempts, err.Error(), false, backoff)
		}
	}
}

func (w *Worker) deliver(ctx context.Context, it store.QueueItem) error {
	f, err := os.Open(it.SpoolPath)
	if err != nil {
		return err
	}
	defer f.Close()
	host := w.cfg.RelayHost
	port := w.cfg.RelayPort
	if host == "" {
		domain := domainOf(it.Recipients[0])
		mxRecords, err := net.LookupMX(domain)
		if err != nil || len(mxRecords) == 0 {
			return err
		}
		host = mxRecords[0].Host
		port = 25
	}
	addr := net.JoinHostPort(host, itoa(port))
	var c *smtpclient.Client
	if w.cfg.RelayHost != "" {
		c, err = smtpclient.DialStartTLS(addr, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
	} else {
		c, err = smtpclient.Dial(addr)
	}
	if err != nil {
		return err
	}
	defer c.Close()
	if err := c.Hello(w.cfg.Hostname); err != nil {
		return err
	}
	if w.cfg.RelayHost != "" {
		if w.cfg.RelayUsername != "" {
			if err := c.Auth(sasl.NewPlainClient("", w.cfg.RelayUsername, w.cfg.RelayPassword)); err != nil {
				return err
			}
		}
	}
	if err := c.Mail(it.Sender, nil); err != nil {
		return err
	}
	for _, rcpt := range it.Recipients {
		if err := c.Rcpt(rcpt, nil); err != nil {
			return err
		}
	}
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
