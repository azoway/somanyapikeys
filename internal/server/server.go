package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/azoway/somanyapikeys/internal/admin"
	"github.com/azoway/somanyapikeys/internal/auth"
	"github.com/azoway/somanyapikeys/internal/config"
	"github.com/azoway/somanyapikeys/internal/keypool"
	"github.com/azoway/somanyapikeys/internal/logclean"
	"github.com/azoway/somanyapikeys/internal/metrics"
	"github.com/azoway/somanyapikeys/internal/modelsync"
	"github.com/azoway/somanyapikeys/internal/notify"
	"github.com/azoway/somanyapikeys/internal/probe"
	"github.com/azoway/somanyapikeys/internal/proxy"
	"github.com/azoway/somanyapikeys/internal/ratelimit"
	"github.com/azoway/somanyapikeys/internal/runtimecfg"
	"github.com/azoway/somanyapikeys/internal/store"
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
	Notify    *notify.Notifier
	WebFS     fs.FS
	Log       *slog.Logger
	// HTTPClient is the shared upstream client. Required so the connection
	// cap is actually global instead of one pool per constructing package.
	HTTPClient *http.Client
	// Build identity from cmd/server ldflags (shown in admin config / dashboard).
	Version string
	Commit  string
	Date    string
}

func New(opts Options) http.Handler {
	mux := http.NewServeMux()
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}

	client := opts.HTTPClient
	if client == nil {
		client = proxy.NewHTTPClient(opts.Config.UpstreamResponseHeaderTimeout, opts.Config.GlobalUpstreamMaxConns)
	}
	ph := &proxy.Handler{
		DefaultUpstream:           opts.Config.Upstream,
		HTTPClient:                client,
		Pool:                      opts.Pool,
		Store:                     opts.Store,
		Logs:                      opts.Logs,
		Metrics:                   opts.Metrics,
		Notify:                    opts.Notify,
		MaxSwitch:                 opts.Config.RetryMaxKeySwitches,
		CapacitySameKeyRetries:    opts.Config.CapacitySameKeyRetries,
		CapacityRetryBase:         opts.Config.CapacityRetryBase,
		EndpointModelMaxInflight:  opts.Config.EndpointModelMaxInflight,
		EndpointModelInflightWait: opts.Config.EndpointModelInflightWait,
		StreamIncludeUsage:        opts.Config.StreamIncludeUsage,
		NonStreamTimeout:          opts.Config.UpstreamNonStreamTimeout,
		StreamIdleTimeout:         opts.Config.UpstreamStreamIdleTimeout,
		Log:                       log,
	}

	// Per-access-key RPM and token quota must run *after* auth (context has AccessKeyAuth).
	keyLim := ratelimit.NewKeyLimiter()
	m := opts.Metrics
	afterAuth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a := auth.AccessKeyAuthFromContext(r.Context()); a != nil {
			if a.RateLimitPerMin > 0 {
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
			// Lifetime token budget. Not an auth failure (that stays 401 for
			// wrong/expired keys); no Retry-After — waiting does not help.
			if a.QuotaExceeded() {
				if m != nil {
					m.IncRateLimited()
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"access key token quota exceeded","type":"tokens","code":"quota_exceeded"}}`))
				return
			}
		}
		ph.ServeHTTP(w, r)
	})

	// OpenAI-compatible proxy: multi client access keys (+ optional legacy GATEWAY_TOKEN)
	proxyHandler := auth.RequireBearerMulti(opts.Config.GatewayToken, opts.Store, afterAuth)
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
		Notify:    opts.Notify,
		Config:    opts.Config,
		// Full /v1 stack so admin chat exercises real client path (access key + pool).
		Proxy:   proxyHandler,
		Log:     log,
		Version: opts.Version,
		Commit:  opts.Commit,
		Date:    opts.Date,
	}
	adminMux := http.NewServeMux()
	api.Routes(adminMux)
	// Brake on wrong admin tokens: the admin surface can export the whole
	// upstream pool, so unlimited guessing must not be free.
	adminBrake := ratelimit.NewFailLimiter(opts.Config.AdminMaxFailPerMin, opts.Config.AdminFailBlock)
	mux.Handle("/admin/api/", auth.RequireAdminWithBrake(adminTok, adminBrake, adminMux))

	// Metrics (optional). Default: require ADMIN_TOKEN when METRICS_AUTH=true (public admin UI safe).
	if opts.Metrics != nil && opts.Config.MetricsEnabled {
		opts.Metrics.SetEnabled(true)
		h := opts.Metrics.Handler()
		if opts.Config.MetricsAuth {
			h = auth.RequireAdminWithBrake(adminTok, adminBrake, h)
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
		// CORS: empty = none; ["*"] = any; else reflect allowlist. The preflight
		// short-circuit only applies when CORS is configured — otherwise an
		// unconfigured gateway would answer unauthenticated OPTIONS with 204,
		// contradicting "empty = no CORS".
		if len(corsOrigins) > 0 &&
			(strings.HasPrefix(r.URL.Path, "/v1") || strings.HasPrefix(r.URL.Path, "/admin/api")) {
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
	wildcard := false
	for _, o := range origins {
		if o == "*" {
			allow = "*"
			wildcard = true
			break
		}
		if origin != "" && strings.EqualFold(o, origin) {
			allow = origin
			break
		}
	}
	if !wildcard {
		// Allowlist responses vary on Origin even on a miss: a cache that stored
		// the no-CORS variant must not serve it to an allowed origin (or vice
		// versa). Add-if-absent so an upstream-supplied Vary is not clobbered.
		addVaryOrigin(w.Header())
	}
	if allow == "" {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", allow)
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Admin-Token")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
}

func addVaryOrigin(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, f := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(f), "Origin") {
				return
			}
		}
	}
	h.Add("Vary", "Origin")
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

// RestoreRuntimeSettings seeds live workers from env defaults plus stored
// overrides. Delegates to runtimecfg so the admin PUT path shares the keys,
// bounds, and duration parsing.
func RestoreRuntimeSettings(ctx context.Context, st *store.Store, pool *keypool.Pool, pr *probe.Worker, lc *logclean.Worker, nt *notify.Notifier, cfg *config.Config) {
	(&runtimecfg.Manager{Store: st, Probe: pr, Pool: pool, LogClean: lc, Notify: nt, Cfg: cfg}).Restore(ctx)
}
