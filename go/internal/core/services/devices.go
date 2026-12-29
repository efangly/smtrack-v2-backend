package services

import (
	"context"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

const (
	deviceListPrefix = "device:all"
	deviceTTL        = 300
)

func deviceKey(serial string) string { return "device:" + serial }

type Devices struct {
	Devices  ports.Store[domain.Device]
	Hardware ports.Store[domain.Hardware]
	Configs  ports.Store[domain.Config]
	Probes   ports.Store[domain.Probe]
	History  ports.Store[domain.DeviceAssignment]
	Assign   *Assignments
	Tx       ports.Tx
	Cache    ports.Cache
	Images   ports.Files
	Bus      *Bus
}

// DeviceInput splits a request into the columns of the two tables it writes.
type DeviceInput struct {
	// Device holds Device fields, Serial excluded.
	Device domain.Patch
	// Hardware holds Firmware and InstallDate.
	Hardware domain.Patch
	Serial   string
	Picture  *ports.Upload
}

func assertCanPlace(scope domain.Scope, l domain.Location) error {
	if !scope.CanAccess(l) {
		return domain.Forbidden("ไม่มีสิทธิ์จัดการอุปกรณ์ใน tenant/department นี้")
	}
	return nil
}

func text(p domain.Patch, field, fallback string) string {
	if v, ok := p[field].(string); ok {
		return v
	}
	return fallback
}

func (s *Devices) uploadPicture(ctx context.Context, file *ports.Upload) (string, error) {
	key := "devices/" + uuid.NewString() + path.Ext(file.Name)
	return key, s.Images.Put(ctx, key, file.Body, file.ContentType)
}

func (s *Devices) changed(ctx context.Context, action string, d domain.DeviceView, actor *domain.Principal) {
	s.Bus.Publish(ctx, domain.Event{Kind: domain.DeviceChanged, Action: action,
		EntityID: d.Id, DeviceID: d.Id, Entity: d, Actor: actor})
}

// Create adds a position with its default config and probe, and installs the box.
func (s *Devices) Create(ctx context.Context, in DeviceInput, scope domain.Scope, actor *domain.Principal) (domain.DeviceView, error) {
	var none domain.DeviceView
	location := domain.Location{TenantID: text(in.Device, "TenantId", ""), DepartmentID: text(in.Device, "DepartmentId", "")}
	if err := assertCanPlace(scope, location); err != nil {
		return none, err
	}
	var device domain.Device
	if err := domain.Apply(&device, in.Device); err != nil {
		return none, err
	}
	if in.Picture != nil {
		key, err := s.uploadPicture(ctx, in.Picture)
		if err != nil {
			return none, err
		}
		device.PositionPic = &key
	}

	config := newConfig("")
	probe := newProbe("")
	err := s.Tx.InTx(ctx, func(ctx context.Context) error {
		if err := s.Devices.Create(ctx, &device); err != nil {
			return err
		}
		config.DeviceId, probe.DeviceId = device.Id, device.Id
		if err := s.Configs.Create(ctx, &config); err != nil {
			return err
		}
		if err := s.Probes.Create(ctx, &probe); err != nil {
			return err
		}
		if err := s.Assign.upsertHardware(ctx, in.Serial, in.Hardware); err != nil {
			return err
		}
		reason := "created"
		if err := s.History.Create(ctx, &domain.DeviceAssignment{
			DeviceId: device.Id, Serial: in.Serial, StartedAt: time.Now().UTC(), Reason: &reason,
		}); err != nil {
			return err
		}
		var err error
		device, err = s.Devices.Update(ctx, domain.Patch{"Serial": in.Serial}, byID(device.Id))
		return err
	})
	if err != nil {
		if device.PositionPic != nil {
			s.Images.Delete(ctx, *device.PositionPic)
		}
		return none, err
	}
	views, err := s.Assign.view(ctx, device)
	if err != nil {
		return none, err
	}

	s.Assign.Invalidate(ctx, in.Serial)
	s.Cache.DelPattern(ctx, deviceListPrefix+":*")
	s.changed(ctx, "created", views[0], actor)
	s.Bus.Publish(ctx, configEvent("created", config, actor))
	s.Bus.Publish(ctx, probeEvent("created", probe, actor))
	return views[0], nil
}

type DeviceFilter struct {
	Departments []string
	Search      string
}

func (s *Devices) List(ctx context.Context, f DeviceFilter, p domain.PageRequest, scope domain.Scope) (domain.Page[domain.DeviceView], error) {
	departments := slices.Clone(f.Departments)
	slices.Sort(departments)
	key := fmt.Sprintf("%s:%s:%d:%d:%s:%s", deviceListPrefix, scope.Key(), p.Page, p.Limit, strings.Join(departments, ","), f.Search)

	var cached struct {
		Data  []domain.DeviceView
		Total int
	}
	if !s.Cache.Get(ctx, key, &cached) {
		var where []domain.Cond
		if !scope.Global {
			where = append(where, domain.Is("TenantId", scope.TenantID))
			if !scope.AllDepartments {
				where = append(where, domain.OneOf("DepartmentId", list(scope.Departments)))
			}
		}
		// A second condition, so the client's filter cannot widen the scope.
		if len(f.Departments) > 0 {
			where = append(where, domain.OneOf("DepartmentId", f.Departments))
		}
		if f.Search != "" {
			where = append(where, domain.Search(f.Search, "StaticName", "Serial", "Name"))
		}
		page, err := paginate(ctx, s.Devices, domain.Query{Where: where, OrderBy: "Seq"}, p)
		if err != nil {
			return domain.Page[domain.DeviceView]{}, err
		}
		views, err := s.Assign.view(ctx, page.Data...)
		if err != nil {
			return domain.Page[domain.DeviceView]{}, err
		}
		cached.Data, cached.Total = views, page.Total
		s.Cache.Set(ctx, key, cached, deviceTTL)
	}
	return domain.NewPage(cached.Data, cached.Total, p), nil
}

func (s *Devices) find(ctx context.Context, field, value string) (domain.DeviceView, error) {
	d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is(field, value)}})
	if err != nil {
		return domain.DeviceView{}, named(err, "Device "+value+" not found")
	}
	views, err := s.Assign.view(ctx, d)
	if err != nil {
		return domain.DeviceView{}, err
	}
	return views[0], nil
}

// BySerial is cached per position, so the scope is checked after reading.
func (s *Devices) BySerial(ctx context.Context, serial string, scope domain.Scope) (domain.DeviceView, error) {
	var d domain.DeviceView
	if !s.Cache.Get(ctx, deviceKey(serial), &d) {
		found, err := s.find(ctx, "Serial", serial)
		if err != nil {
			return domain.DeviceView{}, err
		}
		d = found
		s.Cache.Set(ctx, deviceKey(serial), d, deviceTTL)
	}
	if !scope.CanAccess(d.Place()) {
		return domain.DeviceView{}, domain.NotFound("Device " + serial + " not found")
	}
	return d, nil
}

func (s *Devices) ByStaticName(ctx context.Context, staticName string, scope domain.Scope) (domain.DeviceView, error) {
	d, err := s.find(ctx, "StaticName", staticName)
	if err != nil {
		return d, err
	}
	if !scope.CanAccess(d.Place()) {
		return domain.DeviceView{}, domain.NotFound("Device " + staticName + " not found")
	}
	return d, nil
}

// Update is addressed by the serial of the installed box.
func (s *Devices) Update(ctx context.Context, serial string, in DeviceInput, scope domain.Scope, actor *domain.Principal) (domain.DeviceView, error) {
	var none domain.DeviceView
	missing := "Device " + serial + " not found"
	before, err := s.find(ctx, "Serial", serial)
	if err != nil {
		return none, err
	}
	if !scope.CanAccess(before.Place()) {
		return none, domain.NotFound(missing)
	}
	// Moving out of one's own scope would lose the right to manage the device.
	target := before.Place()
	target.TenantID = text(in.Device, "TenantId", target.TenantID)
	target.DepartmentID = text(in.Device, "DepartmentId", target.DepartmentID)
	if err := assertCanPlace(scope, target); err != nil {
		return none, err
	}

	patch := domain.Patch{}
	for k, v := range in.Device {
		patch[k] = v
	}
	picture := ""
	if in.Picture != nil {
		if picture, err = s.uploadPicture(ctx, in.Picture); err != nil {
			return none, err
		}
		patch["PositionPic"] = picture
	}
	var device domain.Device
	err = s.Tx.InTx(ctx, func(ctx context.Context) error {
		if len(in.Hardware) > 0 {
			if _, err := s.Hardware.Update(ctx, in.Hardware, domain.Is("Serial", serial)); err != nil {
				return err
			}
		}
		var err error
		device, err = s.Devices.Update(ctx, patch, domain.Is("Serial", serial))
		return err
	})
	if err != nil {
		if picture != "" {
			s.Images.Delete(ctx, picture)
		}
		return none, err
	}
	views, err := s.Assign.view(ctx, device)
	if err != nil {
		return none, err
	}
	after := views[0]

	s.Cache.Del(ctx, deviceKey(serial))
	s.Cache.DelPattern(ctx, deviceListPrefix+":*")
	// The tenant or department may have changed, and SSE filters on them.
	s.Assign.Invalidate(ctx, serial)

	if old := before.PositionPic; old != nil && (after.PositionPic == nil || *old != *after.PositionPic) {
		s.Images.Delete(ctx, *old)
	}
	// Forms get resubmitted unchanged; that is no audit entry.
	if !sameDevice(before, after) {
		s.changed(ctx, "updated", after, actor)
	}
	return after, nil
}

// sameDevice ignores the id and timestamps of the device itself, not of its box.
func sameDevice(a, b domain.DeviceView) bool {
	for _, d := range []*domain.DeviceView{&a, &b} {
		d.Id, d.CreateAt, d.UpdateAt = "", time.Time{}, time.Time{}
	}
	return reflect.DeepEqual(a, b)
}

// SetOnline follows the box's connection, reported by the gateway.
func (s *Devices) SetOnline(ctx context.Context, serial string, online bool) error {
	where := domain.Is("Serial", serial)
	before, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{where}})
	if err != nil {
		return err
	}
	after, err := s.Devices.Update(ctx, domain.Patch{"Online": online}, where)
	if err != nil {
		return err
	}
	s.Cache.Del(ctx, deviceKey(serial))
	s.Cache.DelPattern(ctx, deviceListPrefix+":*")
	if before.Online == online {
		return nil
	}
	views, err := s.Assign.view(ctx, after)
	if err != nil {
		return err
	}
	action := "offline"
	if online {
		action = "online"
	}
	s.changed(ctx, action, views[0], nil)
	return nil
}
