package middleware

import (
	"slices"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

type localsKey int

const (
	principalKey localsKey = iota
	serialKey
)

// Principal is the user RequireUser let in.
func Principal(c fiber.Ctx) domain.Principal {
	p, _ := c.Locals(principalKey).(domain.Principal)
	return p
}

// DeviceSerial is the box RequireDevice let in.
func DeviceSerial(c fiber.Ctx) string {
	s, _ := c.Locals(serialKey).(string)
	return s
}

func bearer(c fiber.Ctx) string {
	scheme, token, ok := strings.Cut(c.Get(fiber.HeaderAuthorization), " ")
	if !ok || !strings.EqualFold(scheme, "bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

func user(c fiber.Ctx, auth *services.Auth, token string) error {
	method := c.Method()
	readOnly := method == fiber.MethodGet || method == fiber.MethodHead || method == fiber.MethodOptions
	p, err := auth.User(token, readOnly)
	if err != nil {
		return err
	}
	c.Locals(principalKey, p)
	return c.Next()
}

// RequireUser admits an access token of the auth service.
func RequireUser(auth *services.Auth) fiber.Handler {
	return func(c fiber.Ctx) error { return user(c, auth, bearer(c)) }
}

// RequireStreamUser also takes ?token=, because EventSource cannot set headers.
// Only SSE routes use it: a token in a URL ends up in access logs.
func RequireStreamUser(auth *services.Auth) fiber.Handler {
	return func(c fiber.Ctx) error {
		token := bearer(c)
		if c.Get(fiber.HeaderAuthorization) == "" {
			token = c.Query("token")
		}
		return user(c, auth, token)
	}
}

// RequireRole goes after RequireUser.
func RequireRole(roles ...string) fiber.Handler {
	return func(c fiber.Ctx) error {
		if !slices.Contains(roles, Principal(c).Role) {
			return domain.Forbidden("You do not have the required role")
		}
		return c.Next()
	}
}

// RequireDevice admits a box's own token.
func RequireDevice(auth *services.Auth) fiber.Handler {
	return func(c fiber.Ctx) error {
		serial, err := auth.Device(bearer(c))
		if err != nil {
			return err
		}
		c.Locals(serialKey, serial)
		return c.Next()
	}
}
