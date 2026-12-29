// Package metrics records the counters dashboards already read, under the
// names the NestJS service gave them.
package metrics

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var (
	meter        = otel.Meter("smtrack-backend")
	mqttCount, _ = meter.Int64Counter("smtrack_mqtt_messages_total")
	rmqCount, _  = meter.Int64Counter("smtrack_rmq_messages_total")
	ingest, _    = meter.Float64Histogram("smtrack_telemetry_ingest_duration", metric.WithUnit("ms"))
	delivery, _  = meter.Int64Counter("smtrack_notification_delivery_total")
	streams, _   = meter.Int64UpDownCounter("smtrack_sse_active_connections")
)

func status(err error) attribute.KeyValue {
	if err != nil {
		return attribute.String("status", "error")
	}
	return attribute.String("status", "success")
}

func MQTT(topic string, err error) {
	mqttCount.Add(context.Background(), 1, metric.WithAttributes(attribute.String("topic", topic), status(err)))
}

func RMQ(queue string, err error) {
	rmqCount.Add(context.Background(), 1, metric.WithAttributes(attribute.String("queue", queue), status(err)))
}

func Ingest(since time.Time, serial string) {
	ingest.Record(context.Background(), float64(time.Since(since).Milliseconds()),
		metric.WithAttributes(attribute.String("serial", serial)))
}

func Delivery(channel string, err error) {
	delivery.Add(context.Background(), 1, metric.WithAttributes(attribute.String("channel", channel), status(err)))
}

// Stream counts an SSE connection; call the result when it closes.
func Stream(channel string) func() {
	attrs := metric.WithAttributes(attribute.String("channel", channel))
	streams.Add(context.Background(), 1, attrs)
	return func() { streams.Add(context.Background(), -1, attrs) }
}
