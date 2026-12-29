// Command migrate applies the schema. It runs as a Job before the server rolls out.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/pkg/logger"
)

func main() {
	config.LoadDotEnv()
	cfg := config.Load()
	logger.Init(os.Stdout, cfg.Telemetry.LogLevel, cfg.Telemetry.ServiceName)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	applied, err := database.Migrate(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("migration failed", "error", err.Error())
		os.Exit(1)
	}
	slog.Info("schema is up to date", "applied", applied)
}
