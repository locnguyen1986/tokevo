# Backend deployment reference

Ports, settings and operations for the backend services of the **full version**. The procedures for Tokevo Lite, the full version and Kubernetes are in the [deployment guide](../../docs/deployment.md). Compose files, profiles, ports, images and dashboards are described in [infra.md](reference/infra.md), and every variable in [env.md](reference/env.md) and the [generated catalog](reference/generated-environment.md).

For `INFERENCE_TRAFFIC_POLICY`, see [organization credentials and capacity](architecture/cli-credentials-and-capacity.md#infrastructure-rollout-and-local-verification).

## Services and exposure

| Service | HTTP | Metrics | Database schema | Exposure |
|---|---|---|---|---|
| `tokevo-gateway` | 8080 | 9092 | None | **The only public backend service** |
| `tokevo-core` | 8090 | 9091 | `llm_api` | Private |
| `tokevo-auth` | 8092 | 9093 | `tokevo_auth` | Private |
| `tokevo-billing` | 8093 | 9094 | `tokevo_billing` | Private. Does not start without a DSN |

- In Compose, change ports with `GATEWAY_HTTP_PORT`, `CORE_HTTP_PORT`, `AUTH_HTTP_PORT`, `BILLING_HTTP_PORT` and the matching `*_METRICS_PORT`. Outside Compose, set each service's own `HTTP_PORT` and `METRICS_PORT`; core's built-in default is 8080, not 8090.
- PostgreSQL and Redis publish ports on `127.0.0.1` only (`POSTGRES_BIND_ADDR`, `REDIS_BIND_ADDR`). Widen them only on an isolated network with your own credentials and a `REDIS_PASSWORD`.
- Redis is optional: it shares Claude Pool affinity between core replicas, and core uses it only when `TOKEVO_CORE_REDIS_URL` is set.
- Billing's fail-closed settings are in the [deployment guide](../../docs/deployment.md#billings-fail-closed-configuration).

## Start and stop

From the repository root:

```bash
make ee-setup          # creates tokevo-services/.env and generates local secrets
make ee-up-dev         # first start on an empty database
make ee-up             # later starts
make ee-health
make ee-logs S=tokevo-core
make ee-reload S="tokevo-gateway tokevo-core tokevo-auth tokevo-billing"   # rebuild the Go services
make ee-down           # keeps volumes
```

`ee-up-dev` exists because an empty database needs an order: infrastructure, core's migrations, the local service token, then the rest. `make ee-start` runs the whole first start, including setup. More targets are in [infra.md](reference/infra.md#make-targets).

## Settings files

| File | Purpose |
|---|---|
| `tokevo-services/.env` | Your active Compose settings; never committed |
| `tokevo-services/config/` | Development and production templates, and the list of secrets; see [config/README.md](../config/README.md) |
| `tokevo-services/.env.shared.example` | Compose interpolation inputs |
| `tokevo-services/services/{gateway,auth,core}/.env.example`, `ee/services/billing/.env.example` | One example per service |

The short names below are Compose inputs. A service run on its own reads `TOKEVO_<SERVICE>_<SETTING>` ([contract](reference/configuration-contract.md)).

### Settings every deployment needs

| Setting | Notes |
|---|---|
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `DB_POSTGRESQL_WRITE_DSN` | Auth uses the shared DSN when `TOKEVO_AUTH_DB_DSN` is unset |
| `MODEL_PROVIDER_SECRET` | Encrypts stored provider credentials. Keep it stable, or rotate it with the previous key set |
| `SYSTEM_ADMIN_EMAIL` | Comma-separated platform owners, granted when auth starts. The account's address must be verified |
| `TOKEVO_CORE_URL`, `TOKEVO_AUTH_URL` | Service addresses |
| `TOKEVO_DELEGATION_JWKS_URL` | The gateway's `/.well-known/tokevo-authz-jwks.json`. **If it is unset, core does not authenticate inbound requests**; it only logs a warning |

### Also needed in production

| Setting | Notes |
|---|---|
| `AUTHZ_DELEGATION_PRIVATE_KEY` | A persistent Ed25519 key: base64 of the raw 64 bytes, not a PEM file. The commands are under [401 after a restart](#401-after-a-restart). Without it the gateway makes a new key on every start |
| `KEYCLOAK_ENABLED`, `KEYCLOAK_BASE_URL`, `KEYCLOAK_REALM`, `KEYCLOAK_CLIENT_ID` | Sign-in; see [auth.md](architecture/auth.md#obtaining-a-user-session) |
| `CORS_ALLOWED_ORIGINS` | The exact browser origins |
| `MEDIA_STORAGE_BACKEND=s3` and `MEDIA_S3_*` | Media storage |

## Running one service natively

To debug one service with a local debugger, layer in the dev-full override:

```bash
docker compose \
  -f ee/infra/docker/compose.yml \
  -f ee/infra/docker/compose.dev-full.yml \
  up -d
```

This sets dev logging and build arguments and lets the API containers reach the host as `host.docker.internal`. Stop the container you want to replace and run it natively:

```bash
docker compose -f ee/infra/docker/compose.yml stop tokevo-core
cd tokevo-services/services/core && go run ./cmd/core   # with its TOKEVO_CORE_* settings
```

The native process connects to Postgres and Redis through their loopback-published host ports.

## Health

Every service answers `/healthz` (the process is alive) and `/readyz` (it can serve). The gateway's `/readyz` checks core's and auth's `/readyz`, and answers `503` while either is down or while it is shutting down; `GATEWAY_READYZ_PEERS` changes the list, and billing is not in it by default. Core's and auth's check their database.

Metrics worth an alert: `tokevo_peer_reachable`, `tokevo_peer_reachable_age_seconds` and `tokevo_gateway_jwks_last_refresh_seconds_ago`. Dashboards and rules are in [infra.md](reference/infra.md#observability).

## Migrations and backups

All services migrate when they start; see [database migrations](../../docs/deployment.md#database-migrations).

> **Back up before upgrading**: `make -C ee/infra/docker db-backup`. Migrations only move forward, so a rollback means restoring a dump.

```bash
make -C ee/infra/docker db-console
#   SELECT version, dirty FROM llm_api.schema_migrations;
#   SELECT version, dirty FROM tokevo_auth.schema_migrations;
make -C tokevo-services/services/auth migrate   # run auth's migrations by hand
```

Deleting a provider makes the `/v1/responses` ids it created answer 404, because the stored responses live in that provider's account.

## Production checklist

The repository publishes no container images and no Kubernetes chart. Build images from your checkout (`make ee-build-all`) and deploy all four services from the same Git ref; mixed versions are not supported.

- [ ] `POSTGRES_PASSWORD` is unique, at least 20 characters, and in a secret manager; no value from the development template is used
- [ ] PostgreSQL and Redis are not published beyond loopback; a reachable Redis has `REDIS_PASSWORD`
- [ ] `AUTHZ_DELEGATION_PRIVATE_KEY` is a persistent Ed25519 key
- [ ] `TOKEVO_DELEGATION_JWKS_URL` is set and reachable from core
- [ ] `TOKEVO_DELEGATION_PERMISSIVE_REVOCATION` is not set
- [ ] `MODEL_PROVIDER_SECRET` is stable and backed up
- [ ] `KEYCLOAK_ENABLED=true` with the production realm
- [ ] `CORS_ALLOWED_ORIGINS` lists exactly the production browser origins
- [ ] `SYSTEM_ADMIN_EMAIL` lists the real platform owners
- [ ] `MEDIA_S3_*` credentials are limited to one bucket
- [ ] Core, auth and billing are not reachable from the host or the internet
- [ ] Metrics and logs are collected; `LOG_LEVEL=info`, `LOG_FORMAT=json`
- [ ] A database dump exists from before each upgrade

## Troubleshooting

### Services fail to start with connection errors

```bash
docker compose -f ee/infra/docker/compose.yml ps api-db
grep POSTGRES tokevo-services/.env

# Shell env vars silently override .env — clear the usual suspects
unset POSTGRES_USER POSTGRES_PASSWORD DB_DSN DATABASE_URL DB_POSTGRESQL_WRITE_DSN
```

### 401 after a restart

In dev, `AUTHZ_DELEGATION_PRIVATE_KEY` is unset, so the gateway generates a new ephemeral keypair on every boot and core's cached JWKS no longer verifies the tokens.

```bash
openssl genpkey -algorithm ED25519 -outform DER -out key.der
{ tail -c 32 key.der; openssl pkey -in key.der -inform DER -pubout -outform DER | tail -c 32; } | openssl base64 -A; rm key.der
# add the output to .env as AUTHZ_DELEGATION_PRIVATE_KEY=
```

### Every request 401s, and core logged a warning at boot

Look for `core mode: TOKEVO_DELEGATION_JWKS_URL unset; AcceptGatewayJWT NOT mounted`. Set `TOKEVO_DELEGATION_JWKS_URL` and restart core.

### 403 "permission denied" on a route that should work

The gateway checks the permission from `gatewayRoutePolicies` *before* core sees the request. If a route was added to core without a matching entry in `services/gateway/internal/server/route_policies.go`, or with the wrong scope kind, the gateway will reject or mis-scope it. Check that table first.

### 502 "bad gateway" on long non-streaming generations

The gateway's core proxy waits `GATEWAY_RESPONSE_HEADER_TIMEOUT` (default 5m) for the first response byte. Raise it if your models legitimately take longer.

### Long requests cut at 60 s, 100 s or 5 min by the proxy in front

The proxy or load balancer in front of the gateway needs limits longer than core's. Otherwise it closes long requests that are still working, and the request is still charged. Core writes an SSE `: keep-alive` comment every `STREAM_KEEPALIVE_INTERVAL` (15s) of silence and sets `X-Accel-Buffering: no` on streams. Configure the edge to match:

| Edge setting | Needs | Why |
| --- | --- | --- |
| Idle/read timeout between bytes (NGINX `proxy_read_timeout`, 60s by default) | Above `STREAM_IDLE_TIMEOUT` (300s) | Core ends an exchange after `STREAM_IDLE_TIMEOUT` with nothing from the upstream, including the wait for a non-streaming answer's headers, so core, not the edge, decides that an upstream has stalled. The gateway also stops waiting for core's first byte after `GATEWAY_RESPONSE_HEADER_TIMEOUT` (5m) |
| Total response timeout (GCP backend service `timeoutSec`) | At least `STREAM_TIMEOUT` (3600s) | That load balancer measures the whole response, so it cuts streams that are still sending |
| Response buffering | Off for the API host | Buffered SSE arrives in bursts |

Cloudflare closes a connection that is silent for 100 s. Streams pass that thanks to the keep-alives, but non-streaming answers over 100 s cannot, so clients should stream them.

Some providers send no response headers until their first token. For a streaming request whose provider has not answered after `STREAM_EARLY_COMMIT_AFTER` (30s), core starts the stream itself (a `200` plus keep-alives), so the edge never sees a silent connection before the first token either. Keep that window under your edge's shortest idle timeout (the 30s default suits a default NGINX's 60s). It needs keep-alives: `STREAM_KEEPALIVE_INTERVAL=0` turns early commit off too.

### CORS failures in the browser ("Failed to fetch")

Credentialed requests cannot use a wildcard origin. Add the browser origin to `CORS_ALLOWED_ORIGINS`.

### Migration failures on startup

```bash
docker compose -f ee/infra/docker/compose.yml logs tokevo-core | grep -i migrat
docker compose -f ee/infra/docker/compose.yml logs tokevo-auth | grep -i migrat
```

A `dirty` row in `schema_migrations` means a migration did not finish. Each core migration is one transaction, so core sets the record back to the previous version and applies the migration again at the next start.

The first migration has no previous version. Core applies it again only when its schema holds nothing but the `schema_migrations` table. With any other object there, core stops and its error gives the exact statements for the two repairs: start over, or record the right version. Check what the database holds before you choose one.

### Web app shows "Invalid configuration"

The Vite-built SPA embeds API URLs at build time. Rebuild after changing `API_PUBLIC_URL`:

```bash
API_PUBLIC_URL=https://api.example.com \
  docker compose -f ee/infra/docker/compose.yml build web
docker compose -f ee/infra/docker/compose.yml up -d web
```
