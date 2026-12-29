// Package rabbitmq takes in events from the other services.
package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
)

// Handler processes one message's data.
type Handler func(ctx context.Context, data json.RawMessage) error

const reconnectDelay = 5 * time.Second

var retryDelays = []time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second}

type Consumer struct {
	url      string
	prefetch int
	// queues maps a queue to its handlers by message pattern.
	queues map[string]map[string]Handler

	stop context.CancelFunc
	done sync.WaitGroup
}

func NewConsumer(url string, prefetch int, queues map[string]map[string]Handler) *Consumer {
	return &Consumer{url: url, prefetch: prefetch, queues: queues}
}

// Start consumes in the background, reconnecting for as long as it runs.
func (c *Consumer) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	c.stop = cancel
	for queue, handlers := range c.queues {
		c.done.Add(1)
		go func() {
			defer c.done.Done()
			for ctx.Err() == nil {
				if err := c.consume(ctx, queue, handlers); err != nil && ctx.Err() == nil {
					slog.Error("RabbitMQ consumer stopped", "queue", queue, "error", err.Error())
				}
				select {
				case <-ctx.Done():
				case <-time.After(reconnectDelay):
				}
			}
		}()
	}
}

// Close waits for the messages in hand.
func (c *Consumer) Close() {
	if c.stop != nil {
		c.stop()
		c.done.Wait()
	}
}

func (c *Consumer) consume(ctx context.Context, queue string, handlers map[string]Handler) error {
	conn, err := amqp.Dial(c.url)
	if err != nil {
		return err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.Qos(c.prefetch, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	slog.Info("RabbitMQ consuming", "queue", queue)

	// The prefetch bounds how many of these run. The connection stays open
	// until they have acknowledged.
	var inFlight sync.WaitGroup
	defer inFlight.Wait()
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, open := <-deliveries:
			if !open {
				return errors.New("delivery channel closed")
			}
			inFlight.Add(1)
			go func() {
				defer inFlight.Done()
				dispatch(context.Background(), queue, handlers, d, retryDelays)
			}()
		}
	}
}

// dispatch acknowledges what succeeded and drops what cannot: requeueing a
// bad message would loop forever.
func dispatch(ctx context.Context, queue string, handlers map[string]Handler, d amqp.Delivery, delays []time.Duration) {
	var m struct {
		Pattern string          `json:"pattern"`
		Data    json.RawMessage `json:"data"`
	}
	err := json.Unmarshal(d.Body, &m)
	handler := handlers[m.Pattern]
	if err != nil || handler == nil {
		slog.Warn("RabbitMQ message not understood", "queue", queue, "pattern", m.Pattern)
		settle(d.Nack(false, false))
		return
	}
	for attempt := 0; ; attempt++ {
		err = run(ctx, handler, m.Data)
		if err == nil || !IsTransient(err) || attempt >= len(delays) {
			break
		}
		slog.Warn("transient error, retrying", "event", m.Pattern, "attempt", attempt+1)
		time.Sleep(delays[attempt])
	}
	metrics.RMQ(queue, err)
	if err != nil {
		slog.Error("Failed to process "+m.Pattern, "error", err.Error(), "payload", Redact(m.Data))
		settle(d.Nack(false, false))
		return
	}
	settle(d.Ack(false))
}

func settle(err error) {
	if err != nil {
		slog.Warn("RabbitMQ acknowledge failed", "error", err.Error())
	}
}

func run(ctx context.Context, h Handler, data json.RawMessage) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("RabbitMQ handler panic", "panic", r)
			err = errors.New("handler panicked")
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return h(ctx, data)
}

var transientStates = map[string]bool{"08006": true, "57P01": true, "40001": true, "40P01": true}

// IsTransient tells a failure worth retrying from a message that is wrong.
func IsTransient(err error) bool {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return transientStates[pg.Code]
	}
	var connect *pgconn.ConnectError
	var network net.Error
	return errors.As(err, &connect) || errors.As(err, &network) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		strings.Contains(strings.ToLower(err.Error()), "connection terminated")
}

var secretKey = regexp.MustCompile(`(?i)pass|pwd|token|secret`)

// Redact hides credentials before a payload is logged.
func Redact(data json.RawMessage) string {
	var v any
	if json.Unmarshal(data, &v) != nil {
		return "[unreadable]"
	}
	out, err := json.Marshal(redact(v))
	if err != nil {
		return "[unreadable]"
	}
	return string(out)
}

func redact(v any) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = redact(x[i])
		}
	case map[string]any:
		for k, item := range x {
			if secretKey.MatchString(k) && item != nil {
				x[k] = "[redacted]"
				continue
			}
			x[k] = redact(item)
		}
	}
	return v
}
