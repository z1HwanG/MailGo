package store

import (
	"encoding/base64"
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
	return encodePHC(p, []byte(phcTestSalt), deriveArgon2Key(pw, []byte(phcTestSalt), p))
}

func TestHashPasswordUsesPHCFormat(t *testing.T) {
	h := HashPassword(phcTestPassword)
	parts := strings.Split(h, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" || parts[3] != "m=65536,t=1,p=2" {
		t.Fatal("new password hash is not canonical Argon2id PHC")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) != passwordSaltLen {
		t.Fatal("PHC salt is not 16-byte raw base64")
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) != passwordKeyLen {
		t.Fatal("PHC key is not 32-byte raw base64")
	}
	if !verifyPassword(h, phcTestPassword) || verifyPassword(h, "wrong-password") {
		t.Fatal("PHC verification failed")
	}
	if ok, upgraded := verifyPasswordAndUpgrade(h, phcTestPassword); !ok || upgraded != "" {
		t.Fatal("PHC hash requested a repeat upgrade")
	}
	if HashPassword(phcTestPassword) == h {
		t.Fatal("two hashes reused the same salt")
	}
}

func TestVerifyPasswordSupportsDifferentPHCParameters(t *testing.T) {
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
			if ok, upgraded := verifyPasswordAndUpgrade(raw, phcTestPassword); !ok || upgraded != "" {
				t.Fatal("valid PHC hash requested an upgrade")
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

func TestLegacyHashVerifiesAndUpgradesToEquivalentPHC(t *testing.T) {
	legacy := legacyHashForTest(phcTestPassword)
	if !verifyPassword(legacy, phcTestPassword) || verifyPassword(legacy, "wrong-password") {
		t.Fatal("legacy verification failed")
	}
	ok, upgraded := verifyPasswordAndUpgrade(legacy, phcTestPassword)
	if !ok || !strings.HasPrefix(upgraded, "$argon2id$v=19$m=65536,t=1,p=2$") {
		t.Fatal("legacy hash did not produce a PHC upgrade")
	}
	legacyParts, phcParts := strings.Split(legacy, "$"), strings.Split(upgraded, "$")
	if len(phcParts) != 6 || legacyParts[1] != phcParts[4] || legacyParts[2] != phcParts[5] {
		t.Fatal("legacy upgrade did not reuse the verified salt and key")
	}
	if !verifyPassword(upgraded, phcTestPassword) {
		t.Fatal("upgraded PHC hash did not verify")
	}
	if _, up := verifyPasswordAndUpgrade(legacy, "wrong-password"); up != "" {
		t.Fatal("failed legacy verification produced an upgrade")
	}
	if _, up := verifyPasswordAndUpgrade(upgraded, phcTestPassword); up != "" {
		t.Fatal("PHC hash requested a repeat upgrade")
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
