package handlers

import (
	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/input"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/response"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// Probes and Configs check the scope here: /adjust shares their services and
// deliberately has no login.
type Probes struct {
	Probes *services.Probes
	Assign *services.Assignments
}

func (h *Probes) access(c fiber.Ctx, deviceID string) error {
	return h.Assign.AssertAccess(c.Context(), scope(c), deviceID)
}

func (h *Probes) find(c fiber.Ctx) (domain.Probe, error) {
	p, err := h.Probes.Get(c.Context(), c.Params("id"))
	if err != nil {
		return p, err
	}
	return p, h.access(c, p.DeviceId)
}

func (h *Probes) Create(c fiber.Ctx) error {
	patch, err := parse(c, input.CreateProbe)
	if err != nil {
		return err
	}
	deviceID := c.Params("deviceId")
	if err := h.access(c, deviceID); err != nil {
		return err
	}
	p, err := h.Probes.Create(c.Context(), deviceID, patch, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, p)
}

func (h *Probes) List(c fiber.Ctx) error {
	p, err := page(c)
	if err != nil {
		return err
	}
	deviceID := c.Params("deviceId")
	if err := h.access(c, deviceID); err != nil {
		return err
	}
	result, err := h.Probes.List(c.Context(), deviceID, p)
	if err != nil {
		return err
	}
	return response.Paged(c, result)
}

func (h *Probes) Telemetry(c fiber.Ctx) error {
	deviceID := c.Params("deviceId")
	if err := h.access(c, deviceID); err != nil {
		return err
	}
	latest, err := h.Probes.LatestTelemetry(c.Context(), deviceID)
	if err != nil {
		return err
	}
	return response.OK(c, latest)
}

func (h *Probes) Get(c fiber.Ctx) error {
	p, err := h.find(c)
	if err != nil {
		return err
	}
	return response.OK(c, p)
}

func (h *Probes) Update(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateProbe)
	if err != nil {
		return err
	}
	if _, err := h.find(c); err != nil {
		return err
	}
	p, err := h.Probes.Update(c.Context(), c.Params("id"), patch, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, p)
}

func (h *Probes) Delete(c fiber.Ctx) error {
	if _, err := h.find(c); err != nil {
		return err
	}
	p, err := h.Probes.Delete(c.Context(), c.Params("id"), actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, p)
}

type Configs struct {
	Configs *services.Configs
	Assign  *services.Assignments
}

// access returns the position the request is about, once the user may see it.
func (h *Configs) access(c fiber.Ctx) (string, error) {
	deviceID := c.Params("deviceId")
	return deviceID, h.Assign.AssertAccess(c.Context(), scope(c), deviceID)
}

func (h *Configs) Create(c fiber.Ctx) error {
	patch, err := parse(c, input.CreateConfig)
	if err != nil {
		return err
	}
	deviceID, err := h.access(c)
	if err != nil {
		return err
	}
	config, err := h.Configs.Create(c.Context(), deviceID, patch, actor(c))
	if err != nil {
		return err
	}
	return response.Created(c, config)
}

func (h *Configs) Get(c fiber.Ctx) error {
	deviceID, err := h.access(c)
	if err != nil {
		return err
	}
	config, err := h.Configs.Get(c.Context(), deviceID)
	if err != nil {
		return err
	}
	return response.OK(c, config)
}

func (h *Configs) Update(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateConfig)
	if err != nil {
		return err
	}
	deviceID, err := h.access(c)
	if err != nil {
		return err
	}
	config, err := h.Configs.Update(c.Context(), deviceID, patch, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, config)
}

func (h *Configs) Delete(c fiber.Ctx) error {
	deviceID, err := h.access(c)
	if err != nil {
		return err
	}
	config, err := h.Configs.Delete(c.Context(), deviceID, actor(c))
	if err != nil {
		return err
	}
	return response.OK(c, config)
}

type Adjust struct{ Adjust *services.Adjust }

func (h *Adjust) Snapshot(c fiber.Ctx) error {
	s, err := h.Adjust.Snapshot(c.Context(), c.Params("serial"))
	if err != nil {
		return err
	}
	return response.OK(c, s)
}

func (h *Adjust) Probe(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateProbe)
	if err != nil {
		return err
	}
	p, err := h.Adjust.UpdateProbe(c.Context(), c.Params("serial"), c.Params("channel"), patch)
	if err != nil {
		return err
	}
	return response.OK(c, p)
}

func (h *Adjust) Config(c fiber.Ctx) error {
	patch, err := parse(c, input.UpdateConfig)
	if err != nil {
		return err
	}
	config, err := h.Adjust.UpdateConfig(c.Context(), c.Params("serial"), patch)
	if err != nil {
		return err
	}
	return response.OK(c, config)
}

func (h *Adjust) Device(c fiber.Ctx) error {
	patch, err := parse(c, input.AdjustDevice)
	if err != nil {
		return err
	}
	d, err := h.Adjust.UpdateDevice(c.Context(), c.Params("serial"), patch)
	if err != nil {
		return err
	}
	return response.OK(c, d)
}
