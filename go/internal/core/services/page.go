package services

import (
	"context"

	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/ports"
)

// paginate reads one page of q and how many rows match in all.
func paginate[E any](ctx context.Context, store ports.Store[E], q domain.Query, p domain.PageRequest) (domain.Page[E], error) {
	q.Offset, q.Limit = p.Offset(), p.Limit
	data, err := store.Find(ctx, q)
	if err != nil {
		return domain.Page[E]{}, err
	}
	total, err := store.Count(ctx, q.Where...)
	if err != nil {
		return domain.Page[E]{}, err
	}
	return domain.NewPage(data, total, p), nil
}
