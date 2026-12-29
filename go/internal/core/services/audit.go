package services

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Audit records what users changed: devices in device_audit, and every kind of
// change under the user who made it in user_audit.
type Audit struct {
	DeviceRows ports.Store[domain.DeviceAudit]
	UserRows   ports.Store[domain.UserAudit]
	// Snapshot encodes an entity as the API shows it.
	Snapshot func(any) (json.RawMessage, error)
}

func (s *Audit) RecordDevice(ctx context.Context, e domain.Event) error {
	d, ok := e.Entity.(domain.DeviceView)
	if e.Actor == nil || !ok {
		return nil
	}
	snapshot, err := s.Snapshot(d)
	if err != nil {
		return err
	}
	return s.DeviceRows.Create(ctx, &domain.DeviceAudit{
		DeviceId: d.Id, StaticName: d.StaticName, Action: e.Action,
		ActorId: &e.Actor.ID, ActorName: &e.Actor.Name, ActorRole: &e.Actor.Role, Snapshot: snapshot,
	})
}

func (s *Audit) RecordUser(ctx context.Context, e domain.Event) error {
	if e.Actor == nil {
		return nil
	}
	snapshot, err := s.Snapshot(e.Entity)
	if err != nil {
		return err
	}
	entityType, _, _ := strings.Cut(string(e.Kind), ".")
	return s.UserRows.Create(ctx, &domain.UserAudit{
		EntityType: entityType, EntityId: e.EntityID, Action: e.Action,
		ActorId: &e.Actor.ID, ActorName: &e.Actor.Name, ActorRole: &e.Actor.Role, Snapshot: snapshot,
	})
}

func (s *Audit) ByActor(ctx context.Context, actorID string, p domain.PageRequest) (domain.Page[domain.UserAudit], error) {
	return paginate(ctx, s.UserRows, domain.Query{
		Where: []domain.Cond{domain.Is("ActorId", actorID)}, OrderBy: "CreateAt", Desc: true,
	}, p)
}

func (s *Audit) ByDevice(ctx context.Context, deviceID string, p domain.PageRequest) (domain.Page[domain.DeviceAuditEntry], error) {
	var none domain.Page[domain.DeviceAuditEntry]
	where := []domain.Cond{domain.Is("DeviceId", deviceID)}
	// One extra row, to diff the last one of the page against.
	rows, err := s.DeviceRows.Find(ctx, domain.Query{
		Where: where, OrderBy: "CreateAt", Desc: true, Offset: p.Offset(), Limit: p.Limit + 1,
	})
	if err != nil {
		return none, err
	}
	total, err := s.DeviceRows.Count(ctx, where...)
	if err != nil {
		return none, err
	}
	var out []domain.DeviceAuditEntry
	for i, row := range rows[:min(len(rows), p.Limit)] {
		entry := domain.DeviceAuditEntry{
			Id: row.Id, DeviceId: row.DeviceId, StaticName: row.StaticName, Action: row.Action,
			ActorId: row.ActorId, ActorName: row.ActorName, ActorRole: row.ActorRole, CreateAt: row.CreateAt,
		}
		if row.Action != "created" && i+1 < len(rows) {
			if entry.Diff, err = diffSnapshots(rows[i+1].Snapshot, row.Snapshot); err != nil {
				return none, err
			}
		}
		out = append(out, entry)
	}
	return domain.NewPage(out, total, p), nil
}

// diffSnapshots lists the top-level fields that differ.
func diffSnapshots(before, after json.RawMessage) (map[string]any, error) {
	var a, b map[string]any
	if err := json.Unmarshal(before, &a); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(after, &b); err != nil {
		return nil, err
	}
	diff := map[string]any{}
	for _, side := range []map[string]any{a, b} {
		for key := range side {
			if key == "id" || key == "createAt" || key == "updateAt" {
				continue
			}
			from, hadFrom := a[key]
			to, hasTo := b[key]
			if hadFrom == hasTo && reflect.DeepEqual(from, to) {
				continue
			}
			change := map[string]any{}
			if hadFrom {
				change["from"] = from
			}
			if hasTo {
				change["to"] = to
			}
			diff[key] = change
		}
	}
	return diff, nil
}
