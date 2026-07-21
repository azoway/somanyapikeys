package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Listen       string
	Upstream     string
	GatewayToken string
	AdminToken   string
	DBPath       string

	RetryMaxKeySwitches int
	RateLimitCooldown   time.Duration
	ServerErrorCooldown time.Duration
	InvalidCooldown     time.Duration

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
}

func Load() (*Config, error) {
	cfg := &Config{
		Listen:                 env("LISTEN", ":8080"),
		Upstream:               strings.TrimRight(env("UPSTREAM", "https://integrate.api.nvidia.com/v1"), "/"),
		GatewayToken:           env("GATEWAY_TOKEN", "change-me-gateway"),
		AdminToken:             env("ADMIN_TOKEN", "change-me-admin"),
		DBPath:                 env("DB_PATH", "./data/gateway.db"),
		RetryMaxKeySwitches:    envInt("RETRY_MAX_KEY_SWITCHES", 5),
		RateLimitCooldown:      envDuration("RATE_LIMIT_COOLDOWN", 60*time.Second),
		ServerErrorCooldown:    envDuration("SERVER_ERROR_COOLDOWN", 10*time.Second),
		InvalidCooldown:        envDuration("INVALID_COOLDOWN", 24*time.Hour),
		ProbeEnabled:           envBool("PROBE_ENABLED", false),
		ProbeInterval:          envDuration("PROBE_INTERVAL", 30*time.Minute),
		ProbeConcurrency:       envInt("PROBE_CONCURRENCY", 10),
		ProbeAutoDisable:       envBool("PROBE_AUTO_DISABLE", false),
		ProbeTimeout:           envDuration("PROBE_TIMEOUT", 15*time.Second),
		ProbeModel:             env("PROBE_MODEL", "meta/llama-3.1-8b-instruct"),
		GlobalUpstreamMaxConns: envInt("GLOBAL_UPSTREAM_MAX_CONNS", 200),
		LogCleanupEnabled:      envBool("LOG_CLEANUP_ENABLED", true),
		LogCleanupInterval:     envDuration("LOG_CLEANUP_INTERVAL", time.Hour),
		LogKeepRequest:         envInt("LOG_KEEP_REQUEST", 5000),
		LogKeepSchedule:        envInt("LOG_KEEP_SCHEDULE", 15000),
	}

	if cfg.GatewayToken == "" || cfg.AdminToken == "" {
		return nil, fmt.Errorf("GATEWAY_TOKEN and ADMIN_TOKEN must be set")
	}
	if cfg.RetryMaxKeySwitches < 1 {
		cfg.RetryMaxKeySwitches = 1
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

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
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
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
