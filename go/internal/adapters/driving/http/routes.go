package http

import (
	"github.com/gofiber/fiber/v3"

	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/middleware"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// API holds what the routes need.
type API struct {
	Auth       *services.Auth
	Devices    *handlers.Devices
	Probes     *handlers.Probes
	Configs    *handlers.Configs
	Adjust     *handlers.Adjust
	Repairs    *handlers.Repairs
	Warranties *handlers.Warranties
	Firmware   *handlers.Firmware

	Telemetry     *handlers.Telemetry
	Notifications *handlers.Notifications
	Diag          *handlers.Diag
	Streams       *handlers.Streams
	Reports       *handlers.Reports
	Backup        *handlers.Backup
}

func (a *API) register(r fiber.Router) {
	user := middleware.RequireUser(a.Auth)
	admin := middleware.RequireRole(domain.RoleSuper, domain.RoleService, domain.RoleAdmin)
	provider := middleware.RequireRole(domain.RoleSuper, domain.RoleService)

	// The streams come first: /devices/stream is not a serial.
	streamUser := middleware.RequireStreamUser(a.Auth)
	r.Get("/telemetry/stream", streamUser, a.Streams.Telemetry)
	r.Get("/notifications/stream", streamUser, a.Streams.Notifications)
	r.Get("/devices/stream", streamUser, a.Streams.Devices)
	r.Get("/stream", streamUser, a.Streams.Multi)

	device := middleware.RequireDevice(a.Auth)
	r.Get("/telemetry", user, a.Telemetry.List)
	r.Post("/logday", device, a.Telemetry.Ingest)
	r.Put("/logday/:id", user, provider, a.Telemetry.Update)
	r.Delete("/logday/:id", user, provider, a.Telemetry.Delete)

	r.Get("/logday/:serialOrName", user, a.Reports.Summary)
	r.Get("/graph/:serialOrName", user, a.Reports.Graph)
	r.Get("/mobile", user, a.Reports.MobileNotifications)
	r.Get("/mobile/department/:departmentId", user, a.Reports.MobileDepartment)
	r.Get("/mobile/device/:serialOrName/graph", user, a.Reports.MobileGraph)

	r.Get("/backup/months", user, provider, a.Backup.Months)
	r.Post("/backup/exports/:month", user, provider, a.Backup.Export)
	r.Post("/backup/restores/:month", user, provider, a.Backup.Restore)
	r.Delete("/backup/restores/:month", user, provider, a.Backup.Remove)
	// Monitoring reads this without a login.
	r.Get("/health/archive", a.Backup.Health)

	r.Post("/notifications", device, a.Notifications.Create)
	r.Get("/notifications", user, a.Notifications.List)
	r.Get("/notifications/dashboard/count", user, a.Notifications.DashboardCount)
	r.Get("/notifications/unread-count", user, a.Notifications.UnreadCount)
	r.Post("/notifications/read-all", user, a.Notifications.ReadAll)
	r.Patch("/notifications/:id/read", user, a.Notifications.Read)
	r.Get("/notifications/:serial", user, a.Notifications.BySerial)
	r.Put("/notifications/:id", user, provider, a.Notifications.Update)
	r.Delete("/notifications/:id", user, provider, a.Notifications.Delete)

	r.Get("/device-diag/events", user, provider, a.Diag.Events)
	r.Get("/device-diag/health", user, provider, a.Diag.Health)

	r.Post("/devices", user, a.Devices.Create)
	r.Get("/devices", user, a.Devices.List)
	r.Get("/devices/:serial", user, a.Devices.BySerial)
	r.Get("/devices/by-name/:staticName", user, a.Devices.ByStaticName)
	r.Post("/devices/by-name/:staticName/swap", user, admin, a.Devices.Swap)
	r.Get("/devices/by-name/:staticName/assignments", user, a.Devices.Assignments)
	r.Get("/devices/by-name/:staticName/audit", user, admin, a.Devices.History)
	r.Put("/devices/:id", user, a.Devices.Update)
	r.Get("/users/:actorId/audit", user, admin, a.Devices.UserHistory)

	r.Post("/devices/:deviceId/probes", user, admin, a.Probes.Create)
	r.Get("/devices/:deviceId/probes", user, a.Probes.List)
	r.Get("/devices/:deviceId/probes/telemetry", user, a.Probes.Telemetry)
	r.Get("/probes/:id", user, a.Probes.Get)
	r.Put("/probes/:id", user, admin, a.Probes.Update)
	r.Delete("/probes/:id", user, admin, a.Probes.Delete)

	r.Post("/devices/:deviceId/config", user, admin, a.Configs.Create)
	r.Get("/devices/:deviceId/config", user, a.Configs.Get)
	r.Put("/devices/:deviceId/config", user, admin, a.Configs.Update)
	r.Delete("/devices/:deviceId/config", user, admin, a.Configs.Delete)

	// No login on purpose: boxes in the field have no usable credential.
	r.Get("/adjust/:serial", a.Adjust.Snapshot)
	r.Put("/adjust/:serial/probe/:channel", a.Adjust.Probe)
	r.Patch("/adjust/:serial/config", a.Adjust.Config)
	r.Patch("/adjust/:serial", a.Adjust.Device)

	r.Post("/repairs", user, provider, a.Repairs.Create)
	r.Get("/repairs", user, provider, a.Repairs.List)
	r.Get("/repairs/by-serial/:serial", user, provider, a.Repairs.BySerial)
	r.Get("/repairs/:id", user, provider, a.Repairs.Get)
	r.Put("/repairs/:id", user, provider, a.Repairs.Update)
	r.Delete("/repairs/:id", user, provider, a.Repairs.Delete)

	r.Post("/warranties", user, provider, a.Warranties.Create)
	r.Get("/warranties", user, provider, a.Warranties.List)
	r.Get("/warranties/by-serial/:serial", user, provider, a.Warranties.BySerial)
	r.Get("/warranties/:id", user, provider, a.Warranties.Get)
	r.Put("/warranties/:id", user, provider, a.Warranties.Update)

	r.Post("/firmware", user, provider, a.Firmware.Create)
	r.Get("/firmware", user, admin, a.Firmware.List)
	// Devices check for and fetch updates without a login.
	r.Get("/firmware/latest", a.Firmware.Latest)
	r.Get("/firmware/download/:version", a.Firmware.Download)
	r.Get("/firmware/:id", user, admin, a.Firmware.Get)
	r.Put("/firmware/:id", user, provider, a.Firmware.Update)
	r.Delete("/firmware/:id", user, provider, a.Firmware.Delete)
}
