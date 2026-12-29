package handlers

import (
	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/input"
	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

type Reports struct {
	Reports *services.Reports
	Assign  *services.Assignments
}

func (h *Reports) Summary(c fiber.Ctx) error {
	id, err := h.Assign.ResolveOrNotFound(c.Context(), c.Params("serialOrName"), scope(c))
	if err != nil {
		return err
	}
	days, err := h.Reports.Summary(c.Context(), id)
	if err != nil {
		return err
	}
	return response.OK(c, days)
}

func (h *Reports) Graph(c fiber.Ctx) error {
	raw := map[string]any{}
	for k, v := range c.Queries() {
		raw[k] = v
	}
	q, err := input.GraphQuery.Parse(raw)
	if err != nil {
		return err
	}
	id, err := h.Assign.ResolveOrNotFound(c.Context(), c.Params("serialOrName"), scope(c))
	if err != nil {
		return err
	}
	series, err := h.Reports.Series(c.Context(), id, services.GraphQuery{
		Range: str(q, "Range"), From: instant(q, "From"), To: instant(q, "To"), ProbeID: str(q, "ProbeId"),
	})
	if err != nil {
		return err
	}
	return response.OK(c, series)
}

func (h *Reports) MobileNotifications(c fiber.Ctx) error {
	q, p, err := query(c, input.MobileQuery, 20, 100)
	if err != nil {
		return err
	}
	found, err := h.Reports.MobileNotifications(c.Context(), str(q, "DeviceId"), p, scope(c))
	if err != nil {
		return err
	}
	return response.Paged(c, found)
}

func (h *Reports) MobileDepartment(c fiber.Ctx) error {
	devices, err := h.Reports.Department(c.Context(), c.Params("departmentId"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, devices)
}

func (h *Reports) MobileGraph(c fiber.Ctx) error {
	series, err := h.Reports.MobileGraph(c.Context(), c.Params("serialOrName"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, series)
}

type Backup struct {
	Archive *services.Archive
	Status  *services.ArchiveStatus
}

func (h *Backup) Months(c fiber.Ctx) error {
	months, err := h.Archive.Months(c.Context())
	if err != nil {
		return err
	}
	return response.OK(c, months)
}

func (h *Backup) Export(c fiber.Ctx) error {
	meta, err := h.Archive.ExportMonth(c.Context(), c.Params("month"), domain.LogDays)
	if err != nil {
		return err
	}
	return response.Created(c, meta)
}

func (h *Backup) Restore(c fiber.Ctx) error {
	result, err := h.Archive.RestoreMonth(c.Context(), c.Params("month"))
	if err != nil {
		return err
	}
	return response.Created(c, result)
}

func (h *Backup) Remove(c fiber.Ctx) error {
	result, err := h.Archive.RemoveMonth(c.Context(), c.Params("month"))
	if err != nil {
		return err
	}
	return response.OK(c, result)
}

// Health answers without the envelope, and 503 when the archive is behind.
func (h *Backup) Health(c fiber.Ctx) error {
	s, err := h.Status.Get(c.Context())
	if err != nil {
		return err
	}
	if !s.Healthy {
		reasons := ""
		for i, r := range s.Reasons {
			if i > 0 {
				reasons += "; "
			}
			reasons += r
		}
		return domain.NewError(domain.KindUnavailable, "archive degraded: "+reasons)
	}
	return c.JSON(wire.Value(map[string]any{
		"status": "ok", "checkedAt": s.CheckedAt, "lastSuccessfulRunAt": s.LastSuccessfulRunAt,
		"reasons": s.Reasons, "tables": s.Tables,
	}))
}
