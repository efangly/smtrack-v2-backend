package input

import (
	"math"
	"regexp"
	"strings"
)

var (
	zoneSuffix  = regexp.MustCompile(`(?i)(?:Z|[+-]\d{2}:?\d{2})$`)
	wallClockRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?$`)
)

// DeviceTime reads a device's clock as Thai time. The firmware appends Z to
// local time, so whatever zone it sends is dropped.
func DeviceTime(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	bare := strings.Replace(zoneSuffix.ReplaceAllString(strings.TrimSpace(s), ""), " ", "T", 1)
	if wallClockRe.MatchString(bare) {
		return bare + "+07:00"
	}
	return v
}

func rounded(v any) any {
	if n, ok := v.(float64); ok {
		return math.Round(n)
	}
	return v
}

func bound(n float64) *float64 { return &n }

var deviceClock = func(name string) Field { return Field{Name: name, Type: ISODate, Prepare: DeviceTime} }

// Severities a box may report.
var Severities = []string{"info", "warning", "error", "critical"}

func text(name string, max int) Field { return Field{Name: name, Type: String, MaxLen: max} }

func intRange(name string, min, max float64) Field {
	return Field{Name: name, Type: Int, Min: bound(min), Max: bound(max)}
}

const int4Max = math.MaxInt32

var (
	CreateTelemetry = join(
		optional(String, "serial"),
		optional(Number, "temp", "tempDisplay", "humidity", "humidityDisplay"),
		Schema{deviceClock("sendTime")},
		optional(Bool, "plug", "door1", "door2", "door3", "internet"),
		optional(String, "probe"),
		Schema{{Name: "battery", Type: Int, Prepare: rounded}},
		optional(Number, "tempInternal"),
		optional(Bool, "extMemory"),
	)
	UpdateTelemetry = Partial(CreateTelemetry)

	CreateNotification = join(
		Schema{required("serial"), required("message")},
		optional(String, "detail", "probe"),
	)
	UpdateNotification = Partial(CreateNotification)
	// ReplayedNotification carries what makes a replay idempotent.
	ReplayedNotification = join(CreateNotification, optional(String, "sourceId"), Schema{deviceClock("createAt")})

	DeviceEvent = Schema{
		{Name: "severity", Required: true, Enum: Severities},
		{Name: "code", Type: String, Required: true, NotEmpty: true, MaxLen: 64},
		text("message", 500),
		{Name: "context", Type: Object},
		text("firmware", 32),
		intRange("count", 1, 1_000_000),
		deviceClock("occurredAt"),
	}
	DeviceHealth = Schema{
		intRange("rssi", -200, 0),
		intRange("freeHeap", 0, int4Max),
		intRange("uptime", 0, int4Max),
		intRange("battery", 0, 100),
		text("firmware", 32),
		deviceClock("reportedAt"),
	}

	TelemetryQuery = join(
		optional(String, "serial", "deviceId", "serialOrName"),
		Schema{{Name: "probeId", Type: UUID}},
		optional(String, "probe"),
		Schema{{Name: "range", Enum: []string{"1d", "7d", "30d", "custom"}}},
		optional(ISODate, "from", "to"),
	)
	GraphQuery = join(
		Schema{{Name: "range", Enum: []string{"1d", "7d", "30d", "custom"}}},
		optional(ISODate, "from", "to"),
		Schema{{Name: "probeId", Type: UUID}},
	)
	MobileQuery       = optional(String, "deviceId")
	NotificationQuery = optional(String, "filter", "category", "severity")
	DiagEventsQuery   = join(
		optional(String, "serial"),
		Schema{{Name: "severity", Enum: Severities}},
		optional(String, "code"),
		optional(ISODate, "from", "to"),
	)
	DiagHealthQuery = join(Schema{required("serial")}, optional(ISODate, "from", "to"))
)
