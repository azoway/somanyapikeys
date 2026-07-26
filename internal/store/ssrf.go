package store

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

// dnsValidateTimeout bounds the resolver lookup in ValidateEndpointURL so a
// hanging DNS server cannot block endpoint creation indefinitely.
const dnsValidateTimeout = 5 * time.Second

// ValidateEndpointURL checks base URL shape and optional private-network block (SSRF).
func ValidateEndpointURL(ctx context.Context, raw string, allowPrivate bool) (string, error) {
	base, err := NormalizeBaseURL(raw)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("scheme must be http or https")
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("empty host")
	}
	// Block obvious local names unless private allowed.
	lower := strings.ToLower(host)
	if !allowPrivate {
		if lower == "localhost" || strings.HasSuffix(lower, ".local") || lower == "metadata.google.internal" {
			return "", fmt.Errorf("private/local host not allowed: %s (set ALLOW_PRIVATE_ENDPOINTS=true to override)", host)
		}
		// IP literals
		if ip := net.ParseIP(host); ip != nil {
			if isPrivateOrSpecial(ip) {
				return "", fmt.Errorf("private/link-local IP not allowed: %s", host)
			}
		} else {
			// Resolve DNS and check all answers. Fail CLOSED on resolver errors:
			// an unresolvable name (or a decimal/hex IP literal like 2130706433
			// that ParseIP rejects but dialers may interpret) must not slip past
			// creation-time validation.
			lookupCtx, cancel := context.WithTimeout(ctx, dnsValidateTimeout)
			defer cancel()
			addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
			if err != nil {
				return "", fmt.Errorf("cannot resolve host %q: %v (unresolvable endpoints are rejected; set ALLOW_PRIVATE_ENDPOINTS=true to override)", host, err)
			}
			for _, addr := range addrs {
				ip := addr.IP
				if isPrivateOrSpecial(ip) {
					return "", fmt.Errorf("host resolves to private address (%s): %s", ip, host)
				}
			}
		}
	}
	return base, nil
}

// OutboundAddrGuard returns a net.Dialer.Control-style hook for outbound HTTP:
// given the post-resolution "ip:port", it rejects private/loopback/link-local/
// metadata/special-purpose destinations unless the allow-private flag is on.
// This closes the DNS-rebinding gap left by creation-time-only validation.
func (s *Store) OutboundAddrGuard() func(network, address string) error {
	return func(network, address string) error {
		if s.allowPrivateEndpoints() {
			return nil
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			host = address
		}
		ip := net.ParseIP(host)
		if ip == nil {
			// Control hooks receive resolved addresses; anything else is rejected.
			return fmt.Errorf("outbound dial blocked: unresolved address %q", address)
		}
		if isPrivateOrSpecial(ip) {
			return fmt.Errorf("outbound dial to private/special address blocked: %s (set ALLOW_PRIVATE_ENDPOINTS=true to override)", ip)
		}
		return nil
	}
}

// isPrivateOrSpecial is the single IP classification used by both
// ValidateEndpointURL and OutboundAddrGuard: loopback, RFC1918, CGNAT
// 100.64.0.0/10, link-local 169.254.0.0/16 (incl. metadata 169.254.169.254),
// IPv6 loopback/ULA/link-local, unspecified, multicast, and broadcast.
// net.IP predicates see through IPv4-mapped IPv6 (::ffff:a.b.c.d).
func isPrivateOrSpecial(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// CGNAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// Benchmarking 198.18.0.0/15 (also the fake-IP pool of local
		// DNS-hijacking proxies, so hijacked answers classify as special).
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
			return true
		}
		// Limited broadcast
		if ip4.Equal(net.IPv4bcast) {
			return true
		}
	}
	return false
}
