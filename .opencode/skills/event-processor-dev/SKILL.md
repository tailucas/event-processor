---
name: Event Processor Dev
description: 'Use when developing or troubleshooting event-processor (Go event hub + Python FastAPI/Flask web/config app): tests, health checks, database safety and Telegram/MQ behaviour.'
---

# Event Processor Dev

Read the relevant `.opencode/rules/` files first: `coding.md`, `build.md`, `config.md`, `container.md`, `deploy.md`, `logging.md`, `mq.md`, `observability.md`, `telegram.md`.

## Local verification

- Python lint: `make lint` (`uv run ruff check app/`, `uv run mypy app/`).
- Python tests: `uv run pytest tests/` (pure modules; never import `app.__main__` in tests).
- Go build: `make go` (`cd go && go build ./...`).
- Go tests: `make test` (`cd go && go vet ./... && go test ./...`), plus `cd go && go test -race ./...`.
- The Go telemetry test (`go test ./adapter/telemetry/...`) verifies OTLP export of logs, metrics and traces against a local stub collector.
- The container builds both the Python app and the Go event processor from the `python-golang` base image variant; `app_entrypoint.sh` adds the `gobin` supervisor program.

Never read or print `.env`. `make configure` regenerates `.env` from 1Password via `dot_env` and should only run when the user asks.

## Database and data safety

- `data/event-processor.db` and its `-wal`/`-shm` sidecars are live state. Never `cp`/`tar`/`docker cp` a live WAL set; use `sqlite3 <db> ".backup <dest>"` or stop the stack first.
- `data/` must remain owned by uid 999 (`app`); do not delete or recreate it. Cron `backup_db` copies the database to S3.

## Read-only live checks

Only when the user asks to inspect the live stack:

```bash
curl -fsS http://127.0.0.1:8095/api/ping        # -> "OK"
curl -fsS http://127.0.0.1:8095/api/running     # -> true
curl -fsS http://127.0.0.1:8085/healthz         # Go event core -> {"status":"UP"}
curl -fsS http://127.0.0.1:8085/livez           # -> {"status":"UP"}
curl -fsS http://127.0.0.1:8085/readyz          # -> {"status":"UP"}
docker logs <cid> 2>&1 | grep 'Event processor started'
docker logs <cid> 2>&1 | grep -c 'exited'       # must be 0
```

Python/FastAPI is on `:8095` (container `8080`, with Flask mounted under `/admin`). The Go event core serves HTTP health probes on `:8085`, gRPC on `:50051` (internal to the container), and Prometheus metrics on `:9400`.

**Never probe with snapshot requests** — they wake cameras and can trigger an SMS through existing output links. Exercise them only deliberately with one named camera through the Telegram `/snapshot` command or `automation-tests`.

## Telegram / MQ

- Telegram commands include `/ring`, `/snapshot`, `/inputon`, `/inputoff`, `/outputon`, `/outputoff`; project rules are in `telegram.md`, generic conventions in the global `telegram-bot` rule.
- The Go event processor owns MQTT; the Python side never speaks MQTT. Python calls the Go core over gRPC (`app/grpc_client.py`).
- For structured logging changes, follow `.opencode/rules/logging.md` and the global `structured-logging-audit` skill.
