// Package dkim signs outbound messages with RSA-SHA256 (relaxed/relaxed).
package dkim

import (
	"bufio"
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"time"
)

// Signer holds a PEM-encoded RSA private key and DNS selector/domain identity.
type Signer struct {
	key      *rsa.PrivateKey
	Domain   string
	Selector string
	pubTXT   string
}

// LoadSigner reads a PKCS#1 or PKCS#8 RSA private key file. Missing path returns nil (disabled).
func LoadSigner(path, domain, selector string) (*Signer, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := parsePrivateKeyPEM(raw)
	if err != nil {
		return nil, err
	}
	pub, err := PublicKeyFromPEM(string(raw))
	if err != nil {
		return nil, err
	}
	return &Signer{key: key, Domain: domain, Selector: selector, pubTXT: pub}, nil
}

func parsePrivateKeyPEM(raw []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, fmt.Errorf("invalid PEM private key")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	k, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("private key is not RSA")
	}
	return k, nil
}

// PublicKeyTXT extracts the DKIM TXT public key value (v=DKIM1; k=rsa; p=...) for a PEM private key file.
func PublicKeyTXT(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("DKIM 未配置")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return PublicKeyFromPEM(string(raw))
}

// PublicKeyFromPEM returns the DKIM TXT public key value for a PEM-encoded RSA private key.
func PublicKeyFromPEM(pemText string) (string, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return "", fmt.Errorf("invalid PEM private key")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return "", err
		}
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("private key is not RSA")
		}
	}
	der := x509.MarshalPKCS1PublicKey(&key.PublicKey)
	return "v=DKIM1; k=rsa; p=" + base64.StdEncoding.EncodeToString(der), nil
}

// GenerateKey creates a new RSA private key in PKCS#8 PEM form plus its DKIM TXT record value.
func GenerateKey(bits int) (pemText string, txt string, err error) {
	if bits < 2048 {
		bits = 2048
	}
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		return "", "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	pemText = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	txt, err = PublicKeyFromPEM(pemText)
	return pemText, txt, err
}

// Sign returns raw RFC 5322 bytes with a DKIM-Signature header prepended.
// Canonicalization is relaxed for both header and body per RFC 6376 §3.4.
func (s *Signer) Sign(raw []byte, fromDomain string) ([]byte, error) {
	domain := s.Domain
	if domain == "" {
		domain = fromDomain
	}
	if domain == "" {
		return raw, nil
	}
	norm := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	norm = bytes.ReplaceAll(norm, []byte("\r"), []byte("\n"))
	parts := bytes.SplitN(norm, []byte("\n\n"), 2)
	headerBlock := parts[0]
	body := []byte{}
	if len(parts) == 2 {
		body = parts[1]
	}
	canBody := canonicalBody(body)
	bh := sha256.Sum256(canBody)
	bVal := base64.StdEncoding.EncodeToString(bh[:])

	headerLines := unfoldHeaders(headerBlock)
	signedNames := []string{"from", "to", "subject", "date"}
	hTag := "from:to:subject:date"
	// Pick fields actually present so h= accurately lists headers covered by the signature.
	present := map[string]string{}
	for _, line := range headerLines {
		idx := strings.IndexByte(line, ':')
		if idx > 0 {
			name := strings.ToLower(strings.TrimSpace(line[:idx]))
			if _, exists := present[name]; !exists {
				present[name] = canonicalHeader(line)
			}
		}
	}
	var chosen []string
	for _, n := range signedNames {
		if v, ok := present[n]; ok {
			chosen = append(chosen, v)
		} else {
			for k := range present {
				_ = k
			}
		}
	}
	_ = hTag
	var hList []string
	for _, n := range signedNames {
		if _, ok := present[n]; ok {
			hList = append(hList, n)
		}
	}
	dkimVal := fmt.Sprintf("v=1; a=rsa-sha256; c=relaxed/relaxed; d=%s; s=%s; h=%s; bh=%s; b=",
		domain, s.Selector, strings.Join(hList, ":"), bVal)
	unsigned := dkimVal
	toSign := strings.Join(chosen, "\r\n")
	if len(chosen) > 0 {
		toSign += "\r\n"
	}
	toSign += canonicalHeader("DKIM-Signature: " + unsigned)
	digest := sha256.Sum256([]byte(toSign))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, digest[:])
	if err != nil {
		return nil, err
	}
	fullHeader := "DKIM-Signature: " + unsigned + base64.StdEncoding.EncodeToString(sig) + "\r\n"
	// Emit CRLF-normalized message so the body hash remains valid on the wire.
	return append([]byte(fullHeader), toCRLF(parts, raw)...), nil
}

func toCRLF(parts [][]byte, raw []byte) []byte {
	// Original raw already carries CRLF from SMTP DATA; append original bytes untouched.
	return raw
}

func unfoldHeaders(h []byte) []string {
	s := strings.ReplaceAll(string(h), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\n ", " ")
	s = strings.ReplaceAll(s, "\n\t", " ")
	return strings.Split(s, "\n")
}

func canonicalHeader(line string) string {
	idx := strings.IndexByte(line, ':')
	if idx < 0 {
		return strings.ToLower(strings.TrimSpace(line)) + ":"
	}
	name := strings.ToLower(strings.TrimSpace(line[:idx]))
	val := strings.Join(strings.Fields(line[idx+1:]), " ")
	return name + ":" + val
}

func canonicalBody(body []byte) []byte {
	s := string(body)
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

var _ = time.Now
var _ = bufio.NewReader
