---
globs:
  - "Dockerfile"
  - "docker-compose.yml"
  - "*.sh"
  - "config/supervisord.conf"
  - "config/cron/**"
---

# event-processor Container & Process Management

event-processor is a **Docker image derived from `ghcr.io/tailucas/base-app`**:
a single Ubuntu container running **supervisord** as the process manager, with a
layered entrypoint/setup convention designed so a derived app can override
behaviour without editing the template's core scripts. This file documents the
container lifecycle and the **override seam**.

## 1. Multi-stage build

The `Dockerfile` has two stages, both using the base image's `python-golang`
variant:

- **`gobuilder`** — compiles `go/cmd/event-processor` from the Go module in
  `go/`.
- **runtime** — starts from `ghcr.io/tailucas/base-app:${BASE_TAG}`, installs the
  locale/system packages this app needs, runs `app_setup.sh` and
  `python_setup.sh`, and copies the Go binary to `/opt/app/event-processor`.

Keep the runtime image free of build toolchains: anything that only produces an
artifact belongs in a builder stage. The runtime stage copies compiled artifacts
with `COPY --from=...`, never recompiles.

## 2. Entrypoint layering (the override seam)

The container's `CMD` is `/opt/app/entrypoint.sh`, which sources two scripts
in order before `exec supervisord`:

```sh
. /opt/app/base_entrypoint.sh
. /opt/app/app_entrypoint.sh
exec env supervisord -n -c /opt/app/supervisord.conf
```

- **`base_entrypoint.sh`** is the **template's contract**: it interpolates
  config, copies `config/supervisord.conf`, appends the cron program, exports
  `cron.env`, writes AWS config, and appends the supervised program blocks for
  each enabled runtime.
- **`app_entrypoint.sh`** is the **fork's override point** — here it runs
  `backup_db.sh time`, keeps the base `app`/`cron` supervisor blocks, and adds
  the `gobin` program for `/opt/app/event-processor`.

The same split applies to the build-time setup scripts:

- **`base_setup.sh`** — template contract (currently a no-op stub).
- **`app_setup.sh`** — fork override (currently registers crons).

**Rule:** a fork must not edit `base_entrypoint.sh`/`base_setup.sh`; it should
put its own logic in `app_entrypoint.sh`/`app_setup.sh` so upstream template
changes can be merged without conflict.

## 3. supervisord program generation via feature flags

`config/supervisord.conf` is a **sample/comment file** — it contains no active
`[program:*]` sections. The actual programs are appended at container start by
`base_entrypoint.sh`, each guarded by an environment feature flag:

| Flag | Program | Command |
|---|---|---|
| `NO_PYTHON_APP` (unset) | `app` | `uv run --frozen --no-sync app` |
| `NO_CRON` (unset) | `cron` | `/usr/sbin/cron -f -L 4` |
| (always added by `app_entrypoint.sh`) | `gobin` | `/opt/app/event-processor` |

`app_entrypoint.sh` prunes any other dynamic programs a generic base image may
have appended, keeping only the Python `app` and `cron` blocks, then appends
`gobin`. The base image's demo programs are not used.

Each program block sets `priority`, `directory=/opt/app/`, `user=app`,
`autorestart=unexpected`, `stopwaitsecs=30`, and routes stdout/stderr to
`/dev/stdout`/`/dev/stderr` with `stdout_events_enabled=true`.

**Rule:** a fork adds its own supervised program by appending a `[program:*]`
block in `app_entrypoint.sh` (guarded by a feature flag), never by editing
`config/supervisord.conf`. Every integration gets a feature switch so the
template stays runnable with zero external dependencies.

## 4. Run-as-user convention

- The app runs as a **no-password user `app` with UID/GID `999`** (created in
  the Dockerfile with `useradd -r -u 999 -g 999 app`).
- The Dockerfile switches to `USER app` **before** running `python_setup.sh`,
  because `uv` does not infer the target user from the environment — toolchain
  installs that write to `$HOME` must run as `app`.
- The host-side `data/` directory is owned by `USER_ID:GROUP_ID` (default
  `999:999`) so the in-container `app` user can write to it; override with
  `make datadir USER_ID=... GROUP_ID=...`.
- `make-app-user.sh` mirrors the `app` user/group on the host for
  Docker-out-of-Docker workflows.

## 5. Toolchain installation

The `python-golang` base variant supplies Python (`uv`) and Go. Keep installers
in their dedicated `*_setup.sh` scripts (and in the base image variants) rather
than inlining them in the Dockerfile.

## 6. Cron orchestration

- `app_setup.sh` concatenates every file in `config/cron/*` into a single
  crontab registered for the `app` user (`crontab -u app`).
- `base_entrypoint.sh` exports the full environment to `/opt/app/cron.env`
  (`printenv`), which cron jobs source before running (see
  `healthchecks_heartbeat.sh`, `base_job.sh`).
- The cron program itself is appended by `base_entrypoint.sh` unless
  `NO_CRON=true`.

**Rule:** add a new scheduled job by dropping a crontab file into
`config/cron/` and sourcing `cron.env` inside the script it invokes.

## 7. Graceful shutdown

- `docker-compose.yml` sets `stop_grace_period: 45s`.
- Each supervised program sets `stopwaitsecs=30` and
  `autorestart=unexpected`.
- The Python app handles signals via `SignalHandler` + `thread_nanny` and
  tears down ZMQ sockets in `die()`/`zmq_term()` (see `coding.md`).
- The Go app uses `signal.NotifyContext(SIGINT, SIGTERM)` with `errgroup`-owned
  HTTP health (`8085`), metrics (`9400`), gRPC (`50051`), RabbitMQ consumer,
  Ring discovery watcher and FD metrics; it shuts HTTP servers down, drains
  gRPC with a 10s `GracefulStop` then `Stop`, closes MQTT and RabbitMQ,
  flushes/closes Sentry and shuts down OTel before `main` returns.

Graceful shutdown is mandatory in every runtime — signal handling and
resource teardown must be wired so a container stop does not drop in-flight
work or telemetry.