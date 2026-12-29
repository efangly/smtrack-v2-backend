package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Cache keys the legacy worker deletes: do not rename them.
func assignKey(serial string) string   { return "assign:" + serial }
func locationKey(serial string) string { return "location:" + serial }

// Assignments owns which box is in which position. It is the only writer of
// Device.Serial, which mirrors the open assignment.
type Assignments struct {
	Devices  ports.Store[domain.Device]
	Hardware ports.Store[domain.Hardware]
	History  ports.Store[domain.DeviceAssignment]
	Tx       ports.Tx
	Cache    ports.Cache
	Bus      *Bus
}

// AssertAccess answers 404 outside the scope, as if the position did not exist.
func (s *Assignments) AssertAccess(ctx context.Context, scope domain.Scope, deviceID string) error {
	if scope.Global {
		return nil
	}
	missing := "Device " + deviceID + " not found"
	d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{byID(deviceID)}})
	if err != nil {
		return named(err, missing)
	}
	if !scope.CanAccess(d.Place()) {
		return domain.NotFound(missing)
	}
	return nil
}

// view adds the installed box to each device.
func (s *Assignments) view(ctx context.Context, devices ...domain.Device) ([]domain.DeviceView, error) {
	var serials []string
	for _, d := range devices {
		if d.Serial != nil {
			serials = append(serials, *d.Serial)
		}
	}
	boxes := map[string]*domain.Hardware{}
	if len(serials) > 0 {
		found, err := s.Hardware.Find(ctx, domain.Query{Where: []domain.Cond{domain.OneOf("Serial", serials)}})
		if err != nil {
			return nil, err
		}
		for i := range found {
			boxes[found[i].Serial] = &found[i]
		}
	}
	views := make([]domain.DeviceView, len(devices))
	for i, d := range devices {
		views[i] = domain.DeviceView{Device: d, Hardware: boxes[d.SerialOrEmpty()]}
	}
	return views, nil
}

// upsertHardware creates the box if it was never seen, else applies update.
func (s *Assignments) upsertHardware(ctx context.Context, serial string, update domain.Patch) error {
	where := domain.Is("Serial", serial)
	n, err := s.Hardware.Count(ctx, where)
	if err != nil {
		return err
	}
	if n > 0 {
		_, err := s.Hardware.UpdateAll(ctx, update, where)
		return err
	}
	now := time.Now().UTC()
	box := domain.Hardware{Serial: serial, Firmware: "1.0.0", InstallDate: &now}
	if err := domain.Apply(&box, update); err != nil {
		return err
	}
	return s.Hardware.Create(ctx, &box)
}

func (s *Assignments) SwapByStaticName(ctx context.Context, staticName, serial string, reason *string, actor *domain.Principal) (domain.SwapResult, error) {
	d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("StaticName", staticName)}})
	if err != nil {
		return domain.SwapResult{}, named(err, "Device "+staticName+" not found")
	}
	return s.assign(ctx, d.Id, serial, reason, actor)
}

// assign installs a box: it closes the open assignments of both the position
// and the box, then opens a new one, all with the pointer update.
func (s *Assignments) assign(ctx context.Context, deviceID, serial string, reason *string, actor *domain.Principal) (domain.SwapResult, error) {
	var result domain.SwapResult
	var after domain.Device
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		device, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{byID(deviceID)}})
		if err != nil {
			return named(err, "Device "+deviceID+" not found")
		}
		result.PreviousSerial = device.Serial
		open := domain.Null("EndedAt")

		if device.SerialOrEmpty() == serial {
			after = device
			result.Assignment, err = s.History.One(ctx, domain.Query{Where: []domain.Cond{
				domain.Is("DeviceId", deviceID), domain.Is("Serial", serial), open,
			}})
			return err
		}
		if err := s.upsertHardware(ctx, serial, domain.Patch{}); err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		ended := domain.Patch{"EndedAt": now}
		if _, err := s.History.UpdateAll(ctx, ended, domain.Is("DeviceId", deviceID), open); err != nil {
			return err
		}
		if _, err := s.History.UpdateAll(ctx, ended, domain.Is("Serial", serial), open); err != nil {
			return err
		}
		// The box's old position must let go first: devices.serial is unique.
		if _, err := s.Devices.UpdateAll(ctx, domain.Patch{"Serial": nil},
			domain.Is("Serial", serial), domain.Not("Id", deviceID)); err != nil {
			return err
		}
		result.Assignment = domain.DeviceAssignment{DeviceId: deviceID, Serial: serial, StartedAt: now, Reason: reason}
		if err := s.History.Create(ctx, &result.Assignment); err != nil {
			return err
		}
		after, err = s.Devices.Update(ctx, domain.Patch{"Serial": serial}, byID(deviceID))
		return err
	})
	if err != nil {
		return domain.SwapResult{}, err
	}
	views, err := s.view(ctx, after)
	if err != nil {
		return domain.SwapResult{}, err
	}
	result.Device = views[0]

	previous := ""
	if result.PreviousSerial != nil {
		previous = *result.PreviousSerial
	}
	s.Invalidate(ctx, previous, serial)
	slog.InfoContext(ctx, "box assigned", "serial", serial, "device_id", deviceID, "replaced", previous)
	if previous != serial {
		// The swap changes what the device caches hold.
		s.Cache.Del(ctx, deviceKey(previous), deviceKey(serial))
		s.Cache.DelPattern(ctx, deviceListPrefix+":*")
		s.Bus.Publish(ctx, domain.Event{Kind: domain.DeviceChanged, Action: "swapped",
			EntityID: deviceID, DeviceID: deviceID, Entity: result.Device, Actor: actor,
			Swapped: true, PreviousSerial: result.PreviousSerial})
	}
	return result, nil
}

// Assignments of one position, newest first.
func (s *Assignments) Of(ctx context.Context, deviceID string) ([]domain.DeviceAssignment, error) {
	found, err := s.History.Find(ctx, domain.Query{
		Where: []domain.Cond{domain.Is("DeviceId", deviceID)}, OrderBy: "StartedAt", Desc: true,
	})
	return list(found), err
}

// Invalidate drops what ingest remembers about these boxes. Missing one makes
// it stamp the old position on new rows until the entry expires.
func (s *Assignments) Invalidate(ctx context.Context, serials ...string) {
	for _, serial := range serials {
		if serial != "" {
			s.Cache.Del(ctx, assignKey(serial), locationKey(serial))
		}
	}
}

// cachedLocation is the form the legacy worker reads from the same key.
type cachedLocation struct{ TenantId, DepartmentId *string }

// ResolveDeviceID returns the position a box is installed in, nil for a box in
// stock. Ingest asks for every row, so both answers are cached.
func (s *Assignments) ResolveDeviceID(ctx context.Context, serial string) (*string, error) {
	var id *string
	if s.Cache.Get(ctx, assignKey(serial), &id) {
		return id, nil
	}
	d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("Serial", serial)}})
	switch {
	case err == nil:
		id = &d.Id
	case !isKind(err, domain.KindNotFound):
		return nil, err
	}
	s.Cache.Set(ctx, assignKey(serial), id, deviceTTL)
	return id, nil
}

// ResolveLocation says whose a box's events are. A box in stock has no tenant.
func (s *Assignments) ResolveLocation(ctx context.Context, serial string) (domain.Location, error) {
	var c map[string]*string
	if !s.Cache.Get(ctx, locationKey(serial), &c) {
		var cached cachedLocation
		d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("Serial", serial)}})
		switch {
		case err == nil:
			cached = cachedLocation{d.TenantId, &d.DepartmentId}
		case !isKind(err, domain.KindNotFound):
			return domain.Location{}, err
		}
		c = map[string]*string{"tenantId": cached.TenantId, "departmentId": cached.DepartmentId}
		s.Cache.Set(ctx, locationKey(serial), c, deviceTTL)
	}
	var l domain.Location
	if v := c["tenantId"]; v != nil {
		l.TenantID = *v
	}
	if v := c["departmentId"]; v != nil {
		l.DepartmentID = *v
	}
	return l, nil
}

// ResolveOrNotFound takes the serial of the installed box or the position's
// name, which works while no box is installed.
func (s *Assignments) ResolveOrNotFound(ctx context.Context, serialOrName string, scope domain.Scope) (string, error) {
	missing := "Device " + serialOrName + " not found"
	var d domain.Device
	var err error
	for _, field := range []string{"Serial", "StaticName"} {
		d, err = s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is(field, serialOrName)}})
		if !isKind(err, domain.KindNotFound) {
			break
		}
	}
	if err != nil {
		return "", named(err, missing)
	}
	if !scope.CanAccess(d.Place()) {
		return "", domain.NotFound(missing)
	}
	return d.Id, nil
}
