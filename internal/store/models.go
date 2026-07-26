package store

import "time"

// Key status values.
const (
	StatusUnknown     = "unknown"
	StatusValid       = "valid"
	StatusInvalid     = "invalid"
	StatusRateLimited = "rate_limited"
	StatusExhausted   = "exhausted"
	StatusError       = "error"
)

// DefaultNVIDIABase is the preset NVIDIA endpoint base (OpenAI-compatible).
const DefaultNVIDIABase = "https://integrate.api.nvidia.com/v1"

type Endpoint struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	BaseURL   string    `json:"base_url"`
	IsSystem  bool      `json:"is_system"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type APIKey struct {
	ID            int64      `json:"id"`
	Key           string     `json:"key,omitempty"`
	KeyPrefix     string     `json:"key_prefix"`
	Label         string     `json:"label"`
	EndpointID    int64      `json:"endpoint_id"`
	EndpointName  string     `json:"endpoint_name,omitempty"`
	EndpointURL   string     `json:"endpoint_url,omitempty"`
	Priority      int        `json:"priority"`
	Enabled       bool       `json:"enabled"`
	Status        string     `json:"status"`
	SuccessCount  int64      `json:"success_count"`
	FailCount     int64      `json:"fail_count"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
	LastProbedAt  *time.Time `json:"last_probed_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	MaxInflight   int        `json:"max_inflight"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Public strips the full secret for list responses.
func (k APIKey) Public() APIKey {
	k.Key = ""
	return k
}

type KeyFilter struct {
	Status     string
	Enabled    *bool
	EndpointID *int64
	Query      string
	Offset     int
	Limit      int
}

type Stats struct {
	Total            int64            `json:"total"`
	Enabled          int64            `json:"enabled"`
	Disabled         int64            `json:"disabled"`
	Available        int64            `json:"available"`
	InCooldown       int64            `json:"in_cooldown"`
	ByStatus         map[string]int64 `json:"by_status"`
	SuccessTotal     int64            `json:"success_total"`
	FailTotal        int64            `json:"fail_total"`
	Endpoints        int64            `json:"endpoints"`
	ProbeEnabled     bool             `json:"probe_enabled"`
	ProbeAutoDisable bool             `json:"probe_auto_disable"`
	LastProbeAt      *time.Time       `json:"last_probe_at,omitempty"`
	// Lifetime token usage (running totals in meta; survives log trimming).
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
	// Windowed totals (successful usage rows in request_logs).
	PromptTokens24h     int64 `json:"prompt_tokens_24h"`
	CompletionTokens24h int64 `json:"completion_tokens_24h"`
	TotalTokens24h      int64 `json:"total_tokens_24h"`
	PromptTokens7d      int64 `json:"prompt_tokens_7d"`
	CompletionTokens7d  int64 `json:"completion_tokens_7d"`
	TotalTokens7d       int64 `json:"total_tokens_7d"`
	// Top models by total_tokens over the last 7 days.
	TopModels []TokenByModel `json:"top_models,omitempty"`
}

// TokenByModel is one model bucket for dashboard top lists.
type TokenByModel struct {
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	Requests         int64  `json:"requests"`
}

type ImportOpts struct {
	Keys       []string
	Label      string
	EndpointID int64
	Priority   int
}

type ImportResult struct {
	Inserted   int      `json:"inserted"`
	Skipped    int      `json:"skipped"`
	Invalid    int      `json:"invalid"`
	EndpointID int64    `json:"endpoint_id"`
	Priority   int      `json:"priority"`
	Errors     []string `json:"errors,omitempty"`
}

type BatchResult struct {
	Affected int64 `json:"affected"`
}

// RequestLog is one client-facing proxy request (may include multiple schedule attempts).
type RequestLog struct {
	ID               int64     `json:"id"`
	RequestID        string    `json:"request_id"`
	Method           string    `json:"method"`
	Path             string    `json:"path"`
	Model            string    `json:"model,omitempty"`        // client-facing model
	MappedModel      string    `json:"mapped_model,omitempty"` // upstream model after mapping
	Stream           bool      `json:"stream"`
	StatusCode       int       `json:"status_code"`
	LatencyMs        int64     `json:"latency_ms"`
	KeyID            *int64    `json:"key_id,omitempty"`
	KeyPrefix        string    `json:"key_prefix,omitempty"`
	EndpointID       *int64    `json:"endpoint_id,omitempty"`
	EndpointURL      string    `json:"endpoint_url,omitempty"`
	Attempts         int       `json:"attempts"`
	Success          bool      `json:"success"`
	ErrorMessage     string    `json:"error_message,omitempty"`
	ClientIP         string    `json:"client_ip,omitempty"`
	PromptTokens     int64     `json:"prompt_tokens,omitempty"`
	CompletionTokens int64     `json:"completion_tokens,omitempty"`
	TotalTokens      int64     `json:"total_tokens,omitempty"`
	AccessKeyID      *int64    `json:"access_key_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// ScheduleLog is one key-selection / upstream attempt within a request.
type ScheduleLog struct {
	ID          int64     `json:"id"`
	RequestID   string    `json:"request_id"`
	Attempt     int       `json:"attempt"`
	KeyID       int64     `json:"key_id"`
	KeyPrefix   string    `json:"key_prefix"`
	EndpointID  int64     `json:"endpoint_id"`
	EndpointURL string    `json:"endpoint_url"`
	Priority    int       `json:"priority"`
	Action      string    `json:"action"` // selected, success, fail_switch, fail_final
	StatusCode  int       `json:"status_code,omitempty"`
	Classify    string    `json:"classify,omitempty"`
	Message     string    `json:"message,omitempty"`
	LatencyMs   int64     `json:"latency_ms,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type LogFilter struct {
	RequestID   string
	KeyID       *int64
	AccessKeyID *int64
	Success     *bool
	Offset      int
	Limit       int
}

// DiscoveredModel is one model id reported by an upstream GET /models.
type DiscoveredModel struct {
	ID           int64     `json:"id"`
	EndpointID   int64     `json:"endpoint_id"`
	EndpointName string    `json:"endpoint_name,omitempty"`
	EndpointURL  string    `json:"endpoint_url,omitempty"`
	ModelID      string    `json:"model_id"`
	OwnedBy      string    `json:"owned_by,omitempty"`
	Object       string    `json:"object,omitempty"`
	DiscoveredAt time.Time `json:"discovered_at"`
}

// ModelMap rewrites client-facing model names to upstream model ids.
// EndpointID 0 means apply for all endpoints; non-zero scopes the rule.
type ModelMap struct {
	ID           int64     `json:"id"`
	ClientModel  string    `json:"client_model"`
	TargetModel  string    `json:"target_model"`
	EndpointID   int64     `json:"endpoint_id"` // 0 = global
	EndpointName string    `json:"endpoint_name,omitempty"`
	Enabled      bool      `json:"enabled"`
	Note         string    `json:"note,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// DailyUsage is one day × model × endpoint × access_key bucket.
type DailyUsage struct {
	Day              string `json:"day"` // YYYY-MM-DD UTC
	Model            string `json:"model"`
	EndpointID       int64  `json:"endpoint_id"`
	AccessKeyID      int64  `json:"access_key_id"`
	Requests         int64  `json:"requests"`
	Successes        int64  `json:"successes"`
	Failures         int64  `json:"failures"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
}

// DailyUsageFilter selects rows for the dashboard / API.
type DailyUsageFilter struct {
	Days        int    // lookback window; default 30, max 366
	Model       string // exact model filter; empty = all
	EndpointID  *int64
	AccessKeyID *int64
}

// DailyUsageSeries is one day of rolled-up totals for charts.
type DailyUsageSeries struct {
	Day              string `json:"day"`
	Requests         int64  `json:"requests"`
	Successes        int64  `json:"successes"`
	Failures         int64  `json:"failures"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
}
