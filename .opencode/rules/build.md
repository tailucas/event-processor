---
globs:
  - "Makefile"
  - "pyproject.toml"
  - "uv.lock"
  - "Dockerfile"
  - "*_setup.sh"
---

# event-processor Build System (Python + Go)

event-processor builds its Python web/config app and its Go event processor from
a single `Makefile`. The Makefile is a **build graph**, not a list of commands:
artifacts are modeled as real file targets so repeated invocations skip work that
is already up to date.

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
- **Failure safety.** `.DELETE_ON_ERROR` deletes the partial output of a
  failed recipe, so a stale artifact can never look up-to-date.
- **Ordered prerequisites.** `make run` resolves `data/` → `build` → `.env`
  in order before starting the container. Prerequisite order is only
  guaranteed for serial builds — **do not use `make -j`**.
- **Inlined preconditions.** Tool checks (`docker`, `uv`) and environment checks
  (a running 1Password Connect container) fail fast with clear messages before
  any work is done.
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

## 3. Go (`go/`, Go modules)

- The Go module lives in `go/` (`module github.com/tailucas/event-processor`,
  `go 1.26.3` to match the base image) and provides the gRPC `EventProcessor`
  service used by the Python side-car.
- Build with `make go` (`cd go && go build ./...`); run tests with `make test`
  (`cd go && go vet ./... && go test ./...`). CI also runs `gofmt -l .` and
  `go test -count=1 ./...`.
- `Dockerfile` has a `gobuilder` stage and a runtime stage, both on
  `ghcr.io/tailucas/base-app:${BASE_TAG}` with the `python-golang` variant. It
  copies the Go binary to `/opt/app/event-processor`.
- Keep generated protobuf code under `go/internal/grpc/gen/`; regenerate it
  from `go/internal/grpc/proto/event_processor.proto`.
- Prefer `context.Context`, `io`, `encoding/json`, `net/http` and explicit
  error returns over exception-style `panic` flow.

## 4. Setup scripts

The Dockerfile runs only `python_setup.sh` (inherited from the
`ghcr.io/tailucas/base-app` `python-golang` base image); Go comes from that base
variant too. Keep toolchain installs in the dedicated setup scripts rather than
inlining them in the Dockerfile.

## Base image pinning

`Dockerfile` reads `FROM ghcr.io/tailucas/base-app:${BASE_TAG}` with
`ARG BASE_TAG=python-golang`, so a bare `docker build` gets the Python + Go
toolchain. CI and `make build` pass the tag from `.base-app-tag`, which makes a
rebuild reproducible: bump that file deliberately to take a new base image, and
roll a bad one back by restoring the previous line. The base publishes per-runtime
variants (`python`, `python-golang`, `golang`) as `:<variant>` and an immutable
`:<variant>-<commit sha>` (this project pins `:<python-golang>-<commit sha>`),
and the package is public, so no registry credential is involved.
