package ports

import (
	"context"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// Store is one table. Failures arrive as domain errors.
type Store[E any] interface {
	Find(ctx context.Context, q domain.Query) ([]E, error)
	Count(ctx context.Context, where ...domain.Cond) (int, error)
	// One returns a NotFound error when nothing matches.
	One(ctx context.Context, q domain.Query) (E, error)
	// Create fills in what the database assigns.
	Create(ctx context.Context, e *E) error
	// Update changes the matching rows and returns the first; NotFound if none.
	// An empty patch changes nothing.
	Update(ctx context.Context, patch domain.Patch, where ...domain.Cond) (E, error)
	// UpdateAll is Update for any number of rows, including none.
	UpdateAll(ctx context.Context, patch domain.Patch, where ...domain.Cond) (int, error)
	// Delete removes and returns the row; NotFound if none matches.
	Delete(ctx context.Context, where ...domain.Cond) (E, error)
}

// Tx runs fn in one transaction, which the stores pick up from the context.
type Tx interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// Cache is best effort: a failure reads as a miss and is only logged.
type Cache interface {
	Get(ctx context.Context, key string, into any) bool
	Set(ctx context.Context, key string, value any, ttlSeconds int)
	Del(ctx context.Context, keys ...string)
	DelPattern(ctx context.Context, pattern string)
}

// Files is one object storage bucket.
type Files interface {
	Put(ctx context.Context, key string, body []byte, contentType string) error
	// Delete only logs a failure: it cleans up after the fact.
	Delete(ctx context.Context, key string)
	Get(ctx context.Context, key string) ([]byte, error)
}

// Upload is a file a client sent.
type Upload struct {
	Name, ContentType string
	Body              []byte
}
