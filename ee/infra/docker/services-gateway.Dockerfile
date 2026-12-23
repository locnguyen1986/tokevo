ARG VERSION_TAG=dev

FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS builder
ARG VERSION_TAG
ENV GOWORK=off

WORKDIR /src/services

COPY tokevo-services/services/contract ./contract
COPY tokevo-services/services/gateway ./gateway
RUN cd gateway && go mod download

RUN cd gateway && CGO_ENABLED=0 GOOS=linux go build \
    -o /out/gateway ./cmd/gateway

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
RUN mkdir -p /app/.cache && chown appuser:appuser /app/.cache
COPY --from=builder /out/gateway /app/gateway
USER appuser
ENTRYPOINT ["/app/gateway"]
