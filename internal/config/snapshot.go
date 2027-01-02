package config

import (
	"encoding/json"
	"os"
	"time"
)

// RuntimeSnapshotFormat identifies the runtime configuration snapshot written into backups.
const RuntimeSnapshotFormat = "mailgo-runtime-config-v1"

// RuntimeConfigSnapshot is a whitelisted, reference-only view of MailGO environment settings.
// It is never applied automatically during restore.
type RuntimeConfigSnapshot struct {
	Format          string            `json:"format"`
	CapturedAt      time.Time         `json:"captured_at"`
	SecretsIncluded bool              `json:"secrets_included"`
	Values          map[string]string `json:"values"`
	Notes           []string          `json:"notes"`
}

// runtimeSnapshotNonSecretKeys is the strict whitelist of non-secret runtime settings.
var runtimeSnapshotNonSecretKeys = []string{
	"MAIL_HOSTNAME",
	"DATA_DIR",
	"MAILDIR_ROOT",
	"BACKUP_DIR",
	"HTTP_ADDR",
	"SMTP_ADDR",
	"SUBMISSION_ADDR",
	"DMARC_ENFORCE",
	"SMTP_DNSBL_ZONES",
	"IMAP_ADDR",
	"IMAPS_ADDR",
	"TLS_CERT_PATH",
	"TLS_KEY_PATH",
	"DKIM_PRIVATE_KEY_PATH",
	"DKIM_SELECTOR",
	"DKIM_DOMAIN",
	"ADMIN_ALLOW_IPS",
	"TRUSTED_PROXY_CIDRS",
	"RELAY_HOST",
	"RELAY_PORT",
	"RELAY_USERNAME",
	"BACKUP_INTERVAL",
	"BACKUP_KEEP",
	"BACKUP_ALLOW_PLAINTEXT",
	"SEND_LIMIT_PER_HOUR",
	"SMTP_MAX_CONNECTIONS_PER_IP",
	"SMTP_CONNECTIONS_PER_MINUTE",
	"IMAP_MAX_CONNECTIONS_PER_IP",
	"IMAP_CONNECTIONS_PER_MINUTE",
	"BACKUP_UPLOAD_COMMAND",
	"BACKUP_UPLOAD_TIMEOUT",
	"OPS_ALERTS_ENABLED",
	"OPS_ALERT_QUEUE_PENDING",
	"OPS_ALERT_QUEUE_OLDEST",
	"OPS_ALERT_DISK_FREE_PERCENT",
	"OPS_ALERT_CERT_DAYS",
	"OPS_ALERT_BACKUP_FAILURE",
	"OPS_ALERT_COOLDOWN",
	"BOOTSTRAP_ADMIN_EMAIL",
}

// runtimeSnapshotSecretKeys are only included when the archive itself is encrypted.
var runtimeSnapshotSecretKeys = []string{
	"DATABASE_URL",
	"ADMIN_TOKEN",
	"RELAY_PASSWORD",
	"BOOTSTRAP_ADMIN_PASSWORD",
}

// RuntimeSnapshot builds the whitelisted runtime configuration snapshot. The archive
// encryption key (BACKUP_ENCRYPTION_KEY) and any unlisted environment variable are never included.
func RuntimeSnapshot(includeSecrets bool) RuntimeConfigSnapshot {
	values := make(map[string]string)
	for _, key := range runtimeSnapshotNonSecretKeys {
		if value, ok := os.LookupEnv(key); ok && value != "" {
			values[key] = value
		}
	}
	if includeSecrets {
		for _, key := range runtimeSnapshotSecretKeys {
			if value, ok := os.LookupEnv(key); ok && value != "" {
				values[key] = value
			}
		}
	}
	notes := []string{
		"This snapshot is a reference for bare-metal recovery and is never applied automatically by restore.",
		"BACKUP_ENCRYPTION_KEY is never stored in backup archives; keep it offline.",
	}
	if includeSecrets {
		notes = append(notes, "Secret settings are included because this backup archive is encrypted.")
	} else {
		notes = append(notes, "Secret settings are omitted because this backup archive is not encrypted.")
	}
	return RuntimeConfigSnapshot{
		Format:          RuntimeSnapshotFormat,
		CapturedAt:      time.Now().UTC(),
		SecretsIncluded: includeSecrets,
		Values:          values,
		Notes:           notes,
	}
}

// RuntimeSnapshotJSON serializes the whitelisted runtime configuration snapshot.
func RuntimeSnapshotJSON(includeSecrets bool) ([]byte, error) {
	return json.MarshalIndent(RuntimeSnapshot(includeSecrets), "", "  ")
}
