// Package cache is the Redis adapter.
package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/efangly/smtrack-backend/internal/core/ports"
)

type Redis struct{ client *redis.Client }

var _ ports.Cache = (*Redis)(nil)

// New does not wait for the server: the cache is optional at any moment.
func New(url string) (*Redis, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("REDIS_URL is not valid") // the URL may hold a password
	}
	opts.MaxRetries = 2
	return &Redis{client: redis.NewClient(opts)}, nil
}

func (r *Redis) Close() error { return r.client.Close() }

func warn(ctx context.Context, op, key string, err error) {
	slog.WarnContext(ctx, "redis failed", "op", op, "key", key, "error", err.Error())
}

func (r *Redis) Get(ctx context.Context, key string, into any) bool {
	raw, err := r.client.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return false
	}
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil {
		warn(ctx, "get", key, err)
		return false
	}
	return true
}

func (r *Redis) Set(ctx context.Context, key string, value any, ttlSeconds int) {
	raw, err := json.Marshal(value)
	if err == nil {
		err = r.client.Set(ctx, key, raw, time.Duration(ttlSeconds)*time.Second).Err()
	}
	if err != nil {
		warn(ctx, "set", key, err)
	}
}

func (r *Redis) Del(ctx context.Context, keys ...string) {
	if err := r.client.Del(ctx, keys...).Err(); err != nil {
		warn(ctx, "del", keys[0], err)
	}
}

// DelPattern scans: KEYS would block Redis.
func (r *Redis) DelPattern(ctx context.Context, pattern string) {
	it := r.client.Scan(ctx, 0, pattern, 100).Iterator()
	var keys []string
	for it.Next(ctx) {
		keys = append(keys, it.Val())
	}
	if err := it.Err(); err != nil {
		warn(ctx, "scan", pattern, err)
		return
	}
	if len(keys) > 0 {
		r.Del(ctx, keys...)
	}
}
