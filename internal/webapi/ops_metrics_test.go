package webapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/store"
)

func findPromSample(body, metric string, labels ...string) (float64, bool) {
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "#") || !strings.HasPrefix(line, metric) {
			continue
		}
		rest := strings.TrimPrefix(line, metric)
		if !strings.HasPrefix(rest, " ") && !strings.HasPrefix(rest, "{") {
			continue
		}
		matchLabels := true
		for _, label := range labels {
			if !strings.Contains(rest[:strings.LastIndex(rest, " ")+1], label) {
				matchLabels = false
			}
		}
		if !matchLabels {
			continue
		}
		idx := strings.LastIndex(rest, " ")
		v, err := strconv.ParseFloat(strings.TrimSpace(rest[idx+1:]), 64)
		if err == nil {
			return v, true
		}
	}
	return 0, false
}

func TestMetricsAuthFormatHealthAndCollectionFailure(t *testing.T) {
	dataDir, mailDir, backupDir := t.TempDir(), t.TempDir(), t.TempDir()
	certTime := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	cfg := config.Config{
		AdminTokens:     []string{"metrics-token"},
		DataDir:         dataDir,
		MaildirRoot:     mailDir,
		BackupDir:       backupDir,
		TLSCertNotAfter: certTime,
	}
	sess := newSessions()
	s := &Server{cfg: cfg, mail: nil, backups: &backup.Service{Dir: backupDir}, sess: sess}
	h := s.Handler()

	for _, token := range []string{"", "wrong-token"} {
		req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q /metrics status = %d, want 401", token, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer metrics-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain; version=0.0.4") {
		t.Fatalf("metrics status/content-type = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	for _, want := range []string{
		"# HELP mailgo_outbound_queue_metrics_success", "# TYPE mailgo_disk_free_bytes gauge",
		`mailgo_disk_free_bytes{dir="data"}`, `mailgo_disk_free_percent{dir="maildir"}`,
		`mailgo_disk_collection_success{dir="backup"} 1`, `mailgo_tls_cert_configured 1`,
		`mailgo_backup_last_run_state{state="unknown"} 1`, `mailgo_backup_upload_state{state="unknown"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("metrics missing %q:\n%s", want, body)
		}
	}
	if _, ok := findPromSample(body, "mailgo_outbound_queue_pending"); ok {
		t.Fatalf("queue failure was disguised as pending=0:\n%s", body)
	}
	if got, ok := findPromSample(body, "mailgo_tls_cert_not_after_timestamp_seconds"); !ok || got != float64(certTime.Unix()) {
		t.Fatalf("cert timestamp = %v %v, want %d", got, ok, certTime.Unix())
	}

	health := httptest.NewRecorder()
	h.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || health.Body.String() != "ok" {
		t.Fatalf("/healthz changed: %d %q", health.Code, health.Body.String())
	}

	nonAdminCookie := sess.create("user@example.com", "user@example.com", false)
	adminCookie := sess.create("admin@example.com", "admin@example.com", true)
	for _, tc := range []struct {
		cookie string
		want   int
	}{{nonAdminCookie, http.StatusForbidden}, {adminCookie, http.StatusOK}} {
		rq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
		rq.AddCookie(&http.Cookie{Name: "session", Value: tc.cookie})
		rs := httptest.NewRecorder()
		h.ServeHTTP(rs, rq)
		if rs.Code != tc.want {
			t.Fatalf("session metrics status = %d, want %d", rs.Code, tc.want)
		}
	}

	// Missing Maildir directory fails collection explicitly rather than reporting 0 free.
	cfg.MaildirRoot = filepathJoinMissing(mailDir)
	s2 := &Server{cfg: cfg, backups: &backup.Service{Dir: backupDir}, sess: newSessions()}
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req2.Header.Set("Authorization", "Bearer metrics-token")
	s2.Handler().ServeHTTP(rec2, req2)
	if v, ok := findPromSample(rec2.Body.String(), "mailgo_disk_collection_success", `dir="maildir"`); !ok || v != 0 {
		t.Fatalf("failed disk collection success metric = %v %v", v, ok)
	}
	if _, ok := findPromSample(rec2.Body.String(), "mailgo_disk_free_bytes", `dir="maildir"`); ok {
		t.Fatal("failed disk emitted a fake free_bytes value")
	}

	// Unconfigured certificate is explicit and omits NotAfter instead of treating zero as expiry.
	cfg.MaildirRoot = mailDir
	cfg.TLSCertNotAfter = time.Time{}
	s3 := &Server{cfg: cfg, sess: newSessions()}
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req3.Header.Set("Authorization", "Bearer metrics-token")
	s3.Handler().ServeHTTP(rec3, req3)
	if v, ok := findPromSample(rec3.Body.String(), "mailgo_tls_cert_configured"); !ok || v != 0 {
		t.Fatal("unconfigured cert metric missing")
	}
	if _, ok := findPromSample(rec3.Body.String(), "mailgo_tls_cert_not_after_timestamp_seconds"); ok {
		t.Fatal("unconfigured cert emitted NotAfter")
	}
	if v, ok := findPromSample(rec3.Body.String(), "mailgo_backup_status_collection_success"); !ok || v != 0 {
		t.Fatal("unavailable backup status did not report collection success 0")
	}
}

func filepathJoinMissing(parent string) string {
	return parent + string(os.PathSeparator) + "missing-dir"
}

func TestRenderOpsPrometheusBackupUploadAlertStates(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	succAt := now.Add(-time.Hour)
	runAt := now
	snap := opsSnapshot{
		QueueOK: true, Queue: store.OutboundQueueMetrics{Pending: 100, OldestWaitSeconds: 2000, Failed: 3},
		Disks:          map[string]opsDiskSample{"data": {FreeBytes: 5, TotalBytes: 100, FreePercent: 5, OK: true}},
		CertConfigured: true, CertNotAfter: now.Add(-time.Hour),
		BackupOK: true,
		Backup: backup.BackupOpsStatus{
			LastRunTrigger: "scheduled", LastRunState: backup.OpsRunFailed, LastRunAt: &runAt,
			LastSuccessAt: &succAt, LastUploadState: backup.OpsUploadTimeout,
		},
	}
	states := computeOpsAlertStates(opsAlertTestConfig(), snap, now)
	out := renderOpsPrometheus(opsAlertTestConfig(), snap, states)
	for _, want := range []string{
		`mailgo_outbound_queue_pending 100`, `mailgo_outbound_queue_failed 3`,
		`mailgo_disk_free_bytes{dir="data"} 5`, `mailgo_disk_free_percent{dir="data"} 5`,
		`mailgo_disk_collection_success{dir="maildir"} 0`,
		`mailgo_backup_last_run_state{state="failed"} 1`, `mailgo_backup_last_run_state{state="success"} 0`,
		`mailgo_backup_last_run_trigger{trigger="scheduled"} 1`,
		`mailgo_backup_last_success_timestamp_seconds ` + strconv.FormatInt(succAt.Unix(), 10),
		`mailgo_backup_upload_state{state="timeout"} 1`, `mailgo_backup_upload_state{state="failed"} 0`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered metrics missing %q:\n%s", want, out)
		}
	}
	for _, check := range opsCheckOrder {
		if v, ok := findPromSample(out, "mailgo_alert_state", `check="`+check+`"`, `state="`+states[check]+`"`); !ok || v != 1 {
			t.Fatalf("alert state sample for %s (%s) = %v %v", check, states[check], v, ok)
		}
	}
}

func TestMetricsHonorsAdminIPAndTrustedProxyRules(t *testing.T) {
	allowed := netip.MustParsePrefix("10.0.0.0/8")
	trustedProxy := netip.MustParsePrefix("127.0.0.0/8")
	cfg := config.Config{
		AdminTokens:    []string{"tok"},
		AdminAllowIPs:  []netip.Prefix{allowed},
		TrustedProxies: []netip.Prefix{trustedProxy},
		DataDir:        t.TempDir(), MaildirRoot: t.TempDir(), BackupDir: t.TempDir(),
	}
	h := (&Server{cfg: cfg, sess: newSessions()}).Handler()

	cases := []struct {
		name   string
		remote string
		realIP string
		token  string
		want   int
	}{
		{"direct allowed", "10.1.2.3:1234", "", "tok", http.StatusOK},
		{"direct blocked despite forwarded header", "192.0.2.10:1234", "10.1.2.3", "tok", http.StatusForbidden},
		{"trusted proxy uses real client IP", "127.0.0.1:1234", "10.9.8.7", "tok", http.StatusOK},
		{"trusted proxy real client blocked", "127.0.0.1:1234", "192.0.2.44", "tok", http.StatusForbidden},
		{"no token from allowed IP blocked", "10.1.2.3:1234", "", "", http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
			req.RemoteAddr = tc.remote
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func opsAlertTestConfig() config.Config {
	return config.Config{
		OpsAlertsEnabled: true, OpsAlertQueuePending: 100, OpsAlertQueueOldest: 30 * time.Minute,
		OpsAlertDiskFreePercent: 10, OpsAlertCertDays: 14, OpsAlertBackupFailure: true, OpsAlertCooldown: time.Hour,
	}
}

func TestOpsAlertThresholdBoundariesAndDisabledUnknownStates(t *testing.T) {
	cfg := opsAlertTestConfig()
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	base := func() opsSnapshot {
		return opsSnapshot{
			Queue: store.OutboundQueueMetrics{Pending: 10, OldestWaitSeconds: 120}, QueueOK: true,
			Disks: map[string]opsDiskSample{
				"data": {FreePercent: 50, OK: true}, "maildir": {FreePercent: 50, OK: true}, "backup": {FreePercent: 50, OK: true},
			},
			CertConfigured: true, CertNotAfter: now.Add(30 * 24 * time.Hour),
			Backup: backup.BackupOpsStatus{LastRunState: backup.OpsRunSuccess, LastUploadState: backup.OpsUploadSuccess}, BackupOK: true,
		}
	}
	if got := computeOpsAlertStates(cfg, base(), now); got["queue"] != alertStateNormal || got["disk"] != alertStateNormal ||
		got["certificate"] != alertStateNormal || got["backup"] != alertStateNormal || got["backup_upload"] != alertStateNormal {
		t.Fatalf("baseline states = %v", got)
	}

	s := base()
	s.Queue.Pending = 99
	s.Queue.OldestWaitSeconds = 1799
	if computeOpsAlertStates(cfg, s, now)["queue"] != alertStateNormal {
		t.Fatal("queue below thresholds fired")
	}
	s.Queue.Pending = 100
	if computeOpsAlertStates(cfg, s, now)["queue"] != alertStateFiring {
		t.Fatal("queue pending at exact threshold did not fire")
	}
	s = base()
	s.Queue.OldestWaitSeconds = 1800
	if computeOpsAlertStates(cfg, s, now)["queue"] != alertStateFiring {
		t.Fatal("queue age at exact threshold did not fire")
	}
	s = base()
	s.Queue.Pending = 99
	s.Queue.OldestWaitSeconds = 1799
	s.QueueOK = false
	if computeOpsAlertStates(cfg, s, now)["queue"] != alertStateUnknown {
		t.Fatal("queue query failure should be unknown")
	}
	cfgDis := cfg
	cfgDis.OpsAlertQueuePending = 0
	cfgDis.OpsAlertQueueOldest = 0
	if computeOpsAlertStates(cfgDis, s, now)["queue"] != alertStateDisabled {
		t.Fatal("queue thresholds <=0 should be disabled")
	}

	s = base()
	s.Disks["backup"] = opsDiskSample{FreePercent: 10, OK: true}
	if computeOpsAlertStates(cfg, s, now)["disk"] != alertStateFiring {
		t.Fatal("disk at exact free percent threshold did not fire")
	}
	s.Disks["backup"] = opsDiskSample{FreePercent: 10.01, OK: true}
	s.Disks["data"] = opsDiskSample{}
	if computeOpsAlertStates(cfg, s, now)["disk"] != alertStateUnknown {
		t.Fatal("disk failure should be unknown when no directory is low")
	}
	s.Disks["maildir"] = opsDiskSample{FreePercent: 5, OK: true}
	if computeOpsAlertStates(cfg, s, now)["disk"] != alertStateFiring {
		t.Fatal("known low disk should fire even if another disk is unavailable")
	}

	s = base()
	cfgNoCert := cfg
	cfgNoCert.TLSCertNotAfter = time.Time{} // only alerts cfg flag matters via snapshot
	s.CertConfigured = false
	if computeOpsAlertStates(cfgNoCert, s, now)["certificate"] != alertStateDisabled {
		t.Fatal("unconfigured certificate must be disabled, not expired")
	}
	s = base()
	s.CertNotAfter = now.Add(14 * 24 * time.Hour)
	if computeOpsAlertStates(cfg, s, now)["certificate"] != alertStateFiring {
		t.Fatal("certificate at exact expiry window did not fire")
	}
	s.CertNotAfter = now.Add(14*24*time.Hour + time.Second)
	if computeOpsAlertStates(cfg, s, now)["certificate"] != alertStateNormal {
		t.Fatal("certificate just outside expiry window fired")
	}
	s.CertNotAfter = now.Add(-time.Hour)
	if computeOpsAlertStates(cfg, s, now)["certificate"] != alertStateFiring {
		t.Fatal("expired certificate did not fire")
	}

	s = base()
	s.Backup = backup.BackupOpsStatus{LastUploadState: backup.OpsUploadDisabled}
	s.BackupOK = true
	if got := computeOpsAlertStates(cfg, s, now); got["backup"] != alertStateUnknown || got["backup_upload"] != alertStateNormal {
		t.Fatalf("never-run backup vs disabled upload states = %v", got)
	}
	s.Backup.LastRunState = backup.OpsRunFailed
	s.Backup.LastUploadState = backup.OpsUploadTimeout
	if got := computeOpsAlertStates(cfg, s, now); got["backup"] != alertStateFiring || got["backup_upload"] != alertStateFiring {
		t.Fatalf("backup/upload failure states = %v", got)
	}
	cfgOff := cfg
	cfgOff.OpsAlertBackupFailure = false
	if got := computeOpsAlertStates(cfgOff, s, now); got["backup"] != alertStateDisabled || got["backup_upload"] != alertStateDisabled {
		t.Fatalf("backup failure alert disabled states = %v", got)
	}
	cfgMasterOff := cfg
	cfgMasterOff.OpsAlertsEnabled = false
	for _, st := range computeOpsAlertStates(cfgMasterOff, s, now) {
		if st != alertStateDisabled {
			t.Fatalf("master-disabled alerts should all be disabled: %v", st)
		}
	}
}

type fakeSendResult struct {
	dispatched bool
	err        error
}

type fakeOpsSender struct {
	mu        sync.Mutex
	calls     []opsAlertNotification
	noChannel bool
	attempts  int
	results   []fakeSendResult
}

func (f *fakeOpsSender) SendOps(_ context.Context, event, title, body string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.attempts++
	if f.noChannel {
		return false, nil
	}
	if len(f.results) > 0 {
		res := f.results[0]
		f.results = f.results[1:]
		if !res.dispatched {
			return false, res.err
		}
		f.calls = append(f.calls, opsAlertNotification{event: event, title: title, body: body})
		return true, res.err
	}
	f.calls = append(f.calls, opsAlertNotification{event: event, title: title, body: body})
	return true, nil
}

func (f *fakeOpsSender) snapshot() []opsAlertNotification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]opsAlertNotification(nil), f.calls...)
}

func TestOpsAlertCooldownRecoveryAndNoSensitiveContent(t *testing.T) {
	cfg := opsAlertTestConfig()
	cfg.OpsAlertQueueOldest = 0
	cfg.OpsAlertDiskFreePercent = 0
	cfg.OpsAlertCertDays = 0
	cfg.OpsAlertBackupFailure = false
	cfg.OpsAlertCooldown = time.Hour
	sender := &fakeOpsSender{}
	r := newOpsAlertRunner(cfg, sender, nil)
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	snap := opsSnapshot{QueueOK: true, Queue: store.OutboundQueueMetrics{Pending: 100}}

	if msgs := r.step(context.Background(), snap, t0); len(msgs) != 1 || msgs[0].event != "ops_alert" {
		t.Fatalf("initial firing messages = %+v", msgs)
	}
	for _, delta := range []time.Duration{time.Minute, 30 * time.Minute, 59*time.Minute + 59*time.Second} {
		if msgs := r.step(context.Background(), snap, t0.Add(delta)); len(msgs) != 0 {
			t.Fatalf("cooldown suppressed message expected at %v, got %+v", delta, msgs)
		}
	}
	if msgs := r.step(context.Background(), snap, t0.Add(time.Hour)); len(msgs) != 1 {
		t.Fatalf("hourly repeat not sent: %+v", msgs)
	}
	// Unknown interval neither repeats nor recovers and retains the notified episode.
	if msgs := r.step(context.Background(), opsSnapshot{QueueOK: false}, t0.Add(61*time.Minute)); len(msgs) != 0 {
		t.Fatalf("unknown state sent messages: %+v", msgs)
	}
	normal := opsSnapshot{QueueOK: true, Queue: store.OutboundQueueMetrics{Pending: 99}}
	if msgs := r.step(context.Background(), normal, t0.Add(62*time.Minute)); len(msgs) != 1 || msgs[0].event != "ops_recovery" {
		t.Fatalf("recovery not sent once: %+v", msgs)
	}
	if msgs := r.step(context.Background(), normal, t0.Add(63*time.Minute)); len(msgs) != 0 {
		t.Fatalf("duplicate recovery sent: %+v", msgs)
	}

	// Re-fire within cooldown after recovery is deduplicated until cooldown expires.
	if msgs := r.step(context.Background(), snap, t0.Add(63*time.Minute)); len(msgs) != 0 {
		t.Fatalf("flapping inside cooldown sent alert: %+v", msgs)
	}
	if msgs := r.step(context.Background(), snap, t0.Add(2*time.Hour)); len(msgs) != 1 {
		t.Fatalf("post-cooldown firing did not re-alert: %+v", msgs)
	}

	// Check all message templates across every category for secrets/paths/config leakage.
	sensitiveCfg := opsAlertTestConfig()
	sensitiveCfg.Hostname = "alice@example.com"
	sensitiveCfg.DataDir = "/abs/path/data"
	sensitiveCfg.MaildirRoot = "https://hook/secret"
	sensitiveCfg.DatabaseURL = "postgres://user:topsecret@db/x"
	sensitiveCfg.AdminToken = "admin-secret-token"
	r2 := newOpsAlertRunner(sensitiveCfg, &fakeOpsSender{}, nil)
	full := opsSnapshot{
		Queue: store.OutboundQueueMetrics{Pending: 100, OldestWaitSeconds: 2000}, QueueOK: true,
		Disks:          map[string]opsDiskSample{"data": {FreePercent: 5, OK: true}},
		CertConfigured: true, CertNotAfter: t0.Add(time.Hour),
		Backup: backup.BackupOpsStatus{LastRunState: backup.OpsRunFailed, LastUploadState: backup.OpsUploadFailed, LastArchive: "/abs/path/backup.zip"}, BackupOK: true,
	}
	msgs := r2.step(context.Background(), full, t0)
	for _, m := range append(msgs, r2.step(context.Background(), opsSnapshot{
		QueueOK: true, Disks: map[string]opsDiskSample{"data": {FreePercent: 50, OK: true}},
		CertConfigured: true, CertNotAfter: t0.Add(30 * 24 * time.Hour), BackupOK: true,
		Backup: backup.BackupOpsStatus{LastRunState: backup.OpsRunSuccess, LastUploadState: backup.OpsUploadSuccess},
	}, t0.Add(2*time.Hour))...) {
		combined := m.event + m.title + m.body
		for _, forbidden := range []string{"alice@example.com", "/abs/path", "smtp secret error", "https://hook/secret", "DATABASE_URL", "topsecret", "admin-secret-token"} {
			if strings.Contains(combined, forbidden) {
				t.Fatalf("alert message leaked %q: %s", forbidden, combined)
			}
		}
	}
	// All-disabled channels do not mark a firing episode delivered, so no false recovery
	// is sent later; enabling a channel delivers the still-active alert immediately.
	senderNoCh := &fakeOpsSender{noChannel: true}
	rNoCh := newOpsAlertRunner(cfg, senderNoCh, nil)
	if msgs := rNoCh.step(context.Background(), snap, t0); len(msgs) != 0 || len(senderNoCh.snapshot()) != 0 {
		t.Fatalf("no-channel runner delivered messages: %+v", msgs)
	}
	if msgs := rNoCh.step(context.Background(), normal, t0.Add(time.Minute)); len(msgs) != 0 {
		t.Fatalf("false recovery after undelivered alert: %+v", msgs)
	}
	senderNoCh.mu.Lock()
	senderNoCh.noChannel = false
	senderNoCh.mu.Unlock()
	if msgs := rNoCh.step(context.Background(), snap, t0.Add(2*time.Minute)); len(msgs) != 1 || msgs[0].event != "ops_alert" {
		t.Fatalf("enabled channel did not receive pending alert: %+v", msgs)
	}

	for _, forbidden := range []string{"alice@example.com", "/abs/path", "smtp secret error", "https://hook/secret"} {
		for _, call := range sender.snapshot() {
			if strings.Contains(call.title+call.body, forbidden) {
				t.Fatalf("sent alert leaked %q", forbidden)
			}
		}
	}
}

func TestOpsMetricsQueuePostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db := newIsolatedBackupSchemaDB(t, ctx, dsn, "opsmetrics")
	backupDir := t.TempDir()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO outbound_queue (sender, recipients, spool_path, done, outcome, created_at) VALUES
		('a@example.com', ARRAY['x@example.net'], 'spool/1', false, 'pending', now() - interval '35 minutes'),
		('a@example.com', ARRAY['x@example.net'], 'spool/2', false, 'retrying', now() - interval '2 minutes'),
		('a@example.com', ARRAY['x@example.net'], 'spool/3', true, 'failed', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		cfg: config.Config{AdminTokens: []string{"tok"}, DataDir: t.TempDir(), MaildirRoot: t.TempDir(), BackupDir: backupDir},
		db:  db, backups: &backup.Service{Dir: backupDir}, sess: newSessions(),
	}
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer tok")
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if v, ok := findPromSample(body, "mailgo_outbound_queue_pending"); !ok || v != 2 {
		t.Fatalf("pending = %v %v, want 2", v, ok)
	}
	if v, ok := findPromSample(body, "mailgo_outbound_queue_failed"); !ok || v != 1 {
		t.Fatalf("failed = %v %v, want 1", v, ok)
	}
	if v, ok := findPromSample(body, "mailgo_outbound_queue_oldest_wait_seconds"); !ok || v < 2090 || v > 2130 {
		t.Fatalf("oldest wait = %v %v, want ~2100", v, ok)
	}
	if v, ok := findPromSample(body, "mailgo_outbound_queue_metrics_success"); !ok || v != 1 {
		t.Fatalf("queue metrics success = %v %v", v, ok)
	}
}

func TestOpsAlertFailedDeliveryRecoveryRetriesAndNoFalseRecovery(t *testing.T) {
	cfg := opsAlertTestConfig()
	cfg.OpsAlertQueueOldest = 0
	cfg.OpsAlertDiskFreePercent = 0
	cfg.OpsAlertCertDays = 0
	cfg.OpsAlertBackupFailure = false
	cfg.OpsAlertCooldown = time.Hour
	t0 := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	firing := opsSnapshot{QueueOK: true, Queue: store.OutboundQueueMetrics{Pending: 100}}
	normal := opsSnapshot{QueueOK: true, Queue: store.OutboundQueueMetrics{Pending: 1}}
	ctx := context.Background()

	sender := &fakeOpsSender{results: []fakeSendResult{
		{dispatched: false, err: errors.New("all channels failed")},
		{dispatched: true, err: errors.New("one channel failed")},
	}}
	r := newOpsAlertRunner(cfg, sender, nil)
	if msgs := r.step(ctx, firing, t0); len(msgs) != 0 || sender.attempts != 1 {
		t.Fatalf("all-failed firing committed state: msgs=%+v attempts=%d", msgs, sender.attempts)
	}
	if msgs := r.step(ctx, firing, t0.Add(time.Minute)); len(msgs) != 1 || sender.attempts != 2 {
		t.Fatalf("retry after all-fail did not deliver: msgs=%+v attempts=%d", msgs, sender.attempts)
	}
	if msgs := r.step(ctx, firing, t0.Add(30*time.Minute)); len(msgs) != 0 {
		t.Fatalf("partial-success alert did not commit cooldown: %+v", msgs)
	}

	senderNever := &fakeOpsSender{results: []fakeSendResult{{dispatched: false, err: errors.New("fail")}}}
	rNever := newOpsAlertRunner(cfg, senderNever, nil)
	if msgs := rNever.step(ctx, firing, t0); len(msgs) != 0 {
		t.Fatalf("failed alert reported delivered: %+v", msgs)
	}
	if msgs := rNever.step(ctx, normal, t0.Add(time.Minute)); len(msgs) != 0 || senderNever.attempts != 1 {
		t.Fatalf("false recovery after never-delivered alert: msgs=%+v attempts=%d", msgs, senderNever.attempts)
	}

	senderRec := &fakeOpsSender{results: []fakeSendResult{
		{dispatched: true},
		{dispatched: false, err: errors.New("recovery all failed")},
		{dispatched: false},
		{dispatched: true},
	}}
	rRec := newOpsAlertRunner(cfg, senderRec, nil)
	if msgs := rRec.step(ctx, firing, t0); len(msgs) != 1 {
		t.Fatalf("initial alert not delivered: %+v", msgs)
	}
	for i, at := range []time.Time{t0.Add(10 * time.Minute), t0.Add(11 * time.Minute)} {
		if msgs := rRec.step(ctx, normal, at); len(msgs) != 0 {
			t.Fatalf("failed recovery %d marked complete: %+v", i, msgs)
		}
	}
	if msgs := rRec.step(ctx, normal, t0.Add(12*time.Minute)); len(msgs) != 1 || msgs[0].event != "ops_recovery" {
		t.Fatalf("successful recovery retry missing: %+v", msgs)
	}
	if msgs := rRec.step(ctx, normal, t0.Add(13*time.Minute)); len(msgs) != 0 || senderRec.attempts != 4 {
		t.Fatalf("recovery repeated after success: msgs=%+v attempts=%d", msgs, senderRec.attempts)
	}
}

type opsStaticExporter struct{}

func (opsStaticExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{"users": {{"email": "ops@example.com"}}}, nil
}

func TestOpsLocalStatusSurvivesQueueBudgetTimeout(t *testing.T) {
	backupDir, dataDir, mailDir := t.TempDir(), t.TempDir(), t.TempDir()
	backupSvc := &backup.Service{Dir: backupDir, Maildir: mailDir, Export: opsStaticExporter{}, AllowPlaintext: true}
	ctx := context.Background()
	if _, err := backupSvc.Create(ctx); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		cfg:     config.Config{DataDir: dataDir, MaildirRoot: mailDir, BackupDir: backupDir},
		backups: backupSvc,
	}
	start := time.Now()
	snap := s.collectOpsSnapshotWithQueue(ctx, 20*time.Millisecond,
		func(qctx context.Context) (store.OutboundQueueMetrics, error) {
			<-qctx.Done()
			return store.OutboundQueueMetrics{}, qctx.Err()
		})
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("queue budget timeout took %v", elapsed)
	}
	if snap.QueueOK || !snap.BackupOK || snap.Backup.LastRunState != backup.OpsRunSuccess {
		t.Fatalf("queue timeout degraded local backup state: %+v", snap)
	}
	for _, dir := range []string{"data", "maildir", "backup"} {
		if !snap.Disks[dir].OK {
			t.Fatalf("disk %s unavailable after queue timeout", dir)
		}
	}
	alertCfg := opsAlertTestConfig()
	states := computeOpsAlertStates(alertCfg, snap, time.Now())
	if states["queue"] != alertStateUnknown || states["backup"] != alertStateNormal || states["backup_upload"] != alertStateNormal {
		t.Fatalf("alert states during queue timeout = %v", states)
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	canceledSnap := s.collectOpsSnapshotWithQueue(canceledCtx, time.Second,
		func(qctx context.Context) (store.OutboundQueueMetrics, error) {
			return store.OutboundQueueMetrics{}, qctx.Err()
		})
	if canceledSnap.BackupOK {
		t.Fatal("local status ignored caller cancellation")
	}
}

func TestRenderUnknownUploadStateHasExactlyOneOneHotValue(t *testing.T) {
	snap := opsSnapshot{BackupOK: true, Backup: backup.BackupOpsStatus{LastUploadState: "corrupt-unknown"}}
	out := renderOpsPrometheus(opsAlertTestConfig(), snap, computeOpsAlertStates(opsAlertTestConfig(), snap, time.Now()))
	count, sum := 0, 0.0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "mailgo_backup_upload_state{") {
			count++
			idx := strings.LastIndex(line, " ")
			v, _ := strconv.ParseFloat(line[idx+1:], 64)
			sum += v
		}
	}
	if count != 5 || sum != 1 {
		t.Fatalf("upload one-hot count=%d sum=%v, want 5 labels sum 1\n%s", count, sum, out)
	}
	if v, ok := findPromSample(out, "mailgo_backup_upload_state", `state="unknown"`); !ok || v != 1 {
		t.Fatalf("unknown upload state value = %v %v, want 1", v, ok)
	}
}
