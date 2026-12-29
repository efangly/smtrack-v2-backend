package services

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type Notifications struct {
	Rows      ports.Store[domain.Notification]
	Devices   ports.Store[domain.Device]
	Assign    *Assignments
	Probes    *Probes
	Cache     ports.Cache
	Publisher ports.Publisher
	Pusher    ports.Pusher
	Streams   ports.Broadcaster
	// PushEnabled false records and streams only, while the old system pushes.
	PushEnabled bool
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Create records a notification and fans it out. The channels are independent:
// one failing neither blocks the others nor fails the request.
func (s *Notifications) Create(ctx context.Context, in domain.NotificationInput) (domain.Notification, error) {
	var none domain.Notification
	deviceID, err := s.Assign.ResolveDeviceID(ctx, in.Serial)
	if err != nil {
		return none, err
	}
	channel := strings.TrimSpace(in.Probe)
	var probeID *string
	if deviceID != nil && channel != "" {
		id, err := s.Probes.Resolve(ctx, *deviceID, channel)
		if err != nil {
			return none, err
		}
		probeID = &id
	}

	category, severity := domain.Classify(in.Message)
	n := domain.Notification{
		Serial: in.Serial, DeviceId: deviceID, ProbeId: probeID, Probe: optional(channel),
		Message: in.Message, Detail: in.Detail, Category: category, Severity: severity,
		SourceId: optional(in.SourceID),
	}
	if in.CreateAt != nil {
		n.CreateAt = *in.CreateAt
	}
	if err := s.Rows.Create(ctx, &n); err != nil {
		if in.SourceID == "" || in.CreateAt == nil || !isKind(err, domain.KindConflict) {
			return none, err
		}
		// A replay: no second fan-out.
		return s.Rows.One(ctx, domain.Query{Where: []domain.Cond{
			domain.Is("SourceId", in.SourceID), domain.Is("CreateAt", *in.CreateAt),
		}})
	}
	s.Cache.DelPattern(ctx, "notification:serial:"+in.Serial+":*")

	switch {
	case !s.PushEnabled:
	case deviceID == nil:
		slog.WarnContext(ctx, "no MQTT notification: the box is not installed", "serial", in.Serial)
	default:
		if err := s.Publisher.PublishNotification(ctx, *deviceID, n); err != nil {
			slog.ErrorContext(ctx, "MQTT publish notification failed", "error", err.Error())
		}
	}

	n.DeliveredSse = s.stream(ctx, n)
	n.DeliveredFcm = s.PushEnabled && s.push(ctx, n)

	updated, err := s.Rows.Update(ctx, domain.Patch{"DeliveredSse": n.DeliveredSse, "DeliveredFcm": n.DeliveredFcm}, byID(n.Id))
	if err != nil {
		// Already sent: failing now would make a consumer send it all again.
		slog.ErrorContext(ctx, "update delivered flags failed", "error", err.Error())
		return n, nil
	}
	return updated, nil
}

func (s *Notifications) device(ctx context.Context, serial string) (*domain.Device, error) {
	d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{domain.Is("Serial", serial)}})
	switch {
	case isKind(err, domain.KindNotFound):
		return nil, nil
	case err != nil:
		return nil, err
	}
	return &d, nil
}

func (s *Notifications) stream(ctx context.Context, n domain.Notification) bool {
	err := func() error {
		location, err := s.Assign.ResolveLocation(ctx, n.Serial)
		if err != nil {
			return err
		}
		unread, err := s.unreadAt(ctx, location)
		if err != nil {
			return err
		}
		d, err := s.device(ctx, n.Serial)
		if err != nil {
			return err
		}
		live := domain.NotificationLive{Notification: n, UnreadCount: unread}
		if d != nil {
			live.DeviceName = d.Name
		}
		s.Streams.Broadcast("notification", live, location)
		return nil
	}()
	if err != nil {
		slog.ErrorContext(ctx, "SSE broadcast failed", "error", err.Error())
	}
	return err == nil
}

func (s *Notifications) push(ctx context.Context, n domain.Notification) bool {
	err := func() error {
		location, err := s.Assign.ResolveLocation(ctx, n.Serial)
		if err != nil {
			return err
		}
		d, err := s.device(ctx, n.Serial)
		if err != nil {
			return err
		}
		m := domain.PushMessage{
			Serial: n.Serial, TenantID: location.TenantID, DepartmentID: location.DepartmentID,
			Title: n.Message, Body: n.Detail,
			Data: map[string]string{"serial": n.Serial, "notificationId": n.Id},
		}
		if d != nil {
			m.DeviceName = d.StaticName
			if d.Name != nil && *d.Name != "" {
				m.DeviceName = *d.Name
			}
		}
		for key, v := range map[string]*string{"probe": n.Probe, "probeId": n.ProbeId} {
			if v != nil && *v != "" {
				m.Data[key] = *v
			}
		}
		return s.Pusher.Push(ctx, m)
	}()
	if err != nil {
		slog.ErrorContext(ctx, "FCM publish via RabbitMQ failed", "error", err.Error())
	}
	return err == nil
}

// visible is what a user's scope lets them see, and its part of cache keys.
func visible(scope domain.Scope) ([]domain.Cond, string) {
	if scope.Global {
		return nil, "notification"
	}
	return []domain.Cond{domain.OnDevices(scope)}, "notification:" + scope.Key()
}

func (s *Notifications) BySerial(ctx context.Context, serial string, scope domain.Scope) ([]domain.Notification, error) {
	key := "notification:serial:" + serial + ":" + scope.Key()
	var found []domain.Notification
	if s.Cache.Get(ctx, key, &found) {
		return found, nil
	}
	where, _ := visible(scope)
	found, err := s.Rows.Find(ctx, domain.Query{
		Where: append(where, domain.Is("Serial", serial)), OrderBy: "CreateAt", Desc: true, Limit: 100,
	})
	if err != nil {
		return nil, err
	}
	found = list(found)
	s.Cache.Set(ctx, key, found, 20)
	return found, nil
}

type NotificationFilter struct{ Filter, Category, Severity string }

var messageFilters = map[string]string{
	"door": "DOOR", "temp": "TEMP", "internet": "INTERNET", "plug": "AC", "sdcard": "SD", "report": "REPORT",
}

func (s *Notifications) List(ctx context.Context, f NotificationFilter, p domain.PageRequest, scope domain.Scope) (domain.Page[domain.NotificationItem], error) {
	var none domain.Page[domain.NotificationItem]
	where, key := visible(scope)
	cacheKey := fmt.Sprintf("%s:%d:%d", key, p.Page, p.Limit)
	cacheable := false
	switch {
	case f.Category != "" || f.Severity != "":
		if f.Category != "" {
			where = append(where, domain.Is("Category", strings.ToUpper(f.Category)))
		}
		if f.Severity != "" {
			where = append(where, domain.Is("Severity", strings.ToLower(f.Severity)))
		}
	case f.Filter != "":
		term, ok := messageFilters[f.Filter]
		if !ok {
			term = f.Filter
		}
		where = append(where, domain.Includes("Message", term))
	default:
		cacheable = true
	}

	var cached struct {
		Data  []domain.NotificationItem
		Total int
	}
	if !cacheable || !s.Cache.Get(ctx, cacheKey, &cached) {
		page, err := paginate(ctx, s.Rows, domain.Query{Where: where, OrderBy: "CreateAt", Desc: true}, p)
		if err != nil {
			return none, err
		}
		items, err := s.withNames(ctx, page.Data)
		if err != nil {
			return none, err
		}
		cached.Data, cached.Total = items, page.Total
		if cacheable {
			s.Cache.Set(ctx, cacheKey, cached, 15)
		}
	}
	return domain.NewPage(cached.Data, cached.Total, p), nil
}

func (s *Notifications) withNames(ctx context.Context, rows []domain.Notification) ([]domain.NotificationItem, error) {
	var ids []string
	for _, n := range rows {
		if n.DeviceId != nil {
			ids = append(ids, *n.DeviceId)
		}
	}
	names := map[string]*string{}
	if len(ids) > 0 {
		devices, err := s.Devices.Find(ctx, domain.Query{Where: []domain.Cond{domain.OneOf("Id", ids)}})
		if err != nil {
			return nil, err
		}
		for _, d := range devices {
			names[d.Id] = d.Name
		}
	}
	items := make([]domain.NotificationItem, len(rows))
	for i, n := range rows {
		items[i] = domain.NotificationItem{Notification: n, DeviceName: names[deref(n.DeviceId)]}
	}
	return items, nil
}

// DashboardCount groups the last day's notifications.
func (s *Notifications) DashboardCount(ctx context.Context, scope domain.Scope) (domain.DashboardCount, error) {
	var counts domain.DashboardCount
	where, key := visible(scope)
	if s.Cache.Get(ctx, "count-"+key, &counts) {
		return counts, nil
	}
	found, err := s.Rows.Find(ctx, domain.Query{Where: append(where, domain.AtLeast("CreateAt", time.Now().UTC().Add(-24*time.Hour)))})
	if err != nil {
		return counts, err
	}
	for _, n := range found {
		switch category, _ := domain.Classify(n.Message); category {
		case "SDCARD":
			counts.Sdcard++
		case "PLUG":
			counts.Plug++
		case "INTERNET":
			counts.Internet++
		case "TEMP":
			counts.Temp++
		case "DOOR":
			counts.Door++
		}
	}
	s.Cache.Set(ctx, "count-"+key, counts, 30)
	return counts, nil
}

func unread(where []domain.Cond) []domain.Cond { return append(where, domain.Is("IsRead", false)) }

func (s *Notifications) UnreadCount(ctx context.Context, scope domain.Scope) (int, error) {
	where, _ := visible(scope)
	return s.Rows.Count(ctx, unread(where)...)
}

// unreadAt counts for one department, or everything for a box in stock.
func (s *Notifications) unreadAt(ctx context.Context, l domain.Location) (int, error) {
	var where []domain.Cond
	if l != (domain.Location{}) {
		scope := domain.Scope{TenantID: l.TenantID, AllDepartments: l.DepartmentID == ""}
		if l.DepartmentID != "" {
			scope.Departments = []string{l.DepartmentID}
		}
		where = append(where, domain.OnDevices(scope))
	}
	return s.Rows.Count(ctx, unread(where)...)
}

func readNow() domain.Patch { return domain.Patch{"IsRead": true, "ReadAt": time.Now().UTC()} }

func (s *Notifications) MarkRead(ctx context.Context, id string, scope domain.Scope) (domain.Notification, error) {
	var none domain.Notification
	missing := "Notification " + id + " not found"
	existing, err := s.Rows.One(ctx, domain.Query{Where: []domain.Cond{byID(id)}})
	if err != nil {
		return none, named(err, missing)
	}
	var location domain.Location
	if existing.DeviceId != nil {
		d, err := s.Devices.One(ctx, domain.Query{Where: []domain.Cond{byID(*existing.DeviceId)}})
		if err != nil {
			return none, err
		}
		location = d.Place()
	}
	if !scope.CanAccess(location) {
		return none, domain.NotFound(missing)
	}
	n, err := s.Rows.Update(ctx, readNow(), byID(id))
	if err != nil {
		return none, err
	}
	if count, err := s.unreadAt(ctx, location); err != nil {
		slog.WarnContext(ctx, "broadcast notification.read failed", "error", err.Error())
	} else {
		s.Streams.Broadcast("notification", map[string]any{"action": "read", "notificationId": id, "unreadCount": count}, location)
	}
	return n, nil
}

func (s *Notifications) MarkAllRead(ctx context.Context, scope domain.Scope) (int, error) {
	where, _ := visible(scope)
	changed, err := s.Rows.UpdateAll(ctx, readNow(), unread(where)...)
	if err != nil {
		return 0, err
	}
	err = func() error {
		count, err := s.UnreadCount(ctx, scope)
		if err != nil {
			return err
		}
		locations, err := s.locationsIn(ctx, scope)
		if err != nil {
			return err
		}
		for _, l := range locations {
			s.Streams.Broadcast("notification", map[string]any{"action": "read-all", "unreadCount": count}, l)
		}
		return nil
	}()
	if err != nil {
		slog.WarnContext(ctx, "broadcast notification.read-all failed", "error", err.Error())
	}
	return changed, nil
}

// locationsIn lists the places a read-all has to reach.
func (s *Notifications) locationsIn(ctx context.Context, scope domain.Scope) ([]domain.Location, error) {
	if scope.Global {
		return []domain.Location{{}}, nil
	}
	departments := scope.Departments
	if scope.AllDepartments {
		devices, err := s.Devices.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("TenantId", scope.TenantID)}})
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		departments = nil
		for _, d := range devices {
			if !seen[d.DepartmentId] {
				seen[d.DepartmentId] = true
				departments = append(departments, d.DepartmentId)
			}
		}
	}
	out := make([]domain.Location, len(departments))
	for i, d := range departments {
		out[i] = domain.Location{TenantID: scope.TenantID, DepartmentID: d}
	}
	return out, nil
}

func (s *Notifications) Update(ctx context.Context, id string, in domain.Patch) (domain.Notification, error) {
	return s.Rows.Update(ctx, in, byID(id))
}

func (s *Notifications) Delete(ctx context.Context, id string) (domain.Notification, error) {
	return s.Rows.Delete(ctx, byID(id))
}
