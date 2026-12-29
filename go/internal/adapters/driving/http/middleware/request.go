package middleware

import (
	"log/slog"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// quiet paths are polled constantly or stay open for hours.
func quiet(path string) bool {
	return strings.HasSuffix(path, "/health") || strings.HasSuffix(path, "/stream")
}

// Observe traces, times and logs each request. The query string is never
// recorded: SSE carries its token there.
func Observe() fiber.Handler {
	tracer := otel.Tracer("http")
	duration, _ := otel.Meter("http").Float64Histogram("http.server.request.duration", metric.WithUnit("s"))

	return func(c fiber.Ctx) error {
		start := time.Now()
		carrier := propagation.MapCarrier{
			"traceparent": c.Get("traceparent"),
			"tracestate":  c.Get("tracestate"),
		}
		ctx, span := tracer.Start(otel.GetTextMapPropagator().Extract(c.Context(), carrier),
			c.Method(), trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		c.SetContext(ctx)

		// Let the error handler write the response first, to see its status.
		if err := c.Next(); err != nil {
			if handlerErr := c.App().Config().ErrorHandler(c, err); handlerErr != nil {
				return handlerErr
			}
		}

		status := c.Response().StatusCode()
		route := c.Route().Path
		attrs := []attribute.KeyValue{
			attribute.String("http.request.method", c.Method()),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", status),
		}
		span.SetName(c.Method() + " " + route)
		span.SetAttributes(attrs...)
		elapsed := time.Since(start)
		duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attrs...))

		if !quiet(c.Path()) {
			level := slog.LevelInfo
			switch {
			case status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			}
			id := c.Get("X-Request-Id")
			if id == "" {
				id = uuid.NewString()
			}
			slog.Log(ctx, level, "request completed", "req_id", id, "method", c.Method(),
				"path", c.Path(), "status", status, "duration_ms", elapsed.Milliseconds())
		}
		return nil
	}
}
