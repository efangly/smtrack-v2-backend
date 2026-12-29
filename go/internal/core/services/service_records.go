package services

import (
	"context"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// Repairs and warranties belong to a box, which has no tenant while in stock or
// away for repair, so only the provider manages them (ADR 0004).

type Repairs struct {
	Repairs ports.Store[domain.Repair]
	Bus     *Bus
}

func (s *Repairs) publish(ctx context.Context, action string, r domain.Repair, actor *domain.Principal) {
	s.Bus.Publish(ctx, domain.Event{Kind: domain.RepairChanged, Action: action, EntityID: r.Id, Entity: r, Actor: actor})
}

func (s *Repairs) Create(ctx context.Context, in domain.Patch, actor *domain.Principal) (domain.Repair, error) {
	var r domain.Repair
	if err := domain.Apply(&r, in); err != nil {
		return r, err
	}
	if err := s.Repairs.Create(ctx, &r); err != nil {
		return r, err
	}
	s.publish(ctx, "created", r, actor)
	return r, nil
}

func (s *Repairs) List(ctx context.Context, status string, p domain.PageRequest) (domain.Page[domain.Repair], error) {
	q := domain.Query{OrderBy: "CreateAt", Desc: true}
	if status != "" {
		q.Where = []domain.Cond{domain.Is("Status", status)}
	}
	return paginate(ctx, s.Repairs, q, p)
}

func (s *Repairs) BySerial(ctx context.Context, serial string) ([]domain.Repair, error) {
	found, err := s.Repairs.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("Serial", serial)}, OrderBy: "CreateAt", Desc: true})
	return list(found), err
}

func (s *Repairs) Get(ctx context.Context, id string) (domain.Repair, error) {
	r, err := s.Repairs.One(ctx, domain.Query{Where: []domain.Cond{byID(id)}})
	return r, named(err, "Repair "+id+" not found")
}

// Update never moves a record to another box.
func (s *Repairs) Update(ctx context.Context, id string, in domain.Patch, actor *domain.Principal) (domain.Repair, error) {
	delete(in, "Serial")
	r, err := s.Repairs.Update(ctx, in, byID(id))
	if err == nil {
		s.publish(ctx, "updated", r, actor)
	}
	return r, err
}

func (s *Repairs) Delete(ctx context.Context, id string, actor *domain.Principal) (domain.Repair, error) {
	r, err := s.Repairs.Delete(ctx, byID(id))
	if err != nil {
		return r, named(err, "Repair "+id+" not found")
	}
	s.publish(ctx, "deleted", r, actor)
	return r, nil
}

type Warranties struct {
	Warranties ports.Store[domain.Warranty]
	Bus        *Bus
}

func (s *Warranties) publish(ctx context.Context, action string, w domain.Warranty, actor *domain.Principal) {
	s.Bus.Publish(ctx, domain.Event{Kind: domain.WarrantyChanged, Action: action, EntityID: w.Id, Entity: w, Actor: actor})
}

func (s *Warranties) Create(ctx context.Context, in domain.Patch, actor *domain.Principal) (domain.Warranty, error) {
	w := domain.Warranty{Status: true, Expire: time.Now().UTC()}
	if err := domain.Apply(&w, in); err != nil {
		return w, err
	}
	if err := s.Warranties.Create(ctx, &w); err != nil {
		return w, err
	}
	s.publish(ctx, "created", w, actor)
	return w, nil
}

func (s *Warranties) List(ctx context.Context, search string, expiringSoon bool, p domain.PageRequest) (domain.Page[domain.Warranty], error) {
	q := domain.Query{OrderBy: "CreateAt", Desc: true}
	if search != "" {
		q.Where = append(q.Where, domain.Search(search, "DevName", "CustomerName", "Product", "Model"))
	}
	if expiringSoon {
		now := time.Now().UTC()
		q.Where = append(q.Where, domain.Is("Status", true),
			domain.AtLeast("Expire", now), domain.AtMost("Expire", now.Add(30*24*time.Hour)))
	}
	return paginate(ctx, s.Warranties, q, p)
}

func (s *Warranties) BySerial(ctx context.Context, serial string) ([]domain.Warranty, error) {
	found, err := s.Warranties.Find(ctx, domain.Query{Where: []domain.Cond{domain.Is("Serial", serial)}, OrderBy: "CreateAt", Desc: true})
	return list(found), err
}

func (s *Warranties) Get(ctx context.Context, id string) (domain.Warranty, error) {
	w, err := s.Warranties.One(ctx, domain.Query{Where: []domain.Cond{byID(id)}})
	return w, named(err, "Warranty "+id+" not found")
}

func (s *Warranties) Update(ctx context.Context, id string, in domain.Patch, actor *domain.Principal) (domain.Warranty, error) {
	delete(in, "Serial")
	w, err := s.Warranties.Update(ctx, in, byID(id))
	if err == nil {
		s.publish(ctx, "updated", w, actor)
	}
	return w, err
}
