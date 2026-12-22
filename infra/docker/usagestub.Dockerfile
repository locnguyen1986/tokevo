# Dev-only image for tests/cmd/usagestub — a deterministic OpenAI-shaped
# upstream (fixed token usage, one always-failing model) so a local stack can
# run PRICED inference through the credit gate without a real provider key.
# Built by the `demo` profile of compose.yml (Lite), and in the full version by
# demo-upstream.yml and compose.billing-dev.yml; never published.
# Builder pinned by tag and multi-arch index digest to a supported, patched Go
# release. Keep it equal to the `toolchain` line of the module go.mod files and
# move both together.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS builder
ENV GOWORK=off
WORKDIR /src/tests
COPY tokevo-services/tests/go.mod tokevo-services/tests/go.sum ./
RUN go mod download
COPY tokevo-services/tests/cmd/usagestub ./cmd/usagestub
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/usagestub ./cmd/usagestub

FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --home /app --no-create-home --uid 10001 appuser
WORKDIR /app
COPY --from=builder /out/usagestub /app/usagestub
USER appuser
ENTRYPOINT ["/app/usagestub"]
