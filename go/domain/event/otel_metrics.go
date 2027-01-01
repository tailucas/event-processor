package event

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

var (
	otelMetricsOnce sync.Once
	eventQueueTime  metric.Float64Histogram
	eventTriggered  metric.Int64Counter
)

func initOtelMetrics() {
	otelMetricsOnce.Do(func() {
		meter := otel.Meter("event-processor")
		eventQueueTime, _ = meter.Float64Histogram(
			"event.queue_time",
			metric.WithUnit("s"),
			metric.WithDescription("Time an event waited in the queue before processing"),
		)
		eventTriggered, _ = meter.Int64Counter(
			"event.triggered",
			metric.WithDescription("Device events that triggered an output"),
		)
	})
}

func recordEventQueueTime(seconds float64) {
	initOtelMetrics()
	if eventQueueTime != nil {
		eventQueueTime.Record(context.Background(), seconds)
	}
}

func recordEventTriggered(ctx context.Context, outputType, outputLabel, destination string) {
	initOtelMetrics()
	if eventTriggered != nil {
		eventTriggered.Add(ctx, 1, metric.WithAttributes(
			attribute.String("output_type", outputType),
			attribute.String("output_label", outputLabel),
			attribute.String("destination", destination),
		))
	}
}
