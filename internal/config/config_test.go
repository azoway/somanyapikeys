package config

import (
	"strings"
	"testing"
)

func TestEmptyTokensForBootstrap(t *testing.T) {
	t.Setenv("GATEWAY_TOKEN", "")
	t.Setenv("ADMIN_TOKEN", "")
	// Unset so Load sees empty (t.Setenv "" still sets the key on some platforms)
	t.Setenv("GATEWAY_TOKEN", "")
	t.Setenv("ADMIN_TOKEN", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AdminToken != "" || cfg.GatewayToken != "" {
		t.Fatalf("expected empty tokens for bootstrap, admin=%q gw=%q", cfg.AdminToken, cfg.GatewayToken)
	}
	if cfg.EnvAdminSet || cfg.EnvGatewaySet {
		t.Fatalf("expected env not set flags false")
	}
}

func TestRejectInsecureAdminLiteral(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", InsecureAdminToken)
	t.Setenv("GATEWAY_TOKEN", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("expected insecure ADMIN_TOKEN error, got %v", err)
	}
}

func TestRejectInsecureGatewayLiteral(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", "")
	t.Setenv("GATEWAY_TOKEN", InsecureGatewayToken)
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("expected insecure GATEWAY_TOKEN error, got %v", err)
	}
}

func TestExplicitStrongTokens(t *testing.T) {
	t.Setenv("GATEWAY_TOKEN", "sk-gw-explicit-strong-token-xyz")
	t.Setenv("ADMIN_TOKEN", "sk-admin-explicit-strong-token-xyz")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GatewayToken != "sk-gw-explicit-strong-token-xyz" || cfg.AdminToken != "sk-admin-explicit-strong-token-xyz" {
		t.Fatalf("tokens not kept: %+v", cfg)
	}
	if !cfg.EnvAdminSet || !cfg.EnvGatewaySet {
		t.Fatal("expected env set flags")
	}
}

func TestTokensMustDiffer(t *testing.T) {
	t.Setenv("GATEWAY_TOKEN", "same-token-value-xyz")
	t.Setenv("ADMIN_TOKEN", "same-token-value-xyz")
	if _, err := Load(); err == nil {
		t.Fatal("expected different tokens error")
	}
}

func TestAdminTokenStrengthFloor(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", "admin")
	if _, err := Load(); err == nil {
		t.Fatal("short ADMIN_TOKEN must be rejected")
	}
	t.Setenv("ADMIN_TOKEN", strings.Repeat("a", MinAdminTokenLen))
	if _, err := Load(); err != nil {
		t.Fatalf("token at floor should pass: %v", err)
	}
}

func TestTrustedProxiesAndTimeoutDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Fatalf("default trusted proxies = %v", cfg.TrustedProxies)
	}
	if cfg.UpstreamNonStreamTimeout <= 0 || cfg.UpstreamStreamIdleTimeout <= 0 {
		t.Fatalf("upstream timeouts must default non-zero: %v / %v",
			cfg.UpstreamNonStreamTimeout, cfg.UpstreamStreamIdleTimeout)
	}
	if cfg.AdminMaxFailPerMin <= 0 {
		t.Fatalf("admin brake default = %d", cfg.AdminMaxFailPerMin)
	}
}
