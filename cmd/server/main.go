package main

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/azaslaq/somanyapikeys/internal/config"
	"github.com/azaslaq/somanyapikeys/internal/keypool"
	"github.com/azaslaq/somanyapikeys/internal/logclean"
	"github.com/azaslaq/somanyapikeys/internal/metrics"
	"github.com/azaslaq/somanyapikeys/internal/modelsync"
	"github.com/azaslaq/somanyapikeys/internal/probe"
	"github.com/azaslaq/somanyapikeys/internal/proxy"
	"github.com/azaslaq/somanyapikeys/internal/server"
	"github.com/azaslaq/somanyapikeys/internal/store"
	"github.com/azaslaq/somanyapikeys/web"
)

// Set via -ldflags at build / release time.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	log.Info("starting", "version", version, "commit", commit, "date", date)

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	store.AllowPrivateEndpoints = cfg.AllowPrivateEndpoints

	// At-rest encryption: env → data/key_encryption.secret → first-run random generate.
	// Secret lives beside the DB (not inside SQLite) so it never encrypts itself.
	encBoot, err := store.BootstrapKeyEncryption(cfg.DBPath, cfg.KeyEncryptionSecret, log)
	if err != nil {
		log.Error("key encryption bootstrap", "err", err)
		os.Exit(1)
	}
	if err := store.SetKeyEncryptionSecret(encBoot.Secret); err != nil {
		log.Error("key encryption", "err", err)
		os.Exit(1)
	}
	cfg.KeyEncryptionSecret = encBoot.Secret
	if encBoot.Generated {
		log.Warn("FIRST RUN: KEY_ENCRYPTION_SECRET generated — full secret only in credentials / secret file",
			"enc_prefix", store.KeyPrefix(encBoot.Secret),
			"secret_file", encBoot.FilePath,
		)
	} else if encBoot.FromEnv {
		log.Info("key encryption enabled", "source", "env")
	} else if encBoot.FromFile {
		log.Info("key encryption enabled", "source", "file", "path", encBoot.FilePath)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Error("open db", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	// First-run: generate admin token + client access key when not provided.
	// No insecure defaults: empty ADMIN_TOKEN / GATEWAY_TOKEN → strong random secrets.
	adminTok, boot, err := store.BootstrapTokens(context.Background(), st, cfg.DBPath, cfg.AdminToken, cfg.GatewayToken, encBoot, log)
	if err != nil {
		log.Error("bootstrap", "err", err)
		os.Exit(1)
	}
	if adminTok == "" {
		log.Error("bootstrap", "err", "admin token empty after bootstrap")
		os.Exit(1)
	}
	cfg.AdminToken = adminTok

	// Never log full secrets (journald/Docker logs). Full values only in credentials file (0600).
	if boot.GeneratedAdmin {
		log.Warn("FIRST RUN: admin token generated — use prefix to identify; full secret only in credentials file",
			"admin_prefix", store.KeyPrefix(boot.AdminToken),
			"credentials_file", boot.CredentialsFile,
		)
	}
	if boot.GeneratedAccess {
		log.Warn("FIRST RUN: client access key for /v1 generated — full secret only in credentials file",
			"access_prefix", store.KeyPrefix(boot.AccessKey),
			"credentials_file", boot.CredentialsFile,
		)
	}
	if boot.CredentialsFile != "" && (boot.GeneratedAdmin || boot.GeneratedAccess || boot.GeneratedEncSecret) {
		log.Warn("FIRST RUN: copy secrets from credentials file then store offline; file mode 0600",
			"path", boot.CredentialsFile,
		)
	}
	// Re-assert data file modes after bootstrap may create credentials / secret files.
	store.RestrictDataFiles(cfg.DBPath)

	pool := keypool.New(st, keypool.Config{
		RateLimitCooldown:   cfg.RateLimitCooldown,
		ServerErrorCooldown: cfg.ServerErrorCooldown,
		InvalidCooldown:     cfg.InvalidCooldown,
		CapacityCooldown:    cfg.CapacityCooldown,
		AutoDisableInvalid:  cfg.ProbeAutoDisable,
	})

	client := proxy.NewHTTPClient(0, cfg.GlobalUpstreamMaxConns)
	pr := &probe.Worker{
		Store:       st,
		Pool:        pool,
		DefaultBase: cfg.Upstream,
		ProbeModel:  cfg.ProbeModel,
		Client:      client,
		Concurrency: cfg.ProbeConcurrency,
		Timeout:     cfg.ProbeTimeout,
		Log:         log,
	}
	pr.SetInterval(cfg.ProbeInterval)

	lc := &logclean.Worker{
		Store: st,
		Log:   log,
	}
	lc.SetKeep(cfg.LogKeepRequest, cfg.LogKeepSchedule)
	lc.SetInterval(cfg.LogCleanupInterval)
	lc.SetEnabled(cfg.LogCleanupEnabled)

	ms := &modelsync.Discoverer{
		Store:       st,
		Client:      client,
		DefaultBase: cfg.Upstream,
		Timeout:     cfg.ProbeTimeout,
	}

	asyncLogs := store.NewAsyncLogWriter(st, cfg.AsyncLogs, log)
	defer asyncLogs.Close()

	reg := metrics.New()
	reg.SetEnabled(cfg.MetricsEnabled)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server.RestoreRuntimeSettings(ctx, st, pool, pr, lc, cfg)
	pr.Start(ctx)
	lc.Start(ctx)

	var webFS fs.FS = web.Files

	handler := server.New(server.Options{
		Config:    cfg,
		Store:     st,
		Pool:      pool,
		Probe:     pr,
		LogClean:  lc,
		ModelSync: ms,
		Logs:      asyncLogs,
		Metrics:   reg,
		WebFS:     webFS,
		Log:       log,
	})

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Info("listening",
			"addr", cfg.Listen,
			"upstream", cfg.Upstream,
			"probe", pr.Enabled(),
			"log_cleanup", lc.Enabled(),
			"log_keep_request", lc.KeepRequest(),
			"log_keep_schedule", lc.KeepSchedule(),
			"key_encryption", store.EncryptionEnabled(),
			"async_logs", cfg.AsyncLogs,
			"metrics", cfg.MetricsEnabled,
			"cors", len(cfg.CORSOrigins) > 0,
		)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("server", "err", err)
			os.Exit(1)
		}
	}()

	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	<-ch
	log.Info("shutting down")
	shctx, shcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shcancel()
	cancel()
	asyncLogs.Close()
	_ = srv.Shutdown(shctx)
}
