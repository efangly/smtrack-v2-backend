package services

import (
	"context"
	"log/slog"
	"time"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// Bus hands events to their subscribers in the publishing goroutine. A
// subscriber that fails is logged: the change is already committed.
type Bus struct {
	subscribers map[domain.EventKind][]func(context.Context, domain.Event) error
}

func NewBus() *Bus {
	return &Bus{subscribers: map[domain.EventKind][]func(context.Context, domain.Event) error{}}
}

// Subscribe is for wiring at start-up only.
func (b *Bus) Subscribe(fn func(context.Context, domain.Event) error, kinds ...domain.EventKind) {
	for _, k := range kinds {
		b.subscribers[k] = append(b.subscribers[k], fn)
	}
}

func (b *Bus) Publish(ctx context.Context, e domain.Event) {
	e.At = time.Now().UTC()
	ctx = context.WithoutCancel(ctx)
	for _, fn := range b.subscribers[e.Kind] {
		if err := fn(ctx, e); err != nil {
			slog.WarnContext(ctx, "event subscriber failed", "event", string(e.Kind), "action", e.Action, "error", err.Error())
		}
	}
}
