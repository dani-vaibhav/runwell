package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dani-vaibhav/runwell/internal/buildinfo"
	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/ingest"
	"github.com/dani-vaibhav/runwell/internal/logging"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/dani-vaibhav/runwell/internal/store/postgres"
)

func main() {
	cfg, err := config.Load()
	logger := logging.New("info")
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	logger = logging.New(cfg.LogLevel)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	dbCtx, dbCancel := context.WithTimeout(ctx, 60*time.Second)
	db, err := postgres.Open(dbCtx, cfg.DatabaseURL)
	dbCancel()
	if err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	providers, err := providerfactory.NewRegistry(cfg)
	if err != nil {
		logger.Error("provider configuration failed", "error", err)
		os.Exit(1)
	}
	identity := providers.Embedding.Identity()
	if _, err := db.EnsureActiveIndex(ctx, store.EmbeddingIndex{
		Provider:          identity.Provider,
		Model:             identity.Model,
		Dimensions:        identity.Dimensions,
		PreprocessVersion: identity.PreprocessVersion,
	}); err != nil {
		logger.Error("embedding index unavailable", "error", err)
		os.Exit(1)
	}

	files, err := storage.NewFS(cfg.FileStorageDir)
	if err != nil {
		logger.Error("file storage unavailable", "error", err)
		os.Exit(1)
	}

	healthAddr := getenv("WORKER_HTTP_ADDR", ":8081")
	health := &http.Server{
		Addr:              healthAddr,
		Handler:           workerHealth(db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		logger.Info("worker health listening", "addr", healthAddr, "version", buildinfo.Version)
		if err := health.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("worker health stopped", "error", err)
			cancel()
		}
	}()

	worker := ingest.NewWorker(db, files, providers.Embedding, providers.Vision)
	logger.Info("worker started",
		"provider", cfg.AIProvider,
		"embedding_model", identity.Model,
		"version", buildinfo.Version,
	)
	done := make(chan struct{})
	go func() {
		_ = worker.Run(ctx)
		close(done)
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer shutdownCancel()
	_ = health.Shutdown(shutdownCtx)
	<-done
	logger.Info("worker stopped")
}

func workerHealth(db store.Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"runwell-worker"}`))
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			http.Error(w, `{"status":"not_ready"}`, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ready","service":"runwell-worker"}`))
	})
	return mux
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
