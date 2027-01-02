package webapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/store"
)

type opsDiskSample struct {
	FreeBytes   uint64
	TotalBytes  uint64
	FreePercent float64
	OK          bool
}

type opsSnapshot struct {
	Queue          store.OutboundQueueMetrics
	QueueOK        bool
	Disks          map[string]opsDiskSample
	CertConfigured bool
	CertNotAfter   time.Time
	Backup         backup.BackupOpsStatus
	BackupOK       bool
}

type opsQueueQuery func(context.Context) (store.OutboundQueueMetrics, error)

func (s *Server) collectOpsSnapshot(ctx context.Context) opsSnapshot {
	var query opsQueueQuery
	if s.db != nil {
		query = s.db.OutboundQueueMetrics
	}
	return s.collectOpsSnapshotWithQueue(ctx, 5*time.Second, query)
}

// collectOpsSnapshotWithQueue collects local disk/certificate/backup status using the
// caller context first, then gives only the PostgreSQL query its own short budget. A
// queue timeout therefore cannot expire or contaminate local backup status.
func (s *Server) collectOpsSnapshotWithQueue(ctx context.Context, queueBudget time.Duration, query opsQueueQuery) opsSnapshot {
	notAfter := s.tlsCertNotAfter()
	snap := opsSnapshot{
		Disks:          make(map[string]opsDiskSample, 3),
		CertConfigured: !notAfter.IsZero(),
		CertNotAfter:   notAfter,
	}
	maildirDir := s.cfg.MaildirRoot
	if maildirDir == "" && s.mail != nil {
		maildirDir = s.mail.Root
	}
	backupDir := s.cfg.BackupDir
	if s.backups != nil && s.backups.Dir != "" {
		backupDir = s.backups.Dir
	}
	for _, d := range []struct{ key, path string }{
		{"data", s.cfg.DataDir}, {"maildir", maildirDir}, {"backup", backupDir},
	} {
		total, avail, err := diskUsage(d.path)
		if err == nil && total > 0 && avail <= total {
			snap.Disks[d.key] = opsDiskSample{FreeBytes: avail, TotalBytes: total, FreePercent: float64(avail) / float64(total) * 100, OK: true}
		} else {
			snap.Disks[d.key] = opsDiskSample{}
		}
	}
	if s.backups != nil {
		st, err := s.backups.OpsStatus(ctx)
		if err == nil {
			snap.Backup, snap.BackupOK = st, true
		}
	}
	if query != nil && ctx.Err() == nil {
		if queueBudget <= 0 {
			queueBudget = 5 * time.Second
		}
		qctx, cancel := context.WithTimeout(ctx, queueBudget)
		q, err := query(qctx)
		cancel()
		if err == nil {
			snap.Queue, snap.QueueOK = q, true
		}
	}
	return snap
}

func (s *Server) opsMetrics(w http.ResponseWriter, r *http.Request) {
	snap := s.collectOpsSnapshot(r.Context())
	states := computeOpsAlertStates(s.cfg, snap, time.Now())
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(renderOpsPrometheus(s.cfg, snap, states)))
}

type promSample struct {
	labels string
	value  string
}

func promGauge(b *strings.Builder, name, help string, samples ...promSample) {
	_, _ = b.WriteString("# HELP " + name + " " + help + "\n# TYPE " + name + " gauge\n")
	for _, sample := range samples {
		_, _ = b.WriteString(name)
		if sample.labels != "" {
			_, _ = b.WriteString("{" + sample.labels + "}")
		}
		_, _ = b.WriteString(" " + sample.value + "\n")
	}
}

func promNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func promBool(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func oneHotSamples(labelKey string, states []string, active string) []promSample {
	out := make([]promSample, 0, len(states))
	for _, st := range states {
		out = append(out, promSample{labels: labelKey + `="` + st + `"`, value: promBool(st == active)})
	}
	return out
}

func renderOpsPrometheus(cfg config.Config, snap opsSnapshot, states map[string]string) string {
	var b strings.Builder
	qSamples := []promSample{{value: promBool(snap.QueueOK)}}
	promGauge(&b, "mailgo_outbound_queue_metrics_success", "Whether PostgreSQL queue metrics were collected.", qSamples...)
	if snap.QueueOK {
		promGauge(&b, "mailgo_outbound_queue_pending", "Unfinished outbound queue jobs.",
			promSample{value: promNum(float64(snap.Queue.Pending))})
		promGauge(&b, "mailgo_outbound_queue_oldest_wait_seconds", "Oldest unfinished outbound queue job age in seconds.",
			promSample{value: promNum(snap.Queue.OldestWaitSeconds)})
		promGauge(&b, "mailgo_outbound_queue_failed", "Terminal failed outbound queue jobs.",
			promSample{value: promNum(float64(snap.Queue.Failed))})
	}

	var diskOK []promSample
	for _, dir := range []string{"data", "maildir", "backup"} {
		diskOK = append(diskOK, promSample{labels: `dir="` + dir + `"`, value: promBool(snap.Disks[dir].OK)})
	}
	promGauge(&b, "mailgo_disk_collection_success", "Whether filesystem free-space collection succeeded for the directory.", diskOK...)
	var freeBytes, freePct []promSample
	for _, dir := range []string{"data", "maildir", "backup"} {
		if d, ok := snap.Disks[dir]; ok && d.OK {
			freeBytes = append(freeBytes, promSample{labels: `dir="` + dir + `"`, value: promNum(float64(d.FreeBytes))})
			freePct = append(freePct, promSample{labels: `dir="` + dir + `"`, value: promNum(d.FreePercent)})
		}
	}
	if len(freeBytes) > 0 {
		promGauge(&b, "mailgo_disk_free_bytes", "Available bytes on the filesystem containing the labeled directory.", freeBytes...)
		promGauge(&b, "mailgo_disk_free_percent", "Available percentage of total filesystem bytes for the labeled directory.", freePct...)
	}

	promGauge(&b, "mailgo_tls_cert_configured", "Whether a served leaf TLS certificate is available.",
		promSample{value: promBool(snap.CertConfigured)})
	if snap.CertConfigured {
		promGauge(&b, "mailgo_tls_cert_not_after_timestamp_seconds", "NotAfter of the currently served leaf TLS certificate in Unix seconds.",
			promSample{value: promNum(float64(snap.CertNotAfter.Unix()))})
	}

	promGauge(&b, "mailgo_backup_status_collection_success", "Whether persisted backup status could be read.",
		promSample{value: promBool(snap.BackupOK)})
	runState := backup.OpsRunUnknown
	trigger := snap.Backup.LastRunTrigger
	if trigger != "manual" && trigger != "scheduled" {
		trigger = "unknown"
	}
	if snap.BackupOK {
		switch snap.Backup.LastRunState {
		case backup.OpsRunSuccess:
			runState = backup.OpsRunSuccess
		case backup.OpsRunFailed:
			runState = backup.OpsRunFailed
		}
	}
	promGauge(&b, "mailgo_backup_last_run_state", "Latest backup run outcome for its trigger.",
		oneHotSamples(`state`, []string{backup.OpsRunSuccess, backup.OpsRunFailed, backup.OpsRunUnknown}, runState)...)
	promGauge(&b, "mailgo_backup_last_run_trigger", "Latest backup run trigger (manual, scheduled, or unknown).",
		oneHotSamples(`trigger`, []string{"manual", "scheduled", "unknown"}, trigger)...)

	successKnown := snap.BackupOK && snap.Backup.LastSuccessAt != nil
	promGauge(&b, "mailgo_backup_last_success_known", "Whether a previous successful backup time is recorded.",
		promSample{value: promBool(successKnown)})
	if snap.BackupOK && snap.Backup.LastRunAt != nil {
		promGauge(&b, "mailgo_backup_last_run_timestamp_seconds", "Last backup run completion time in Unix seconds.",
			promSample{value: promNum(float64(snap.Backup.LastRunAt.Unix()))})
	}
	if successKnown {
		promGauge(&b, "mailgo_backup_last_success_timestamp_seconds", "Last successful backup time in Unix seconds.",
			promSample{value: promNum(float64(snap.Backup.LastSuccessAt.Unix()))})
	}
	uploadState := backup.OpsUploadUnknown
	if snap.BackupOK {
		switch snap.Backup.LastUploadState {
		case backup.OpsUploadSuccess, backup.OpsUploadFailed, backup.OpsUploadTimeout, backup.OpsUploadDisabled:
			uploadState = snap.Backup.LastUploadState
		}
	}
	promGauge(&b, "mailgo_backup_upload_state", "Latest backup upload state from persisted summary and sidecar.",
		oneHotSamples(`state`, []string{backup.OpsUploadSuccess, backup.OpsUploadFailed, backup.OpsUploadTimeout, backup.OpsUploadDisabled, backup.OpsUploadUnknown}, uploadState)...)

	var alertSamples []promSample
	for _, check := range opsCheckOrder {
		state := states[check]
		alertSamples = append(alertSamples, promSample{labels: `check="` + check + `",state="` + state + `"`, value: "1"})
	}
	promGauge(&b, "mailgo_alert_state", "Current operational alert condition state per check.", alertSamples...)
	promGauge(&b, "mailgo_alert_threshold_queue_pending", "Pending job alert threshold (<=0 disables).",
		promSample{value: promNum(float64(cfg.OpsAlertQueuePending))})
	promGauge(&b, "mailgo_alert_threshold_queue_oldest_wait_seconds", "Oldest queue age alert threshold in seconds (<=0 disables).",
		promSample{value: promNum(cfg.OpsAlertQueueOldest.Seconds())})
	promGauge(&b, "mailgo_alert_threshold_disk_free_percent", "Low disk free-percent alert threshold (<=0 disables).",
		promSample{value: promNum(cfg.OpsAlertDiskFreePercent)})
	promGauge(&b, "mailgo_alert_threshold_cert_days", "Certificate expiry alert window in days (<=0 disables).",
		promSample{value: promNum(float64(cfg.OpsAlertCertDays))})
	return b.String()
}
