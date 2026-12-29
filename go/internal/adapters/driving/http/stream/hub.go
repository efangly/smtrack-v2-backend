// Package stream feeds the server-sent event connections.
package stream

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// backlog is how far a client may fall behind before events are dropped.
const backlog = 256

type envelope struct {
	channel  string
	data     any
	location domain.Location

	mu     sync.Mutex
	unread map[string]func() (int, error)
}

// unreadFor counts once for every distinct scope listening.
func (e *envelope) unreadFor(scope domain.Scope, count func(context.Context, domain.Scope) (int, error)) (int, error) {
	key := scope.Key()
	e.mu.Lock()
	f, ok := e.unread[key]
	if !ok {
		f = sync.OnceValues(func() (int, error) { return count(context.Background(), scope) })
		e.unread[key] = f
	}
	e.mu.Unlock()
	return f()
}

// Event is one frame for one client.
type Event struct {
	Name string
	Data any
}

type Client struct {
	scope    domain.Scope
	channels []string
	queue    chan *envelope
	closed   func()
}

// Hub implements ports.Broadcaster.
type Hub struct {
	mu      sync.RWMutex
	clients map[*Client]bool
	done    chan struct{}
	once    sync.Once
	// Unread counts what one scope has not read, for the notification badge.
	Unread func(context.Context, domain.Scope) (int, error)
}

func NewHub() *Hub { return &Hub{clients: map[*Client]bool{}, done: make(chan struct{})} }

// Done is closed when the server is shutting down.
func (h *Hub) Done() <-chan struct{} { return h.done }

func (h *Hub) Close() { h.once.Do(func() { close(h.done) }) }

func (h *Hub) Subscribe(scope domain.Scope, channels []string, label string) *Client {
	c := &Client{scope: scope, channels: channels, queue: make(chan *envelope, backlog), closed: metrics.Stream(label)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = true
	return c
}

func (h *Hub) Unsubscribe(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[c] {
		delete(h.clients, c)
		c.closed()
	}
}

// Broadcast never blocks: a stalled client loses events, not the sender.
func (h *Hub) Broadcast(channel string, data any, location domain.Location) {
	e := &envelope{channel: channel, data: wire.Value(data), location: location, unread: map[string]func() (int, error){}}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if !slices.Contains(c.channels, channel) || !c.scope.CanAccess(location) {
			continue
		}
		select {
		case c.queue <- e:
		default:
			slog.Warn("SSE client too slow, event dropped", "channel", channel)
		}
	}
}

// Events is what is waiting for this client.
func (c *Client) Events() <-chan *envelope { return c.queue }

// Render gives a notification the unread count of this client's own scope.
func (h *Hub) Render(c *Client, e *envelope) Event {
	event := Event{Name: e.channel, Data: e.data}
	data, ok := e.data.(map[string]any)
	if !ok || e.channel != "notification" || h.Unread == nil || c.scope.Global {
		return event
	}
	if _, counted := data["unreadCount"]; !counted {
		return event
	}
	count, err := e.unreadFor(c.scope, h.Unread)
	if err != nil {
		slog.Warn("count unread for scope failed", "error", err.Error())
		return event
	}
	own := make(map[string]any, len(data))
	for k, v := range data {
		own[k] = v
	}
	own["unreadCount"] = count
	event.Data = own
	return event
}
