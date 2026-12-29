// Command server runs the API.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/observability"
	httpadapter "github.com/efangly/smtrack-backend/internal/adapters/driving/http"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/pkg/logger"
)

func main() {
	config.LoadDotEnv()
	cfg := config.Load()
	logger.Init(os.Stdout, cfg.Telemetry.LogLevel, cfg.Telemetry.ServiceName)
	if err := run(cfg); err != nil {
		slog.Error("server failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	flush, err := observability.Start(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := flush(ctx); err != nil {
			slog.Warn("telemetry flush failed", "error", err.Error())
		}
	}()

	db, err := database.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	pinger := database.NewPinger(db)
	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := pinger.Ping(startCtx); err != nil {
		return err
	}

	running, err := build(cfg, db)
	if err != nil {
		return err
	}
	defer running.stop()

	app := httpadapter.NewApp(httpadapter.Deps{Health: handlers.NewHealth(pinger), API: running.api})
	// Open streams would otherwise hold the shutdown until it times out.
	go func() {
		<-ctx.Done()
		running.hub.Close()
	}()
	running.start()

	slog.Info("HTTP server listening", "port", cfg.Port)
	return app.Listen(":"+cfg.Port, fiber.ListenConfig{
		DisableStartupMessage: true,
		GracefulContext:       ctx,
		ShutdownTimeout:       15 * time.Second,
	})
}
