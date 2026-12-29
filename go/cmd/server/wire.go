package main

import (
	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/cache"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/security"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/storage"
	httpadapter "github.com/efangly/smtrack-backend/internal/adapters/driving/http"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// wireAPI builds the use cases over their adapters.
func wireAPI(cfg config.Config, db *gorm.DB) (*httpadapter.API, func(), error) {
	redis, err := cache.New(cfg.RedisURL)
	if err != nil {
		return nil, nil, err
	}
	images, err := storage.New(cfg.Device)
	if err != nil {
		return nil, nil, err
	}
	firmwareFiles, err := storage.New(cfg.Firmware)
	if err != nil {
		return nil, nil, err
	}

	var (
		deviceRows = database.NewDevices(db)
		hardware   = database.NewHardware(db)
		history    = database.NewAssignments(db)
		probeRows  = database.NewProbes(db)
		configRows = database.NewConfigs(db)
		tx         = database.NewTx(db)
		bus        = services.NewBus()
	)

	assign := &services.Assignments{Devices: deviceRows, Hardware: hardware, History: history, Tx: tx, Cache: redis, Bus: bus}
	devices := &services.Devices{Devices: deviceRows, Hardware: hardware, Configs: configRows, Probes: probeRows,
		History: history, Assign: assign, Tx: tx, Cache: redis, Images: images, Bus: bus}
	probes := &services.Probes{Probes: probeRows, Logs: database.NewLogs(db), Cache: redis, Bus: bus}
	configs := &services.Configs{Configs: configRows, Bus: bus}
	audit := &services.Audit{DeviceRows: database.NewDeviceAudit(db), UserRows: database.NewUserAudit(db), Snapshot: wire.Encode}

	bus.Subscribe(audit.RecordDevice, domain.DeviceChanged)
	bus.Subscribe(audit.RecordUser, domain.DeviceChanged, domain.ProbeChanged, domain.ConfigChanged,
		domain.RepairChanged, domain.WarrantyChanged)
	bus.Subscribe(probes.InvalidateOnChange, domain.ProbeChanged)

	api := &httpadapter.API{
		Auth:       services.NewAuth(security.NewJWT(cfg.JWTSecret, cfg.DeviceJWT), cfg.GuestTenantID),
		Devices:    &handlers.Devices{Devices: devices, Assign: assign, Audit: audit},
		Probes:     &handlers.Probes{Probes: probes, Assign: assign},
		Configs:    &handlers.Configs{Configs: configs, Assign: assign},
		Adjust:     &handlers.Adjust{Adjust: &services.Adjust{Devices: devices, Probes: probes, Configs: configs}},
		Repairs:    &handlers.Repairs{Repairs: &services.Repairs{Repairs: database.NewRepairs(db), Bus: bus}},
		Warranties: &handlers.Warranties{Warranties: &services.Warranties{Warranties: database.NewWarranties(db), Bus: bus}},
		Firmware: &handlers.Firmware{MaxSize: cfg.FirmwareMaxFileSize,
			Firmware: &services.Firmware{Firmwares: database.NewFirmwares(db), Files: firmwareFiles, Bus: bus}},
	}
	return api, func() { _ = redis.Close() }, nil
}
