package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/testpki"
	"github.com/z1HwanG/MailGo/internal/tlscert"
)

func TestMetricsAndAlertFollowServedCertificate(t *testing.T) {
	dir := t.TempDir()
	firstExpiry := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)
	certPath, keyPath := testpki.WritePair(t, dir, 1, firstExpiry)
	reloader, err := tlscert.NewWithInterval(certPath, keyPath, 0)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		AdminTokens: []string{"metrics-token"}, DataDir: t.TempDir(), MaildirRoot: t.TempDir(), BackupDir: t.TempDir(),
		OpsAlertsEnabled: true, OpsAlertCertDays: 14,
	}
	s := &Server{cfg: cfg, backups: &backup.Service{Dir: cfg.BackupDir}, sess: newSessions()}
	reads := 0
	s.SetTLSCertNotAfter(func() time.Time { reads++; return reloader.NotAfter() })
	scrape := func() string {
		reads = 0
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		req.Header.Set("Authorization", "Bearer metrics-token")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/metrics status = %d", rec.Code)
		}
		if reads != 1 {
			t.Fatalf("certificate NotAfter reads per snapshot = %d, want 1", reads)
		}
		return rec.Body.String()
	}

	body := scrape()
	if got, ok := findPromSample(body, "mailgo_tls_cert_not_after_timestamp_seconds"); !ok || got != float64(firstExpiry.Unix()) {
		t.Fatalf("initial cert timestamp = %v %v, want %d", got, ok, firstExpiry.Unix())
	}
	if v, ok := findPromSample(body, "mailgo_alert_state", `check="certificate"`, `state="normal"`); !ok || v != 1 {
		t.Fatalf("initial certificate alert = %v %v, want normal", v, ok)
	}

	secondExpiry := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	testpki.WritePair(t, dir, 2, secondExpiry)
	body = scrape()
	if got, ok := findPromSample(body, "mailgo_tls_cert_not_after_timestamp_seconds"); !ok || got != float64(secondExpiry.Unix()) {
		t.Fatalf("reloaded cert timestamp = %v %v, want %d", got, ok, secondExpiry.Unix())
	}
	if v, ok := findPromSample(body, "mailgo_alert_state", `check="certificate"`, `state="firing"`); !ok || v != 1 {
		t.Fatalf("reloaded certificate alert = %v %v, want firing", v, ok)
	}
}
