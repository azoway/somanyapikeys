package store

import (
	"context"
	"strings"
	"testing"
)

func TestValidateEndpointURLPrivateBlock(t *testing.T) {
	cases := []struct {
		name    string
		url     string
		allow   bool
		wantErr bool
	}{
		{"localhost", "http://localhost:8080/v1", false, true},
		{"localhost allow-private bypass", "http://localhost:8080/v1", true, false},
		{"dot-local", "http://gateway.local/v1", false, true},
		{"metadata hostname", "http://metadata.google.internal/v1", false, true},
		{"metadata ip", "http://169.254.169.254/v1", false, true},
		{"link-local other", "http://169.254.1.1/v1", false, true},
		{"loopback", "http://127.0.0.1:9999/v1", false, true},
		{"loopback high", "http://127.8.8.8/v1", false, true},
		{"rfc1918 10/8", "http://10.0.0.5/v1", false, true},
		{"rfc1918 172.16/12", "http://172.16.1.1/v1", false, true},
		{"rfc1918 192.168/16", "http://192.168.1.10/v1", false, true},
		{"rfc1918 allow-private bypass", "http://192.168.1.10/v1", true, false},
		{"cgnat 100.64/10", "http://100.64.0.1/v1", false, true},
		{"cgnat upper", "http://100.127.255.254/v1", false, true},
		{"cgnat neighbor allowed", "http://100.128.0.1/v1", false, false},
		{"unspecified", "http://0.0.0.0/v1", false, true},
		// Decimal literal is not a valid hostname for the resolver; DNS
		// failure must fail closed (curl would dial it as 127.0.0.1).
		{"decimal ip literal", "http://2130706433/v1", false, true},
		{"ipv6 mapped loopback", "http://[::ffff:127.0.0.1]/v1", false, true},
		{"ipv6 mapped rfc1918", "http://[::ffff:10.0.0.1]/v1", false, true},
		{"ipv6 loopback", "http://[::1]/v1", false, true},
		{"ipv6 link-local", "http://[fe80::1]/v1", false, true},
		{"ipv6 ula", "http://[fd00::1]/v1", false, true},
		{"benchmark/fake-ip 198.18/15", "http://198.18.0.1/v1", false, true},
		// NXDOMAIN on honest resolvers (fail closed); hijacking resolvers
		// answer from the 198.18/15 fake-IP pool (blocked as special).
		{"dns failure fail-closed", "http://no-such-host.invalid/v1", false, true},
		// Empty label is rejected by the resolver itself — deterministic
		// lookup failure without a network round trip.
		{"dns malformed fail-closed", "http://bad..name/v1", false, true},
		{"public ipv4 literal", "http://8.8.8.8/v1", false, false},
		{"public ipv6 literal", "http://[2606:4700:4700::1111]/v1", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateEndpointURL(context.Background(), tc.url, tc.allow)
			if tc.wantErr && err == nil {
				t.Fatalf("%s: expected rejection, got nil", tc.url)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("%s: unexpected error: %v", tc.url, err)
			}
		})
	}
}

func TestValidateEndpointURLDNSFailureMessage(t *testing.T) {
	_, err := ValidateEndpointURL(context.Background(), "http://bad..name/v1", false)
	if err == nil {
		t.Fatal("expected fail-closed error")
	}
	if !strings.Contains(err.Error(), "cannot resolve host") {
		t.Fatalf("want fail-closed resolver error, got: %v", err)
	}
}

func TestOutboundAddrGuard(t *testing.T) {
	st := &Store{}
	guard := st.OutboundAddrGuard()

	blocked := []string{
		"127.0.0.1:443",
		"10.1.2.3:80",
		"172.16.0.9:8080",
		"192.168.0.2:443",
		"100.64.1.1:443",
		"169.254.169.254:80",
		"0.0.0.0:80",
		"255.255.255.255:80",
		"[::1]:443",
		"[fe80::1]:443",
		"[fd12::1]:443",
		"[::ffff:127.0.0.1]:443",
		"[::ffff:192.168.1.1]:443",
		"[::]:443",
		"not-an-ip:80", // post-resolution address must be an IP literal
	}
	for _, addr := range blocked {
		if err := guard("tcp", addr); err == nil {
			t.Errorf("guard must block %s", addr)
		}
	}

	allowed := []string{
		"8.8.8.8:443",
		"1.1.1.1:80",
		"100.128.0.1:443", // just above CGNAT range
		"[2606:4700:4700::1111]:443",
	}
	for _, addr := range allowed {
		if err := guard("tcp", addr); err != nil {
			t.Errorf("guard must allow %s: %v", addr, err)
		}
	}
}

func TestOutboundAddrGuardAllowPrivateBypass(t *testing.T) {
	st := &Store{}
	st.SetAllowPrivateEndpoints(true)
	guard := st.OutboundAddrGuard()
	for _, addr := range []string{"127.0.0.1:443", "169.254.169.254:80", "[::1]:443"} {
		if err := guard("tcp", addr); err != nil {
			t.Errorf("allow-private guard must allow %s: %v", addr, err)
		}
	}
	// Flag flips are honored by the already-built closure.
	st.SetAllowPrivateEndpoints(false)
	if err := guard("tcp", "127.0.0.1:443"); err == nil {
		t.Error("guard must re-block after allow-private is turned off")
	}
}
