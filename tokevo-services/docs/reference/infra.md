# Infrastructure Reference

Docker Compose topology, service ports, networking, storage and observability
for the full version. The files are in `ee/infra/docker/`; Tokevo Lite uses the root
`compose.yml` ([deployment](../../../docs/deployment.md)).

The full version runs **four Go binaries**. Gateway, core and auth are modules under
`tokevo-services/services/`; billing is `ee/services/billing`. The Lite launcher
(`tokevo-services/services/lite`) runs the first three in one container and is not used here.

| Module | Binary | Listener | Metrics | Exposure |
|---|---|---|---|---|
| `tokevo/gateway` | `gateway` | `:8080` | `:9092` | Host-published — the only public entry point |
| `tokevo/core` | `core` | `:8090` | `:9091` | `expose:` only, cluster-private |
| `tokevo/auth` | `auth` | `:8092` | `:9093` | `expose:` only, cluster-private |
| `tokevo/billing` | `billing` | `:8093` | `:9094` | `expose:` only, cluster-private |
| `tokevo/contract` | *(library)* | — | — | Shared registrar, service runtime, authz contract, `billingcontract` |
| `tokevo/tools` | *(lint binaries)* | — | — | `routemanifest`, `rbacmanifest`, `depguard`, `forbiddenheaderlint`, `swaggermerge` |

Each binary reads its port from `TOKEVO_<SERVICE>_HTTP_PORT` and
`TOKEVO_<SERVICE>_METRICS_PORT`; compose also accepts the short
`GATEWAY_HTTP_PORT`-style names, so one `.env` can retune all four.

## Compose layout

`ee/infra/docker/compose.yml` is an `include:` list and
nothing else.

| Fragment | Services |
|---|---|
| `infrastructure.yml` | `api-db` (PostgreSQL), `redis` |
| `services-core.yml` | `tokevo-core` |
| `services-auth.yml` | `tokevo-auth` |
| `services-billing.yml` | `tokevo-billing` |
| `services-gateway.yml` | `tokevo-gateway` |
| `demo-upstream.yml` | `usagestub`, the synthetic provider |
| `apps-web.yml` | `web` |
| `apps-admin.yml` | `admin` |
| `apps-docs.yml` | `docs` |
| `observability.yml` | `prometheus`, `pyroscope`, `jaeger`, `otel-collector`, `grafana` |

Project name comes from the Makefile (`COMPOSE_PROJECT_NAME ?= tokevo`, passed
as `-p tokevo`); Docker's directory-name fallback happens to be `tokevo` too.
`container_name:` is never set, so containers are named `tokevo-<service>-1`.

Networking: `infrastructure.yml` names the `default` network
`${TOKEVO_NETWORK_NAME:-tokevo_default}`. Set the variable to run a second stack. There is no other network; every service joins `default`.

Named volumes (two): `api-db-data`, `redis-data`.

### Overlay files

| File | Applied by | Effect |
|---|---|---|
| `compose.dev-full.yml` | `make dev-full` | Sets `TOKEVO_ENVIRONMENT=dev` on gateway/core/auth, `debug` / `console` logging on core, maps `host.docker.internal` to the host in the four API containers, and re-declares the `web` build arg |
| `compose.preview.yml` | `make start-preview` | Forces `PREVIEW_AUTH_MODE=local` and appends `preview@tokevo.local` to `SYSTEM_ADMIN_EMAIL` on core and auth |
| `compose.isolated.local.yml` | manual (`-f`) | Runs a **second, isolated stack** (project `tokevo-an`). Renames the default network and remaps the db/redis host ports (still loopback-only). Needed because a second project joining `tokevo_default` hijacks the `api-db` alias — Docker DNS round-robins between the two Postgres containers |
| `compose.billing-dev.yml` | `make up-billing-dev` | Fake Stripe and Airwallex, billing on a test band, core in `AUTHORITY` mode |
| `compose.byok-dev.yml` | `make up-byok-dev` | `byokstub` as a fake Anthropic and OpenAI for organization keys |
| `compose.capture.yml` | manual (`-f`, `--profile capture`) | MinIO buckets for [data capture](data-capture.md) |
| `compose.keycloak.yml` | manual (`-f`) | A local Keycloak realm and a stand-in corporate identity provider |
| `compose.mcp.local.json` | manual (`-f`) | Local settings for the [Insights MCP](insights-mcp.md) |
| `compose.customer-ux.yml`, `compose.ci-images.yml` | QA and CI | Browser QA; prebuilt images |

## Service ports

| Container | Host port | Container port | Notes |
|---|---|---|---|
| `tokevo-gateway` | `${GATEWAY_HTTP_PORT:-8080}` | same | Only API service with published ports |
| `tokevo-gateway` | `${GATEWAY_METRICS_PORT:-9092}` | same | |
| `tokevo-core` | *(none)* | `expose: ${CORE_HTTP_PORT:-8090}`, `${CORE_METRICS_PORT:-9091}` | |
| `tokevo-auth` | *(none)* | `expose: ${AUTH_HTTP_PORT:-8092}`, `${AUTH_METRICS_PORT:-9093}` | |
| `tokevo-billing` | *(none)* | `expose: ${BILLING_HTTP_PORT:-8093}`, `${BILLING_METRICS_PORT:-9094}` | Metrics scraped by the `tokevo-billing` job in `observability/prometheus.yml` |
| `api-db` | `${POSTGRES_BIND_ADDR:-127.0.0.1}:${POSTGRES_HOST_PORT:-5432}` | `5432` | Loopback-bound by default |
| `redis` | `${REDIS_BIND_ADDR:-127.0.0.1}:${REDIS_PORT:-6379}` | `6379` | Loopback-bound by default; `REDIS_PASSWORD` enables `requirepass` |
| `web` | `${WEB_PORT:-3001}` | `3001` | |
| `admin` | `${ADMIN_PORT:-3003}` | `3003` | |
| `docs` | `${DOCS_PORT:-3000}` | `3000` | |
| `prometheus` | `${OBSERVABILITY_BIND_ADDR:-127.0.0.1}:${PROMETHEUS_PORT:-9090}` | `9090` | |
| `pyroscope` | `${OBSERVABILITY_BIND_ADDR:-127.0.0.1}:${PYROSCOPE_PORT:-4040}` | `4040` | |
| `jaeger` | `${OBSERVABILITY_BIND_ADDR:-127.0.0.1}:${JAEGER_UI_PORT:-16686}` | `16686` | |
| `otel-collector` | `${OBSERVABILITY_BIND_ADDR:-127.0.0.1}:${OTEL_GRPC_PORT:-4317}`, `…:${OTEL_HTTP_PORT:-4318}` | `4317`, `4318` | |
| `grafana` | `${OBSERVABILITY_BIND_ADDR:-127.0.0.1}:${GRAFANA_PORT:-3002}` | `3000` | |

Move the database host port with `POSTGRES_HOST_PORT`. `POSTGRES_PORT` is the port inside
the service DSNs, so changing it breaks auth and core.

The database and cache publish on loopback only, so host tools still reach
`localhost:5432` and `localhost:6379` but other machines cannot.
`POSTGRES_BIND_ADDR` / `REDIS_BIND_ADDR` widen that. Do so only on an isolated
network, with a nondefault `POSTGRES_PASSWORD` set before the volume is first
initialized and a `REDIS_PASSWORD`. The `tokevo` / `jan_password` values in the
Compose defaults and `config/env.dev.example` are local fixtures, not deployable
credentials. `scripts/configuration/check_compose.py` fails if a rendered
combination publishes anything but the gateway and the web apps beyond loopback.

The observability tools publish on loopback too: Grafana ships with `admin` /
`admin` and the others have no sign-in. `OBSERVABILITY_BIND_ADDR` widens them. The
development overlays (Keycloak, Mailpit, the payment and model stubs, MinIO, and
billing's own ports) are loopback only, with no setting.

## Startup graph

```
api-db ──(service_healthy)──> tokevo-core ──┐
       └(service_healthy)──> tokevo-auth ──┴─(both healthy)─> tokevo-gateway
jaeger ──> otel-collector
prometheus, pyroscope, jaeger ──> grafana
```

`tokevo-billing` waits for a healthy `api-db`. `web` and `docs` have no `depends_on`.

Healthchecks: core and auth `curl -fsS .../healthz` (10s / 5s / 20 retries);
gateway the same with 10 retries; `api-db` `pg_isready`; `redis` `redis-cli
ping` (authenticating through `REDISCLI_AUTH`, not argv, when `REDIS_PASSWORD`
is set); `web` `wget --spider /health`; `docs` a `node -e fetch(...)` probe.
**None of the five observability services has a healthcheck.**

## Profiles

| Profile | Services |
|---|---|
| `infra` | `api-db`, `redis` |
| `api` | `api-db`, `redis`, `tokevo-core`, `tokevo-auth`, `tokevo-billing`, `tokevo-gateway` |
| `web` | `web`, `docs` |
| `admin` | `admin` |
| `docs` | `docs` |
| `demo` | `usagestub` |
| `monitoring` | `prometheus`, `pyroscope`, `jaeger`, `otel-collector`, `grafana` |
| `full` | everything above except the demo upstream |

## Images

| Service | Image / build |
|---|---|
| `api-db` | `postgres:18` |
| `redis` | `redis:7-alpine` |
| `tokevo-core` | build `../../../` + `ee/infra/docker/services-core.Dockerfile` |
| `tokevo-auth` | build root + `services-auth.Dockerfile` |
| `tokevo-billing` | build root + `services-billing.Dockerfile` |
| `tokevo-gateway` | build root + `services-gateway.Dockerfile` |
| `admin` | build root + `apps-admin.Dockerfile` |
| `web` | build root + `apps-web.Dockerfile` (`node:22-slim` → `nginx:alpine`) |
| `docs` | build root + `apps-docs.Dockerfile` (`node:22-slim`) |
| observability | `prom/prometheus`, `grafana/pyroscope`, `jaegertracing/all-in-one`, `otel/opentelemetry-collector-contrib`, `grafana/grafana`: Prometheus is pinned (`v3.13.2`), the others are `:latest` |

The Go service Dockerfiles (core, auth, gateway, billing) and the dev-only stub
images share one builder, `golang:1.26.12-bookworm` pinned by its multi-arch index
digest, matching the `toolchain go1.26.12` line of the service modules' `go.mod`
files; move the two together. The runtime is `debian:bookworm-slim`, running as
`USER appuser` with entrypoints `/app/core`, `/app/auth`, `/app/gateway`,
`/app/billing`. None declares `EXPOSE`.

## Database

One PostgreSQL instance, one database, **three schemas**: `llm_api` for core, `tokevo_auth` for auth and `tokevo_billing` for billing (the table below covers core and auth).

| | Core | Auth |
|---|---|---|
| Schema | `llm_api` | `tokevo_auth` |
| Env | `TOKEVO_CORE_DB_SCHEMA` | `TOKEVO_AUTH_DB_SCHEMA` |
| Migrations | `tokevo-services/services/core/migrations/`, bind-mounted read-only at `/app/migrations` | Baked into the binary |
| Runs when | `AUTO_MIGRATE=true` (compose default for core) | Always on boot — deliberately not configurable |

Both services get the identical DSN default; only the schema differs:

```
postgres://${POSTGRES_USER:-tokevo}:${POSTGRES_PASSWORD:-tokevo}@${POSTGRES_HOST:-api-db}:${POSTGRES_PORT:-5432}/${POSTGRES_DB:-tokevo}?sslmode=disable
```

Database name is `tokevo`. Auth's migrator does `CREATE SCHEMA IF NOT EXISTS`
and substitutes `{{SCHEMA}}` in migration bodies, tracking state in
`<schema>.schema_migrations`; core's does the same for `llm_api`. The separate
`auth-backfill` command reads `TOKEVO_AUTH_BACKFILL_SOURCE_SCHEMA` (default `llm_api`), which
only works because both schemas share a database.

The gateway has no database.

Volume: `api-db-data:/var/lib/postgresql` (the parent directory, not
`/var/lib/postgresql/data`). There are no init scripts.

`infrastructure.yml` resolves `POSTGRES_USER`, `POSTGRES_DB` and `POSTGRES_PASSWORD` from the
same inputs as the service DSNs. A shell variable overrides `.env`, so clear stale ones before
the first start: the volume keeps the superuser it was created with.

## Redis

`redis:7-alpine`, AOF on (`--appendonly yes --save 60 1000`), volume
`redis-data:/data`. Core's only consumer is Claude Pool credential affinity:
with `REDIS_URL` set and the pool enabled, replicas share which pooled
credential each session last used (`infra/claudepool.RedisAffinityStore`);
without it, or when Redis does not answer within 25 ms, affinity stays per
replica. Compose starts Redis, but core connects only when
`TOKEVO_CORE_REDIS_URL` is set (`redis:6379` for the Compose service). Setting
`REDIS_PASSWORD` makes the server require it (`requirepass`, also used by the
healthcheck), and Compose passes the same value to core as
`TOKEVO_CORE_REDIS_PASSWORD`. RBAC
snapshots are not cached in Redis, and neither is delegation revocation: core does
not check it on requests, and billing reads its own `delegation_revocations`
table, which nothing writes.

## Observability

Assets live at `ee/infra/docker/observability/`: `prometheus.yml`, `otel-collector.yml`, Grafana provisioning, `rules/` (Prometheus alert rules) and `tests/` (rule unit tests).

### `prometheus.yml`

`scrape_interval: 15s`, `evaluation_interval: 15s`, no per-job overrides. Five
jobs, each carrying a `service` label equal to the job name:

| Job | Target |
|---|---|
| `tokevo-gateway` | `tokevo-gateway:9092` |
| `tokevo-core` | `tokevo-core:9091` |
| `tokevo-auth` | `tokevo-auth:9093` |
| `tokevo-billing` | `tokevo-billing:9094` |
| `pyroscope` | `pyroscope:4040` |

Targets are hardcoded, so retuning `*_METRICS_PORT` in `.env` silently breaks
the matching scrape job.

### `otel-collector.yml`

- receivers: `otlp` on `0.0.0.0:4317` (gRPC) and `0.0.0.0:4318` (HTTP)
- processors: `batch`
- exporters: `debug` (`verbosity: basic`), `otlphttp/jaeger` →
  `http://jaeger:4318` with `tls.insecure: true`
- pipelines: **`traces` only.** No metrics or logs pipeline.

### Grafana

Provisioned from
`observability/grafana/provisioning/datasources/datasources.yml` — three
datasources, all `access: proxy`: `Prometheus` (`http://prometheus:9090`,
default), `Pyroscope` (`grafana-pyroscope-datasource`,
`http://pyroscope:4040`), `Jaeger` (`http://jaeger:16686`).

Three dashboards are provisioned from `provisioning/dashboards/` (mounted by
`observability.yml`, folder `Tokevo`): `tokevo-usage-analytics.json` (the
usage writer's series), `tokevo-inference-path.json` (stream ends, rejects
by stage, cooldown parks, upstream connection reuse, gateway stream aborts and
per-upstream latency) and `tokevo-mcp.json` (MCP access). The inference dashboard takes its
data source as a variable, so the same JSON imports into a deployed Grafana.

**Filter per-service series on `exported_service`, not `service`.** Each scrape
job here attaches its own `service` target label, and with the default
`honor_labels: false` a series that already carries a `service` label (the
gateway's `tokevo_gateway_upstream_*` and breaker series, which name the
upstream they called, and `tokevo_service_up`) has its value renamed to
`exported_service`. Deployed stacks that attach their own `service` label behave the same way,
so a panel that filters those series on `service` matches the scrape target and
shows nothing.

**Alert rules** for billing margin and MCP access are loaded from
`observability/rules/*.yml` through `rule_files:` (unit tests under
`observability/tests/`); `prometheus.yml` has no `alerting:` stanza, so no
notification is routed. Neither Grafana nor Prometheus has a persistent volume, so anything created in the UI and the whole TSDB are lost on
`down`.

## Make targets

Compose lifecycle lives in `ee/infra/docker/Makefile`; `make -C ee/infra/docker help` lists it all.
The repo-root `Makefile` delegates the common ones as `make ee-<target>` (`make help`), and
`tokevo-services/Makefile` owns builds, codegen, lint and tests: it has no compose targets.

| Target | Runs |
|---|---|
| `start` | First run: setup, preflight, build, `up-dev`, then every service |
| `up-full` (`make ee-up`) | `docker compose up -d --remove-orphans`; `COMPOSE_PROFILES` picks the services |
| `up-dev` | Fresh-DB-safe five-phase bring-up (below) |
| `up-monitoring` | The observability stack |
| `reload` / `restart` / `logs` | `up -d --build` / `restart` / `logs -f`, for every service or the ones in `S="web docs"` |
| `stop` / `down` / `down-clean` | Stop, remove containers, remove volumes too |
| `db-reset` | Stop + remove `api-db`, then `docker volume rm tokevo_api-db-data` |
| `db-console` / `db-backup` / `db-restore FILE=…` | psql / pg_dump helpers |
| `wait-migrations` | `tokevo-services/scripts/wait-for-migrations.sh` |
| `dev-service-token` | `tokevo-services/scripts/seed-dev-service-token.sh` |
| `start-preview` / `verify-preview` | Bring up with `compose.preview.yml`, then assert `/v1/auth-config` reports `preview_local`, `POST /auth/preview-login` mints a token, and CORS echoes credentials |
| `health-check` / `wait-api` | Containers and gateway answer / wait for the gateway |

To re-run core's migrations, restart it: `make ee-restart S=tokevo-core`.

Every Windows-sensitive target is dual-implemented behind
`ifeq ($(OS),Windows_NT)` with a PowerShell branch.

### Why `up-dev` is sequenced

A fresh database fails if the dev service token is seeded before the schemas
exist (`relation "tokevo_auth.organizations" does not exist`). `up-dev`
therefore runs:

1. `up -d --wait api-db redis`
2. `--profile api up -d tokevo-auth tokevo-core` — boot migrations create both schemas
3. `wait-migrations`
4. `dev-service-token`
5. `--profile api up -d --force-recreate tokevo-auth tokevo-core`

It starts nothing else: bring the rest of a profile up afterwards with `up-full`
(for example `COMPOSE_PROFILES=infra,api make ee-up`).

## Kubernetes

No Kubernetes configuration lives in this repository: model the four services and two frontends as described in [docs/deployment.md](../deployment.md).

## Related

- Every variable named above: [env.md](./env.md)
- Self-hosted inference as a provider: [remote-llm-provider.md](./remote-llm-provider.md)
- Service boundaries and the gateway → core hop:
  [../architecture/microservices.md](../architecture/microservices.md)
- Deployment procedure: [../deployment.md](../deployment.md)
