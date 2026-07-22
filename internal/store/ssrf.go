package store

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// ValidateEndpointURL checks base URL shape and optional private-network block (SSRF).
func ValidateEndpointURL(raw string, allowPrivate bool) (string, error) {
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
			// Resolve DNS and check all answers
			ips, err := net.LookupIP(host)
			if err == nil {
				for _, ip := range ips {
					if isPrivateOrSpecial(ip) {
						return "", fmt.Errorf("host resolves to private address (%s): %s", ip, host)
					}
				}
			}
		}
	}
	return base, nil
}

func isPrivateOrSpecial(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return true
	}
	// Cloud metadata commonly 169.254.169.254 (link-local, already covered)
	// CGNAT 100.64.0.0/10
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
}
