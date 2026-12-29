package domain

import "time"

// DeviceView is a position together with the box installed in it.
type DeviceView struct {
	Device
	Hardware *Hardware
}

func (d Device) Place() Location {
	return Location{TenantID: deref(d.TenantId), DepartmentID: d.DepartmentId}
}

// SerialOrEmpty is the installed box, or "" for a position without one.
func (d Device) SerialOrEmpty() string { return deref(d.Serial) }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type SwapResult struct {
	Device         DeviceView
	PreviousSerial *string
	Assignment     DeviceAssignment
}

type ProbeTelemetry struct {
	Id, Channel                                  string
	Name, Type                                   *string
	DoorQty                                      int
	Temp, TempDisplay, Humidity, HumidityDisplay *float64
	Door1, Door2, Door3, Plug                    *bool
	Battery                                      *int
	SendTime                                     *time.Time
}

// AdjustSnapshot is what a box reads about itself.
type AdjustSnapshot struct {
	Device DeviceView
	Config *Config
	Probe  []Probe
}

// DeviceAuditEntry is an audit row with its change from the row before it.
type DeviceAuditEntry struct {
	Id, DeviceId, StaticName, Action string
	ActorId, ActorName, ActorRole    *string
	CreateAt                         time.Time
	Diff                             map[string]any
}
