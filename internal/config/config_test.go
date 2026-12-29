package config

import "testing"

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

func TestLoadRejectsInvalidAllowIP(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	t.Setenv("ADMIN_ALLOW_IPS", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject invalid ADMIN_ALLOW_IPS")
	}
}
