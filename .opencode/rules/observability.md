---
globs:
  - 'go/**'
  - 'app/**'
  - 'tests/**'
  - 'config/**'
  - 'Makefile'
---
# event-processor Observability Rules (OpenTelemetry)

The application exports logs, metrics, and traces via OTLP. The exporter target
comes from the standard `OTEL_EXPORTER_OTLP_*` env vars. In the home lab the
applications point at Alloy on the event host (`http://host.docker.internal:4318`),
which fans logs and traces out to Grafana Cloud and the show-and-tail receiver,
and metrics to Grafana Cloud, VictoriaMetrics and the show-and-tail receiver.
The implementations in `app/__main__.py` (Python) and
`go/adapter/telemetry/` + `go/cmd/event-processor/` (Go) are the canonical
examples.

## 1. General Pattern (language-agnostic)

- **Identity comes from standard env vars, not code.** `service.name` comes
  from `OTEL_SERVICE_NAME`; extra resource labels from
  `OTEL_RESOURCE_ATTRIBUTES` (e.g. `deployment.environment`);
  `service.instance.id` from `DEVICE_NAME`. Never hardcode `service.name`
  as an explicit resource attribute: SDK merge precedence lets an explicit
  (or empty) value override the env var and degrade to `unknown_service`.
- **Correlation is W3C Trace Context.** The trace ID is the only
  correlator. One unit of work (e.g. one pipeline message) = one trace.
  Producers `inject` the context into a carrier that travels with the
  payload (`traceparent`, plus `baggage` for cross-cutting attributes like
  `device.name`); consumers `extract` it and parent their span to it;
  forwarders re-inject a refreshed context. Use `PRODUCER`/`CONSUMER` span
  kinds at queue boundaries, and stamp baggage values as span attributes
  downstream so they are queryable.
- **Logs ride the trace.** Bridge the platform logger into OTel. Log
  records emitted inside an active span automatically carry
  `trace_id`/`span_id`, giving log↔trace correlation in Grafana and
  show-and-tail for free.
- **Async causal hops use span links, not parenting.** A Ring snapshot returns
  through the bridge, which carries no W3C context, so it legitimately starts its
  own trace. Link it to the request that caused it (`SnapshotRequests`, one-shot,
  TTL-bound). Never fake parentage across a black-box hop.
- **Metrics vocabulary.** Histograms (unit `s`) for timings, up-down counters
  for backlog/in-flight depth, counters for events. Keep export intervals short
  enough for demos and dashboards.
- **Errors are span data.** On failure: record the error on the active span and
  attach it to Sentry where appropriate — telemetry must not replace existing
  error handling.
- **Graceful shutdown flushes.** On exit, flush and shut down every provider,
  guarded so exporter errors never break app teardown.
- **Collector-side derivatives.** Recommend the Alloy
  `otelcol.connector.spanmetrics` connector for RED metrics and service graphs
  instead of hand-rolling per-operation metrics in app code.

## 2. Python-specific (`app/`, opentelemetry-python)

- **OTEL bootstrap lives in `tailucas_pylib`.** `app/__main__.py` does not
  call `setup_otel()` or import the SDK directly; provider setup, the
  experimental logs SDK (`opentelemetry.sdk._logs`,
  `...proto.grpc._log_exporter`), and exporter construction all live in the
  external `tailucas_pylib` dependency. The exporter interface to reference
  there is `LogRecordExporter`; `LogExporter` is a deprecated subclass and
  will fail type checks. Exporters are built with default constructors so
  endpoint/protocol come from the standard `OTEL_EXPORTER_OTLP_*` env vars.
- **Instruments bind at creation time.** Tracers/meters/instruments created
  before the providers are registered stay no-op forever. Create them in
  thread constructors (which run after `setup_otel()`), via the global API
  (`trace.get_tracer(APP_NAME)`, `metrics.get_meter(APP_NAME)`), or behind
  a lazy singleton. An empty meter name silently yields a no-op meter.
- **Baggage is not activated by `start_as_current_span(context=...)`.**
  The `context` kwarg only controls span *parentage*; the activated current
  context is rebuilt as current+span and drops baggage entries. Merge baggage
  onto it explicitly before injecting — see `_inject_with_baggage()`.
  Verify propagation on the wire, not by reading API signatures.
- **Route-level noise control.** FastAPI auto-instruments every request. Filter
  it with `FastAPI(telemetry={"exclude": predicate})`, where the predicate takes
  the ASGI scope and must match method **and** exact path. Keep the policy in a
  pure module (`app/telemetry_filter.py`) so it is unit tested without importing
  `app/__main__.py`. Exclusions are all-or-nothing for that scope, so reserve
  them for routes with no diagnostic value (`POST /api/device_info`, config
  pulls, `GET /healthz`). `POST /snapshot` is an operator action and stays
  traced.
- **Outbound requests from the bot need an explicit carrier.**
  `run_in_executor` does not copy the active context into the worker thread, so
  build the carrier on the event loop (`_trace_headers()` in `app/__main__.py`)
  and pass it into the callable. The Go gRPC client receives it as metadata.
- **Resource.create() precedence (SDK ≥1.44):** explicitly passed attributes win
  over `OTEL_SERVICE_NAME`. Pass only `service.instance.id`; let the SDK's env
  detector supply `service.name`.
- **Batching needs an exit flush.** `BatchSpanProcessor`,
  `BatchLogRecordProcessor`, and `PeriodicExportingMetricReader` buffer; without
  the shutdown flush, short runs export nothing.
- **ZMQ carrier:** a `dict[str, str]` field on the pickled message dataclass
  (`PipelineMessage.trace_context`) is the propagation carrier.
- **Broker→ZMQ bridges:** use `tailucas_pylib.rabbit.TracingZMQListener` and
  `TracingRabbitMQRelay`, and split the hop with
  `tailucas_pylib.tracing.split_zmq_message`. The carrier helpers in
  `tailucas_pylib.tracing` are the only implementation; do not re-derive them.
  A queue that can defer work must carry the context too (`BotMessage` keeps
  `trace_context`).

## 3. Go-specific (`go/`, opentelemetry-go + Sentry Go + Prometheus)

- `go/adapter/telemetry/telemetry.go` installs the global composite W3C
  propagator (`TraceContext` + `Baggage`), builds OTLP trace, log and metric
  providers from the `OTEL_*` environment, and adds only
  `service.instance.id=DEVICE_NAME` explicitly. `OTEL_EXPORTER_OTLP_PROTOCOL=grpc`
  selects the gRPC exporter; otherwise HTTP/protobuf is used.
- The Go gRPC server uses `grpcadapter.TraceUnaryInterceptor()` to extract
  `traceparent`/`baggage` from incoming metadata and start a server span.
  Python sends that metadata from `app/grpc_client.py`.
- `Event.Run` starts a consumer span, links snapshot returns via
  `SnapshotRequests`, and starts a producer span per `event.trigger.output`
  publish. Keep error paths attached to the active span and Sentry.
- Prometheus metrics live in `go/adapter/metrics/metrics.go` and are exposed on
  `metrics.port` (default 9400).
- Go logs are bridged from `log/slog` to OTLP logs and still mirrored to stderr.
  The bridge lives in `go/adapter/telemetry` (`teeHandler` + `otelslog`), and
  `slog.*Context` calls carry trace/span IDs. `LOG_LEVEL` must filter both
  sinks: `otelslog`/the SDK `BatchProcessor` accepts every level on its own, so
  the OTel handler is wrapped in `levelHandler`; otherwise DEBUG records leak
  into OTLP even when `LOG_LEVEL=info`. Custom OTel metrics are
  `event.queue_time`, `event.triggered` and `device_config.post.failures`
  (defined in `go/domain/event/otel_metrics.go` and `go/adapter/telemetry`).
- `go test -race ./...` and `go vet ./...` are part of the verification gate.

## 4. Verification Pattern

Test against a local stub collector, not a live stack. The Go telemetry test
(`go/adapter/telemetry/telemetry_test.go`, `TestInitExportsLogsMetricsAndTraces`)
points the exporters at an `httptest` server and asserts that `/v1/traces`,
`/v1/logs` and `/v1/metrics` all receive payloads.

The fuller pattern — recommended for derived apps — is an HTTP server on
4318 decoding `Export*ServiceRequest` protobufs (and/or a gRPC generic
handler on 4317), asserting on wire content: resource attributes per
signal, one shared trace ID with correct `parent_span_id` linkage across
stages, baggage landed as span attributes, histogram/gauge data points
present, and log records carrying nonzero `trace_id`. Exercise the error
path and assert an ERROR span/error log. Finish with `make lint`, `make test`
and `make go`.
