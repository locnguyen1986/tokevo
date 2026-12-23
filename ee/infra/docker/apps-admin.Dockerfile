# syntax=docker/dockerfile:1.7-labs

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps

RUN corepack enable

WORKDIR /repo

COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./

COPY --parents tokevo-admin/package.json tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./

COPY packages/ui/src packages/ui/src/
COPY packages/analytics/src packages/analytics/src/
COPY packages/session/src packages/session/src/

RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/admin...

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build

RUN corepack enable
WORKDIR /repo

COPY --from=deps /repo /repo

COPY tokevo-admin tokevo-admin

ARG TOKEVO_API_BASE_URL
ARG ENVIRONMENT
ENV TOKEVO_API_BASE_URL=$TOKEVO_API_BASE_URL
ENV ENVIRONMENT=$ENVIRONMENT

WORKDIR /repo/tokevo-admin

RUN rm -rf dist && \
    find . -maxdepth 1 -name '*.tsbuildinfo' -delete && \
    pnpm run build

FROM nginx:alpine AS runner

ENV NGINX_ENVSUBST_OUTPUT_DIR=/etc/nginx
ENV NGINX_ENVSUBST_FILTER=^TOKEVO_

ENV TOKEVO_BACKEND=http://tokevo-gateway:8080

COPY tokevo-admin/nginx.conf.template /etc/nginx/templates/nginx.conf.template
COPY tokevo-admin/security-headers.conf /etc/nginx/security-headers.conf
COPY --from=build /repo/tokevo-admin/dist /usr/share/nginx/html

RUN touch /var/run/nginx.pid \
 && chown -R nginx:nginx /var/run/nginx.pid /var/cache/nginx /etc/nginx
USER nginx

HEALTHCHECK --interval=30s --timeout=10s --retries=3 --start-period=40s \
  CMD wget -q --spider http://127.0.0.1:3003/health || exit 1

EXPOSE 3003

CMD ["nginx", "-g", "daemon off;"]
