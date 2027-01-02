// Package smtpsrv wires go-smtp to Maildir delivery and the PostgreSQL outbound queue.
package smtpsrv

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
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
	"github.com/z1HwanG/MailGo/internal/connlimit"
	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/mailauth"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/store"
)

const (
	maxMessageBytes = 25 << 20
	dnsblTimeout    = 5 * time.Second
)

type smtpStore interface {
	CheckPassword(ctx context.Context, email, password string) bool
	IsLocalUser(ctx context.Context, email string) (bool, error)
	CommitDelivery(ctx context.Context, messages []store.DeliveryMessage, outbound *store.DeliveryEnqueue) error
}

// authAuditStore is optionally implemented by the real store for DB-backed auth throttling.
type authAuditStore interface {
	RecentFailedLoginsByIP(ctx context.Context, ip string, window time.Duration) (int, error)
	RecentFailedLoginsByAccount(ctx context.Context, email string, window time.Duration) (int, error)
	RecordLoginAttempt(ctx context.Context, ip, email, result string) error
}

// sendLimitedDeliveryStore is optionally implemented by the real store to commit delivery
// and enforce the per-account send limit in one transaction.
type sendLimitedDeliveryStore interface {
	CommitDeliveryWithSendLimit(ctx context.Context, messages []store.DeliveryMessage, outbound *store.DeliveryEnqueue, account string, sendLimit int) error
}

// Server runs inbound SMTP (25) and authenticated submission (587).
type Server struct {
	cfg           config.Config
	db            smtpStore
	mail          *maildir.Store
	spoolDir      string
	tlsCfg        *tls.Config
	dkim          *dkim.Manager
	notifier      *notify.Notifier
	limiter       *connlimit.Limiter
	mailAuthCheck func(context.Context, []byte, net.IP, string, string) mailauth.Result
	dnsblResolver mailauth.DNSBLResolver
	dnsblTimeout  time.Duration
}

// New creates the SMTP backend wrapper.
func New(cfg config.Config, db *store.DB, mail *maildir.Store, tlsCfg *tls.Config, signer *dkim.Manager) *Server {
	spool := filepath.Join(cfg.DataDir, "spool")
	_ = os.MkdirAll(spool, 0o700)
	s := &Server{cfg: cfg, db: db, mail: mail, spoolDir: spool, tlsCfg: tlsCfg, dkim: signer, notifier: notify.New(db)}
	s.limiter = connlimit.New(cfg.SMTPMaxConnectionsPerIP, cfg.SMTPConnectionsPerMinute)
	return s
}

func (s *Server) checkMailAuth(ctx context.Context, raw []byte, remoteIP net.IP, helo, mailFrom string) mailauth.Result {
	if s.mailAuthCheck != nil {
		return s.mailAuthCheck(ctx, raw, remoteIP, helo, mailFrom)
	}
	return mailauth.Check(ctx, raw, remoteIP, helo, mailFrom)
}

func (s *Server) checkDNSBL(ip net.IP) (string, bool, error) {
	resolver := s.dnsblResolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	timeout := s.dnsblTimeout
	if timeout <= 0 {
		timeout = dnsblTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return mailauth.CheckDNSBL(ctx, resolver, ip, s.cfg.DNSBLZones)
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
	srv := s.newSMTPServer(submission)
	log.Printf("smtp listening on %s (submission=%v)", addr, submission)
	if err := srv.Serve(s.limitListener(ln)); err != nil {
		log.Printf("smtp serve %s stopped: %v", addr, err)
	}
}

func (s *Server) limitListener(ln net.Listener) net.Listener {
	return connlimit.NewListener(ln, s.limiter, rejectSMTP)
}

func rejectSMTP(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(connlimit.RejectTimeout))
	_, _ = io.WriteString(conn, "421 Service not available, too many connections, try again later\r\n")
}

func (s *Server) newSMTPServer(submission bool) *smtp.Server {
	srv := smtp.NewServer(&backend{s: s, submission: submission})
	srv.Domain = s.cfg.Hostname
	srv.MaxRecipients = 50
	// go-smtp checks its byte limit before parsing the end-of-DATA marker, so a
	// limit of exactly 25 MiB rejects a message that ends at the boundary.
	// Keep go-smtp's reader unlimited and enforce the exact boundary in Data.
	srv.MaxMessageBytes = 0
	srv.ReadTimeout = 2 * time.Minute
	srv.WriteTimeout = 2 * time.Minute
	srv.TLSConfig = s.tlsCfg
	// AUTH is only offered by session.AuthMechanisms on TLS submission sessions.
	// Never allow plaintext AUTH on port 25 or before STARTTLS.
	srv.AllowInsecureAuth = false
	return srv
}

type backend struct {
	s          *Server
	submission bool
}

func (b *backend) NewSession(c *smtp.Conn) (smtp.Session, error) {
	s := &session{b: b, authed: "", conn: c}
	if c != nil {
		// go-smtp starts a fresh session after STARTTLS with the upgraded connection.
		_, s.isTLS = c.TLSConnectionState()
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
	b             *backend
	conn          *smtp.Conn
	isTLS         bool
	from          string
	rcpts         []string
	authed        string
	remoteIP      net.IP
	checkPassword func(ctx context.Context, email, password string) bool
}

var _ smtp.AuthSession = (*session)(nil)

func (s *session) Reset()        { s.from = ""; s.rcpts = nil }
func (s *session) Logout() error { return nil }

func (s *session) authAllowed() bool {
	return s.b != nil && s.b.submission && s.isTLS
}

func (s *session) AuthMechanisms() []string {
	if !s.authAllowed() {
		return nil
	}
	return []string{sasl.Plain}
}

func (s *session) Auth(mechanism string) (sasl.Server, error) {
	if !s.authAllowed() {
		return nil, smtp.ErrAuthUnsupported
	}
	if !strings.EqualFold(mechanism, sasl.Plain) {
		return nil, smtp.ErrAuthUnknownMechanism
	}

	return sasl.NewPlainServer(func(identity, username, password string) error {
		email := store.NormalizeLoginEmail(username)
		if identity != "" && !strings.EqualFold(identity, email) {
			return smtp.ErrAuthFailed
		}
		ip := ""
		if s.remoteIP != nil {
			ip = s.remoteIP.String()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var audit authAuditStore
		if s.b != nil && s.b.s != nil && s.b.s.db != nil {
			audit, _ = s.b.s.db.(authAuditStore)
		}
		if audit != nil {
			if ip != "" {
				if n, err := audit.RecentFailedLoginsByIP(ctx, ip, 10*time.Minute); err != nil {
					log.Printf("smtp auth throttle check by ip failed: %v", err)
				} else if n >= 20 {
					log.Printf("smtp auth throttled ip=%q email=%q", ip, email)
					return &smtp.SMTPError{Code: 451, Message: "Too many failed authentication attempts"}
				}
			}
			if n, err := audit.RecentFailedLoginsByAccount(ctx, email, 10*time.Minute); err != nil {
				log.Printf("smtp auth throttle check by account failed: %v", err)
			} else if n >= 10 {
				log.Printf("smtp auth throttled ip=%q email=%q", ip, email)
				return &smtp.SMTPError{Code: 451, Message: "Too many failed authentication attempts"}
			}
		}
		ok := false
		if s.checkPassword != nil {
			ok = s.checkPassword(ctx, email, password)
		} else if s.b != nil && s.b.s != nil && s.b.s.db != nil {
			ok = s.b.s.db.CheckPassword(ctx, email, password)
		}
		if !ok {
			if audit != nil {
				if err := audit.RecordLoginAttempt(ctx, ip, email, "failed"); err != nil {
					log.Printf("smtp record failed login attempt failed: %v", err)
				}
			}
			log.Printf("smtp auth failed ip=%q email=%q", ip, email)
			return smtp.ErrAuthFailed
		}
		if audit != nil {
			if err := audit.RecordLoginAttempt(ctx, ip, email, "success"); err != nil {
				log.Printf("smtp record successful login attempt failed: %v", err)
			}
		}
		s.authed = email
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
	if opts != nil && opts.Size > maxMessageBytes {
		return smtp.ErrDataTooLarge
	}
	if !s.b.submission && len(s.b.s.cfg.DNSBLZones) > 0 {
		zone, listed, err := s.b.s.checkDNSBL(s.remoteIP)
		if err != nil {
			log.Printf("dnsbl lookup failed ip=%v: %v", s.remoteIP, err)
		}
		if listed {
			log.Printf("dnsbl rejected ip=%v zone=%s", s.remoteIP, zone)
			return &smtp.SMTPError{Code: 550, Message: "Client IP listed by DNSBL " + zone}
		}
	}
	s.from = from
	s.rcpts = nil
	return nil
}

func (s *session) Rcpt(to string, opts *smtp.RcptOptions) error {
	to = normalizeSMTPRecipient(to)
	if to == "" || !strings.Contains(to, "@") {
		return &smtp.SMTPError{Code: 550, Message: "Invalid recipient address"}
	}
	for _, existing := range s.rcpts {
		if existing == to {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	local, err := s.b.s.db.IsLocalUser(ctx, to)
	if err != nil {
		return &smtp.SMTPError{Code: 451, Message: "Temporary recipient lookup failure"}
	}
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
	s.rcpts = uniqueRecipients(s.rcpts)
	f, err := os.CreateTemp(s.b.s.spoolDir, "msg-*.eml")
	if err != nil {
		return temporarySMTPError("create spool file", err)
	}
	spoolPath := f.Name()
	_, err = copyMessageLimited(f, r, maxMessageBytes)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(spoolPath)
		if errors.Is(err, smtp.ErrDataTooLarge) {
			return smtp.ErrDataTooLarge
		}
		return temporarySMTPError("write spool file", err)
	}
	defer os.Remove(spoolPath)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var localRaw []byte
	if !s.b.submission {
		raw, rerr := os.ReadFile(spoolPath)
		if rerr != nil {
			return temporarySMTPError("read spool file", rerr)
		}
		helo := ""
		if s.conn != nil {
			helo = s.conn.Hostname()
		}
		result := s.b.s.checkMailAuth(ctx, raw, s.remoteIP, helo, s.from)
		log.Printf("mailauth from=%s ip=%v %s", s.from, s.remoteIP, result.Summary())
		if s.b.s.cfg.DMARCEnforce && result.RejectsDMARC(s.from) {
			log.Printf("dmarc rejected from=%s ip=%v policy=%s", s.from, s.remoteIP, result.DMARCPolicy)
			return &smtp.SMTPError{Code: 550, Message: "Message rejected by DMARC policy"}
		}
		localRaw = mailauth.Annotate(raw, result, s.b.s.cfg.Hostname)
	}
	type deliveryTarget struct {
		address string
		local   bool
	}
	targets := make([]deliveryTarget, 0, len(s.rcpts))
	for _, rcpt := range s.rcpts {
		local, lookupErr := s.b.s.db.IsLocalUser(ctx, rcpt)
		if lookupErr != nil {
			return temporarySMTPError("lookup recipient", lookupErr)
		}
		address := rcpt
		if local {
			address = strings.ToLower(strings.TrimSpace(rcpt))
		}
		targets = append(targets, deliveryTarget{address: address, local: local})
	}

	var outbound []string
	for _, target := range targets {
		if !target.local {
			outbound = append(outbound, target.address)
		}
	}

	var outboundSpool string
	keepOutboundSpool := false
	defer func() {
		if outboundSpool != "" && !keepOutboundSpool {
			_ = os.Remove(outboundSpool)
		}
	}()
	var outboundData []byte
	if len(outbound) > 0 {
		var rerr error
		outboundData, rerr = os.ReadFile(spoolPath)
		if rerr != nil {
			return temporarySMTPError("read outbound message", rerr)
		}
		if s.b.s.dkim != nil {
			if signed, serr := s.b.s.dkim.Sign(outboundData, domainOf(s.from)); serr == nil {
				outboundData = signed
			} else {
				log.Printf("smtp DKIM signing failed: %v", serr)
			}
		}
		outboundSpool = filepath.Join(s.b.s.spoolDir, "q-"+filepath.Base(spoolPath))
		if err := writeSpoolFile(outboundSpool, outboundData); err != nil {
			return temporarySMTPError("queue spool file", err)
		}
	}

	type deliveredFile struct {
		owner string
		rel   string
	}
	var deliveredFiles []deliveredFile
	cleanupDeliveredFiles := func() {
		for i := len(deliveredFiles) - 1; i >= 0; i-- {
			if removeErr := s.b.s.mail.Remove(deliveredFiles[i].owner, deliveredFiles[i].rel); removeErr != nil {
				log.Printf("smtp rollback remove %s/%s failed: %v", deliveredFiles[i].owner, deliveredFiles[i].rel, removeErr)
			}
		}
	}

	var records []store.DeliveryMessage
	for _, target := range targets {
		if !target.local {
			continue
		}
		var rel string
		var size int64
		var derr error
		if localRaw != nil {
			rel, size, derr = s.b.s.mail.Deliver(target.address, "INBOX", bytes.NewReader(localRaw))
		} else {
			rel, size, derr = deliverSpoolFile(s.b.s.mail, target.address, "INBOX", spoolPath)
		}
		if derr != nil {
			cleanupDeliveredFiles()
			return temporarySMTPError("deliver local message", derr)
		}
		deliveredFiles = append(deliveredFiles, deliveredFile{owner: target.address, rel: rel})
		records = append(records, store.DeliveryMessage{
			Owner: target.address, Folder: "INBOX", RelPath: rel, Sender: s.from,
			Recipients: []string{target.address}, SizeBytes: size,
		})
	}

	// Save a copy into the authenticated sender's Sent mailbox.
	if s.b.submission && s.authed != "" {
		var rel string
		var size int64
		var derr error
		if len(outbound) > 0 {
			rel, size, derr = s.b.s.mail.Deliver(s.authed, "Sent", bytes.NewReader(outboundData))
		} else {
			rel, size, derr = deliverSpoolFile(s.b.s.mail, s.authed, "Sent", spoolPath)
		}
		if derr != nil {
			log.Printf("smtp save Sent copy failed: %v", derr)
		} else {
			deliveredFiles = append(deliveredFiles, deliveredFile{owner: s.authed, rel: rel})
			records = append(records, store.DeliveryMessage{
				Owner: s.authed, Folder: "Sent", RelPath: rel, Sender: s.from,
				Flags: []string{`\Seen`}, SizeBytes: size,
			})
		}
	}

	var enqueue *store.DeliveryEnqueue
	if len(outbound) > 0 {
		enqueue = &store.DeliveryEnqueue{Sender: s.from, Recipients: outbound, SpoolPath: outboundSpool}
	}
	var commitErr error
	if s.b.submission && s.authed != "" && s.b.s.cfg.SendLimitPerHour > 0 {
		if limited, ok := s.b.s.db.(sendLimitedDeliveryStore); ok {
			commitErr = limited.CommitDeliveryWithSendLimit(ctx, records, enqueue, s.authed, s.b.s.cfg.SendLimitPerHour)
		} else {
			commitErr = errors.New("send rate limit store is unavailable")
		}
	} else {
		commitErr = s.b.s.db.CommitDelivery(ctx, records, enqueue)
	}
	if commitErr != nil {
		cleanupDeliveredFiles()
		if errors.Is(commitErr, store.ErrSendRateLimited) {
			log.Printf("smtp send rate limit exceeded account=%q limit=%d", s.authed, s.b.s.cfg.SendLimitPerHour)
			if s.b.s.notifier != nil {
				s.b.s.notifier.NotifySecurityAlert("send_rate_limit", s.authed, s.b.s.cfg.SendLimitPerHour)
			}
			return &smtp.SMTPError{Code: 452, Message: "Send rate limit exceeded"}
		}
		return temporarySMTPError("commit delivery", commitErr)
	}
	keepOutboundSpool = true

	needNotification := false
	for _, target := range targets {
		if target.local && target.address != s.authed {
			needNotification = true
			break
		}
	}
	if s.b.s.notifier != nil && needNotification {
		notificationData := localRaw
		if notificationData == nil {
			notificationData, err = os.ReadFile(spoolPath)
			if err != nil {
				log.Printf("smtp read notification body failed: %v", err)
			}
		}
		for _, target := range targets {
			if target.local && target.address != s.authed && notificationData != nil {
				s.b.s.notifier.NotifyNewMail(target.address, notificationData)
			}
		}
	}
	return nil
}

func normalizeSMTPRecipient(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

func uniqueRecipients(recipients []string) []string {
	seen := make(map[string]bool, len(recipients))
	out := make([]string, 0, len(recipients))
	for _, recipient := range recipients {
		address := normalizeSMTPRecipient(recipient)
		if address == "" || seen[address] {
			continue
		}
		seen[address] = true
		out = append(out, address)
	}
	return out
}

func deliverSpoolFile(mailStore *maildir.Store, owner, folder, spoolPath string) (string, int64, error) {
	f, err := os.Open(spoolPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return mailStore.Deliver(owner, folder, f)
}

func writeSpoolFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, bytes.NewReader(data))
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func copyMessageLimited(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, smtp.ErrDataTooLarge
	}
	return n, nil
}

func temporarySMTPError(operation string, err error) error {
	log.Printf("smtp temporary failure (%s): %v", operation, err)
	return &smtp.SMTPError{Code: 451, Message: "Temporary local delivery failure"}
}

func (s *Server) spoolDirMu() {}

func domainOf(addr string) string {
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return strings.ToLower(addr[i+1:])
	}
	return ""
}
