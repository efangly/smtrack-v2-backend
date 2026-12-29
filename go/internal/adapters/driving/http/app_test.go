package http

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/efangly/smtrack-backend/internal/adapters/driven/security"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/middleware"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

type ping struct{ err error }

func (p ping) Ping(context.Context) error { return p.err }

func do(t *testing.T, app *fiber.App, method, url, auth string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, url, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := app.Test(req)
	require.NoError(t, err)
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return res.StatusCode, string(body)
}

func app(dbErr error) *fiber.App {
	return NewApp(Deps{Health: handlers.NewHealth(ping{dbErr})})
}

func TestHealth(t *testing.T) {
	status, body := do(t, app(nil), "GET", "/log/health", "")
	assert.Equal(t, 200, status)
	assert.JSONEq(t, `{"status":"ok","info":{"database":{"status":"up"}},"error":{},"details":{"database":{"status":"up"}}}`, body)

	status, body = do(t, app(errors.New("down")), "GET", "/log/health", "")
	assert.Equal(t, 503, status)
	assert.JSONEq(t, `{"success":false,"data":null}`, body)
}

func TestUnknownRoute(t *testing.T) {
	status, body := do(t, app(nil), "GET", "/log/nope", "")
	assert.Equal(t, 404, status)
	assert.JSONEq(t, `{"message":"Cannot GET /log/nope","success":false,"data":null}`, body)
}

func TestGuardsAndEnvelope(t *testing.T) {
	auth := services.NewAuth(security.NewJWT("s", "d"), "")
	a := app(nil)
	ok := func(c fiber.Ctx) error { return response.Created(c, fiber.Map{"by": middleware.Principal(c).ID}) }
	a.Post("/t", middleware.RequireUser(auth), middleware.RequireRole(domain.RoleSuper), ok)
	a.Get("/t/stream", middleware.RequireStreamUser(auth), func(c fiber.Ctx) error { return c.SendString("in") })
	a.Get("/t/plain", middleware.RequireUser(auth), ok)
	a.Get("/t/invalid", func(fiber.Ctx) error { return domain.Invalid("a must be a string", "b is required") })
	a.Get("/t/restore", func(fiber.Ctx) error {
		return &response.RestoreInProgress{Message: "wait", RetryAfterSeconds: 5}
	})

	token := func(role string) string {
		s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"typ": "access", "id": "u1", "role": role, "products": []string{"smtrack"},
		}).SignedString([]byte("s"))
		require.NoError(t, err)
		return s
	}

	status, body := do(t, a, "POST", "/t", "Bearer "+token("SUPER"))
	assert.Equal(t, 201, status)
	assert.Regexp(t, `^\{"success":true,"message":"Resource Created Successfully","data":\{"by":"u1"\},"timestamp":"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z","statusCode":201\}$`, body)

	status, body = do(t, a, "POST", "/t", "Bearer "+token("SERVICE"))
	assert.Equal(t, 403, status)
	assert.JSONEq(t, `{"message":"You do not have the required role","success":false,"data":null}`, body)

	status, body = do(t, a, "GET", "/t/plain", "")
	assert.Equal(t, 401, status)
	assert.JSONEq(t, `{"message":"Unauthorized","success":false,"data":null}`, body)

	status, _ = do(t, a, "GET", "/t/plain?token="+token("SUPER"), "")
	assert.Equal(t, 401, status, "only stream routes take a query token")
	status, _ = do(t, a, "GET", "/t/stream?token="+token("SUPER"), "")
	assert.Equal(t, 200, status)

	status, body = do(t, a, "GET", "/t/invalid", "")
	assert.Equal(t, 400, status)
	assert.JSONEq(t, `{"message":["a must be a string","b is required"],"success":false,"data":null}`, body)

	status, body = do(t, a, "GET", "/t/restore", "")
	assert.Equal(t, 202, status)
	assert.Contains(t, body, `"retryAfterSeconds":5`)
}
