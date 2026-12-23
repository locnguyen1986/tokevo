# syntax=docker/dockerfile:1.7-labs
# Build context is the monorepo root (see ee/infra/docker/compose.yml).

# Compose/dev proxy to the standalone docs server. Staging bundles the same
# static export as production; BuildKit skips the unused docs stage.
ARG DOCS_MODE=proxy

FROM alpine:3.23 AS docs-proxy
RUN mkdir /out
COPY tokevo-web/nginx-docs-proxy.conf /docs.conf

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS docs-static
RUN corepack enable
WORKDIR /repo
COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./
# Keep this manifest list aligned with the web deps stage below; each filtered
# install needs the same workspace graph, but a different dependency subset.
COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./
RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/docs... --ignore-scripts
COPY tokevo-docs tokevo-docs
ARG NEXT_PUBLIC_MAIN_SITE_URL=http://localhost:3001
ENV NEXT_PUBLIC_MAIN_SITE_URL=$NEXT_PUBLIC_MAIN_SITE_URL
RUN BUILD_MODE=export pnpm --filter @tokevo/docs run build && \
    mv tokevo-docs/out /out
COPY tokevo-web/nginx-docs-static.conf /docs.conf

FROM docs-${DOCS_MODE} AS docs

# ─── deps: resolve workspace dependencies with pnpm ────────────────────────────
FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps

# Enable corepack so the pinned pnpm version (package.json#packageManager) is used.
RUN corepack enable

WORKDIR /repo

# Root-level workspace manifests + lockfile + npmrc.
COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./

# Per-workspace package.json files (pnpm needs them to validate the workspace graph
# even when we only filter-install one package).
# All workspace package.json files (preserves directory structure via --parents).
# packages/* auto-extends for new workspace packages; the two app dirs are explicit.
COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./

# Source for any workspace packages that get *injected* (not symlinked) into a
# consumer app. `inject-workspace-packages=true` makes pnpm snapshot the package
# contents at install time, so the snapshot must include `src/` — otherwise
# the injected copy is missing every exports-field target and resolution fails
# in the build stage. tokevo-web currently gets a direct symlink (its React
# peers satisfy @tokevo/ui's peer-dep set) so the symptom is invisible here, but
# the dependency is the same so we keep the Dockerfile shape symmetric with the
# other app Dockerfiles that build against @tokevo/ui.
COPY packages/ui/src packages/ui/src/
# @tokevo/analytics (the shared usage-analytics kit) is injected the same way.
COPY packages/analytics/src packages/analytics/src/
COPY packages/session/src packages/session/src/

# BuildKit cache mount keeps pnpm's content-addressed store warm across builds.
RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/web...

# ─── build: produce the Vite static output ────────────────────────────────────
FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build

RUN corepack enable
WORKDIR /repo

# Bring forward the installed deps from the deps stage.
COPY --from=deps /repo /repo

# Now copy the actual source code.
COPY tokevo-web tokevo-web

ARG TOKEVO_API_BASE_URL
ARG ENVIRONMENT
# Card-entry adapter (decision D2) and the checkout-origin allow-list. All three
# are Vite defines read at build time; an unset TOKEVO_STRIPE_ADAPTER builds
# the real Stripe.js adapter, and the stub is compiled in only when it is
# literally "stub" (the billing-dev compose overlay does that).
ARG TOKEVO_STRIPE_ADAPTER
ARG TOKEVO_FAKESTRIPE_URL
ARG TOKEVO_FAKEAIRWALLEX_URL
ARG TOKEVO_CHECKOUT_ORIGINS
ENV TOKEVO_API_BASE_URL=$TOKEVO_API_BASE_URL
ENV ENVIRONMENT=$ENVIRONMENT
# Optional: where the served install.sh / install.ps1 fetch the CLI from
# (default: the latest GitHub Release of the open-source repository).
ARG TOKEVO_INSTALLER_RELEASES_URL
ENV TOKEVO_INSTALLER_RELEASES_URL=$TOKEVO_INSTALLER_RELEASES_URL
ENV TOKEVO_STRIPE_ADAPTER=$TOKEVO_STRIPE_ADAPTER
ENV TOKEVO_FAKESTRIPE_URL=$TOKEVO_FAKESTRIPE_URL
ENV TOKEVO_FAKEAIRWALLEX_URL=$TOKEVO_FAKEAIRWALLEX_URL
ENV TOKEVO_CHECKOUT_ORIGINS=$TOKEVO_CHECKOUT_ORIGINS

WORKDIR /repo/tokevo-web

RUN rm -rf dist && \
    find . -maxdepth 1 -name '*.tsbuildinfo' -delete && \
    pnpm run build

# ─── runner: nginx serves the static output (unchanged from npm-era image) ────
FROM nginx:alpine AS runner

COPY tokevo-web/nginx.conf /etc/nginx/nginx.conf
COPY tokevo-web/security-headers.conf /etc/nginx/security-headers.conf
COPY --from=docs /docs.conf /etc/nginx/tokevo-docs.conf
COPY --from=docs /out /usr/share/nginx/html/docs
COPY --from=build /repo/tokevo-web/dist /usr/share/nginx/html

# Run as the unprivileged nginx user: it listens above 1024 and only needs to
# write its pid, cache and (admin) rendered config.
RUN touch /var/run/nginx.pid \
 && chown -R nginx:nginx /var/run/nginx.pid /var/cache/nginx /etc/nginx
USER nginx

HEALTHCHECK --interval=30s --timeout=10s --retries=3 --start-period=40s \
  CMD wget -q --spider http://127.0.0.1:3001/health || exit 1

EXPOSE 3001

CMD ["nginx", "-g", "daemon off;"]
