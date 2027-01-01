package telemetry

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

func TestExtractParent(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	ctx := context.Background()
	traceID := "4bf92f3577b34da6a3ce929d0e0e4736"
	spanID := "00f067aa0ba902b7"
	tp := "00-" + traceID + "-" + spanID + "-01"
	parent := ExtractParent(ctx, map[string]string{"traceparent": tp})
	sc := trace.SpanContextFromContext(parent)
	if !sc.IsValid() || sc.TraceID().String() != traceID || sc.SpanID().String() != spanID {
		t.Fatalf("sc=%v", sc)
	}
	if ExtractParent(ctx, map[string]string{}) != ctx {
		t.Fatal("empty")
	}
	if ExtractParent(ctx, nil) != ctx {
		t.Fatal("nil")
	}
}
