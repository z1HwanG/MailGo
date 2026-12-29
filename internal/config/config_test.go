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

func TestLoadRejectsInvalidAllowIP(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/mailgo")
	t.Setenv("ADMIN_TOKEN", "tok")
	t.Setenv("ADMIN_ALLOW_IPS", "not-an-ip")
	if _, err := Load(); err == nil {
		t.Fatal("Load should reject invalid ADMIN_ALLOW_IPS")
	}
}
