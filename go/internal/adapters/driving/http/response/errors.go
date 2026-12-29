package response

import (
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/pkg/jsontime"
)

// RestoreInProgress is not a failure: the data is coming back from the archive
// and the client should ask again.
type RestoreInProgress struct {
	Message           string
	RetryAfterSeconds int
}

func (e *RestoreInProgress) Error() string { return e.Message }

type failure struct {
	Message any  `json:"message,omitempty"`
	Success bool `json:"success"`
	Data    any  `json:"data"`
}

var statusByKind = map[domain.Kind]int{
	domain.KindInternal:     fiber.StatusInternalServerError,
	domain.KindInvalid:      fiber.StatusBadRequest,
	domain.KindUnauthorized: fiber.StatusUnauthorized,
	domain.KindForbidden:    fiber.StatusForbidden,
	domain.KindNotFound:     fiber.StatusNotFound,
	domain.KindConflict:     fiber.StatusConflict,
	domain.KindUnavailable:  fiber.StatusServiceUnavailable,
}

// ErrorHandler turns any error into the response NestJS gave for it.
func ErrorHandler(c fiber.Ctx, err error) error {
	var restore *RestoreInProgress
	if errors.As(err, &restore) {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(restore.RetryAfterSeconds))
		return c.Status(fiber.StatusAccepted).JSON(fiber.Map{
			"success":           true,
			"message":           restore.Message,
			"data":              nil,
			"retryAfterSeconds": restore.RetryAfterSeconds,
			"statusCode":        fiber.StatusAccepted,
			"timestamp":         jsontime.Format(time.Now()),
		})
	}

	status := fiber.StatusInternalServerError
	var message any = err.Error()

	var de *domain.Error
	var fe *fiber.Error
	switch {
	case errors.As(err, &de):
		status = statusByKind[de.Kind]
		message = de.Message
		if de.Details != nil {
			message = de.Details
		}
	case errors.As(err, &fe):
		status, message = fe.Code, fe.Message
		if fe.Code == fiber.StatusNotFound || fe.Code == fiber.StatusMethodNotAllowed {
			// Express answers both with this.
			status, message = fiber.StatusNotFound, "Cannot "+c.Method()+" "+c.Path()
		}
	}

	switch {
	case status >= fiber.StatusInternalServerError:
		slog.ErrorContext(c.Context(), "request failed", "method", c.Method(), "path", c.Path(), "error", err.Error())
	case status != fiber.StatusUnauthorized:
		slog.WarnContext(c.Context(), "request rejected", "method", c.Method(), "path", c.Path(), "error", err.Error())
	}
	return c.Status(status).JSON(failure{Message: message})
}
