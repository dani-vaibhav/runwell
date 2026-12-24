package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/buildinfo"
	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/httpapi"
	"github.com/dani-vaibhav/runwell/internal/logging"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
	"github.com/dani-vaibhav/runwell/internal/rag"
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

	ctx := context.Background()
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

	if cfg.AuthBootstrap {
		if err := auth.BootstrapUsers(ctx, db, cfg.AuthBootstrapPassword); err != nil {
			logger.Error("user bootstrap failed", "error", err)
			os.Exit(1)
		}
		if err := auth.BootstrapCollections(ctx, db); err != nil {
			logger.Error("collection bootstrap failed", "error", err)
			os.Exit(1)
		}
		if err := rag.SeedReadyDocument(ctx, db, files, providers.Embedding); err != nil {
			logger.Error("document bootstrap failed", "error", err)
			os.Exit(1)
		}
		logger.Info("bootstrap accounts, collections, and ready documents are ready")
	}

	retriever := rag.New(db, providers.Embedding)
	srv := httpapi.NewWithDeps(cfg, logger, db, files, providers, retriever, rag.NewChat(db, retriever, providers.Chat))
	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening",
			"addr", cfg.HTTPAddr,
			"env", cfg.AppEnv,
			"provider", cfg.AIProvider,
			"embedding_model", identity.Model,
			"embedding_dimensions", identity.Dimensions,
			"version", buildinfo.Version,
			"module", buildinfo.Module,
		)
		errCh <- srv.ListenAndServe()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil {
			logger.Error("api stopped", "error", err)
			os.Exit(1)
		}
	case sig := <-sigCh:
		logger.Info("shutdown requested", "signal", sig.String())
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
	}
}
