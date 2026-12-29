package services

import (
	"context"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// newConfig holds the defaults of a config.
func newConfig(deviceID string) domain.Config {
	return domain.Config{DeviceId: deviceID, Dhcp: true, DhcpEth: ptr(true), Ssid: ptr("RDE3_2.4GHz"), HardReset: ptr("0200")}
}

func configEvent(action string, c domain.Config, actor *domain.Principal) domain.Event {
	return domain.Event{Kind: domain.ConfigChanged, Action: action, EntityID: c.Id, DeviceID: c.DeviceId, Entity: c, Actor: actor}
}

type Configs struct {
	Configs ports.Store[domain.Config]
	Bus     *Bus
}

func (s *Configs) Create(ctx context.Context, deviceID string, in domain.Patch, actor *domain.Principal) (domain.Config, error) {
	c := newConfig(deviceID)
	if err := domain.Apply(&c, in); err != nil {
		return c, err
	}
	if err := s.Configs.Create(ctx, &c); err != nil {
		return c, err
	}
	s.Bus.Publish(ctx, configEvent("created", c, actor))
	return c, nil
}

func (s *Configs) Get(ctx context.Context, deviceID string) (domain.Config, error) {
	c, err := s.Configs.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("DeviceId", deviceID)}})
	return c, named(err, "Config for device "+deviceID+" not found")
}

func (s *Configs) Update(ctx context.Context, deviceID string, in domain.Patch, actor *domain.Principal) (domain.Config, error) {
	c, err := s.Configs.Update(ctx, in, domain.Is("DeviceId", deviceID))
	if err == nil {
		s.Bus.Publish(ctx, configEvent("updated", c, actor))
	}
	return c, err
}

func (s *Configs) Delete(ctx context.Context, deviceID string, actor *domain.Principal) (domain.Config, error) {
	c, err := s.Configs.Delete(ctx, domain.Is("DeviceId", deviceID))
	if err == nil {
		s.Bus.Publish(ctx, configEvent("deleted", c, actor))
	}
	return c, err
}
