ARG VERSION_TAG=dev

# Builder pinned by tag and multi-arch index digest to a supported, patched Go
# release. Keep it equal to the `toolchain` line of the module go.mod files and
# move both together.
FROM golang:1.26.11-bookworm@sha256:dc40a13b61304647ed7e5d581d246b86413dfc29d63c6d018310feb93cd98fc0 AS builder
ARG VERSION_TAG
# Force module mode so a leaked tokevo-services/services/go.work from the build context
# can't pull in absent workspace modules.
ENV GOWORK=off

WORKDIR /src/services

# Copy the three peer modules. No go.work needed — core/go.mod carries
# `replace tokevo/contract => ../contract`, so the cross-module dep
# resolves by filesystem path inside the build context.
# (tokevo-services/services/go.work is gitignored anyway.)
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
