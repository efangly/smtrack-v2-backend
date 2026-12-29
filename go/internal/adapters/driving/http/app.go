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
	// API is nil in tests that only need the shell.
	API *API
}

func NewApp(deps Deps) *fiber.App {
	app := fiber.New(fiber.Config{
		AppName:      "smtrack-backend",
		ErrorHandler: response.ErrorHandler,
		// Positions pictures and firmware go through here; the handlers enforce
		// their own limits.
		BodyLimit: 110 << 20,
		// Express decodes path parameters; names with spaces or Thai rely on it.
		UnescapePath: true,
		// Parameters outlive the request in events and cache keys.
		Immutable: true,
	})

	app.Use(middleware.Observe())
	app.Use(recover.New())
	// The frontend sends Authorization itself and uses no cookies.
	app.Use(cors.New())
	// Compression buffers, which would hold SSE events back, and devices
	// download firmware as is.
	app.Use(compress.New(compress.Config{
		Next: func(c fiber.Ctx) bool {
			return isStream(c.Path()) || strings.HasPrefix(c.Path(), Prefix+"/firmware/download/")
		},
	}))

	api := app.Group(Prefix)
	api.Get("/health", deps.Health.Check)
	if deps.API != nil {
		deps.API.register(api)
	}

	return app
}

func isStream(path string) bool { return strings.HasSuffix(path, "/stream") }
