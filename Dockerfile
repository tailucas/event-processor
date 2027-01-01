# The base image is pinned by CI through BASE_TAG (see .base-app-tag);
# a bare `docker build` defaults to the python-golang variant.
ARG BASE_TAG=python-golang
FROM ghcr.io/tailucas/base-app:${BASE_TAG} AS gobuilder
# Go is installed in the base image.
WORKDIR /src
COPY go ./go
RUN cd go && go build -o /tmp/event-processor ./cmd/event-processor

###############################################################################

FROM ghcr.io/tailucas/base-app:${BASE_TAG}
# production image: uv installs main dependencies only (ignore default dependency groups)
ENV UV_NO_DEFAULT_GROUPS=1
# for system/site packages
USER root
ARG DEBIAN_FRONTEND=noninteractive
# system setup
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        html-xml-utils \
        sqlite3 \
        wget \
    && rm -rf /var/lib/apt/lists/*
# generate correct locales
ARG LANG
ARG LANGUAGE
RUN locale-gen ${LANGUAGE} \
    && locale-gen ${LANG} \
    && update-locale \
    && locale -a
# user scripts
COPY backup_db.sh .
# cron jobs
RUN rm -f ./config/cron/base_job
COPY config/cron/backup_db ./config/cron/
# apply override
RUN "${APP_DIR}/app_setup.sh"
# Python dependency files + source (grouped: uv sync builds from source, needs app/)
COPY --chown=app:app .python-version pyproject.toml uv.lock ./
COPY --chown=app:app app ./app
# switch to run user now because uv does not use the environment to infer
USER app
RUN "${APP_DIR}/python_setup.sh"
# Go event processor binary
COPY --from=gobuilder --chmod=755 /tmp/event-processor /opt/app/event-processor

# fast assets: override configuration, templates, entrypoint (no RUN, cheap to invalidate)
COPY --chown=app:app config/app.conf ./config/app.conf
COPY --chown=app:app static ./static
COPY --chown=app:app templates ./templates
COPY --chown=app:app app_entrypoint.sh .
# The python-golang runtime image has no Java toolchain or jar; the Go core is
# the only event processor present. Legacy Java assets remain in the repo only.
ENV USE_GO_APP=true
ENV RUN_JAVA_APP=false
ENV RUN_GO_APP=false
ENV RUN_GO_BINARY=false
# example HTTP backend
# EXPOSE 8080
# gRPC interface
EXPOSE 50051
CMD ["/opt/app/entrypoint.sh"]
