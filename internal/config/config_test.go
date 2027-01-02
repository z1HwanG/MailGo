package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadBackupSecuritySettings(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load defaults: %v", err)
	}
	if cfg.BackupEncryptionKey != "" || cfg.BackupUploadCommand != "" || cfg.BackupUploadTimeout != 5*60_000_000_000 {
		t.Fatalf("backup defaults = key:%q cmd:%q timeout:%v", cfg.BackupEncryptionKey, cfg.BackupUploadCommand, cfg.BackupUploadTimeout)
	}
	const key = "correct horse battery staple key"
	hook := filepath.Join(t.TempDir(), "upload-hook")
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	t.Setenv("BACKUP_UPLOAD_COMMAND", hook)
	t.Setenv("BACKUP_UPLOAD_TIMEOUT", "2m")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load valid backup settings: %v", err)
	}
	if cfg.BackupEncryptionKey != key || cfg.BackupUploadCommand != hook || cfg.BackupUploadTimeout != 2*60*1_000_000_000 {
		t.Fatalf("backup settings = key:%q cmd:%q timeout:%v", cfg.BackupEncryptionKey, cfg.BackupUploadCommand, cfg.BackupUploadTimeout)
	}
	t.Setenv("BACKUP_ENCRYPTION_KEY", "short-key")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "BACKUP_ENCRYPTION_KEY") {
		t.Fatal("Load should reject short BACKUP_ENCRYPTION_KEY")
	}
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	t.Setenv("BACKUP_UPLOAD_COMMAND", "relative/hook")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "BACKUP_UPLOAD_COMMAND") {
		t.Fatal("Load should reject relative BACKUP_UPLOAD_COMMAND")
	}
	t.Setenv("BACKUP_UPLOAD_COMMAND", hook)
	for _, bad := range []string{"0s", "-1m", "not-a-duration"} {
		t.Setenv("BACKUP_UPLOAD_TIMEOUT", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "BACKUP_UPLOAD_TIMEOUT") {
			t.Fatalf("Load should reject BACKUP_UPLOAD_TIMEOUT=%q", bad)
		}
	}
}

func TestLoadBackupAllowPlaintext(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	cfg, err := Load()
	if err != nil || cfg.BackupAllowPlaintext {
		t.Fatalf("BACKUP_ALLOW_PLAINTEXT default = %v err = %v, want false", cfg.BackupAllowPlaintext, err)
	}
	t.Setenv("BACKUP_ALLOW_PLAINTEXT", "true")
	if cfg, err = Load(); err != nil || !cfg.BackupAllowPlaintext {
		t.Fatalf("BACKUP_ALLOW_PLAINTEXT=true: allowed=%v err=%v", cfg.BackupAllowPlaintext, err)
	}
	t.Setenv("BACKUP_ALLOW_PLAINTEXT", "maybe")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "BACKUP_ALLOW_PLAINTEXT") {
		t.Fatal("Load should reject invalid BACKUP_ALLOW_PLAINTEXT")
	}
}

func TestLoadDMARCEnforce(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	t.Setenv("DMARC_ENFORCE", "")
	cfg, err := Load()
	if err != nil || cfg.DMARCEnforce {
		t.Fatalf("DMARC_ENFORCE default = %v err = %v, want false", cfg.DMARCEnforce, err)
	}
	t.Setenv("DMARC_ENFORCE", "true")
	if cfg, err = Load(); err != nil || !cfg.DMARCEnforce {
		t.Fatalf("DMARC_ENFORCE=true: enabled=%v err=%v", cfg.DMARCEnforce, err)
	}
	t.Setenv("DMARC_ENFORCE", "maybe")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DMARC_ENFORCE") {
		t.Fatal("Load should reject invalid DMARC_ENFORCE")
	}
}

func TestLoadSMTPDNSBLZones(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	t.Setenv("SMTP_DNSBL_ZONES", "")
	cfg, err := Load()
	if err != nil || len(cfg.DNSBLZones) != 0 {
		t.Fatalf("SMTP_DNSBL_ZONES default = %v err = %v, want disabled", cfg.DNSBLZones, err)
	}
	t.Setenv("SMTP_DNSBL_ZONES", " BL.Example.Test. , bl2.example.test, bl.example.test ")
	cfg, err = Load()
	if err != nil || len(cfg.DNSBLZones) != 2 || cfg.DNSBLZones[0] != "bl.example.test" || cfg.DNSBLZones[1] != "bl2.example.test" {
		t.Fatalf("SMTP_DNSBL_ZONES parsed = %v err = %v", cfg.DNSBLZones, err)
	}
	for _, bad := range []string{"not a zone", "http://bl.example.test", "bad..zone", "-bad.example.test", "singlelabel"} {
		t.Setenv("SMTP_DNSBL_ZONES", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SMTP_DNSBL_ZONES") {
			t.Fatalf("Load should reject SMTP_DNSBL_ZONES=%q", bad)
		}
	}
}

func TestLoadAdminTokensAndAllowIPs(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "old-token, new-token")
	t.Setenv("ADMIN_ALLOW_IPS", "10.0.0.0/8, 192.0.2.10, 2001:db8::/32")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.AdminTokens) != 2 || cfg.AdminTokens[0] != "old-token" || cfg.AdminTokens[1] != "new-token" {
		t.Fatalf("AdminTokens = %v", cfg.AdminTokens)
	}
	if len(cfg.AdminAllowIPs) != 3 {
		t.Fatalf("AdminAllowIPs = %v, want 3 prefixes", cfg.AdminAllowIPs)
	}
}

func TestLoadTrustedProxyCIDRs(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Fatalf("default TrustedProxies = %v, want empty (direct peer)", cfg.TrustedProxies)
	}
	t.Setenv("TRUSTED_PROXY_CIDRS", "127.0.0.1, 10.0.0.0/8, 2001:db8::/32")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load with trusted proxies: %v", err)
	}
	if len(cfg.TrustedProxies) != 3 {
		t.Fatalf("TrustedProxies = %v, want 3 prefixes", cfg.TrustedProxies)
	}
	t.Setenv("TRUSTED_PROXY_CIDRS", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject invalid TRUSTED_PROXY_CIDRS")
	}
}

func TestLoadSendLimitPerHour(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SendLimitPerHour != 100 {
		t.Fatalf("default SendLimitPerHour = %d, want 100", cfg.SendLimitPerHour)
	}
	t.Setenv("SEND_LIMIT_PER_HOUR", "-1")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject negative SEND_LIMIT_PER_HOUR")
	}
	t.Setenv("SEND_LIMIT_PER_HOUR", "0")
	if cfg, err := Load(); err != nil || cfg.SendLimitPerHour != 0 {
		t.Fatalf("SEND_LIMIT_PER_HOUR=0: cfg=%d err=%v", cfg.SendLimitPerHour, err)
	}
	t.Setenv("SEND_LIMIT_PER_HOUR", "not-a-number")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject non-numeric SEND_LIMIT_PER_HOUR")
	}
}

func TestLoadInboundConnectionLimits(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	for _, key := range []string{"SMTP_MAX_CONNECTIONS_PER_IP", "SMTP_CONNECTIONS_PER_MINUTE", "IMAP_MAX_CONNECTIONS_PER_IP", "IMAP_CONNECTIONS_PER_MINUTE"} {
		t.Setenv(key, "")
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SMTPMaxConnectionsPerIP != 20 || cfg.SMTPConnectionsPerMinute != 60 || cfg.IMAPMaxConnectionsPerIP != 20 || cfg.IMAPConnectionsPerMinute != 60 {
		t.Fatalf("default connection limits = %d/%d SMTP, %d/%d IMAP", cfg.SMTPMaxConnectionsPerIP, cfg.SMTPConnectionsPerMinute, cfg.IMAPMaxConnectionsPerIP, cfg.IMAPConnectionsPerMinute)
	}
	t.Setenv("SMTP_MAX_CONNECTIONS_PER_IP", "0")
	t.Setenv("SMTP_CONNECTIONS_PER_MINUTE", "5")
	t.Setenv("IMAP_MAX_CONNECTIONS_PER_IP", "7")
	t.Setenv("IMAP_CONNECTIONS_PER_MINUTE", "0")
	if cfg, err = Load(); err != nil || cfg.SMTPMaxConnectionsPerIP != 0 || cfg.SMTPConnectionsPerMinute != 5 || cfg.IMAPMaxConnectionsPerIP != 7 || cfg.IMAPConnectionsPerMinute != 0 {
		t.Fatalf("custom connection limits = %d/%d SMTP, %d/%d IMAP err=%v", cfg.SMTPMaxConnectionsPerIP, cfg.SMTPConnectionsPerMinute, cfg.IMAPMaxConnectionsPerIP, cfg.IMAPConnectionsPerMinute, err)
	}
	for _, key := range []string{"SMTP_MAX_CONNECTIONS_PER_IP", "SMTP_CONNECTIONS_PER_MINUTE", "IMAP_MAX_CONNECTIONS_PER_IP", "IMAP_CONNECTIONS_PER_MINUTE"} {
		for _, bad := range []string{"-1", "x"} {
			t.Setenv(key, bad)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("Load should reject %s=%q", key, bad)
			}
		}
		t.Setenv(key, "")
	}
}

func TestLoadRejectsInvalidAllowIP(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	t.Setenv("ADMIN_ALLOW_IPS", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject invalid ADMIN_ALLOW_IPS")
	}
}
