# Backend architecture overview

How the backend services handle a request, where each rule lives in the code, and which document has the detail. For the whole system, including the apps and the CLI, start with the [architecture document](../../../docs/architecture.md). The rules for new code are in [AGENTS.md](../../AGENTS.md).

Paths written as `services/...` are relative to `tokevo-services/`. Billing is in `ee/services/billing`, and the multi-container stack's Compose files are in `ee/infra/docker`.

## What Tokevo is

Tokevo is an AI API router. It sits between clients (coding agents, SDKs, the web apps) and model providers.

1. **Speaks three API dialects** over one catalog: OpenAI Chat Completions, Anthropic Messages and OpenAI Responses. It forwards the caller's bytes ([request fidelity](#request-fidelity)).
2. **Authenticates and authorizes** every call, with roles at platform, organization and team scope.
3. **Routes** each request to a provider and model from a database catalog, with provider credentials encrypted at rest.
4. **Meters** every call: tokens, cost, analytics and usage limits.
5. **Charges** for it when billing is switched on: prepaid credit, credit authorizations, a ledger, deposits, saved cards, auto top-up, receipts, refunds and disputes. The process mode and each organization's activation decide whether it is enforced.
6. **Keeps little request state**: which provider produced a Responses id, media, and, when enabled, captured bodies.

It is not a project-management or agent-orchestration platform, and it never runs a tool that a model asks for. A client that wants Tokevo to search the web calls `POST /v1/web_search` or `/v1/web_fetch` itself ([web search](../reference/web-search.md)).

## Services

| Service | Module | Role | Database |
|---|---|---|---|
| `tokevo-gateway` | `services/gateway` | The only public API. Resolves identity, checks route permissions, signs delegation tokens, proxies | None |
| `tokevo-core` | `services/core` | Models, forwarding, usage, limits, background jobs | `llm_api` |
| `tokevo-auth` | `services/auth` | Identity, sessions, API keys, invitations, the only role store | `tokevo_auth` |
| `tokevo-billing` | `ee/services/billing` | Wallets, ledger, credit authorizations, payment providers. Runs when switched on | `tokevo_billing` |
| `tokevo-lite` | `services/lite` | A launcher that runs gateway, core, auth and optionally billing as child processes and serves the web apps | None of its own |

`services/contract` holds the types and helpers the services share, and `services/tools` holds build-time checks. Neither runs.

Tokevo Lite runs these programs together, in one container or without Docker through `tokevo up`; billing is a switch (`--billing`). The multi-container stack runs one container per service, for installs that outgrow one machine. `make build` compiles gateway, core, auth and billing; the Lite image is built from `infra/docker/lite.Dockerfile`.

What each service owns, who may call whom, and the billing protocol are in [microservices.md](./microservices.md). Why the services are separate is in [ADR-0008](../../../docs/adr/0008-separate-services-by-trust.md).

## Request lifecycle

```
Client ── Authorization: Bearer <JWT | sk_*>  or  X-API-Key: sk_* ──▶ gateway :8080
gateway ── identity, authorize ──▶ auth :8092
gateway ── Bearer <delegation JWT, aud=tokevo-core> ──▶ core :8090 ──▶ provider
gateway ── Bearer <delegation JWT, aud=tokevo-billing> ──▶ billing :8093
core ── service token, no gateway hop ──▶ auth and billing internal APIs
```

### 1. Gateway

The router is built in `services/gateway/internal/server/server.go` (`NewRouter`). Every request passes CORS, client-IP resolution, IP access control, header stripping, metrics, concurrency, the edge rate limit and the body cap, in that order ([middleware.md](./middleware.md#gateway-chain)). Then:

- `/healthz`, `/readyz`, `/healthcheck` and the JWKS document are answered by the gateway.
- `/api/auth/**`, `/auth/**`, the OAuth discovery documents and `/v1/me/{identity,organizations,active-organization}` are proxied to auth without a delegation token.
- `/v1/billing/**` goes to billing, and exists only when `TOKEVO_BILLING_URL` is set.
- Everything else goes to core through `coreProxy.handler`:

| Step | What happens |
|---|---|
| Telemetry bypass | `POST` OTLP paths under `/v1/metrics/` and `/v1/telemetry/users/` are rate limited and forwarded with the caller's own key, which core validates |
| Unmatched route | `GATEWAY_POLICY_UNMATCHED` decides: forward as authenticated-only (default), also log it, or refuse with `404` |
| Credential gate | No credential on a route that is not public answers `401` |
| Identity | `GET /api/auth/identity` with the caller's credential. A rejected credential is `401`; an unavailable auth service is `502` |
| Principal limits | Rate limits and the per-key not-found budget |
| Key class | A management key cannot buy inference, and an inference key cannot manage |
| Authorization | The route's permission and scope are checked with auth. Refused is `403`; an outage is `502` |
| Mint and forward | A 60-second Ed25519 token replaces `Authorization`. `X-API-Key`, `Cookie` and caller scope headers are removed. Responses are flushed immediately, as SSE requires |

Two details to know:

- **Platform routes carry no organization.** When the route policy is platform-scoped, the token has no organization or scope id. Keeping the caller's active organization would make core hide platform-wide rows.
- **Upstream CORS headers are removed** from every proxied response, so the browser sees only the gateway's.

### 2. Route policy table

`services/gateway/internal/server/route_policies.go` maps each route to a target service, a permission, a scope and a key class. Exact paths win over prefixes, and longer prefixes win over shorter ones.

**A new gated route needs an entry here as well as in core.** A route with no entry is forwarded with no permission check. The table's contents are listed in the [API reference](../reference/api.md#gateway-authorization-table); the policy fields are explained in [url-pattern.md](./url-pattern.md).

### 3. Core

`services/core/cmd/core/main.go` calls `runtime.Run`. Core's only inbound authentication is `AcceptGatewayJWT`, which verifies the token against the gateway's JWKS and puts a `contract.AuthorizedRequest` on the context. The rest of the chain is in [middleware.md](./middleware.md#core-chain).

Core does not start without `TOKEVO_DELEGATION_JWKS_URL`, the address of the gateway's keys. Its listener (`bootstrap/httpserver/http_server.go`) answers 401 to any request without a delegation token from the gateway, whatever its path. Core checks no session or API key itself, except the key a telemetry exporter sends, which it asks auth about.

#### Areas of core

Core's domain packages, handlers and repositories are grouped by area. A package is at `domain/<area>/<package>/`, `handlers/<area>/<package>/` or `infra/database/repository/<area>/<package>/`, and `make lint` refuses one anywhere else.

| Area | What it holds |
|---|---|
| `inference` | Handlers of the generation routes, and what they share: admission, forwarding, metering. Handlers only |
| `catalog` | Providers, models, offerings and prices |
| `routing` | `tokevo/auto`, session affinity, whose key a request uses |
| `usage` | Usage rows, analytics, reports, FOCUS export |
| `limits` | Usage limits, traffic limits, budget alerts |
| `billing` | Admission, ceilings, settlement and the outbox to the billing service |
| `insights` | Client telemetry, sessions, summaries, outcomes |
| `content` | Data capture, guardrails, media, web search |
| `people` | Users, organizations, teams, invitations, roles and the sync to auth |
| `platform` | Platform settings, status, notifications and the gateway's token check |

### 4. Delegation token

The gateway loads an Ed25519 key from `AUTHZ_DELEGATION_PRIVATE_KEY`, or creates a temporary one in development, and publishes the public key at `/.well-known/tokevo-authz-jwks.json`. Core refreshes that document every five minutes. Core accepts audience `tokevo-core` with purpose `core-access` or `responses.tool-call`; billing accepts audience `tokevo-billing` with purpose `billing-access`. Core does not check a revocation list: the 60-second lifetime is the bound.

Claims, scope rules and errors are in [auth.md](./auth.md).

### 5. Health probes

Liveness must never depend on another service. Readiness may.

| Probe | Gateway | Core | Auth | Billing |
|---|---|---|---|---|
| `/healthz` | Process is up | Database answers | Process is up | Process is up |
| `/readyz` | Core's and auth's `/readyz` answer (`GATEWAY_READYZ_PEERS`); fails while draining | Database answers | Database answers | Schema is migrated |

Billing is not one of the gateway's default peers, so a billing outage affects one route family and not the whole API. See [gateway-runtime.md](./gateway-runtime.md).

## Inference paths

| Route | Handler | Notes |
|---|---|---|
| `POST /v1/chat/completions` | `handlers/inference/chat` | |
| `POST /v1/messages` | `handlers/inference/messages` | The Claude Pool may supply the credential |
| `POST /v1/messages/count_tokens` | `handlers/inference/messages` | Forwarded, but not admitted or metered: it is not a generation |
| `POST /v1/responses` | `handlers/inference/responses` | The provider's response id is recorded in `response_routes` |
| `GET`, `DELETE`, `POST .../cancel`, `GET .../input_items` on `/v1/responses/:response_id` | `handlers/inference/responses` | Forwarded to the provider that created the id. An unknown id and another caller's id both answer `404` |

Each handler resolves the model to a provider and calls `handlers/inference/passthrough.Forward`. Tokevo stores no response objects and does not replay a `previous_response_id` chain; the provider holds that state. `GET /v1/responses` exists only to answer a WebSocket upgrade with `426`, so Codex falls back to HTTPS at once.

Other inference surfaces have their own references: [images and media](../reference/media.md), [voice](../reference/voice.md), [web search and fetch](../reference/web-search.md) and [System One](../reference/api.md#v1--system-one-typesafe-jev).

### Request fidelity

The three dialects forward the caller's body byte for byte, with these edits and no others:

1. `model` becomes the provider's own model id.
2. A streaming Chat Completions body gets `stream_options.include_usage: true`, so usage can be metered.
3. When the organization's guardrail policy masks or cloaks a match, whole JSON string values are replaced ([guardrails](../reference/guardrails.md#on-the-request-path)).

The provider's answer is relayed unchanged, JSON or SSE, with three exceptions on SSE: `: keep-alive` comments during silence, `X-Accel-Buffering: no`, and a stream that core starts itself when the provider sends no headers for `STREAM_EARLY_COMMIT_AFTER` (30 s). The exact header, URL, timeout and stream rules are in [models.md](../reference/models.md#what-is-forwarded).

What follows from this rule:

- Provider tool declarations such as `web_search_20250305` travel with the body. Core does not strip, rewrite or run them.
- The settled generation id is returned in the `X-Tokevo-Execution-Id` header, never in the body.
- A request whose output cannot be bounded (no `max_tokens` in the body and no cap in the catalog) is refused with `422` for billed organizations. No limit is injected.
- There is no per-provider passthrough switch.

Reading usage never changes delivery. Core decodes Brotli, gzip and deflate alongside the original bytes, with at most four encoding layers and a shared 64 MiB decoded budget. Unsupported, corrupt or oversized compression leaves the answer intact and yields no usage. Missing usage is recorded as unknown, never as zero.

### The forward

`handlers/inference/passthrough` takes the captured body and the response writer; `infra/inference` picks the endpoint and the provider key. A route must run `CaptureRawBody` first. If the body was not captured, or is over 32 MiB, `Forward` sends nothing and the caller returns its own error, because an empty upstream request would be worse than a refusal.

Usage is recorded from the tokens scanned out of the answer. When the provider reports none, nothing is recorded: zeros would look like a measurement.

### Claude Pool

For an eligible Messages request, the pool may use a pooled subscription token instead of the provider key (`domain/routing/claudepool`). Eligible means that the first system block is Claude Code's identity line, or that the model is a Haiku model. The pool never rewrites a body to make it eligible.

- An organization chooses only the order of pool and provider key (`claude_pool_org_settings.credential_order`).
- When a pooled credential is refused (`401`, `403` or a real `429`) before anything was sent to the client, the same bytes are retried on the next credential, at most `TOKEVO_CLAUDE_POOL_MAX_RETRIES` times.
- A session stays on the account it last used, so the provider's prompt cache keeps working. The affinity key is an HMAC of organization, user, model and session, and lasts `TOKEVO_CLAUDE_POOL_AFFINITY_TTL` (60 s). Replicas share it through Redis when `REDIS_URL` is set. Affinity only reorders credentials that are already selectable.

Operations are in the [Claude Pool runbook](../reference/claude-pool-operations.md).

## Data

Core, auth and billing each own one PostgreSQL schema and are its only writers. There are no foreign keys between schemas; a reference to another service's row is copied and validated when it is written. Tables, conversions and migration conventions are in [data-model.md](./data-model.md), and the migration rule is [AGENTS R6](../../AGENTS.md#r6-migrations-only-move-forward).

Billing does not use GORM. Every change goes through a typed operation on its store that takes the wallet lock, writes the effect and checks the ledger before commit ([ADR-0003](../../../ee/docs/adr/0003-ledger-grants-debt.md)).

Money is `numeric(24,12)` in storage and a decimal string on the wire.

## Access control

Auth holds the only role store and computes every permission. The gateway asks auth for each permission-gated request; core reads snapshots from auth and caches them by version. Core forwards role changes to auth and has no role tables.

- The model, permission catalog, owner floor and operational checks: [rbac.md](./rbac.md).
- Who writes what, and how membership reaches auth: [auth-single-source-of-truth.md](./auth-single-source-of-truth.md).
- Gates available to route code: [middleware.md](./middleware.md#rbac).

Usage limits use a separate hierarchy (`platform`, `organization`, `team`, `user`, `agent`) and never grant access ([usage-budgets.md](./usage-budgets.md)). `domain/routing/accesspolicy` is read only by the `tokevo/auto` router; it blocks nothing in direct inference.

## Code structure in core

| Layer | Contains | May import |
|---|---|---|
| `internal/handlers/`, `internal/bootstrap/httpserver/` | HTTP handlers, route registration, request and response types | domain, contract, config |
| `internal/domain/` | Entities, services, repository interfaces | Standard library, `tokevo/contract`. No gin, no GORM |
| `internal/infra/` | GORM repositories, provider clients, storage, jobs | domain, GORM, external SDKs |

Google Wire connects them (`bootstrap/runtime/wire.go`). Regenerate with `make -C services wire`. At start, `CreateDataInitializer()` applies stored setting overrides before `CreateApplication()` builds the graph, because many constructors copy settings into their own structs.

### Background jobs

`Application.Start` (`bootstrap/runtime/run.go`) starts the HTTP server and core's jobs. That function is the authoritative list.

| Area | Jobs |
|---|---|
| Usage | `usage-batch-writer`, `usage-partition-maintainer`, `budget-alerts`, `usage-reports` |
| Credentials and routing | `claude-pool-rekey`, `byok-maintenance`, `response-route-reaper` |
| Captured content | `capture-writer`, `capture-uploader`, `capture-retention`, `capture-manifest`, `capture-export`, `guardrail-events`, `insights-summary`, `insights-link` |
| Identity and organizations | `auth-sync-dispatcher`, `service-principal-names`, `org-provisioning-driver`, `org-domain-recheck` |
| Billing | `billing-admission-reaper`, `billing-lifecycle-dispatcher`, `billing-charge-dispatcher`, `billing-settlement-finalizer`, `billing-settlement-reconciler` ([settlement](./microservices.md#billing-settlement-core-owned)) |

Provider sync, the settings poller and outcome reconciliation also run there. A job that a setting turns off is still started, so that it can log why it does nothing. Every job stops with the process context.

The gateway runs a poller for its [runtime settings](./gateway-runtime.md#runtime-settings).

### Import and route checks

`make lint` fails the build when a boundary is crossed.

- `services/tools/depguard/main.go` lists the forbidden imports. In core: gateway code and handlers do not import each other, handlers do not import `infra/auth` or the delegation verifier, and the domain imports no outer layer. Similar rules cover auth, billing and `contract`.
- `services/tools/routemanifest` refuses a route that is not registered through `contract.Registrar`.
- `services/tools/forbiddenheaderlint` refuses handlers that read raw identity headers.
- `scripts/ci/verify-*.sh` checks that gateway code has no database driver, that core loads no role snapshot of its own and names no identity provider in handlers, that frozen routes stay marked, and that the exception lists in `services/core/grandfather/` only shrink.

The full command list is in [coding-standards.md](../coding-standards.md#checks).

### Errors

Create an error where it happens, with a new UUID, and let the handler convert it:

```go
platformerrors.NewError(ctx, platformerrors.LayerRepository,
    platformerrors.ErrorTypeNotFound, "thing not found", err, "<uuid>")

responses.HandleError(c, err) // in the handler
```

| Error type | Status |
|---|---|
| `Validation` | 400 |
| `Unauthorized` | 401 |
| `Forbidden` | 403 |
| `NotFound` | 404 |
| `Conflict` | 409 |
| `External` | 502 |
| `NotImplemented` | 501 |
| Anything else | 500 |

### Registering a route

```go
reg := contract.NewRegistrar(router.Group("/things"), nil, contract.ServiceCore, nil)
policy := contract.RoutePolicy{
    AuthzKind:       contract.AuthzPermission,
    TargetAuthzKind: contract.AuthzPermission,
    ScopeKind:       contract.ScopeOrg,
    ScopeSource:     contract.ScopeStatic,
    Permission:      rbac.PermOrgModelsManage,
}
reg.Register(http.MethodGet, "/:thingPublicId", policy, h.Get, rbacmw.RequirePermission(rbac.PermOrgModelsManage))
```

Then add the matching gateway entry. See [url-pattern.md](./url-pattern.md).

## Running it

- Ports, Compose files, profiles, metrics and dashboards: [infra.md](../reference/infra.md).
- Backend deployment, secrets and troubleshooting: [deployment.md](../deployment.md).
- Settings: [configuration contract](../reference/configuration-contract.md).
- The web apps: [`tokevo-web`](../../../tokevo-web/README.md) and [`tokevo-admin`](../../../tokevo-admin/README.md).

All services use `contract/serviceruntime` for metrics, OpenTelemetry traces and optional Pyroscope profiles, and log JSON. One trace spans gateway and core.

## Where to look

| Topic | Path |
|---|---|
| Gateway router and proxy | [`services/gateway/internal/server/server.go`](../../services/gateway/internal/server/server.go) |
| Gateway settings | [`services/gateway/internal/server/config.go`](../../services/gateway/internal/server/config.go) |
| Gateway route table | [`services/gateway/internal/server/route_policies.go`](../../services/gateway/internal/server/route_policies.go) |
| Token signing | [`services/gateway/internal/delegation/`](../../services/gateway/internal/delegation/) |
| Token claims and verifier | [`services/contract/authz/delegation/`](../../services/contract/authz/delegation/) |
| Auth routes | [`services/auth/internal/http/server.go`](../../services/auth/internal/http/server.go) |
| Role engine | [`services/auth/internal/domain/rbac/`](../../services/auth/internal/domain/rbac/) |
| Core start-up and jobs | [`services/core/internal/bootstrap/runtime/run.go`](../../services/core/internal/bootstrap/runtime/run.go) |
| Core `/v1` routes | [`services/core/internal/bootstrap/httpserver/routes/v1/v1_route.go`](../../services/core/internal/bootstrap/httpserver/routes/v1/v1_route.go) |
| Core's token check | [`services/core/internal/handlers/platform/middleware/accept_gateway_jwt.go`](../../services/core/internal/handlers/platform/middleware/accept_gateway_jwt.go) |
| Forwarding | [`services/core/internal/handlers/inference/passthrough/`](../../services/core/internal/handlers/inference/passthrough/), [`services/core/internal/infra/inference/`](../../services/core/internal/infra/inference/) |
| Core's internal routes | [`services/core/internal/handlers/platform/internalapi/`](../../services/core/internal/handlers/platform/internalapi/) |
| Billing routes | [`ee/services/billing/internal/http/server.go`](../../../ee/services/billing/internal/http/server.go) |
| Ledger operations | [`ee/services/billing/internal/infrastructure/ledger/store.go`](../../../ee/services/billing/internal/infrastructure/ledger/store.go) |
| Billing protocol checks | [`services/contract/billingcontract/`](../../services/contract/billingcontract/) |
| Lite launcher | [`services/lite/internal/launcher/`](../../services/lite/internal/launcher/) |
