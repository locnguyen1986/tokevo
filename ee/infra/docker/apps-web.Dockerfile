# syntax=docker/dockerfile:1.7-labs

ARG DOCS_MODE=proxy

FROM alpine:3.23 AS docs-proxy
RUN mkdir /out
COPY tokevo-web/nginx-docs-proxy.conf /docs.conf

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS docs-static
RUN corepack enable
WORKDIR /repo
COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./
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

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps

RUN corepack enable

WORKDIR /repo

COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./

COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./

COPY packages/ui/src packages/ui/src/
COPY packages/analytics/src packages/analytics/src/
COPY packages/session/src packages/session/src/

RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/web...

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build

RUN corepack enable
WORKDIR /repo

COPY --from=deps /repo /repo

COPY tokevo-web tokevo-web

ARG TOKEVO_API_BASE_URL
ARG ENVIRONMENT
ARG TOKEVO_STRIPE_ADAPTER
ARG TOKEVO_FAKESTRIPE_URL
ARG TOKEVO_FAKEAIRWALLEX_URL
ARG TOKEVO_CHECKOUT_ORIGINS
ENV TOKEVO_API_BASE_URL=$TOKEVO_API_BASE_URL
ENV ENVIRONMENT=$ENVIRONMENT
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

FROM nginx:alpine AS runner

COPY tokevo-web/nginx.conf /etc/nginx/nginx.conf
COPY tokevo-web/security-headers.conf /etc/nginx/security-headers.conf
COPY --from=docs /docs.conf /etc/nginx/tokevo-docs.conf
COPY --from=docs /out /usr/share/nginx/html/docs
COPY --from=build /repo/tokevo-web/dist /usr/share/nginx/html

RUN touch /var/run/nginx.pid \
 && chown -R nginx:nginx /var/run/nginx.pid /var/cache/nginx /etc/nginx
USER nginx

HEALTHCHECK --interval=30s --timeout=10s --retries=3 --start-period=40s \
  CMD wget -q --spider http://127.0.0.1:3001/health || exit 1

EXPOSE 3001

CMD ["nginx", "-g", "daemon off;"]
