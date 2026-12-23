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
