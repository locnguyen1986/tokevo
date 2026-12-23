# syntax=docker/dockerfile:1.7-labs

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps

RUN corepack enable

WORKDIR /repo

COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./

COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./

RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \
    pnpm install --frozen-lockfile --filter @tokevo/docs... --ignore-scripts

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build

RUN corepack enable
WORKDIR /repo

COPY --from=deps /repo /repo

COPY tokevo-docs tokevo-docs

ARG NEXT_PUBLIC_MAIN_SITE_URL=http://localhost:3001
ENV NEXT_PUBLIC_MAIN_SITE_URL=$NEXT_PUBLIC_MAIN_SITE_URL
ENV BUILD_MODE=standalone

RUN pnpm --filter @tokevo/docs run build

FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS runner

WORKDIR /app
ENV NODE_ENV=production

COPY --from=build /repo/tokevo-docs/.next/standalone ./
COPY --from=build /repo/tokevo-docs/.next/static ./tokevo-docs/.next/static
COPY --from=build /repo/tokevo-docs/public ./tokevo-docs/public

USER node

HEALTHCHECK --interval=10s --timeout=5s --retries=3 --start-period=10s \
  CMD node -e "fetch('http://127.0.0.1:3000/docs/').then(r=>{if(!r.ok)throw r.status}).catch(()=>process.exit(1))"

EXPOSE 3000

ENV PORT=3000
ENV HOSTNAME="0.0.0.0"

CMD ["node", "tokevo-docs/server.js"]
