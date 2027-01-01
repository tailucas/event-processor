---
name: Event Processor Dev
description: 'Use when developing or troubleshooting event-processor (Java Spring Boot/Go event hub + Python FastAPI/Flask web/config app): tests, health checks, database safety and Telegram/MQ behaviour.'
---

# Event Processor Dev

Read the relevant `.opencode/rules/` files first: `coding.md`, `build.md`, `config.md`, `container.md`, `deploy.md`, `logging.md`, `mq.md`, `observability.md`, `telegram.md`.

## Local verification

- Python lint: `make lint` (`uv run ruff check app/`, `uv run mypy app/`).
- Python tests: `uv run pytest tests/` (pure modules; never import `app.__main__` in tests).
- Java tests and static analysis: `make test` (`mvn test` + `mvn compile spotbugs:check`).
- Java integration test: `make integration`.
- Go build and tests: `make go` (`cd go && go build ./... && go test ./...`); also run `cd go && go vet ./...` and `go test -race ./...`.
- `make test` is **Java-only**; always run the Python pytest suite and Go tests separately and report all three.

Never read or print `.env`. `make configure` regenerates `.env` from 1Password via `dot_env` and should only run when the user asks.

## Database and data safety

- `data/event-processor.db` and its `-wal`/`-shm` sidecars are live state. Never `cp`/`tar`/`docker cp` a live WAL set; use `sqlite3 <db> ".backup <dest>"` or stop the stack first.
- `data/` must remain owned by uid 999 (`app`); do not delete or recreate it. Cron `backup_db` copies the database to S3.

## Read-only live checks

Only when the user asks to inspect the live stack:

```bash
curl -fsS http://127.0.0.1:8095/api/ping        # -> "OK"
curl -fsS http://127.0.0.1:8095/api/running     # -> true
curl -fsS http://127.0.0.1:8085/healthz       # Go selected via USE_GO_APP=true -> {"status":"UP"}
curl -fsS http://127.0.0.1:8085/devices       # Java selected via USE_GO_APP=false
docker logs <cid> 2>&1 | grep 'Startup complete'   # Java
docker logs <cid> 2>&1 | grep -E 'started grpc|HTTP health server' # Go
docker logs <cid> 2>&1 | grep -c 'exited'       # must be 0
```

`GET /devices` and `POST /snapshot` are Java HTTP endpoints on `:8085` when `USE_GO_APP=false`; when `USE_GO_APP=true` the Go core serves health endpoints on `:8085` and the gRPC service on `:50051`. Python/FastAPI is on `:8095` (container `8080`, with Flask mounted under `/admin`). `http://127.0.0.1:8085/` returns a 404 JSON body on the Java path by design.

**Never probe with `POST http://127.0.0.1:8085/snapshot`** — it wakes cameras and can trigger an SMS through existing output links. Exercise it only deliberately with one named camera and expect `202`; use `automation-tests` for end-to-end proof.

## Telegram / MQ

- Telegram commands include `/ring`, `/snapshot`, `/inputon`, `/inputoff`, `/outputon`, `/outputoff`; project rules are in `telegram.md`, generic conventions in the global `telegram-bot` rule.
- The selected event core (Java or Go) owns MQTT; the Python side never speaks MQTT. When `USE_GO_APP=true`, Python calls the Go core over gRPC (`app/grpc_client.py`); when false it uses the Java HTTP endpoints.
- For structured logging changes, follow `.opencode/rules/logging.md` and the global `structured-logging-audit` skill.
