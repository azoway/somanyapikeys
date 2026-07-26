package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/store"
)

// DefaultProbeModel is used when PROBE_MODEL is unset.
// Keep max_tokens=1 to minimize quota burn.
const DefaultProbeModel = "meta/llama-3.1-8b-instruct"

type Worker struct {
	Store       *store.Store
	Pool        *keypool.Pool
	DefaultBase string // fallback if key has no endpoint
	// ProbeModel is the model id for the lightweight chat probe.
	ProbeModel  string
	Client      *http.Client
	Concurrency int
	Timeout     time.Duration
	Log         *slog.Logger
	// Notify posts a webhook alert when a full probe batch fails too often
	// (nil-safe; see failRateThreshold).
	Notify *notify.Notifier

	enabled  atomic.Bool
	running  atomic.Bool
	smart    atomic.Bool  // skip recently-valid keys on scheduled runs
	interval atomic.Int64 // nanoseconds
	kick     chan struct{}
}

// SetSmart enables stratified probing: problem keys always recheck; valid keys
// may be skipped if probed within max(interval/3, 30m) of a scheduled run.
func (w *Worker) SetSmart(v bool) { w.smart.Store(v) }
func (w *Worker) Smart() bool     { return w.smart.Load() }

type RunResult struct {
	Total   int `json:"total"`
	Valid   int `json:"valid"`
	Invalid int `json:"invalid"`
	Other   int `json:"other"`
}

func (w *Worker) SetEnabled(v bool) {
	w.enabled.Store(v)
}

func (w *Worker) Enabled() bool {
	return w.enabled.Load()
}

func (w *Worker) SetInterval(d time.Duration) {
	if d < time.Minute {
		d = time.Minute
	}
	if d > 365*24*time.Hour {
		d = 365 * 24 * time.Hour
	}
	w.interval.Store(int64(d))
	if w.kick != nil {
		select {
		case w.kick <- struct{}{}:
		default:
		}
	}
}

func (w *Worker) Interval() time.Duration {
	n := w.interval.Load()
	if n <= 0 {
		return 30 * time.Minute
	}
	return time.Duration(n)
}

func (w *Worker) Start(ctx context.Context) {
	if w.interval.Load() <= 0 {
		w.interval.Store(int64(30 * time.Minute))
	}
	w.kick = make(chan struct{}, 1)
	go w.loop(ctx)
}

func (w *Worker) loop(ctx context.Context) {
	for {
		d := w.Interval()
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-w.kick:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			continue
		case <-timer.C:
			if w.enabled.Load() {
				_, _ = w.RunAllOpts(ctx, true)
			}
		}
	}
}

func (w *Worker) RunAll(ctx context.Context) (*RunResult, error) {
	return w.RunAllOpts(ctx, false)
}

// RunAllOpts runs a full probe. When scheduled is true and smart mode is on,
// recently-valid keys may be skipped to reduce quota burn.
func (w *Worker) RunAllOpts(ctx context.Context, scheduled bool) (*RunResult, error) {
	smart := scheduled && w.smart.Load()
	skip := time.Duration(0)
	if smart {
		// Re-check valid keys at most ~3× less often than the configured interval.
		skip = w.Interval() / 3
		if skip < 30*time.Minute {
			skip = 30 * time.Minute
		}
		if skip > 7*24*time.Hour {
			skip = 7 * 24 * time.Hour
		}
	}
	keys, err := w.Store.ListEnabledForProbeSmart(ctx, smart, skip)
	if err != nil {
		return nil, err
	}
	return w.runKeys(ctx, keys)
}

func (w *Worker) RunIDs(ctx context.Context, ids []int64) (*RunResult, error) {
	keys, err := w.Store.ListByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	return w.runKeys(ctx, keys)
}

func (w *Worker) runKeys(ctx context.Context, keys []store.APIKey) (*RunResult, error) {
	if !w.running.CompareAndSwap(false, true) {
		return nil, fmt.Errorf("probe already running")
	}
	defer w.running.Store(false)

	res := &RunResult{Total: len(keys)}
	if len(keys) == 0 {
		_ = w.Store.MarkProbeFinished(ctx)
		return res, nil
	}

	conc := w.Concurrency
	if conc < 1 {
		conc = 5
	}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, k := range keys {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ok, cr := w.probeOne(ctx, k)
			_ = w.Pool.RecordProbe(ctx, k.ID, cr, ok)
			mu.Lock()
			if ok {
				res.Valid++
			} else if cr.Status == store.StatusInvalid || cr.Status == store.StatusExhausted {
				res.Invalid++
			} else {
				res.Other++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	_ = w.Store.MarkProbeFinished(ctx)
	w.log().Info("probe finished", "total", res.Total, "valid", res.Valid, "invalid", res.Invalid, "other", res.Other)
	w.notifyFailRate(res)
	return res, nil
}

// Probe-batch failure-rate alert thresholds. Hardcoded on purpose: 50% is a
// conservative starting point (an upstream incident or expired account block
// usually kills far more), and the minimum batch size keeps a 1-of-2 blip from
// paging anyone. Promote to settings if operators need tuning.
const (
	failRateThreshold = 0.5
	failRateMinBatch  = 3
)

func (w *Worker) notifyFailRate(res *RunResult) {
	if w.Notify == nil || !w.Notify.Enabled() || res.Total < failRateMinBatch {
		return
	}
	failed := res.Total - res.Valid
	rate := float64(failed) / float64(res.Total)
	if rate < failRateThreshold {
		return
	}
	w.Notify.Notify(notify.Event{
		Type:    notify.EventProbeFailRate,
		Title:   "Probe batch failure rate high",
		Message: fmt.Sprintf("%d of %d probed keys failed (%.0f%%)", failed, res.Total, rate*100),
		Fields: []notify.Field{
			{Name: "total", Value: fmt.Sprintf("%d", res.Total)},
			{Name: "valid", Value: fmt.Sprintf("%d", res.Valid)},
			{Name: "invalid", Value: fmt.Sprintf("%d", res.Invalid)},
			{Name: "other", Value: fmt.Sprintf("%d", res.Other)},
		},
	})
}

// ChatTestOpts configures a single-key interactive chat probe.
type ChatTestOpts struct {
	Model   string
	Message string
	// Messages enables multi-turn chat; when non-empty, overrides Message.
	Messages    []map[string]string
	MaxTokens   int
	Temperature *float64
	// UpdateStatus when true writes probe result into key pool status (default true for API callers).
	UpdateStatus bool
}

// ChatTestResult is the detailed outcome of one chat probe for UI display.
type ChatTestResult struct {
	KeyID         int64  `json:"key_id"`
	KeyPrefix     string `json:"key_prefix"`
	EndpointID    int64  `json:"endpoint_id"`
	EndpointURL   string `json:"endpoint_url"`
	Model         string `json:"model"`
	Message       string `json:"message"`
	MaxTokens     int    `json:"max_tokens"`
	OK            bool   `json:"ok"`
	Status        string `json:"status"` // key status classification
	StatusCode    int    `json:"status_code"`
	LatencyMs     int64  `json:"latency_ms"`
	Content       string `json:"content,omitempty"` // assistant reply when available
	ErrorMessage  string `json:"error_message,omitempty"`
	ResponseBody  string `json:"response_body,omitempty"` // truncated raw upstream body
	ResponseModel string `json:"response_model,omitempty"`
}

// ChatTest runs one chat/completions against a specific key and returns the upstream response.
// Independent of batch probe running lock so UI can test while background probe runs.
func (w *Worker) ChatTest(ctx context.Context, keyID int64, opts ChatTestOpts) (*ChatTestResult, error) {
	keys, err := w.Store.ListByIDs(ctx, []int64{keyID})
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("key not found")
	}
	k := keys[0]

	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = strings.TrimSpace(w.ProbeModel)
	}
	if model == "" {
		model = DefaultProbeModel
	}
	msgs := opts.Messages
	if len(msgs) == 0 {
		msg := strings.TrimSpace(opts.Message)
		if msg == "" {
			msg = "ping"
		}
		msgs = []map[string]string{{"role": "user", "content": msg}}
	}
	// last user text for result summary
	lastUser := ""
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i]["role"] == "user" {
			lastUser = msgs[i]["content"]
			break
		}
	}
	maxTok := opts.MaxTokens
	if maxTok <= 0 {
		maxTok = 64
	}
	if maxTok > 8192 {
		maxTok = 8192
	}

	base := strings.TrimRight(k.EndpointURL, "/")
	if base == "" {
		base = strings.TrimRight(w.DefaultBase, "/")
	}

	out := &ChatTestResult{
		KeyID:       k.ID,
		KeyPrefix:   k.KeyPrefix,
		EndpointID:  k.EndpointID,
		EndpointURL: base,
		Model:       model,
		Message:     lastUser,
		MaxTokens:   maxTok,
	}

	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	// interactive tests may need slightly longer for real replies
	if timeout < 45*time.Second {
		timeout = 45 * time.Second
	}
	// multi-turn / larger max_tokens: allow up to 3 minutes
	if timeout < 3*time.Minute {
		timeout = 3 * time.Minute
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	bodyMap := map[string]any{
		"model":      model,
		"messages":   msgs,
		"max_tokens": maxTok,
		"stream":     false,
	}
	if opts.Temperature != nil {
		bodyMap["temperature"] = *opts.Temperature
	}
	payload, _ := json.Marshal(bodyMap)

	req, err := http.NewRequestWithContext(cctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		out.OK = false
		out.Status = store.StatusError
		out.ErrorMessage = err.Error()
		return out, nil
	}
	req.Header.Set("Authorization", "Bearer "+k.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "somanyapikeys-probe-chat/1.0")

	client := w.Client
	if client == nil {
		client = http.DefaultClient
	}
	start := time.Now()
	resp, err := client.Do(req)
	out.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		out.OK = false
		out.Status = store.StatusError
		out.ErrorMessage = err.Error()
		if opts.UpdateStatus {
			_ = w.Pool.RecordProbe(ctx, k.ID, keypool.ClassifyResult{
				Status: store.StatusError, Message: err.Error(), Retryable: true,
			}, false)
		}
		return out, nil
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	out.StatusCode = resp.StatusCode
	out.ResponseBody = truncate(string(body), 4000)
	out.Content = extractAssistantContent(body)
	out.ResponseModel = extractResponseModel(body)

	ok, cr := InterpretProbeResponse(resp.StatusCode, string(body))
	out.OK = ok
	out.Status = cr.Status
	if cr.Message != "" {
		out.ErrorMessage = cr.Message
	} else if !ok {
		out.ErrorMessage = truncate(string(body), 400)
	}

	if opts.UpdateStatus {
		_ = w.Pool.RecordProbe(ctx, k.ID, cr, ok)
	}
	return out, nil
}

// probeOne validates a key with a minimal chat completion request.
//
// IMPORTANT: NVIDIA (and some OpenAI-compatible gateways) serve GET /v1/models
// without authenticating the API key — invalid keys still get HTTP 200.
// Therefore we MUST NOT use /models as the sole probe.
func (w *Worker) probeOne(ctx context.Context, k store.APIKey) (bool, keypool.ClassifyResult) {
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base := strings.TrimRight(k.EndpointURL, "/")
	if base == "" {
		base = strings.TrimRight(w.DefaultBase, "/")
	}
	url := base + "/chat/completions"

	model := strings.TrimSpace(w.ProbeModel)
	if model == "" {
		model = DefaultProbeModel
	}
	payload, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "user", "content": "ping"},
		},
		"max_tokens": 1,
		"stream":     false,
	})

	req, err := http.NewRequestWithContext(cctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return false, keypool.ClassifyResult{Status: store.StatusError, Message: err.Error(), Retryable: true}
	}
	req.Header.Set("Authorization", "Bearer "+k.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "somanyapikeys-probe/1.0")

	client := w.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, keypool.ClassifyResult{Status: store.StatusError, Message: err.Error(), Retryable: true}
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return InterpretProbeResponse(resp.StatusCode, string(body))
}

func extractAssistantContent(body []byte) string {
	var m struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return ""
	}
	if len(m.Choices) == 0 {
		return ""
	}
	if c := strings.TrimSpace(m.Choices[0].Message.Content); c != "" {
		return c
	}
	return strings.TrimSpace(m.Choices[0].Text)
}

func extractResponseModel(body []byte) string {
	var m struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return ""
	}
	return m.Model
}

// InterpretProbeResponse decides whether a probe HTTP response means the key is usable.
//
// Rules:
//   - 2xx → valid (chat succeeded)
//   - 401/403 → invalid / exhausted (via Classify)
//   - 429 → rate_limited
//   - 400/404 that look like model/path/business errors (not auth) → treat as valid
//     because the upstream accepted the credential
//   - other errors → classified failure
func InterpretProbeResponse(statusCode int, body string) (bool, keypool.ClassifyResult) {
	if statusCode >= 200 && statusCode < 300 {
		return true, keypool.ClassifyResult{Status: store.StatusValid}
	}

	cr := keypool.Classify(statusCode, body)
	lower := strings.ToLower(body)

	// Auth/quota failures must never be treated as valid.
	if statusCode == 401 || statusCode == 403 || statusCode == 402 {
		return false, cr
	}
	if cr.Status == store.StatusInvalid || cr.Status == store.StatusExhausted {
		return false, cr
	}
	if statusCode == 429 || cr.Status == store.StatusRateLimited {
		return false, cr
	}

	// Non-auth client errors after a chat call usually mean the key was accepted
	// (e.g. unknown model, bad request shape). Mark key valid with a note.
	if statusCode == 400 || statusCode == 404 || statusCode == 422 {
		authHints := []string{
			"invalid api key", "incorrect api key", "invalid_api_key",
			"unauthorized", "forbidden", "authentication", "authorization failed",
			"not authorized", "api key not found", "revoked",
		}
		for _, h := range authHints {
			if strings.Contains(lower, h) {
				return false, keypool.ClassifyResult{
					Status: store.StatusInvalid, Retryable: true, Disable: true, Message: truncate(body, 240),
				}
			}
		}
		msg := "auth accepted; upstream business error: " + truncate(body, 180)
		return true, keypool.ClassifyResult{Status: store.StatusValid, Message: msg}
	}

	return false, cr
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func (w *Worker) Running() bool {
	return w.running.Load()
}

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}
