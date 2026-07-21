package server

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/admin"
	"github.com/azaslaq/somanyapikeys/internal/auth"
	"github.com/azaslaq/somanyapikeys/internal/config"
	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/probe"
	"github.com/azaslaq/somanyapikeys/internal/proxy"
	"github.com/azaslaq/somanyapikeys/internal/store"
)

type Options struct {
	Config  *config.Config
	Store   *store.Store
	Pool    *keypool.Pool
	Probe   *probe.Worker
	WebFS   fs.FS
	Log     *slog.Logger
}

func New(opts Options) http.Handler {
	mux := http.NewServeMux()
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}

	client := proxy.NewHTTPClient(0, opts.Config.GlobalUpstreamMaxConns)
	ph := &proxy.Handler{
		DefaultUpstream: opts.Config.Upstream,
		HTTPClient:      client,
		Pool:            opts.Pool,
		Store:           opts.Store,
		MaxSwitch:       opts.Config.RetryMaxKeySwitches,
		Log:             log,
	}

	// OpenAI-compatible proxy
	proxyHandler := auth.RequireBearer(opts.Config.GatewayToken, ph)
	mux.Handle("/v1/", proxyHandler)
	mux.Handle("/v1", proxyHandler)

	// Admin API
	api := &admin.API{
		Store:  opts.Store,
		Pool:   opts.Pool,
		Probe:  opts.Probe,
		Config: opts.Config,
	}
	adminMux := http.NewServeMux()
	api.Routes(adminMux)
	mux.Handle("/admin/api/", auth.RequireAdmin(opts.Config.AdminToken, adminMux))

	// Web UI
	if opts.WebFS != nil {
		fileServer := http.FileServer(http.FS(opts.WebFS))
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1") || strings.HasPrefix(r.URL.Path, "/admin/api") {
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

	return withMiddleware(mux, log)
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

func withMiddleware(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: 200}
		// CORS for admin UI same-origin usually; allow simple cross-origin for API tools
		if strings.HasPrefix(r.URL.Path, "/v1") || strings.HasPrefix(r.URL.Path, "/admin/api") {
			ww.Header().Set("Access-Control-Allow-Origin", "*")
			ww.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Admin-Token")
			ww.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			if r.Method == http.MethodOptions {
				ww.WriteHeader(204)
				return
			}
		}
		next.ServeHTTP(ww, r)
		// skip noisy static
		if strings.HasPrefix(r.URL.Path, "/assets") {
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

func RestoreRuntimeSettings(ctx context.Context, st *store.Store, pool *keypool.Pool, pr *probe.Worker, cfg *config.Config) {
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
	// interval: meta overrides env default
	pr.SetInterval(cfg.ProbeInterval)
	if v, _ := st.GetMeta(ctx, "probe_interval"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			pr.SetInterval(d)
		}
	}
}
