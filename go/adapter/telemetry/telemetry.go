package telemetry

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkl "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Init configures OpenTelemetry traces, logs and metrics from the OTEL_*
// environment, installs the W3C propagator, and bridges slog to OTLP while
// keeping text logs on stderr. The returned shutdown function is always safe
// to call.
func Init(ctx context.Context, serviceName string) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Error("OpenTelemetry error", "err", err)
	}))
	noop := func(context.Context) error { return nil }
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		installSlog(serviceName, nil)
		return noop, nil
	}

	res, err := newResource(ctx, serviceName)
	if err != nil {
		return noop, err
	}

	traceExporter, err := newTraceExporter(ctx)
	if err != nil {
		return noop, err
	}
	logExporter, err := newLogExporter(ctx)
	if err != nil {
		_ = traceExporter.Shutdown(ctx)
		return noop, err
	}
	metricExporter, err := newMetricExporter(ctx)
	if err != nil {
		_ = traceExporter.Shutdown(ctx)
		_ = logExporter.Shutdown(ctx)
		return noop, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)

	lp := sdkl.NewLoggerProvider(
		sdkl.WithProcessor(sdkl.NewBatchProcessor(logExporter)),
		sdkl.WithResource(res),
	)
	global.SetLoggerProvider(lp)

	interval := metricExportInterval()
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(interval))),
		sdkmetric.WithResource(res),
	)
	otel.SetMeterProvider(mp)
	installSlog(serviceName, lp)

	return func(ctx context.Context) error {
		var errs []error
		if err := tp.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
		if err := mp.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
		if err := lp.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}, nil
}

func newResource(ctx context.Context, serviceName string) (*resource.Resource, error) {
	attrs := make([]attribute.KeyValue, 0, 2)
	if os.Getenv("OTEL_SERVICE_NAME") == "" && serviceName != "" {
		attrs = append(attrs, semconv.ServiceName(serviceName))
	}
	if v := os.Getenv("DEVICE_NAME"); v != "" {
		attrs = append(attrs, attribute.String("service.instance.id", v))
	}
	return resource.New(ctx,
		resource.WithFromEnv(),
		resource.WithTelemetrySDK(),
		resource.WithProcess(),
		resource.WithOS(),
		resource.WithAttributes(attrs...),
	)
}

func protocolFor(signal string) (string, error) {
	if v := os.Getenv("OTEL_EXPORTER_OTLP_" + signal + "_PROTOCOL"); v != "" {
		return strings.ToLower(strings.TrimSpace(v)), nil
	}
	v := strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL")))
	if v == "" || v == "http/protobuf" {
		return "http/protobuf", nil
	}
	if v == "grpc" {
		return "grpc", nil
	}
	return "", errors.Join(errors.New("unsupported OTLP protocol: " + v))
}

func newTraceExporter(ctx context.Context) (sdktrace.SpanExporter, error) {
	protocol, err := protocolFor("TRACES")
	if err != nil {
		return nil, err
	}
	if protocol == "grpc" {
		return otlptracegrpc.New(ctx)
	}
	return otlptracehttp.New(ctx)
}

func newLogExporter(ctx context.Context) (sdkl.Exporter, error) {
	protocol, err := protocolFor("LOGS")
	if err != nil {
		return nil, err
	}
	if protocol == "grpc" {
		return otlploggrpc.New(ctx)
	}
	return otlploghttp.New(ctx)
}

func newMetricExporter(ctx context.Context) (sdkmetric.Exporter, error) {
	protocol, err := protocolFor("METRICS")
	if err != nil {
		return nil, err
	}
	if protocol == "grpc" {
		return otlpmetricgrpc.New(ctx)
	}
	return otlpmetrichttp.New(ctx)
}

func metricExportInterval() time.Duration {
	raw := os.Getenv("OTEL_METRIC_EXPORT_INTERVAL")
	if raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms > 0 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return 60 * time.Second
}

func installSlog(serviceName string, provider *sdkl.LoggerProvider) {
	level := logLevel()
	textHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	handlers := []slog.Handler{textHandler}
	if provider != nil {
		otelHandler := otelslog.NewHandler(serviceName, otelslog.WithLoggerProvider(provider))
		handlers = append(handlers, newLevelHandler(otelHandler, level))
	}
	slog.SetDefault(slog.New(newTeeHandler(handlers...)))
}

func logLevel() slog.Level {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(os.Getenv("LOG_LEVEL")), `"'`)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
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

var (
	postFailuresOnce sync.Once
	postFailures     metric.Int64Counter
)

// RecordDeviceConfigPostFailure increments the OTel counter
// device_config.post.failures with the failure reason.
func RecordDeviceConfigPostFailure(ctx context.Context, reason string) {
	postFailuresOnce.Do(func() {
		postFailures, _ = otel.Meter("event-processor").Int64Counter(
			"device_config.post.failures",
			metric.WithUnit("{request}"),
			metric.WithDescription("Device info posts that could not be delivered to the config server"),
		)
	})
	if postFailures != nil {
		postFailures.Add(ctx, 1, metric.WithAttributes(attribute.String("reason", reason)))
	}
}
