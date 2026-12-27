# HTTP API reference

The routes of the gateway, core and auth: who may call them, and what is surprising about them.
Request and response shapes are in the generated OpenAPI files,
[`services/core/swagger`](../../services/core/swagger/swagger.json) and
[`services/auth/swagger`](../../services/auth/swagger/swagger.json) (which covers only part of auth's
routes), and in the page linked from each section.

## How routes are registered

Every gateway and core route goes through `contract.Registrar` (`services/contract/registry.go`), which
calls gin and records a `RoutePolicy` in a process-wide manifest. The manifest is the source of truth
for a path's authorization. Direct `gin.GET/POST/…` calls in production code fail CI
(`services/tools/routemanifest`).

| Tree | File |
|---|---|
| Core root / non-`/v1` | `services/core/internal/bootstrap/httpserver/http_server.go` |
| Core `/v1` | `services/core/internal/bootstrap/httpserver/routes/v1/v1_route.go` |
| Core `/v1/admin` | `services/core/internal/bootstrap/httpserver/routes/v1/admin/admin_route.go` |
| Gateway mounts | `services/gateway/internal/server/server.go` |
| Gateway policy table | `services/gateway/internal/server/route_policies.go` |

**Auth does not use the registrar.** `newAuthProxy` in `services/auth/internal/http/server.go`
dispatches by method and prefix across `handle*Routes` helpers, so auth has no manifest.

## Reading the tables

`Auth` is the `RoutePolicy.AuthzKind` (`services/contract/manifest.go`):

| Value | Meaning |
|---|---|
| `none` | Public, no credential |
| `auth-only` | Valid JWT or API key, no permission check |
| `apikey-or-jwt` | Frozen public API: `Bearer <jwt>` or `Bearer sk_…` |
| `permission` | The gateway checks a named RBAC permission at a scope |
| `internal-email` | The caller's verified email must be in a domain of `INTERNAL_EMAIL` (empty by default: no domain is internal) |
| `otlp-apikey` | API key checked by the OTLP middleware inside core |

RBAC scopes are `platform`, `org` and `team` (`RoutePolicy.ScopeKind` + `ScopeSource`,
`rbac.validScopeKinds`). Usage limits are a separate model with its own scopes, spelled `organization`;
see [usage-metering.md](./usage-metering.md).

**FROZEN** (`RoutePolicy.Frozen: true`) marks the stable public API: path, method, shapes, accepted
`Authorization` forms and SSE event names do not change.
`services/core/internal/bootstrap/httpserver/routes/v1/frozen_api_pin_test.go` pins method and path.

---

# Gateway (`tokevo/gateway`)

The only service with host-published ports: `:8080` (`HTTP_PORT`), metrics `:9092` (`METRICS_PORT`).

## Mounted on the gateway itself

All are `GET` and public.

| Path | Notes |
|---|---|
| `/healthz`, `/healthcheck` | Always 200 |
| `/readyz` | 503 unless core and auth both answer `/readyz` |
| `/.well-known/tokevo-authz-jwks.json` | Public keys of the gateway delegation JWT; core reads it from `TOKEVO_DELEGATION_JWKS_URL` |

## Proxy mounts

`serviceruntime.MountProxy` registers each prefix bare and as `<prefix>/*path`, for every common method.
Upstream CORS headers are removed; only the gateway's own apply (`CORS_ALLOWED_ORIGINS`).

| Prefix | Upstream |
|---|---|
| `/api/auth/**`, `/auth/**` | auth (`TOKEVO_AUTH_URL`), same handlers |
| `/v1/me/identity`, `/v1/me/organizations`, `/v1/me/active-organization` | auth |
| `/swagger`, `/api/swagger` | core (`TOKEVO_CORE_URL`) |
| `/api/core` | core, path rewritten to `/v1` |
| everything else | core (`gin.NoRoute`) |

## Gateway authorization table

`gatewayRoutePolicies` in `services/gateway/internal/server/route_policies.go`. Exact paths outrank
prefixes and longer prefixes outrank shorter ones; the first match wins. An empty `Method` matches any.

### Public (forwarded without identity)

| Method | Match |
|---|---|
| any | `/swagger`, `/api/swagger` (prefix) |
| POST | `/v1/auth/oidc/token` (sign-in code exchange; the code and PKCE verifier are the proof) |
| GET | `/.well-known/oauth-authorization-server`, `/.well-known/oauth-protected-resource/v1/mcp` |
| POST | `/auth/mcp/register`, `/api/auth/mcp/register` |
| POST | `/v1/integrations/github/webhook` (HMAC, checked in core) |
| POST | `/v1/billing/webhooks/stripe`, `/v1/billing/webhooks/airwallex` (signature, checked in billing) |
| GET | `/v1/billing/checkout/` (prefix) |
| GET | `/v1/auth-config`, `/v1/status`, `/v1/version`, `/v1/healthz`, `/v1/readyz`, `/healthcheck` |

### Caller-self (auth required, no permission)

| Method | Match |
|---|---|
| GET | `/v1/me/identity`, `/v1/me/permissions`, `/v1/me/organizations` (permissions is served by core, the others by auth) |
| PUT | `/v1/me/active-organization` (auth) |
| POST | `/v1/me/bootstrap` |
| GET | `/v1/me/org-provider-models`, `/v1/me/mcp-activity`, `/v1/agent-pool/launch-auth` |
| any | `/v1/me/captures` (management-class, active organization) |
| any | `/v1/invites/` (no organization scope: the caller is not a member yet) |
| any | `/v1/usage/me`, `/v1/usage/limits/`, `/v1/usage/teams/`, `/v1/usage/active-org` |

### Permission-gated

Scopes are static. "Management" means a session or a management-class key only.

| Match | Permission |
|---|---|
| `/v1/internal/` | none: the delegation JWT must carry `purpose=core-access` |
| **Platform scope** | |
| `/v1/admin/providers`, `/v1/admin/models` | `admin.models.manage` |
| `/v1/admin/config`, `/status`, `/traffic-policy`, `/audio-settings`, `/sign-in-methods` | `admin.settings.manage` |
| `/v1/admin/users`, `/directory`, `/audit` | `admin.users.manage` |
| `/v1/admin/analytics`, `/organizations`, and `/v1/admin` as the fallback | `admin.workspace.manage` |
| **Org scope** | |
| `/v1/admin/rbac`, `/v1/admin/active-org` (fallback) | `org.admin` |
| `/v1/admin/active-org/usage`, with [`/usage/metrics`](usage-metrics.md) for Prometheus | `org.usage_limits.manage` |
| `/v1/admin/active-org/usage/analytics/activity`, `/sessions` (Insights) | `org.admin` |
| `/v1/admin/active-org/usage-limits/webhook` | `org.usage_limits.manage`, management |
| `/v1/admin/active-org/usage-report*`, `/capture-*`, `/captures*`, `/guardrail*` | `org.admin`, management |
| `/v1/admin/active-org/provider-credentials`, `/byok-templates` | `org.providers.manage`, management |
| `/v1/admin/active-org/model-prices` | `org.models.manage`, management |
| `/v1/admin/active-org/byok/usage` (GET) | `org.billing.view`, management |
| `/v1/admin/active-org/byok/budget-usage` (GET) | `org.usage_limits.manage`, management |
| `/v1/admin/active-org/members`, `/teams`, `/teams/*`, `/team-kinds` (GET) | `org.members.view` |
| `/v1/admin/active-org/members/` (POST: disable, enable) | `org.admin`, management |
| `/v1/outcomes`, `/v1/workload-runs*` (POST) | `org.outcomes.report` |
| `/v1/outcomes/{id}/verify`, `/v1/workload-experiments/*` (POST) | `org.outcomes.verify`, management |
| `/v1/workload-experiments` (POST) | `org.outcomes.report`, management |
| `/v1/integrations/github` | `org.admin`, management |
| `/v1/billing` (GET, HEAD) | `org.billing.view` |
| `/v1/billing` (other methods) | `org.billing.manage`, management |

### Tenant-context response confirmation

`GET /v1/admin/active-org/teams` and the analytics breakdowns return the resolved `organization_id`
beside `data`. It describes the response and grants nothing. On active-org endpoints it is the
organization the server pinned; on personal and platform endpoints it may echo the caller's filter
(`0` for `organization_id=none`). The console's Teams tab refuses an absent or different value.

### Org-scoped reads (auth required, org pinned, no permission)

| Method | Match |
|---|---|
| GET | `/v1/models` |
| GET | `/v1/generation`, `/v1/generations` |
| POST | `/v1/connect/computers`, `/v1/connect/computers/:id/jobs/:jobId` ([connected computers](connected-computers.md)) |
| GET | `/v1/connect/computers/:id/next` |
| GET | `/v1/prompts`, `/v1/prompts/:name`, `/v1/prompts/:name/versions` ([prompts](prompts.md)) |
| GET | `/v1/usage/active-org/projects` ([projects](projects.md)): the projects the caller used |
| GET | `/v1/outcomes`, `/v1/workload-runs/`, `/v1/workload-experiments` (management-class) |

Core filters rows by the caller's active organization. The generation reads do not need
`org.billing.view`, so that the API key that made a generation can look it up.

---

# Core (`tokevo/core`)

Cluster-private: `:8090` (`CORE_HTTP_PORT` in compose → `HTTP_PORT`), metrics `:9091`. Every
request carries a gateway delegation token; one without it answers 401, whatever the path.

## Root / non-`/v1`

| Path | Auth | Notes |
|---|---|---|
| `/healthz`, `/healthcheck` | none | `/healthz` pings the database after boot |
| `/readyz` | none | 503 when the database is unreachable or migrations are pending |
| `/.well-known/tokevo-authz-jwks.json` | none | Only when JWKS is wired |
| `/api/swagger/*any`, `/swagger/*any` | none | Swagger UI; `/doc.json` is the combined spec |

## `/v1` — FROZEN inference surface

All `apikey-or-jwt`, scope `none`, `Frozen: true`.

| Method | Path | Notes |
|---|---|---|
| POST | `/v1/chat/completions` | OpenAI chat completions |
| POST | `/v1/messages`, `/v1/messages/count_tokens` | Anthropic |
| POST | `/v1/responses` | OpenAI responses |
| GET | `/v1/responses` | Not served: 404, but a WebSocket upgrade gets `426` with code `websocket_not_supported`, so Codex falls back to HTTPS at once |
| GET, DELETE | `/v1/responses/:response_id` | |
| POST | `/v1/responses/:response_id/cancel` | |
| GET | `/v1/responses/:response_id/input_items` | `/items` is a legacy alias |

`model: "tokevo/auto"` is routed when the caller's organization has an enabled policy. The response
names the chosen model in `X-Tokevo-Routed-Model`. No available candidate answers 503, or 403 when
access policies refused every one. See [models.md](./models.md#auto-routing-tokevoauto).

`X-Tokevo-Fallback-Models: a, b` names up to four models to try when the requested one is overloaded, limited or
failing. The answer names the one that served in `X-Tokevo-Routed-Model`. See [fallback](./models.md#fallback).

## `/v1` — System One (TypeSafe Jev)

`POST /v1/systemone` (`{state, model, questions}`) is `apikey-or-jwt` and **not frozen**. It goes only to
a provider of kind `jev`. See [models.md](./models.md#api-dialects).

## `/v1` — metadata

| `GET` | Auth | Notes |
|---|---|---|
| `/v1/version`, `/v1/healthz`, `/v1/readyz` | auth-only (public at the gateway) | |
| `/v1/auth-config` | none | `auth_mode`, `auth_url`, `auth_realm`, `auth_client_id`, `oauth_redirect_uri`, `login_methods` |
| `/v1/status` | none, rate-limited, cached 30 s | Overall state, environment and one state per component. `GET /v1/admin/status` has the details ([platform-status.md](platform-status.md)) |

## `/v1` — models

`GET /v1/models` and `GET /v1/models/catalogs/*modelPublicId` are auth-only at org scope;
`GET /v1/models/providers` is auth-only. The header `X-PROVIDER-DATA: true` returns one row per provider
model. A published alias replaces its model's id in the plain list. See
[models.md](./models.md#public-endpoints).

## `/v1` — images, web tools, voice and media

All `auth-only`. The key endpoints:

| Method | Path | Notes |
|---|---|---|
| POST | `/v1/images/generations`, `/v1/images/edits` | Forwarded byte-for-byte except the model id. Edits are `multipart/form-data`. No `/v1/images/variations` ([media.md](./media.md#images-api)) |
| POST | `/v1/web_search`, `/v1/web_fetch` | Tokevo's own shape, converted per provider and billed per successful call ([web-search.md](./web-search.md)) |
| POST | `/v1/audio/transcriptions` | `multipart/form-data`, billed per second ([voice.md](./voice.md)) |
| POST | `/v1/audio/speech` | `wav` or `pcm`, chunked or SSE; one Realtime turn per sentence |
| GET | `/v1/realtime?model=` / `?intent=transcription` | WebSocket; also accepts a `tkrt_` client secret. Every turn is admitted and settled |
| POST | `/v1/realtime/client_secrets` | |
| POST | `/v1/realtime/calls` | `application/sdp` or multipart; also accepts a `tkrt_` client secret |
| POST | `/v1/realtime/calls/:call_id/hangup` | The call's creator only |
| POST | `/v1/media`, `/v1/media/upload`, `/v1/files` | `/v1/files` is `/v1/media/upload` ([media.md](./media.md)) |
| GET | `/v1/media/:mediaId`, `/v1/media/:mediaId/metadata`, `/v1/files/:mediaId`, `/v1/media/public/:mediaId` | The owner in the owning organization only. `public` is a legacy alias, not a public URL |

`/v1/audio/translations` and the Realtime beta are not served. Media ownership comes from the session's
or key's organization, never from the request; a principal without an organization is refused.

## `/v1` — self

All `auth-only`.

| Method | Path |
|---|---|
| POST | `/v1/me/bootstrap` |
| GET | `/v1/me/org-provider-models` ([byok.md](byok.md#api)), `/v1/me/mcp-activity` ([mcp-observability.md](mcp-observability.md)), `/v1/me/permissions`, `/v1/agent-pool/launch-auth` |
| GET | `/v1/me/org-features`; `?organization_id=` must name an organization the person belongs to, else `403` |
| GET | `/v1/me/captures/summary`, `/exports`, `/exports/preview`, `/exports/:exportId`, `/exports/:exportId/files/*fileName` ([data-capture.md](data-capture.md)) |
| POST | `/v1/me/captures/exports` |

## `/v1` — self-serve organizations

`GET` and `POST /v1/organizations` (`auth-only`, 100 requests a minute) list the caller's organizations
and create one with the caller as owner.

## `/v1/invites` — joining an organization

`GET /v1/invites/:token` shows an invitation and `POST /v1/invites/:token/accept` joins. Both need a
signed-in caller; the single-use token and the recipient's own address are the authorization.

## `/v1/mcp` — the Insights MCP server

See [insights-mcp.md](insights-mcp.md).

## `/v1` — outcomes, runs and comparisons

| Method | Path |
|---|---|
| POST, GET | `/v1/outcomes` ([value-outcomes.md](value-outcomes.md)) |
| POST | `/v1/outcomes/:outcomeId/verify` |
| POST | `/v1/workload-runs`, `/v1/workload-runs/:runId/end` |
| GET | `/v1/workload-runs/:runId` |
| POST | `/v1/workload-experiments`, `/v1/workload-experiments/:experimentId/promote` |
| GET | `/v1/workload-experiments/:experimentId` |
| GET, POST | `/v1/integrations/github` |
| GET | `/v1/integrations/github/evidence` |

All but the first row are described in [token-economics.md](token-economics.md).

## `/v1/billing` — the billing service

Served by billing when it is switched on. See
[the billing documentation](../../../ee/docs/billing.md).

## `/v1/usage` — caller-facing

All `GET` and `auth-only`.

| Path | Notes |
|---|---|
| `/v1/usage/me`, `/v1/usage/me/daily`, `/v1/usage/me/teams` | |
| `/v1/usage/me/activity` | Per-bucket `estimated_cost_usd`; `granularity=5min\|hour\|day`, filters `model`, `provider`, `api_key_id` (`none` = unattributed) |
| `/v1/usage/me/requests` | `limit`, `cursor`, `model`, `provider`, `status=success\|error`, `api_key_id`, dates |
| `/v1/usage/me/keys`, `/v1/usage/me/keys/:apiKeyId` | Per-key totals; one key's totals, daily series and recent generations (`none` = unattributed) |
| `/v1/usage/limits/current`, `/v1/usage/limits/mine` | |
| `/v1/usage/active-org`, `/trends/daily`, `/members` | See below |

`/v1/usage/active-org*`, analytics included, answers 403 when the organization's
`member_usage_transparency` feature is off (`PATCH /v1/admin/organizations/:id/features`). It is **on by
default**.

### The analytics family

The same reads mount on five surfaces: `/v1/usage/me/analytics`, `/v1/usage/teams/:teamId/analytics`,
`/v1/usage/active-org/analytics`, `/v1/admin/active-org/usage/analytics` and `/v1/admin/analytics`
(platform).

| `GET <surface>/…` | Notes |
|---|---|
| `summary`, `series`, `breakdown`, `reliability`, `reliability/series` | [usage-metering.md](usage-metering.md#usage-analytics) |
| `value` | Spend against outcomes ([value-outcomes.md](value-outcomes.md)) |
| `waste` | Spend worth a look: failed, stopped, sent again and cut short ([usage-metering.md](usage-metering.md#spend-worth-a-look)) |
| `forecast` | This month at the current pace, and unusual days ([usage-metering.md](usage-metering.md#forecast-and-unusual-days)) |
| `cache` | What prompt caching saved after its own cost ([usage-metering.md](usage-metering.md#cache-savings)) |
| `tools` | Routed usage, adoption and client activity, reported separately |
| `routing` | The `tokevo/auto` report ([models.md](models.md#routing-report)) |
| `export/focus` | Usage as a FOCUS 1.5 file, CSV or JSON, up to 92 days ([focus-export.md](focus-export.md)) |
| `requests` | me and organization admin only; accepts `routed=true`, `route_tier`, `route_reason` |
| `cost-to-serve` | Organization admin and platform only |
| `activity/summary`, `activity/heatmap` | Insights: organization admin and platform, when the feature is on |
| `sessions`, `sessions/:sessionId[/timeline\|/summary]`, `activity/members`, `activity/series`, `activity/insights`, `activity/digest`, `POST activity/digest/regenerate` | Insights: organization admin only ([insights-data-model.md](insights-data-model.md)) |

- `waste`, `cache`, `tools`, `routing`, and any read filtered by `agent_id` or `tag` cover at most 92 days.
- Every surface but platform accepts `agent_id` (`none` = unassigned) and `by=agent`. Request rows carry
  `agent_type`, `agent_id` and `agent_revision` as recorded at admission
  ([analytics.md](../architecture/analytics.md#agent-attribution)).
- Every surface with `by=tag` accepts `tag` (`none` = untagged); the value, sessions and digest reads
  refuse it ([tags.md](tags.md#analytics)).
- The caller's own Insights reads are `activity/summary`, `activity/heatmap`, `activity/digest`,
  `sessions` and `sessions/:sessionId[/timeline|/summary]` under `/v1/usage/me/analytics`. They are pinned
  to the caller in the active organization: `user_id` and `team_id` answer 400, and an organization with
  `insights` off answers 403 `insights_disabled`.

## `/v1/generation` — one generation

`auth-only`; the repository's WHERE clause limits rows to the organization.

| `GET` | Notes |
|---|---|
| `/v1/generation?id=<execution_id>` | One generation's tokens, cost, latency, status and finish reason. **404**, never 403, when it is not the caller's |
| `/v1/generations?client_request_id=<v>&limit=<n>` | Find generations by your own id; an empty result is `200 []` |

The fields are in [billing-parity-surfaces.md](../../../ee/docs/billing-parity-surfaces.md).

## `/v1/usage` — platform (internal-email gated)

`RequireInternalEmail` and 100 requests a minute; `RequireAdmin` does **not** apply. All `GET`:
`/v1/usage`, `/by-organization`, `/organizations/:orgId[/trends/daily|/members]`, `/stats`, `/statistics`,
`/trends/daily`, `/leaderboard`, `/users`, `/users/:userId[/enhanced]`.

## `/v1` — OTLP telemetry ingest

`otlp-apikey`: `middleware.OTLPAPIKey` checks the key in core and strips `X-API-Key` and `Authorization`.
`POST /v1/metrics/:taskId/v1/{logs,metrics,traces}` and
`POST /v1/telemetry/users/:userId/v1/{logs,metrics,traces}` accept standard OTLP JSON or protobuf,
optionally gzipped, and never bill. Scope comes from the key, never from the ids in the path; `:taskId` is
a compatibility hint. Invalid auth answers 401; a persistence failure answers a retryable 503. See
[client telemetry](client-telemetry.md).

## `/v1/internal` — gateway → core only

`RequireCoreAccessPurpose()` needs a gateway-minted JWT with `purpose=core-access`:
`GET /v1/internal/runtime-config/:service`,
`POST /v1/internal/environment-report`.

---

# Core `/v1/admin`

| Group | Middleware | Scope |
|---|---|---|
| `adminGroup` | `RequireAdmin()`, 100 requests a minute | platform |
| `orgAdminGroup` | 100 requests a minute; the gateway already checked an `org.*` permission | org |

The manifest records both as `auth-only`; the gate is the gateway permission above.

## Providers (platform, `admin.models.manage`)

| Method | Path |
|---|---|
| GET / POST | `/v1/admin/providers` |
| GET / PATCH / DELETE | `/v1/admin/providers/:providerPublicId` |
| POST | `/v1/admin/providers/preview-models`, `/:providerPublicId/models/preview`, `/:providerPublicId/sync` |
| POST | `/v1/admin/providers/check-models`, `/:providerPublicId/models/check` ([automatic setup](models.md#automatic-setup)) |

## Models (platform, `admin.models.manage`)

Paths are under `/v1/admin/models`. Behaviour is in [models.md](models.md#admin-endpoints). `POST routing-setup`, and
`POST /v1/admin/organizations/:id/insights-setup` (`admin.workspace.manage`), are the last steps of [automatic setup](models.md#automatic-setup). Core also
checks the permission on the `router` routes.

| Method | Path |
|---|---|
| GET | `/catalogs`, `/provider-models`, `/aliases`, `/router`, `/router/suggestions`, `/evals`, `/evals/:evalId`, `/computers` |
| POST | `/evals` |
| DELETE | `/evals/:evalId`, `/computers/:computerId` |
| GET / PATCH | `/catalogs/*modelPublicId`, `/provider-models/:providerModelPublicId` |
| POST | `/catalogs/bulk-toggle`, `/provider-models/bulk-toggle` |
| PUT / DELETE | `/aliases/*modelPublicId` |
| GET / POST | `/virtual` |
| GET / PUT / DELETE | `/virtual/*virtualModelId` |
| PUT | `/router/platform` |
| PUT / DELETE | `/router/organizations/:organizationId` |
| POST | `/router/preview` |
| POST | `/manage/publish` (price and publish up to 50 models of one provider, [automatic setup](models.md#automatic-setup)) |
| GET | `/manage/discovery` |
| POST | `/manage/discovery/:discoveredId/cost-decision`, `/ignore` |
| GET / POST | `/manage/models`, `/manage/models/:modelId/prices`, `/manage/offerings/:offeringId/costs` |
| GET / PATCH | `/manage/models/:modelId` |
| POST | `/manage/models/:modelId/lifecycle`, `/offerings`, `/prices/preview` |
| PUT | `/manage/models/:modelId/offering-order`, `/manage/offerings/:offeringId/price` |
| PATCH | `/manage/offerings/:offeringId` |
| DELETE | `/manage/offerings/:offeringId/costs/manual`, `/sell-override` |

## Users (platform, `admin.users.manage`)

| Method | Path | Notes |
|---|---|---|
| GET | `/v1/admin/users` | The people directory (below) |
| GET | `/v1/admin/users/:id` | Identity, usage, and memberships from core and auth separately, so a sync gap shows |
| GET | `/v1/admin/users/:id/api-keys` | From auth; never a hash |
| GET | `/v1/admin/users/:id/sessions` | Credential leases, CLI device logins, login history |
| POST | `/v1/admin/users/:id/sessions/revoke` | Every session, with its access tokens; audited; refuses yourself. API keys keep working: deactivate the account for those |
| DELETE | `/v1/admin/users/:id/second-factor` | Removes the authenticator and recovery codes; audited; refuses yourself. `sessions` says whether there is one |
| GET | `/v1/admin/users/:id/usage` | Metered usage (`basis: "metered"`), never mixed with client-reported figures |
| GET | `/v1/admin/users/:id/activity` | One timeline of logins, requests, sessions, audit entries and memberships; `kinds` narrows it |
| POST | `/v1/admin/users/:id/activate`, `/deactivate`, `/v1/admin/users/impersonate` | |
| POST / DELETE | `/v1/admin/users/:id/roles/:role` | |
| GET | `/v1/admin/directory/stats`, `/v1/admin/directory/platform-roles` | Header figures; platform role names (`502` when auth cannot answer) |
| GET | `/v1/admin/audit` | `audit_logs`; filters `actor`, `action`, `resource_type`, `resource_id`, `from`, `to` |

Login history is in `login_events`, appended by `POST /v1/me/bootstrap` once per 30 minutes. Origins are
stored as a truncated SHA-256 digest.

### People directory

Filters of `GET /v1/admin/users`, all ANDed in SQL before pagination. A value that cannot be read is
`400`.

| Parameter | Meaning |
|---|---|
| `limit`, `offset`, `search`, `ids`, `enabled` | |
| `activity` | `active_today`, `idle_14d`, `never_logged_in`, `never_requested`, `errors_24h` |
| `sort` | `last_active`, `requests`, `created`, `name` |
| `window` or `start_date` / `end_date` | `7d`, `30d`, `90d`; at most 92 days. A bare `end_date` includes that day |
| `personal_only` | |
| `org_id` | Numeric or public id. Rows then carry `org_teams` and `org_disabled`, plus `org_disabled_at` for a disabled member |
| `team_id` | Needs `org_id` and must be its team, else `400`. `include_descendants=true` adds sub-teams (`teams.ancestor_ids`) |
| `org_role` | Comma list of `owner`, `admin`, `billing_admin`, `member`. `owner` is `organizations.owner_id`; the others match non-owners. Without `org_id` it covers live company organizations only |
| `include_disabled` | With `org_id`, lists disabled members (`organization_members.disabled_at`), which are left out by default |
| `platform_role` | Comma list of role names or `none`: direct, unexpired platform assignments, read from auth. `502` when auth cannot answer. Rows carry `platform_roles` |

There is no "has no API key" filter, because keys live in auth and the totals would be wrong.

## Multi-org (platform, `admin.workspace.manage`)

The platform creates, renames, archives and re-owns organizations. It never touches an organization's
members, roles or settings.

| Method | Path under `/v1/admin/organizations` |
|---|---|
| GET / POST | (root). GET takes `search` (name, slug or public id) and `limit` |
| PATCH | `/:id` |
| GET | `/:id/teams`: names only, for the People filter |
| POST | `/:id/archive`, `/:id/unarchive`, `/:id/admins`, `/:id/owner`, `/:id/impersonate-owner` |
| GET / PATCH | `/:id/features`, `/:id/internal-model` |
| GET / PUT | `/:id/byok`; DELETE `/:id/byok/credentials/:credId`; GET `/v1/admin/byok/organizations` ([byok.md](byok.md)) |
| GET | `/:id/capture`; PUT `/:id/capture-settings` ([data-capture.md](data-capture.md)) |
| GET | `/:id/guardrails`, `/v1/admin/guardrails/organizations`; GET / PUT `/v1/admin/guardrails/platform` ([guardrails.md](guardrails.md)) |
| GET / PUT | `/:id/claude-pool`; GET `/:id/claude-pool/summary` ([claude-pool-operations.md](claude-pool-operations.md)) |
| GET / POST | `/:id/claude-pool/credentials`; POST `/:id/claude-pool/credentials/:credentialId/pause`, `/resume`, `/revoke` |

- Creating an organization **requires** `owner_email`, because only an owner can administer it.
- `/:id/owner` assigns, transfers and recovers ownership. It answers 409 for a member disabled in the
  organization (auth's code is `member_disabled`).
- `/:id/impersonate-owner` mints a session as the owner. It is the one path from platform scope into an
  organization. It needs `ADMIN_IMPERSONATION_ENABLED`, writes an audit row (`impersonate_user`,
  `via: organization_owner`), carries no refresh token, and answers `400 no_owner` when there is none.

## Active org (org scope — no `RequireAdmin`)

The permission for each path is in [the gateway table](#permission-gated). Handlers check again that a
policy targets the active organization, one of its teams, members or agents, and apply the limit
hierarchy. Paths are under `/v1/admin/active-org`.

| Method | Path |
|---|---|
| GET / POST | `/usage-limits/policies` (an agent policy also takes `tag_match`, and `tag_key` with `allocation: "per_tag"`; see [budgets by tag](../architecture/usage-budgets.md#agent-budgets-by-request-tag)) |
| PATCH / DELETE | `/usage-limits/policies/:policyId` |
| GET | `/usage-limits/policies/:policyId/adjustments`, `/breakdown`, `/events`; `/usage-limits/effective`, `/workspace` |
| POST | `/usage-limits/windows/:windowId/reset` (optional `{"note"}`), `/extend` (`{"amount_usd", "note"?}`; 409 for a closed window or a rolling or non-USD budget) |
| PUT | `/usage-limits/settings` |
| GET / PUT | `/usage-limits/webhook` ([budget-webhooks.md](budget-webhooks.md)) |
| GET / POST | `/usage-reports`; GET `/usage-reports/:reportId[/report.html\|/report.zip]`; GET / PUT `/usage-report-settings` ([usage-reports.md](usage-reports.md)) |
| GET | `/usage`, `/usage/trends/daily`, `/usage/members` |
| GET | `/members` (`?include=teams` adds each member's teams), `/members/suspended` |
| PUT / DELETE | `/members/:user_id` (PUT changes an existing member's role, else 404) |
| POST | `/members/:user_id/disable`, `/enable` |
| GET / PUT | `/settings` |
| POST | `/backfill` |
| GET / POST | `/domains`; POST `/domains/:domainId/verify`; PATCH / DELETE `/domains/:domainId` ([verified domains](organization-domains.md)) |
| GET / PUT / DELETE | `/sso` ([enterprise SSO](enterprise-sso.md)) |
| GET / POST | `/invites`; DELETE `/invites/:invite_id`; POST `/invites/:invite_id/deliver`; PATCH `/invites/:invite_id/teams` |
| GET / POST | `/teams`, `/team-kinds`; PATCH / DELETE `/teams/:teamId`, `/team-kinds/:kindId` |
| GET | `/teams/:teamId/members`, `/teams/:teamId/delete-impact` |
| PUT / DELETE | `/teams/:teamId/members/:userId` |
| POST | `/teams/:teamId/archive`, `/unarchive`, `/move`, `/transfer-ownership` |
| * | `/guardrails*`, `/guardrail-settings*` ([guardrails.md](guardrails.md)) |
| * | `/prompts*` ([prompts.md](prompts.md)) |
| * | `/projects*`, `/weekly-summary*` ([projects.md](projects.md)) |
| * | `/capture-settings`, `/capture-destination*`, `/captures*` ([data-capture.md](data-capture.md)) |
| * | `/provider-credentials*`, `/byok*`, `/model-prices*` ([byok.md](byok.md#api)) |
| GET | `/mcp-activity` ([mcp-observability.md](mcp-observability.md)) |

- **Member rows** carry `is_self` on the caller's own row and `disabled_at`. Only the owner and admins see
  disabled members, `last_login_at` and `sync_state` (`pending` or `rejected`).
- **Teams**: a delete is refused while any sub-team exists, archived ones included; an archive only while a
  live one does. `/unarchive` returns the team under its parent, or to the top level when the parent is
  archived or gone or the place is deeper than five levels.

### Member writes

`authorizeMemberMutation` applies to a role change, removal, disable and enable:

| Refusal | When |
|---|---|
| 400 | The target is the owner: transfer ownership instead |
| 403 `self_member_mutation` | The target is yourself |
| 403 `org_admin_required` | The caller is neither the owner nor an enabled admin |
| 403 `owner_required` | The target is an admin, or becomes one, and the caller is not the owner |

One core transaction locks the organization and both roster rows, applies the rule, writes the roster and
queues a fact for auth. The request then delivers that fact itself, for up to 5 s:

| Answer | Meaning |
|---|---|
| 200 (204 for remove) | Auth applied it |
| 202 `{"state":"pending"}` | Committed; the dispatcher still delivers it, and the roster shows `sync_state: "pending"`. A repeated disable or enable answers from the newest fact and records nothing new |
| 409 with auth's `code` | Auth refused it: `last_team_owner` (a team would have no healthy owner) or `owner_floor` (the organization would not). A refused disable is undone in core |

Two late refusals are **not** undone. After a 202, core keeps the change and the row shows
`sync_state: "rejected"` ("Not applied"), so an administrator must act again. After a refused removal, core
no longer lists the member while auth still holds the membership.

**Disabling a member** keeps the role and team places. Auth then:

- treats the membership as absent in every organization-scoped check;
- disables the member's API keys bound to that organization
  (`disabled_reason = org_membership_disabled`); enabling turns back on only those;
- revokes the sessions recorded against that organization and clears it as the active one. The person stays
  signed in elsewhere.

Meanwhile no key of that member bound to the organization validates, the member's own
`POST /api/auth/api-keys/{id}/enable` answers 409 `api_key_disabled_by_organization`, the member does not
count toward an owner floor, and team ownership cannot move to them (`member_disabled`). Facts carry the
state only, never a role, so a concurrent role change is not overwritten.

**Removing a member** gives every unrevoked organization-bound key the permanent reason
`org_membership_removed`; nothing re-enables it, not even a new invitation. Keys bound elsewhere are
untouched.

## Invites (platform)

`GET /v1/admin/invites`, `/pending-count`; `GET` / `DELETE /v1/admin/invites/:id`;
`POST /v1/admin/invites/:id/approve`, `/reject`. These forward to auth, which owns
`tokevo_auth.invite_requests`.

## Config and domain mappings (platform)

Except the last row, core and the gateway both check `admin.settings.manage`.

| Method | Path |
|---|---|
| GET | `/v1/admin/config`, `/v1/admin/config/environment`, `/v1/admin/status` |
| POST | `/v1/admin/config/reload-env` |
| PATCH | `/v1/admin/config/:key` |
| DELETE | `/v1/admin/config/:key/override` |
| GET / PUT | `/v1/admin/traffic-policy`, `/v1/admin/sign-in-methods`, `/v1/admin/audio-settings` ([voice.md](./voice.md#settings)) |
| DELETE | `/v1/admin/traffic-policy/override`, `/v1/admin/sign-in-methods/override`, `/v1/admin/audio-settings/override` |
| GET / POST | `/v1/admin/domain-mappings`; DELETE `/v1/admin/domain-mappings/:id` |

`traffic-policy` edits `INFERENCE_TRAFFIC_POLICY` and `INFERENCE_COOLDOWN_MAX` as structured fields and
applies online. An `override` DELETE returns to the deployment value.

## Usage limits — platform tier (platform)

`GET` / `POST /v1/admin/usage-limits/policies`; `PATCH` / `DELETE /v1/admin/usage-limits/policies/:id`;
`POST /v1/admin/usage-limits/windows/:id/reset`; `GET /v1/admin/usage-limits/effective`.

## Billing operations (platform, `admin.workspace.manage`)

| Method | Path | Use |
|---|---|---|
| GET / POST | `/v1/admin/billing/settlements/:execution_id`, POST `…/repair` | Read or repair one settlement |
| GET / POST | `/v1/admin/billing/pricing-breakers`, POST `…/clear` | List tripped overage breakers; clear one with `producer`, `provider`, `pricing_version`, `reason` (audited; `404` when not tripped) |
| * | `/v1/admin/billing/ops/*` | Wallets, deposits, refund orders, disputes, fee schedules, webhook inbox, report ([billing](../../../ee/docs/billing.md)) |

## RBAC administration (org scope, `org.admin`)

Forwarders to auth, the single RBAC store. Paths are under `/v1/admin/rbac`.

| Method | Path |
|---|---|
| GET | `/audit`, `/permissions`, `/permissions/:permissionId/roles` |
| GET | `/principals/:principalKind/:principalId/assignments`, `/effective-permissions` |
| GET / POST | `/roles`, `/assignments`, `/scope-role-grants` |
| GET / PUT / DELETE | `/roles/:roleId` |
| POST | `/roles/:roleId/inherits` |
| DELETE | `/roles/:roleId/inherits/:parentRoleId`, `/assignments/:assignmentId`, `/scope-role-grants/:grantId` |

---

# Auth (`tokevo/auth`)

Cluster-private: `:8092` (`AUTH_HTTP_PORT` in compose → `HTTP_PORT`), metrics `:9093`, schema
`tokevo_auth`. An unknown route answers `404 {"error":"auth route not found"}`, or goes to core when
`TOKEVO_AUTH_ENABLE_CORE_COMPAT=true`.

**Every `/api/auth/...` path also answers at `/auth/...`.** Only the first form is listed.

Service-local: `GET /healthz` (always 200), `/readyz` (pings the database), `/openapi.json`, `/swagger.json`.

## Authorization, identity and tokens

| Method | Path | Notes |
|---|---|---|
| POST | `/api/auth/authorize` | The gateway's authorization check |
| GET | `/v1/me/identity`, `/api/auth/identity` | Same handler. `/api/auth/me` redirects to it (308) |
| POST | `/api/auth/validate-api-key` | |
| GET | `/v1/me/organizations` | |
| PUT | `/v1/me/active-organization` | Membership is checked before `active_organization_id` is written |
| POST | `/api/auth/preview-login` | 404 unless `PREVIEW_AUTH_MODE=local` |
| POST | `/api/auth/refresh-token` | Reads `refresh_token` from the body, else the cookie; rotates it |
| POST | `/api/auth/logout` | Ends the session of the `refresh_token` in the body, else the cookie: its access tokens are [refused at once](session-security.md#ending-a-session) |

## Sign-in methods

`GET /api/auth/signin-methods` says which are on.

| Paths under `/api/auth` | Method |
|---|---|
| `/google/start`, `/google/token`, `/google/link` | Google |
| `/email-code/start`, `/email-code/verify` | One-time code by email |
| `/password/login`, `/register`, `/forgot`, `/reset`, `/verify-email`, `/verify-email/resend`, `/capabilities` | Password |
| `/sso/discover` | Finds an organization's identity provider ([enterprise-sso.md](enterprise-sso.md)) |
| `/cli/sessions` (POST), `/cli/sessions/lookup` (GET), `/cli/sessions/approve`, `/cli/sessions/token`, `/cli/api-keys` (POST) | CLI login by browser approval; the last creates the CLI's API key |

## Applications and MCP

| Paths under `/api/auth` | Documented in |
|---|---|
| `/apps/eligibility`, `/apps/organization`, `/apps/directory-tokens`, `/apps/delegations`, `/directory/v1/members`, `/directory/v1/events` | [connected-applications.md](connected-applications.md) |
| `/mcp/authorize`, `/token`, `/register`, `/config`, `/identity`, `/clients/*`, `/connections`, `/organization-settings`, `/service-tokens` | [insights-mcp.md](insights-mcp.md) |

## API keys

The credential is the caller, who must own the key.

| Method | Path under `/api/auth` | Notes |
|---|---|---|
| GET / POST | `/api-keys` | GET takes `include_system=true`, or `ids=a,b` (at most 200) for just those keys, and returns `caller_ip`, the address Tokevo sees. POST takes `allowed_ips` |
| PATCH | `/api-keys/{id}` | `allowed_ips`: see [Allowed addresses](#allowed-addresses) |
| GET / DELETE | `/api-keys/{id}` | `DELETE ?permanent=true` removes a revoked key |
| POST | `/api-keys/{id}/disable`, `/enable`, `/bind` | |
| PUT | `/api-keys/{id}/agent` | `agent_type`, `agent_label`, `expected_revision`; 409 `agent_revision_stale`, 400 `agent_not_applicable` on management keys |
| GET | `/api-keys/agents` | `scope=me`, or `scope=org` with `org.usage_limits.manage`; key names and owners need `org.admin` (`can_view_identities`). `linked_keys` counts active keys; at most 100 are listed per group, inactive ones with `include_inactive=true` |
| POST | `/system-key` | |

The prefix is `API_KEY_PREFIX` (default `sk_live`). Default and maximum lifetimes are `API_KEY_DEFAULT_TTL`
and `API_KEY_MAX_TTL` (both 90 days).

### Key class

`kind` is set at creation:

| `kind` | May invoke |
|---|---|
| `inference` (default) | `/v1/chat/completions`, `/v1/messages`, `/v1/responses`, `/v1/images/*`, `/v1/audio/*`, `/v1/realtime*`, `/v1/systemone`, `/v1/web_search`, `/v1/web_fetch` |
| `management` | Control plane only, within its owner's permissions. Administration (`/v1/admin/*`, `/api/auth/admin/*`, `/api/auth/rbac/*`, `/api/auth/service-tokens`, `/api/auth/service-accounts`) needs this class or a session: an inference key gets 403 `inference_key_on_management_route`. On an inference route the **gateway** answers 403 `management_key_on_inference_route` |

`/api/auth/identity` returns the class as `key_class`, with the canonical `api_key_id` that becomes the
`tokevo.principal.api_key_id` claim. An identity without a class is refused with `api_key_class_unverified`,
which means mismatched versions: deploy auth before the gateway
([url-pattern.md](../architecture/url-pattern.md)).

### Allowed addresses

`allowed_ips` holds at most 20 IPv4 or IPv6 addresses and CIDR ranges ([ADR-0024](../../../docs/adr/0024-api-keys-limited-by-address.md)).
Empty accepts any address. Any other caller gets **403** `ip_not_allowed` on every route, with the address Tokevo saw; an
unknown address is refused too. Telemetry upload answers 401 and may use an answer that is up to a minute old.

- `PATCH` replaces the list; `[]` clears it. A bad entry, or a range of every address, is **400** `invalid_allowed_ips`.
- It needs a session or a management key. An inference key gets **403** `inference_key_cannot_change_allowed_ips`.
- The address is the direct peer's, or the forwarded one when the peer is in `TOKEVO_GATEWAY_TRUSTED_PROXIES`
  (`TOKEVO_LITE_TRUSTED_PROXIES` on Lite).

### Reversible disable vs. revoke

| | Column | Reversible |
|---|---|---|
| Disable | `disabled_at` | **Yes**: `/enable` clears it. Repeating it keeps the first instant |
| Revoke (`DELETE`) | `revoked_at` | No: `/enable` answers **409** |

Every credential path refuses both. `status` is `active`, `disabled`, `expired` or `revoked`; the terminal
states win. `last_used_at` is written at most once per key every 5 minutes and never for a refused key.

### Organization binding

A key binds to exactly **one** billing subject, and a database trigger makes the binding **immutable**. The
rules are in [billing-subject-contract.md](../../../ee/docs/billing-subject-contract.md) §3.
`POST /api/auth/api-keys` picks the organization in this order:

1. an explicit `organization_id`, checked against the caller's memberships;
2. the caller's active organization, checked again;
3. their only organization;
4. in several with none active: **400** `organization_required`;
5. in none: a personal-organization provisioning intent (below).

| Field | Meaning |
|---|---|
| `billing_subject_id` | The payer (`org_…`). Absent means unbound |
| `organization_id` | The numeric RBAC and analytics scope, **not** the payer |
| `binding_state` | `bound`; `pending_org` (not yet: unusable everywhere); `legacy_unbound` (free models only, excluded from billing enrollment) |
| `unbound` | `true` when there is no payer |
| `binding_required_after` | `API_KEY_BINDING_DEADLINE`, on unbound keys, when configured |
| `provisioning_state` | The intent's state, while the key waits on one |

An unbound key can only be bound (`POST /api/auth/api-keys/{id}/bind`, `{"organization_id": N}`),
disabled, revoked or deleted. Any other change, `/enable` included, answers 409
`api_key_binding_required`. Binding a bound key answers 409 `binding_immutable`: revoke it and create
another.

### Personal-org provisioning

The first key of a user with no organization answers **201** with `binding_state: "pending_org"` and a real
secret. Until provisioning completes, inference answers:

| Condition | Response |
|---|---|
| `REQUESTED`, `PROVISIONED_CORE` or `PROVISIONED_BOTH` | **503** + `Retry-After`, `org_provisioning_pending` |
| `BLOCKED`, `FAILED` or `ABANDONED` | **403** `org_provisioning_failed` |

Core drives the `/internal/org-provisioning-intents/*` routes, only with `ORG_PROVISIONING_ENABLED=true` on
core and auth (default `false`). When it is off, auth refuses the first key. The handshake is in
[billing-subject-contract.md](../../../ee/docs/billing-subject-contract.md) §2.3.

## Agents (service accounts)

Every route acts in the caller's ACTIVE organization and refuses an agent key
(`403 service_account_forbidden`). Another organization's agent is `404 agent_not_found`. **Manage** means
`org.agents.manage`, or `team.admin` at the team that owns the agent; otherwise `403 permission_denied`.
See [Agents on service accounts](./agents.md).

| Method | Path under `/api/auth/service-accounts` | Needs | Notes |
|---|---|---|---|
| GET | (root), `/{id}` | `org.members.view` | Carry `can_manage`; the list adds `can_manage_org_agents` and `manageable_team_ids` |
| POST | (root) | Manage the requested owner | `name`, `description`, `team_id`, `capture_mode` (`inherit` default, `metadata_only`, `off`), `first_key {name, expires_in_days}`. `201` with the one-time `secret`. `400 invalid_name` / `team_not_in_organization` / `invalid_capture_mode`, `409 name_taken` |
| PATCH | `/{id}` | Manage | `expected_revision` required, `409 revision_stale`. Edits `name`, `description`, `capture_mode` ([ceiling](./data-capture.md#an-agents-ceiling)); the owner is fixed |
| DELETE | `/{id}` | Manage | Revokes every key; usage history stays |
| POST | `/{id}/disable`, `/enable` | Manage | Disable refuses every key at once |
| GET / POST | `/{id}/keys` | Manage | `expires_in_days` 1 to 365, clamped to `API_KEY_MAX_TTL`. `409 agent_unavailable` / `key_limit` (10 active), `429 issuance_rate`. POST takes `allowed_ips`; GET returns `caller_ip` |
| PATCH | `/{id}/keys/{keyId}` | Manage | `allowed_ips` ([rules](#allowed-addresses)). `404 key_not_found` |
| DELETE | `/{id}/keys/{keyId}` | Manage | `404 key_not_found` |
| GET | `/{id}/activity` | Manage | The agent's `rbac_audit_log` rows |

`GET`, `POST` and `DELETE /api/auth/mcp/service-tokens[/{tokenId}]` need `org.admin` at the named
`organization_id`; see [service tokens](./insights-mcp.md#service-tokens). Scope `tokevo.usage.read` needs
`org.usage_limits.manage` and `tokevo.insights.read` needs `org.admin`. `POST` answers `201` with the
one-time `secret`; `expires_in_days` is 1 to 365 (default 90). Errors: `400 invalid_request` /
`invalid_scopes` / `invalid_expiry` / `invalid_name`, `403 permission_denied`, `404 token_not_found`,
`409 mcp_disabled` / `token_limit` (10 active) / `organization_unavailable`.

## Service tokens and invites

| Method | Path under `/api/auth` | Credential |
|---|---|---|
| GET / POST | `/service-tokens` | Platform admin |
| DELETE | `/service-tokens/{id}` | Platform admin |
| POST | `/service-tokens/validate` | The token being validated |
| POST | `/invites/request`, `/invites/use` | Public |
| GET | `/invites/{token}` | Public |
| GET | `/admin/invites`, `/admin/invites/pending-count` | Platform admin |
| POST | `/admin/invites/ensure-approved`, `/admin/invites/{id}/approve`, `/admin/invites/{id}/reject` | Platform admin |
| GET / DELETE | `/admin/invites/{id}` | Platform admin |

These invites are platform access requests. Organization invitations never appear here.

## Caller-facing RBAC

| Method | Path under `/api/auth/rbac` | Credential |
|---|---|---|
| GET | `/permissions`, `/snapshot` | Any valid credential |
| GET / POST | `/roles`, `/assignments` | Platform admin |
| PUT / PATCH / DELETE | `/roles/{id}` | Platform admin |
| DELETE | `/assignments/{publicId}` | Platform admin |

An organization or team assignment answers `403 platform_scope_only`, because a platform role gives no
access inside an organization. A filter that does not parse answers `400`.

## Internal routes (service-token gated)

Under `/api/auth/internal`. Peer services only, with a token for audience `tokevo-auth`, never a session or
an API key.

| Method | Path | Use |
|---|---|---|
| POST | `/users/{id}/system-key` | Scope `api_keys:system:issue` |
| GET | `/org-provisioning-intents`, `/org-provisioning-intents/{id}` | Core's provisioning driver |
| POST | `/org-provisioning-intents/{id}/transition` | Core's provisioning driver |
| POST | `/organizations/{id}/revoke-keys` | Organization deletion |
| POST | `/organizations`, `/organizations/{id}/members` | Organization sync through core's auth-sync outbox |
| DELETE | `/organizations/{id}/members/{userId}` | Organization sync |
| * | `/teams/{id}` (`owner`, `members`, `members/{userId}`) | Team sync |
| GET | `/users/disabled` | |
| POST | `/users/{id}/deactivate`, `/activate` | The kill switch: it stops API keys and bearer tokens alike |
| GET | `/users/service-principal-names?after=0` | Up to 100 agents by ascending id (`user_id`, `name`, `organization_id`, `deleted`), deleted ones included. Core uses it for labels and [agent budget](../architecture/usage-budgets.md#agent-budgets-by-request-tag) checks |
| * | `/users/directory`, `/users/directory/platform-roles`, `/users/directory/platform-role-names`; `/users/{id}/api-keys`, `/sessions`, `/sessions/revoke`, `/organizations` | The People page |
| GET / PUT / DELETE | `/providers/{provider_id}/api-key` | Scope `provider:read` or `provider:write`. The id must match `^[a-zA-Z0-9_-]{1,64}$` |
| GET | `/invites/approved?email=` | A bare boolean, for core's internal/invited gate |
| POST | `/invites/ensure-approved` | |
| * | `/org-invites*` | Organization invitations |
| * | `/sso-connections/{orgId}[/domains/{domain}]` | [Enterprise SSO](enterprise-sso.md) |
| * | `/idp-sync/status`, `/idp-sync/run` | Identity provider sync |
| * | `/environment-report` | Settings reported for the console |
| POST | `/scopes/purge` | Drops every grant of a deleted scope |
| GET | `/principals/{userId}/scopes` | Needs `kind` and `permission`. Returns `{scope_ids, admin_org_ids, platform_admin, rbac_version}`; cache on `(principal, rbac_version)` |
| POST | `/principals/register` | |
| GET | `/principals/{id}/permission-snapshot`, `/effective-permissions` | |
| GET / POST | `/rbac/roles`, `/rbac/assignments`, `/rbac/scope-role-grants` | |
| GET | `/rbac/role-details`, `/rbac/roles/{id}/detail`, `/rbac/permissions`, `/rbac/permissions/{id}/roles`, `/rbac/audit-log` | |
| PUT | `/rbac/roles/{id}/grants` | |
| POST | `/rbac/roles/{id}/inheritance`, `/rbac/transfer-ownership`, `/rbac/reassign-grants` | |
| DELETE | `/rbac/roles/{id}`, `/rbac/roles/{id}/inheritance/{parentId}`, `/rbac/assignments/{id}`, `/rbac/scope-role-grants/{id}` | |

---

## Related

- Environment variables: [env.md](./env.md)
- Model catalog, providers, forwarding: [models.md](./models.md)
- Metering, limits, analytics: [usage-metering.md](./usage-metering.md)
- Compose topology and ports: [infra.md](./infra.md)
- Architecture: [overview](../architecture/overview.md), [auth](../architecture/auth.md),
  [rbac](../architecture/rbac.md)
