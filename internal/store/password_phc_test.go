package store

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

const (
	phcTestPassword = "correct-horse-battery-staple"
	phcTestSalt     = "0123456789abcdef"
)

func legacyHashForTest(pw string) string {
	key := argon2.IDKey([]byte(pw), []byte(phcTestSalt), 1, 64*1024, 2, 32)
	return "argon2id$" + base64.RawStdEncoding.EncodeToString([]byte(phcTestSalt)) + "$" + base64.RawStdEncoding.EncodeToString(key)
}

func phcHashForTest(pw string, p argon2Params) string {
	key := deriveArgon2Key(pw, []byte(phcTestSalt), p)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, p.memory, p.time, p.threads,
		base64.RawStdEncoding.EncodeToString([]byte(phcTestSalt)), base64.RawStdEncoding.EncodeToString(key))
}

func TestHashPasswordKeepsLegacyFormat(t *testing.T) {
	h := HashPassword(phcTestPassword)
	parts := strings.Split(h, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		t.Fatal("HashPassword no longer writes the legacy three-part format")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil || len(salt) != passwordSaltLen {
		t.Fatal("legacy salt is not 16-byte raw base64")
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(key) != passwordKeyLen {
		t.Fatal("legacy key is not 32-byte raw base64")
	}
	if !verifyPassword(h, phcTestPassword) || verifyPassword(h, "wrong-password") {
		t.Fatal("legacy hash verification failed")
	}
	if HashPassword(phcTestPassword) == h {
		t.Fatal("two hashes reused the same salt")
	}
}

func TestVerifyPasswordSupportsPHCParameters(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    argon2Params
	}{
		{"custom", argon2Params{memory: 1024, time: 2, threads: 1}},
		{"minimum", argon2Params{memory: 8, time: 1, threads: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := phcHashForTest(phcTestPassword, tc.p)
			if !verifyPassword(raw, phcTestPassword) || verifyPassword(raw, "wrong-password") {
				t.Fatal("parameterized PHC verification failed")
			}
		})
	}
	raw := phcHashForTest(phcTestPassword, argon2Params{memory: 1024, time: 2, threads: 1})
	parts := strings.Split(raw, "$")
	reordered := "$" + parts[1] + "$" + parts[2] + "$p=1,m=1024,t=2$" + parts[4] + "$" + parts[5]
	if !verifyPassword(reordered, phcTestPassword) {
		t.Fatal("reordered PHC parameters were rejected")
	}
}

func TestLegacyHashUsesFixedParameters(t *testing.T) {
	legacy := legacyHashForTest(phcTestPassword)
	parsed, ok := parsePasswordHash(legacy)
	if !ok || parsed.params != legacyArgon2Params {
		t.Fatal("legacy hash did not use the fixed legacy parameters")
	}
	if !verifyPassword(legacy, phcTestPassword) || verifyPassword(legacy, "wrong-password") {
		t.Fatal("legacy verification failed")
	}
}

func TestParsePasswordHashRejectsInvalidValues(t *testing.T) {
	salt := base64.RawStdEncoding.EncodeToString([]byte(phcTestSalt))
	key := base64.RawStdEncoding.EncodeToString(make([]byte, passwordKeyLen))
	badSalt := base64.RawStdEncoding.EncodeToString(make([]byte, passwordSaltLen-1))
	badKey := base64.RawStdEncoding.EncodeToString(make([]byte, passwordKeyLen-1))
	invalid := []string{
		"",
		"argon2id$" + salt,
		"argon2id$" + salt + "$" + key + "$extra",
		"argon2id$" + badSalt + "$" + key,
		"argon2id$" + salt + "$" + badKey,
		"argon2id$***$" + key,
		"argon2i$v=19$m=1024,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=1024,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=20$m=1024,t=2,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=2$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=2,p=1,x=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,m=1024,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=0,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=0,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=7,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=8,t=1,p=2$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=1,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=262145,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=11,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=1,p=17$" + salt + "$" + key,
		"$argon2id$v=19$m=01024,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=+1024,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024, t=1, p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=1024,t=1,p=1$" + salt + "=$" + key,
		"$argon2id$v=19$m=1024,t=1,p=1$" + badSalt + "$" + key,
		"$argon2id$v=19$m=1024,t=1,p=1$" + salt + "$" + badKey,
		"$argon2id$v=19$m=1024,t=1,p=1$" + salt + "$" + key + "$",
		strings.Repeat("a", maxPasswordHashLen+1),
	}
	for i, raw := range invalid {
		if _, ok := parsePasswordHash(raw); ok {
			t.Fatalf("invalid hash case %d was accepted", i)
		}
		if verifyPassword(raw, phcTestPassword) {
			t.Fatalf("invalid hash case %d verified", i)
		}
	}
	if _, ok := parsePHC("$argon2id$v=19$m=262144,t=10,p=16$" + salt + "$" + key); !ok {
		t.Fatal("upper-bound PHC parameters were rejected")
	}
}
