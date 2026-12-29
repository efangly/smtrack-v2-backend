package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// FCMPattern is what the FCM service listens for.
const FCMPattern = "fcm-push"

// Envelope is how NestJS microservices frame a message.
type Envelope struct {
	Pattern string `json:"pattern"`
	Data    any    `json:"data"`
}

type push struct {
	Serial       string            `json:"serial"`
	DeviceName   string            `json:"deviceName,omitempty"`
	TenantID     string            `json:"tenantId,omitempty"`
	DepartmentID string            `json:"departmentId,omitempty"`
	Notification pushText          `json:"notification"`
	Data         map[string]string `json:"data"`
}

type pushText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// RabbitMQ publishes to the FCM queue, reconnecting when next needed.
type RabbitMQ struct {
	url, queue string

	mu      sync.Mutex
	conn    *amqp.Connection
	channel *amqp.Channel
}

func NewRabbitMQ(url, queue string) *RabbitMQ { return &RabbitMQ{url: url, queue: queue} }

func (r *RabbitMQ) open() error {
	if r.channel != nil && !r.channel.IsClosed() {
		return nil
	}
	r.drop()
	conn, err := amqp.Dial(r.url)
	if err != nil {
		return err
	}
	r.conn = conn
	ch, err := conn.Channel()
	if err != nil {
		return err
	}
	if _, err := ch.QueueDeclare(r.queue, true, false, false, false, nil); err != nil {
		return err
	}
	if err := ch.Confirm(false); err != nil {
		return err
	}
	r.channel = ch
	return nil
}

func (r *RabbitMQ) drop() {
	if r.conn != nil {
		_ = r.conn.Close()
	}
	r.conn, r.channel = nil, nil
}

func (r *RabbitMQ) Push(ctx context.Context, m domain.PushMessage) (err error) {
	defer func() { metrics.Delivery("fcm", err) }()
	body, err := json.Marshal(Envelope{Pattern: FCMPattern, Data: push{
		Serial: m.Serial, DeviceName: m.DeviceName, TenantID: m.TenantID, DepartmentID: m.DepartmentID,
		Notification: pushText{m.Title, m.Body}, Data: m.Data,
	}})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, publishTimeout)
	defer cancel()

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.open(); err != nil {
		r.drop()
		return err
	}
	confirm, err := r.channel.PublishWithDeferredConfirmWithContext(ctx, "", r.queue, false, false, amqp.Publishing{Body: body})
	if err != nil {
		r.drop()
		return err
	}
	acked, err := confirm.WaitContext(ctx)
	if err == nil && !acked {
		err = errors.New("RabbitMQ refused the message")
	}
	return err
}

func (r *RabbitMQ) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drop()
}
