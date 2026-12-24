package main

import (
	"context"
	"os"
	"time"

	"github.com/dani-vaibhav/runwell/internal/buildinfo"
	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/logging"
	"github.com/dani-vaibhav/runwell/internal/migrate"
	"github.com/dani-vaibhav/runwell/internal/store/postgres"
)

func main() {
	logger := logging.New("info")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		cfg, err := config.Load()
		if err != nil {
			logger.Error("invalid configuration", "error", err)
			os.Exit(1)
		}
		dsn = cfg.DatabaseURL
		logger = logging.New(cfg.LogLevel)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		logger.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := migrate.Apply(ctx, db.Pool()); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(1)
	}
	logger.Info("migrations applied", "version", buildinfo.Version)
}
