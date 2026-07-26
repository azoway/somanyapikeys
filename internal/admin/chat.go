package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/azoway/somanyapikeys/internal/probe"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionsReq struct {
	// Mode: "gateway" (default) walks full /v1 with access_key_id;
	// "upstream" pins a single pool key (same path as key test, multi-turn).
	Mode          string        `json:"mode"`
	AccessKeyID   int64         `json:"access_key_id"`
	UpstreamKeyID int64         `json:"upstream_key_id"`
	Model         string        `json:"model"`
	Messages      []chatMessage `json:"messages"`
	Temperature   *float64      `json:"temperature"`
	MaxTokens     int           `json:"max_tokens"`
	Stream        bool          `json:"stream"`
	UpdateStatus  *bool         `json:"update_status"` // upstream mode only
}

// chatCompletions powers the admin Chat page.
func (a *API) chatCompletions(w http.ResponseWriter, r *http.Request) {
	var req chatCompletionsReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "gateway"
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		writeErr(w, 400, "model is required")
		return
	}
	if len(req.Messages) == 0 {
		writeErr(w, 400, "messages is required")
		return
	}
	// Normalize / cap messages
	msgs := make([]map[string]string, 0, len(req.Messages))
	for _, m := range req.Messages {
		role := strings.TrimSpace(m.Role)
		content := strings.TrimSpace(m.Content)
		if role == "" || content == "" {
			continue
		}
		if role != "system" && role != "user" && role != "assistant" {
			writeErr(w, 400, "invalid message role: "+role)
			return
		}
		if len(content) > 100_000 {
			content = content[:100_000]
		}
		msgs = append(msgs, map[string]string{"role": role, "content": content})
	}
	if len(msgs) == 0 {
		writeErr(w, 400, "no valid messages")
		return
	}
	if len(msgs) > 100 {
		writeErr(w, 400, "too many messages (max 100)")
		return
	}
	maxTok := req.MaxTokens
	if maxTok <= 0 {
		maxTok = 1024
	}
	if maxTok > 8192 {
		maxTok = 8192
	}

	switch mode {
	case "gateway":
		a.chatGateway(w, r, req, model, msgs, maxTok)
	case "upstream":
		a.chatUpstream(w, r, req, model, msgs, maxTok)
	default:
		writeErr(w, 400, "mode must be gateway or upstream")
	}
}

func (a *API) chatGateway(w http.ResponseWriter, r *http.Request, req chatCompletionsReq, model string, msgs []map[string]string, maxTok int) {
	if a.Proxy == nil {
		writeErr(w, 503, "gateway proxy not configured")
		return
	}
	if req.AccessKeyID <= 0 {
		writeErr(w, 400, "access_key_id is required for gateway mode")
		return
	}
	ak, err := a.Store.GetAccessKey(r.Context(), req.AccessKeyID, true)
	if err != nil || ak == nil {
		writeErr(w, 404, "access key not found")
		return
	}
	if !ak.Enabled {
		writeErr(w, 400, "access key is disabled")
		return
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_chat", "access_key", ak.ID, "mode=gateway model="+model)

	bodyMap := map[string]any{
		"model":      model,
		"messages":   msgs,
		"max_tokens": maxTok,
		"stream":     req.Stream,
	}
	if req.Temperature != nil {
		bodyMap["temperature"] = *req.Temperature
	}
	payload, err := json.Marshal(bodyMap)
	if err != nil {
		writeErr(w, 500, "encode request failed")
		return
	}

	proxyReq, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	proxyReq.Header.Set("Authorization", "Bearer "+ak.Key)
	proxyReq.Header.Set("Content-Type", "application/json")
	proxyReq.Header.Set("Accept", "application/json")
	if req.Stream {
		proxyReq.Header.Set("Accept", "text/event-stream")
	}
	// Preserve the client IP for gateway rate limit / logs. Only an existing
	// forwarded chain is copied; RemoteAddr carries the peer itself, so
	// fabricating a header from it would just spoof our own hop.
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		proxyReq.Header.Set("X-Forwarded-For", ip)
	}
	proxyReq.RemoteAddr = r.RemoteAddr
	proxyReq.Header.Set("X-Admin-Chat", "1")

	if req.Stream {
		// Stream upstream SSE directly to the admin browser.
		a.Proxy.ServeHTTP(w, proxyReq)
		return
	}

	// Non-stream: buffer so we can return a stable JSON envelope with gateway meta.
	rec := newResponseBuffer()
	a.Proxy.ServeHTTP(rec, proxyReq)
	// Prefer upstream/gateway Content-Type when present.
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	// Propagate useful gateway headers for the UI.
	for _, h := range []string{
		"X-Request-Id", "X-Gateway-Key-Id", "X-Gateway-Key-Switches",
		"X-Gateway-Mapped-Model", "X-Gateway-Capacity", "Retry-After",
	} {
		if v := rec.Header().Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(rec.Code)
	// Always return raw upstream/gateway body (OpenAI shape or gateway_error).
	_, _ = w.Write(rec.Body.Bytes())
}

func (a *API) chatUpstream(w http.ResponseWriter, r *http.Request, req chatCompletionsReq, model string, msgs []map[string]string, maxTok int) {
	if req.UpstreamKeyID <= 0 {
		writeErr(w, 400, "upstream_key_id is required for upstream mode")
		return
	}
	if req.Stream {
		writeErr(w, 400, "stream is not supported in upstream mode; use gateway mode")
		return
	}
	update := false // interactive chat should not flip pool status by default
	if req.UpdateStatus != nil {
		update = *req.UpdateStatus
	}
	// Apply model mapping for this key's endpoint.
	k, err := a.Store.GetKey(r.Context(), req.UpstreamKeyID)
	if err == nil && k != nil {
		if target, err := a.Store.ResolveModelMap(r.Context(), model, k.EndpointID); err == nil && target != "" {
			model = target
		}
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_chat", "api_key", req.UpstreamKeyID, "mode=upstream model="+model)

	res, err := a.Probe.ChatTest(r.Context(), req.UpstreamKeyID, probe.ChatTestOpts{
		Model:        model,
		Messages:     msgs,
		MaxTokens:    maxTok,
		Temperature:  req.Temperature,
		UpdateStatus: update,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Shape similar to OpenAI so the chat UI can share parsers.
	out := map[string]any{
		"ok":             res.OK,
		"status_code":    res.StatusCode,
		"latency_ms":     res.LatencyMs,
		"model":          res.Model,
		"response_model": res.ResponseModel,
		"key_id":         res.KeyID,
		"key_prefix":     res.KeyPrefix,
		"endpoint_id":    res.EndpointID,
		"endpoint_url":   res.EndpointURL,
		"classify":       res.Status,
		"error_message":  res.ErrorMessage,
		"content":        res.Content,
	}
	if res.OK && res.Content != "" {
		out["choices"] = []map[string]any{
			{"index": 0, "message": map[string]any{"role": "assistant", "content": res.Content}, "finish_reason": "stop"},
		}
	}
	writeJSON(w, 200, out)
}
