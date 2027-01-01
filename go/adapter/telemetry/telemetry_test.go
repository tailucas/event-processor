package telemetry

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	collogpb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"google.golang.org/protobuf/proto"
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

func TestLogLevel(t *testing.T) {
	tests := map[string]slog.Level{
		"":           slog.LevelInfo,
		"debug":      slog.LevelDebug,
		"DEBUG":      slog.LevelDebug,
		`"debug"`:    slog.LevelDebug,
		"info":       slog.LevelInfo,
		"warn":       slog.LevelWarn,
		"warning":    slog.LevelWarn,
		"error":      slog.LevelError,
		"unexpected": slog.LevelInfo,
	}
	for value, want := range tests {
		t.Setenv("LOG_LEVEL", value)
		if got := logLevel(); got != want {
			t.Errorf("logLevel(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestInitRespectsLogLevel(t *testing.T) {
	var mu sync.Mutex
	var logBodies [][]byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/v1/logs" {
			mu.Lock()
			logBodies = append(logBodies, body)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", ts.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_SERVICE_NAME", "")
	t.Setenv("DEVICE_NAME", "test-device")
	oldLogger := slog.Default()
	defer slog.SetDefault(oldLogger)

	shutdown, err := Init(context.Background(), "test-service")
	if err != nil {
		t.Fatal(err)
	}
	slog.Debug("debug-should-be-dropped", "marker", "debug-marker")
	slog.Info("info-should-be-exported", "marker", "info-marker")
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	sawInfo := false
	for _, body := range logBodies {
		var req collogpb.ExportLogsServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			t.Fatalf("unmarshal logs request: %v", err)
		}
		for _, resourceLogs := range req.ResourceLogs {
			for _, scopeLogs := range resourceLogs.ScopeLogs {
				for _, record := range scopeLogs.LogRecords {
					switch record.Body.GetStringValue() {
					case "debug-should-be-dropped":
						t.Fatalf("debug record exported despite LOG_LEVEL=info")
					case "info-should-be-exported":
						sawInfo = true
					}
				}
			}
		}
	}
	if !sawInfo {
		t.Fatalf("info record was not exported; bodies=%d", len(logBodies))
	}
}

func TestInitExportsLogsMetricsAndTraces(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen[r.URL.Path] += len(body)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", ts.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_METRIC_EXPORT_INTERVAL", "50")
	t.Setenv("OTEL_SERVICE_NAME", "")
	t.Setenv("DEVICE_NAME", "test-device")
	oldLogger := slog.Default()
	defer slog.SetDefault(oldLogger)

	shutdown, err := Init(context.Background(), "test-service")
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := otel.Tracer("test-service").Start(context.Background(), "test-span")
	slog.InfoContext(ctx, "hello otlp", "key", "value")
	meter := otel.Meter("test-service")
	counter, err := meter.Int64Counter("test.counter")
	if err != nil {
		t.Fatal(err)
	}
	counter.Add(ctx, 1)
	histogram, err := meter.Float64Histogram("test.histogram")
	if err != nil {
		t.Fatal(err)
	}
	histogram.Record(ctx, 1.5)
	span.End()
	time.Sleep(150 * time.Millisecond)
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, path := range []string{"/v1/traces", "/v1/logs", "/v1/metrics"} {
		if seen[path] == 0 {
			t.Fatalf("no payload received for %s: %v", path, seen)
		}
	}
}
