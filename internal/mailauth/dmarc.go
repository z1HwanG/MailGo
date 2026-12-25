package mailauth

import (
	"context"
	"strings"
	"time"
)

func checkDMARC(ctx context.Context, resolver Resolver, fromDomain, spfResult, spfDomain, dkimResult, dkimDomain string) (string, string) {
	if fromDomain == "" {
		return "none", ""
	}
	record, status := findDMARCRecord(ctx, resolver, fromDomain)
	if status != "ok" {
		return status, ""
	}
	tags := parseTags(record)
	policy := strings.ToLower(strings.TrimSpace(tags["p"]))
	switch policy {
	case "none", "quarantine", "reject":
	default:
		return "none", ""
	}
	adkim := strings.ToLower(strings.TrimSpace(tags["adkim"]))
	if adkim != "s" {
		adkim = "r"
	}
	aspf := strings.ToLower(strings.TrimSpace(tags["aspf"]))
	if aspf != "s" {
		aspf = "r"
	}
	spfAligned := spfResult == "pass" && alignedDomain(fromDomain, spfDomain, aspf)
	dkimAligned := dkimResult == "pass" && alignedDomain(fromDomain, dkimDomain, adkim)
	if spfAligned || dkimAligned {
		return "pass", policy
	}
	return "fail", policy
}

func findDMARCRecord(ctx context.Context, resolver Resolver, domain string) (string, string) {
	candidate := cleanDomain(domain)
	for strings.Contains(candidate, ".") {
		lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		records, err := resolver.LookupTXT(lookupCtx, "_dmarc."+candidate)
		cancel()
		if err == nil {
			for _, record := range records {
				if hasVersionTag(record, "v=DMARC1") {
					return strings.TrimSpace(record), "ok"
				}
			}
		} else if !isNotFound(err) {
			return "", "temperror"
		}
		idx := strings.IndexByte(candidate, '.')
		if idx < 0 {
			break
		}
		candidate = candidate[idx+1:]
	}
	return "", "none"
}

func hasVersionTag(record, tag string) bool {
	record = strings.TrimSpace(record)
	if len(record) < len(tag) || !strings.EqualFold(record[:len(tag)], tag) {
		return false
	}
	return len(record) == len(tag) || record[len(tag)] == ';' || record[len(tag)] == ' ' || record[len(tag)] == '\t'
}

func alignedDomain(fromDomain, authDomain, mode string) bool {
	fromDomain = cleanDomain(fromDomain)
	authDomain = cleanDomain(authDomain)
	if fromDomain == "" || authDomain == "" {
		return false
	}
	if fromDomain == authDomain {
		return true
	}
	if mode == "s" {
		return false
	}
	return strings.HasSuffix(fromDomain, "."+authDomain) || strings.HasSuffix(authDomain, "."+fromDomain)
}
