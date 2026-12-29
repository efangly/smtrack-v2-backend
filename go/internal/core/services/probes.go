package services

import (
	"context"
	"strconv"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

const probeIDTTL = 300

func probeKey(deviceID, channel string) string { return "probe:" + deviceID + ":" + channel }

func ptr[T any](v T) *T { return &v }

// newProbe holds the defaults of a probe.
func newProbe(deviceID string) domain.Probe {
	return domain.Probe{
		DeviceId: deviceID, Name: ptr("P1"), Type: ptr("SHT-31"), Channel: "1", StampTime: ptr("5"),
		DoorQty: 1, DoorSound: true, NotiToNormal: true, NotiMobile: true, NotiRepeat: 1,
		FirstDay: "OFF", SecondDay: "OFF", ThirdDay: "OFF",
		FirstTime: ptr("0000"), SecondTime: ptr("0000"), ThirdTime: ptr("0000"),
	}
}

func probeEvent(action string, p domain.Probe, actor *domain.Principal) domain.Event {
	return domain.Event{Kind: domain.ProbeChanged, Action: action, EntityID: p.Id, DeviceID: p.DeviceId, Entity: p, Actor: actor}
}

type Probes struct {
	Probes ports.Store[domain.Probe]
	Logs   ports.Store[domain.LogDay]
	Cache  ports.Cache
	Bus    *Bus
}

// Create picks the next channel when none is given: every device already has 1.
func (s *Probes) Create(ctx context.Context, deviceID string, in domain.Patch, actor *domain.Principal) (domain.Probe, error) {
	probe := newProbe(deviceID)
	if err := domain.Apply(&probe, in); err != nil {
		return probe, err
	}
	if in["Channel"] == nil {
		existing, err := s.Probes.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("DeviceId", deviceID)}})
		if err != nil {
			return probe, err
		}
		highest := 0
		for _, p := range existing {
			if n, err := strconv.Atoi(p.Channel); err == nil && n > highest {
				highest = n
			}
		}
		probe.Channel = strconv.Itoa(highest + 1)
	}
	if err := s.Probes.Create(ctx, &probe); err != nil {
		return probe, err
	}
	s.Bus.Publish(ctx, probeEvent("created", probe, actor))
	return probe, nil
}

func (s *Probes) List(ctx context.Context, deviceID string, p domain.PageRequest) (domain.Page[domain.Probe], error) {
	return paginate(ctx, s.Probes, domain.Query{Where: []domain.Cond{domain.Is("DeviceId", deviceID)}}, p)
}

func (s *Probes) LatestTelemetry(ctx context.Context, deviceID string) ([]domain.ProbeTelemetry, error) {
	probes, err := s.Probes.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("DeviceId", deviceID)}, OrderBy: "Channel"})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProbeTelemetry, 0, len(probes))
	for _, p := range probes {
		t := domain.ProbeTelemetry{Id: p.Id, Channel: p.Channel, Name: p.Name, Type: p.Type, DoorQty: p.DoorQty}
		// One indexed lookup per probe, not a scan of the whole history.
		log, err := s.Logs.One(ctx, domain.Query{
			Where:   []domain.Cond{domain.Is("DeviceId", deviceID), domain.Is("ProbeId", p.Id)},
			OrderBy: "SendTime", Desc: true,
		})
		switch {
		case err == nil:
			t.Temp, t.TempDisplay, t.Humidity, t.HumidityDisplay = &log.Temp, &log.TempDisplay, &log.Humidity, &log.HumidityDisplay
			t.Door1, t.Door2, t.Door3, t.Plug = &log.Door1, &log.Door2, &log.Door3, &log.Plug
			t.Battery, t.SendTime = &log.Battery, &log.SendTime
		case !isKind(err, domain.KindNotFound):
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Probes) Get(ctx context.Context, id string) (domain.Probe, error) {
	p, err := s.Probes.One(ctx, domain.Query{Where: []domain.Cond{byID(id)}})
	return p, named(err, "Probe "+id+" not found")
}

func (s *Probes) Update(ctx context.Context, id string, in domain.Patch, actor *domain.Principal) (domain.Probe, error) {
	p, err := s.Probes.Update(ctx, in, byID(id))
	if err == nil {
		s.Bus.Publish(ctx, probeEvent("updated", p, actor))
	}
	return p, err
}

func (s *Probes) Delete(ctx context.Context, id string, actor *domain.Principal) (domain.Probe, error) {
	p, err := s.Probes.Delete(ctx, byID(id))
	if err == nil {
		s.Bus.Publish(ctx, probeEvent("deleted", p, actor))
	}
	return p, err
}

// Resolve gives the probe on a channel, creating it for a box that reports one
// nobody configured.
func (s *Probes) Resolve(ctx context.Context, deviceID, channel string) (string, error) {
	var id string
	key := probeKey(deviceID, channel)
	if s.Cache.Get(ctx, key, &id) && id != "" {
		return id, nil
	}
	q := domain.Query{Where: []domain.Cond{domain.Is("DeviceId", deviceID), domain.Is("Channel", channel)}}
	probe, err := s.Probes.One(ctx, q)
	if isKind(err, domain.KindNotFound) {
		probe = newProbe(deviceID)
		probe.Channel, probe.Name = channel, ptr("P"+channel)
		err = s.Probes.Create(ctx, &probe)
		switch {
		case err == nil:
			s.Bus.Publish(ctx, probeEvent("created", probe, nil))
		case isKind(err, domain.KindConflict):
			// Another ingest path created it first.
			probe, err = s.Probes.One(ctx, q)
		}
	}
	if err != nil {
		return "", err
	}
	s.Cache.Set(ctx, key, probe.Id, probeIDTTL)
	return probe.Id, nil
}

// InvalidateOnChange drops what was derived from a probe that changed.
func (s *Probes) InvalidateOnChange(ctx context.Context, e domain.Event) error {
	for _, prefix := range []string{"probe:", "graph:", "logday:"} {
		s.Cache.DelPattern(ctx, prefix+e.DeviceID+":*")
	}
	return nil
}
