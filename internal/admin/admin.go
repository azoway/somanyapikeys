package admin

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/modelsync"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/runtimecfg"
	"github.com/azoway/somanyapikeys/internal/store"
)

type API struct {
	Store     *store.Store
	Pool      *keypool.Pool
	Probe     *probe.Worker
	LogClean  *logclean.Worker
	ModelSync *modelsync.Discoverer
	Notify    *notify.Notifier
	Config    *config.Config
	// Proxy is the full /v1 stack (auth + rate limit + proxy.Handler).
	// Used by admin chat to exercise the real client path with a selected access key.
	Proxy http.Handler
	// Log is optional; nil falls back to slog.Default().
	Log *slog.Logger

	// Build identity (ldflags from cmd/server). Empty fields are omitted from config JSON.
	Version string
	Commit  string
	Date    string

	rtOnce sync.Once
	rt     *runtimecfg.Manager
}

func (a *API) log() *slog.Logger {
	if a.Log != nil {
		return a.Log
	}
	return slog.Default()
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
	mux.HandleFunc("POST /admin/api/webhook/test", a.testWebhook)
	mux.HandleFunc("POST /admin/api/logs/cleanup", a.runLogCleanup)
	mux.HandleFunc("GET /admin/api/config", a.publicConfig)

	// One-click backup / restore (config bundle + online SQLite snapshot)
	mux.HandleFunc("GET /admin/api/backup/export", a.exportBackup)
	mux.HandleFunc("POST /admin/api/backup/db", a.backupDB)
	mux.HandleFunc("POST /admin/api/backup/import", a.importBackup)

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

	// Daily usage rollups (insert-time buckets; survive log trimming)
	mux.HandleFunc("GET /admin/api/usage/series", a.usageSeries)
	mux.HandleFunc("GET /admin/api/usage/daily", a.usageDaily)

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
	ver := strings.TrimSpace(a.Version)
	if ver == "" {
		ver = "dev"
	}
	out := map[string]any{
		"version":                      ver,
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
		"key_encryption":               a.Store.EncryptionEnabled(),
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
	if c := strings.TrimSpace(a.Commit); c != "" && c != "none" {
		out["commit"] = c
	}
	if d := strings.TrimSpace(a.Date); d != "" && d != "unknown" {
		out["build_date"] = d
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
	if a.Notify != nil {
		out["webhook_enabled"] = a.Notify.Enabled()
		out["webhook_url"] = a.Notify.URL()
		out["webhook_format"] = a.Notify.Format()
	}
	writeJSON(w, 200, out)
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

// runtime returns the shared settings manager so boot restore and this handler
// enforce the same keys and bounds. One instance per API: the Manager mutex
// only serializes concurrent PUTs if they all go through the same Manager.
func (a *API) runtime() *runtimecfg.Manager {
	a.rtOnce.Do(func() {
		a.rt = &runtimecfg.Manager{
			Store:    a.Store,
			Probe:    a.Probe,
			Pool:     a.Pool,
			LogClean: a.LogClean,
			Notify:   a.Notify,
			Cfg:      a.Config,
		}
	})
	return a.rt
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

// noStore marks a response as never cacheable. Applied to every endpoint that
// returns a full secret so proxies and browser caches cannot retain it.
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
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
