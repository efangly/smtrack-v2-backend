// Package http is the driving HTTP adapter.
package http

import (
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/compress"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/recover"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/middleware"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
)

// Prefix is in front of every route.
const Prefix = "/log"

type Deps struct {
	Health *handlers.Health
}

func NewApp(deps Deps) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:      "smtrack-backend",
		ErrorHandler: response.ErrorHandler,
		// Positions pictures and firmware go through here; the handlers enforce
		// their own limits.
		BodyLimit: 110 << 20,
	})

	app.Use(middleware.Observe())
	app.Use(recover.New())
	// The frontend sends Authorization itself and uses no cookies.
	app.Use(cors.New())
	// Compression buffers, which would hold SSE events back.
	app.Use(compress.New(compress.Config{
		Next: func(c fiber.Ctx) bool { return isStream(c.Path()) },
	}))

	api := app.Group(Prefix)
	api.Get("/health", deps.Health.Check)

	return app
}

func isStream(path string) bool { return strings.HasSuffix(path, "/stream") }
