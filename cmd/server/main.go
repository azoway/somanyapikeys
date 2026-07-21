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
	"github.com/azaslaq/somanyapikeys/internal/probe"
	"github.com/azaslaq/somanyapikeys/internal/proxy"
	"github.com/azaslaq/somanyapikeys/internal/server"
	"github.com/azaslaq/somanyapikeys/internal/store"
	"github.com/azaslaq/somanyapikeys/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Error("open db", "err", err)
		os.Exit(1)
	}
	defer st.Close()

	pool := keypool.New(st, keypool.Config{
		RateLimitCooldown:   cfg.RateLimitCooldown,
		ServerErrorCooldown: cfg.ServerErrorCooldown,
		InvalidCooldown:     cfg.InvalidCooldown,
		AutoDisableInvalid:  cfg.ProbeAutoDisable,
	})

	client := proxy.NewHTTPClient(0, cfg.GlobalUpstreamMaxConns)
	pr := &probe.Worker{
		Store:       st,
		Pool:        pool,
		DefaultBase: cfg.Upstream,
		Client:      client,
		Concurrency: cfg.ProbeConcurrency,
		Timeout:     cfg.ProbeTimeout,
		Log:         log,
	}
	pr.SetInterval(cfg.ProbeInterval)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server.RestoreRuntimeSettings(ctx, st, pool, pr, cfg)
	pr.Start(ctx)

	var webFS fs.FS = web.Files

	handler := server.New(server.Options{
		Config: cfg,
		Store:  st,
		Pool:   pool,
		Probe:  pr,
		WebFS:  webFS,
		Log:    log,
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
	_ = srv.Shutdown(shctx)
}
