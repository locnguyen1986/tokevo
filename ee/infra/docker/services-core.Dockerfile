ARG VERSION_TAG=dev

FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS builder
ARG VERSION_TAG
ENV GOWORK=off

WORKDIR /src/services

COPY tokevo-services/services/contract ./contract
COPY tokevo-services/services/tools ./tools
COPY tokevo-services/services/core ./core
RUN cd core && go mod download

RUN cd core && CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-X tokevo/core/internal/config.Version=${VERSION_TAG}" \
    -o /out/core ./cmd/core

FROM debian:bookworm-slim
ARG TOKEVO_SETTINGS_PROFILE=
ARG VERSION_TAG
ENV TOKEVO_SETTINGS_PROFILE=${TOKEVO_SETTINGS_PROFILE}
ENV TOKEVO_IMAGE_VERSION=${VERSION_TAG}

RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --home /app --no-create-home --uid 10001 appuser
WORKDIR /app
RUN mkdir -p /app/.cache /app/data/usage-journal && \
    chown appuser:appuser /app/.cache /app/data/usage-journal
COPY --from=builder /out/core /app/core
COPY --from=builder /src/services/core/migrations /app/migrations
COPY --from=builder /src/services/core/swagger /app/docs/swagger
USER appuser
ENTRYPOINT ["/app/core"]
