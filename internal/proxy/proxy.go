package proxy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/azoway/somanyapikeys/internal/auth"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/metrics"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/ratelimit"
	"github.com/azoway/somanyapikeys/internal/store"
)

// LogSink writes request/schedule logs (sync store or async buffer).
type LogSink interface {
	InsertRequestLog(ctx context.Context, l store.RequestLog) error
	InsertScheduleLog(ctx context.Context, l store.ScheduleLog) error
}

var (
	errInflightTimeout = errors.New("endpoint model inflight wait exceeded")
	errInflightFull    = errors.New("endpoint model inflight full")
	// errClientWrite marks a failed write to the downstream client mid-stream;
	// it must never count against the upstream key.
	errClientWrite = errors.New("client write failed")
)

const (
	defaultNonStreamTimeout  = 300 * time.Second
	defaultStreamIdleTimeout = 120 * time.Second
)

type Handler struct {
	DefaultUpstream string
	HTTPClient      *http.Client
	Pool            *keypool.Pool
	Store           *store.Store
	Logs            LogSink
	Metrics         *metrics.Registry
	// Notify posts webhook alerts (nil-safe): pool-exhausted 503s here, key
	// auto-disable inside keypool. Its cooldown window is the debounce, so a
	// stampede of clients hitting an empty pool produces one alert per model.
	Notify    *notify.Notifier
	MaxSwitch int
	// CapacitySameKeyRetries: extra same-key attempts after capacity saturation.
	CapacitySameKeyRetries int
	// CapacityRetryBase: base delay for same-key capacity backoff.
	CapacityRetryBase time.Duration
	// EndpointModelMaxInflight limits concurrent upstream calls per endpoint+model (0=off).
	EndpointModelMaxInflight int
	// EndpointModelInflightWait is how long to queue for a slot (0=fail immediately if full).
	EndpointModelInflightWait time.Duration
	// StreamIncludeUsage injects stream_options.include_usage on streaming chat requests.
	StreamIncludeUsage bool
	// NonStreamTimeout bounds each non-streaming upstream attempt end-to-end (0 = 300s).
	NonStreamTimeout time.Duration
	// StreamIdleTimeout aborts a streaming response when no bytes arrive for this long (0 = 120s).
	StreamIdleTimeout time.Duration
	Log               *slog.Logger

	inflightOnce sync.Once
	inflight     *endpointModelLimiter

	// keyInflight caps concurrent upstream attempts per key (APIKey.MaxInflight).
	keyInflight keyInflightLimiter
}

func (h *Handler) nonStreamTimeout() time.Duration {
	if h.NonStreamTimeout > 0 {
		return h.NonStreamTimeout
	}
	return defaultNonStreamTimeout
}

func (h *Handler) streamIdleTimeout() time.Duration {
	if h.StreamIdleTimeout > 0 {
		return h.StreamIdleTimeout
	}
	return defaultStreamIdleTimeout
}

func (h *Handler) limiter() *endpointModelLimiter {
	h.inflightOnce.Do(func() {
		if h.EndpointModelMaxInflight > 0 {
			h.inflight = newEndpointModelLimiter(h.EndpointModelMaxInflight, h.EndpointModelInflightWait)
		}
	})
	return h.inflight
}

// endpointModelLimiter soft-queues concurrent upstream calls per (endpoint, model).
type endpointModelLimiter struct {
	max  int
	wait time.Duration
	mu   sync.Mutex
	ch   map[string]chan struct{}
}

func newEndpointModelLimiter(max int, wait time.Duration) *endpointModelLimiter {
	return &endpointModelLimiter{
		max:  max,
		wait: wait,
		ch:   make(map[string]chan struct{}),
	}
}

func (l *endpointModelLimiter) acquire(ctx context.Context, key string) (release func(), err error) {
	if l == nil || l.max <= 0 {
		return func() {}, nil
	}
	l.mu.Lock()
	slot, ok := l.ch[key]
	if !ok {
		slot = make(chan struct{}, l.max)
		l.ch[key] = slot
	}
	l.mu.Unlock()

	release = func() { <-slot }

	// Fast path: free slot.
	select {
	case slot <- struct{}{}:
		return release, nil
	default:
	}
	if l.wait <= 0 {
		return nil, errInflightFull
	}

	// Soft queue until slot frees, context cancels, or wait budget expires.
	timer := time.NewTimer(l.wait)
	defer timer.Stop()
	select {
	case slot <- struct{}{}:
		return release, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errInflightTimeout
	}
}

// keyInflightLimiter counts concurrent upstream attempts per key id against the
// key's own MaxInflight (0 = unlimited). Unlike endpointModelLimiter it never
// queues: keys on one endpoint share a worker pool (waiting there makes sense),
// but a saturated *key* says nothing about the other candidates — the scheduler
// should skip to the next key immediately instead of holding the request.
// Counter-based (not a channel) because the cap is per key and admin-editable
// at runtime; shrinking a cap simply lets the excess drain.
type keyInflightLimiter struct {
	mu sync.Mutex
	n  map[int64]int
}

// tryAcquire reserves a slot for key id when under max; never blocks.
func (l *keyInflightLimiter) tryAcquire(id int64, max int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == nil {
		l.n = make(map[int64]int)
	}
	if l.n[id] >= max {
		return false
	}
	l.n[id]++
	return true
}

func (l *keyInflightLimiter) release(id int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n[id] <= 1 {
		delete(l.n, id) // keep the map from accumulating retired key ids
	} else {
		l.n[id]--
	}
}

func inflightKey(endpointID int64, model string) string {
	if model == "" {
		model = "_"
	}
	return strconv.FormatInt(endpointID, 10) + "|" + model
}

// capacityBackoffDelay returns same-key wait for the n-th capacity hit (1-based).
func capacityBackoffDelay(base time.Duration, hit, attempts int) time.Duration {
	if base <= 0 {
		base = time.Second
	}
	if hit < 1 {
		hit = 1
	}
	delay := base * time.Duration(hit)
	if delay > 8*time.Second {
		delay = 8 * time.Second
	}
	// Light jitter: +0..25% from attempt counter (stable, no extra rand deps).
	jitter := time.Duration(int64(delay) / 4 * int64(attempts%4) / 4)
	return delay + jitter
}

func (h *Handler) logs() LogSink {
	if h.Logs != nil {
		return h.Logs
	}
	return h.Store
}

func (h *Handler) logSchedule(l store.ScheduleLog) {
	_ = h.logs().InsertScheduleLog(context.Background(), l)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := newRequestID()

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	path := r.URL.Path
	if !strings.HasPrefix(path, "/v1") {
		writeErr(w, http.StatusNotFound, "not_found", "path not found")
		return
	}

	// Aggregated /v1/models from maps + discovery (no upstream key required).
	if r.Method == http.MethodGet && (path == "/v1/models" || path == "/v1/models/") {
		h.serveModels(w, r, reqID, start)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "failed to read body")
		return
	}
	_ = r.Body.Close()

	stream := wantsStream(body, r)
	clientModel := extractModel(body)
	// stream_options.include_usage is a chat.completions concept; the Responses
	// API (/v1/responses) rejects the field and always emits usage on its
	// response.completed event, so never inject it there.
	if stream && h.StreamIncludeUsage && !isResponsesPath(path) {
		if rewritten, ok := injectStreamIncludeUsage(body); ok {
			body = rewritten
		}
	}
	max := h.MaxSwitch
	if max < 1 {
		max = 1
	}

	reqLog := store.RequestLog{
		RequestID: reqID,
		Method:    r.Method,
		Path:      path,
		Model:     clientModel,
		Stream:    stream,
		ClientIP:  clientIP(r),
		CreatedAt: time.Now().UTC(),
	}
	akAuth := auth.AccessKeyAuthFromContext(r.Context())
	if akAuth != nil {
		reqLog.AccessKeyID = &akAuth.ID
	}

	finish := func() {
		reqLog.LatencyMs = time.Since(start).Milliseconds()
		_ = h.logs().InsertRequestLog(context.Background(), reqLog)
		if h.Metrics != nil {
			h.Metrics.IncRequest(reqLog.StatusCode)
			if reqLog.PromptTokens > 0 || reqLog.CompletionTokens > 0 || reqLog.TotalTokens > 0 {
				h.Metrics.AddTokens(reqLog.PromptTokens, reqLog.CompletionTokens, reqLog.TotalTokens)
			}
		}
	}

	// Model allowlist gate: matched against the CLIENT-requested model before
	// any model-map rewrite, and before touching the pool — a disallowed model
	// must not count against any upstream key.
	//
	// Responses resource ops (GET/DELETE/cancel under /v1/responses/{id}) have
	// no top-level model; fail-closed empty-model would break first-class
	// Responses under a non-empty allowlist. Create (POST /v1/responses) still
	// requires a model when the allowlist is set.
	if akAuth != nil && !akAuth.ModelAllowed(clientModel) {
		// Empty model on Responses resource ops (GET/DELETE/cancel) is expected;
		// fail-closed empty-model would break first-class Responses under allowlists.
		if clientModel != "" || !isResponsesResourceOp(path) {
			msg := fmt.Sprintf("model %q is not allowed for this access key", clientModel)
			writeErr(w, http.StatusForbidden, "model_not_allowed", msg)
			reqLog.StatusCode = http.StatusForbidden
			reqLog.ErrorMessage = msg
			finish()
			return
		}
	}

	candidates, err := h.Pool.NextCandidatesForModel(r.Context(), max, clientModel)
	if err != nil {
		h.log().Error("pick keys", "err", err)
		writeErr(w, http.StatusInternalServerError, "internal_error", "key pool error")
		reqLog.StatusCode = 500
		reqLog.ErrorMessage = err.Error()
		finish()
		return
	}
	if len(candidates) == 0 {
		writeErr(w, http.StatusServiceUnavailable, "no_available_key", "no available API keys in pool")
		reqLog.StatusCode = 503
		reqLog.ErrorMessage = "no available API keys in pool"
		h.Notify.Notify(notify.Event{
			Type:    notify.EventPoolExhausted,
			Title:   "No available API keys",
			Message: "the pool has no eligible key for this request; clients receive 503",
			Fields: []notify.Field{
				{Name: "model", Value: clientModel},
				{Name: "path", Value: path},
			},
			// Per-model window: exhaustion is usually model-scoped (allowlists,
			// model maps), and one alert per model in the cooldown window is
			// the useful granularity.
			DedupeKey: "model:" + clientModel,
		})
		finish()
		return
	}

	var lastStatus int
	var lastBody []byte
	var lastHdr http.Header
	var lastKey store.APIKey
	var lastErrMsg string
	var lastMapped string
	var lastCapacity bool
	attempts := 0
	sameKeyBudget := h.CapacitySameKeyRetries
	if sameKeyBudget < 0 {
		sameKeyBudget = 0
	}
	retryBase := h.CapacityRetryBase
	if retryBase <= 0 {
		retryBase = time.Second
	}

	for i := 0; i < len(candidates) && i < max; i++ {
		key := candidates[i]
		if i > 0 && h.Metrics != nil {
			h.Metrics.IncKeySwitch()
		}
		lastKey = key
		base := strings.TrimRight(key.EndpointURL, "/")
		if base == "" {
			base = strings.TrimRight(h.DefaultUpstream, "/")
		}

		// Apply model mapping for this key's endpoint (endpoint-scoped > global).
		fwdBody := body
		mappedModel := clientModel
		if clientModel != "" {
			if target, err := h.Store.ResolveModelMap(r.Context(), clientModel, key.EndpointID); err == nil && target != "" && target != clientModel {
				if rewritten, ok := rewriteModelInBody(body, target); ok {
					fwdBody = rewritten
					mappedModel = target
				}
			}
		}
		lastMapped = mappedModel
		reqLog.MappedModel = mappedModel

		schedMsg := ""
		if mappedModel != "" && mappedModel != clientModel {
			schedMsg = "model " + clientModel + " → " + mappedModel
		}

		// Per-key loop: same-key backoff for capacity errors, then maybe switch.
		// Note: capacity sleep is intentionally OUTSIDE inflight acquire so queued
		// slots are not held during backoff.
		capacityHits := 0
		keySelectedLogged := false
		for {
			attempts++

			// Log "selected" once per key pick — not on every capacity same-key retry
			// (avoids schedule-log stampede under worker saturation).
			if !keySelectedLogged {
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "selected", Message: schedMsg, CreatedAt: time.Now().UTC(),
				})
				keySelectedLogged = true
			}

			// Soft queue first so we do not stampede a shared worker pool (e.g. NIM).
			// Streams hold upstream slots longest, so they must acquire too.
			// Key max_inflight is reserved only AFTER the endpoint slot is held —
			// otherwise a free key waiting on the queue would look "full" to peers
			// and invert skip_key_inflight semantics for the whole wait window.
			var release func()
			if lim := h.limiter(); lim != nil {
				var acqErr error
				release, acqErr = lim.acquire(r.Context(), inflightKey(key.EndpointID, mappedModel))
				if acqErr != nil {
					if r.Context().Err() != nil {
						// Client gone while queued — nobody to answer, key not at fault.
						h.logSchedule(store.ScheduleLog{
							RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
							EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
							Action: "client_cancel", Classify: "client_cancel",
							Message: acqErr.Error(), CreatedAt: time.Now().UTC(),
						})
						reqLog.StatusCode = 499
						reqLog.Attempts = attempts
						reqLog.ErrorMessage = "client canceled request"
						finish()
						return
					}
					msg := "upstream capacity: waiting for free slot timed out"
					if errors.Is(acqErr, errInflightFull) {
						msg = "upstream capacity: too many in-flight requests for this model"
					} else if errors.Is(acqErr, context.Canceled) || errors.Is(acqErr, context.DeadlineExceeded) {
						msg = acqErr.Error()
					}
					lastStatus = http.StatusServiceUnavailable
					lastErrMsg = msg
					lastBody = []byte(fmt.Sprintf(
						`{"error":{"message":%q,"type":"gateway_error","code":"capacity_queued"}}`, msg))
					lastHdr = http.Header{}
					lastHdr.Set("Retry-After", "2")
					lastCapacity = true
					// This endpoint is saturated; remaining keys on it share the same
					// worker pool, but candidates on other endpoints may be idle.
					nextIdx := -1
					for j := i + 1; j < len(candidates) && j < max; j++ {
						if candidates[j].EndpointID != key.EndpointID {
							nextIdx = j
							break
						}
					}
					action := "fail_final"
					if nextIdx >= 0 {
						action = "fail_switch_endpoint"
					}
					h.logSchedule(store.ScheduleLog{
						RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
						EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
						Action: action, StatusCode: 503, Classify: store.StatusRateLimited,
						Message: msg, CreatedAt: time.Now().UTC(),
					})
					if nextIdx < 0 {
						goto respondLast
					}
					// Jump to first candidate on another endpoint (preserve max switch budget via i).
					i = nextIdx - 1
					break
				}
			}

			// Per-key concurrency cap (MaxInflight, 0 = unlimited). NEVER waits:
			// a saturated key says nothing about other candidates. Acquired only
			// after the endpoint slot so queue wait does not occupy key capacity.
			keyHeld := false
			releaseKey := func() {
				if keyHeld {
					keyHeld = false
					h.keyInflight.release(key.ID)
				}
			}
			if key.MaxInflight > 0 {
				if !h.keyInflight.tryAcquire(key.ID, key.MaxInflight) {
					if release != nil {
						release()
						release = nil
					}
					msg := fmt.Sprintf("key inflight cap reached (max_inflight=%d)", key.MaxInflight)
					lastStatus = http.StatusServiceUnavailable
					lastErrMsg = msg
					lastBody = []byte(fmt.Sprintf(
						`{"error":{"message":%q,"type":"gateway_error","code":"key_inflight_full"}}`, msg))
					lastHdr = http.Header{}
					lastHdr.Set("Retry-After", "2")
					lastCapacity = true
					h.logSchedule(store.ScheduleLog{
						RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
						EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
						Action: "skip_key_inflight", StatusCode: 503, Classify: store.StatusRateLimited,
						Message: msg, CreatedAt: time.Now().UTC(),
					})
					break // next candidate key
				}
				keyHeld = true
			}

			attemptStart := time.Now()
			status, respBody, hdr, err := h.forward(r.Context(), r, path, fwdBody, base, key.Key, stream, w)
			if release != nil {
				release()
			}
			// forward has fully consumed (or aborted) the upstream response —
			// including the streaming body — so the key slot is free now, before
			// any capacity backoff sleep, exactly like the endpoint limiter above.
			releaseKey()
			lat := time.Since(attemptStart)
			// Client cancel / disconnect is not an upstream failure: no key blame, no metric.
			clientGone := err != nil && (r.Context().Err() != nil || errors.Is(err, errClientWrite))
			if h.Metrics != nil && !clientGone {
				h.Metrics.ObserveUpstream(err == nil && status >= 200 && status < 300, lat)
			}
			latMs := lat.Milliseconds()

			if clientGone {
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "client_cancel", StatusCode: status, Classify: "client_cancel",
					Message: err.Error(), LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
				reqLog.StatusCode = 499 // client closed request
				reqLog.Attempts = attempts
				reqLog.KeyID = &key.ID
				reqLog.KeyPrefix = key.KeyPrefix
				reqLog.EndpointID = &key.EndpointID
				reqLog.EndpointURL = base
				reqLog.MappedModel = mappedModel
				reqLog.ErrorMessage = err.Error()
				finish()
				return
			}

			if err != nil {
				cr := keypool.Classify(0, err.Error())
				cr.Status = store.StatusError
				cr.Retryable = true
				cr.Message = err.Error()
				_ = h.Pool.RecordFailure(r.Context(), key.ID, cr)
				lastStatus = 502
				lastErrMsg = err.Error()
				lastBody = []byte(fmt.Sprintf(`{"error":{"message":%q}}`, err.Error()))
				lastHdr = nil
				lastCapacity = false
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "fail_switch", StatusCode: 0, Classify: cr.Status, Message: cr.Message,
					LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
				h.log().Warn("upstream transport error", "key_id", key.ID, "err", err, "request_id", reqID)
				if stream && headersSent(w) {
					reqLog.StatusCode = status
					reqLog.Attempts = attempts
					reqLog.KeyID = &key.ID
					reqLog.KeyPrefix = key.KeyPrefix
					reqLog.EndpointID = &key.EndpointID
					reqLog.EndpointURL = base
					reqLog.MappedModel = mappedModel
					reqLog.ErrorMessage = err.Error()
					finish()
					return
				}
				break // next key
			}

			// Streaming success path: headers already written; usage parsed from SSE body if available.
			if stream && status > 0 && headersSent(w) {
				success := status >= 200 && status < 300
				if success {
					_ = h.Pool.RecordSuccess(context.Background(), key.ID)
					h.logSchedule(store.ScheduleLog{
						RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
						EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
						Action: "success", StatusCode: status, LatencyMs: latMs, CreatedAt: time.Now().UTC(),
					})
				} else {
					cr := keypool.Classify(status, string(respBody))
					if blameKeyForClientError(status, cr) {
						_ = h.Pool.RecordFailure(context.Background(), key.ID, cr)
					}
					h.logSchedule(store.ScheduleLog{
						RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
						EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
						Action: "fail_final", StatusCode: status, Classify: cr.Status, Message: cr.Message,
						LatencyMs: latMs, CreatedAt: time.Now().UTC(),
					})
				}
				reqLog.StatusCode = status
				reqLog.Success = success
				reqLog.Attempts = attempts
				reqLog.KeyID = &key.ID
				reqLog.KeyPrefix = key.KeyPrefix
				reqLog.EndpointID = &key.EndpointID
				reqLog.EndpointURL = base
				reqLog.MappedModel = mappedModel
				if pt, ct, tt := extractUsageFromSSE(respBody); tt > 0 || pt > 0 || ct > 0 {
					reqLog.PromptTokens = pt
					reqLog.CompletionTokens = ct
					reqLog.TotalTokens = tt
				}
				finish()
				return
			}

			lastStatus = status
			lastBody = respBody
			lastHdr = hdr

			if status >= 200 && status < 300 {
				_ = h.Pool.RecordSuccess(r.Context(), key.ID)
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "success", StatusCode: status, LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
				copyHeaders(w, hdr)
				w.Header().Set("X-Request-Id", reqID)
				w.Header().Set("X-Gateway-Key-Id", fmt.Sprintf("%d", key.ID))
				if mappedModel != "" && mappedModel != clientModel {
					w.Header().Set("X-Gateway-Mapped-Model", mappedModel)
				}
				w.WriteHeader(status)
				_, _ = w.Write(respBody)

				reqLog.StatusCode = status
				reqLog.Success = true
				reqLog.Attempts = attempts
				reqLog.KeyID = &key.ID
				reqLog.KeyPrefix = key.KeyPrefix
				reqLog.EndpointID = &key.EndpointID
				reqLog.EndpointURL = base
				reqLog.MappedModel = mappedModel
				if pt, ct, tt := extractUsage(respBody); tt > 0 || pt > 0 || ct > 0 {
					reqLog.PromptTokens = pt
					reqLog.CompletionTokens = ct
					reqLog.TotalTokens = tt
				}
				finish()
				return
			}

			cr := keypool.Classify(status, string(respBody))
			if blameKeyForClientError(status, cr) {
				_ = h.Pool.RecordFailure(r.Context(), key.ID, cr)
			}
			lastErrMsg = cr.Message
			lastCapacity = cr.Capacity
			h.log().Info("upstream non-2xx, maybe switch key",
				"key_id", key.ID, "status", status, "classify", cr.Status,
				"capacity", cr.Capacity, "attempt", attempts, "request_id", reqID)

			// Do not retry non-retryable, pure client 4xx, or bad request (not key related).
			// Resource 404 (e.g. Responses retrieve on wrong key) also stops rotation —
			// switching keys only multiplies fail_count without recovering the object.
			clientOnly := status >= 400 && status < 500 && !blameKeyForClientError(status, cr)
			if !cr.Retryable || clientOnly || (status == 400 && !strings.Contains(strings.ToLower(string(respBody)), "api key")) {
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "fail_final", StatusCode: status, Classify: cr.Status, Message: cr.Message,
					LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
				copyHeaders(w, hdr)
				setRetryAfter(w, status, hdr, cr)
				w.Header().Set("X-Request-Id", reqID)
				w.WriteHeader(status)
				_, _ = w.Write(respBody)
				reqLog.StatusCode = status
				reqLog.Attempts = attempts
				reqLog.KeyID = &key.ID
				reqLog.KeyPrefix = key.KeyPrefix
				reqLog.EndpointID = &key.EndpointID
				reqLog.EndpointURL = base
				reqLog.MappedModel = mappedModel
				reqLog.ErrorMessage = cr.Message
				finish()
				return
			}

			// Capacity: same-key backoff first (slots free quickly; switching keys amplifies load).
			if cr.Capacity && capacityHits < sameKeyBudget {
				capacityHits++
				sleepFor := capacityBackoffDelay(retryBase, capacityHits, attempts)
				// One schedule row for the whole same-key capacity series (not per retry).
				if capacityHits == 1 {
					h.logSchedule(store.ScheduleLog{
						RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
						EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
						Action: "capacity_retry", StatusCode: status, Classify: cr.Status,
						Message: fmt.Sprintf("same-key backoff up to %d retries (base %s, first wait %s)",
							sameKeyBudget, retryBase, sleepFor),
						LatencyMs: latMs, CreatedAt: time.Now().UTC(),
					})
				}
				select {
				case <-r.Context().Done():
					goto respondLast
				case <-time.After(sleepFor):
				}
				continue // same key
			}

			// Capacity exhausted same-key budget: only switch to a *different* endpoint.
			// Same endpoint / different key shares the same worker pool → skip.
			if cr.Capacity {
				nextIdx := -1
				for j := i + 1; j < len(candidates) && j < max; j++ {
					if candidates[j].EndpointID != key.EndpointID {
						nextIdx = j
						break
					}
				}
				action := "fail_final"
				if nextIdx >= 0 {
					action = "fail_switch_endpoint"
				}
				h.logSchedule(store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: action, StatusCode: status, Classify: cr.Status,
					Message:   fmt.Sprintf("%s (capacity retries=%d)", cr.Message, capacityHits),
					LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
				if nextIdx < 0 {
					goto respondLast
				}
				// Jump to first candidate on another endpoint (preserve max switch budget via i).
				i = nextIdx - 1
				break
			}

			action := "fail_switch"
			if i+1 >= max || i+1 >= len(candidates) {
				action = "fail_final"
			}
			h.logSchedule(store.ScheduleLog{
				RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
				EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
				Action: action, StatusCode: status, Classify: cr.Status, Message: cr.Message,
				LatencyMs: latMs, CreatedAt: time.Now().UTC(),
			})
			break // next key (account/key-level failure)
		}
	}

respondLast:
	if lastStatus == 0 {
		writeErr(w, http.StatusBadGateway, "upstream_error", "all key attempts failed")
		reqLog.StatusCode = 502
		reqLog.ErrorMessage = "all key attempts failed"
		reqLog.Attempts = attempts
		reqLog.MappedModel = lastMapped
		finish()
		return
	}
	h.log().Warn("exhausted key switches", "last_key", lastKey.ID, "status", lastStatus,
		"capacity", lastCapacity, "request_id", reqID)
	if lastHdr != nil {
		copyHeaders(w, lastHdr)
	}
	cr := keypool.ClassifyResult{Capacity: lastCapacity, Status: store.StatusRateLimited}
	if lastCapacity {
		cr.Status = store.StatusRateLimited
	}
	setRetryAfter(w, lastStatus, lastHdr, cr)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", reqID)
	w.Header().Set("X-Gateway-Key-Switches", fmt.Sprintf("%d", attempts))
	if lastCapacity {
		w.Header().Set("X-Gateway-Capacity", "1")
	}
	w.WriteHeader(lastStatus)
	_, _ = w.Write(lastBody)

	reqLog.StatusCode = lastStatus
	reqLog.Attempts = attempts
	reqLog.ErrorMessage = lastErrMsg
	reqLog.MappedModel = lastMapped
	if lastKey.ID != 0 {
		reqLog.KeyID = &lastKey.ID
		reqLog.KeyPrefix = lastKey.KeyPrefix
		reqLog.EndpointID = &lastKey.EndpointID
		reqLog.EndpointURL = lastKey.EndpointURL
	}
	finish()
}

func (h *Handler) serveModels(w http.ResponseWriter, r *http.Request, reqID string, start time.Time) {
	models, err := h.Store.ListGatewayModels(r.Context())
	reqLog := store.RequestLog{
		RequestID: reqID,
		Method:    r.Method,
		Path:      r.URL.Path,
		ClientIP:  clientIP(r),
		CreatedAt: time.Now().UTC(),
	}
	akAuth := auth.AccessKeyAuthFromContext(r.Context())
	if akAuth != nil {
		reqLog.AccessKeyID = &akAuth.ID
	}
	if err != nil {
		writeErr(w, 500, "internal_error", err.Error())
		reqLog.StatusCode = 500
		reqLog.ErrorMessage = err.Error()
		reqLog.LatencyMs = time.Since(start).Milliseconds()
		_ = h.logs().InsertRequestLog(context.Background(), reqLog)
		if h.Metrics != nil {
			h.Metrics.IncRequest(500)
		}
		return
	}
	if models == nil {
		models = []store.GatewayModel{}
	}
	// Honor access-key model allowlist on listing too — chat already enforces
	// it, and leaking the full catalog would defeat multi-tenant isolation.
	data := make([]map[string]any, 0, len(models))
	for _, m := range models {
		if akAuth != nil && !akAuth.ModelAllowed(m.ID) {
			continue
		}
		data = append(data, map[string]any{
			"id":       m.ID,
			"object":   "model",
			"owned_by": m.OwnedBy,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", reqID)
	w.WriteHeader(200)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"object": "list",
		"data":   data,
	})
	reqLog.StatusCode = 200
	reqLog.Success = true
	reqLog.LatencyMs = time.Since(start).Milliseconds()
	_ = h.logs().InsertRequestLog(context.Background(), reqLog)
	if h.Metrics != nil {
		h.Metrics.IncRequest(200)
	}
}

// setRetryAfter propagates or synthesizes Retry-After for 429 and capacity 503.
func setRetryAfter(w http.ResponseWriter, status int, hdr http.Header, cr keypool.ClassifyResult) {
	// Propagate upstream Retry-After when present (any status).
	if hdr != nil {
		if v := hdr.Get("Retry-After"); v != "" {
			w.Header().Set("Retry-After", v)
			return
		}
	}
	if w.Header().Get("Retry-After") != "" {
		return
	}
	switch {
	case cr.Capacity || (status == 503 && cr.Status == store.StatusRateLimited):
		// Capacity slots free quickly; short backoff is better than 60s.
		w.Header().Set("Retry-After", "2")
	case status == 429:
		w.Header().Set("Retry-After", "60")
	case status == 503:
		// Generic upstream unavailability — brief retry hint for clients.
		w.Header().Set("Retry-After", "5")
	}
}

func (h *Handler) forward(
	ctx context.Context,
	orig *http.Request,
	path string,
	body []byte,
	upstreamBase string,
	apiKey string,
	stream bool,
	w http.ResponseWriter,
) (status int, respBody []byte, hdr http.Header, err error) {
	base := strings.TrimRight(upstreamBase, "/")
	var url string
	if strings.HasPrefix(path, "/v1/") {
		url = base + path[len("/v1"):]
	} else if path == "/v1" {
		url = base
	} else {
		url = base + path
	}
	if q := orig.URL.RawQuery; q != "" {
		url += "?" + q
	}

	// Per-attempt deadline: non-stream gets a hard timeout covering headers and
	// full body read; streams get a cancelable context driven by the idle watchdog.
	attemptCtx := ctx
	var cancelAttempt context.CancelFunc
	if stream {
		attemptCtx, cancelAttempt = context.WithCancel(ctx)
	} else {
		attemptCtx, cancelAttempt = context.WithTimeout(ctx, h.nonStreamTimeout())
	}
	defer cancelAttempt()

	req, err := http.NewRequestWithContext(attemptCtx, orig.Method, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	if ct := orig.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	} else if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if accept := orig.Header.Get("Accept"); accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "somanyapikeys-gateway/1.0")

	client := h.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		if !stream && errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return 0, nil, nil, fmt.Errorf("upstream timeout after %s: %w", h.nonStreamTimeout(), err)
		}
		return 0, nil, nil, err
	}

	if stream && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		defer func() { _ = resp.Body.Close() }()
		for k, vv := range resp.Header {
			if isHopHeader(k) {
				continue
			}
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("X-Gateway-Upstream-Status", fmt.Sprintf("%d", resp.StatusCode))
		w.WriteHeader(resp.StatusCode)
		flusher, _ := w.(http.Flusher)
		// Idle watchdog: cancel the upstream request when no bytes arrive for
		// streamIdleTimeout, so a stalled body cannot pin the inflight slot forever.
		idle := h.streamIdleTimeout()
		var idleFired atomic.Bool
		watchdog := time.AfterFunc(idle, func() {
			idleFired.Store(true)
			cancelAttempt()
		})
		defer watchdog.Stop()
		// Ring-buffer the tail of the SSE stream so late usage events are kept.
		const maxUsageCapture = 256 << 10 // 256 KiB
		ring := newByteRing(maxUsageCapture)
		buf := make([]byte, 32*1024)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				watchdog.Reset(idle)
				ring.Write(buf[:n])
				if _, werr := w.Write(buf[:n]); werr != nil {
					return resp.StatusCode, ring.Bytes(), resp.Header, fmt.Errorf("%w: %v", errClientWrite, werr)
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if readErr != nil {
				if readErr == io.EOF {
					return resp.StatusCode, ring.Bytes(), resp.Header, nil
				}
				if idleFired.Load() && ctx.Err() == nil {
					return resp.StatusCode, ring.Bytes(), resp.Header,
						fmt.Errorf("upstream stream idle timeout after %s: %w", idle, readErr)
				}
				return resp.StatusCode, ring.Bytes(), resp.Header, readErr
			}
		}
	}

	defer func() { _ = resp.Body.Close() }()
	if stream {
		// Error-status fallthrough on a stream request has no attempt deadline;
		// bound the (small) error body read so it cannot stall forever.
		t := time.AfterFunc(h.streamIdleTimeout(), cancelAttempt)
		defer t.Stop()
	}
	respBody, err = io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		if !stream && errors.Is(attemptCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return resp.StatusCode, nil, resp.Header,
				fmt.Errorf("upstream timeout after %s: %w", h.nonStreamTimeout(), err)
		}
		return resp.StatusCode, nil, resp.Header, err
	}
	return resp.StatusCode, respBody, resp.Header, nil
}

// isResponsesPath reports whether the request targets the OpenAI Responses API
// (/v1/responses), whose request/response shapes differ from chat.completions.
func isResponsesPath(path string) bool {
	return path == "/v1/responses" || strings.HasPrefix(path, "/v1/responses/")
}

// isResponsesResourceOp is true for paths under /v1/responses/{id}… (retrieve,
// cancel, delete, …) where the request body typically has no top-level model.
func isResponsesResourceOp(path string) bool {
	if !strings.HasPrefix(path, "/v1/responses/") {
		return false
	}
	rest := strings.Trim(path[len("/v1/responses/"):], "/")
	return rest != ""
}

// wantsStream decides whether this request is handled as SSE.
// Body "stream" wins when present (explicit false must not be overridden by
// Accept: text/event-stream). Accept is only a fallback when the body has no
// stream field (or is not JSON).
func wantsStream(body []byte, r *http.Request) bool {
	if len(body) > 0 {
		var m map[string]any
		if err := json.Unmarshal(body, &m); err == nil {
			if v, ok := m["stream"].(bool); ok {
				return v
			}
		}
	}
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream")
}

// blameKeyForClientError is false for pure client/validation 4xx that should
// not demote a key's quality score (bad body, unknown resource id, etc.).
// Auth/quota/rate/capacity class failures still blame the key.
func blameKeyForClientError(status int, cr keypool.ClassifyResult) bool {
	if status < 400 || status >= 500 {
		return true
	}
	if cr.Capacity || cr.QuotaExhausted || cr.Disable {
		return true
	}
	switch cr.Status {
	case store.StatusInvalid, store.StatusExhausted, store.StatusRateLimited:
		return true
	default:
		// Generic 4xx (404 resource miss, 422 validation, non-key 400, …).
		return false
	}
}

func extractModel(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return ""
	}
	if v, ok := m["model"].(string); ok {
		return v
	}
	return ""
}

// injectStreamIncludeUsage sets stream_options.include_usage=true for OpenAI-compatible SSE usage.
func injectStreamIncludeUsage(body []byte) ([]byte, bool) {
	if len(body) == 0 {
		return body, false
	}
	m, err := decodeJSONObject(body)
	if err != nil {
		return body, false
	}
	stream, _ := m["stream"].(bool)
	if !stream {
		return body, false
	}
	if so, ok := m["stream_options"].(map[string]any); ok && so != nil {
		if v, exists := so["include_usage"]; exists {
			if b, ok := v.(bool); ok && b {
				return body, false // already set
			}
		}
		so["include_usage"] = true
		m["stream_options"] = so
	} else {
		m["stream_options"] = map[string]any{"include_usage": true}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}

// byteRing keeps the last max bytes written (for SSE usage at stream end).
type byteRing struct {
	max  int
	buf  []byte
	full bool
}

func newByteRing(max int) *byteRing {
	if max < 1 {
		max = 1
	}
	return &byteRing{max: max, buf: make([]byte, 0, max)}
}

func (r *byteRing) Write(p []byte) {
	if len(p) >= r.max {
		r.buf = append(r.buf[:0], p[len(p)-r.max:]...)
		r.full = true
		return
	}
	if len(r.buf)+len(p) <= r.max {
		r.buf = append(r.buf, p...)
		return
	}
	// drop from head
	need := len(r.buf) + len(p) - r.max
	r.buf = append(r.buf[need:], p...)
	r.full = true
}

func (r *byteRing) Bytes() []byte {
	return r.buf
}

// usageTokens is one usage object in either the chat.completions scheme
// (prompt_tokens/completion_tokens) or the Responses API scheme
// (input_tokens/output_tokens). total_tokens is shared.
type usageTokens struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
}

func (u usageTokens) normalize() (prompt, completion, total int64) {
	prompt = u.PromptTokens
	if prompt == 0 {
		prompt = u.InputTokens
	}
	completion = u.CompletionTokens
	if completion == 0 {
		completion = u.OutputTokens
	}
	total = u.TotalTokens
	if total == 0 && (prompt > 0 || completion > 0) {
		total = prompt + completion
	}
	return prompt, completion, total
}

// extractUsage reads token usage from a non-stream JSON response body. It
// accepts both the chat.completions field scheme (prompt_tokens/
// completion_tokens) and the Responses API scheme (input_tokens/output_tokens),
// and finds the usage object whether it sits at the top level ("usage", both
// non-stream shapes) or nested under "response.usage" (a Responses API
// response.completed SSE event).
func extractUsage(body []byte) (prompt, completion, total int64) {
	if len(body) == 0 {
		return 0, 0, 0
	}
	var m struct {
		Usage    *usageTokens `json:"usage"`
		Response *struct {
			Usage *usageTokens `json:"usage"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return 0, 0, 0
	}
	u := m.Usage
	if u == nil && m.Response != nil {
		u = m.Response.Usage
	}
	if u == nil {
		return 0, 0, 0
	}
	return u.normalize()
}

// extractUsageFromSSE scans SSE data lines for the last usage object (stream_options.include_usage).
func extractUsageFromSSE(body []byte) (prompt, completion, total int64) {
	if len(body) == 0 {
		return 0, 0, 0
	}
	// Walk lines; keep the last non-zero usage found.
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(line[len("data:"):])
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		if p, c, t := extractUsage(payload); t > 0 || p > 0 || c > 0 {
			prompt, completion, total = p, c, t
		}
	}
	return prompt, completion, total
}

// rewriteModelInBody sets JSON "model" to target and returns the new body.
func rewriteModelInBody(body []byte, target string) ([]byte, bool) {
	if len(body) == 0 || strings.TrimSpace(target) == "" {
		return body, false
	}
	m, err := decodeJSONObject(body)
	if err != nil {
		return body, false
	}
	m["model"] = target
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}

// decodeJSONObject parses with UseNumber so large ints / number formatting
// survive the re-marshal round-trip (float64 would corrupt them).
func decodeJSONObject(body []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	return m, nil
}

// clientIP delegates to ratelimit.ClientIP so client-IP trust policy is centralized.
func clientIP(r *http.Request) string {
	return ratelimit.ClientIP(r)
}

func newRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func copyHeaders(w http.ResponseWriter, hdr http.Header) {
	for k, vv := range hdr {
		if isHopHeader(k) {
			continue
		}
		if strings.EqualFold(k, "Content-Length") {
			continue
		}
		for _, v := range vv {
			w.Header().Add(k, v)
		}
	}
}

func isHopHeader(k string) bool {
	switch strings.ToLower(k) {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
		"te", "trailers", "transfer-encoding", "upgrade":
		return true
	default:
		return false
	}
}

func headersSent(w http.ResponseWriter) bool {
	return w.Header().Get("X-Gateway-Upstream-Status") != ""
}

func writeErr(w http.ResponseWriter, code int, errCode, msg string) {
	w.Header().Set("Content-Type", "application/json")
	if code == 429 {
		if w.Header().Get("Retry-After") == "" {
			w.Header().Set("Retry-After", "60")
		}
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "gateway_error",
			"code":    errCode,
		},
	})
}

func (h *Handler) log() *slog.Logger {
	if h.Log != nil {
		return h.Log
	}
	return slog.Default()
}

func NewHTTPClient(timeout time.Duration, maxConns int) *http.Client {
	return NewGuardedHTTPClient(timeout, maxConns, nil)
}

// NewGuardedHTTPClient builds the upstream client. timeout > 0 overrides the
// default 120s ResponseHeaderTimeout (no whole-request Timeout: streams may
// legitimately run long; body pacing is the handler's NonStreamTimeout /
// StreamIdleTimeout job). dialGuard, when non-nil, runs before every outbound
// connect with the post-resolution "ip:port" address and again on each
// redirect hop's host; a guard error aborts the dial / redirect. Redirects
// are capped at 5 hops.
func NewGuardedHTTPClient(timeout time.Duration, maxConns int, dialGuard func(network, address string) error) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if maxConns > 0 {
		tr.MaxIdleConns = maxConns
		tr.MaxConnsPerHost = maxConns
		tr.MaxIdleConnsPerHost = maxConns / 2
		if tr.MaxIdleConnsPerHost < 10 {
			tr.MaxIdleConnsPerHost = 10
		}
	}
	tr.IdleConnTimeout = 90 * time.Second
	if timeout > 0 {
		tr.ResponseHeaderTimeout = timeout
	} else {
		tr.ResponseHeaderTimeout = 120 * time.Second
	}
	client := &http.Client{
		Transport: tr,
		Timeout:   0,
	}
	if dialGuard != nil {
		dialer := &net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
			// Control runs after DNS resolution, so the guard sees the real
			// "ip:port" it is about to connect to (DNS-rebinding safe).
			Control: func(network, address string, _ syscall.RawConn) error {
				return dialGuard(network, address)
			},
		}
		tr.DialContext = dialer.DialContext
		// Redirect hops are re-checked by DialContext's Control after DNS
		// resolves the next host. Do not call dialGuard with an unresolved
		// hostname here — OutboundAddrGuard expects "ip:port" and would
		// reject every legitimate public hostname redirect.
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			return nil
		}
	}
	return client
}

// ParseRetryAfterSeconds is a helper for tests.
func ParseRetryAfterSeconds(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return n
}
