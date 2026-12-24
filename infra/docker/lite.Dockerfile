# syntax=docker/dockerfile:1.7-labs
#
# Tokevo Lite: one image with the gateway, core, auth and billing services,
# the customer app, the platform console and the docs, run by the tokevo-lite
# launcher. It needs only a PostgreSQL database. Billing runs only when
# TOKEVO_LITE_BILLING is true.
#
#   docker build -f infra/docker/lite.Dockerfile -t tokevo-lite .
#
# Build context is the monorepo root. See docs/deployment.md#tokevo-lite.

ARG VERSION_TAG=dev

# ─── Go: the services, the local-user command and the launcher ──────────
# Builder pinned like the per-service images; keep it equal to the toolchain
# line of the module go.mod files.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS go
ARG VERSION_TAG
ENV GOWORK=off CGO_ENABLED=0 GOOS=linux
WORKDIR /src/tokevo-services/services
COPY tokevo-services/services/contract ./contract
COPY tokevo-services/services/tools ./tools
COPY tokevo-services/services/gateway ./gateway
COPY tokevo-services/services/core ./core
COPY tokevo-services/services/auth ./auth
COPY tokevo-services/services/lite ./lite
COPY ee/services/billing /src/ee/services/billing
RUN --mount=type=cache,target=/root/go/pkg/mod \
    cd gateway && go mod download && cd ../core && go mod download && cd ../auth && go mod download && cd /src/ee/services/billing && go mod download
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    mkdir -p /out && \
    (cd gateway && go build -o /out/gateway ./cmd/gateway) && \
    (cd core && go build -ldflags="-X tokevo/core/internal/config.Version=${VERSION_TAG}" -o /out/core ./cmd/core) && \
    (cd auth && go build -o /out/auth ./cmd/auth) && \
    (cd /src/ee/services/billing && go build -o /out/billing ./cmd/billing) && \
    (cd lite && go build -o /out/tokevo-lite ./cmd/tokevo-lite)

# ─── Node: dependencies for the customer app, the console and the docs ───────
FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps
RUN corepack enable
WORKDIR /repo
COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./
COPY --parents tokevo-admin/package.json tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./
COPY packages/ui/src packages/ui/src/
COPY packages/analytics/src packages/analytics/src/
COPY packages/session/src packages/session/src/
RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/web... --filter @tokevo/admin...
# The docs postinstall needs the docs sources; like the web image, install its
# dependencies without scripts and let the build generate what it needs.
RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/web... --filter @tokevo/admin... --filter @tokevo/docs... --ignore-scripts

# Both apps call the API on their own origin ("/"): the launcher forwards
# /v1, /auth and /api to the gateway on each port, so no CORS is involved and
# one image serves any domain.
FROM deps AS web
COPY tokevo-web tokevo-web
ENV TOKEVO_API_BASE_URL=/
RUN cd tokevo-web && rm -rf dist && pnpm run build

FROM deps AS admin
COPY tokevo-admin tokevo-admin
ENV TOKEVO_API_BASE_URL=/
RUN cd tokevo-admin && rm -rf dist && pnpm run build

FROM deps AS docs
COPY tokevo-docs tokevo-docs
# The docs site's canonical origin (page metadata and links back to the app).
# It must be absolute; pass --build-arg NEXT_PUBLIC_MAIN_SITE_URL=https://your.domain
# for a deployment that is not on localhost.
ARG NEXT_PUBLIC_MAIN_SITE_URL=http://localhost:8080
ENV NEXT_PUBLIC_MAIN_SITE_URL=$NEXT_PUBLIC_MAIN_SITE_URL
RUN BUILD_MODE=export pnpm --filter @tokevo/docs run build && mv tokevo-docs/out /out

# ─── Runtime ─────────────────────────────────────────────────────────────────
FROM debian:bookworm-slim
ARG VERSION_TAG
ENV TOKEVO_IMAGE_VERSION=${VERSION_TAG}
RUN apt-get update && \
    apt-get install -y --no-install-recommends ca-certificates curl && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --home /app --no-create-home --uid 10001 appuser && \
    mkdir -p /app/.cache /data && chown appuser:appuser /app/.cache /data
WORKDIR /app
COPY --from=go /out/ /app/
# Core reads its migrations and API description relative to /app.
COPY --from=go /src/tokevo-services/services/core/migrations /app/migrations
COPY --from=go /src/tokevo-services/services/core/swagger /app/docs/swagger
COPY --from=web /repo/tokevo-web/dist /app/web
COPY --from=admin /repo/tokevo-admin/dist /app/admin
COPY --from=docs /out /app/public-docs
RUN ln -s /app/tokevo-lite /usr/local/bin/tokevo-lite

USER appuser
VOLUME ["/data"]
EXPOSE 8080 8081
ENV TOKEVO_LITE_DATA_DIR=/data TOKEVO_LITE_BIN_DIR=/app
HEALTHCHECK --interval=15s --timeout=5s --start-period=120s --retries=5 \
    CMD curl -fsS "http://127.0.0.1:${TOKEVO_LITE_WEB_PORT:-8080}/healthz" >/dev/null || exit 1
ENTRYPOINT ["/app/tokevo-lite"]
