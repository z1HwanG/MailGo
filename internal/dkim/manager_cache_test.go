package dkim

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"sync"
	"testing"
)

func publicKeyFromSigner(s *Signer) *rsa.PublicKey {
	return &s.key.PublicKey
}

func publicKeyFromPEM(t *testing.T, pemText string) *rsa.PublicKey {
	t.Helper()
	block, _ := pem.Decode([]byte(pemText))
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		if k, e := x509.ParsePKCS1PrivateKey(block.Bytes); e == nil {
			return &k.PublicKey
		}
		t.Fatal(err)
	}
	return &key.(*rsa.PrivateKey).PublicKey
}

func TestInvalidateDuringInFlightLoadDropsStaleSigner(t *testing.T) {
	pem1, _, err := GenerateKey(2048)
	if err != nil {
		t.Fatal(err)
	}
	pem2, _, err := GenerateKey(2048)
	if err != nil {
		t.Fatal(err)
	}
	pemNow := pem1
	var mu sync.Mutex
	started := make(chan struct{})
	release := make(chan struct{})
	first := true
	m := NewManager(nil, func(domain string) (string, string, error) {
		mu.Lock()
		pem := pemNow
		isFirst := first
		first = false
		mu.Unlock()
		if isFirst {
			close(started)
			<-release
		}
		return "mailgo", pem, nil
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		m.signerFor("example.com")
	}()
	<-started

	mu.Lock()
	pemNow = pem2
	mu.Unlock()
	m.Invalidate("example.com")
	close(release)
	<-done

	s := m.signerFor("example.com")
	if s == nil || publicKeyFromSigner(s).N.Cmp(publicKeyFromPEM(t, pem2).N) != 0 {
		t.Fatal("cached signer does not use rebuilt private key")
	}
	wantTXT, _ := PublicKeyFromPEM(pem2)
	if _, pubTXT, err := m.PublicKeyFor("example.com"); err != nil || pubTXT != wantTXT {
		t.Fatalf("PublicKeyFor = %q, %v; want %q", pubTXT, err, wantTXT)
	}
}

func TestInvalidateAfterDeleteAndRecreateMatchesPublicKeyFor(t *testing.T) {
	pem1, _, err := GenerateKey(2048)
	if err != nil {
		t.Fatal(err)
	}
	pem2, _, err := GenerateKey(2048)
	if err != nil {
		t.Fatal(err)
	}
	var pemNow string = pem1
	m := NewManager(nil, func(domain string) (string, string, error) {
		if pemNow == "" {
			return "", "", nil
		}
		return "sel", pemNow, nil
	})
	if m.signerFor("example.com") == nil {
		t.Fatal("initial signer should be cached")
	}

	// Delete domain, then recreate with a different key.
	pemNow = ""
	m.Invalidate("example.com")
	if s := m.signerFor("example.com"); s != nil {
		t.Fatal("deleted domain must not resolve cached signer")
	}
	pemNow = pem2
	m.Invalidate("example.com")

	s := m.signerFor("example.com")
	wantTXT, _ := PublicKeyFromPEM(pem2)
	if s == nil || publicKeyFromSigner(s).N.Cmp(publicKeyFromPEM(t, pem2).N) != 0 {
		t.Fatal("recreated signer key mismatch")
	}
	if _, pubTXT, err := m.PublicKeyFor("example.com"); err != nil || pubTXT != wantTXT {
		t.Fatalf("PublicKeyFor = %q, %v; want %q", pubTXT, err, wantTXT)
	}
}
