package store

import "testing"

func TestArgon2PasswordHash(t *testing.T) {
	h := HashPassword("s3cret-pass")
	if !verifyPassword(h, "s3cret-pass") {
		t.Fatal("correct password rejected")
	}
	if verifyPassword(h, "wrong") {
		t.Fatal("wrong password accepted")
	}
}
