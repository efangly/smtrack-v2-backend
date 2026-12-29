package handlers

import (
	"slices"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/input"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

type Repairs struct{ Repairs *services.Repairs }

func (h *Repairs) Create(c fiber.Ctx) error {
	patch, err := parse(c, input.CreateRepair)
	if err != nil {
		return err
	}
	r, err := h.Repairs.Create(c.Context(), patch, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, r)
}

func (h *Repairs) List(c fiber.Ctx) error {
	p, failures := input.PageRequest(c.Queries())
	status, given := c.Queries()["status"]
	if given && !slices.Contains(input.RepairStatuses, status) {
		failures = append([]string{"status must be one of the following values: " +
			strings.Join(input.RepairStatuses, ", ")}, failures...)
	}
	if len(failures) > 0 {
		return domain.Invalid(failures...)
	}
	result, err := h.Repairs.List(c.Context(), status, p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Repairs) BySerial(c fiber.Ctx) error {
	found, err := h.Repairs.BySerial(c.Context(), c.Params("serial"))
	if err != nil {
		return err
	}
	return response.OK(c, found)
}

func (h *Repairs) Get(c fiber.Ctx) error {
	r, err := h.Repairs.Get(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	return response.OK(c, r)
}

func (h *Repairs) Update(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateRepair)
	if err != nil {
		return err
	}
	r, err := h.Repairs.Update(c.Context(), c.Params("id"), patch, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, r)
}

func (h *Repairs) Delete(c fiber.Ctx) error {
	r, err := h.Repairs.Delete(c.Context(), c.Params("id"), actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, r)
}

type Warranties struct{ Warranties *services.Warranties }

func (h *Warranties) Create(c fiber.Ctx) error {
	patch, err := parse(c, input.CreateWarranty)
	if err != nil {
		return err
	}
	w, err := h.Warranties.Create(c.Context(), patch, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, w)
}

func (h *Warranties) List(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	soon := c.Query("expiringSoon")
	result, err := h.Warranties.List(c.Context(), strings.TrimSpace(c.Query("search")), soon == "true" || soon == "1", p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Warranties) BySerial(c fiber.Ctx) error {
	found, err := h.Warranties.BySerial(c.Context(), c.Params("serial"))
	if err != nil {
		return err
	}
	return response.OK(c, found)
}

func (h *Warranties) Get(c fiber.Ctx) error {
	w, err := h.Warranties.Get(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	return response.OK(c, w)
}

func (h *Warranties) Update(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateWarranty)
	if err != nil {
		return err
	}
	w, err := h.Warranties.Update(c.Context(), c.Params("id"), patch, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, w)
}

type Firmware struct {
	Firmware *services.Firmware
	MaxSize  int64
}

func (h *Firmware) Create(c fiber.Ctx) error {
	file, err := upload(c, "file", h.MaxSize)
	if err != nil {
		return err
	}
	patch, err := parse(c, input.CreateFirmware)
	if err != nil {
		return err
	}
	if file == nil {
		return domain.NewError(domain.KindInvalid, "File is required")
	}
	f, err := h.Firmware.Create(c.Context(), patch, file, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, f)
}

func (h *Firmware) List(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	result, err := h.Firmware.List(c.Context(), p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Firmware) Latest(c fiber.Ctx) error {
	f, err := h.Firmware.Latest(c.Context())
	if err != nil {
		return err
	}
	return response.OK(c, f)
}

func (h *Firmware) Get(c fiber.Ctx) error {
	f, err := h.Firmware.Get(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	return response.OK(c, f)
}

// Download sends the file itself, without the envelope.
func (h *Firmware) Download(c fiber.Ctx) error {
	f, body, err := h.Firmware.Download(c.Context(), c.Params("version"))
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "application/octet-stream")
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+f.FileName+`"`)
	return c.Send(body)
}

func (h *Firmware) Update(c fiber.Ctx) error {
	file, err := upload(c, "file", h.MaxSize)
	if err != nil {
		return err
	}
	patch, err := parse(c, input.UpdateFirmware)
	if err != nil {
		return err
	}
	f, err := h.Firmware.Update(c.Context(), c.Params("id"), patch, file, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, f)
}

func (h *Firmware) Delete(c fiber.Ctx) error {
	f, err := h.Firmware.Delete(c.Context(), c.Params("id"), actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, f)
}
