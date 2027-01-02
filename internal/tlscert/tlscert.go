// Package tlscert serves a TLS certificate pair that reloads when the files on disk change.
package tlscert

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// ReloadInterval is the minimum delay between certificate file checks.
const ReloadInterval = 10 * time.Second

// Reloader serves the current certificate and refreshes it from disk when the files change.
type Reloader struct {
	certPath, keyPath string
	interval          time.Duration
	now               func() time.Time

	mu        sync.Mutex
	lastCheck time.Time
	certInfo  os.FileInfo
	keyInfo   os.FileInfo
	lastErr   string

	current atomic.Pointer[tls.Certificate]
}

// New loads the certificate pair from disk and checks for updates at most once per ReloadInterval.
// An unusable initial pair fails startup; after that, an unreadable or invalid replacement keeps
// the last good certificate and is retried on later checks.
func New(certPath, keyPath string) (*Reloader, error) {
	return NewWithInterval(certPath, keyPath, ReloadInterval)
}

// NewWithInterval is New with a custom file-check interval; an interval <= 0 checks every call.
func NewWithInterval(certPath, keyPath string, interval time.Duration) (*Reloader, error) {
	r := &Reloader{certPath: certPath, keyPath: keyPath, interval: interval, now: time.Now}
	// Stat before loading: if the files are replaced in between, the recorded metadata stays
	// older than the loaded pair and the next check reloads and refreshes it.
	r.certInfo, _ = os.Stat(certPath)
	r.keyInfo, _ = os.Stat(keyPath)
	cert, err := loadPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	r.current.Store(cert)
	return r, nil
}

func loadPair(certPath, keyPath string) (*tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, err
	}
	if cert.Leaf == nil {
		if len(cert.Certificate) == 0 {
			return nil, fmt.Errorf("missing leaf certificate")
		}
		if cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0]); err != nil {
			return nil, err
		}
	}
	return &cert, nil
}

// TLSConfig returns the server configuration shared by the SMTP and IMAP listeners.
func (r *Reloader) TLSConfig() *tls.Config {
	return &tls.Config{GetCertificate: r.GetCertificate, MinVersion: tls.VersionTLS12}
}

// GetCertificate returns the current certificate for every handshake, including clients without SNI.
func (r *Reloader) GetCertificate(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.refresh()
	return r.current.Load(), nil
}

// NotAfter returns the expiry of the certificate currently served.
func (r *Reloader) NotAfter() time.Time {
	r.refresh()
	return r.current.Load().Leaf.NotAfter
}

func (r *Reloader) refresh() {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if !r.lastCheck.IsZero() && now.Sub(r.lastCheck) < r.interval {
		return
	}
	r.lastCheck = now
	certInfo, err := os.Stat(r.certPath)
	if err != nil {
		r.fail(err)
		return
	}
	keyInfo, err := os.Stat(r.keyPath)
	if err != nil {
		r.fail(err)
		return
	}
	if r.lastErr == "" && !changed(r.certInfo, certInfo) && !changed(r.keyInfo, keyInfo) {
		r.certInfo, r.keyInfo = certInfo, keyInfo
		return
	}
	cert, err := loadPair(r.certPath, r.keyPath)
	if err != nil {
		r.fail(err)
		return
	}
	r.current.Store(cert)
	r.certInfo, r.keyInfo = certInfo, keyInfo
	notAfter := cert.Leaf.NotAfter.UTC().Format(time.RFC3339)
	if r.lastErr != "" {
		log.Printf("security: tls certificate reload succeeded after failure (not_after=%s)", notAfter)
	} else {
		log.Printf("tls certificate reloaded (not_after=%s)", notAfter)
	}
	r.lastErr = ""
}

func (r *Reloader) fail(err error) {
	if msg := err.Error(); msg != r.lastErr {
		r.lastErr = msg
		log.Printf("security: tls certificate reload failed, keeping previous certificate: %v", err)
	}
}

func changed(prev, cur os.FileInfo) bool {
	return prev == nil || !os.SameFile(prev, cur) || !prev.ModTime().Equal(cur.ModTime()) || prev.Size() != cur.Size()
}
