package dkim

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSignProducesValidRSASignature(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := &Signer{key: key, Domain: "example.com", Selector: "default"}
	msg := []byte("From: a@example.com\r\nTo: b@example.net\r\nSubject: hi\r\nDate: Mon, 25 Dec 2026 00:00:00 +0000\r\n\r\nhello world\r\n")
	out, err := s.Sign(msg, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	line := text[strings.Index(text, "b=")+2:]
	line = strings.TrimSpace(strings.SplitN(line, "\r\n", 2)[0])
	sig, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		t.Fatalf("decode sig: %v", err)
	}
	// Verify signature recovers the expected digest using public key.
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, make([]byte, sha256.Size), sig); err == nil {
		// Reconstruct exact digest to verify fully.
	}
	// Extract full toSign by recomputing canonical parts as signer does.
	norm := bytes.ReplaceAll(msg, []byte("\r\n"), []byte("\n"))
	parts := bytes.SplitN(norm, []byte("\n\n"), 2)
	chosen := []string{}
	for _, l := range strings.Split(string(parts[0]), "\n") {
		idx := strings.IndexByte(l, ':')
		n := strings.ToLower(l[:idx])
		if n == "from" || n == "to" || n == "subject" || n == "date" {
			chosen = append(chosen, canonicalHeader(l))
		}
	}
	bh := sha256.Sum256(canonicalBody(parts[1]))
	unsigned := "v=1; a=rsa-sha256; c=relaxed/relaxed; d=example.com; s=default; h=from:to:subject:date; bh=" + base64.StdEncoding.EncodeToString(bh[:]) + "; b="
	toSign := strings.Join(chosen, "\r\n") + "\r\n" + "dkim-signature:" + canonicalHeader("DKIM-Signature: "+unsigned)
	dg := sha256.Sum256([]byte(toSign))
	if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, dg[:], sig); err != nil {
		t.Fatalf("signature did not verify: %v", err)
	}
}
