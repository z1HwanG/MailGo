// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"math"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Config holds all settings for the mail server process.
type Config struct {
	Hostname            string
	DataDir             string
	MaildirRoot         string
	BackupDir           string
	DatabaseURL         string
	HTTPAddr            string
	SMTPAddr            string
	SubmissionAddr      string
	IMAPAddr            string
	IMAPSAddr           string
	TLSCertPath         string
	TLSKeyPath          string
	DKIMKeyPath         string
	DKIMSelector        string
	DKIMDomain          string
	AdminToken          string
	AdminTokens         []string
	AdminAllowIPs       []netip.Prefix
	TrustedProxies      []netip.Prefix
	RelayHost           string
	RelayPort           int
	RelayUsername       string
	RelayPassword       string
	BackupInterval      time.Duration
	BackupKeep          int
	BackupEncryptionKey string
	// BackupAllowPlaintext allows creating plaintext archives without an encryption key.
	BackupAllowPlaintext bool
	BackupUploadCommand  string
	BackupUploadTimeout  time.Duration
	SendLimitPerHour     int

	SMTPMaxConnectionsPerIP  int
	SMTPConnectionsPerMinute int
	IMAPMaxConnectionsPerIP  int
	IMAPConnectionsPerMinute int

	// TLSCertNotAfter is populated from the leaf certificate served by main.
	TLSCertNotAfter         time.Time
	OpsAlertsEnabled        bool
	OpsAlertQueuePending    int
	OpsAlertQueueOldest     time.Duration
	OpsAlertDiskFreePercent float64
	OpsAlertCertDays        int
	OpsAlertBackupFailure   bool
	OpsAlertCooldown        time.Duration

	// DMARCEnforce rejects inbound SMTP mail with a non-empty envelope sender
	// when DMARC alignment fails under p=reject.
	DMARCEnforce bool

	// DNSBLZones lists optional DNSBL zones queried for inbound SMTP client IPs.
	DNSBLZones []string
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	v, err := strconv.Atoi(env(key, strconv.Itoa(fallback)))
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return v, nil
}

// Load reads configuration from environment variables and validates required fields.
func Load() (Config, error) {
	relayPort, err := strconv.Atoi(env("RELAY_PORT", "587"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid RELAY_PORT: %w", err)
	}
	backupInterval, err := time.ParseDuration(env("BACKUP_INTERVAL", "24h"))
	if err != nil || backupInterval < 0 {
		return Config{}, fmt.Errorf("invalid BACKUP_INTERVAL")
	}
	backupKeep, err := strconv.Atoi(env("BACKUP_KEEP", "7"))
	if err != nil || backupKeep < 0 {
		return Config{}, fmt.Errorf("invalid BACKUP_KEEP")
	}
	backupEncryptionKey := env("BACKUP_ENCRYPTION_KEY", "")
	if backupEncryptionKey != "" && len(backupEncryptionKey) < 16 {
		return Config{}, fmt.Errorf("BACKUP_ENCRYPTION_KEY must be at least 16 bytes when set")
	}
	backupAllowPlaintext, err := strconv.ParseBool(env("BACKUP_ALLOW_PLAINTEXT", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid BACKUP_ALLOW_PLAINTEXT")
	}
	backupUploadCommand := env("BACKUP_UPLOAD_COMMAND", "")
	if backupUploadCommand != "" && !filepath.IsAbs(backupUploadCommand) {
		return Config{}, fmt.Errorf("BACKUP_UPLOAD_COMMAND must be an absolute executable path")
	}
	backupUploadTimeout, err := time.ParseDuration(env("BACKUP_UPLOAD_TIMEOUT", "5m"))
	if err != nil || backupUploadTimeout <= 0 {
		return Config{}, fmt.Errorf("invalid BACKUP_UPLOAD_TIMEOUT")
	}
	sendLimit, err := strconv.Atoi(env("SEND_LIMIT_PER_HOUR", "100"))
	if err != nil || sendLimit < 0 {
		return Config{}, fmt.Errorf("invalid SEND_LIMIT_PER_HOUR")
	}
	dmarcEnforce, err := strconv.ParseBool(env("DMARC_ENFORCE", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid DMARC_ENFORCE")
	}
	dnsblZones, err := parseDNSBLZones(env("SMTP_DNSBL_ZONES", ""))
	if err != nil {
		return Config{}, err
	}
	var smtpMaxConnections, smtpConnectionsPerMinute, imapMaxConnections, imapConnectionsPerMinute int
	if smtpMaxConnections, err = envInt("SMTP_MAX_CONNECTIONS_PER_IP", 20); err != nil {
		return Config{}, err
	}
	if smtpConnectionsPerMinute, err = envInt("SMTP_CONNECTIONS_PER_MINUTE", 60); err != nil {
		return Config{}, err
	}
	if imapMaxConnections, err = envInt("IMAP_MAX_CONNECTIONS_PER_IP", 20); err != nil {
		return Config{}, err
	}
	if imapConnectionsPerMinute, err = envInt("IMAP_CONNECTIONS_PER_MINUTE", 60); err != nil {
		return Config{}, err
	}
	queuePendingThreshold, err := strconv.Atoi(env("OPS_ALERT_QUEUE_PENDING", "100"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_QUEUE_PENDING")
	}
	queueOldestThreshold, err := time.ParseDuration(env("OPS_ALERT_QUEUE_OLDEST", "30m"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_QUEUE_OLDEST")
	}
	diskFreeThreshold, err := strconv.ParseFloat(env("OPS_ALERT_DISK_FREE_PERCENT", "10"), 64)
	if err != nil || math.IsNaN(diskFreeThreshold) || math.IsInf(diskFreeThreshold, 0) || diskFreeThreshold > 100 {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_DISK_FREE_PERCENT")
	}
	certDaysThreshold, err := strconv.Atoi(env("OPS_ALERT_CERT_DAYS", "14"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_CERT_DAYS")
	}
	opsAlertsEnabled, err := strconv.ParseBool(env("OPS_ALERTS_ENABLED", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OPS_ALERTS_ENABLED")
	}
	opsAlertBackupFailure, err := strconv.ParseBool(env("OPS_ALERT_BACKUP_FAILURE", "true"))
	if err != nil {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_BACKUP_FAILURE")
	}
	opsAlertCooldown, err := time.ParseDuration(env("OPS_ALERT_COOLDOWN", "1h"))
	if err != nil || opsAlertCooldown <= 0 {
		return Config{}, fmt.Errorf("invalid OPS_ALERT_COOLDOWN")
	}
	adminTokens := splitCSV(env("ADMIN_TOKEN", ""))
	adminAllowIPs, err := parseIPPrefixes(env("ADMIN_ALLOW_IPS", ""))
	if err != nil {
		return Config{}, fmt.Errorf("invalid ADMIN_ALLOW_IPS: %w", err)
	}
	trustedProxies, err := parseIPPrefixes(env("TRUSTED_PROXY_CIDRS", ""))
	if err != nil {
		return Config{}, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS: %w", err)
	}
	cfg := Config{
		Hostname:                env("MAIL_HOSTNAME", "mail.localhost"),
		DataDir:                 env("DATA_DIR", "/data"),
		MaildirRoot:             env("MAILDIR_ROOT", "/data/maildir"),
		BackupDir:               env("BACKUP_DIR", "/data/backups"),
		DatabaseURL:             env("DATABASE_URL", ""),
		HTTPAddr:                env("HTTP_ADDR", ":8080"),
		SMTPAddr:                env("SMTP_ADDR", ":25"),
		SubmissionAddr:          env("SUBMISSION_ADDR", ":587"),
		DMARCEnforce:            dmarcEnforce,
		DNSBLZones:              dnsblZones,
		IMAPAddr:                env("IMAP_ADDR", ":143"),
		IMAPSAddr:               env("IMAPS_ADDR", ":993"),
		TLSCertPath:             env("TLS_CERT_PATH", ""),
		TLSKeyPath:              env("TLS_KEY_PATH", ""),
		DKIMKeyPath:             env("DKIM_PRIVATE_KEY_PATH", ""),
		DKIMSelector:            env("DKIM_SELECTOR", "default"),
		DKIMDomain:              env("DKIM_DOMAIN", ""),
		AdminToken:              env("ADMIN_TOKEN", ""),
		AdminTokens:             adminTokens,
		AdminAllowIPs:           adminAllowIPs,
		TrustedProxies:          trustedProxies,
		RelayHost:               env("RELAY_HOST", ""),
		RelayPort:               relayPort,
		RelayUsername:           env("RELAY_USERNAME", ""),
		RelayPassword:           env("RELAY_PASSWORD", ""),
		BackupInterval:          backupInterval,
		BackupKeep:              backupKeep,
		BackupEncryptionKey:     backupEncryptionKey,
		BackupAllowPlaintext:    backupAllowPlaintext,
		BackupUploadCommand:     backupUploadCommand,
		BackupUploadTimeout:     backupUploadTimeout,
		SendLimitPerHour:        sendLimit,
		OpsAlertsEnabled:        opsAlertsEnabled,
		OpsAlertQueuePending:    queuePendingThreshold,
		OpsAlertQueueOldest:     queueOldestThreshold,
		OpsAlertDiskFreePercent: diskFreeThreshold,
		OpsAlertCertDays:        certDaysThreshold,
		OpsAlertBackupFailure:   opsAlertBackupFailure,
		OpsAlertCooldown:        opsAlertCooldown,

		SMTPMaxConnectionsPerIP:  smtpMaxConnections,
		SMTPConnectionsPerMinute: smtpConnectionsPerMinute,
		IMAPMaxConnectionsPerIP:  imapMaxConnections,
		IMAPConnectionsPerMinute: imapConnectionsPerMinute,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if len(cfg.AdminTokens) == 0 {
		return Config{}, fmt.Errorf("ADMIN_TOKEN is required")
	}
	return cfg, nil
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func parseIPPrefixes(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range splitCSV(raw) {
		if strings.Contains(item, "/") {
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", item, err)
			}
			out = append(out, p)
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", item, err)
		}
		out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return out, nil
}

var dnsblZonePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

func parseDNSBLZones(raw string) ([]string, error) {
	var zones []string
	seen := make(map[string]bool)
	for _, item := range splitCSV(raw) {
		zone := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(item)), ".")
		if len(zone) > 253 || !dnsblZonePattern.MatchString(zone) {
			return nil, fmt.Errorf("invalid SMTP_DNSBL_ZONES")
		}
		if !seen[zone] {
			seen[zone] = true
			zones = append(zones, zone)
		}
	}
	return zones, nil
}
