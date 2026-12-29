package rabbitmq

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/input"
	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

// Routes is what each queue carries.
func Routes(cfg config.RabbitMQ, devices *services.Devices, telemetry *services.Telemetry, notifications *services.Notifications) map[string]map[string]Handler {
	online := func(up bool) Handler {
		return func(ctx context.Context, data json.RawMessage) error {
			var p struct{ Serial string }
			if err := json.Unmarshal(data, &p); err != nil {
				return err
			}
			return devices.SetOnline(ctx, p.Serial, up)
		}
	}
	return map[string]map[string]Handler{
		cfg.DeviceOnlineQueue: {"device-online": online(true), "device-offline": online(false)},
		cfg.LogQueue: {
			"device-log": func(ctx context.Context, data json.RawMessage) error {
				in, err := parse(input.CreateTelemetry, data)
				if err != nil {
					return err
				}
				serial, _ := in["Serial"].(string)
				started := time.Now()
				if _, err = telemetry.Ingest(ctx, in); err == nil {
					metrics.Ingest(started, serial)
				}
				return err
			},
			"device-notification": func(ctx context.Context, data json.RawMessage) error {
				in, err := parse(input.ReplayedNotification, data)
				if err != nil {
					return err
				}
				field := func(name string) string { s, _ := in[name].(string); return s }
				n := domain.NotificationInput{
					Serial: field("Serial"), Message: field("Message"), Detail: field("Detail"),
					Probe: strings.TrimSpace(field("Probe")), SourceID: field("SourceId"),
				}
				if at, ok := in["CreateAt"].(time.Time); ok {
					n.CreateAt = &at
				}
				if n.Probe == "" {
					n.Probe = ProbeChannel(n.Message)
				}
				_, err = notifications.Create(ctx, n)
				return err
			},
		},
	}
}

func parse(schema input.Schema, data json.RawMessage) (domain.Patch, error) {
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, domain.Invalid("payload must be an object")
	}
	return schema.Parse(object)
}

var (
	boxLevel = map[string]bool{"TEMP": true, "SD": true, "AC": true, "INTERNET": true, "REPORT": true}
	channel  = regexp.MustCompile(`^(?:PROBE)?(\d+)$`)
)

// ProbeChannel reads the probe out of a message such as PROBE1/TEMP/OVER.
func ProbeChannel(message string) string {
	head, _, _ := strings.Cut(message, "/")
	head = strings.ToUpper(strings.TrimSpace(head))
	if boxLevel[head] {
		return ""
	}
	if m := channel.FindStringSubmatch(head); m != nil {
		return m[1]
	}
	return ""
}
