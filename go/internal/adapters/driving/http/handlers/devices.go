package handlers

import (
	"bytes"
	"strings"

	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/input"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

const maxImageSize = 5 << 20

type Devices struct {
	Devices *services.Devices
	Assign  *services.Assignments
	Audit   *services.Audit
}

// imageType trusts the content, not the declared type.
func imageType(b []byte) bool {
	return bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}) ||
		bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) ||
		(len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP")
}

func (h *Devices) input(c fiber.Ctx, schema input.Schema) (services.DeviceInput, error) {
	var in services.DeviceInput
	picture, err := upload(c, "positionPic", maxImageSize)
	if err != nil {
		return in, err
	}
	patch, err := parse(c, schema)
	if err != nil {
		return in, err
	}
	if picture != nil && !imageType(picture.Body) {
		return in, domain.NewError(domain.KindInvalid, "Validation failed (current file type is "+
			picture.ContentType+`, expected type is /^image\/(jpe?g|png|webp)$/)`)
	}
	in = services.DeviceInput{Device: patch, Hardware: domain.Patch{}, Picture: picture}
	for _, name := range []string{"Firmware", "InstallDate"} {
		if v, ok := patch[name]; ok {
			if v != nil {
				in.Hardware[name] = v
			}
			delete(patch, name)
		}
	}
	in.Serial, _ = patch["Serial"].(string)
	delete(patch, "Serial")
	return in, nil
}

func (h *Devices) Create(c fiber.Ctx) error {
	in, err := h.input(c, input.CreateDevice)
	if err != nil {
		return err
	}
	d, err := h.Devices.Create(c.Context(), in, scope(c), actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, d)
}

func departments(c fiber.Ctx) []string {
	var raw []string
	for _, v := range c.Request().URI().QueryArgs().PeekMulti("departmentId") {
		raw = append(raw, string(v))
	}
	if len(raw) == 1 {
		raw = strings.Split(raw[0], ",")
	}
	var out []string
	for _, v := range raw {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (h *Devices) List(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	filter := services.DeviceFilter{Departments: departments(c), Search: strings.TrimSpace(c.Query("search"))}
	result, err := h.Devices.List(c.Context(), filter, p, scope(c))
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Devices) BySerial(c fiber.Ctx) error {
	d, err := h.Devices.BySerial(c.Context(), c.Params("serial"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, d)
}

func (h *Devices) ByStaticName(c fiber.Ctx) error {
	d, err := h.Devices.ByStaticName(c.Context(), c.Params("staticName"), scope(c))
	if err != nil {
		return err
	}
	return response.OK(c, d)
}

func (h *Devices) Swap(c fiber.Ctx) error {
	patch, err := parse(c, input.SwapDevice)
	if err != nil {
		return err
	}
	name := c.Params("staticName")
	if _, err := h.Devices.ByStaticName(c.Context(), name, scope(c)); err != nil {
		return err
	}
	serial, _ := patch["Serial"].(string)
	var reason *string
	if r, ok := patch["Reason"].(string); ok {
		reason = &r
	}
	result, err := h.Assign.SwapByStaticName(c.Context(), name, serial, reason, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, result)
}

func (h *Devices) Assignments(c fiber.Ctx) error {
	d, err := h.Devices.ByStaticName(c.Context(), c.Params("staticName"), scope(c))
	if err != nil {
		return err
	}
	history, err := h.Assign.Of(c.Context(), d.Id)
	if err != nil {
		return err
	}
	return response.OK(c, history)
}

// Update takes the serial of the installed box as its id.
func (h *Devices) Update(c fiber.Ctx) error {
	in, err := h.input(c, input.UpdateDevice)
	if err != nil {
		return err
	}
	d, err := h.Devices.Update(c.Context(), c.Params("id"), in, scope(c), actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, d)
}

func (h *Devices) History(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	d, err := h.Devices.ByStaticName(c.Context(), c.Params("staticName"), scope(c))
	if err != nil {
		return err
	}
	result, err := h.Audit.ByDevice(c.Context(), d.Id, p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Devices) UserHistory(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	result, err := h.Audit.ByActor(c.Context(), c.Params("actorId"), p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}
