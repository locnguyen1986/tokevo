# Dev-only image for ee/devtools/fakeairwallex — the Airwallex stand-in a local
# stack points its TEST-BAND billing service at (env demo). Never published to a
# registry and never referenced by a deployment compose file;
# compose.billing-dev.yml is its only consumer.
# Builder pinned by tag and multi-arch index digest to a supported, patched Go
# release. Keep it equal to the `toolchain` line of the module go.mod files and
# move both together.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS builder
ENV GOWORK=off
WORKDIR /src
COPY ee/devtools/fakeairwallex ./fakeairwallex
RUN cd fakeairwallex && CGO_ENABLED=0 GOOS=linux go build -o /out/fakeairwallex .

FROM debian:bookworm-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --home /app --no-create-home --uid 10001 appuser
WORKDIR /app
COPY --from=builder /out/fakeairwallex /app/fakeairwallex
USER appuser
ENTRYPOINT ["/app/fakeairwallex"]
