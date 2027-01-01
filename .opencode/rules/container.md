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

The `Dockerfile` has three stages:

- **`builder`** — installs SDKMAN + Java + Maven, compiles the Spring Boot Java
  app, and produces `target/app-0.1.0.jar`.
- **`gobuilder`** — compiles `go/cmd/event-processor` from the Go module in
  `go/`.
- **runtime** — starts from `ghcr.io/tailucas/base-app:${BASE_TAG}`, installs the
  locale/system packages this app needs, runs `app_setup.sh` and
  `python_setup.sh`, and copies the jar to `/opt/app/app.jar` and the Go binary
  to `/opt/app/event-processor`.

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
- **`app_entrypoint.sh`** is the **fork's override point** — it is shipped as
  an empty stub and is where a derived app adds its own startup logic.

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
| `USE_GO_APP=false` (default) | `japp` | `java -jar app.jar` |
| `USE_GO_APP=true` | `gobin` | `/opt/app/event-processor` |
| `NO_CRON` (unset) | `cron` | `/usr/sbin/cron -f -L 4` |

`app_entrypoint.sh` normalizes `USE_GO_APP`, removes any base-generated
`japp`/`gapp` program section, and appends exactly one of `japp` or `gobin`.
The base image also carries demo Rust/Go runtimes (`RUN_RUST_APP`, `RUN_GO_APP`),
which event-processor does not use.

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

Java and Maven are installed via **SDKMAN** (not apt), with `JAVA_HOME` and
`PATH` wired to the SDKMAN candidates directory:

```dockerfile
ENV SDKMAN_DIR="${APP_DIR}/.sdkman"
RUN bash -c "source $SDKMAN_DIR/bin/sdkman-init.sh && sdk install java 26-amzn"
ENV JAVA_HOME="$SDKMAN_DIR/candidates/java/current"
```

Python is managed by `uv`; Java and Maven via SDKMAN (Java `26-amzn` in the
base image). Keep installers in their dedicated `*_setup.sh` scripts rather than
inlining them in the Dockerfile.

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
- The Java app registers a JVM shutdown hook that flushes OTEL (`otel.close()`).
- The Go app uses `signal.NotifyContext(SIGINT, SIGTERM)` with `errgroup`-owned
  HTTP health (`8085`), metrics (`9400`), gRPC (`50051`), RabbitMQ consumer,
  Ring discovery watcher and FD metrics; it shuts HTTP servers down, drains
  gRPC with a 10s `GracefulStop` then `Stop`, closes MQTT and RabbitMQ,
  flushes/closes Sentry and shuts down OTel before `main` returns.

Graceful shutdown is mandatory in every runtime — signal handling and
resource teardown must be wired so a container stop does not drop in-flight
work or telemetry.