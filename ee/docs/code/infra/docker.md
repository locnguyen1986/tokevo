# ee/infra/docker

## Makefile

Tokevo Docker / Compose Makefile.

Owns the docker-compose lifecycle for the tokevo stack: image builds, up /down/restart/logs per profile, reload variants, health checks, and the compose-based database operations.

Invoke from anywhere via `make -C ee/infra/docker <target>` or from the repo root via the namespaced `tokevo-*` targets in the root Makefile.

Common targets:

```text
make start             - First run: setup, build, infra, migrate, seed, then every service
make onboard / doctor  - Provider, pricing, key and smoke test / diagnose (scripts/onboard)
make build-all         - Build all images (full + web profiles)
make up-full           - Start services (COMPOSE_PROFILES, from .env or the command line)
make reload            - Rebuild and recreate containers
make restart / logs    - Restart containers / follow their logs
make down / down-clean - Stop containers (optionally remove volumes)
make health-check
make up-billing-dev    - Start with local stand-ins for payments, providers and mail
make db-{reset,console,backup,restore}
```

reload, restart and logs act on every service, or on the ones named in S:

```text
make reload S=web
make logs S="tokevo-gateway tokevo-core tokevo-auth"
```

The docs site is built from tokevo-docs (see apps-docs.Dockerfile).

- `COMPOSE_BILLING_DEV = $(COMPOSE) -f compose.dev.yml`: Plus the local stand-ins for payments, providers and mail.
- `DOCKER_BUILDKIT          ?= 1`: BuildKit is required for additional_contexts in compose builds.

FIRST RUN — start, onboard, doctor (ee/docs/onboarding.md)

`start` is the whole bring-up in one target: setup, port/.env preflight, image build, infra + migrations + dev seed (up-dev), then every service in the profiles. COMPOSE_PROFILES defaults to api,web,admin,demo (the demo upstream is a small stub); export it to choose your own. `onboard` and `doctor` run scripts/onboard/onboard.py against this project.

- `up-dev: ## Fresh-DB-safe bring-up: infra -> migrate -> seed -> restart auth + core`: Ordering matters here. seed-dev-service-token.sh INSERTs into tokevo_auth.organizations, which does not exist until a service has run its migrations — so seeding before anything boots fails on a genuinely fresh database with:

  ```text
  ERROR:  relation "tokevo_auth.organizations" does not exist
  ```

  That table lives in the tokevo_auth schema, which is owned by tokevo-auth and created by its own boot migrations (always on, not gated by AUTO_MIGRATE). tokevo-core owns a different schema (llm_api) and only reads tokevo_auth, and its compose depends_on is api-db alone — so starting core by itself would never produce the table and the wait below would just time out. Start auth too.

  Hence: infra -> auth+core (migrate) -> wait -> seed -> recreate auth+core so they pick up the seeded organization and service token. The rest of a profile (gateway, billing, web) comes from up-full afterwards.
- `.PHONY: byok-dev-revoke byok-dev-reset`: Billing dev stack byokstub is Anthropic and OpenAI for an organization's own keys on the stand-in stack.
- `.PHONY: up-billing-dev down-billing-dev billing-dev-ps billing-dev-logs billing-dev-provision billing-dev-e...`: The whole money path on one machine with no outside account (compose.dev.yml). Requires the generated secrets in .env (`make -C ../../../tokevo-services setup`).
- `billing-dev-provision:`: Reads the caller's balance once through the gateway, which provisions the wallet (DISABLED) for the preview identity's active org. Needed under AUTHORITY before that org can use a paid model.
- `billing-dev-enroll:`: Moves one wallet's activation state by hand. There is no ops verb for this yet (E1 adds one); the runbook's staged enrolment is SQL today too.

  ```text
  make billing-dev-enroll ORG=org_8c21bec057b64e65 STATE=ENFORCED
  ```

  STATE ∈ DISABLED | SHADOW | ENFORCED. Bumps the epoch so cached activation entries in core are invalidated within 30 seconds. ORG and STATE are read as SHELL variables ($$ORG), never pasted into the recipe as Make text ($(ORG)). Make exports command-line variables to the recipe's environment, so the values arrive as data: a crafted ORG containing `$(...)` or backticks used to be substituted into the very echo/grep line that validated it and ran before the check could refuse it. They then reach psql as -v variables and the SQL quotes them with :'org' / :'state', so no part of either value is ever interpreted by a shell or by SQL.
- `billing-dev-seed-provider:`: Registers the usagestub container as a priced provider (idempotent) so a paid model exists for the 402 -> top-up -> 200 e2e. Prints the model's public id as TEST_BILLING_PAID_MODEL=... on its last line.
- `billing-dev-reset:`: Drops the billing schema so absolute-figure walks (payment-flows.sh) start from zero. Billing re-migrates on boot. Touches ONLY tokevo_billing.
- `billing-dev-default:`: Recreates billing with another DEFAULT payment provider (MP-5: the default is configuration, never inferred). The e2e provider matrix uses it to run the Airwallex half:  make billing-dev-default PROVIDER=airwallex   (then =stripe). Existing rows keep routing to the provider that created them (MP-4).
- `ONLY = $(if $(S),COMPOSE_PROFILES='*')`: Every profile is on for a named service, so S works whatever COMPOSE_PROFILES says.

DATABASE (via compose exec)

## apps-admin.Dockerfile

The platform-administrator console (its own origin). Build context is the monorepo root (see ee/infra/docker/compose.yml).

Deliberately a separate image from the customer app: the two have different audiences and different blast radii, and this one ships neither the chat surface nor the inference client.

- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps`: deps: resolve workspace dependencies with pnpm
- `RUN corepack enable`: Enable corepack so the pinned pnpm version (package.json#packageManager) is used.
- `COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./`: Root-level workspace manifests + lockfile + npmrc.
- `COPY --parents tokevo-admin/package.json tokevo-web/package.json tokevo-docs/package.json packages/*/packag...`: Per-workspace package.json files (pnpm needs them to validate the workspace graph even when we only filter-install one package). All workspace package.json files (preserves directory structure via --parents). packages/\* auto-extends for new workspace packages; the two app dirs are explicit.
- `COPY packages/ui/src packages/ui/src/`: Source for any workspace packages that get \*injected\* (not symlinked) into a consumer app. `inject-workspace-packages=true` makes pnpm snapshot the package contents at install time, so the snapshot must include `src/` — otherwise the injected copy is missing every exports-field target and resolution fails in the build stage. tokevo-admin currently gets a direct symlink (its React peers satisfy @tokevo/ui's peer-dep set) so the symptom is invisible here, but the dependency is the same so we keep the Dockerfile shape symmetric with the other app Dockerfiles that build against @tokevo/ui.
- `COPY packages/analytics/src packages/analytics/src/`: @tokevo/analytics (the shared usage-analytics kit) is injected the same way.
- `RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \`: BuildKit cache mount keeps pnpm's content-addressed store warm across builds.
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build`: build: produce the Vite static output
- `COPY --from=deps /repo /repo`: Bring forward the installed deps from the deps stage.
- `COPY tokevo-admin tokevo-admin`: Now copy the actual source code.
- `FROM nginx:alpine AS runner`: runner: nginx serves the static output (unchanged from npm-era image)
- `ENV NGINX_ENVSUBST_OUTPUT_DIR=/etc/nginx`: nginx.conf is a TEMPLATE, rendered by the base image's docker-entrypoint on every start: /etc/nginx/templates/\*.template -> the ENVSUBST output dir. Pointing the output dir at /etc/nginx makes it write /etc/nginx/nginx.conf. The FILTER restricts substitution to ^TOKEVO_ names, so nginx's own runtime variables ($host, $scheme, $uri, ...) survive envsubst untouched.
- `ENV TOKEVO_BACKEND=http://tokevo-gateway:8080`: Default upstream = the compose service name, so `docker compose --profile admin` behaves exactly as before. Kubernetes overrides it with the gateway's in-cluster Service (see your deployment manifests).
- `RUN touch /var/run/nginx.pid \`: Run as the unprivileged nginx user: it listens above 1024 and only needs to write its pid, cache and (admin) rendered config.

## apps-docs.Dockerfile

Build context is the monorepo root (see ee/infra/docker/compose.yml). Serves the standalone Next.js + Fumadocs docs app at /docs.

- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps`: deps: resolve workspace dependencies with pnpm
- `RUN corepack enable`: Enable corepack so the pinned pnpm version (package.json#packageManager) is used.
- `COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./`: Root-level workspace manifests + lockfile + npmrc.
- `COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./`: All workspace package.json files (preserves directory structure via --parents). pnpm needs them to validate the workspace graph even when filter-installing one.
- `RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \`: BuildKit cache mount keeps pnpm's content-addressed store warm across builds. --ignore-scripts: this stage only copies package.json (not source), so the fumadocs-mdx `postinstall` would fail — `source.config.ts` isn't here yet. The build stage's `next build` regenerates .source via the createMDX plugin, and esbuild/sharp ship their binaries through optional deps (no script needed).
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build`: build: produce the Next.js standalone output
- `COPY --from=deps /repo /repo`: Bring forward the installed deps from the deps stage.
- `COPY tokevo-docs tokevo-docs`: Now copy the actual source code.
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS runner`: runner: run the traced standalone server
- `COPY --from=build /repo/tokevo-docs/.next/standalone ./`: `outputFileTracingRoot` is the monorepo root, so the standalone bundle keeps the tokevo-docs/ path prefix and ships the workspace node_modules alongside it.
- `USER node`: The node image ships an unprivileged `node` user.

## apps-web.Dockerfile

Build context is the monorepo root (see ee/infra/docker/compose.yml).

- `ARG DOCS_MODE=proxy`: Compose/dev proxy to the standalone docs server. Staging bundles the same static export as production; BuildKit skips the unused docs stage.
- `COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./`: Keep this manifest list aligned with the web deps stage below; each filtered install needs the same workspace graph, but a different dependency subset.
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS deps`: deps: resolve workspace dependencies with pnpm
- `RUN corepack enable`: Enable corepack so the pinned pnpm version (package.json#packageManager) is used.
- `COPY pnpm-workspace.yaml pnpm-lock.yaml package.json .npmrc ./`: Root-level workspace manifests + lockfile + npmrc.
- `COPY --parents tokevo-web/package.json tokevo-docs/package.json packages/*/package.json ./`: Per-workspace package.json files (pnpm needs them to validate the workspace graph even when we only filter-install one package). All workspace package.json files (preserves directory structure via --parents). packages/\* auto-extends for new workspace packages; the two app dirs are explicit.
- `COPY packages/ui/src packages/ui/src/`: Source for any workspace packages that get \*injected\* (not symlinked) into a consumer app. `inject-workspace-packages=true` makes pnpm snapshot the package contents at install time, so the snapshot must include `src/` — otherwise the injected copy is missing every exports-field target and resolution fails in the build stage. tokevo-web currently gets a direct symlink (its React peers satisfy @tokevo/ui's peer-dep set) so the symptom is invisible here, but the dependency is the same so we keep the Dockerfile shape symmetric with the other app Dockerfiles that build against @tokevo/ui.
- `COPY packages/analytics/src packages/analytics/src/`: @tokevo/analytics (the shared usage-analytics kit) is injected the same way.
- `RUN --mount=type=cache,id=pnpm,target=/root/.local/share/pnpm/store \`: BuildKit cache mount keeps pnpm's content-addressed store warm across builds.
- `FROM node:22-slim@sha256:e9f565d32859f0cbfb52125eafe8be39390f24dac302dc3cdf566e8ba3ab21ee AS build`: build: produce the Vite static output
- `COPY --from=deps /repo /repo`: Bring forward the installed deps from the deps stage.
- `COPY tokevo-web tokevo-web`: Now copy the actual source code.
- `ARG TOKEVO_STRIPE_ADAPTER`: Card-entry adapter (decision D2) and the checkout-origin allow-list. All three are Vite defines read at build time; an unset TOKEVO_STRIPE_ADAPTER builds the real Stripe.js adapter, and the stub is compiled in only when it is literally "stub" (the billing-dev compose overlay does that).
- `ARG TOKEVO_INSTALLER_RELEASES_URL`: Optional: where the served install.sh / install.ps1 fetch the CLI from (default: the latest GitHub Release of the open-source repository).
- `FROM nginx:alpine AS runner`: runner: nginx serves the static output (unchanged from npm-era image)
- `RUN touch /var/run/nginx.pid \`: Run as the unprivileged nginx user: it listens above 1024 and only needs to write its pid, cache and (admin) rendered config.

## compose.dev.yml

- `volumes:`: Development overlay: local stand-ins, so nothing leaves this machine.

  ```text
  make -C ee/infra/docker up-billing-dev
  ```

  fakestripe and fakeairwallex take payments, byokstub is Anthropic and OpenAI for an organization's own keys, usagestub answers model calls, and mailpit receives the mail (http://localhost:8025). `--profile capture` adds MinIO buckets for data capture.

  Core runs at billing mode AUTHORITY: an organization with no wallet gets 503 on paid models until its balance is read once. TOKEVO_BILLING_MODE_DEV=SHADOW observes without charging; DISABLED turns billing off. See ee/docs/billing.md, "Development stack".

  Never deploy this file. Its secrets come from tokevo-services/.env and are required, not defaulted, and every port it publishes is loopback only: the stand-ins' control routes have no authentication and can credit a wallet.
- `- "127.0.0.1:${FAKESTRIPE_PORT:-12111}:12111"`: LOOPBACK ONLY. /_control/\* has no authentication (it forces sessions to succeed and mints signed webhooks that credit wallets), so the published port must not be reachable from the network on a shared or cloud dev box. Everything that needs it — the browser, the Go e2e, puppeteer — runs on this host; the services reach it by service name inside the network.
- `- "127.0.0.1:${FAKEAIRWALLEX_PORT:-12112}:12112"`: LOOPBACK ONLY, for the same reason as fakestripe's port: /_control/\* is unauthenticated and mints signed webhooks that credit wallets.
- `usagestub:`: "usagestub-mini" answers with fixed usage, "usagestub-error" always answers 500. `make billing-dev-seed-provider` registers and prices both.
- `TOKEVO_API_BASE_URL: ${WEB_API_BASE_URL:-http://localhost:${TOKEVO_GATEWAY_HTTP_PORT:-${GATEWAY_HTTP_PORT:-...`: NOT ${API_PUBLIC_URL}: .env ships that pointing at shared remote dev (api-dev.example.com), and it is baked into the bundle at BUILD time. Deferring to it here produced a page that renders from localhost and sends every call to remote dev — no error, just the wrong backend, and the browser e2e failing with "the Billing rail never appeared" while the local stack was perfectly healthy. This override exists to run against THIS stack, so the local gateway is the default and WEB_API_BASE_URL is the deliberate way to point it elsewhere.

## compose.keycloak.yml

Docker Compose override: real OAuth sign-in against a LOCAL Keycloak, with Tokevo's own email-and-password form, sign-in by emailed code, Google and Microsoft buttons, and a mail catcher for the account emails. No Keycloak, Google or Microsoft account is needed to run it.

```text
docker compose -f compose.yml -f compose.keycloak.yml --profile api --profile web up -d
(add it AFTER compose.dev.yml when both are listed: this file turns
preview mode back off)
```

What it starts and changes:

- keycloak    realm `tokevo` imported from keycloak/realm-tokevo.local.json. Browser URL http://localhost:8085 (admin console admin/admin); containers use http://keycloak:8080. Tokens always carry the browser issuer http://localhost:8085/realms/tokevo.
- realm `acme-idp` (keycloak/realm-acme-idp.local.json) plays a customer's corporate identity provider for organization single sign-on: users alice@acme.test, gina@globex.test and mallory@victim.test (password local-idp-password). Its OIDC client is tokevo-oidc / local-idp-oidc-secret, discovery http://keycloak:8080/realms/acme-idp/.well-known/openid-configuration; its SAML metadata is http://keycloak:8080/realms/acme-idp/protocol/saml/descriptor. Its SAML client id is the tokevo realm's issuer at the default KEYCLOAK_LOCAL_PORT (8085); rename it if you change the port.
- mailpit     catches every email. Read them at http://localhost:8025.
- tokevo-auth  validates Keycloak tokens and serves /auth/password/\*. ops@tokevo.local is a platform administrator once you create it through the sign-up form, and the tokevo.local domain counts as internal.
- tokevo-core  draws the Google and Microsoft buttons from /v1/auth-config and proxies the code exchange.

The email methods and self sign-up are switched on below as DEFAULTS. Once running, the platform console's Sign-in methods page overrides them live; its "Reset to deployment defaults" returns to what this file sets.

The Google and Microsoft buttons redirect to the real providers with placeholder client ids, so they reach the provider's page and stop there. Set KC_GOOGLE_CLIENT_ID / KC_GOOGLE_CLIENT_SECRET and KC_MICROSOFT_CLIENT_ID / KC_MICROSOFT_CLIENT_SECRET (with http://localhost:8085/realms/tokevo/broker/ \<alias>/endpoint as the provider's redirect URI) before the first start to complete them. The realm is imported once; `docker compose rm -sf keycloak` re-imports it.

Everything here is local-dev only: the service-client secret below is a placeholder, Keycloak runs in start-dev mode over HTTP, and TLS is off.

- `- ./keycloak/realm-acme-idp.local.json:/opt/keycloak/data/import/realm-acme-idp.json:ro`: A stand-in for a customer's corporate identity provider, for trying organization single sign-on (OIDC and SAML) without a real one.
- `test: ["CMD-SHELL", "exec 3<>/dev/tcp/127.0.0.1/9000 && printf 'GET /health/ready HTTP/1.1\\r\\nHost: local...`: The image ships no curl; probe the management port with bash.
- `TOKEVO_AUTH_INTERNAL_EMAIL: "${INTERNAL_EMAIL:-},tokevo.local"`: The local realm's test domain counts as internal, so accounts made here pass the internal-or-invited gate.
- `TOKEVO_AUTH_SSO_ALLOWED_PRIVATE_HOSTS: keycloak`: Organization SSO fetches provider metadata only from public addresses; the local stand-in IdP is this Keycloak, reached by its service name.
- `TOKEVO_AUTH_IDP_SYNC_ENABLED: ${TOKEVO_AUTH_IDP_SYNC_ENABLED:-true}`: Disabling or deleting a user in the realm suspends their Tokevo access (API keys included) within one interval; re-enabling restores it.
- `TOKEVO_AUTH_APPLICATIONS: ${TOKEVO_AUTH_APPLICATIONS:-example-app=example-app=Example app}`: The realm's example-app client (realm-tokevo.local.json) as a connected application: eligibility, directory tokens and delegations.

## compose.yml

- `volumes:`: The multi-container stack: every service, started by profile (infra, api, demo, web, admin, docs, monitoring, full). `make ee-start` runs it; compose.dev.yml adds local stand-ins for payment, provider and mail services.
- `name: ${TOKEVO_NETWORK_NAME:-tokevo_default}`: Pinned so a stack started with a different project name still shares one network. Set TOKEVO_NETWORK_NAME to run a second, isolated stack: two projects on one network hijack each other's `api-db` alias.
- `api-db:`: PostgreSQL database for Tokevo gateway/core
- `environment:`: Resolve the same explicit inputs used by service DSN interpolation. Backend credentials are never injected into the database container.
- `ports:`: Loopback only: host tools keep localhost:5432, other machines cannot reach the database. Widen POSTGRES_BIND_ADDR only on an isolated network and never with the local default credentials.
- `- "${POSTGRES_BIND_ADDR:-127.0.0.1}:${POSTGRES_HOST_PORT:-${POSTGRES_PORT:-5432}}:5432"`: POSTGRES_HOST_PORT moves only the published side. POSTGRES_PORT is also the port inside the service DSNs, so changing it breaks auth and core.
- `redis:`: Redis for core's shared caches. Core uses it when REDIS_URL, or a cache's own \*_REDIS_URL, is set.
- `environment:`: REDIS_PASSWORD, when set, is required by the server (requirepass) and is the same variable core's Redis client reads. Redis rewrites its process title, so the argument is not visible in host process listings. The wrapper hands off to the image entrypoint with redis-server first, so its /data ownership fix, umask and drop to the redis user still run.
- `ports:`: Loopback only, as for api-db; widen REDIS_BIND_ADDR only with a password on an isolated network.
- `test: ["CMD-SHELL", 'if [ -n "$$REDIS_PASSWORD" ]; then export REDISCLI_AUTH="$$REDIS_PASSWORD"; fi; redis-...`: The password reaches redis-cli through REDISCLI_AUTH, never argv.
- `tokevo-core:`: Tokevo Core service.

  Cluster-private business-logic service behind tokevo-gateway. Owns the llm_api schema and runs its migrations on boot when AUTO_MIGRATE=true.

  Port 8090 is the internal listener. There is no host port mapping — only gateway pods reach it (NetworkPolicy in K8s; docker network in compose).
- `TOKEVO_CORE_IMPERSONATION_SIGNING_SECRET: ${TOKEVO_CORE_IMPERSONATION_SIGNING_SECRET:-}`: Only for impersonation; must equal auth's JWT_SIGNING_SECRET, or every impersonated session answers 401.
- `TOKEVO_CORE_REDIS_URL: ${TOKEVO_CORE_REDIS_URL:-}`: Redis stays off unless TOKEVO_CORE_REDIS_URL is set (redis:6379 for the Compose service); the password is the one the server requires.
- `TOKEVO_CORE_CATALOG_SYNC_MODE: ${TOKEVO_CORE_CATALOG_SYNC_MODE:-${CATALOG_SYNC_MODE:-legacy}}`: What provider sync writes: legacy or inbox; read at startup.
- `TOKEVO_CORE_PRICE_SOURCE: ${TOKEVO_CORE_PRICE_SOURCE:-${PRICE_SOURCE:-legacy}}`: Where inference reads a price from: legacy, shadow or offerings; read at startup.
- `TOKEVO_CORE_PREVIEW_AUTH_MODE: ${TOKEVO_CORE_PREVIEW_AUTH_MODE:-${PREVIEW_AUTH_MODE:-oauth}}`: Same switch the auth service reads (tokevo-auth below): with PREVIEW_AUTH_MODE=local in .env both report preview login, so the web app signs in without an identity provider.
- `TOKEVO_CORE_INTERNAL_EMAIL: ${TOKEVO_CORE_INTERNAL_EMAIL:-${INTERNAL_EMAIL:-}}`: Email domains treated as internal (INTERNAL_EMAIL in .env, tokevo.local by default): without it the preview account is refused on /v1 routes with "internal and invited users only".
- `TOKEVO_CORE_USAGE_JOURNAL_MODE: ${TOKEVO_CORE_USAGE_JOURNAL_MODE:-${USAGE_JOURNAL_MODE:-db}}`: Durable usage intake: db (shared usage_journal_entries, migration the schema; the usage-journal volume is only its outage fallback) or file.
- `TOKEVO_CORE_INSIGHTS_SUMMARY_BASE_URL: ${TOKEVO_CORE_INSIGHTS_SUMMARY_BASE_URL:-${TOKEVO_INSIGHTS_SUMMARY_B...`: Insights prompt summaries: off unless base URL, key and model are all set. See config/env.dev.example.
- `TOKEVO_CORE_NOTIFICATION_SMTP_HOST: ${TOKEVO_CORE_NOTIFICATION_SMTP_HOST:-${TOKEVO_NOTIFICATION_SMTP_HOST:-}}`: Budget alert email. No host = alerts recorded, deliveries logged as skipped.
- `TOKEVO_CORE_BILLING_OPS_TOKEN: ${TOKEVO_CORE_BILLING_OPS_TOKEN:-${TOKEVO_BILLING_OPS_TOKEN:-${TOKEVO_BILLIN...`: The platform console's Billing area reaches billing's operator routes with this token, which must be one of billing's TOKEVO_BILLING_OPS_TOKENS. `make ee-setup` generates a single token, so that list doubles as the fallback; with several tokens set TOKEVO_BILLING_OPS_TOKEN to one of them.
- `TOKEVO_CORE_REALTIME_ENABLED: ${TOKEVO_CORE_REALTIME_ENABLED:-true}`: OpenAI Realtime and transcription (handlers/inference/realtime, handlers/inference/audio).
- `TOKEVO_CORE_SPEECH_ENABLED: ${TOKEVO_CORE_SPEECH_ENABLED:-true}`: Speech (POST /v1/audio/speech), read by a Realtime model; all hot, editable on the console's Audio page.
- `TOKEVO_CORE_CAPTURE_ENABLED: ${TOKEVO_CORE_CAPTURE_ENABLED:-${CAPTURE_ENABLED:-true}}`: Data capture (docs/reference/data-capture.md). The platform capture bucket reuses ARCHIVE_S3_\*; `--profile capture` runs a local MinIO (compose.dev.yml) that these defaults point at.
- `TOKEVO_CORE_CAPTURE_DESTINATION_ALLOW_PRIVATE_ENDPOINTS: ${TOKEVO_CORE_CAPTURE_DESTINATION_ALLOW_PRIVATE_EN...`: Organization buckets must be https on a public host unless this is true (a local org bucket on capture-minio). Never set it in a shared environment: it turns the destination SSRF guard off.
- `TOKEVO_AUTH_IDP_SYNC_ENABLED: ${TOKEVO_AUTH_IDP_SYNC_ENABLED:-false}`: Directory lifecycle sync: Keycloak disabled/deleted => Tokevo suspension. Off by default; compose.keycloak.yml turns it on locally.
- `TOKEVO_AUTH_APPLICATIONS: ${TOKEVO_AUTH_APPLICATIONS:-}`: Connected applications (example-app): id=realm_client[=name], comma-separated. Empty: none.
- `TOKEVO_AUTH_REBIND_FROM_ISSUERS: ${TOKEVO_AUTH_REBIND_FROM_ISSUERS:-}`: Issuers an account may be re-keyed away from by verified email; unset keeps the built-in list.
- `tokevo-billing:`: Tokevo Billing service.

  Cluster-private (expose, not ports). Owns the tokevo_billing schema, prepaid credit grants, credit authorizations and Stripe effects.

  The gateway is billing's only PUBLIC/user-facing caller: it forwards /v1/billing/\* under a delegation JWT with audience tokevo-billing / purpose billing-access, and that mount is gated on TOKEVO_BILLING_URL (see tokevo-gateway). Core calls the scoped /internal/v1/\* surface directly on the inference admission path, with a service token.

  Every setting the service reads is passed through; an empty value means the service default. scripts/configuration/test_catalog.py fails on a missing one.
- `tokevo-gateway:`: Tokevo Gateway service.

  Public-facing API surface. Owns routing, service fan-out, delegation JWKS publication, metrics, tracing, and Pyroscope bootstrap. It no longer imports or builds Core code; domain behavior is reached over service HTTP boundaries.
- `TOKEVO_GATEWAY_REQUIRE_PERSISTENT_KEY: ${TOKEVO_GATEWAY_REQUIRE_PERSISTENT_KEY:-false}`: Unset signing key generates a per-process ephemeral one, which is single-replica ONLY: verifiers resolve a kid through the published JWKS, so two replicas with two ephemeral kids make verification depend on which one answered the fetch. Set REQUIRE_PERSISTENT_KEY in any multi-replica deployment and the gateway refuses to boot without a real key.
- `TOKEVO_GATEWAY_AUTHZ_DELEGATION_NEXT_PRIVATE_KEY: ${TOKEVO_GATEWAY_AUTHZ_DELEGATION_NEXT_PRIVATE_KEY:-}`: Rotation: publish the incoming kid alongside the primary, wait for every verifier's JWKS cache to refresh, then promote. Signing always uses the primary.
- `TOKEVO_GATEWAY_SHUTDOWN_GRACE: ${TOKEVO_GATEWAY_SHUTDOWN_GRACE:-300s}`: Listener Read/write/idle deadlines and the header ceiling are constants, not settings: a non-zero write deadline silently truncates SSE streams, and the rest are implementation details with no deployment decision behind them. Slow bodies are bounded by size (MAX_BODY_\*) instead.
- `TOKEVO_GATEWAY_READYZ_PEERS: ${TOKEVO_GATEWAY_READYZ_PEERS:-core,auth}`: Readiness Billing is excluded on purpose: its outage must degrade one route family, not remove the gateway from the load balancer.
- `TOKEVO_GATEWAY_RATELIMIT_MODE: ${TOKEVO_GATEWAY_RATELIMIT_MODE:-off}`: Rate limiting off | observe | enforce. Run "observe" in production first and size the limits from tokevo_gateway_ratelimit_events_total before switching to "enforce".
- `TOKEVO_GATEWAY_NOTFOUND_LIMIT_MODE: ${TOKEVO_GATEWAY_NOTFOUND_LIMIT_MODE:-observe}`: Per-key budget for inference 404s: observe counts would_block, never refuses.
- `TOKEVO_GATEWAY_TIMEOUT_INFERENCE: ${TOKEVO_GATEWAY_TIMEOUT_INFERENCE:-${TOKEVO_GATEWAY_RESPONSE_HEADER_TIME...`: Resilience Falls through to the legacy RESPONSE_HEADER_TIMEOUT before the literal. Injecting a bare 5m here would defeat LoadConfig's fallback: the variable would always be SET, so an operator who had tuned RESPONSE_HEADER_TIMEOUT to 10m would silently get 5m and frozen inference endpoints would start timing out.
- `TOKEVO_GATEWAY_TRUSTED_PROXIES: ${TOKEVO_GATEWAY_TRUSTED_PROXIES:-}`: Edge security Without TRUSTED_PROXIES the gateway ignores X-Forwarded-For entirely and keys on the peer address — the correct fail-closed default.
- `TOKEVO_GATEWAY_CORS_ALLOWED_ORIGINS: ${TOKEVO_GATEWAY_CORS_ALLOWED_ORIGINS:-${CORS_ALLOWED_ORIGINS:-}}`: The allowlist must reach the container, or strict mode denies every real browser origin: LoadConfig sees nothing and falls back to the localhost dev defaults.
- `TOKEVO_GATEWAY_POLICY_UNMATCHED: ${TOKEVO_GATEWAY_POLICY_UNMATCHED:-authenticated}`: Policy authenticated (fail-open, historical) | warn | deny. Flip to deny only once CI proves core's route manifest is a subset of the gateway policy table.
- `stop_grace_period: ${GATEWAY_STOP_GRACE_PERIOD:-320s}`: Docker's default stop grace is 10s. The gateway asks for a 5s drain plus a 300s shutdown window so an in-flight generation can finish, so without this the container is SIGKILLed ~295s early and the graceful drain does nothing at all on every `compose stop` and redeploy — the feature would be present in the binary and absent in the deployment.

  INVARIANT: keep this above SHUTDOWN_DRAIN_DELAY + SHUTDOWN_GRACE. It is a separate knob because Compose cannot add the two, and it has to move whenever they do: pinned at 320s, raising SHUTDOWN_GRACE past ~315s silently did nothing — Docker still killed the container first, so the longer window an operator configured for long generations truncated exactly the requests it was meant to protect.

  This name never enters the container's environment (it is a Compose field, not a runtime setting), which is why it carries no TOKEVO_ scope and appears in no configuration catalog.
- `usagestub:`: Demo upstream for `make ee-onboard` (preset `demo`): the repository's deterministic OpenAI-shaped stub (tokevo-services/tests/cmd/usagestub), so a first request can be routed, metered and priced with no external account. Replies are SYNTHETIC (fixed 13 prompt / 7 completion tokens), not a model.

  Opt-in through the `demo` profile (`make ee-start` adds it to COMPOSE_PROFILES). It lives in the base project, not in an overlay, so a later `up --remove-orphans` or `down` treats it like any other service instead of orphaning it. No published port: core reaches it on the compose network at http://usagestub:9876/v1. compose.dev.yml extends this service (it adds a published port and the `api`/`full` profiles); the two merge by service name.
- `TOKEVO_STRIPE_ADAPTER: ${TOKEVO_STRIPE_ADAPTER:-}`: Card-entry adapter (decision D2). Unset means the real Stripe.js adapter; compose.dev.yml overrides these three to point the stub at fakestripe. A production image never sets the first one.
- `NGINX_PORT: 3001`: These are runtime configs (not used by the built static files) The actual values are baked into the JS bundle at build time
- `TOKEVO_API_BASE_URL: ${ADMIN_API_PUBLIC_URL:-/}`: Relative by design. nginx proxies /v1/ and /auth/ to the gateway from this same origin, which is what lets the console's CSP keep connect-src 'self' and lets the gateway skip a CORS allowance for the admin origin. An absolute cross-origin URL here is blocked by the console's own CSP — verified in a browser.
- `TOKEVO_BACKEND: ${ADMIN_BACKEND_URL:-http://tokevo-gateway:8080}`: Same-origin API proxy target. The Dockerfile already defaults to this; named here so the knob is visible next to the build arg above.
- `depends_on:`: nginx resolves the proxy target once, at startup. Without this ordering the console races the gateway on a cold `up` and exits with "host not found in upstream" (seen as an unhealthy admin container). `required: false` keeps the console startable alone, when the gateway's profile is not active.
- `profiles: ["admin", "full"]`: Its own profile: the console is not part of a normal `web` bring-up. An operator asks for it explicitly.
- `docs:`: Documentation Site Service Next.js + Fumadocs documentation served at /docs.
- `prometheus:`: Host ports are loopback only: Grafana ships with admin/admin and the others have no sign-in. Widen OBSERVABILITY_BIND_ADDR only on an isolated network.

## services-auth.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.

## services-billing.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.

## services-core.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.
- `ENV GOWORK=off`: Force module mode so a leaked tokevo-services/services/go.work from the build context can't pull in absent workspace modules.
- `COPY tokevo-services/services/contract ./contract`: Copy the three peer modules. No go.work needed — core/go.mod carries `replace tokevo/contract => ../contract`, so the cross-module dep resolves by filesystem path inside the build context. (tokevo-services/services/go.work is gitignored anyway.)

## services-gateway.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.
- `ENV GOWORK=off`: Force module mode so a leaked tokevo-services/services/go.work from the build context can't pull in absent workspace modules.

## stand-in.Dockerfile

- `FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS bui...`: Dev-only image for one stand-in program of compose.dev.yml. Never published. SOURCE is the Go module's folder, PACKAGE the program inside it. Builder pinned by tag and multi-arch index digest to a supported, patched Go release. Keep it equal to the `toolchain` line of the module go.mod files and move both together.
