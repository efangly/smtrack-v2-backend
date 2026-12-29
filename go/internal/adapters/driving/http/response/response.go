// Package response writes the envelope every client already parses.
package response

import (
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/pkg/jsontime"
)

type Meta struct {
	Page       int `json:"page"`
	Limit      int `json:"limit"`
	Total      int `json:"total"`
	TotalPages int `json:"totalPages"`
}

type Envelope struct {
	Success    bool          `json:"success"`
	Message    string        `json:"message"`
	Data       any           `json:"data"`
	Meta       *Meta         `json:"meta,omitempty"`
	Timestamp  jsontime.Time `json:"timestamp"`
	StatusCode int           `json:"statusCode"`
}

// OK sends 200.
func OK(c fiber.Ctx, data any) error { return Send(c, fiber.StatusOK, data, nil) }

// Created sends 201, which every POST answers.
func Created(c fiber.Ctx, data any) error { return Send(c, fiber.StatusCreated, data, nil) }

// Paged sends 200 with one page.
func Paged[T any](c fiber.Ctx, p domain.Page[T]) error {
	return Send(c, fiber.StatusOK, p.Data, &Meta{Page: p.Page, Limit: p.Limit, Total: p.Total, TotalPages: p.TotalPages})
}

func Send(c fiber.Ctx, status int, data any, meta *Meta) error {
	return c.Status(status).JSON(Envelope{
		Success:    true,
		Message:    message(c.Method()),
		Data:       wire.Value(data),
		Meta:       meta,
		Timestamp:  jsontime.Time(time.Now()),
		StatusCode: status,
	})
}

// message follows the method, not the status.
func message(method string) string {
	switch method {
	case fiber.MethodPost:
		return "Resource Created Successfully"
	case fiber.MethodPut, fiber.MethodPatch:
		return "Resource Updated Successfully"
	case fiber.MethodDelete:
		return "Resource Deleted Successfully"
	default:
		return "Request Successfully"
	}
}
