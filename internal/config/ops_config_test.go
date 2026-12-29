package config

import (
	"testing"
	"time"
)

func TestLoadOpsAlertConfigDefaultsOverridesAndValidation(t *testing.T) {
	for _, key := range []string{
		"OPS_ALERTS_ENABLED", "OPS_ALERT_QUEUE_PENDING", "OPS_ALERT_QUEUE_OLDEST",
		"OPS_ALERT_DISK_FREE_PERCENT", "OPS_ALERT_CERT_DAYS", "OPS_ALERT_BACKUP_FAILURE", "OPS_ALERT_COOLDOWN",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OpsAlertsEnabled || cfg.OpsAlertQueuePending != 100 || cfg.OpsAlertQueueOldest != 30*time.Minute ||
		cfg.OpsAlertDiskFreePercent != 10 || cfg.OpsAlertCertDays != 14 || !cfg.OpsAlertBackupFailure || cfg.OpsAlertCooldown != time.Hour {
		t.Fatalf("unexpected ops alert defaults: %+v", cfg)
	}

	t.Setenv("OPS_ALERTS_ENABLED", "true")
	t.Setenv("OPS_ALERT_QUEUE_PENDING", "0")
	t.Setenv("OPS_ALERT_QUEUE_OLDEST", "45m")
	t.Setenv("OPS_ALERT_DISK_FREE_PERCENT", "12.5")
	t.Setenv("OPS_ALERT_CERT_DAYS", "7")
	t.Setenv("OPS_ALERT_BACKUP_FAILURE", "false")
	t.Setenv("OPS_ALERT_COOLDOWN", "2h")
	t.Setenv("TLS_CERT_PATH", "/run/tls/cert.pem")
	t.Setenv("TLS_KEY_PATH", "/run/tls/key.pem")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OpsAlertsEnabled || cfg.OpsAlertQueuePending != 0 || cfg.OpsAlertQueueOldest != 45*time.Minute ||
		cfg.OpsAlertDiskFreePercent != 12.5 || cfg.OpsAlertCertDays != 7 || cfg.OpsAlertBackupFailure || cfg.OpsAlertCooldown != 2*time.Hour {
		t.Fatalf("custom ops alert config = %+v", cfg)
	}
	snap := RuntimeSnapshot(false)
	if snap.Values["OPS_ALERT_QUEUE_PENDING"] != "0" || snap.Values["OPS_ALERT_DISK_FREE_PERCENT"] != "12.5" || snap.Values["TLS_CERT_PATH"] != "/run/tls/cert.pem" {
		t.Fatalf("snapshot missing non-secret ops settings: %+v", snap.Values)
	}

	for key, bad := range map[string]string{
		"OPS_ALERTS_ENABLED":          "maybe",
		"OPS_ALERT_QUEUE_PENDING":     "ten",
		"OPS_ALERT_QUEUE_OLDEST":      "bad-duration",
		"OPS_ALERT_DISK_FREE_PERCENT": "101",
		"OPS_ALERT_CERT_DAYS":         "many",
		"OPS_ALERT_BACKUP_FAILURE":    "sometimes",
		"OPS_ALERT_COOLDOWN":          "0s",
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("OPS_ALERTS_ENABLED", "true")
			t.Setenv("OPS_ALERT_QUEUE_PENDING", "0")
			t.Setenv("OPS_ALERT_QUEUE_OLDEST", "30m")
			t.Setenv("OPS_ALERT_DISK_FREE_PERCENT", "10")
			t.Setenv("OPS_ALERT_CERT_DAYS", "14")
			t.Setenv("OPS_ALERT_BACKUP_FAILURE", "true")
			t.Setenv("OPS_ALERT_COOLDOWN", "1h")
			t.Setenv(key, bad)
			if _, err := Load(); err == nil {
				t.Fatalf("Load accepted %s=%q", key, bad)
			}
		})
	}
}
