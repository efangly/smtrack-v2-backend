// Package metrics records the counters dashboards already read, under the
// names the NestJS service gave them.
package metrics

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/efangly/smtrack-backend/internal/core/domain"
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

// ObserveArchive reports how far behind the archive job is.
func ObserveArchive(status func(context.Context) (domain.ArchiveStatus, error)) {
	overdue, _ := meter.Int64ObservableGauge("smtrack_archive_overdue_months")
	pending, _ := meter.Int64ObservableGauge("smtrack_archive_pending_months")
	last, _ := meter.Int64ObservableGauge("smtrack_archive_last_success_timestamp")
	_, err := meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		s, err := status(ctx)
		if err != nil {
			// A metric must not take anything down: an absence alert covers it.
			slog.Warn("archive status metric skipped", "error", err.Error())
			return nil
		}
		for _, t := range s.Tables {
			attrs := metric.WithAttributes(attribute.String("table", t.Table))
			o.ObserveInt64(overdue, int64(len(t.OverdueMonths)), attrs)
			o.ObserveInt64(pending, int64(len(t.PendingMonths)), attrs)
		}
		var at int64
		if s.LastSuccessfulRunAt != nil {
			at = s.LastSuccessfulRunAt.Unix()
		}
		o.ObserveInt64(last, at)
		return nil
	}, overdue, pending, last)
	if err != nil {
		slog.Warn("archive metrics not registered", "error", err.Error())
	}
}

// Stream counts an SSE connection; call the result when it closes.
func Stream(channel string) func() {
	attrs := metric.WithAttributes(attribute.String("channel", channel))
	streams.Add(context.Background(), 1, attrs)
	return func() { streams.Add(context.Background(), -1, attrs) }
}
