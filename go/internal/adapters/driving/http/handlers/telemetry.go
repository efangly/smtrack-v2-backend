package handlers

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/middleware"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/input"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// query validates the query string and the paging together, reporting both.
func query(c fiber.Ctx, schema input.Schema, limit, maxLimit int) (domain.Patch, domain.PageRequest, error) {
	raw := map[string]any{}
	for k, v := range c.Queries() {
		raw[k] = v
	}
	p, failures := input.PageRequestWith(c.Queries(), limit, maxLimit)
	patch, err := schema.Parse(raw)
	if err != nil {
		var de *domain.Error
		if !asDomain(err, &de) {
			return nil, p, err
		}
		failures = append(failures, de.Details...)
	}
	if len(failures) > 0 {
		return nil, p, domain.Invalid(failures...)
	}
	return patch, p, nil
}

func str(p domain.Patch, key string) string {
	s, _ := p[key].(string)
	return s
}

func instant(p domain.Patch, key string) *time.Time {
	if t, ok := p[key].(time.Time); ok {
		return &t
	}
	return nil
}

type Telemetry struct{ Telemetry *services.Telemetry }

func (h *Telemetry) List(c fiber.Ctx) error {
	q, p, err := query(c, input.TelemetryQuery, 100, 1000)
	if err != nil {
		return err
	}
	found, err := h.Telemetry.Find(c.Context(), services.TelemetryQuery{
		Serial: str(q, "Serial"), DeviceID: str(q, "DeviceId"), SerialOrName: str(q, "SerialOrName"),
		ProbeID: str(q, "ProbeId"), Probe: str(q, "Probe"), Range: str(q, "Range"),
		From: instant(q, "From"), To: instant(q, "To"),
	}, p, scope(c))
	if err != nil {
		return err
	}
	return response.Paged(c, found)
}

// entries reads one log or an array of them.
func entries(c fiber.Ctx) (raw []any, many bool, err error) {
	if !strings.Contains(strings.ToLower(c.Get(fiber.HeaderContentType)), "json") || len(bytes.TrimSpace(c.Body())) == 0 {
		b, err := body(c)
		if b == nil {
			b = map[string]any{}
		}
		return []any{b}, false, err
	}
	var v any
	if err := json.Unmarshal(c.Body(), &v); err != nil {
		return nil, false, domain.NewError(domain.KindInvalid, err.Error())
	}
	if list, ok := v.([]any); ok {
		return list, true, nil
	}
	return []any{v}, false, nil
}

// Ingest is the HTTP fallback for boxes. Everything is validated before
// anything is stored.
func (h *Telemetry) Ingest(c fiber.Ctx) error {
	raw, many, err := entries(c)
	if err != nil {
		return err
	}
	logs := make([]domain.Patch, len(raw))
	for i, entry := range raw {
		object, ok := entry.(map[string]any)
		if !ok {
			return domain.NewError(domain.KindInvalid, "log entry must be an object")
		}
		if logs[i], err = input.CreateTelemetry.Parse(object); err != nil {
			return err
		}
	}
	stored := []domain.LogDay{}
	for _, log := range logs {
		log["Serial"] = middleware.DeviceSerial(c)
		row, err := h.Telemetry.Ingest(c.Context(), log)
		if err != nil {
			return err
		}
		stored = append(stored, row)
	}
	if many {
		return response.Created(c, stored)
	}
	return response.Created(c, stored[0])
}

func (h *Telemetry) Update(c fiber.Ctx) error {
	in, err := parse(c, input.UpdateTelemetry)
	if err != nil {
		return err
	}
	row, err := h.Telemetry.Update(c.Context(), c.Params("id"), in)
	if err != nil {
		return err
	}
	return response.OK(c, row)
}

func (h *Telemetry) Delete(c fiber.Ctx) error {
	row, err := h.Telemetry.Delete(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	return response.OK(c, row)
}

type Notifications struct{ Notifications *services.Notifications }

// NotificationInput is also how the consumers read a validated message.
func (h *Notifications) Create(c fiber.Ctx) error {
	in, err := parse(c, input.CreateNotification)
	if err != nil {
		return err
	}
	n, err := h.Notifications.Create(c.Context(), domain.NotificationInput{
		Serial: middleware.DeviceSerial(c), Message: str(in, "Message"),
		Detail: str(in, "Detail"), Probe: str(in, "Probe"),
	})
	if err != nil {
		return err
	}
	return response.Created(c, n)
}

func (h *Notifications) List(c fiber.Ctx) error {
	q, p, err := query(c, input.NotificationQuery, 20, 100)
	if err != nil {
		return err
	}
	found, err := h.Notifications.List(c.Context(), services.NotificationFilter{
		Filter: str(q, "Filter"), Category: str(q, "Category"), Severity: str(q, "Severity"),
	}, p, scope(c))
	if err != nil {
		return err
	}
	return response.Paged(c, found)
}

func (h *Notifications) DashboardCount(c fiber.Ctx) error {
	counts, err := h.Notifications.DashboardCount(c.Context(), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, counts)
}

func (h *Notifications) UnreadCount(c fiber.Ctx) error {
	n, err := h.Notifications.UnreadCount(c.Context(), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, map[string]int{"count": n})
}

func (h *Notifications) ReadAll(c fiber.Ctx) error {
	n, err := h.Notifications.MarkAllRead(c.Context(), scope(c))
	if err != nil {
		return err
	}
	return response.Created(c, map[string]int{"count": n})
}

func (h *Notifications) Read(c fiber.Ctx) error {
	n, err := h.Notifications.MarkRead(c.Context(), c.Params("id"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, n)
}

func (h *Notifications) BySerial(c fiber.Ctx) error {
	found, err := h.Notifications.BySerial(c.Context(), c.Params("serial"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, found)
}

func (h *Notifications) Update(c fiber.Ctx) error {
	in, err := parse(c, input.UpdateNotification)
	if err != nil {
		return err
	}
	n, err := h.Notifications.Update(c.Context(), c.Params("id"), in)
	if err != nil {
		return err
	}
	return response.OK(c, n)
}

func (h *Notifications) Delete(c fiber.Ctx) error {
	n, err := h.Notifications.Delete(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	return response.OK(c, n)
}

type Diag struct{ Diag *services.Diag }

func diagQuery(q domain.Patch) services.DiagQuery {
	return services.DiagQuery{Serial: str(q, "Serial"), Severity: str(q, "Severity"), Code: str(q, "Code"),
		From: instant(q, "From"), To: instant(q, "To")}
}

func (h *Diag) Events(c fiber.Ctx) error {
	q, p, err := query(c, input.DiagEventsQuery, 20, 100)
	if err != nil {
		return err
	}
	found, err := h.Diag.FindEvents(c.Context(), diagQuery(q), p)
	if err != nil {
		return err
	}
	return response.Paged(c, found)
}

func (h *Diag) Health(c fiber.Ctx) error {
	q, p, err := query(c, input.DiagHealthQuery, 20, 100)
	if err != nil {
		return err
	}
	found, err := h.Diag.FindHealth(c.Context(), diagQuery(q), p)
	if err != nil {
		return err
	}
	return response.Paged(c, found)
}
