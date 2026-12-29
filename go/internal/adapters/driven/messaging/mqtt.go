// Package messaging publishes to MQTT and RabbitMQ.
package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/efangly/smtrack-backend/internal/adapters/metrics"
	"github.com/efangly/smtrack-backend/internal/adapters/wire"
	"github.com/efangly/smtrack-backend/internal/core/domain"
)

const publishTimeout = 5 * time.Second

type MQTT struct {
	client      paho.Client
	topicPrefix string
}

// NewMQTT connects in the background; publishing fails until it has.
func NewMQTT(options *paho.ClientOptions, topicPrefix string) *MQTT {
	options.SetConnectionLostHandler(func(_ paho.Client, err error) {
		slog.Warn("MQTT publisher connection lost", "error", err.Error())
	})
	client := paho.NewClient(options)
	client.Connect()
	return &MQTT{client: client, topicPrefix: topicPrefix}
}

func (m *MQTT) PublishNotification(_ context.Context, deviceID string, n domain.Notification) (err error) {
	topic := m.topicPrefix + "/" + deviceID
	defer func() { metrics.MQTT(topic, err) }()
	body, err := json.Marshal(wire.Value(n))
	if err != nil {
		return err
	}
	token := m.client.Publish(topic, 1, false, body)
	if !token.WaitTimeout(publishTimeout) {
		return errors.New("MQTT publish timed out")
	}
	return token.Error()
}

func (m *MQTT) Close() { m.client.Disconnect(250) }
