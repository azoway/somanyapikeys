package proxy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/metrics"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

// LogSink writes request/schedule logs (sync store or async buffer).
type LogSink interface {
	InsertRequestLog(ctx context.Context, l store.RequestLog) error
	InsertScheduleLog(ctx context.Context, l store.ScheduleLog) error
}

type Handler struct {
	DefaultUpstream string
	HTTPClient      *http.Client
	Pool            *keypool.Pool
	Store           *store.Store
	Logs            LogSink
	Metrics         *metrics.Registry
	MaxSwitch       int
	// StreamIncludeUsage injects stream_options.include_usage on streaming chat requests.
	StreamIncludeUsage bool
	Log                *slog.Logger
}

func (h *Handler) logs() LogSink {
	if h.Logs != nil {
		return h.Logs
	}
	return h.Store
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
	if stream && h.StreamIncludeUsage {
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
		finish()
		return
	}

	var lastStatus int
	var lastBody []byte
	var lastHdr http.Header
	var lastKey store.APIKey
	var lastErrMsg string
	var lastMapped string
	attempts := 0

	for i, key := range candidates {
		if i >= max {
			break
		}
		if i > 0 && h.Metrics != nil {
			h.Metrics.IncKeySwitch()
		}
		attempts++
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
		_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
			RequestID:   reqID,
			Attempt:     attempts,
			KeyID:       key.ID,
			KeyPrefix:   key.KeyPrefix,
			EndpointID:  key.EndpointID,
			EndpointURL: base,
			Priority:    key.Priority,
			Action:      "selected",
			Message:     schedMsg,
			CreatedAt:   time.Now().UTC(),
		})

		attemptStart := time.Now()
		status, respBody, hdr, err := h.forward(r.Context(), r, path, fwdBody, base, key.Key, stream, w)
		lat := time.Since(attemptStart)
		if h.Metrics != nil {
			h.Metrics.ObserveUpstream(err == nil && status >= 200 && status < 300, lat)
		}
		latMs := lat.Milliseconds()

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
			_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
				RequestID:   reqID,
				Attempt:     attempts,
				KeyID:       key.ID,
				KeyPrefix:   key.KeyPrefix,
				EndpointID:  key.EndpointID,
				EndpointURL: base,
				Priority:    key.Priority,
				Action:      "fail_switch",
				StatusCode:  0,
				Classify:    cr.Status,
				Message:     cr.Message,
				LatencyMs:   latMs,
				CreatedAt:   time.Now().UTC(),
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
			continue
		}

		// Streaming success path: headers already written; usage parsed from SSE body if available.
		if stream && status > 0 && headersSent(w) {
			success := status >= 200 && status < 300
			if success {
				_ = h.Pool.RecordSuccess(context.Background(), key.ID)
				_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
					RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
					EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
					Action: "success", StatusCode: status, LatencyMs: latMs, CreatedAt: time.Now().UTC(),
				})
			} else {
				cr := keypool.Classify(status, string(respBody))
				_ = h.Pool.RecordFailure(context.Background(), key.ID, cr)
				_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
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
			_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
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
		_ = h.Pool.RecordFailure(r.Context(), key.ID, cr)
		lastErrMsg = cr.Message
		h.log().Info("upstream non-2xx, maybe switch key",
			"key_id", key.ID, "status", status, "classify", cr.Status, "attempt", attempts, "request_id", reqID)

		// Do not retry non-retryable or bad request (not key related)
		if !cr.Retryable || (status == 400 && !strings.Contains(strings.ToLower(string(respBody)), "api key")) {
			_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
				RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
				EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
				Action: "fail_final", StatusCode: status, Classify: cr.Status, Message: cr.Message,
				LatencyMs: latMs, CreatedAt: time.Now().UTC(),
			})
			copyHeaders(w, hdr)
			setRetryAfter(w, status, hdr)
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

		action := "fail_switch"
		if i+1 >= max || i+1 >= len(candidates) {
			action = "fail_final"
		}
		_ = h.logs().InsertScheduleLog(context.Background(), store.ScheduleLog{
			RequestID: reqID, Attempt: attempts, KeyID: key.ID, KeyPrefix: key.KeyPrefix,
			EndpointID: key.EndpointID, EndpointURL: base, Priority: key.Priority,
			Action: action, StatusCode: status, Classify: cr.Status, Message: cr.Message,
			LatencyMs: latMs, CreatedAt: time.Now().UTC(),
		})
	}

	if lastStatus == 0 {
		writeErr(w, http.StatusBadGateway, "upstream_error", "all key attempts failed")
		reqLog.StatusCode = 502
		reqLog.ErrorMessage = "all key attempts failed"
		reqLog.Attempts = attempts
		reqLog.MappedModel = lastMapped
		finish()
		return
	}
	h.log().Warn("exhausted key switches", "last_key", lastKey.ID, "status", lastStatus, "request_id", reqID)
	if lastHdr != nil {
		copyHeaders(w, lastHdr)
		setRetryAfter(w, lastStatus, lastHdr)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-Id", reqID)
	w.Header().Set("X-Gateway-Key-Switches", fmt.Sprintf("%d", attempts))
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
	data := make([]map[string]any, 0, len(models))
	for _, m := range models {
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

// setRetryAfter propagates or synthesizes Retry-After on 429 responses.
func setRetryAfter(w http.ResponseWriter, status int, hdr http.Header) {
	if status != 429 {
		return
	}
	if hdr != nil {
		if v := hdr.Get("Retry-After"); v != "" {
			w.Header().Set("Retry-After", v)
			return
		}
	}
	if w.Header().Get("Retry-After") == "" {
		w.Header().Set("Retry-After", "60")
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

	req, err := http.NewRequestWithContext(ctx, orig.Method, url, bytes.NewReader(body))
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
		return 0, nil, nil, err
	}

	if stream && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		defer resp.Body.Close()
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
		// Ring-buffer the tail of the SSE stream so late usage events are kept.
		const maxUsageCapture = 256 << 10 // 256 KiB
		ring := newByteRing(maxUsageCapture)
		buf := make([]byte, 32*1024)
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				ring.Write(buf[:n])
				if _, werr := w.Write(buf[:n]); werr != nil {
					return resp.StatusCode, ring.Bytes(), resp.Header, werr
				}
				if flusher != nil {
					flusher.Flush()
				}
			}
			if readErr != nil {
				if readErr == io.EOF {
					return resp.StatusCode, ring.Bytes(), resp.Header, nil
				}
				return resp.StatusCode, ring.Bytes(), resp.Header, readErr
			}
		}
	}

	defer resp.Body.Close()
	respBody, err = io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return resp.StatusCode, nil, resp.Header, err
	}
	return resp.StatusCode, respBody, resp.Header, nil
}

func wantsStream(body []byte, r *http.Request) bool {
	if strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		return true
	}
	if len(body) == 0 {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return false
	}
	if v, ok := m["stream"].(bool); ok {
		return v
	}
	return false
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
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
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

// extractUsage reads OpenAI-compatible usage from a non-stream JSON response body.
func extractUsage(body []byte) (prompt, completion, total int64) {
	if len(body) == 0 {
		return 0, 0, 0
	}
	var m struct {
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &m); err != nil || m.Usage == nil {
		return 0, 0, 0
	}
	prompt = m.Usage.PromptTokens
	completion = m.Usage.CompletionTokens
	total = m.Usage.TotalTokens
	if total == 0 && (prompt > 0 || completion > 0) {
		total = prompt + completion
	}
	return prompt, completion, total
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
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body, false
	}
	m["model"] = target
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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
	_ = timeout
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
	tr.ResponseHeaderTimeout = 120 * time.Second
	return &http.Client{
		Transport: tr,
		Timeout:   0,
	}
}

// ParseRetryAfterSeconds is a helper for tests.
func ParseRetryAfterSeconds(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return n
}
