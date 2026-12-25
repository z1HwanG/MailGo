// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all settings for the mail server process.
type Config struct {
	Hostname       string
	DataDir        string
	MaildirRoot    string
	BackupDir      string
	DatabaseURL    string
	RedisURL       string
	HTTPAddr       string
	SMTPAddr       string
	SubmissionAddr string
	IMAPAddr       string
	IMAPSAddr      string
	TLSCertPath    string
	TLSKeyPath     string
	DKIMKeyPath    string
	DKIMSelector   string
	DKIMDomain     string
	AdminToken     string
	RelayHost      string
	RelayPort      int
	RelayUsername  string
	RelayPassword  string
	BackupInterval time.Duration
	BackupKeep     int
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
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
	cfg := Config{
		Hostname:       env("MAIL_HOSTNAME", "mail.localhost"),
		DataDir:        env("DATA_DIR", "/data"),
		MaildirRoot:    env("MAILDIR_ROOT", "/data/maildir"),
		BackupDir:      env("BACKUP_DIR", "/data/backups"),
		DatabaseURL:    env("DATABASE_URL", ""),
		RedisURL:       env("REDIS_URL", ""),
		HTTPAddr:       env("HTTP_ADDR", ":8080"),
		SMTPAddr:       env("SMTP_ADDR", ":25"),
		SubmissionAddr: env("SUBMISSION_ADDR", ":587"),
		IMAPAddr:       env("IMAP_ADDR", ":143"),
		IMAPSAddr:      env("IMAPS_ADDR", ":993"),
		TLSCertPath:    env("TLS_CERT_PATH", ""),
		TLSKeyPath:     env("TLS_KEY_PATH", ""),
		DKIMKeyPath:    env("DKIM_PRIVATE_KEY_PATH", ""),
		DKIMSelector:   env("DKIM_SELECTOR", "default"),
		DKIMDomain:     env("DKIM_DOMAIN", ""),
		AdminToken:     env("ADMIN_TOKEN", ""),
		RelayHost:      env("RELAY_HOST", ""),
		RelayPort:      relayPort,
		RelayUsername:  env("RELAY_USERNAME", ""),
		RelayPassword:  env("RELAY_PASSWORD", ""),
		BackupInterval: backupInterval,
		BackupKeep:     backupKeep,
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	if cfg.AdminToken == "" {
		return Config{}, fmt.Errorf("ADMIN_TOKEN is required")
	}
	return cfg, nil
}
