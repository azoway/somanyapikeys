package admin

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/config"
	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/logclean"
	"github.com/azaslaq/somanyapikeys/internal/modelsync"
	"github.com/azaslaq/somanyapikeys/internal/probe"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

type API struct {
	Store     *store.Store
	Pool      *keypool.Pool
	Probe     *probe.Worker
	LogClean  *logclean.Worker
	ModelSync *modelsync.Discoverer
	Config    *config.Config
	// Proxy is the full /v1 stack (auth + rate limit + proxy.Handler).
	// Used by admin chat to exercise the real client path with a selected access key.
	Proxy http.Handler
}

func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin/api/health", a.health)
	mux.HandleFunc("GET /admin/api/stats", a.stats)
	mux.HandleFunc("GET /admin/api/keys", a.listKeys)
	mux.HandleFunc("POST /admin/api/keys/import", a.importKeys)
	mux.HandleFunc("GET /admin/api/keys/export", a.exportKeys)
	mux.HandleFunc("POST /admin/api/keys/batch", a.batchKeys)
	mux.HandleFunc("PATCH /admin/api/keys/{id}", a.patchKey)
	mux.HandleFunc("DELETE /admin/api/keys/{id}", a.deleteKey)
	mux.HandleFunc("POST /admin/api/probe", a.probe)
	mux.HandleFunc("POST /admin/api/keys/{id}/test", a.testKey)
	// Interactive multi-turn chat (gateway pool or single upstream key).
	mux.HandleFunc("POST /admin/api/chat/completions", a.chatCompletions)
	mux.HandleFunc("GET /admin/api/settings", a.getSettings)
	mux.HandleFunc("PUT /admin/api/settings", a.putSettings)
	mux.HandleFunc("POST /admin/api/logs/cleanup", a.runLogCleanup)
	mux.HandleFunc("GET /admin/api/config", a.publicConfig)

	// Client access keys (call /v1) — not upstream pool keys
	mux.HandleFunc("GET /admin/api/access-keys", a.listAccessKeys)
	mux.HandleFunc("GET /admin/api/access-keys/{id}", a.getAccessKey)
	mux.HandleFunc("POST /admin/api/access-keys", a.createAccessKey)
	mux.HandleFunc("PATCH /admin/api/access-keys/{id}", a.patchAccessKey)
	mux.HandleFunc("DELETE /admin/api/access-keys/{id}", a.deleteAccessKey)

	// Admin login token (console) — reveal / rotate
	mux.HandleFunc("GET /admin/api/admin-token", a.getAdminToken)
	mux.HandleFunc("POST /admin/api/admin-token/rotate", a.rotateAdminToken)

	mux.HandleFunc("GET /admin/api/endpoints", a.listEndpoints)
	mux.HandleFunc("POST /admin/api/endpoints", a.createEndpoint)
	mux.HandleFunc("PATCH /admin/api/endpoints/{id}", a.patchEndpoint)
	mux.HandleFunc("DELETE /admin/api/endpoints/{id}", a.deleteEndpoint)

	mux.HandleFunc("GET /admin/api/logs/requests", a.listRequestLogs)
	mux.HandleFunc("GET /admin/api/logs/schedule", a.listScheduleLogs)

	mux.HandleFunc("GET /admin/api/models", a.listDiscoveredModels)
	mux.HandleFunc("POST /admin/api/models/discover", a.discoverModels)
	mux.HandleFunc("GET /admin/api/model-maps", a.listModelMaps)
	mux.HandleFunc("POST /admin/api/model-maps", a.createModelMap)
	mux.HandleFunc("POST /admin/api/model-maps/import", a.importModelMaps)
	mux.HandleFunc("PATCH /admin/api/model-maps/{id}", a.patchModelMap)
	mux.HandleFunc("DELETE /admin/api/model-maps/{id}", a.deleteModelMap)
}

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "time": time.Now().UTC()})
}

func (a *API) publicConfig(w http.ResponseWriter, r *http.Request) {
	accessN, _ := a.Store.CountAccessKeys(r.Context())
	out := map[string]any{
		"upstream":                     a.Config.Upstream,
		"listen":                       a.Config.Listen,
		"retry_max_key_switches":       a.Config.RetryMaxKeySwitches,
		"rate_limit_cooldown":          a.Config.RateLimitCooldown.String(),
		"capacity_cooldown":            a.Config.CapacityCooldown.String(),
		"capacity_same_key_retries":    a.Config.CapacitySameKeyRetries,
		"capacity_retry_base":          a.Config.CapacityRetryBase.String(),
		"endpoint_model_max_inflight":  a.Config.EndpointModelMaxInflight,
		"endpoint_model_inflight_wait": a.Config.EndpointModelInflightWait.String(),
		"probe_enabled":                a.Probe.Enabled(),
		"probe_interval":               a.Probe.Interval().String(),
		"probe_auto_disable":           a.Pool.AutoDisable(),
		"probe_running":                a.Probe.Running(),
		"probe_smart":                  a.Probe.Smart(),
		"stream_include_usage":         a.Config.StreamIncludeUsage,
		"key_encryption":               store.EncryptionEnabled(),
		"async_logs":                   a.Config.AsyncLogs,
		"metrics_enabled":              a.Config.MetricsEnabled,
		"metrics_auth":                 a.Config.MetricsAuth,
		"gateway_rate_limit":           a.Config.GatewayRateLimitPerMin,
		"allow_private_endpoints":      a.Config.AllowPrivateEndpoints,
		"cors_configured":              len(a.Config.CORSOrigins) > 0,
		"access_keys_count":            accessN,
		"legacy_gateway_token":         a.Config.GatewayToken != "",
		"base_url_hint":                "/v1",
	}
	if path, _ := a.Store.GetMeta(r.Context(), store.MetaCredentialsNote); path != "" {
		out["credentials_file"] = path
	}
	if a.LogClean != nil {
		out["log_cleanup_enabled"] = a.LogClean.Enabled()
		out["log_cleanup_interval"] = a.LogClean.Interval().String()
		out["log_keep_request"] = a.LogClean.KeepRequest()
		out["log_keep_schedule"] = a.LogClean.KeepSchedule()
	}
	writeJSON(w, 200, out)
}

func (a *API) listAccessKeys(w http.ResponseWriter, r *http.Request) {
	f := store.AccessKeyFilter{}
	f.Offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	f.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	if e := r.URL.Query().Get("enabled"); e == "true" || e == "1" {
		v := true
		f.Enabled = &v
	} else if e == "false" || e == "0" {
		v := false
		f.Enabled = &v
	}
	items, total, err := a.Store.ListAccessKeys(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.AccessKey{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

// getAccessKey returns one client key including the full secret (admin only).
func (a *API) getAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	ak, err := a.Store.GetAccessKey(r.Context(), id, true)
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "access_key_reveal", "access_key", id, "prefix="+ak.KeyPrefix)
	writeJSON(w, 200, ak)
}

type createAccessKeyReq struct {
	Label string `json:"label"`
	Key   string `json:"key"` // optional custom secret; empty = auto-generate
}

func (a *API) createAccessKey(w http.ResponseWriter, r *http.Request) {
	var req createAccessKeyReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	ak, err := a.Store.CreateAccessKey(r.Context(), req.Label, req.Key)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// full key only in this response
	writeJSON(w, 200, ak)
}

type patchAccessKeyReq struct {
	Label           *string `json:"label"`
	Enabled         *bool   `json:"enabled"`
	RateLimitPerMin *int    `json:"rate_limit_per_min"`
}

func (a *API) patchAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req patchAccessKeyReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if req.Label != nil {
		if err := a.Store.UpdateAccessKeyLabel(r.Context(), id, *req.Label); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.Enabled != nil {
		if err := a.Store.SetAccessKeyEnabled(r.Context(), id, *req.Enabled); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.RateLimitPerMin != nil {
		if err := a.Store.SetAccessKeyRateLimit(r.Context(), id, *req.RateLimitPerMin); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (a *API) deleteAccessKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteAccessKey(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// getAdminToken reveals the current admin login secret (audit logged).
func (a *API) getAdminToken(w http.ResponseWriter, r *http.Request) {
	tok := a.Config.GetAdminToken()
	if tok == "" {
		// fallback to store
		plain, err := store.AdminTokenFromStore(r.Context(), a.Store)
		if err != nil || plain == "" {
			writeErr(w, 404, "admin token not found")
			return
		}
		tok = plain
	}
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_token_reveal", "admin_token", 0, "prefix="+store.KeyPrefix(tok))
	writeJSON(w, 200, map[string]any{
		"key":        tok,
		"key_prefix": store.KeyPrefix(tok),
		"source":     "runtime",
	})
}

// rotateAdminToken generates a new admin token, persists it, and updates live config.
// The response includes the new full secret once; old sessions become invalid.
func (a *API) rotateAdminToken(w http.ResponseWriter, r *http.Request) {
	newTok, err := a.Store.RotateAdminToken(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	a.Config.SetAdminToken(newTok)
	_ = a.Store.InsertAdminAudit(r.Context(), "admin_token_rotate", "admin_token", 0, "prefix="+store.KeyPrefix(newTok))
	writeJSON(w, 200, map[string]any{
		"ok":         true,
		"key":        newTok,
		"key_prefix": store.KeyPrefix(newTok),
		"message":    "admin token rotated; update browser login and credentials file",
	})
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	st, err := a.Store.Stats(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	st.ProbeEnabled = a.Probe.Enabled()
	st.ProbeAutoDisable = a.Pool.AutoDisable()
	writeJSON(w, 200, st)
}

func (a *API) listKeys(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.KeyFilter{
		Status: q.Get("status"),
		Query:  q.Get("q"),
	}
	if e := q.Get("enabled"); e == "true" || e == "1" {
		v := true
		f.Enabled = &v
	} else if e == "false" || e == "0" {
		v := false
		f.Enabled = &v
	}
	if ep := q.Get("endpoint_id"); ep != "" {
		if id, err := strconv.ParseInt(ep, 10, 64); err == nil {
			f.EndpointID = &id
		}
	}
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f.Limit == 0 {
		f.Limit = 50
	}
	keys, total, err := a.Store.ListKeys(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if keys == nil {
		keys = []store.APIKey{}
	}
	writeJSON(w, 200, map[string]any{
		"items":  keys,
		"total":  total,
		"offset": f.Offset,
		"limit":  f.Limit,
	})
}

type importReq struct {
	Keys       string   `json:"keys"`
	Label      string   `json:"label"`
	Lines      []string `json:"lines"`
	EndpointID int64    `json:"endpoint_id"`
	Priority   *int     `json:"priority"`
}

func (a *API) importKeys(w http.ResponseWriter, r *http.Request) {
	var req importReq
	ct := r.Header.Get("Content-Type")
	if strings.Contains(ct, "application/json") {
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeErr(w, 400, "invalid json: "+err.Error())
			return
		}
	} else {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		req.Keys = string(b)
	}
	var lines []string
	if len(req.Lines) > 0 {
		lines = req.Lines
	} else {
		lines = splitLines(req.Keys)
	}
	prio := 100
	if req.Priority != nil {
		prio = *req.Priority
	}
	res, err := a.Store.ImportKeys(r.Context(), store.ImportOpts{
		Keys:       lines,
		Label:      req.Label,
		EndpointID: req.EndpointID,
		Priority:   prio,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (a *API) exportKeys(w http.ResponseWriter, r *http.Request) {
	onlyEnabled := r.URL.Query().Get("enabled") == "1" || r.URL.Query().Get("enabled") == "true"
	keys, err := a.Store.ExportKeys(r.Context(), onlyEnabled)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	format := r.URL.Query().Get("format")
	if format == "json" {
		writeJSON(w, 200, map[string]any{"keys": keys, "count": len(keys)})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=apikeys.txt")
	w.WriteHeader(200)
	_, _ = w.Write([]byte(strings.Join(keys, "\n")))
	if len(keys) > 0 {
		_, _ = w.Write([]byte("\n"))
	}
}

type batchReq struct {
	Action string  `json:"action"`
	IDs    []int64 `json:"ids"`
	Status string  `json:"status"`
}

func (a *API) batchKeys(w http.ResponseWriter, r *http.Request) {
	var req batchReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	var n int64
	var err error
	switch req.Action {
	case "enable":
		n, err = a.Store.SetEnabled(r.Context(), req.IDs, true)
	case "disable":
		n, err = a.Store.SetEnabled(r.Context(), req.IDs, false)
	case "delete":
		n, err = a.Store.DeleteKeys(r.Context(), req.IDs)
	case "enable_status":
		n, err = a.Store.SetEnabledByFilter(r.Context(), req.Status, true)
	case "disable_status":
		n, err = a.Store.SetEnabledByFilter(r.Context(), req.Status, false)
	case "delete_status":
		n, err = a.Store.DeleteByStatus(r.Context(), req.Status)
	default:
		writeErr(w, 400, "unknown action")
		return
	}
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, store.BatchResult{Affected: n})
}

type patchReq struct {
	Label      *string `json:"label"`
	Enabled    *bool   `json:"enabled"`
	Priority   *int    `json:"priority"`
	EndpointID *int64  `json:"endpoint_id"`
}

func (a *API) patchKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req patchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateKey(r.Context(), id, req.Label, req.Enabled, req.Priority, req.EndpointID); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	k, err := a.Store.GetKey(r.Context(), id)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if k == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, k.Public())
}

func (a *API) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	n, err := a.Store.DeleteKeys(r.Context(), []int64{id})
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, store.BatchResult{Affected: n})
}

type probeReq struct {
	IDs []int64 `json:"ids"`
	All bool    `json:"all"`
}

func (a *API) probe(w http.ResponseWriter, r *http.Request) {
	var req probeReq
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
	var (
		res *probe.RunResult
		err error
	)
	if len(req.IDs) > 0 {
		res, err = a.Probe.RunIDs(r.Context(), req.IDs)
	} else {
		res, err = a.Probe.RunAll(r.Context())
	}
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

type keyTestReq struct {
	Model        string `json:"model"`
	Message      string `json:"message"`
	MaxTokens    int    `json:"max_tokens"`
	UpdateStatus *bool  `json:"update_status"`
}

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
	// Preserve client IP for gateway IP rate limit / logs when possible.
	if ip := r.Header.Get("X-Forwarded-For"); ip != "" {
		proxyReq.Header.Set("X-Forwarded-For", ip)
	} else if r.RemoteAddr != "" {
		proxyReq.Header.Set("X-Forwarded-For", r.RemoteAddr)
	}
	proxyReq.RemoteAddr = r.RemoteAddr
	proxyReq.Header.Set("X-Admin-Chat", "1")

	if req.Stream {
		// Stream upstream SSE directly to the admin browser.
		a.Proxy.ServeHTTP(w, proxyReq)
		return
	}

	// Non-stream: buffer so we can return a stable JSON envelope with gateway meta.
	rec := httptest.NewRecorder()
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

// testKey runs an interactive chat/completions against one key and returns the full response.
func (a *API) testKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req keyTestReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && err != io.EOF {
		writeErr(w, 400, "invalid json")
		return
	}
	update := true
	if req.UpdateStatus != nil {
		update = *req.UpdateStatus
	}
	// Apply model mapping if client-facing name is configured.
	model := strings.TrimSpace(req.Model)
	if model != "" {
		k, err := a.Store.GetKey(r.Context(), id)
		if err == nil && k != nil {
			if target, err := a.Store.ResolveModelMap(r.Context(), model, k.EndpointID); err == nil && target != "" {
				model = target
			}
		}
	}
	res, err := a.Probe.ChatTest(r.Context(), id, probe.ChatTestOpts{
		Model:        model,
		Message:      req.Message,
		MaxTokens:    req.MaxTokens,
		UpdateStatus: update,
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (a *API) getSettings(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"probe_enabled":        a.Probe.Enabled(),
		"probe_auto_disable":   a.Pool.AutoDisable(),
		"probe_interval":       a.Probe.Interval().String(),
		"probe_concurrency":    a.Config.ProbeConcurrency,
		"probe_running":        a.Probe.Running(),
		"probe_smart":          a.Probe.Smart(),
		"stream_include_usage": a.Config.StreamIncludeUsage,
	}
	if a.LogClean != nil {
		out["log_cleanup_enabled"] = a.LogClean.Enabled()
		out["log_cleanup_interval"] = a.LogClean.Interval().String()
		out["log_keep_request"] = a.LogClean.KeepRequest()
		out["log_keep_schedule"] = a.LogClean.KeepSchedule()
		out["log_cleanup_running"] = a.LogClean.Running()
		if t := a.LogClean.LastRunAt(); t != nil {
			out["log_cleanup_last_at"] = t.Format(time.RFC3339)
		} else if v, _ := a.Store.GetMeta(r.Context(), "log_cleanup_last_at"); v != "" {
			out["log_cleanup_last_at"] = v
		}
		delR, delS := a.LogClean.LastDeleted()
		out["log_cleanup_last_deleted_request"] = delR
		out["log_cleanup_last_deleted_schedule"] = delS
	}
	if reqN, schedN, err := a.Store.LogCounts(r.Context()); err == nil {
		out["log_request_count"] = reqN
		out["log_schedule_count"] = schedN
	}
	writeJSON(w, 200, out)
}

type settingsReq struct {
	ProbeEnabled       *bool   `json:"probe_enabled"`
	ProbeAutoDisable   *bool   `json:"probe_auto_disable"`
	ProbeInterval      *string `json:"probe_interval"`
	ProbeSmart         *bool   `json:"probe_smart"`
	LogCleanupEnabled  *bool   `json:"log_cleanup_enabled"`
	LogCleanupInterval *string `json:"log_cleanup_interval"`
	LogKeepRequest     *int    `json:"log_keep_request"`
	LogKeepSchedule    *int    `json:"log_keep_schedule"`
}

func (a *API) putSettings(w http.ResponseWriter, r *http.Request) {
	var req settingsReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if req.ProbeEnabled != nil {
		a.Probe.SetEnabled(*req.ProbeEnabled)
		_ = a.Store.SetMeta(r.Context(), "probe_enabled", strconv.FormatBool(*req.ProbeEnabled))
	}
	if req.ProbeAutoDisable != nil {
		a.Pool.SetAutoDisable(*req.ProbeAutoDisable)
		_ = a.Store.SetMeta(r.Context(), "probe_auto_disable", strconv.FormatBool(*req.ProbeAutoDisable))
	}
	if req.ProbeSmart != nil {
		a.Probe.SetSmart(*req.ProbeSmart)
		_ = a.Store.SetMeta(r.Context(), "probe_smart", strconv.FormatBool(*req.ProbeSmart))
	}
	if req.ProbeInterval != nil {
		d, err := config.ParseFlexibleDuration(strings.TrimSpace(*req.ProbeInterval))
		if err != nil {
			writeErr(w, 400, "invalid probe_interval, use Go duration like 5m, 30m, 1h, 7d (max 365d)")
			return
		}
		if d < time.Minute {
			writeErr(w, 400, "probe_interval minimum is 1m")
			return
		}
		if d > 365*24*time.Hour {
			writeErr(w, 400, "probe_interval maximum is 365d")
			return
		}
		a.Probe.SetInterval(d)
		_ = a.Store.SetMeta(r.Context(), "probe_interval", d.String())
	}

	if a.LogClean != nil {
		if req.LogCleanupEnabled != nil {
			a.LogClean.SetEnabled(*req.LogCleanupEnabled)
			_ = a.Store.SetMeta(r.Context(), "log_cleanup_enabled", strconv.FormatBool(*req.LogCleanupEnabled))
		}
		if req.LogCleanupInterval != nil {
			d, err := time.ParseDuration(strings.TrimSpace(*req.LogCleanupInterval))
			if err != nil {
				writeErr(w, 400, "invalid log_cleanup_interval, use Go duration like 1h, 6h")
				return
			}
			if d < time.Minute {
				writeErr(w, 400, "log_cleanup_interval minimum is 1m")
				return
			}
			if d > 24*time.Hour {
				writeErr(w, 400, "log_cleanup_interval maximum is 24h")
				return
			}
			a.LogClean.SetInterval(d)
			_ = a.Store.SetMeta(r.Context(), "log_cleanup_interval", d.String())
		}
		keepReq := a.LogClean.KeepRequest()
		keepSched := a.LogClean.KeepSchedule()
		changed := false
		if req.LogKeepRequest != nil {
			if *req.LogKeepRequest < 100 || *req.LogKeepRequest > 1_000_000 {
				writeErr(w, 400, "log_keep_request must be 100–1000000")
				return
			}
			keepReq = *req.LogKeepRequest
			changed = true
		}
		if req.LogKeepSchedule != nil {
			if *req.LogKeepSchedule < 100 || *req.LogKeepSchedule > 3_000_000 {
				writeErr(w, 400, "log_keep_schedule must be 100–3000000")
				return
			}
			keepSched = *req.LogKeepSchedule
			changed = true
		}
		if changed {
			a.LogClean.SetKeep(keepReq, keepSched)
			_ = a.Store.SetMeta(r.Context(), "log_keep_request", strconv.Itoa(a.LogClean.KeepRequest()))
			_ = a.Store.SetMeta(r.Context(), "log_keep_schedule", strconv.Itoa(a.LogClean.KeepSchedule()))
		}
	}
	a.getSettings(w, r)
}

func (a *API) runLogCleanup(w http.ResponseWriter, r *http.Request) {
	if a.LogClean == nil {
		writeErr(w, 503, "log cleanup not available")
		return
	}
	res, err := a.LogClean.Run(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if res == nil {
		writeJSON(w, 200, map[string]any{"ok": true, "message": "cleanup already running"})
		return
	}
	writeJSON(w, 200, res)
}

/* ── Endpoints ── */

func (a *API) listEndpoints(w http.ResponseWriter, r *http.Request) {
	eps, err := a.Store.ListEndpoints(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if eps == nil {
		eps = []store.Endpoint{}
	}
	writeJSON(w, 200, map[string]any{"items": eps})
}

type endpointCreateReq struct {
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
}

func (a *API) createEndpoint(w http.ResponseWriter, r *http.Request) {
	var req endpointCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	ep, err := a.Store.CreateEndpoint(r.Context(), req.Name, req.BaseURL)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, ep)
}

type endpointPatchReq struct {
	Name    *string `json:"name"`
	Enabled *bool   `json:"enabled"`
}

func (a *API) patchEndpoint(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req endpointPatchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateEndpoint(r.Context(), id, req.Name, req.Enabled); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	ep, err := a.Store.GetEndpoint(r.Context(), id)
	if err != nil || ep == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, ep)
}

func (a *API) deleteEndpoint(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteEndpoint(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

/* ── Models discovery + maps ── */

func (a *API) listDiscoveredModels(w http.ResponseWriter, r *http.Request) {
	var epID int64
	if v := r.URL.Query().Get("endpoint_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeErr(w, 400, "bad endpoint_id")
			return
		}
		epID = id
	}
	items, err := a.Store.ListDiscoveredModels(r.Context(), epID)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.DiscoveredModel{}
	}
	total, _ := a.Store.CountDiscoveredModels(r.Context(), epID)
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
}

type discoverReq struct {
	EndpointID *int64 `json:"endpoint_id"`
	All        bool   `json:"all"`
}

func (a *API) discoverModels(w http.ResponseWriter, r *http.Request) {
	if a.ModelSync == nil {
		writeErr(w, 503, "model discovery not available")
		return
	}
	var req discoverReq
	_ = json.NewDecoder(r.Body).Decode(&req)

	if req.All || req.EndpointID == nil {
		results, err := a.ModelSync.DiscoverAll(r.Context())
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		if results == nil {
			results = []modelsync.DiscoverResult{}
		}
		ok := 0
		for _, x := range results {
			if x.Error == "" {
				ok++
			}
		}
		writeJSON(w, 200, map[string]any{"results": results, "endpoints_ok": ok, "endpoints_total": len(results)})
		return
	}
	res, err := a.ModelSync.DiscoverEndpoint(r.Context(), *req.EndpointID)
	if err != nil {
		// still return partial result with error for UI
		if res != nil {
			writeJSON(w, 200, map[string]any{"results": []any{res}, "endpoints_ok": 0, "endpoints_total": 1})
			return
		}
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"results": []any{res}, "endpoints_ok": 1, "endpoints_total": 1})
}

func (a *API) listModelMaps(w http.ResponseWriter, r *http.Request) {
	items, err := a.Store.ListModelMaps(r.Context())
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.ModelMap{}
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

type modelMapCreateReq struct {
	ClientModel string `json:"client_model"`
	TargetModel string `json:"target_model"`
	EndpointID  int64  `json:"endpoint_id"`
	Note        string `json:"note"`
}

func (a *API) createModelMap(w http.ResponseWriter, r *http.Request) {
	var req modelMapCreateReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	m, err := a.Store.CreateModelMap(r.Context(), req.ClientModel, req.TargetModel, req.EndpointID, req.Note)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, m)
}

type modelMapImportReq struct {
	// Items for structured import
	Items []store.ModelMapImportItem `json:"items"`
	// Or text lines: client_model,target_model[,endpoint_id][,note]
	Text string `json:"text"`
}

func (a *API) importModelMaps(w http.ResponseWriter, r *http.Request) {
	var req modelMapImportReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	items := req.Items
	if len(items) == 0 && strings.TrimSpace(req.Text) != "" {
		// CSV lines: do NOT use splitLines (it splits on commas for key paste).
		raw := strings.ReplaceAll(req.Text, "\r\n", "\n")
		raw = strings.ReplaceAll(raw, "\r", "\n")
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			parts := strings.Split(line, ",")
			if len(parts) < 2 {
				continue
			}
			it := store.ModelMapImportItem{
				ClientModel: strings.TrimSpace(parts[0]),
				TargetModel: strings.TrimSpace(parts[1]),
			}
			if len(parts) >= 3 {
				if id, err := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64); err == nil {
					it.EndpointID = id
				} else {
					it.Note = strings.TrimSpace(parts[2])
				}
			}
			if len(parts) >= 4 {
				it.Note = strings.TrimSpace(strings.Join(parts[3:], ","))
			}
			items = append(items, it)
		}
	}
	res, err := a.Store.ImportModelMaps(r.Context(), items)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

type modelMapPatchReq struct {
	TargetModel *string `json:"target_model"`
	EndpointID  *int64  `json:"endpoint_id"`
	Enabled     *bool   `json:"enabled"`
	Note        *string `json:"note"`
}

func (a *API) patchModelMap(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	var req modelMapPatchReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "invalid json")
		return
	}
	if err := a.Store.UpdateModelMap(r.Context(), id, req.TargetModel, req.EndpointID, req.Enabled, req.Note); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	m, err := a.Store.GetModelMap(r.Context(), id)
	if err != nil || m == nil {
		writeErr(w, 404, "not found")
		return
	}
	writeJSON(w, 200, m)
}

func (a *API) deleteModelMap(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeErr(w, 400, "bad id")
		return
	}
	if err := a.Store.DeleteModelMap(r.Context(), id); err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

/* ── Logs ── */

func (a *API) listRequestLogs(w http.ResponseWriter, r *http.Request) {
	f := parseLogFilter(r)
	items, total, err := a.Store.ListRequestLogs(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.RequestLog{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": f.Offset, "limit": f.Limit})
}

func (a *API) listScheduleLogs(w http.ResponseWriter, r *http.Request) {
	f := parseLogFilter(r)
	items, total, err := a.Store.ListScheduleLogs(r.Context(), f)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	if items == nil {
		items = []store.ScheduleLog{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": f.Offset, "limit": f.Limit})
}

func parseLogFilter(r *http.Request) store.LogFilter {
	q := r.URL.Query()
	f := store.LogFilter{RequestID: q.Get("request_id")}
	if kid := q.Get("key_id"); kid != "" {
		if id, err := strconv.ParseInt(kid, 10, 64); err == nil {
			f.KeyID = &id
		}
	}
	if s := q.Get("success"); s == "true" || s == "1" {
		v := true
		f.Success = &v
	} else if s == "false" || s == "0" {
		v := false
		f.Success = &v
	}
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	if f.Limit == 0 {
		f.Limit = 50
	}
	return f
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, ",", "\n")
	s = strings.ReplaceAll(s, ";", "\n")
	raw := strings.Split(s, "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}
