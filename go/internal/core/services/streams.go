package services

import (
	"context"
	"log/slog"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Streams turns events into what SSE clients receive.
type Streams struct {
	Assign *Assignments
	Out    ports.Broadcaster
}

func (s *Streams) Telemetry(ctx context.Context, e domain.Event) error {
	log, ok := e.Entity.(domain.LogDay)
	if !ok {
		return nil
	}
	location, err := s.Assign.ResolveLocation(ctx, log.Serial)
	if err != nil {
		// Only global users see an event whose owner is unknown.
		slog.WarnContext(ctx, "resolve location failed", "serial", log.Serial, "error", err.Error())
	}
	s.Out.Broadcast("telemetry", log, location)
	return nil
}

// Device sends the whole position, so a dashboard can replace what it holds.
func (s *Streams) Device(_ context.Context, e domain.Event) error {
	d, ok := e.Entity.(domain.DeviceView)
	if !ok {
		return nil
	}
	payload := map[string]any{
		"action": e.Action, "deviceId": d.Id, "staticName": d.StaticName, "serial": d.Serial,
		"device": d, "at": e.At,
	}
	if e.Swapped {
		payload["previousSerial"] = e.PreviousSerial
	}
	if e.Actor != nil {
		payload["actor"] = map[string]any{"id": e.Actor.ID, "name": e.Actor.Name, "role": e.Actor.Role}
	}
	s.Out.Broadcast("device", payload, d.Place())
	return nil
}
