package webapi

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
)

const (
	alertStateNormal   = "normal"
	alertStateFiring   = "firing"
	alertStateDisabled = "disabled"
	alertStateUnknown  = "unknown"
)

var opsCheckOrder = []string{"queue", "disk", "certificate", "backup", "backup_upload"}

func computeOpsAlertStates(cfg config.Config, snap opsSnapshot, now time.Time) map[string]string {
	out := map[string]string{}
	if !cfg.OpsAlertsEnabled {
		for _, key := range opsCheckOrder {
			out[key] = alertStateDisabled
		}
		return out
	}

	if cfg.OpsAlertQueuePending <= 0 && cfg.OpsAlertQueueOldest <= 0 {
		out["queue"] = alertStateDisabled
	} else if !snap.QueueOK {
		out["queue"] = alertStateUnknown
	} else if (cfg.OpsAlertQueuePending > 0 && snap.Queue.Pending >= cfg.OpsAlertQueuePending) ||
		(cfg.OpsAlertQueueOldest > 0 && snap.Queue.OldestWaitSeconds >= cfg.OpsAlertQueueOldest.Seconds()) {
		out["queue"] = alertStateFiring
	} else {
		out["queue"] = alertStateNormal
	}

	if cfg.OpsAlertDiskFreePercent <= 0 {
		out["disk"] = alertStateDisabled
	} else {
		anyLow, anyFailed := false, false
		for _, dir := range []string{"data", "maildir", "backup"} {
			d, ok := snap.Disks[dir]
			if !ok || !d.OK {
				anyFailed = true
				continue
			}
			if d.FreePercent <= cfg.OpsAlertDiskFreePercent {
				anyLow = true
			}
		}
		switch {
		case anyLow:
			out["disk"] = alertStateFiring
		case anyFailed:
			out["disk"] = alertStateUnknown
		default:
			out["disk"] = alertStateNormal
		}
	}

	if cfg.OpsAlertCertDays <= 0 || !snap.CertConfigured {
		out["certificate"] = alertStateDisabled
	} else if snap.CertNotAfter.IsZero() {
		out["certificate"] = alertStateUnknown
	} else if snap.CertNotAfter.Sub(now) <= time.Duration(cfg.OpsAlertCertDays)*24*time.Hour {
		out["certificate"] = alertStateFiring
	} else {
		out["certificate"] = alertStateNormal
	}

	if !cfg.OpsAlertBackupFailure {
		out["backup"] = alertStateDisabled
		out["backup_upload"] = alertStateDisabled
		return out
	}
	if !snap.BackupOK {
		out["backup"] = alertStateUnknown
		out["backup_upload"] = alertStateUnknown
		return out
	}
	switch snap.Backup.LastRunState {
	case backup.OpsRunFailed:
		out["backup"] = alertStateFiring
	case backup.OpsRunSuccess:
		out["backup"] = alertStateNormal
	default:
		out["backup"] = alertStateUnknown
	}
	switch snap.Backup.LastUploadState {
	case backup.OpsUploadFailed, backup.OpsUploadTimeout:
		out["backup_upload"] = alertStateFiring
	case backup.OpsUploadSuccess, backup.OpsUploadDisabled:
		out["backup_upload"] = alertStateNormal
	default:
		out["backup_upload"] = alertStateUnknown
	}
	return out
}

type opsAlertSender interface {
	SendOps(ctx context.Context, event, title, body string) (dispatched bool, err error)
}

type opsAlertState struct {
	notified  bool
	lastAlert time.Time
}

type opsAlertNotification struct {
	event string
	title string
	body  string
}

type opsAlertPlan struct {
	key      string
	recovery bool
	msg      opsAlertNotification
}

type opsAlertRunner struct {
	cfg     config.Config
	sender  opsAlertSender
	collect func(context.Context) opsSnapshot
	now     func() time.Time

	mu     sync.Mutex
	checks map[string]opsAlertState
}

func newOpsAlertRunner(cfg config.Config, sender opsAlertSender, collect func(context.Context) opsSnapshot) *opsAlertRunner {
	return &opsAlertRunner{cfg: cfg, sender: sender, collect: collect, now: time.Now, checks: make(map[string]opsAlertState, len(opsCheckOrder))}
}

// step plans state transitions without holding the mutex during HTTP delivery, and only
// commits firing/recovery state when at least one enabled channel actually succeeded.
// This avoids false recoveries or suppressed alerts when channels are disabled.
func (r *opsAlertRunner) step(ctx context.Context, snap opsSnapshot, now time.Time) []opsAlertNotification {
	states := computeOpsAlertStates(r.cfg, snap, now)
	cooldown := r.cfg.OpsAlertCooldown
	if cooldown <= 0 {
		cooldown = time.Hour
	}
	var plans []opsAlertPlan
	r.mu.Lock()
	for _, key := range opsCheckOrder {
		st := r.checks[key]
		switch states[key] {
		case alertStateFiring:
			if st.lastAlert.IsZero() || now.Sub(st.lastAlert) >= cooldown {
				plans = append(plans, opsAlertPlan{key: key, msg: r.firingMessage(key, snap, now)})
			}
		case alertStateNormal:
			if st.notified {
				plans = append(plans, opsAlertPlan{key: key, recovery: true, msg: opsAlertNotification{
					event: "ops_recovery",
					title: "MailGO recovery: " + checkDisplayName(key),
					body:  "The " + key + " condition returned to normal.",
				}})
			}
		case alertStateDisabled:
			st.notified = false
		case alertStateUnknown:
			// Unknown collection results neither alert nor clear an existing episode.
		}
		r.checks[key] = st
	}
	r.mu.Unlock()

	var delivered []opsAlertNotification
	for _, plan := range plans {
		if r.sender == nil {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		dispatched, err := r.sender.SendOps(callCtx, plan.msg.event, plan.msg.title, plan.msg.body)
		cancel()
		if err != nil {
			// Fixed redacted log only; never emit endpoint, body, or provider response text.
			log.Printf("ops alert channel delivery failures (partial=%t)", dispatched)
		}
		if !dispatched {
			continue
		}
		delivered = append(delivered, plan.msg)
		r.mu.Lock()
		st := r.checks[plan.key]
		if plan.recovery {
			st.notified = false
		} else {
			st.notified = true
			st.lastAlert = now
		}
		r.checks[plan.key] = st
		r.mu.Unlock()
	}
	return delivered
}

func checkDisplayName(key string) string {
	switch key {
	case "queue":
		return "outbound queue"
	case "disk":
		return "disk space"
	case "certificate":
		return "TLS certificate"
	case "backup":
		return "backup run"
	case "backup_upload":
		return "backup upload"
	default:
		return key
	}
}

func (r *opsAlertRunner) firingMessage(key string, snap opsSnapshot, now time.Time) opsAlertNotification {
	var body string
	switch key {
	case "queue":
		body = fmt.Sprintf("Outbound queue threshold met (pending=%d, oldest_wait_seconds=%d).", snap.Queue.Pending, int64(snap.Queue.OldestWaitSeconds))
	case "disk":
		lowest := 100.0
		for _, d := range snap.Disks {
			if d.OK && d.FreePercent < lowest {
				lowest = d.FreePercent
			}
		}
		body = fmt.Sprintf("A monitored filesystem is below the free-space threshold (lowest_free_percent=%.1f).", lowest)
	case "certificate":
		seconds := int64(snap.CertNotAfter.Sub(now).Seconds())
		body = fmt.Sprintf("The loaded TLS certificate is expired or near expiry (seconds_remaining=%d).", seconds)
	case "backup":
		body = "The latest manual or scheduled backup run failed."
	case "backup_upload":
		body = fmt.Sprintf("The latest backup upload did not succeed (state=%s).", snap.Backup.LastUploadState)
	}
	return opsAlertNotification{event: "ops_alert", title: "MailGO operational alert: " + checkDisplayName(key), body: body}
}

func (r *opsAlertRunner) run(ctx context.Context) {
	if !r.cfg.OpsAlertsEnabled {
		return
	}
	// Network delivery runs only on this background loop, never on HTTP, backup, or worker
	// goroutines; each send is bounded by a 20-second context timeout.
	tick := func() {
		collectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		snap := r.collect(collectCtx)
		cancel()
		r.step(ctx, snap, r.now())
	}
	tick()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick()
		}
	}
}

// StartOpsAlerts runs optional periodic alert evaluation until ctx is canceled. It
// returns immediately when OPS_ALERTS_ENABLED is false.
func (s *Server) StartOpsAlerts(ctx context.Context) {
	if s == nil {
		return
	}
	r := s.opsAlerts
	if r == nil {
		r = newOpsAlertRunner(s.cfg, s.notifier, s.collectOpsSnapshot)
	}
	r.run(ctx)
}
