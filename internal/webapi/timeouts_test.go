package webapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
)

// deadlineWriter records the connection deadlines a handler applies.
type deadlineWriter struct {
	header         http.Header
	status         int
	body           bytes.Buffer
	readDeadlines  []time.Time
	writeDeadlines []time.Time
}

func newDeadlineWriter() *deadlineWriter { return &deadlineWriter{header: http.Header{}} }

func (d *deadlineWriter) Header() http.Header { return d.header }

func (d *deadlineWriter) WriteHeader(code int) {
	if d.status == 0 {
		d.status = code
	}
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	if d.status == 0 {
		d.status = http.StatusOK
	}
	return d.body.Write(p)
}

func (d *deadlineWriter) SetReadDeadline(deadline time.Time) error {
	d.readDeadlines = append(d.readDeadlines, deadline)
	return nil
}

func (d *deadlineWriter) SetWriteDeadline(deadline time.Time) error {
	d.writeDeadlines = append(d.writeDeadlines, deadline)
	return nil
}

// timeoutTestExporter provides backup rows without a database.
type timeoutTestExporter struct{}

func (timeoutTestExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

// assertDeadlineBudget checks that every recorded deadline is about the wanted
// budget away from now.
func assertDeadlineBudget(t *testing.T, label string, deadlines []time.Time, want time.Duration) {
	t.Helper()
	if len(deadlines) == 0 {
		t.Fatalf("%s: no deadline was applied", label)
	}
	for _, deadline := range deadlines {
		if got := time.Until(deadline); got < want-5*time.Second || got > want+5*time.Second {
			t.Fatalf("%s: deadline is %s away, want about %s", label, got, want)
		}
	}
}

// timeoutTestServer builds a server that accepts the admin token.
func timeoutTestServer(backups *backup.Service) *Server {
	return &Server{
		cfg:     config.Config{AdminTokens: []string{"admin-token"}},
		sess:    newSessions(),
		backups: backups,
	}
}

func TestHTTPServerTimeoutPolicy(t *testing.T) {
	srv := NewHTTPServer("127.0.0.1:0", http.NotFoundHandler())
	for name, budget := range map[string][2]time.Duration{
		"read header": {srv.ReadHeaderTimeout, ServerReadHeaderTimeout},
		"read":        {srv.ReadTimeout, ServerReadTimeout},
		"write":       {srv.WriteTimeout, ServerWriteTimeout},
		"idle":        {srv.IdleTimeout, ServerIdleTimeout},
	} {
		if budget[0] != budget[1] {
			t.Fatalf("%s timeout = %s, want %s", name, budget[0], budget[1])
		}
		if budget[0] <= 0 {
			t.Fatalf("%s timeout %s is not finite", name, budget[0])
		}
	}
	// The per route budgets must extend the server level budgets, otherwise the
	// global value would still cut off a long transfer.
	if UploadReadTimeout <= ServerReadTimeout {
		t.Fatalf("upload read timeout %s must exceed the server read timeout %s", UploadReadTimeout, ServerReadTimeout)
	}
	if UploadWriteTimeout <= ServerWriteTimeout {
		t.Fatalf("upload write timeout %s must exceed the server write timeout %s", UploadWriteTimeout, ServerWriteTimeout)
	}
	if BackupWriteTimeout <= ServerWriteTimeout {
		t.Fatalf("backup write timeout %s must exceed the server write timeout %s", BackupWriteTimeout, ServerWriteTimeout)
	}
	// The stream budget replaces the absolute write deadline with an idle
	// budget that is renewed while the transfer progresses, so it only has to
	// be finite and positive.
	if StreamWriteIdleTimeout <= 0 {
		t.Fatalf("stream write timeout %s is not finite", StreamWriteIdleTimeout)
	}
	// The write budget has to cover the body transfer plus the processing and
	// the response of the upload.
	if UploadWriteTimeout <= UploadReadTimeout {
		t.Fatalf("upload write timeout %s must exceed the upload read timeout %s", UploadWriteTimeout, UploadReadTimeout)
	}
}

func TestUploadRouteExtendsReadAndWriteDeadlines(t *testing.T) {
	handler := timeoutTestServer(nil).Handler()
	for _, path := range []string{"/api/send", "/api/drafts"} {
		w := newDeadlineWriter()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
		req.Header.Set("Authorization", "Bearer admin-token")
		handler.ServeHTTP(w, req)
		assertDeadlineBudget(t, path+" read", w.readDeadlines, UploadReadTimeout)
		assertDeadlineBudget(t, path+" write", w.writeDeadlines, UploadWriteTimeout)
		if w.status == 0 || w.status >= 500 {
			t.Fatalf("%s: status = %d, want a handled client error", path, w.status)
		}
	}
}

func TestUploadDeadlinesApplyOnlyAfterAuthentication(t *testing.T) {
	handler := timeoutTestServer(nil).Handler()
	for _, path := range []string{"/api/send", "/api/drafts"} {
		w := newDeadlineWriter()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		handler.ServeHTTP(w, req)
		if w.status != http.StatusUnauthorized {
			t.Fatalf("%s without a session: status = %d, want 401", path, w.status)
		}
		if len(w.readDeadlines) != 0 || len(w.writeDeadlines) != 0 {
			t.Fatalf("%s without a session: the upload deadlines were applied before authentication", path)
		}
	}
}

func TestAttachmentDownloadRenewsWriteDeadline(t *testing.T) {
	handler := timeoutTestServer(nil).Handler()
	w := newDeadlineWriter()
	req := httptest.NewRequest(http.MethodGet, "/api/messages/0/attachments/0", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	handler.ServeHTTP(w, req)
	if w.status != http.StatusBadRequest {
		t.Fatalf("attachment request status = %d, want 400", w.status)
	}
	assertDeadlineBudget(t, "attachment write", w.writeDeadlines, StreamWriteIdleTimeout)
	if len(w.readDeadlines) != 0 {
		t.Fatalf("attachment download extended the read deadline")
	}
	if len(w.writeDeadlines) < 2 {
		t.Fatalf("attachment write deadline was not renewed on write: %d calls", len(w.writeDeadlines))
	}
}

func TestBackupDownloadKeepsContentAndRenewsWriteDeadline(t *testing.T) {
	dir := t.TempDir()
	const name = "backup-20260101-000000-deadbeef.zip"
	payload := []byte("PK\x03\x04payload")
	if err := os.WriteFile(filepath.Join(dir, name), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	handler := timeoutTestServer(&backup.Service{Dir: dir}).Handler()
	w := newDeadlineWriter()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/backups/"+name+"/download", nil)
	req.Header.Set("Authorization", "Bearer admin-token")
	handler.ServeHTTP(w, req)
	if w.status != http.StatusOK {
		t.Fatalf("backup download status = %d, want 200", w.status)
	}
	if w.body.String() != string(payload) {
		t.Fatalf("backup download body changed: %q", w.body.String())
	}
	assertDeadlineBudget(t, "backup download write", w.writeDeadlines, StreamWriteIdleTimeout)
	if len(w.writeDeadlines) < 2 {
		t.Fatalf("backup download write deadline was not renewed on write: %d calls", len(w.writeDeadlines))
	}
}

func TestBackupRoutesUseWideWriteBudget(t *testing.T) {
	backupDir := t.TempDir()
	mailDir := t.TempDir()
	handler := timeoutTestServer(&backup.Service{Dir: backupDir, Maildir: mailDir, Export: timeoutTestExporter{}, AllowPlaintext: true}).Handler()
	for _, path := range []string{
		"/api/admin/backups",
		"/api/admin/backups/missing/verify",
		"/api/admin/backups/missing/restore",
	} {
		w := newDeadlineWriter()
		req := httptest.NewRequest(http.MethodPost, path, nil)
		req.Header.Set("Authorization", "Bearer admin-token")
		handler.ServeHTTP(w, req)
		assertDeadlineBudget(t, path+" write", w.writeDeadlines, BackupWriteTimeout)
		if w.status == 0 || w.status >= 500 {
			t.Fatalf("%s: status = %d, want a handled result", path, w.status)
		}
	}
}

func TestResponseRecorderWithoutDeadlineSupportIsUnaffected(t *testing.T) {
	handler := timeoutTestServer(nil).Handler()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/version", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("version status = %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/send", strings.NewReader(""))
	req.Header.Set("Authorization", "Bearer admin-token")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("send status = %d, want 400", rec.Code)
	}
}

func TestRenewingWriterReachesTheConnectionWriter(t *testing.T) {
	w := newDeadlineWriter()
	renewing := &renewingWriter{ResponseWriter: w, budget: StreamWriteIdleTimeout}
	if err := http.NewResponseController(renewing).SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("set write deadline through the wrapper: %v", err)
	}
	if len(w.writeDeadlines) != 1 {
		t.Fatalf("the wrapper hid the connection writer: %d deadline calls", len(w.writeDeadlines))
	}
	if _, err := renewing.Write([]byte("payload")); err != nil {
		t.Fatalf("write through the wrapper: %v", err)
	}
	if len(w.writeDeadlines) != 2 {
		t.Fatalf("the write did not renew the write deadline: %d deadline calls", len(w.writeDeadlines))
	}
	assertDeadlineBudget(t, "renewed write", w.writeDeadlines[1:], StreamWriteIdleTimeout)
	if w.body.String() != "payload" {
		t.Fatalf("wrapped write body = %q, want payload", w.body.String())
	}
}
