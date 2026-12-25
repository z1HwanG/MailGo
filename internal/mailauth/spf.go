package mailauth

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
)

const maxSPFLookups = 10

func checkSPF(ctx context.Context, resolver Resolver, remoteIP net.IP, helo, mailFrom string) (string, string) {
	domain := domainOf(mailFrom)
	if domain == "" {
		domain = cleanDomain(helo)
	}
	if domain == "" || remoteIP == nil {
		return "none", domain
	}
	lookups := 0
	result := evalSPF(ctx, resolver, domain, remoteIP, &lookups, 0)
	return result, domain
}

func evalSPF(ctx context.Context, resolver Resolver, domain string, ip net.IP, lookups *int, depth int) string {
	if depth > maxSPFLookups {
		return "permerror"
	}
	record, status := fetchSPFRecord(ctx, resolver, domain)
	if status != "ok" {
		return status
	}
	terms := strings.Fields(record)
	redirect := ""
	for _, term := range terms[1:] {
		lower := strings.ToLower(term)
		if strings.HasPrefix(lower, "redirect=") {
			redirect = strings.TrimSpace(term[len("redirect="):])
			continue
		}
		qualifier := byte('+')
		if len(term) > 0 && strings.ContainsRune("+-~?", rune(term[0])) {
			qualifier = term[0]
			term = term[1:]
		}
		if term == "" {
			continue
		}
		lower = strings.ToLower(term)
		switch {
		case lower == "all":
			return qualifierResult(qualifier)
		case strings.HasPrefix(lower, "ip4:"):
			matched, valid := matchIPMechanism(ip, term[len("ip4:"):], true)
			if !valid {
				return "permerror"
			}
			if matched {
				return qualifierResult(qualifier)
			}
		case strings.HasPrefix(lower, "ip6:"):
			matched, valid := matchIPMechanism(ip, term[len("ip6:"):], false)
			if !valid {
				return "permerror"
			}
			if matched {
				return qualifierResult(qualifier)
			}
		case lower == "a" || strings.HasPrefix(lower, "a:") || strings.HasPrefix(lower, "a/"):
			matched, status := matchAddressMechanism(ctx, resolver, domain, ip, term[1:], lookups)
			if status == "permerror" || status == "temperror" {
				return status
			}
			if matched {
				return qualifierResult(qualifier)
			}
		case lower == "mx" || strings.HasPrefix(lower, "mx:") || strings.HasPrefix(lower, "mx/"):
			matched, status := matchMXMechanism(ctx, resolver, domain, ip, term[2:], lookups)
			if status == "permerror" || status == "temperror" {
				return status
			}
			if matched {
				return qualifierResult(qualifier)
			}
		case strings.HasPrefix(lower, "include:"):
			target := strings.TrimSpace(term[len("include:"):])
			if target == "" || strings.ContainsAny(target, "%{}") {
				continue
			}
			(*lookups)++
			if *lookups > maxSPFLookups {
				return "permerror"
			}
			nested := evalSPF(ctx, resolver, cleanDomain(target), ip, lookups, depth+1)
			switch nested {
			case "pass":
				return qualifierResult(qualifier)
			case "temperror", "permerror":
				return nested
			case "none":
				return "permerror"
			}
		}
	}
	if redirect != "" {
		if strings.ContainsAny(redirect, "%{}") {
			return "neutral"
		}
		(*lookups)++
		if *lookups > maxSPFLookups {
			return "permerror"
		}
		nested := evalSPF(ctx, resolver, cleanDomain(redirect), ip, lookups, depth+1)
		if nested == "none" {
			return "permerror"
		}
		return nested
	}
	return "neutral"
}

func fetchSPFRecord(ctx context.Context, resolver Resolver, domain string) (string, string) {
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	records, err := resolver.LookupTXT(lookupCtx, domain)
	if err != nil {
		if isNotFound(err) {
			return "", "none"
		}
		return "", "temperror"
	}
	var found []string
	for _, record := range records {
		fields := strings.Fields(strings.TrimSpace(record))
		if len(fields) > 0 && strings.EqualFold(fields[0], "v=spf1") {
			found = append(found, strings.TrimSpace(record))
		}
	}
	if len(found) == 0 {
		return "", "none"
	}
	if len(found) > 1 {
		return "", "permerror"
	}
	return found[0], "ok"
}

func qualifierResult(q byte) string {
	switch q {
	case '-':
		return "fail"
	case '~':
		return "softfail"
	case '?':
		return "neutral"
	default:
		return "pass"
	}
}

func matchIPMechanism(ip net.IP, spec string, wantV4 bool) (bool, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return false, false
	}
	if wantV4 && ip.To4() == nil {
		return false, true
	}
	if !wantV4 && ip.To4() != nil {
		return false, true
	}
	if strings.Contains(spec, "/") {
		_, network, err := net.ParseCIDR(spec)
		if err != nil {
			return false, false
		}
		return network.Contains(ip), true
	}
	parsed := net.ParseIP(spec)
	if parsed == nil {
		return false, false
	}
	return parsed.Equal(ip), true
}

func matchAddressMechanism(ctx context.Context, resolver Resolver, currentDomain string, ip net.IP, arg string, lookups *int) (bool, string) {
	target := currentDomain
	cidr := ""
	arg = strings.TrimPrefix(arg, ":")
	if slash := strings.LastIndex(arg, "/"); slash >= 0 {
		cidr = arg[slash+1:]
		arg = arg[:slash]
	}
	if arg != "" {
		target = cleanDomain(arg)
	}
	if target == "" || strings.ContainsAny(target, "%{}") {
		return false, "none"
	}
	(*lookups)++
	if *lookups > maxSPFLookups {
		return false, "permerror"
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, err := resolver.LookupIP(lookupCtx, "ip", target)
	if err != nil {
		if isNotFound(err) {
			return false, "none"
		}
		return false, "temperror"
	}
	for _, candidate := range ips {
		if ipMatchesWithCIDR(ip, candidate, cidr) {
			return true, "ok"
		}
	}
	return false, "ok"
}

func matchMXMechanism(ctx context.Context, resolver Resolver, currentDomain string, ip net.IP, arg string, lookups *int) (bool, string) {
	target := currentDomain
	cidr := ""
	arg = strings.TrimPrefix(arg, ":")
	if slash := strings.LastIndex(arg, "/"); slash >= 0 {
		cidr = arg[slash+1:]
		arg = arg[:slash]
	}
	if arg != "" {
		target = cleanDomain(arg)
	}
	if target == "" || strings.ContainsAny(target, "%{}") {
		return false, "none"
	}
	(*lookups)++
	if *lookups > maxSPFLookups {
		return false, "permerror"
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	mxRecords, err := resolver.LookupMX(lookupCtx, target)
	if err != nil {
		if isNotFound(err) {
			return false, "none"
		}
		return false, "temperror"
	}
	for _, mx := range mxRecords {
		ips, err := resolver.LookupIP(lookupCtx, "ip", cleanDomain(mx.Host))
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return false, "temperror"
		}
		for _, candidate := range ips {
			if ipMatchesWithCIDR(ip, candidate, cidr) {
				return true, "ok"
			}
		}
	}
	return false, "ok"
}

func ipMatchesWithCIDR(ip, candidate net.IP, cidr string) bool {
	if cidr == "" {
		return ip.Equal(candidate)
	}
	prefix, err := strconv.Atoi(cidr)
	if err != nil || prefix < 0 {
		return false
	}
	var network *net.IPNet
	if ip.To4() != nil {
		_, network, err = net.ParseCIDR("0.0.0.0/" + cidr)
	} else {
		_, network, err = net.ParseCIDR("::/" + cidr)
	}
	if err != nil {
		return false
	}
	return network.Contains(candidate)
}

func isNotFound(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsNotFound
	}
	return false
}
