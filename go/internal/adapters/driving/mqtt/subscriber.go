// Package mqtt takes in what boxes publish.
package mqtt

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/efangly/smtrack-backend/config"
	"github.com/efangly/smtrack-backend/internal/adapters/driving/input"
	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/core/domain"
	"github.com/efangly/smtrack-backend/internal/core/services"
)

const (
	// workers bounds the messages being handled at once.
	workers = 32
	// backlog holds a burst, so that the broker is not left holding it. Only past
	// this is the broker made to wait.
	backlog = 20000
	// qos 0 as NestJS subscribed. At 1 the broker caps what is waiting for the
	// subscriber (Mosquitto: 20 in flight, 1000 queued) and drops the rest of a
	// burst without telling anyone.
	qos = 0
)

type handler func(ctx context.Context, serial string, payload map[string]any) error

type Subscriber struct {
	client paho.Client
	*pool
}

// pool runs jobs on a fixed number of workers, queueing the rest in memory.
type pool struct {
	jobs chan func()
	stop chan struct{}
	busy sync.WaitGroup
}

func newPool(workers, backlog int) *pool {
	p := &pool{jobs: make(chan func(), backlog), stop: make(chan struct{})}
	for range workers {
		p.busy.Add(1)
		go p.work()
	}
	return p
}

func (p *pool) work() {
	defer p.busy.Done()
	for {
		select {
		case job := <-p.jobs:
			job()
		case <-p.stop:
			// What was acknowledged is still handled.
			for {
				select {
				case job := <-p.jobs:
					job()
				default:
					return
				}
			}
		}
	}
}

// add blocks while the backlog is full, and gives up once the pool is closing.
func (p *pool) add(job func()) {
	select {
	case p.jobs <- job:
	case <-p.stop:
	}
}

func (p *pool) drain() {
	close(p.stop)
	p.busy.Wait()
}

// Filter shares a subscription between replicas, so each message is taken once.
func Filter(topic, group, suffix string) string {
	if group == "none" {
		return topic
	}
	return "$share/" + group + suffix + "/" + topic
}

// Options are the connection settings, shared with the publisher.
func Options(cfg config.MQTT, clientID string) *paho.ClientOptions {
	return paho.NewClientOptions().
		AddBroker(cfg.BrokerURL).
		SetClientID(clientID).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetKeepAlive(60 * time.Second).
		SetConnectTimeout(30 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		SetMaxReconnectInterval(5 * time.Second)
}

func Start(cfg config.MQTT, telemetry *services.Telemetry, diag *services.Diag) *Subscriber {
	s := &Subscriber{pool: newPool(workers, backlog)}
	routes := map[string]handler{
		Filter("devices/+/log", cfg.SharedGroup, ""): func(ctx context.Context, serial string, payload map[string]any) error {
			in, err := input.CreateTelemetry.Parse(payload)
			if err != nil {
				return err
			}
			// The payload's serial wins; the topic's fills it in.
			if own, _ := in["Serial"].(string); strings.TrimSpace(own) == "" {
				in["Serial"] = serial
			}
			started := time.Now()
			_, err = telemetry.Ingest(ctx, in)
			if err == nil {
				metrics.Ingest(started, serial)
			}
			return err
		},
		Filter("devices/+/event", cfg.SharedGroup, "-diag"):  record(input.DeviceEvent, diag.RecordEvent),
		Filter("devices/+/health", cfg.SharedGroup, "-diag"): record(input.DeviceHealth, diag.RecordHealth),
	}

	options := Options(cfg, cfg.ClientID).
		SetCleanSession(cfg.CleanSession).
		SetOnConnectHandler(func(c paho.Client) {
			for filter, h := range routes {
				token := c.Subscribe(filter, qos, s.receive(h))
				go func() {
					if token.Wait() && token.Error() != nil {
						slog.Error("MQTT subscribe failed", "filter", filter, "error", token.Error().Error())
						return
					}
					slog.Info("MQTT subscribed", "filter", filter)
				}()
			}
		}).
		SetConnectionLostHandler(func(_ paho.Client, err error) {
			slog.Warn("MQTT connection lost", "error", err.Error())
		})
	s.client = paho.NewClient(options)
	s.client.Connect()
	return s
}

func record(schema input.Schema, save func(context.Context, string, domain.Patch) (bool, error)) handler {
	return func(ctx context.Context, serial string, payload map[string]any) error {
		in, err := schema.Parse(payload)
		if err != nil {
			return err
		}
		_, err = save(ctx, serial, in)
		return err
	}
}

// receive queues a message for a worker. Nothing is redelivered on failure.
func (s *Subscriber) receive(h handler) paho.MessageHandler {
	return func(_ paho.Client, m paho.Message) {
		topic, body := m.Topic(), m.Payload()
		s.add(func() {
			err := handle(h, topic, body)
			metrics.MQTT(topic, err)
			if err != nil {
				slog.Error("MQTT handler error", "topic", topic, "error", err.Error())
				slog.Debug("offending payload", "topic", topic, "payload", string(body))
			}
		})
	}
}

func handle(h handler, topic string, body []byte) (err error) {
	// One bad message must not take the process down.
	defer func() {
		if r := recover(); r != nil {
			err = domain.NewError(domain.KindInternal, "handler panicked")
			slog.Error("MQTT handler panic", "topic", topic, "panic", r)
		}
	}()
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return err
	}
	parts := strings.Split(topic, "/")
	if len(parts) < 2 {
		return domain.Invalid("unexpected topic " + topic)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return h(ctx, parts[1], payload)
}

// Close stops taking messages and finishes those already taken.
func (s *Subscriber) Close() {
	s.client.Disconnect(250)
	s.drain()
}
