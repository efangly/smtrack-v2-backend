// Package handlers adapts HTTP requests to the use cases.
package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type Health struct{ database ports.Pinger }

func NewHealth(database ports.Pinger) *Health { return &Health{database: database} }

// Check answers in the @nestjs/terminus shape the probes already read, without
// the envelope.
func (h *Health) Check(c fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.Context(), time.Second)
	defer cancel()
	if err := h.database.Ping(ctx); err != nil {
		slog.ErrorContext(c.Context(), "database ping failed", "error", err.Error())
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"success": false, "data": nil})
	}
	up := fiber.Map{"database": fiber.Map{"status": "up"}}
	return c.JSON(fiber.Map{"status": "ok", "info": up, "error": fiber.Map{}, "details": up})
}
