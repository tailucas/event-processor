package telemetry

import (
	"context"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Init initializes a tracer provider. Returns shutdown func.
func Init(ctx context.Context, serviceName string) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	name := serviceName
	if v := os.Getenv("OTEL_SERVICE_NAME"); v != "" {
		name = v
	}
	attrs := []attribute.KeyValue{semconv.ServiceName(name)}
	if v := os.Getenv("DEVICE_NAME"); v != "" {
		attrs = append(attrs, attribute.String("service.instance.id", v))
	}
	if v := os.Getenv("OTEL_RESOURCE_ATTRIBUTES"); v != "" {
		for _, pair := range strings.Split(v, ",") {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) == 2 {
				attrs = append(attrs, attribute.String(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])))
			}
		}
	}
	res, _ := resource.New(ctx, resource.WithAttributes(attrs...))
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

// ExtractParent extracts W3C trace context from carrier.
func ExtractParent(ctx context.Context, carrier map[string]string) context.Context {
	if carrier == nil || len(carrier) == 0 {
		return ctx
	}
	return otel.GetTextMapPropagator().Extract(ctx, textMapCarrier(carrier))
}

type textMapCarrier map[string]string

func (c textMapCarrier) Get(key string) string { return c[key] }
func (c textMapCarrier) Set(key, value string) { c[key] = value }
func (c textMapCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}
