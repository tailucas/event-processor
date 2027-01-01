---
globs:
  - "go/**"
  - "app/**"
---

# Structured Logging Standard (event-processor)

This project is the **reference for structured logging** across the
application family. Both stacks log as structured events: a static message plus
key/value fields. Interpolation (string concatenation, `%`/`{}` placeholders,
f-strings) should be avoided and used only for a descriptive scalar with no
query value of its own (e.g. a count embedded for readability). Never
interpolate secrets or untrusted data into a message. One logical event produces
a single structured record with all context in its fields — **one event = one
line**.

## Python: static message + `extra`

The web app uses the shared pylib logger:

```python
log.info("Login request received", extra={"user_email": email})
log.error(
    "Request validation failed",
    extra={"url": str(request.url), "errors": exc.errors()},
)
log.warning(msg="Telegram Bot Exception while handling an update:", exc_info=context.error)
```

Rules:

1. Static message; all variables go into `extra` with `snake_case` keys.
   Interpolation is acceptable only for a descriptive scalar (a count or an
   identifier already present elsewhere in the record). Data that belongs in
   `extra` should not be inserted via f-strings, `%`-args, or `.format()`.
2. Exceptions: `log.exception("Static message")` or `exc_info=...`.
3. Reused message + fields: store `log_msg`/`log_fields` variables and pass
   `extra=log_fields` at each level.
4. Reduce third-party noise with `ignore_logger(...)` (Sentry integration).
5. Never log secrets or full credential values.

## Go: `log/slog`

- Use `log/slog` with structured key/value attributes:
  `slog.Info("Input triggers output", "input_device", deviceDesc, "routing_key", routingKey)`.
- Never interpolate values into the message; the message must be a static
  literal so it can be grouped and filtered.
- Map levels using the table below: routine per-event detail at `Debug`,
  lifecycle/trigger events at `Info`, recoverable degradation at `Warn`, and
  abandoned work at `Error` (with the error attribute and Sentry capture).
- `adapter/telemetry` installs a tee handler: text records stay on stderr for
  `docker logs`, and the same records are bridged to OTLP logs via `otelslog`.
  Use `slog.*Context` with the active event context so OTLP records carry
  trace/span IDs; do not create a second logger or log through `log.Printf` for
  normal application events.
- Include the `device_key`, `source`/`topic`, `routing_key` and error details as
  attributes where available; never log tokens, DSNs, credentials or raw binary
  camera payloads.

## Levels

Choose the level by the *consequence* of the event, not by how interesting it
is. Default to the lowest level that still tells the story.

| Level | Use |
|---|---|
| DEBUG | The default for routine, per-event detail: internal state, field values, message contents, authz decisions. Safe to drop in production. |
| INFO | An action of consequence: lifecycle, state transitions, device triggers — something an operator would want to see in normal operation. |
| WARNING | A non-error variation of normal logic or an ambiguous situation: recoverable faults, retries, fallbacks, feature flags disabling behavior. Execution continues. |
| ERROR | A condition where normal execution cannot continue — e.g. returning after catching an exception, or abandoning a unit of work. Always attach the error where possible. |
| CRITICAL | The process is about to exit or is in an unrecoverable app-level state. Reserved for fatal failures. |

> `TRACE` (below DEBUG) exists in some facades but not in Python stdlib or Go
> `log/slog`, so it is not portable across runtimes and should not be relied on.

### Error handling

- **Log once, at the boundary.** Do not log-and-rethrow the same exception at
  every layer. Log where the error is handled (or where execution stops), and
  let the trace carry the rest of the context.
- **Non-recoverable errors must be captured in the trace.** For every ERROR
  where execution cannot continue, record the exception on the active span in
  Python (`record_exception`). In Go, use the active context with error
  attributes and capture the exception in Sentry where appropriate, so the
  failure is queryable from both logs and traces. See `observability.md` §1
  "Errors are span data".
- **Recoverable problems are WARNING, not ERROR.** A retry that succeeds is a
  WARNING (or DEBUG if routine); escalate to ERROR only when the work is
  abandoned.
