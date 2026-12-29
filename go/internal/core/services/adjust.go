package services

import (
	"context"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// Adjust is what a box in the field calls, without a login.
type Adjust struct {
	Devices *Devices
	Probes  *Probes
	Configs *Configs
}

func (s *Adjust) Snapshot(ctx context.Context, serial string) (domain.AdjustSnapshot, error) {
	var out domain.AdjustSnapshot
	d, err := s.Devices.BySerial(ctx, serial, domain.SystemScope)
	if err != nil {
		return out, err
	}
	out.Device = d
	c, err := s.Configs.Get(ctx, d.Id)
	switch {
	case err == nil:
		out.Config = &c
	case !isKind(err, domain.KindNotFound):
		return out, err
	}
	probes, err := s.Probes.Probes.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("DeviceId", d.Id)}, OrderBy: "Channel"})
	out.Probe = list(probes)
	return out, err
}

func (s *Adjust) UpdateProbe(ctx context.Context, serial, channel string, in domain.Patch) (domain.Probe, error) {
	d, err := s.Devices.BySerial(ctx, serial, domain.SystemScope)
	if err != nil {
		return domain.Probe{}, err
	}
	id, err := s.Probes.Resolve(ctx, d.Id, channel)
	if err != nil {
		return domain.Probe{}, err
	}
	return s.Probes.Update(ctx, id, in, nil)
}

func (s *Adjust) UpdateConfig(ctx context.Context, serial string, in domain.Patch) (domain.Config, error) {
	d, err := s.Devices.BySerial(ctx, serial, domain.SystemScope)
	if err != nil {
		return domain.Config{}, err
	}
	return s.Configs.Update(ctx, d.Id, in, nil)
}

func (s *Adjust) UpdateDevice(ctx context.Context, serial string, in domain.Patch) (domain.DeviceView, error) {
	return s.Devices.Update(ctx, serial, DeviceInput{Device: in}, domain.SystemScope, nil)
}
