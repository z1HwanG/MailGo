package mailauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

type headerField struct {
	name  string
	lower string
	raw   string
	value string
}

func verifyDKIM(ctx context.Context, resolver Resolver, raw []byte) (string, string) {
	fields, body := parseHeaderFields(raw)
	var signatures []headerField
	for _, field := range fields {
		if field.lower == "dkim-signature" {
			signatures = append(signatures, field)
		}
	}
	if len(signatures) == 0 {
		return "none", ""
	}
	sawTemperror := false
	for _, signature := range signatures {
		status, domain := verifyOneDKIM(ctx, resolver, fields, body, signature)
		if status == "pass" {
			return "pass", domain
		}
		if status == "temperror" {
			sawTemperror = true
		}
	}
	if sawTemperror {
		return "temperror", ""
	}
	return "fail", ""
}

func verifyOneDKIM(ctx context.Context, resolver Resolver, fields []headerField, body []byte, signature headerField) (string, string) {
	value := unfoldValue(signature.value)
	tags := parseTags(value)
	if v := tags["v"]; v != "" && v != "1" {
		return "fail", ""
	}
	if strings.ToLower(tags["a"]) != "rsa-sha256" {
		return "fail", ""
	}
	domain := cleanDomain(tags["d"])
	selector := strings.TrimSpace(tags["s"])
	if domain == "" || selector == "" || tags["h"] == "" || tags["bh"] == "" || tags["b"] == "" {
		return "fail", ""
	}
	if q := strings.ToLower(tags["q"]); q != "" && !strings.Contains(q, "dns/txt") {
		return "fail", ""
	}
	headerMode, bodyMode := "simple", "simple"
	if c := strings.ToLower(strings.TrimSpace(tags["c"])); c != "" {
		parts := strings.Split(c, "/")
		headerMode = strings.TrimSpace(parts[0])
		if len(parts) > 1 {
			bodyMode = strings.TrimSpace(parts[1])
		}
	}
	if (headerMode != "simple" && headerMode != "relaxed") || (bodyMode != "simple" && bodyMode != "relaxed") {
		return "fail", ""
	}
	bodyLen := -1
	if rawLen := strings.TrimSpace(tags["l"]); rawLen != "" {
		n, err := strconv.Atoi(rawLen)
		if err != nil || n < 0 {
			return "fail", ""
		}
		bodyLen = n
	}

	publicKey, keyStatus := lookupDKIMKey(ctx, resolver, selector, domain)
	if keyStatus != "ok" {
		return keyStatus, ""
	}
	canonical := canonicalBody(body, bodyMode)
	if bodyLen >= 0 && bodyLen < len(canonical) {
		canonical = canonical[:bodyLen]
	}
	bodyHash := sha256.Sum256(canonical)
	expectedHash, err := base64.StdEncoding.DecodeString(stripWhitespace(tags["bh"]))
	if err != nil || subtle.ConstantTimeCompare(bodyHash[:], expectedHash) != 1 {
		return "fail", ""
	}

	var signingInput strings.Builder
	used := make([]bool, len(fields))
	for _, name := range strings.Split(tags["h"], ":") {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		idx := -1
		for i := len(fields) - 1; i >= 0; i-- {
			if !used[i] && fields[i].lower == name {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		used[idx] = true
		if headerMode == "relaxed" {
			signingInput.WriteString(canonicalHeaderRelaxed(fields[idx].name, fields[idx].value))
		} else {
			signingInput.WriteString(fields[idx].raw)
		}
		signingInput.WriteString("\r\n")
	}
	if headerMode == "relaxed" {
		signingInput.WriteString(canonicalHeaderRelaxed("DKIM-Signature", stripBTag(value)))
	} else {
		signingInput.WriteString(stripBFromRawField(signature.raw))
	}
	digest := sha256.Sum256([]byte(signingInput.String()))
	sigBytes, err := base64.StdEncoding.DecodeString(stripWhitespace(tags["b"]))
	if err != nil {
		return "fail", ""
	}
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], sigBytes); err != nil {
		return "fail", ""
	}
	return "pass", domain
}

func lookupDKIMKey(ctx context.Context, resolver Resolver, selector, domain string) (*rsa.PublicKey, string) {
	name := selector + "._domainkey." + domain
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	records, err := resolver.LookupTXT(lookupCtx, name)
	if err != nil {
		if isNotFound(err) {
			return nil, "permerror"
		}
		return nil, "temperror"
	}
	for _, record := range records {
		tags := parseTags(record)
		if tags["p"] == "" {
			continue
		}
		if k := strings.ToLower(strings.TrimSpace(tags["k"])); k != "" && k != "rsa" {
			continue
		}
		der, err := base64.StdEncoding.DecodeString(stripWhitespace(tags["p"]))
		if err != nil {
			continue
		}
		if parsed, err := x509.ParsePKIXPublicKey(der); err == nil {
			if rsaKey, ok := parsed.(*rsa.PublicKey); ok {
				return rsaKey, "ok"
			}
		}
		if rsaKey, err := x509.ParsePKCS1PublicKey(der); err == nil {
			return rsaKey, "ok"
		}
	}
	return nil, "permerror"
}

func parseHeaderFields(raw []byte) ([]headerField, []byte) {
	headerBlock, body := splitMessage(raw)
	lines := strings.Split(string(headerBlock), "\r\n")
	var fields []headerField
	for _, line := range lines {
		if line == "" {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(fields) > 0 {
			last := &fields[len(fields)-1]
			last.raw += "\r\n" + line
			last.value += "\r\n" + line
			continue
		}
		idx := strings.IndexByte(line, ':')
		if idx <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:idx])
		fields = append(fields, headerField{
			name:  name,
			lower: strings.ToLower(name),
			raw:   line,
			value: line[idx+1:],
		})
	}
	return fields, body
}

func unfoldValue(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "")
	value = strings.ReplaceAll(value, "\r", "")
	value = strings.ReplaceAll(value, "\n", "")
	return value
}

func canonicalHeaderRelaxed(name, value string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	value = strings.Join(strings.Fields(unfoldValue(value)), " ")
	return name + ":" + value
}

func canonicalBody(body []byte, mode string) []byte {
	if len(body) == 0 {
		return nil
	}
	lines := strings.Split(string(body), "\r\n")
	if mode == "relaxed" {
		for i, line := range lines {
			lines[i] = strings.Join(strings.Fields(line), " ")
		}
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return nil
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func stripBTag(value string) string {
	start := 0
	for start < len(value) {
		for start < len(value) && (value[start] == ' ' || value[start] == '\t' || value[start] == '\r' || value[start] == '\n') {
			start++
		}
		if start+1 < len(value) && (value[start] == 'b' || value[start] == 'B') {
			j := start + 1
			for j < len(value) && (value[j] == ' ' || value[j] == '\t') {
				j++
			}
			if j < len(value) && value[j] == '=' {
				valStart := j + 1
				k := valStart
				for k < len(value) && value[k] != ';' {
					k++
				}
				return value[:valStart] + value[k:]
			}
		}
		next := strings.IndexByte(value[start:], ';')
		if next < 0 {
			break
		}
		start += next + 1
	}
	return value
}

func stripBFromRawField(raw string) string {
	idx := strings.IndexByte(raw, ':')
	if idx < 0 {
		return raw
	}
	return raw[:idx+1] + stripBTag(raw[idx+1:])
}

func stripWhitespace(s string) string {
	return strings.Join(strings.Fields(s), "")
}
