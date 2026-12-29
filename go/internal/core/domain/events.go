package domain

import "time"

type EventKind string

const (
	DeviceChanged    EventKind = "device.changed"
	ProbeChanged     EventKind = "probe.changed"
	ConfigChanged    EventKind = "config.changed"
	RepairChanged    EventKind = "repair.changed"
	WarrantyChanged  EventKind = "warranty.changed"
	FirmwareChanged  EventKind = "firmware.changed"
	TelemetryCreated EventKind = "telemetry.created"
)

// Event is a change other parts of the process react to.
type Event struct {
	Kind   EventKind
	Action string
	// EntityID is the changed row; DeviceID the position it belongs to, if any.
	EntityID, DeviceID string
	// Entity is the whole row after the change.
	Entity any
	// Actor is nil for changes no user made.
	Actor *Principal
	At    time.Time
	// PreviousSerial is the box taken out, on a swap only.
	Swapped        bool
	PreviousSerial *string
}
