package mailauth

import (
	"context"
	"fmt"
	"net"
	"strings"
)

// DNSBLResolver is the DNS subset needed for DNSBL lookups.
type DNSBLResolver interface {
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
}

// CheckDNSBL queries configured zones using absolute names (trailing dot) so
// resolvers do not append local search domains. NXDOMAIN means not listed, and
// any 127.0.0.0/8 answer except provider-error 127.255.255.0/24 is a trusted
// listing. Errors in one zone are recorded while later zones are still tried;
// once the context deadline passes, remaining zones are skipped to fail open.
func CheckDNSBL(ctx context.Context, resolver DNSBLResolver, ip net.IP, zones []string) (string, bool, error) {
	if len(zones) == 0 || resolver == nil {
		return "", false, nil
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return "", false, nil
	}
	var firstErr error
	fail := func(zone string, err error) {
		if firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", zone, err)
		}
	}
	for _, zone := range zones {
		zone = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(zone)), ".")
		if zone == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			fail(zone, err)
			break
		}
		answers, err := resolver.LookupIP(ctx, "ip4", dnsblQueryName(ip, zone))
		if err != nil {
			if !isNotFound(err) {
				fail(zone, err)
				if ctx.Err() != nil {
					break
				}
			}
			continue
		}
		var providerErr, untrusted net.IP
		for _, answer := range answers {
			ip4 := answer.To4()
			if ip4 == nil {
				continue
			}
			if ip4[0] == 127 && !(ip4[1] == 255 && ip4[2] == 255) {
				return zone, true, firstErr
			}
			if ip4[0] == 127 {
				providerErr = ip4
			} else if untrusted == nil {
				untrusted = ip4
			}
		}
		if providerErr != nil {
			fail(zone, fmt.Errorf("provider error response %s", providerErr))
			continue
		}
		if untrusted != nil {
			fail(zone, fmt.Errorf("untrusted answer %s", untrusted))
		}
	}
	return "", false, firstErr
}

func dnsblQueryName(ip net.IP, zone string) string {
	if ip4 := ip.To4(); ip4 != nil {
		return fmt.Sprintf("%d.%d.%d.%d.%s.", ip4[3], ip4[2], ip4[1], ip4[0], zone)
	}
	ip16 := ip.To16()
	out := make([]byte, 0, 64+len(zone)+1)
	for i := len(ip16) - 1; i >= 0; i-- {
		out = append(out, "0123456789abcdef"[ip16[i]&0x0f], '.', "0123456789abcdef"[ip16[i]>>4], '.')
	}
	out = append(out, zone...)
	return string(append(out, '.'))
}
