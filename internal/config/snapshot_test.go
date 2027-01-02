package config

import (
	"strings"
	"testing"
)

func TestRuntimeSnapshotWhitelistAndSecretGating(t *testing.T) {
	const key = "correct horse battery staple key"
	t.Setenv("MAIL_HOSTNAME", "mail.example.test")
	t.Setenv("TRUSTED_PROXY_CIDRS", "10.0.0.0/8")
	t.Setenv("SMTP_MAX_CONNECTIONS_PER_IP", "7")
	t.Setenv("DMARC_ENFORCE", "true")
	t.Setenv("SMTP_DNSBL_ZONES", "bl.example.test")
	t.Setenv("BACKUP_ENCRYPTION_KEY", key)
	t.Setenv("DATABASE_URL", "postgres://user:db-pass@db/mailgo")
	t.Setenv("ADMIN_TOKEN", "admin-secret-token")
	t.Setenv("RELAY_PASSWORD", "relay-secret")
	t.Setenv("BOOTSTRAP_ADMIN_PASSWORD", "bootstrap-secret")
	t.Setenv("UNLISTED_SECRET", "unlisted-secret-value")
	t.Setenv("MAILGO_TEST_DATABASE_URL", "test-db-secret")

	plain := RuntimeSnapshot(false)
	if plain.Format != RuntimeSnapshotFormat || plain.SecretsIncluded {
		t.Fatalf("plain snapshot metadata = %+v", plain)
	}
	if plain.Values["MAIL_HOSTNAME"] != "mail.example.test" || plain.Values["TRUSTED_PROXY_CIDRS"] != "10.0.0.0/8" || plain.Values["SMTP_MAX_CONNECTIONS_PER_IP"] != "7" || plain.Values["DMARC_ENFORCE"] != "true" || plain.Values["SMTP_DNSBL_ZONES"] != "bl.example.test" {
		t.Fatalf("plain snapshot missing non-secret values: %v", plain.Values)
	}
	for _, excluded := range []string{
		"DATABASE_URL", "ADMIN_TOKEN", "RELAY_PASSWORD", "BOOTSTRAP_ADMIN_PASSWORD",
		"BACKUP_ENCRYPTION_KEY", "UNLISTED_SECRET", "MAILGO_TEST_DATABASE_URL",
	} {
		if _, ok := plain.Values[excluded]; ok {
			t.Fatalf("plain snapshot included %s", excluded)
		}
	}
	plainJSON, err := RuntimeSnapshotJSON(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{key, "plaintext-db-pass", "admin-secret-token", "relay-secret", "bootstrap-secret", "unlisted-secret-value", "test-db-secret"} {
		if strings.Contains(string(plainJSON), secret) {
			t.Fatalf("plain snapshot JSON leaked %q", secret)
		}
	}

	encrypted := RuntimeSnapshot(true)
	if !encrypted.SecretsIncluded {
		t.Fatal("encrypted snapshot should mark secrets included")
	}
	for _, secretKey := range []string{"DATABASE_URL", "ADMIN_TOKEN", "RELAY_PASSWORD", "BOOTSTRAP_ADMIN_PASSWORD"} {
		if encrypted.Values[secretKey] == "" {
			t.Fatalf("encrypted snapshot missing %s", secretKey)
		}
	}
	for _, neverKey := range []string{"BACKUP_ENCRYPTION_KEY", "UNLISTED_SECRET", "MAILGO_TEST_DATABASE_URL"} {
		if _, ok := encrypted.Values[neverKey]; ok {
			t.Fatalf("encrypted snapshot must never include %s", neverKey)
		}
	}
	encryptedJSON, err := RuntimeSnapshotJSON(true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encryptedJSON), key) || strings.Contains(string(encryptedJSON), "unlisted-secret-value") || strings.Contains(string(encryptedJSON), "test-db-secret") {
		t.Fatal("encrypted snapshot JSON leaked the encryption key or unlisted env")
	}
}
