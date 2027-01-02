// Package mailauth verifies inbound SPF, DKIM and DMARC results and annotates messages.
package mailauth

import (
	"bytes"
	"context"
	"net"
	netmail "net/mail"
	"strings"
)

// Resolver is the subset of net.Resolver used by mail authentication checks.
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
}

// Result holds the authentication verdicts for one inbound message.
type Result struct {
	SPF         string `json:"spf"`
	SPFDomain   string `json:"spf_domain,omitempty"`
	DKIM        string `json:"dkim"`
	DKIMDomain  string `json:"dkim_domain,omitempty"`
	DMARC       string `json:"dmarc"`
	DMARCPolicy string `json:"dmarc_policy,omitempty"`
	FromDomain  string `json:"from_domain,omitempty"`
}

// Check runs SPF, DKIM and DMARC checks using the system resolver.
func Check(ctx context.Context, raw []byte, remoteIP net.IP, helo, mailFrom string) Result {
	return CheckWithResolver(ctx, net.DefaultResolver, raw, remoteIP, helo, mailFrom)
}

// CheckWithResolver runs the checks with an injectable DNS resolver.
func CheckWithResolver(ctx context.Context, resolver Resolver, raw []byte, remoteIP net.IP, helo, mailFrom string) Result {
	fromDomain := headerFromDomain(raw)
	spfResult, spfDomain := checkSPF(ctx, resolver, remoteIP, helo, mailFrom)
	dkimResult, dkimDomain := verifyDKIM(ctx, resolver, raw)
	dmarcResult, policy := checkDMARC(ctx, resolver, fromDomain, spfResult, spfDomain, dkimResult, dkimDomain)
	return Result{
		SPF:         spfResult,
		SPFDomain:   spfDomain,
		DKIM:        dkimResult,
		DKIMDomain:  dkimDomain,
		DMARC:       dmarcResult,
		DMARCPolicy: policy,
		FromDomain:  fromDomain,
	}
}

// Header formats the result as an Authentication-Results header value.
func (r Result) Header(hostname string) string {
	host := sanitizeToken(hostname)
	if host == "" {
		host = "mailgo"
	}
	var b strings.Builder
	b.WriteString("Authentication-Results: ")
	b.WriteString(host)
	b.WriteString("; spf=")
	b.WriteString(resultValue(r.SPF))
	if r.SPFDomain != "" {
		b.WriteString(" smtp.mailfrom=")
		b.WriteString(sanitizeToken(r.SPFDomain))
	}
	b.WriteString("; dkim=")
	b.WriteString(resultValue(r.DKIM))
	if r.DKIMDomain != "" {
		b.WriteString(" header.d=")
		b.WriteString(sanitizeToken(r.DKIMDomain))
	}
	b.WriteString("; dmarc=")
	b.WriteString(resultValue(r.DMARC))
	if r.FromDomain != "" {
		b.WriteString(" header.from=")
		b.WriteString(sanitizeToken(r.FromDomain))
	}
	if r.DMARCPolicy != "" {
		b.WriteString(" (p=")
		b.WriteString(strings.ToUpper(sanitizeToken(r.DMARCPolicy)))
		b.WriteString(")")
	}
	return b.String()
}

// Annotate prepends an Authentication-Results header to a raw message.
func Annotate(raw []byte, result Result, hostname string) []byte {
	header := result.Header(hostname)
	if len(raw) == 0 {
		return []byte(header + "\r\n\r\n")
	}
	out := make([]byte, 0, len(header)+2+len(raw))
	out = append(out, header...)
	out = append(out, '\r', '\n')
	out = append(out, raw...)
	return out
}

// Summary returns a compact log-friendly representation.
func (r Result) Summary() string {
	return "spf=" + resultValue(r.SPF) + " dkim=" + resultValue(r.DKIM) + " dmarc=" + resultValue(r.DMARC)
}

// RejectsDMARC reports whether a message with the given envelope sender should
// be rejected for a DMARC alignment failure under p=reject. Empty envelope
// senders (bounces/DSNs) are explicitly allowed.
func (r Result) RejectsDMARC(mailFrom string) bool {
	sender := strings.TrimSpace(mailFrom)
	if sender == "" || sender == "<>" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.DMARC), "fail") &&
		strings.EqualFold(strings.TrimSpace(r.DMARCPolicy), "reject")
}

func resultValue(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "none"
	}
	return sanitizeToken(v)
}

func sanitizeToken(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case strings.ContainsRune(".-_@:", r):
			b.WriteRune(r)
		}
		if b.Len() >= 255 {
			break
		}
	}
	return b.String()
}

func headerFromDomain(raw []byte) string {
	headerBlock, _ := splitMessage(raw)
	if len(headerBlock) == 0 {
		return ""
	}
	msg, err := netmail.ReadMessage(bytes.NewReader(append(headerBlock, '\r', '\n', '\r', '\n')))
	if err != nil {
		return ""
	}
	addrs, err := netmail.ParseAddressList(msg.Header.Get("From"))
	if err != nil || len(addrs) == 0 {
		value := msg.Header.Get("From")
		if i := strings.LastIndex(value, "@"); i >= 0 {
			return cleanDomain(value[i+1:])
		}
		return ""
	}
	return domainOf(addrs[0].Address)
}

func splitMessage(raw []byte) (headerBlock, body []byte) {
	normalized := normalizeCRLF(raw)
	idx := bytes.Index(normalized, []byte("\r\n\r\n"))
	if idx < 0 {
		return normalized, nil
	}
	return normalized[:idx], normalized[idx+4:]
}

func normalizeCRLF(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	out := make([]byte, 0, len(raw)+len(raw)/20)
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '\r':
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++
			}
			out = append(out, '\r', '\n')
		case '\n':
			out = append(out, '\r', '\n')
		default:
			out = append(out, raw[i])
		}
	}
	return out
}

func domainOf(addr string) string {
	addr = strings.TrimSpace(strings.Trim(addr, "<>"))
	if i := strings.LastIndex(addr, "@"); i >= 0 {
		return cleanDomain(addr[i+1:])
	}
	return ""
}

func cleanDomain(domain string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(strings.Trim(domain, "<>"))), ".")
}

func parseTags(value string) map[string]string {
	tags := make(map[string]string)
	for _, part := range strings.Split(value, ";") {
		key, val, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key == "" {
			continue
		}
		tags[key] = strings.TrimSpace(val)
	}
	return tags
}
