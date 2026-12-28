package smtpsrv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emersion/go-smtp"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type recordingSMTPStore struct {
	locals     map[string]bool
	localCalls int
	commits    []store.DeliveryMessage
	outbound   []*store.DeliveryEnqueue
}

func (s *recordingSMTPStore) CheckPassword(context.Context, string, string) bool {
	return false
}

func (s *recordingSMTPStore) IsLocalUser(_ context.Context, email string) (bool, error) {
	s.localCalls++
	return s.locals[email], nil
}

func (s *recordingSMTPStore) CommitDelivery(_ context.Context, messages []store.DeliveryMessage, outbound *store.DeliveryEnqueue) error {
	s.commits = append(s.commits, messages...)
	if outbound != nil {
		s.outbound = append(s.outbound, outbound)
	}
	return nil
}

func newSizeTestSession(t *testing.T, submission bool, locals map[string]bool) (*session, *recordingSMTPStore, *maildir.Store, string) {
	t.Helper()
	spoolDir := t.TempDir()
	mailStore := &maildir.Store{Root: t.TempDir()}
	db := &recordingSMTPStore{locals: locals}
	srv := &Server{db: db, mail: mailStore, spoolDir: spoolDir}
	sess := &session{b: &backend{s: srv, submission: submission}, authed: "alice@example.com", from: "alice@example.com"}
	return sess, db, mailStore, spoolDir
}

func TestSessionMailSizeBoundaries(t *testing.T) {
	sess, _, _, _ := newSizeTestSession(t, true, nil)
	if err := sess.Mail("alice@example.com", nil); err != nil {
		t.Fatalf("Mail without SIZE: %v", err)
	}
	if err := sess.Mail("alice@example.com", &smtp.MailOptions{Size: maxMessageBytes}); err != nil {
		t.Fatalf("Mail at SIZE limit: %v", err)
	}
	err := sess.Mail("alice@example.com", &smtp.MailOptions{Size: maxMessageBytes + 1})
	var smtpErr *smtp.SMTPError
	if !errors.As(err, &smtpErr) || smtpErr.Code != 552 {
		t.Fatalf("Mail over SIZE limit = %v, want SMTP 552", err)
	}
}

func TestNewSMTPServerEHLOAdvertisesSizeWithoutOversizedMaximum(t *testing.T) {
	wrapper := &Server{cfg: config.Config{Hostname: "mail.test"}, db: &recordingSMTPStore{}}
	server := wrapper.newSMTPServer(false)
	if server.MaxMessageBytes != 0 {
		t.Fatalf("server MaxMessageBytes = %d, want backend-enforced boundary", server.MaxMessageBytes)
	}
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()
	if err := clientConn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	listener := newPipeListener(serverConn)
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(listener) }()

	reader := bufio.NewReader(clientConn)
	greeting, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(greeting, "220 ") {
		t.Fatalf("SMTP greeting = %q, err=%v", greeting, err)
	}
	if _, err := fmt.Fprint(clientConn, "EHLO client.test\r\n"); err != nil {
		t.Fatal(err)
	}
	var response []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read EHLO response: %v", err)
		}
		response = append(response, strings.TrimSpace(line))
		if strings.HasPrefix(line, "250 ") {
			break
		}
	}
	joined := strings.Join(response, "\n")
	if !strings.Contains(joined, "SIZE") {
		t.Fatalf("EHLO response omitted SIZE support:\n%s", joined)
	}
	if strings.Contains(joined, fmt.Sprintf("SIZE %d", maxMessageBytes+1)) {
		t.Fatalf("EHLO advertised the backend probe allowance:\n%s", joined)
	}
	if _, err := fmt.Fprintf(clientConn, "MAIL FROM:<alice@example.com> SIZE=%d\r\n", maxMessageBytes+1); err != nil {
		t.Fatal(err)
	}
	reply, err := reader.ReadString('\n')
	if err != nil || !strings.HasPrefix(reply, "552 ") {
		t.Fatalf("oversized declared SIZE reply = %q, err=%v, want 552", reply, err)
	}
	if _, err := fmt.Fprint(clientConn, "QUIT\r\n"); err != nil {
		t.Fatal(err)
	}
	_, _ = reader.ReadString('\n')
	_ = clientConn.Close()
	_ = server.Close()
	<-serveDone
}

func TestSessionDataRejectsOversizedMessageBeforeDeliveryOrQueue(t *testing.T) {
	raw := bytes.Repeat([]byte{'x'}, maxMessageBytes+1)
	for _, declared := range []struct {
		name string
		size int64
	}{
		{name: "without SIZE"},
		{name: "with in-range SIZE", size: maxMessageBytes},
	} {
		t.Run(declared.name, func(t *testing.T) {
			sess, db, _, spoolDir := newSizeTestSession(t, true, map[string]bool{"bob@example.com": true})
			var opts *smtp.MailOptions
			if declared.size > 0 {
				opts = &smtp.MailOptions{Size: declared.size}
			}
			if err := sess.Mail("alice@example.com", opts); err != nil {
				t.Fatalf("Mail: %v", err)
			}
			sess.rcpts = []string{"bob@example.com", "remote@example.net"}

			err := sess.Data(bytes.NewReader(raw))
			var smtpErr *smtp.SMTPError
			if !errors.As(err, &smtpErr) || smtpErr.Code != 552 {
				t.Fatalf("Data error = %v, want SMTP 552", err)
			}
			if len(db.commits) != 0 || len(db.outbound) != 0 {
				t.Fatalf("oversized message reached persistence: commits=%d outbound=%d", len(db.commits), len(db.outbound))
			}
			if db.localCalls != 0 {
				t.Fatalf("oversized message performed %d recipient lookups", db.localCalls)
			}
			entries, err := os.ReadDir(spoolDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("oversized message left %d spool files", len(entries))
			}
		})
	}
}

func TestSessionDataAcceptsExactlyMaxMessageBytes(t *testing.T) {
	const prefix = "Subject: exact size\r\n\r\n"
	const suffix = "FINAL-MARKER"
	raw := []byte(prefix + strings.Repeat("x", maxMessageBytes-len(prefix)-len(suffix)) + suffix)
	if len(raw) != maxMessageBytes {
		t.Fatalf("fixture size = %d, want %d", len(raw), maxMessageBytes)
	}
	sess, db, mailStore, _ := newSizeTestSession(t, false, map[string]bool{"bob@example.com": true})
	sess.from = "alice@example.com"
	sess.rcpts = []string{"bob@example.com"}

	if err := sess.Data(bytes.NewReader(raw)); err != nil {
		t.Fatalf("Data at limit: %v", err)
	}
	if len(db.commits) != 1 || len(db.outbound) != 0 {
		t.Fatalf("commit records=%d outbound=%d, want one local delivery and no queue", len(db.commits), len(db.outbound))
	}
	rc, err := mailStore.Open("bob@example.com", db.commits[0].RelPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(got, raw) {
		t.Fatalf("stored message lost or changed received content: stored=%d received=%d", len(got), len(raw))
	}
}

type probeBackend struct {
	limit  int64
	result chan probeResult
}

type probeResult struct {
	bytes int64
	err   error
}

func (b *probeBackend) NewSession(*smtp.Conn) (smtp.Session, error) {
	return &probeSession{backend: b}, nil
}

type probeSession struct {
	backend *probeBackend
}

func (s *probeSession) Reset() {}
func (s *probeSession) Logout() error {
	return nil
}
func (s *probeSession) Mail(string, *smtp.MailOptions) error {
	return nil
}
func (s *probeSession) Rcpt(string, *smtp.RcptOptions) error {
	return nil
}
func (s *probeSession) Data(r io.Reader) error {
	n, err := copyMessageLimited(io.Discard, r, s.backend.limit)
	s.backend.result <- probeResult{bytes: n, err: err}
	return err
}

type pipeListener struct {
	mu     sync.Mutex
	conn   net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener(conn net.Conn) *pipeListener {
	return &pipeListener{conn: conn, closed: make(chan struct{})}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	l.mu.Lock()
	if l.conn != nil {
		conn := l.conn
		l.conn = nil
		l.mu.Unlock()
		return conn, nil
	}
	l.mu.Unlock()
	<-l.closed
	return nil, net.ErrClosed
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr {
	return pipeAddr("test")
}

type pipeAddr string

func (a pipeAddr) Network() string { return string(a) }
func (a pipeAddr) String() string  { return string(a) }

func TestCopyMessageLimitedUsesGoSmtpDataReaderBoundary(t *testing.T) {
	for _, tc := range []struct {
		name      string
		size      int64
		wantError bool
	}{
		{name: "exactly at limit", size: 64},
		{name: "one byte over limit", size: 65, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			listener := newPipeListener(serverConn)
			backend := &probeBackend{limit: 64, result: make(chan probeResult, 1)}
			server := smtp.NewServer(backend)
			server.MaxMessageBytes = 0
			serveDone := make(chan error, 1)
			go func() { serveDone <- server.Serve(listener) }()

			client := smtp.NewClient(clientConn)
			defer client.Close()
			if err := client.Hello("limit.test"); err != nil {
				t.Fatal(err)
			}
			if err := client.Mail("alice@example.com", nil); err != nil {
				t.Fatal(err)
			}
			if err := client.Rcpt("bob@example.com", nil); err != nil {
				t.Fatal(err)
			}
			wc, err := client.Data()
			if err != nil {
				t.Fatal(err)
			}
			content := append(bytes.Repeat([]byte{'x'}, int(tc.size)-2), '\r', '\n')
			if _, err := wc.Write(content); err != nil {
				t.Fatal(err)
			}
			closeErr := wc.Close()
			result := <-backend.result

			_ = client.Close()
			_ = server.Close()
			<-serveDone

			if result.bytes != tc.size {
				t.Fatalf("copied bytes = %d, want %d", result.bytes, tc.size)
			}
			if tc.wantError {
				if !errors.Is(result.err, smtp.ErrDataTooLarge) {
					t.Fatalf("backend error = %v, want ErrDataTooLarge", result.err)
				}
				var smtpErr *smtp.SMTPError
				if !errors.As(closeErr, &smtpErr) || smtpErr.Code != 552 {
					t.Fatalf("DATA response = %v, want SMTP 552", closeErr)
				}
			} else if result.err != nil || closeErr != nil {
				t.Fatalf("at-limit result: backend=%v response=%v", result.err, closeErr)
			}
		})
	}
}
