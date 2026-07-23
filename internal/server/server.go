package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/admin"
	"github.com/azaslaq/somanyapikeys/internal/auth"
	"github.com/azaslaq/somanyapikeys/internal/config"
	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/logclean"
	"github.com/azaslaq/somanyapikeys/internal/metrics"
	"github.com/azaslaq/somanyapikeys/internal/modelsync"
	"github.com/azaslaq/somanyapikeys/internal/probe"
	"github.com/azaslaq/somanyapikeys/internal/proxy"
	"github.com/azaslaq/somanyapikeys/internal/ratelimit"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

type Options struct {
	Config    *config.Config
	Store     *store.Store
	Pool      *keypool.Pool
	Probe     *probe.Worker
	LogClean  *logclean.Worker
	ModelSync *modelsync.Discoverer
	Logs      proxy.LogSink
	Metrics   *metrics.Registry
	WebFS     fs.FS
	Log       *slog.Logger
}

func New(opts Options) http.Handler {
	mux := http.NewServeMux()
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}

	client := proxy.NewHTTPClient(0, opts.Config.GlobalUpstreamMaxConns)
	ph := &proxy.Handler{
		DefaultUpstream:           opts.Config.Upstream,
		HTTPClient:                client,
		Pool:                      opts.Pool,
		Store:                     opts.Store,
		Logs:                      opts.Logs,
		Metrics:                   opts.Metrics,
		MaxSwitch:                 opts.Config.RetryMaxKeySwitches,
		CapacitySameKeyRetries:    opts.Config.CapacitySameKeyRetries,
		CapacityRetryBase:         opts.Config.CapacityRetryBase,
		EndpointModelMaxInflight:  opts.Config.EndpointModelMaxInflight,
		EndpointModelInflightWait: opts.Config.EndpointModelInflightWait,
		StreamIncludeUsage:        opts.Config.StreamIncludeUsage,
		Log:                       log,
	}

	// Per-access-key RPM must run *after* auth (context has AccessKeyAuth).
	keyLim := ratelimit.NewKeyLimiter()
	m := opts.Metrics
	afterAuth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := auth.AccessKeyAuthFromContext(r.Context()); a != nil && a.RateLimitPerMin > 0 {
			key := "ak:" + strconv.FormatInt(a.ID, 10)
			if !keyLim.Allow(key, a.RateLimitPerMin) {
				if m != nil {
					m.IncRateLimited()
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"access key rate limit exceeded","type":"gateway_error","code":"rate_limited"}}`))
				return
			}
		}
		ph.ServeHTTP(w, r)
	})

	// OpenAI-compatible proxy: multi client access keys (+ optional legacy GATEWAY_TOKEN)
	var proxyHandler http.Handler = auth.RequireBearerMulti(opts.Config.GatewayToken, opts.Store, afterAuth)
	if lim := ratelimit.NewPerIP(opts.Config.GatewayRateLimitPerMin); lim != nil {
		inner := proxyHandler
		proxyHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := ratelimit.ClientIP(r)
			if !lim.Allow(ip) {
				if m != nil {
					m.IncRateLimited()
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"gateway rate limit exceeded","type":"gateway_error","code":"rate_limited"}}`))
				return
			}
			inner.ServeHTTP(w, r)
		})
	}
	mux.Handle("/v1/", proxyHandler)
	mux.Handle("/v1", proxyHandler)

	// Admin API (token getter supports runtime rotate from dashboard)
	adminTok := auth.AdminTokenFunc(func() string { return opts.Config.GetAdminToken() })
	api := &admin.API{
		Store:     opts.Store,
		Pool:      opts.Pool,
		Probe:     opts.Probe,
		LogClean:  opts.LogClean,
		ModelSync: opts.ModelSync,
		Config:    opts.Config,
		// Full /v1 stack so admin chat exercises real client path (access key + pool).
		Proxy: proxyHandler,
	}
	adminMux := http.NewServeMux()
	api.Routes(adminMux)
	mux.Handle("/admin/api/", auth.RequireAdmin(adminTok, adminMux))

	// Metrics (optional). Default: require ADMIN_TOKEN when METRICS_AUTH=true (public admin UI safe).
	if opts.Metrics != nil && opts.Config.MetricsEnabled {
		opts.Metrics.SetEnabled(true)
		h := opts.Metrics.Handler()
		if opts.Config.MetricsAuth {
			h = auth.RequireAdmin(adminTok, h)
		}
		mux.Handle("GET /metrics", h)
	}

	// Liveness: public, minimal body — for LB / Caddy / k8s probes. No secrets.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	// Web UI
	if opts.WebFS != nil {
		fileServer := http.FileServer(http.FS(opts.WebFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1") || strings.HasPrefix(r.URL.Path, "/admin/api") || r.URL.Path == "/metrics" || r.URL.Path == "/healthz" {
				http.NotFound(w, r)
				return
			}
			// SPA-ish: serve index for /
			path := r.URL.Path
			if path == "/" || path == "" {
				serveIndex(w, opts.WebFS)
				return
			}
			// try static file
			name := strings.TrimPrefix(path, "/")
			if f, err := opts.WebFS.Open(name); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
			serveIndex(w, opts.WebFS)
		})
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("somanyapikeys gateway\nAdmin UI not embedded.\n"))
		})
	}

	return withMiddleware(mux, log, opts.Config.CORSOrigins)
}

func serveIndex(w http.ResponseWriter, fsys fs.FS) {
	b, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		http.Error(w, "index.html missing", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(b)
}

func withMiddleware(next http.Handler, log *slog.Logger, corsOrigins []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: 200}
		// CORS: empty = none; ["*"] = any; else reflect allowlist
		if strings.HasPrefix(r.URL.Path, "/v1") || strings.HasPrefix(r.URL.Path, "/admin/api") {
			applyCORS(ww, r, corsOrigins)
			if r.Method == http.MethodOptions {
				ww.WriteHeader(204)
				return
			}
		}
		next.ServeHTTP(ww, r)
		// skip noisy static + probe endpoints
		if strings.HasPrefix(r.URL.Path, "/assets") ||
			r.URL.Path == "/healthz" || r.URL.Path == "/metrics" {
			return
		}
		log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.status,
			"ms", time.Since(start).Milliseconds(),
		)
	})
}

func applyCORS(w http.ResponseWriter, r *http.Request, origins []string) {
	if len(origins) == 0 {
		return
	}
	origin := r.Header.Get("Origin")
	allow := ""
	for _, o := range origins {
		if o == "*" {
			allow = "*"
			break
		}
		if origin != "" && strings.EqualFold(o, origin) {
			allow = origin
			break
		}
	}
	if allow == "" {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", allow)
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Admin-Token")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	if allow != "*" {
		w.Header().Set("Vary", "Origin")
	}
}

type statusWriter struct {
	http.ResponseWriter
	status  int
	written bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.written {
		w.status = code
		w.written = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.written = true
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Ensure interface for streaming
var _ http.Flusher = (*statusWriter)(nil)

func RestoreRuntimeSettings(ctx context.Context, st *store.Store, pool *keypool.Pool, pr *probe.Worker, lc *logclean.Worker, cfg *config.Config) {
	if v, _ := st.GetMeta(ctx, "probe_enabled"); v != "" {
		pr.SetEnabled(v == "true" || v == "1")
	} else {
		pr.SetEnabled(cfg.ProbeEnabled)
	}
	if v, _ := st.GetMeta(ctx, "probe_auto_disable"); v != "" {
		pool.SetAutoDisable(v == "true" || v == "1")
	} else {
		pool.SetAutoDisable(cfg.ProbeAutoDisable)
	}
	// interval: meta overrides env default (supports "d" day unit via admin; stored as Go duration)
	pr.SetInterval(cfg.ProbeInterval)
	if v, _ := st.GetMeta(ctx, "probe_interval"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute && d <= 365*24*time.Hour {
			pr.SetInterval(d)
		}
	}
	if v, _ := st.GetMeta(ctx, "probe_smart"); v != "" {
		pr.SetSmart(v == "true" || v == "1")
	} else {
		pr.SetSmart(cfg.ProbeSmart)
	}

	// Log cleanup: meta overrides env defaults.
	if lc == nil {
		return
	}
	lc.SetKeep(cfg.LogKeepRequest, cfg.LogKeepSchedule)
	lc.SetInterval(cfg.LogCleanupInterval)
	lc.SetEnabled(cfg.LogCleanupEnabled)

	if v, _ := st.GetMeta(ctx, "log_cleanup_enabled"); v != "" {
		lc.SetEnabled(v == "true" || v == "1")
	}
	if v, _ := st.GetMeta(ctx, "log_cleanup_interval"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			lc.SetInterval(d)
		}
	}
	if v, _ := st.GetMeta(ctx, "log_keep_request"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 100 {
			lc.SetKeep(n, lc.KeepSchedule())
		}
	}
	if v, _ := st.GetMeta(ctx, "log_keep_schedule"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 100 {
			lc.SetKeep(lc.KeepRequest(), n)
		}
	}
	if v, _ := st.GetMeta(ctx, "log_cleanup_last_at"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			// seed LastRunAt via a private path — store in worker by running nothing;
			// LastRunAt is only set after Run; expose via meta in settings instead.
			_ = t
		}
	}
}
