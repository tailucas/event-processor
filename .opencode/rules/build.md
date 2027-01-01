---
globs:
  - "Makefile"
  - "pyproject.toml"
  - "uv.lock"
  - "pom.xml"
  - "rules.xml"
  - "Dockerfile"
  - "*_setup.sh"
---

# event-processor Build System (Python + Java + Go)

event-processor builds its Python web/config app, its Spring Boot Java app and its
Go event processor from a single `Makefile`. The Makefile is a **build graph**, not a list of
commands: artifacts are modeled as real file targets so repeated invocations skip
work that is already up to date.

## 1. Makefile conventions

- **Self-documenting.** `make` with no arguments (or `make help`) lists every
  target with a one-line description extracted from the `##` comment on the
  same line. Add a `##` comment to every new target.
- **Incremental builds via real file targets.** Generated artifacts are file
  targets that rebuild only when missing or when their inputs change:
  - `.env` depends on `base.env` only, and is produced by `dot_env` (from
    `tailucas-pylib`, via `uvx`): it merges the 1Password item over those
    defaults, refuses duplicate keys, and writes atomically at `0600`. A
    failure leaves the previous file untouched.
  - `.venv` depends on `pyproject.toml` and `uv.lock`.
  - `target/app-0.1.0.jar` depends on `pom.xml` and all `*.java` under `src/`
    (`JAVA_SOURCES`); it is the Spring Boot executable jar.
- **Failure safety.** `.DELETE_ON_ERROR` deletes the partial output of a
  failed recipe, so a stale artifact can never look up-to-date.
- **Ordered prerequisites.** `make run` resolves `data/` → `build` → `.env`
  in order before starting the container. Prerequisite order is only
  guaranteed for serial builds — **do not use `make -j`**.
- **Inlined preconditions.** Tool checks (`docker`, `uv`, `java`/`javac`/`mvn`)
  and environment checks (a running 1Password Connect container) fail fast with
  clear messages before any work is done.
- **Host vs. container awareness.** `make dev`, `dev-build`, and `dev-up`
  manage the VS Code dev container and are guarded by `make check`, which
  refuses to run *inside* the container. All other targets work identically on
  the host or in the dev container via Docker-outside-of-Docker.
- **Parameterized ownership.** `data/` is owned by `USER_ID:GROUP_ID`
  (default `999:999`); override per invocation, e.g.
  `make datadir USER_ID=1000 GROUP_ID=1000`.

## 2. Python (`pyproject.toml`, `uv`)

- Dependencies are managed with **uv**; `pyproject.toml` + `uv.lock` are the
  source of truth. Runtime dependencies include the `tailucas-pylib[...]`
  extras and the gRPC client libraries (`grpcio`, `protobuf`) used by
  `app/grpc_client.py` — never vendor copies of shared-library code.
- **Dependency groups** separate runtime from dev (`[dependency-groups] dev`:
  `ruff`, `mypy`, `pytest`). The production image sets `UV_NO_DEFAULT_GROUPS=1`
  so `uv sync` installs main dependencies only.
- **Entry-point scripts** (`[project.scripts]`) expose the pylib CLI tools:
  `cred_tool`, `config_interpol`, `yaml_interpol`. These are invoked via
  `uv run --frozen --no-sync <tool>` inside the container.
- Lint with `make lint` (`ruff check app/` + `mypy app/`) before considering
  work done.

## 3. Java (`pom.xml`, Maven)

- The Java half is **Spring Boot 4** (`spring-boot-starter-parent`) with entry point
  `tailucas.app.EventProcessor` (`project.mainclass`). The build produces the
  executable Spring Boot jar `target/app-0.1.0.jar`; `Dockerfile` copies it to
  `/opt/app/app.jar`. `app_entrypoint.sh` selects `japp` (`java -jar app.jar`)
  when `USE_GO_APP=false` and `gobin` (`/opt/app/event-processor`) when
  `USE_GO_APP=true`.
- **Version properties.** Every dependency/plugin version is a `pom.xml`
  property (e.g. `log4j.version`, `opentelemetry.version`), never a literal.
- **Upgrade workflow** uses `versions-maven-plugin` with `rules.xml`
  (ignores pre-release versions). Check with
  `mvn versions:display-dependency-updates versions:display-plugin-updates`;
  apply with `mvn versions:update-properties`.
- **Dependency analysis** (`maven-dependency-plugin` `analyze-only` with
  `failOnWarning=true`) runs on `verify`; runtime-wired OTEL artifacts are
  whitelisted in `ignoredUnusedDeclaredDependencies`.
- `maven.compiler.release` and the Dockerfile's SDKMAN Java version must stay
  in sync (currently `26`).

## 4. Go (`go/`, Go modules)

- The Go module lives in `go/` (`module github.com/tailucas/event-processor`,
  `go 1.26.3` to match the base image) and provides the gRPC
  `EventProcessor` service used by the Python side-car.
- Build and test with `make go` (`cd go && go build ./... && go test ./...`).
  CI runs `gofmt -l .`, `go vet ./...` and `go test -count=1 ./...`.
- `Dockerfile` builds the Java jar and the Go binary in separate stages and
  copies both to `/opt/app/app.jar` and `/opt/app/event-processor`. The default
  image setting is `USE_GO_APP=false`; the deployed `.env` can set it to
  `true`.
- Keep generated protobuf code under `go/internal/grpc/gen/`; regenerate it
  from `go/internal/grpc/proto/event_processor.proto`.
- Prefer `context.Context`, `io`, `encoding/json`, `net/http` and explicit
  error returns over Java-style exceptions/panics.

## 5. Setup scripts

The Dockerfile runs `java_setup.sh` for the Maven build and `python_setup.sh`
(inherited from the `ghcr.io/tailucas/base-app` base image) for the Python
environment. Keep toolchain installs in these scripts rather than inlining them
in the Dockerfile; `java_setup.sh` uses `--no-transfer-progress` always and
adds `-q` under `GITHUB_ACTIONS` for CI builds. Docker does not inherit the
runner environment, so the builder stage declares `ARG GITHUB_ACTIONS` and
`ci.yml` passes `GITHUB_ACTIONS=true` as a build arg.

## Base image pinning

`Dockerfile` reads `FROM ghcr.io/tailucas/base-app:${BASE_TAG}` with
`ARG BASE_TAG=latest`, so a local `make build` needs no ceremony. CI passes the
tag from `.base-app-tag` (the same value `make build` uses), which makes a rebuild
reproducible: bump that file deliberately to take a new base image, and roll a bad
one back by restoring the previous line. The base publishes `:latest` plus an
immutable `:<commit sha>`, and the package is public, so no registry credential is
involved.
