# Middleware

The HTTP middleware of the gateway and core.

| Where | Path |
|---|---|
| Gateway | `services/gateway/internal/server/server.go` — the chain is built inline in `NewRouter` / `coreProxy.handler` |
| Core | `services/core/internal/middleware/` (the bulk) and `services/core/internal/handlers/middleware/accept_gateway_jwt.go` |
| Shared helpers | `services/contract/serviceruntime/router.go` — `NewRouter`, `MountHealth`, `MountProxy`, trace-context and request-ID middleware used by gateway and auth |

---

## Gateway chain

`NewRouter` in `server.go` mounts these for every request, in order: MCP monitoring, no-cache headers on credential routes, CORS, client-IP resolution, IP access control, security headers, stripping of spoofable headers, request metrics, concurrency limits, the edge rate limit, and the body cap. Limits and defaults are in [gateway-runtime.md](./gateway-runtime.md).

CORS echoes an allowlisted `Origin` with `Access-Control-Allow-Credentials: true`. Other origins get a non-credentialed `*`, or nothing in strict mode. A wildcard cannot be used with `fetch(credentials: "include")`, which is why the allowlist exists. Set it with `CORS_ALLOWED_ORIGINS`.

`coreProxy.handler` then handles requests for core and billing:

1. `OPTIONS` answers `204`.
2. **Telemetry ingest bypass.** `POST` paths ending `/v1/logs`, `/v1/metrics` or `/v1/traces` under `/v1/metrics/` or `/v1/telemetry/users/` are rate limited and forwarded with the caller's own key, which core validates.
3. **Realtime client secrets** are resolved for the Realtime routes ([voice](../reference/voice.md)).
4. **Unmatched routes** follow `GATEWAY_POLICY_UNMATCHED`.
5. **Credential gate.** No credential on a route that is not `Public` answers `401`.
6. **Identity.** `GET {AUTH}/api/auth/identity`. Rejected is `401`, unavailable is `502`, and the two `org_provisioning_*` answers pass through.
7. **Principal rate limits** and the per-key not-found budget.
8. **Key class** ([url-pattern.md](./url-pattern.md#key-class-keyclass)).
9. **Authorization** for the matched policy's permission and scope. A required scope that is missing answers `400`, a refusal `403`, an outage `502`.
10. **Mint and strip.** The delegation token replaces `Authorization`; `X-API-Key`, `Cookie` and caller scope headers are removed.

On the response, `stripUpstreamHeaders` removes the upstream's `Access-Control-*` headers, because browsers reject a duplicate `Access-Control-Allow-Origin`. The proxy flushes immediately, as SSE requires, and waits 5 minutes for response headers by default (`GATEWAY_RESPONSE_HEADER_TIMEOUT`).

---

## Core chain

Built in `services/core/internal/bootstrap/httpserver/http_server.go`. Two gin engines: `gw` (bound to the port) and `core` (reached only through `gw`'s `NoRoute` fallback).

**Both engines:**

1. `middleware.ExtractTraceparent()` — mounted first, so every later span parents off the propagated remote trace.
2. `otelgin.Middleware("tokevo-core")` — inbound server span.

**`gw` engine, in order:**

3. `middleware.InferenceAdmissionClock()`, which starts the clock for the admission-stage metrics.
4. `middleware.RequestID()`
5. The Insights MCP HTTP observer, then `middleware.LoggingMiddleware(logger)`
6. `middleware.CORSMiddlewareWithConfig(cfg.CORSExtraOrigins)`
7. `middleware.StripAuthzHeaders()`
8. `AcceptGatewayJWT(...)`, added by the runtime at boot.
9. On the `protected` group: `middleware.AuthMiddleware(...)` → `middleware.PopulateAuthorizedRequest()` → (when an invite checker is configured) `middleware.EnrichPrincipalEmail(lookup)` → `middleware.RequireInternalOrInvited(checker)`.
10. Per route: `RequireAdmin`, `Require*Permission`, `CaptureRawBody`, `RequireOrgFeature`, … as the route policy demands.

**`core` engine:**

3. `middleware.RequireAuthorizedRequest()` — 401 if the context has no `AuthorizedRequest`. Defense in depth against core being exposed directly.

---

## Components

### AcceptGatewayJWT

**File:** `services/core/internal/handlers/middleware/accept_gateway_jwt.go`

Core's inbound authentication for everything except telemetry ingest. Verifies the gateway-minted Ed25519 delegation token: signature against the JWKS the gateway publishes, accepted audience (`TOKEVO_DELEGATION_AUDIENCE`, default `tokevo-core`), allowed purposes (`core-access`, `responses.tool-call`), and expiry. Verified claims are projected onto `contract.AuthorizedRequest`; the outcome is recorded on the span.

Mounted by `runtime.Run` only when `TOKEVO_DELEGATION_JWKS_URL` is set. **If it is unset, the middleware is not mounted and core logs a warning** — never deploy in that state.

Core does not check revocation; see [auth.md](./auth.md#verification).

### AuthMiddleware

**File:** `middleware/auth.go`

Resolves the principal. When the gateway's `AuthorizedRequest` is on the context, that is the principal. Otherwise, in priority order:

| Method | Header | Validation |
|--------|--------|------------|
| API key | `X-API-Key` | `apikey.Service.ValidateAPIKey()` (auth service canonical, local table fallback) |
| API key (Bearer) | `Authorization: Bearer sk_*` | Same |
| JWT | `Authorization: Bearer <token>` | `authvalidator.CompositeValidator` (RS256 → Keycloak, HS256 → self-signed) |

`AuthMiddleware(validator, apiKeyService, logger, fallbackIssuer)`. Accessors: `PrincipalFromContext(c)`, `IsAPIKeyPrincipal(c)`, `GetUserIDFromContext(c)`, `AuditUserRef(c)`.

Gin context values set: `principal`, `user_id`, `user_email`, `feature_flags`, `realm_roles`, `organization_id`.

It also re-writes identity onto the *request* headers for downstream in-process consumers: `X-Tokevo-Authz-Organization-ID`, `X-Principal-Id`, `X-Auth-Method`, `X-User-ID`, `X-User-Subject`, `X-User-Username`, `X-User-Email`, `X-Scopes`. Note the ordering contract: `StripAuthzHeaders` runs **before** this middleware, so a client cannot supply these — only the auth chain can. Handlers must still read `contract.AuthorizedRequest` rather than these headers (R11; `forbiddenheaderlint` enforces).

### StripAuthzHeaders

**File:** `middleware/strip_authz_headers.go`

Mounted early on the `gw` engine. Removes the entire `X-Tokevo-Authz-*` family, `X-Forwarded-{User,Email,Groups}`, and the legacy identity headers (`X-Auth-Method`, `X-Principal-*`, `X-User-*`, `X-Scopes`) on ingress so clients cannot spoof identity. Bare `X-Tokevo-*` application headers pass through untouched.

### PopulateAuthorizedRequest

**File:** `middleware/populate_authorized_request.go`

Bridges `domain.Principal` → `contract.AuthorizedRequest` so handlers read `ar.Principal.Type` instead of legacy headers. Sets `Principal.ID` (parsed), `Principal.Type` (`PrincipalAPIKey` / `PrincipalUser`, unknown methods → `PrincipalUnknown`, which is distinct from the zero value "no principal context"), `Principal.Email`, `Principal.Subject`, `Principal.OrgID`, and `RequestID`.

### RequireAuthorizedRequest

**File:** `middleware/require_authorized_request.go`

Mounted on the `core` gin engine. 401s any request whose context lacks an `AuthorizedRequest`.

### RBAC

**File:** `middleware/rbac.go`

Authorization against a snapshot fetched from **tokevo-auth** through the `authz.AccessReader` port — core resolves nothing locally. See [rbac.md](./rbac.md) and [auth-single-source-of-truth.md](./auth-single-source-of-truth.md).

Constructed as `NewRBACMiddlewares(access authz.AccessReader)`.

Context key: `rbac_snapshot` (`*rbac.Snapshot`).

| Middleware | Purpose |
|------------|---------|
| `LoadAccessIntoContext()` | Builds the per-request snapshot from tokevo-auth, version-pinned by the delegation JWT's `rbac_version` |
| `RequirePermission(perm)` | Gate on a permission in the caller's active organization, or at platform scope for `admin.*` and `platform.*`. A permission verified in the delegation token also satisfies it |
| `RequireOrgPermission(perm, orgIDFn)` | Gate on an org-scoped permission for an explicitly resolved org |
| `RequireScopePermission(kind, param, perm)` | Gate on an entity scope read from a path param |
| `RequireOrgRole(role, orgIDFn)` | **Deprecated** — role-name gate; misses custom roles |
| `RequireScopeRole(kind, param, role)` | **Deprecated** — same |

Snapshot helpers: `SnapshotFromContext`, `SnapshotFromRequestContext`, `SnapshotForUserFromContext`, `SnapshotCanOrgPermission`, `SnapshotCanAnyOrgPermission`, `IsCentralPlatformAdmin`, `HasCentralPlatformAdmin`, `HasCentralPlatformAdminCtx`, `HasCentralPlatformAdminUserID`, `HasCentralOrgAdmin`, `HasCentralOrgManagerOrAboveCtx`.

Team routes are gated through the ordinary org-scoped middleware above; there is no team-specific or project-specific gate. Do not add one without a matching route policy.

### RequireAdmin

**File:** `middleware/admin.go`

`RequireAdmin()` — no arguments. Accepts, in order:

1. the `admin` role in the principal's `Roles` slice (auth mints this for `SYSTEM_ADMIN_EMAIL` operators),
2. `is_admin: true` in the principal's `Attributes`,
3. platform-admin standing on the request snapshot (`IsCentralPlatformAdmin`),
4. a verified `admin.*` permission in the delegation token.

**No email-list check in core** — `SYSTEM_ADMIN_EMAIL` is auth's concern. In development, `ADMIN_BYPASS=true` or `DISABLE_ADMIN_AUTH=true` bypasses the gate; in production it is never allowed.

### RequireInternalEmail / RequireInternalOrInvited

**File:** `middleware/internal_email.go`

Restricts routes to users whose email is on an allowed internal domain, or who hold an approved invite.

- `RequireInternalEmail()` — internal domain only.
- `RequireInternalOrInvited(checker)` — internal domain OR approved invite. The checker points at **tokevo-auth** when `AUTH_SERVICE_URL` + token are configured (auth owns the canonical `invite_requests` table); it falls back to a core-local GORM checker otherwise. It also admits a verified, onboarding-eligible session; an organization's agent key (the gateway-signed service account claim); and, on `/v1/mcp` only, an agent's MCP service token (a service grant for the principal's own organization). Neither agent credential has an email.
- `EnrichPrincipalEmail(lookup)` — DB fallback when the JWT carries no email.
- `IsInternalEmailUser(email)` — utility.

Configured via `INTERNAL_EMAIL` (comma-separated domains). There is no built-in default: with the variable unset no email is internal.

### RequireOrgFeature

**File:** `middleware/org_features.go`

`RequireOrgFeature(src OrgFeatureSource, key string)` — per-organization feature gating, backed by the org's `features` JSON (`GET|PATCH /v1/admin/organizations/:id/features`).

### OTLPAPIKey

**File:** `middleware/otlp_apikey.go`

`OTLPAPIKey(svc, logger)` — authentication for the OTLP ingest endpoints.

- Accepts `X-API-Key` or `Authorization: Bearer <token>`.
- Missing credentials or failed credential validation return 401; a missing authentication service returns 503.
- Strips credentials before the handler runs; sets `contract.AuthorizedRequest` with `PrincipalAPIKey`.
- Carries authenticated organization, user, team and key into the typed principal.
- Context key `otlp_principal_id` (uint), accessor `OTLPPrincipalIDFromContext(c)`.
- Signals persist in the separate [client telemetry store](../reference/client-telemetry.md), never token usage.

### CaptureRawBody

**File:** `middleware/raw_body.go`

`CaptureRawBody` reads the request body, stashes it on the context, and restores a re-readable body. **Required on the chat completions, messages and responses routes** — `handlers/passthrough.Forward` fails closed (returns `handled=false`, and the caller renders its own error) when the raw body was never captured, because forwarding an uncaptured body would send an empty request upstream.

Bounded by `MaxRawBodyBytes` (32 MiB); a larger body answers `413`. Accessors: `RawBody(c)` and `RawBodyTooLarge(c)`.

### CORSMiddlewareWithConfig

**File:** `middleware/cors.go`

`CORSMiddlewareWithConfig(extraOrigins string)`, fed from `CORS_EXTRA_ORIGINS`. Note that the gateway strips these headers off the response and substitutes its own — core's CORS only matters if core is reached directly (which it should not be).

### RateLimitMiddleware

**File:** `middleware/rate_limit.go`

`RateLimitMiddleware(limitPerMinute float64)` — rolling window keyed by principal ID (preferred) or client IP. Answers 429 with `Retry-After` when the window is full.

### LoggingMiddleware

**File:** `middleware/logging.go`

`LoggingMiddleware(logger)` — logs `client_ip`, `method`, `path`, `query`, `status`, `latency`, `user_agent`, and `request_id` when available, with OpenTelemetry trace context. Level: `Error` for 5xx, `Warn` for 4xx, `Info` otherwise.

`debug_logging.go` adds `DebugRequestResponse(logger)` for verbose request/response bodies.

### Others

| File | Export | Purpose |
|------|--------|---------|
| `request_id.go` | `RequestID()`, `RequestIDFromContext(c)` | Generates/propagates `X-Request-ID` |
| `trace_propagation.go` | `ExtractTraceparent()` | Pulls inbound W3C trace context onto the request context |
| `feature_flags.go` | `FeatureEnabled(c, key)` | Feature-flag lookup helper (not a `gin.HandlerFunc`) |
| `sse.go` | `PrepareSSE(c)` | Sets SSE headers and returns the flusher |

---

## Wire DI

Core's middleware is constructed through the Wire graph in `services/core/internal/bootstrap/runtime/wire.go`. The RBAC entry point is:

```go
type RBACMiddlewares struct {
    access authz.AccessReader // auth-backed; the RBAC engine lives in tokevo-auth
}
```

Regenerate with `make -C tokevo-services wire`.

---

## Adding New Middleware

1. Add the file to `services/core/internal/middleware/`.
2. Export a constructor returning `gin.HandlerFunc` (e.g. `func MyMiddleware(dep Dep) gin.HandlerFunc`).
3. Register in Wire DI if it needs injected dependencies.
4. Mount it in the route's `contract.Registrar.Register(..., handler, mw...)` call, or on the group in `http_server.go` if it applies globally.
5. If it changes how a route is authorized, mirror the change in `services/gateway/internal/server/route_policies.go` — the gateway gate runs first.
