---
globs:
  - "go/**"
  - "app/**"
  - "Dockerfile"
---

# event-processor Coding Standards

Event processing application: a Go event processor that consumes device
events from RabbitMQ/MQTT and drives output devices (cameras, meters, rings,
detectors, generic HA devices), plus a Python Flask/FastAPI web application
for configuration and event log UI. The Python side-car talks to the Go
processor over gRPC (`app/grpc_client.py`).

## 1. Posture

- This project is functionally **ahead of base-app** (the reference template).
  Proven patterns here (structured logging, Sentry, feature flags) are the
  direction of travel for all sibling apps — **backport them to base-app** when
  they prove out, so every fork inherits them.
- The Go service is the event-processing core; Python serves the web/config
  surface. Keep the boundary clean: Python↔Go uses gRPC; event transport is
  RabbitMQ/MQTT with shared configuration conventions, not shared code.
- Sibling standards live in `build.md`, `config.md`, `container.md`, `mq.md`,
  `observability.md`, `logging.md` and `telegram.md` — defer to them, and refresh
  this file as the templates evolve.

## 2. Go (`go/`, Go modules)

- Go implementation lives under `go/`: `go/domain/device` (device models and
  trigger rules), `go/domain/event` (event processing), `go/domain/config`
  (configuration models), `go/adapter/{config,grpc,mqtt,rabbitmq,metrics,telemetry,alerting,secrets}`
  (external boundaries), `go/processor` (Ring discovery incidents) and
  `go/cmd/event-processor` (wiring and lifecycle). The gRPC contract is
  `go/internal/grpc/proto/event_processor.proto`; Python calls it through
  `app/grpc_client.py`.
- Libraries are adapted at the boundary with small interfaces; do not leak
  Paho, AMQP, Prometheus or OTel types into domain logic where avoidable.
- Use `context.Context` for cancellation/timeouts, return errors instead of
  mimicking exceptions with `panic`, and avoid package-level mutable globals in
  new code.
- **Event model:** a message may be both a heartbeat and a device event
  (`Generic.CarriesEvent()`). A heartbeat registers the device
  (`PostDeviceInfo`) and otherwise stops there; when it carries an event it also
  flows through the **standard input→output link** (`WouldTriggerOutput` →
  `FetchLinkedOutputs` → publish). A camera snapshot is the reference case: the
  image travels in the linked payload, never through a bespoke forwarding path.
- **Transport contract:** the Go core serves HTTP health probes on `8085`
  (`/healthz`, `/livez`, `/readyz`, `/actuator/health`, `/api/running`,
  `/api/ping`), the gRPC `EventProcessor` service on `50051` (internal to the
  container), and Prometheus metrics on `9400` (plus OTel OTLP traces, logs and
  metrics).
- **Outbound MQTT ownership:** the Go core owns MQTT; the Python side never
  speaks MQTT. Commands that make hardware act belong in the Go core.
- **Commands are requested, not awaited.** Snapshot requests publish the
  bridge's trigger and return what was asked for and skipped; the picture
  arrives later as a normal event (see `telegram.md` §6). Do not make a request
  wait for the image.
- `go vet ./...`, `go test -race ./...` and `gofmt -l .` are the Go gates.
- Logs use `log/slog`; keep structured key/value fields, never interpolate
  values into the message. `adapter/telemetry` installs a tee handler that keeps
  text logs on stderr and bridges them to OTLP logs (`otelslog`), so Go logs
  carry `service.name`, `service.instance.id` and trace/span IDs when emitted
  with `slog.*Context`.

## 3. Python (`app/`, `pyproject.toml`)

- `app/__main__.py` hosts the Flask + FastAPI (uvicorn) web app with
  SQLAlchemy/aiosqlite persistence and the Telegram bot.
- Framework conventions come from `tailucas_pylib` (logger, creds, flags,
  threading). Follow pylib's coding/logging standards.
- Bot handlers follow the shared Telegram bot conventions (see net-tool's
  standards for the handler skeleton).
- Anything that can be decided without I/O belongs in a **pure sibling module**
  (`ring_report.py`, `telegram_filter.py`, `snapshot_command.py`,
  `snapshot_window.py`, `schedule_time.py`, `telemetry_filter.py`), so `pytest`
  imports it without booting the app — see `telegram.md` §1.
- Lint gate: `make lint` (`ruff check app/` + `mypy app/` — the whole package, so
  a new module is gated too). Keep it green.

## 4. Configuration & Secrets

- Runtime secrets are fetched from 1Password at startup (Go `adapter/secrets/onepassword`,
  Python `tailucas_pylib.creds`) and cached; never log secret values.
- Feature flags (`send-home-assistant-discovery`, `pager-duty-tickets`, etc.)
  gate optional behaviour via the shared flag helper (Go `isFeatureEnabled`,
  Python `is_flag_enabled`); log the flag name when skipping behaviour.
- `EVENT_PROCESSOR_GRPC_HOST` / `EVENT_PROCESSOR_GRPC_PORT` configure the
  Python gRPC client (defaults `localhost:50051`).
- 8085 health/HTTP settings use `HTTP_PORT`; metrics use `METRICS_PORT` /
  `metrics.port`; Ring discovery uses `RING_DISCOVERY_TIMEOUT_SECONDS` and
  `RING_DISCOVERY_REQUIRED`; RabbitMQ/MQTT use `RABBITMQ_SERVER_ADDRESS` and
  `MQTT_SERVER_ADDRESS`.

## 5. Messaging & Observability

- RabbitMQ for control/event exchanges; MQTT for device state; Python↔Go uses
  gRPC (`EventProcessor` service). Go uses Paho's concurrency-safe client with
  `SetOrderMatters(false)`. Event triggers are published on the control
  exchange; device updates are consumed from the event exchange.
- Go Prometheus metrics server is on `metrics.port` (default 9400); Go also
  exports OTel metrics (`event.queue_time`, `event.triggered`,
  `device_config.post.failures`) and OTel logs/traces through OTLP.
- Sentry for all stacks: Python via `sentry_sdk` integrations; Go via
  `sentry-go` (`sentry.CaptureException` / `CaptureMessage`) with `sentry.Flush`
  + client `Close` on shutdown. Reduce noise with `ignore_logger` for chatty
  third-party loggers.

## 6. Web Layer Conventions

- Flask renders templates (`templates/`); FastAPI serves the JSON APIs
  (`/api/...`) mounted under the same server.
- Authentication via Flask-Login; authorization checks must log outcomes in
  structured style (`extra={"user_email": ..., "action": ..., "resource": ...}`).

## 7. Cross-cutting Rules

- Every runtime logs in structured style (see `logging.md`): pylib `extra` in
  Python, `log/slog` key/value attributes in Go.
- Graceful shutdown is mandatory everywhere: Python tears down through
  `SignalHandler` + `thread_nanny` + `die()`/`bye()`; Go uses
  `signal.NotifyContext` + `errgroup`, shuts down HTTP servers, drains gRPC with
  `GracefulStop` (timeout then `Stop`), closes MQTT and RabbitMQ, flushes/closes
  OTel and Sentry and returns from `main`.
- New integrations get a feature switch (feature flag / env var), never a hard
  dependency, so the app stays runnable with zero external dependencies.
