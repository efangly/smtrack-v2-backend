package ports

import (
	"context"

	"github.com/efangly/smtrack-backend/internal/core/domain"
)

// Publisher sends to devices and their subscribers over MQTT.
type Publisher interface {
	PublishNotification(ctx context.Context, deviceID string, n domain.Notification) error
}

// Pusher hands a mobile push to the FCM service over RabbitMQ.
type Pusher interface {
	Push(ctx context.Context, m domain.PushMessage) error
}

// Broadcaster feeds the open SSE streams.
type Broadcaster interface {
	Broadcast(channel string, data any, location domain.Location)
}
