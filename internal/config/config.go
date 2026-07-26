package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Known insecure literals (old templates). Never accepted as real secrets.
const (
	InsecureGatewayToken = "change-me-gateway"
	InsecureAdminToken   = "change-me-admin"
)

// MinAdminTokenLen is the minimum accepted ADMIN_TOKEN length, matching the
// floor enforced by the dashboard rotate path.
const MinAdminTokenLen = 16

type Config struct {
	Listen       string
	Upstream     string
	GatewayToken string // optional; if set, seeds first access key / legacy /v1 fallback
	// adminToken is the live admin secret; use GetAdminToken / SetAdminToken for runtime rotate.
	adminMu    sync.RWMutex
	AdminToken string // may be filled by bootstrap from DB / first-run generation
	DBPath     string

	RetryMaxKeySwitches int
	RateLimitCooldown   time.Duration
	ServerErrorCooldown time.Duration
	InvalidCooldown     time.Duration
	// CapacityCooldown: short park after worker/capacity saturation (not account quota).
	CapacityCooldown time.Duration
	// CapacitySameKeyRetries: extra attempts on the same key after capacity errors
	// (total tries per key = 1 + retries). 0 = no same-key backoff.
	CapacitySameKeyRetries int
	// CapacityRetryBase: base delay for same-key capacity backoff (multiplied by attempt).
	CapacityRetryBase time.Duration
	// EndpointModelMaxInflight: max concurrent upstream calls per endpoint+model (0=off).
	// Soft queue: wait up to EndpointModelInflightWait then 503 + Retry-After.
	EndpointModelMaxInflight  int
	EndpointModelInflightWait time.Duration
	// UpstreamResponseHeaderTimeout bounds how long we wait for upstream response headers.
	UpstreamResponseHeaderTimeout time.Duration
	// UpstreamNonStreamTimeout bounds a whole non-streaming attempt (headers + body).
	UpstreamNonStreamTimeout time.Duration
	// UpstreamStreamIdleTimeout aborts a stream that delivers no bytes for this long;
	// without it a half-open upstream pins an inflight slot forever.
	UpstreamStreamIdleTimeout time.Duration

	ProbeEnabled           bool
	ProbeInterval          time.Duration
	ProbeConcurrency       int
	ProbeAutoDisable       bool
	ProbeTimeout           time.Duration
	ProbeModel             string
	GlobalUpstreamMaxConns int

	// Log retention (request_logs / schedule_logs).
	LogCleanupEnabled  bool
	LogCleanupInterval time.Duration
	LogKeepRequest     int
	LogKeepSchedule    int

	// Security / ops (P0–P2)
	CORSOrigins            []string // empty = no CORS; ["*"] = allow all
	AllowPrivateEndpoints  bool     // allow private/link-local endpoint URLs
	KeyEncryptionSecret    string   // if set, encrypt API keys at rest (AES-GCM)
	GatewayRateLimitPerMin int      // 0 = disabled; per-IP limit on /v1
	MetricsEnabled         bool     // expose GET /metrics
	MetricsAuth            bool     // require ADMIN_TOKEN for /metrics (recommended when admin UI is public)
	AsyncLogs              bool     // buffer request/schedule logs asynchronously
	// StreamIncludeUsage injects stream_options.include_usage=true on streaming /v1 requests
	// so token stats can be parsed from SSE (OpenAI-compatible).
	StreamIncludeUsage bool
	// ProbeSmart skips recently-valid keys and rechecks problem keys sooner on scheduled runs.
	ProbeSmart bool
	// Webhook alerting (key auto-disabled, pool exhausted, probe failure spike).
	// Env values are boot defaults; runtime settings override them (runtimecfg).
	WebhookEnabled bool
	WebhookURL     string
	WebhookFormat  string // generic | feishu | wecom | telegram (validated in runtimecfg)
	// TrustedProxies: CIDRs/IPs whose X-Forwarded-For is honored (default loopback).
	TrustedProxies []string
	// AdminMaxFailPerMin / AdminFailBlock: per-IP brake on wrong admin tokens (0=off).
	AdminMaxFailPerMin int
	AdminFailBlock     time.Duration

	// EnvAdminSet / EnvGatewaySet: true when variable was explicitly present (non-empty) in environment.
	EnvAdminSet   bool
	EnvGatewaySet bool
}

func Load() (*Config, error) {
	gw, gwSet := envOptional("GATEWAY_TOKEN")
	ad, adSet := envOptional("ADMIN_TOKEN")

	// Reject known insecure template values (never allow as real secrets).
	if isInsecureToken(ad) {
		return nil, fmt.Errorf("ADMIN_TOKEN is an insecure default (%q); leave it unset for first-run auto-generation, or set a strong unique secret", InsecureAdminToken)
	}
	if isInsecureToken(gw) {
		return nil, fmt.Errorf("GATEWAY_TOKEN is an insecure default (%q); leave it unset for first-run access-key generation, or set a strong unique secret", InsecureGatewayToken)
	}

	cfg := &Config{
		Listen:                    env("LISTEN", ":8080"),
		Upstream:                  strings.TrimRight(env("UPSTREAM", "https://integrate.api.nvidia.com/v1"), "/"),
		GatewayToken:              gw,
		AdminToken:                ad,
		EnvGatewaySet:             gwSet,
		EnvAdminSet:               adSet,
		DBPath:                    env("DB_PATH", "./data/gateway.db"),
		RetryMaxKeySwitches:       envInt("RETRY_MAX_KEY_SWITCHES", 5),
		RateLimitCooldown:         envDuration("RATE_LIMIT_COOLDOWN", 60*time.Second),
		ServerErrorCooldown:       envDuration("SERVER_ERROR_COOLDOWN", 10*time.Second),
		InvalidCooldown:           envDuration("INVALID_COOLDOWN", 24*time.Hour),
		CapacityCooldown:          envDuration("CAPACITY_COOLDOWN", 0),
		CapacitySameKeyRetries:    envInt("CAPACITY_SAME_KEY_RETRIES", 6),
		CapacityRetryBase:         envDuration("CAPACITY_RETRY_BASE", time.Second),
		EndpointModelMaxInflight:  envInt("ENDPOINT_MODEL_MAX_INFLIGHT", 32),
		EndpointModelInflightWait: envDuration("ENDPOINT_MODEL_INFLIGHT_WAIT", 45*time.Second),

		UpstreamResponseHeaderTimeout: envDuration("UPSTREAM_RESPONSE_HEADER_TIMEOUT", 120*time.Second),
		UpstreamNonStreamTimeout:      envDuration("UPSTREAM_NON_STREAM_TIMEOUT", 300*time.Second),
		UpstreamStreamIdleTimeout:     envDuration("UPSTREAM_STREAM_IDLE_TIMEOUT", 120*time.Second),
		ProbeEnabled:                  envBool("PROBE_ENABLED", false),
		ProbeInterval:                 envDuration("PROBE_INTERVAL", 30*time.Minute),
		ProbeConcurrency:              envInt("PROBE_CONCURRENCY", 10),
		ProbeAutoDisable:              envBool("PROBE_AUTO_DISABLE", false),
		ProbeTimeout:                  envDuration("PROBE_TIMEOUT", 15*time.Second),
		ProbeModel:                    env("PROBE_MODEL", "meta/llama-3.1-8b-instruct"),
		GlobalUpstreamMaxConns:        envInt("GLOBAL_UPSTREAM_MAX_CONNS", 200),
		LogCleanupEnabled:             envBool("LOG_CLEANUP_ENABLED", true),
		LogCleanupInterval:            envDuration("LOG_CLEANUP_INTERVAL", time.Hour),
		LogKeepRequest:                envInt("LOG_KEEP_REQUEST", 5000),
		LogKeepSchedule:               envInt("LOG_KEEP_SCHEDULE", 15000),
		CORSOrigins:                   envCSV("CORS_ORIGINS", ""),
		AllowPrivateEndpoints:         envBool("ALLOW_PRIVATE_ENDPOINTS", false),
		KeyEncryptionSecret:           env("KEY_ENCRYPTION_SECRET", ""),
		GatewayRateLimitPerMin:        envInt("GATEWAY_RATE_LIMIT_PER_MIN", 0),
		MetricsEnabled:                envBool("METRICS_ENABLED", true),
		// Default true: safe when whole site (incl. admin UI) is public behind reverse proxy.
		MetricsAuth:        envBool("METRICS_AUTH", true),
		AsyncLogs:          envBool("ASYNC_LOGS", true),
		StreamIncludeUsage: envBool("STREAM_INCLUDE_USAGE", true),
		ProbeSmart:         envBool("PROBE_SMART", true),
		WebhookEnabled:     envBool("WEBHOOK_ENABLED", false),
		WebhookURL:         strings.TrimSpace(env("WEBHOOK_URL", "")),
		WebhookFormat:      strings.TrimSpace(env("WEBHOOK_FORMAT", "generic")),
		TrustedProxies:     envCSV("TRUSTED_PROXIES", "127.0.0.0/8,::1/128"),
		AdminMaxFailPerMin: envInt("ADMIN_MAX_FAIL_PER_MIN", 10),
		AdminFailBlock:     envDuration("ADMIN_FAIL_BLOCK", 5*time.Minute),
	}

	if cfg.GatewayToken != "" && cfg.AdminToken != "" && cfg.GatewayToken == cfg.AdminToken {
		return nil, fmt.Errorf("GATEWAY_TOKEN and ADMIN_TOKEN must be different")
	}
	// The admin token guards key export and endpoint creation; a guessable one
	// is equivalent to handing over the whole pool. Matches the >=16 floor the
	// dashboard rotate path already enforces.
	if cfg.AdminToken != "" && len([]rune(strings.TrimSpace(cfg.AdminToken))) < MinAdminTokenLen {
		return nil, fmt.Errorf("ADMIN_TOKEN must be at least %d characters; leave it unset for first-run auto-generation", MinAdminTokenLen)
	}
	if cfg.AdminMaxFailPerMin < 0 {
		cfg.AdminMaxFailPerMin = 0
	}
	if cfg.AdminFailBlock <= 0 {
		cfg.AdminFailBlock = time.Minute
	}
	if cfg.UpstreamResponseHeaderTimeout < 0 {
		cfg.UpstreamResponseHeaderTimeout = 0
	}
	if cfg.UpstreamNonStreamTimeout < 0 {
		cfg.UpstreamNonStreamTimeout = 0
	}
	if cfg.UpstreamStreamIdleTimeout < 0 {
		cfg.UpstreamStreamIdleTimeout = 0
	}
	if cfg.RetryMaxKeySwitches < 1 {
		cfg.RetryMaxKeySwitches = 1
	}
	if cfg.CapacitySameKeyRetries < 0 {
		cfg.CapacitySameKeyRetries = 0
	}
	if cfg.CapacityRetryBase < 0 {
		cfg.CapacityRetryBase = 0
	}
	if cfg.EndpointModelMaxInflight < 0 {
		cfg.EndpointModelMaxInflight = 0
	}
	if cfg.EndpointModelInflightWait < 0 {
		cfg.EndpointModelInflightWait = 0
	}
	if cfg.ProbeConcurrency < 1 {
		cfg.ProbeConcurrency = 1
	}
	if cfg.LogKeepRequest < 100 {
		cfg.LogKeepRequest = 100
	}
	if cfg.LogKeepSchedule < 100 {
		cfg.LogKeepSchedule = cfg.LogKeepRequest * 3
	}
	if cfg.LogCleanupInterval < time.Minute {
		cfg.LogCleanupInterval = time.Minute
	}
	return cfg, nil
}

// GetAdminToken returns the current admin secret (safe for concurrent auth).
func (c *Config) GetAdminToken() string {
	if c == nil {
		return ""
	}
	c.adminMu.RLock()
	defer c.adminMu.RUnlock()
	return c.AdminToken
}

// SetAdminToken updates the live admin secret used by middleware.
func (c *Config) SetAdminToken(tok string) {
	if c == nil {
		return
	}
	c.adminMu.Lock()
	c.AdminToken = tok
	c.adminMu.Unlock()
}

func isInsecureToken(tok string) bool {
	switch strings.TrimSpace(tok) {
	case InsecureAdminToken, InsecureGatewayToken:
		return true
	default:
		return false
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envOptional returns value and whether the env var was set (non-empty). No default secret.
func envOptional(key string) (string, bool) {
	if v := os.Getenv(key); v != "" {
		return v, true
	}
	return "", false
}

func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if v == "" {
		return def
	}
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func envDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := ParseFlexibleDuration(v)
	if err != nil {
		return def
	}
	return d
}

func envCSV(key, def string) []string {
	v := env(key, def)
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
