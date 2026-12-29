package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

const (
	maxContextBytes = 4096
	maxClockAhead   = 24 * time.Hour
)

var earliestDeviceTime = time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)

// Diag keeps what boxes report about themselves, for the service team.
type Diag struct {
	Events   ports.Store[domain.DeviceEvent]
	Health   ports.Store[domain.DeviceHealth]
	Hardware ports.Store[domain.Hardware]
}

// deviceTime ignores a clock that is obviously wrong.
func deviceTime(ctx context.Context, serial string, in domain.Patch, field string) time.Time {
	now := time.Now().UTC().Truncate(time.Millisecond)
	t, ok := in[field].(time.Time)
	if !ok {
		return now
	}
	if t.Before(earliestDeviceTime) || t.After(now.Add(maxClockAhead)) {
		slog.WarnContext(ctx, "device clock is off, using server time", "serial", serial, "reported", t)
		return now
	}
	return t
}

// dropNulls treats an explicit null as not sent.
func dropNulls(in domain.Patch) {
	for field, v := range in {
		if v == nil {
			delete(in, field)
		}
	}
}

// once treats a repeat as already done.
func once(err error) (bool, error) {
	switch {
	case err == nil:
		return true, nil
	case isKind(err, domain.KindConflict):
		return false, nil
	}
	return false, err
}

func (s *Diag) RecordEvent(ctx context.Context, serial string, in domain.Patch) (bool, error) {
	var raw json.RawMessage
	if c, ok := in["Context"].(map[string]any); ok {
		encoded, err := json.Marshal(c)
		if err != nil {
			return false, err
		}
		if len(encoded) > maxContextBytes {
			return false, domain.NewError(domain.KindInvalid, fmt.Sprintf("context ใหญ่เกิน %d bytes", maxContextBytes))
		}
		raw = encoded
	}
	delete(in, "Context")
	dropNulls(in)
	event := domain.DeviceEvent{Count: 1}
	at := deviceTime(ctx, serial, in, "OccurredAt")
	delete(in, "OccurredAt")
	if err := domain.Apply(&event, in); err != nil {
		return false, err
	}
	event.Serial, event.OccurredAt, event.Context = serial, at, raw
	return once(s.Events.Create(ctx, &event))
}

func (s *Diag) RecordHealth(ctx context.Context, serial string, in domain.Patch) (bool, error) {
	var h domain.DeviceHealth
	at := deviceTime(ctx, serial, in, "ReportedAt")
	delete(in, "ReportedAt")
	dropNulls(in)
	if err := domain.Apply(&h, in); err != nil {
		return false, err
	}
	h.Serial, h.ReportedAt = serial, at
	stored, err := once(s.Health.Create(ctx, &h))
	if !stored || h.Firmware == nil || *h.Firmware == "" {
		return stored, err
	}
	// A late report must not bring an old firmware version back.
	newer, err := s.Health.Count(ctx, domain.Is("Serial", serial), domain.After("ReportedAt", at), domain.Present("Firmware"))
	if err != nil || newer > 0 {
		return true, err
	}
	_, err = s.Hardware.UpdateAll(ctx, domain.Patch{"Firmware": *h.Firmware},
		domain.Is("Serial", serial), domain.Not("Firmware", *h.Firmware))
	return true, err
}

type DiagQuery struct {
	Serial, Severity, Code string
	From, To               *time.Time
}

func (q DiagQuery) where(timeField string) []domain.Cond {
	var where []domain.Cond
	for field, value := range map[string]string{"Serial": q.Serial, "Severity": q.Severity, "Code": q.Code} {
		if value != "" {
			where = append(where, domain.Is(field, value))
		}
	}
	if q.From != nil {
		where = append(where, domain.AtLeast(timeField, *q.From))
	}
	if q.To != nil {
		where = append(where, domain.AtMost(timeField, *q.To))
	}
	return where
}

func (s *Diag) FindEvents(ctx context.Context, q DiagQuery, p domain.PageRequest) (domain.Page[domain.DeviceEvent], error) {
	return paginate(ctx, s.Events, domain.Query{Where: q.where("OccurredAt"), OrderBy: "OccurredAt", Desc: true}, p)
}

func (s *Diag) FindHealth(ctx context.Context, q DiagQuery, p domain.PageRequest) (domain.Page[domain.DeviceHealth], error) {
	return paginate(ctx, s.Health, domain.Query{Where: q.where("ReportedAt"), OrderBy: "ReportedAt", Desc: true}, p)
}
