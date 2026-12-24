---
name: Event Processor Dev
description: 'Use when developing or troubleshooting event-processor (Java Spring Boot event hub + Python FastAPI/Flask web/config app): tests, health checks, database safety and Telegram/MQ behaviour.'
---

# Event Processor Dev

Read the relevant `.opencode/rules/` files first: `coding.md`, `build.md`, `config.md`, `container.md`, `deploy.md`, `logging.md`, `mq.md`, `observability.md`, `telegram.md`.

## Local verification

- Python lint: `make lint` (`uv run ruff check app/`, `uv run mypy app/`).
- Python tests: `uv run pytest tests/` (pure modules; never import `app.__main__` in tests).
- Java tests and static analysis: `make test` (`mvn test` + `mvn compile spotbugs:check`).
- Java integration test: `make integration`.
- `make test` is **Java-only**; always run the Python pytest suite separately and report both.

Never read or print `.env`. `make configure` regenerates `.env` from 1Password via `dot_env` and should only run when the user asks.

## Database and data safety

- `data/event-processor.db` and its `-wal`/`-shm` sidecars are live state. Never `cp`/`tar`/`docker cp` a live WAL set; use `sqlite3 <db> ".backup <dest>"` or stop the stack first.
- `data/` must remain owned by uid 999 (`app`); do not delete or recreate it. Cron `backup_db` copies the database to S3.

## Read-only live checks

Only when the user asks to inspect the live stack:

```bash
curl -fsS http://127.0.0.1:8095/api/ping        # -> "OK"
curl -fsS http://127.0.0.1:8095/api/running     # -> true
curl -fsS http://127.0.0.1:8085/devices         # Java/Spring REST API
docker logs <cid> 2>&1 | grep 'Startup complete'
docker logs <cid> 2>&1 | grep -c 'exited'       # must be 0
```

`GET /devices` and `POST /snapshot` are Java endpoints on `:8085`; Python/FastAPI is on `:8095` (container `8080`, with Flask mounted under `/admin`). `http://127.0.0.1:8085/` returns a 404 JSON body by design.

**Never probe with `POST http://127.0.0.1:8085/snapshot`** — it wakes cameras and can trigger an SMS through existing output links. Exercise it only deliberately with one named camera and expect `202`; use `automation-tests` for end-to-end proof.

## Telegram / MQ

- Telegram commands include `/ring`, `/snapshot`, `/inputon`, `/inputoff`, `/outputon`, `/outputoff`; project rules are in `telegram.md`, generic conventions in the global `telegram-bot` rule.
- Java owns MQTT and publishes outbound MQTT through `EventProcessor.publishMqtt` via `inproc://mqtt-send`; the Python side never speaks MQTT.
- For structured logging changes, follow `.opencode/rules/logging.md` and the global `structured-logging-audit` skill.
