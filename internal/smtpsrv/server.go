// Package smtpsrv wires go-smtp to Maildir delivery and the PostgreSQL outbound queue.
package smtpsrv

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/mailauth"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/store"
)

// Server runs inbound SMTP (25) and authenticated submission (587).
type Server struct {
	cfg      config.Config
	db       *store.DB
	mail     *maildir.Store
	spoolDir string
	tlsCfg   *tls.Config
	dkim     *dkim.Manager
	notifier *notify.Notifier
}

// New creates the SMTP backend wrapper.
func New(cfg config.Config, db *store.DB, mail *maildir.Store, tlsCfg *tls.Config, signer *dkim.Manager) *Server {
	spool := filepath.Join(cfg.DataDir, "spool")
	_ = os.MkdirAll(spool, 0o700)
	return &Server{cfg: cfg, db: db, mail: mail, spoolDir: spool, tlsCfg: tlsCfg, dkim: signer, notifier: notify.New(db)}
}

// Start launches both listeners in background goroutines.
func (s *Server) Start() {
	go s.listen(s.cfg.SMTPAddr, false)
	go s.listen(s.cfg.SubmissionAddr, true)
}

func (s *Server) listen(addr string, submission bool) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("smtp listen %s failed: %v", addr, err)
		return
	}
	srv := smtp.NewServer(&backend{s: s, submission: submission})
	srv.Domain = s.cfg.Hostname
	srv.MaxRecipients = 50
	srv.MaxMessageBytes = 25 << 20
	srv.ReadTimeout = 2 * time.Minute
	srv.WriteTimeout = 2 * time.Minute
	srv.TLSConfig = s.tlsCfg
	if s.tlsCfg == nil {
		srv.AllowInsecureAuth = !submission
	}
	log.Printf("smtp listening on %s (submission=%v)", addr, submission)
	if err := srv.Serve(ln); err != nil {
		log.Printf("smtp serve %s stopped: %v", addr, err)
	}
}

type backend struct {
	s          *Server
	submission bool
}

func (b *backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	s := &session{b: b, authed: "", conn: c}
	if c != nil {
		if addr := c.Conn().RemoteAddr(); addr != nil {
			host, _, err := net.SplitHostPort(addr.String())
			if err != nil {
				host = addr.String()
			}
			s.remoteIP = net.ParseIP(host)
		}
	}
	return s, nil
}

type session struct {
	b        *backend
	conn     *smtp.Conn
	from     string
	rcpts    []string
	authed   string
	remoteIP net.IP
}

func (s *session) Reset()        { s.from = ""; s.rcpts = nil }
func (s *session) Logout() error { return nil }

func (s *session) AuthMechanisms() []string { return []string{sasl.Plain} }

func (s *session) Auth(mechanism string, ir []byte) (sasl.Server, error) {
	if mechanism != sasl.Plain {
		return nil, smtp.ErrAuthUnknownMechanism
	}
	return sasl.NewPlainServer(func(identity, username, password string) error {
		if !s.b.s.db.CheckPassword(context.Background(), username, password) {
			return smtp.ErrAuthFailed
		}
		s.authed = strings.ToLower(username)
		return nil
	}), nil
}

func (s *session) Mail(from string, opts *smtp.MailOptions) error {
	if s.b.submission && s.authed == "" {
		return smtp.ErrAuthRequired
	}
	if s.b.submission && from != "" && !strings.EqualFold(from, s.authed) {
		return &smtp.SMTPError{Code: 553, Message: "Envelope sender must match authenticated user"}
	}
	s.from = from
	s.rcpts = nil
	return nil
}

func (s *session) Rcpt(to string, opts *smtp.RcptOptions) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	local := s.b.s.db.IsLocalUser(ctx, to)
	if !s.b.submission && !local {
		return &smtp.SMTPError{Code: 550, Message: "Relaying denied: recipient is not local"}
	}
	if s.b.submission && s.authed != "" {
		fromDomain := domainOf(s.authed)
		if domainOf(to) != fromDomain && strings.Contains(to, "@") {
			// Allow cross-domain recipients; the submission itself is authenticated.
		}
	}
	s.rcpts = append(s.rcpts, to)
	return nil
}

func (s *session) Data(r io.Reader) error {
	s.b.s.spoolDirMu()
	f, err := os.CreateTemp(s.b.s.spoolDir, "msg-*.eml")
	if err != nil {
		return err
	}
	spoolPath := f.Name()
	_, err = io.Copy(f, io.LimitReader(r, 25<<20))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(spoolPath)
		return err
	}
	keepSpool := false
	defer func() {
		if !keepSpool {
			_ = os.Remove(spoolPath)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var localRaw []byte
	if !s.b.submission {
		raw, rerr := os.ReadFile(spoolPath)
		if rerr != nil {
			return rerr
		}
		helo := ""
		if s.conn != nil {
			helo = s.conn.Hostname()
		}
		result := mailauth.Check(ctx, raw, s.remoteIP, helo, s.from)
		log.Printf("mailauth from=%s ip=%v %s", s.from, s.remoteIP, result.Summary())
		localRaw = mailauth.Annotate(raw, result, s.b.s.cfg.Hostname)
	}
	var outbound []string
	for _, rcpt := range s.rcpts {
		if s.b.s.db.IsLocalUser(ctx, rcpt) {
			var reader io.Reader
			var lf *os.File
			if localRaw != nil {
				reader = bytes.NewReader(localRaw)
			} else {
				opened, openErr := os.Open(spoolPath)
				if openErr != nil {
					return openErr
				}
				lf = opened
				reader = lf
			}
			rel, size, derr := s.b.s.mail.Deliver(rcpt, "INBOX", reader)
			if lf != nil {
				_ = lf.Close()
			}
			if derr != nil {
				return derr
			}
			if merr := s.b.s.db.RecordMessage(ctx, rcpt, rel, s.from, []string{rcpt}, size); merr != nil {
				return merr
			}
			if s.b.s.notifier != nil && rcpt != s.authed {
				rawForNotify := localRaw
				if rawForNotify == nil {
					rawForNotify, _ = os.ReadFile(spoolPath)
				}
				s.b.s.notifier.NotifyNewMail(rcpt, rawForNotify)
			}
		} else {
			outbound = append(outbound, rcpt)
		}
	}
	if len(outbound) > 0 {
		finalSpool := spoolPath
		if s.b.s.dkim != nil {
			raw, rerr := os.ReadFile(spoolPath)
			if rerr == nil {
				if signed, serr := s.b.s.dkim.Sign(raw, domainOf(s.from)); serr == nil {
					_ = os.WriteFile(spoolPath, signed, 0o600)
					finalSpool = spoolPath
				}
			}
		}
		spoolCopy := filepath.Join(s.b.s.spoolDir, "q-"+filepath.Base(finalSpool))
		if err := os.Rename(spoolPath, spoolCopy); err != nil {
			return err
		}
		// Save a copy into the authenticated sender's Sent mailbox.
		if s.b.submission && s.authed != "" {
			if sf, oerr := os.Open(spoolCopy); oerr == nil {
				rel, sz, derr := s.b.s.mail.Deliver(s.authed, "Sent", sf)
				_ = sf.Close()
				if derr == nil {
					_, _ = s.b.s.db.InsertMessageAt(ctx, s.authed, "Sent", rel, []string{`\Seen`}, sz)
				}
			}
		}
		if err := s.b.s.db.Enqueue(ctx, s.from, outbound, spoolCopy); err != nil {
			_ = os.Remove(spoolCopy)
			return err
		}
		keepSpool = true
	}
	return nil
}

func (s *Server) spoolDirMu() {}

func domainOf(addr string) string {
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return strings.ToLower(addr[i+1:])
	}
	return ""
}
