# Dev-only image for one stand-in program of compose.dev.yml. Never published.
# SOURCE is the Go module's folder, PACKAGE the program inside it.
# Builder pinned by tag and multi-arch index digest to a supported, patched Go
# release. Keep it equal to the `toolchain` line of the module go.mod files and
# move both together.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS builder
ARG SOURCE
ARG PACKAGE=.
ENV GOWORK=off
WORKDIR /src
COPY ${SOURCE} ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/stand-in ${PACKAGE}

FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --home /app --no-create-home --uid 10001 appuser
WORKDIR /app
COPY --from=builder /out/stand-in /app/stand-in
USER appuser
ENTRYPOINT ["/app/stand-in"]
