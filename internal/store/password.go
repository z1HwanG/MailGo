package store

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	passwordSaltLen    = 16
	passwordKeyLen     = 32
	maxPasswordHashLen = 1024

	// Argon2 requires m >= 8*p, t >= 1 and p >= 1; cap costs to avoid verification DoS.
	maxArgon2Memory  = 256 * 1024 // KiB
	maxArgon2Time    = 10
	maxArgon2Threads = 16
)

type argon2Params struct {
	memory  uint32
	time    uint32
	threads uint8
}

var (
	// currentArgon2Params are used for new PHC hashes and legacy upgrades.
	currentArgon2Params = argon2Params{memory: 64 * 1024, time: 1, threads: 2}
	// legacyArgon2Params stay fixed for legacy three-part hashes independent of currentArgon2Params.
	legacyArgon2Params = argon2Params{memory: 64 * 1024, time: 1, threads: 2}
)

// HashPassword hashes a password with Argon2id and a random 16-byte salt in PHC format.
func HashPassword(pw string) string {
	salt := make([]byte, passwordSaltLen)
	if _, err := rand.Read(salt); err != nil {
		panic("store: generate password salt: " + err.Error())
	}
	return encodePHC(currentArgon2Params, salt, deriveArgon2Key(pw, salt, currentArgon2Params))
}

func deriveArgon2Key(pw string, salt []byte, p argon2Params) []byte {
	return argon2.IDKey([]byte(pw), salt, p.time, p.memory, p.threads, passwordKeyLen)
}

func encodePHC(p argon2Params, salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		p.memory, p.time, p.threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

func verifyPassword(encoded, pw string) bool {
	ok, _ := verifyPasswordAndUpgrade(encoded, pw)
	return ok
}

// verifyPasswordAndUpgrade verifies pw and returns a PHC replacement only for a legacy hash.
func verifyPasswordAndUpgrade(encoded, pw string) (bool, string) {
	parsed, ok := parsePasswordHash(encoded)
	if !ok {
		return false, ""
	}
	got := deriveArgon2Key(pw, parsed.salt, parsed.params)
	if subtle.ConstantTimeCompare(got, parsed.key) != 1 {
		return false, ""
	}
	if !parsed.legacy {
		return true, ""
	}
	if parsed.params == currentArgon2Params {
		return true, encodePHC(currentArgon2Params, parsed.salt, parsed.key)
	}
	salt := make([]byte, passwordSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return true, ""
	}
	return true, encodePHC(currentArgon2Params, salt, deriveArgon2Key(pw, salt, currentArgon2Params))
}

type parsedPasswordHash struct {
	legacy bool
	params argon2Params
	salt   []byte
	key    []byte
}

func parsePasswordHash(encoded string) (parsedPasswordHash, bool) {
	if len(encoded) == 0 || len(encoded) > maxPasswordHashLen {
		return parsedPasswordHash{}, false
	}
	if strings.HasPrefix(encoded, "$") {
		return parsePHC(encoded)
	}
	return parseLegacyHash(encoded)
}

func parseLegacyHash(encoded string) (parsedPasswordHash, bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return parsedPasswordHash{}, false
	}
	salt, ok := decodePasswordPart(parts[1], passwordSaltLen)
	if !ok {
		return parsedPasswordHash{}, false
	}
	key, ok := decodePasswordPart(parts[2], passwordKeyLen)
	if !ok {
		return parsedPasswordHash{}, false
	}
	return parsedPasswordHash{legacy: true, params: legacyArgon2Params, salt: salt, key: key}, true
}

func parsePHC(encoded string) (parsedPasswordHash, bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return parsedPasswordHash{}, false
	}
	params, ok := parsePHCParams(parts[3])
	if !ok {
		return parsedPasswordHash{}, false
	}
	salt, ok := decodePasswordPart(parts[4], passwordSaltLen)
	if !ok {
		return parsedPasswordHash{}, false
	}
	key, ok := decodePasswordPart(parts[5], passwordKeyLen)
	if !ok {
		return parsedPasswordHash{}, false
	}
	return parsedPasswordHash{params: params, salt: salt, key: key}, true
}

func parsePHCParams(raw string) (argon2Params, bool) {
	fields := strings.Split(raw, ",")
	if len(fields) != 3 {
		return argon2Params{}, false
	}
	var p argon2Params
	var seen uint8
	for _, field := range fields {
		if len(field) < 3 || field[1] != '=' {
			return argon2Params{}, false
		}
		n, ok := parsePHCDecimal(field[2:])
		if !ok {
			return argon2Params{}, false
		}
		switch field[0] {
		case 'm':
			if seen&1 != 0 || n > maxArgon2Memory {
				return argon2Params{}, false
			}
			seen |= 1
			p.memory = uint32(n)
		case 't':
			if seen&2 != 0 || n > maxArgon2Time {
				return argon2Params{}, false
			}
			seen |= 2
			p.time = uint32(n)
		case 'p':
			if seen&4 != 0 || n > maxArgon2Threads {
				return argon2Params{}, false
			}
			seen |= 4
			p.threads = uint8(n)
		default:
			return argon2Params{}, false
		}
	}
	if seen != 7 || p.memory < 8 || p.time < 1 || p.threads < 1 || uint64(p.memory) < 8*uint64(p.threads) {
		return argon2Params{}, false
	}
	return p, true
}

func parsePHCDecimal(s string) (uint64, bool) {
	if s == "" || len(s) > 10 || s[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil
}

func decodePasswordPart(encoded string, wantLen int) ([]byte, bool) {
	if len(encoded) != base64.RawStdEncoding.EncodedLen(wantLen) {
		return nil, false
	}
	b, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil || len(b) != wantLen || base64.RawStdEncoding.EncodeToString(b) != encoded {
		return nil, false
	}
	return b, true
}

// upgradePasswordHash writes a verified upgrade only while the account is active and still
// has the original hash, so concurrent password changes are never overwritten. Failures are
// intentionally best-effort and ignored: the valid login is unaffected and a later login
// retries while the legacy hash remains.
func (d *DB) upgradePasswordHash(ctx context.Context, email, oldHash, newHash string) {
	if newHash == "" {
		return
	}
	_, _ = d.Pool.Exec(ctx, `UPDATE users SET password_hash=$3
		WHERE email=$1 AND password_hash=$2 AND status='active'`, email, oldHash, newHash)
}
