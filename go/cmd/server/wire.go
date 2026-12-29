package main

import (
	"log/slog"

	"gorm.io/gorm"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/cache"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/database"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/messaging"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/security"
	"github.com/efangly/smtrack-backend/internal/adapters/driven/storage"
	httpadapter "github.com/efangly/smtrack-backend/internal/adapters/driving/http"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/handlers"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/http/stream"
	mqttadapter "github.com/efangly/smtrack-backend/internal/adapters/driving/mqtt"
	rmqadapter "github.com/efangly/smtrack-backend/internal/adapters/driving/rabbitmq"
	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
	"github.com/efangly/smtrack-backend/internal/wiring"
)

// application is everything that runs beside the HTTP listener.
type application struct {
	api *httpadapter.API
	hub *stream.Hub
	// start takes messages in; stop ends that and lets go of the connections.
	start, stop func()
}

// build assembles the use cases over their adapters.
func build(cfg config.Config, db *gorm.DB) (*application, error) {
	redis, err := cache.New(cfg.RedisURL)
	if err != nil {
		return nil, err
	}
	images, err := storage.New(cfg.Device)
	if err != nil {
		return nil, err
	}
	firmwareFiles, err := storage.New(cfg.Firmware)
	if err != nil {
		return nil, err
	}

	job, err := wiring.Archive(cfg, db)
	if err != nil {
		return nil, err
	}

	var (
		deviceRows = database.NewDevices(db)
		hardware   = database.NewHardware(db)
		history    = database.NewAssignments(db)
		probeRows  = database.NewProbes(db)
		configRows = database.NewConfigs(db)
		tx         = database.NewTx(db)
		bus        = services.NewBus()
		hub        = stream.NewHub()
		publisher  = messaging.NewMQTT(mqttadapter.Options(cfg.MQTT, cfg.MQTT.ClientID+"-pub"), cfg.MQTT.NotificationTopicPrefix)
		pusher     = messaging.NewRabbitMQ(cfg.RabbitMQURL, cfg.RabbitMQ.FCMQueue)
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
	archived := database.NewLogArchive(db)
	telemetry := &services.Telemetry{Logs: database.NewLogs(db), Assign: assign, Probes: probes, Cache: redis, Bus: bus,
		Devices: deviceRows, Archived: archived, Restored: job.Restored}
	notifications := &services.Notifications{Rows: database.NewNotifications(db), Devices: deviceRows, Assign: assign,
		Probes: probes, Cache: redis, Publisher: publisher, Pusher: pusher, Streams: hub, PushEnabled: cfg.PushEnabled}
	diag := &services.Diag{Events: database.NewDeviceEvents(db), Health: database.NewDeviceHealth(db), Hardware: hardware}
	reports := &services.Reports{Devices: deviceRows, Probes: probeRows, Logs: database.NewLogs(db), Archived: archived,
		Rows: database.NewReports(db), Assign: assign, Restored: job.Restored, Notices: notifications, Cache: redis}
	archiveStatus := &services.ArchiveStatus{Job: job}
	metrics.ObserveArchive(archiveStatus.Get)
	streams := &services.Streams{Assign: assign, Out: hub}
	hub.Unread = notifications.UnreadCount
	if !cfg.PushEnabled {
		slog.Warn("NOTIFICATION_PUSH_ENABLED=false: no MQTT or FCM notifications")
	}

	bus.Subscribe(probes.InvalidateOnChange, domain.ProbeChanged)
	bus.Subscribe(telemetry.InvalidateOnIngest, domain.TelemetryCreated)
	bus.Subscribe(streams.Telemetry, domain.TelemetryCreated)
	bus.Subscribe(streams.Device, domain.DeviceChanged)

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
		Telemetry:     &handlers.Telemetry{Telemetry: telemetry},
		Notifications: &handlers.Notifications{Notifications: notifications},
		Diag:          &handlers.Diag{Diag: diag},
		Streams:       &handlers.Streams{Hub: hub},
		Reports:       &handlers.Reports{Reports: reports, Assign: assign},
		Backup:        &handlers.Backup{Archive: job.Archive, Status: archiveStatus},
	}

	var subscriber *mqttadapter.Subscriber
	consumer := rmqadapter.NewConsumer(cfg.RabbitMQURL, cfg.RabbitMQ.PrefetchCount,
		rmqadapter.Routes(cfg.RabbitMQ, devices, telemetry, notifications))
	return &application{
		api: api,
		hub: hub,
		start: func() {
			subscriber = mqttadapter.Start(cfg.MQTT, telemetry, diag)
			consumer.Start()
		},
		stop: func() {
			hub.Close()
			if subscriber != nil {
				subscriber.Close()
			}
			consumer.Close()
			publisher.Close()
			pusher.Close()
			_ = redis.Close()
		},
	}, nil
}
