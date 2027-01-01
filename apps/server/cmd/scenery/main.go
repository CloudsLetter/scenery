// Command scenery is the Scenery backend single binary:
// configuration loading, database migration, image engine, HTTP server (Chi),
// the cleanup loop and graceful shutdown.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/gc"
	"scenery/server/internal/image"
	"scenery/server/internal/policy"
	"scenery/server/internal/server"
	"scenery/server/internal/settings"
	"scenery/server/internal/vipsengine"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}

	level := slog.LevelInfo
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	database, err := db.Open(context.Background(), db.Options{
		Driver: cfg.Driver,
		DSN:    cfg.DSN,
	})
	if err != nil {
		log.Error("open database", "err", err)
		os.Exit(1)
	}
	defer database.Close()

	if err := db.Migrate(context.Background(), database.SQL, cfg.Driver); err != nil {
		log.Error("apply migrations", "err", err)
		os.Exit(1)
	}
	log.Info("database ready", "driver", cfg.Driver)

	// Image engine (libvips) — one cgo runtime for the whole process.
	engine := vipsengine.New()
	if err := engine.Startup(); err != nil {
		log.Error("vips startup", "err", err)
		os.Exit(1)
	}
	defer engine.Shutdown()

	store := settings.New(database.Client)
	registry := policy.NewRegistry(cfg.DataDir, cfg.SecretKey)
	images := &image.Service{DB: database, Engine: engine, Settings: store, Registry: registry, TempDir: cfg.DataDir}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// Cleanup loop: expired trash, zero-reference blobs, old sessions.
	gcDone := make(chan struct{})
	go func() {
		defer close(gcDone)
		gc.Run(ctx, database, images, log)
	}()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           server.New(server.Deps{Cfg: cfg, DB: database, Log: log, Engine: engine}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("scenery listening", "addr", cfg.Addr, "public_url", cfg.PublicURL)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Error("graceful shutdown failed", "err", err)
		}
		<-gcDone
		log.Info("stopped")
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "err", err)
			os.Exit(1)
		}
	}
}
