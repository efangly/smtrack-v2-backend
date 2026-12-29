package services

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Telemetry is the one way logs get in, whether over MQTT, HTTP or RabbitMQ,
// and how they are read back.
type Telemetry struct {
	Logs   ports.Store[domain.LogDay]
	Assign *Assignments
	Probes *Probes
	Cache  ports.Cache
	Bus    *Bus
}

// Ingest stores one reading, stamped with the position and probe it was taken
// at. A box in stock keeps its logs without either.
func (s *Telemetry) Ingest(ctx context.Context, in domain.Patch) (domain.LogDay, error) {
	var none domain.LogDay
	serial := strings.TrimSpace(text(in, "Serial", ""))
	if serial == "" {
		return none, domain.NewError(domain.KindInvalid, "serial is required (from payload or topic)")
	}
	deviceID, err := s.Assign.ResolveDeviceID(ctx, serial)
	if err != nil {
		return none, err
	}
	channel := strings.TrimSpace(text(in, "Probe", ""))
	if channel == "" {
		channel = "1"
	}

	_, given := in["SendTime"].(time.Time)
	row := domain.LogDay{SendTime: time.Now().UTC().Truncate(time.Millisecond), TempInternal: ptr(0.0)}
	// Serial and probe are set below; no send time means now.
	values := domain.Patch{}
	for field, v := range in {
		switch {
		case field == "Serial" || field == "Probe" || (field == "SendTime" && v == nil):
		case v == nil && field != "TempInternal":
			return none, domain.NewError(domain.KindInvalid, strings.ToLower(field[:1])+field[1:]+" must not be null")
		default:
			values[field] = v
		}
	}
	if err := domain.Apply(&row, values); err != nil {
		return none, err
	}
	row.Serial, row.Probe, row.DeviceId = serial, channel, deviceID
	if deviceID != nil {
		id, err := s.Probes.Resolve(ctx, *deviceID, channel)
		if err != nil {
			return none, err
		}
		row.ProbeId = &id
	}

	err = s.Logs.Create(ctx, &row)
	switch {
	case err == nil:
	case isKind(err, domain.KindConflict) && given:
		// A redelivery: answer with the stored row and announce nothing.
		return s.Logs.One(ctx, domain.Query{Where: []domain.Cond{
			domain.Is("Serial", serial), domain.Is("Probe", channel), domain.Is("SendTime", row.SendTime),
		}})
	case isKind(err, domain.KindInvalid):
		// An unknown serial has always answered 404 here.
		var de *domain.Error
		errors.As(err, &de)
		return none, domain.WrapError(domain.KindNotFound, "The requested resource was not found", de)
	default:
		return none, err
	}
	slog.DebugContext(ctx, "telemetry stored", "serial", serial)
	s.Bus.Publish(ctx, domain.Event{Kind: domain.TelemetryCreated, EntityID: row.Id, DeviceID: deref(deviceID), Entity: row})
	return row, nil
}

// InvalidateOnIngest drops the reports a new reading changes.
func (s *Telemetry) InvalidateOnIngest(ctx context.Context, e domain.Event) error {
	if e.DeviceID != "" {
		s.Cache.DelPattern(ctx, "graph:"+e.DeviceID+":*")
		s.Cache.DelPattern(ctx, "logday:"+e.DeviceID+":*")
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

type TelemetryQuery struct {
	Serial, DeviceID, SerialOrName, ProbeID, Probe string
	// Range is 1d, 7d, 30d, custom or empty.
	Range    string
	From, To *time.Time
}

var rangeDays = map[string]int{"1d": 1, "7d": 7, "30d": 30}

// Find reads logs newest first. Rows are filtered by the position stamped at
// ingest, so history stays with its tenant when a box moves.
func (s *Telemetry) Find(ctx context.Context, q TelemetryQuery, p domain.PageRequest, scope domain.Scope) (domain.Page[domain.LogDay], error) {
	var none domain.Page[domain.LogDay]
	identities := 0
	for _, v := range []string{q.Serial, q.DeviceID, q.SerialOrName} {
		if v != "" {
			identities++
		}
	}
	if identities > 1 {
		return none, domain.NewError(domain.KindInvalid, "ระบุ serial, deviceId หรือ serialOrName ได้เพียงอย่างเดียว")
	}

	var where []domain.Cond
	if !scope.Global {
		where = append(where, domain.OnDevices(scope))
	}
	if q.SerialOrName != "" {
		id, err := s.Assign.ResolveOrNotFound(ctx, q.SerialOrName, scope)
		if err != nil {
			return none, err
		}
		q.DeviceID = id
	}
	for field, value := range map[string]string{"Serial": q.Serial, "DeviceId": q.DeviceID, "ProbeId": q.ProbeID, "Probe": q.Probe} {
		if value != "" {
			where = append(where, domain.Is(field, value))
		}
	}
	from, to := q.From, q.To
	switch {
	case q.Range == "custom":
		if from == nil || to == nil {
			return none, domain.NewError(domain.KindInvalid, "from and to are required when range=custom")
		}
	case q.Range != "":
		now := time.Now().UTC()
		start := now.Add(-time.Duration(rangeDays[q.Range]) * 24 * time.Hour)
		from, to = &start, &now
	}
	if from != nil {
		where = append(where, domain.AtLeast("SendTime", *from))
	}
	if to != nil {
		where = append(where, domain.AtMost("SendTime", *to))
	}
	return paginate(ctx, s.Logs, domain.Query{Where: where, OrderBy: "SendTime", Desc: true}, p)
}

func (s *Telemetry) Update(ctx context.Context, id string, in domain.Patch) (domain.LogDay, error) {
	return s.Logs.Update(ctx, in, byID(id))
}

func (s *Telemetry) Delete(ctx context.Context, id string) (domain.LogDay, error) {
	return s.Logs.Delete(ctx, byID(id))
}
