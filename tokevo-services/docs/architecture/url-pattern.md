# URL patterns and route registration

> **Reference**: `services/contract/registry.go`, `services/contract/manifest.go`, `services/contract/principal.go`, `services/gateway/internal/server/route_policies.go`

## Route Registration

Every HTTP route in `services/core` and `services/gateway` MUST be registered through `contract.Registrar.Register`. Direct `gin.GET/POST/...` calls are forbidden — `services/tools/routemanifest` enforces this at CI time (`make lint` → `routemanifest-check`) for core and the gateway. Its `allowedRoutes` list holds the only exceptions, all in the gateway's `server.go`: `/healthcheck`, `/.well-known/tokevo-authz-jwks.json` and the fallback that forwards to core through the gateway's own route table.

```go
r.Register(method, path, RoutePolicy{...}, handler, middlewares...)
```

Companions on the same registrar:

| Method | Use |
|---|---|
| `Register` | Ordinary routes. |
| `RegisterCatchAll` | Proxy mounts (`/api/auth/*path`, `/api/core/*path`). |
| `RegisterFallback` | Root-engine only — the gin `NoRoute` handler. |

A `Registrar` is obtained per-router via `contract.NewRegistrar(router, engine, service, …)`. Never hardcode `*gin.Engine` — let the caller hand you the correct registrar and the correct `contract.Service` tag.

> **`tokevo-auth` is the exception.** It does not use the registrar. `serviceruntime.MountProxy` catches `/api/auth`, `/auth`, the two OAuth discovery documents, `/v1/me/identity`, `/v1/me/organizations` and `/v1/me/active-organization`, and `newAuthProxy` in `services/auth/internal/http/server.go` dispatches with a hand-rolled method+prefix switch. Auth routes therefore never appear in the route manifest, and the rules below do not apply to them.

## RoutePolicy Fields

Every registered route carries a `RoutePolicy` literal. Fill in every field: nothing checks the literal for zero values at boot. What gates the request is the gateway's own table, described in [The Gateway Half](#the-gateway-half).

### AuthzKind

How the route is authorized.

| Value | Meaning |
|-------|---------|
| `AuthzNone` | Explicit public route, no auth |
| `AuthzAuthOnly` | Standard JWT/API-key, no RBAC permission gate. Most routes |
| `AuthzPermission` | RBAC permission check required |
| `AuthzInternalEmail` | Internal-email gate (the platform `/v1/usage/*` surface) |
| `AuthzAPIKeyOrJWT` | FROZEN public-API surface, do not change: `/v1/chat/completions`, `/v1/messages*`, `/v1/responses*` |
| `AuthzOTLPAPIKey` | OTLP API key verified inside core (telemetry ingest) |

`TargetAuthzKind` must equal `AuthzKind` on every route, because `nonstandard_auth.txt` has no entries.

### ScopeKind

The resource scope that gates authorization. **The live RBAC scopes are `platform`, `org` and `team` only.**

| Value | Meaning |
|-------|---------|
| `ScopeNone` | No scope (public and unscoped routes) |
| `ScopePlatform` | Platform-wide |
| `ScopeOrg` | Organization |
| `ScopeTeam` | Team. No route policy uses it; auth and core check team permissions in their handlers |

There are no other scope kinds.

### ScopeSource

Where the gateway finds the scope ID at request time.

| Value | Extraction strategy |
|-------|---------------------|
| `ScopeNotApplicable` | No per-request scope ID (only valid when `ScopeKind == ScopeNone`) |
| `ScopeStatic` | No per-request scope ID — the scope is implied by the caller's active org, or the route is platform-wide. Nearly every org- and platform-scoped policy uses it. |
| `ScopeFromPath` | `ScopeParam` names a path token |
| `ScopeFromBody` | `ScopeParam` names a JSON field on the request body; the gateway buffers and restores the body. Used by `PUT /auth/mcp/organization-settings` |

### ScopeParam

When `ScopeSource` is `ScopeFromPath`: the path-param name (e.g. `"providerPublicId"` → `:providerPublicId` in the path).
When `ScopeSource` is `ScopeFromBody`: the JSON field name on the request body.

How the gateway reads a body scope (`scopeFromBody`, `server/scope_scan.go`):
only a `Content-Type` containing `application/json` or `+json` is read, at
most 1 MiB is buffered (a larger body is forwarded untouched with no scope),
and the top-level `organization_id`/`organizationId`/`org_id`/`orgId`,
`team_id`/`teamId` and `project_id`/`projectId` keys are read in one pass
without decoding the body. The semantics are those of a
`map[string]any` decode: invalid JSON anywhere, or a
number anywhere too large for a float64, gives no scope; the last duplicate
key wins; a zero value falls through to the next spelling; a number counts
only when its float64 value is integral (`1e3` and `1.0` do, a negative
number passes); a string is trimmed and parsed, a negative string is 0, an
overflowing digit string saturates. `scope_scan_corpus_test.go` pins these
with an adversarial corpus and a fuzz target.

### Permission

Required when `AuthzKind == AuthzPermission`. Holds the RBAC permission string — one of the catalog entries (e.g. `"org.admin"`, `"admin.models.manage"`, `"org.usage_limits.manage"`). See [rbac.md](./rbac.md) for the full list.

## The Gateway Half

Registering a policy in core is only half the job. The **gateway** carries its own table, `gatewayRoutePolicies` in `services/gateway/internal/server/route_policies.go`, and that is what actually gates the request before it reaches core:

- Entries are matched by exact path or path prefix, sorted on `init()` so exact beats prefix and longer prefix beats shorter.
- An entry with an empty `Permission` means "authenticated is enough".
- An entry with `Public: true` is forwarded with no credential at all.
- **A route with no matching entry is forwarded with no permission check.**

So: a new gated route needs a `RoutePolicy` in core *and* an entry in `gatewayRoutePolicies`.

### Key class (`KeyClass`)

Orthogonal to RBAC. `Permission` answers *"may this principal do this?"*;
`KeyClass` answers *"may this kind of credential reach this surface at all?"*.
Values match `tokevo_auth.api_keys.kind` and the
`key_class` field of the `/api/auth/identity` payload:

- `contract.KeyClassInference`: routes that buy inference or web search (`/v1/chat/`,
  `/v1/messages`, `/v1/responses`, `/v1/images`, `/v1/audio`, `/v1/realtime`,
  `/v1/systemone`, `/v1/web_search`, `/v1/web_fetch`).
- `contract.KeyClassManagement`: control-plane routes an inference key must not reach.
  Every route under `/v1/admin` and every platform-scope route gets it on `init()`,
  declared or not ([ADR-0027](../../../docs/adr/0027-model-keys-do-not-administer.md)).
  Other routes, such as billing mutations, declare it.
- zero value (`KeyClassUnset`) — no class restriction; any credential class that
  passes authentication and RBAC may call the route.

On a classed route, an **API-key** principal must present exactly the class the
route admits. The wrong class, an unrecognized one *and an absent one* are refused with
**403**, before the authorize call and before any proxying — a refusal costs
zero upstream hits. Three stable codes distinguish the cases:
`management_key_on_inference_route`, `inference_key_on_management_route`, and
`api_key_class_unverified` (auth named no class at all).

**Non**-API-key callers — session bearers, service tokens — carry no class by
construction and are never gated.

The gateway does not class-gate `/auth`, so auth refuses inference keys itself, with the same
code, on `/auth/admin`, `/auth/rbac` (except the caller's own `snapshot`),
`/auth/service-tokens` and `/auth/service-accounts` (`refuseInferenceKeyManagement` in
`services/auth/internal/http/key_class_wall.go`).

The wall assumes an inference key cannot *become* a management key. The gateway
does not class-gate the account route that mints keys (`POST /auth/api-keys`),
so auth enforces it directly there: an inference-class API-key principal is
refused a management mint with **403** `inference_key_cannot_mint_management`.
A human session may mint either class, and a management key may mint a
management key (rotation); only an inference key is stopped. Without this an
inference key could mint itself a management key and cross the wall on the next
request (`handleCreateAPIKey` in `services/auth/internal/http/api_key_handlers.go`).

Refusing an absent class is deliberate, and it is *not* "absent means legacy,
allow". An upgraded auth service can never report an empty class for an API
key: the schema makes `api_keys.kind` `NOT NULL` with a backfilled
default, and `ValidateAPIKey` always selects it. So for an API-key principal,
absent means the identity response came from an auth instance that predates
classes — and allowing it would let a management key minted by a *new* auth
instance be laundered through an *old* one onto an inference route.

**Deploy order is load-bearing:**

1. Roll out **auth** first — it owns the column and the `key_class` identity
   field. A new gateway in front of an old auth refuses API-key traffic on
   inference routes by design (unclassed routes are unaffected, so the
   degradation is bounded).
2. Then roll out the **gateway**.
3. Only then issue any management key. A new auth behind an *old* gateway can
   mint management keys that the old gateway does not gate at all.

Rollback inverts this: revoke every management key before rolling back the
schema change that introduced key classes.

`enforceKeyClass` lives in `services/gateway/internal/server/key_class.go`.

### Billing subject (`tokevo.billing.subject_id`)

Also orthogonal, and deliberately **not** a route-table field. `Permission` and
`KeyClass` are decisions the gateway makes; the billing subject is a fact the
gateway *carries*. It reads `billing_subject_id` off the `/api/auth/identity`
payload and mints it as the `tokevo.billing.subject_id` delegation claim
(contract [BS-1/PB-7](../../../ee/docs/billing-subject-contract.md)); core lands it on
`contract.Principal.BillingSubjectID`, where core's credit gate reads it.

Three rules govern the claim, and each closes a specific hole:

- **No fallback to the numeric org id.** When the identity payload has no
  subject, the claim is *omitted* — the gateway never substitutes
  `organization_id`. BS-3 forbids money from keying on either numeric org id
  (core's and auth's `organizations` tables have independent sequences), and
  PB-8 keeps scope and payer independent: for an API key the numeric id
  resolves to the owner's *live active* org, which is not necessarily the org
  the key bills.
- **The claim is not restricted to API-key principals.** Unlike
  `api_key_id`/`credential_class`, a session bearer *may* carry a payer, so
  `Mint` accepts a subject for every principal type and refuses only the two
  key-specific claims on non-key principals. "May", not "does": auth emits a
  session's subject only while the caller still holds an **active membership**
  in a live, non-archived org (`sessionBillingSubject`). A former member, or one
  whose active org was archived, resolves to no subject — otherwise picking an
  org while a member and then losing access would keep charging it forever.
  Note the asymmetry with an API key, whose payer is an immutable snapshot taken
  at mint (PB-2) rather than a per-request lookup.
- **It survives platform-scoped routes.** `mintCoreToken` zeroes the numeric
  org id for a platform-scoped route (so core's org-scope filters do not
  exclude platform-wide resources) but leaves the subject in place. A
  platform-scoped request is still paid for by somebody.

**Unbound keys.** A key without a payer still authenticates. Core's credit gate
(`services/core/internal/handlers/inference/creditgate`) refuses it for a **paid** request when
billing runs in authority mode. In every other mode, and for free models, the request
proceeds unbilled and still counts against usage limits. The gateway never refuses it.
Owners bind such a key with
`POST /api/auth/api-keys/{id}/bind`, which picks an org from their own
memberships; the binding is immutable afterwards (PB-2 — moving a key between
orgs is revoke-and-recreate, not an update).

**`pending_org` is a different state, and the gateway must not flatten it.** A
zero-org user's first key parks on a personal-org provisioning intent and is
*unusable* until that intent reaches `ACTIVE` (PP-2). Auth answers such a
credential with `503` + `Retry-After` + code `org_provisioning_pending` while
provisioning is in flight, and `403` + `org_provisioning_failed` once it cannot
succeed. `decodeIdentityRefusal`/`writeIdentityRefusal` in
`services/gateway/internal/server/server.go` mirror exactly those two codes
through to the caller instead of collapsing them into the generic `401` every
other identity failure produces — a `401` would tell the owner of a
perfectly-good key to regenerate it, and would drop the `Retry-After` a client
needs to back off on. The passthrough list is a closed allowlist: any other
auth-side status keeps its existing gateway answer.

**Deploy order** is *recommended* here rather than load-bearing as it is for key
classes — nothing enforces it, because every ordering degrades safely. Roll
**auth** first (it owns the column and the identity field), then the gateway. A
new gateway in front of an old auth sees no subject and mints no claim, which
reads as "unbound", never as a wrong payer. Personal-organization provisioning is
controlled by `ORG_PROVISIONING_ENABLED` (default `false`) in auth and core.

## Path Parameter Naming

**camelCase scoped names only. `:id` is forbidden.**

Correct:
```
GET /v1/media/:mediaId
GET /v1/admin/providers/:providerPublicId
DELETE /v1/admin/usage-limits/policies/:policyId
```

Incorrect:
```
GET /v1/admin/providers/:id   # :id is nonstandard
GET /v1/media/:media_id       # snake_case forbidden
```

Frozen routes are exempt: `/v1/responses/:response_id` keeps its snake_case param because the wire contract is immutable.

The grandfather file `services/core/grandfather/legacy_param.txt` holds routes still using nonstandard names. It is **monotone-shrinking** — entries may only be removed, and it is currently at zero. Adding to it requires explicit reviewer approval.

## Deprecation & Sunset Headers

When renaming a path, the old path must redirect with:

```
Deprecation: true
Sunset: <RFC1123 date, minimum 6 months in the future>
Location: <new path>
```

Example (Go handler):
```go
c.Header("Deprecation", "true")
c.Header("Sunset", "<RFC1123 date>")
c.Header("Location", "/v1/usage/stats")
c.Redirect(http.StatusPermanentRedirect, "/v1/usage/stats")
```

## Grandfather Files

Three files live under `services/core/grandfather/`. All are **monotone-shrinking** — entries may only be removed, never added. **All three are currently at zero entries**, so every rule they gated is a hard CI fail today. Keep them that way; adding an entry requires explicit reviewer approval.

| File | Gates |
|---|---|
| `legacy_param.txt` | Routes still using nonstandard path-param names. Empty ⇒ `:id`-forbidden is a hard fail. Format: `<METHOD> <path>  # reason` |
| `forbidden_header_reads.txt` | Files under `services/core/internal/` that still read raw auth headers (`Authorization`, `X-API-Key`, `X-Auth-Method`, `X-Principal-*`, `X-User-*`, `X-Scopes`). Empty ⇒ the AST lint is a hard fail. Format: one relative file path per line. Fix by reading `contract.AuthorizedRequest` and branching on `ar.Principal.Type` instead. |
| `nonstandard_auth.txt` | Routes whose authentication still runs inside core handlers rather than gateway middleware. Empty ⇒ "no nonstandard auth in core" is a hard fail. Format: `<METHOD> <path>  # current → target` |

`scripts/ci/verify-grandfather-shrink.sh` enforces monotone shrink against `origin/main`.

## Frozen API Surface

Routes marked `Frozen: true` in `RoutePolicy` are the stable public API surface. They are exempt from path-param standardization and auth-mechanism changes, and their path, method, accepted auth shapes, request/response shape and SSE event names are wire-level immutable:

| Route family | Handler |
|---|---|
| `POST /v1/chat/completions` | `services/core/internal/handlers/inference/chat/completion_route.go` |
| `POST /v1/messages`, `POST /v1/messages/count_tokens` | `services/core/internal/handlers/inference/messages/route.go` |
| `/v1/responses*` | `services/core/internal/handlers/inference/responses/route.go` |

Two guards hold the line: `routes/v1/frozen_api_pin_test.go` pins the shape, and `scripts/ci/verify-frozen-api-handlers.sh` fails if a handler file loses its `Frozen: true` marker.
