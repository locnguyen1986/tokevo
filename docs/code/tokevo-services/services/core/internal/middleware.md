# tokevo-services/services/core/internal/middleware

## admin.go

### `RequireAdmin`

RequireAdmin ensures the authenticated principal carries an admin signal: an "admin" role on the auth-issued token, an is_admin attribute in the JWT custom claims, or an RBAC-backed platform-admin snapshot loaded into the request context (IsCentralPlatformAdmin). The SYSTEM_ADMIN_EMAIL email-list signal is gone — auth-issued tokens already carry roles:["admin"] for allowlisted + platform-admin users. Admin authentication is ALWAYS enforced in production. Bypass is only allowed in development mode.

- `if adminBypassEnabled() {`: Check if bypass is allowed (only in development mode)
- `if ar, ok := contract.AuthorizedRequestFromContext(c); ok && strings.HasPrefix(ar.Permission, "admin.") {`: Delegation-verified signal: platform-admin routes reach core with a gateway-minted token whose permission (admin.\<area>.manage) the auth service already verified for this exact request. Honoring it keeps this gate a defense-in-depth check on the same decision instead of a second engine that can disagree.
- `if snap, ok := SnapshotFromContext(c); ok && IsCentralPlatformAdmin(snap) {`: RBAC-backed signal: the request snapshot loaded from the auth service (LoadAccessIntoContext) proves platform-admin standing even when the token itself carries no admin role.

### `adminBypassEnabled`

adminBypassEnabled returns true only if bypass is explicitly enabled AND we're in development mode. In production, admin bypass is NEVER allowed regardless of environment variables.

- `if !config.IsDev() {`: Only allow bypass in development mode
- `if val := os.Getenv("ADMIN_BYPASS"); strings.EqualFold(val, "true") || val == "1" {`: Even in dev, bypass must be explicitly enabled

### `IsAdminPrincipal`

IsAdminPrincipal checks if the principal has admin privileges. Admin status is determined by (in order):

1. Having "admin" role in the Roles slice (from JWT realm_access.roles)
2. Having is_admin attribute set to true in JWT custom claims

Email-list admin (SYSTEM_ADMIN_EMAIL) is no longer a principal-level signal: auth mints roles:["admin"] for allowlisted users, and RBAC platform standing is checked via the request snapshot (IsCentralPlatformAdmin).

- `for _, role := range p.Roles {`: Check for admin role (case-insensitive)
- `if p.Attributes != nil {`: Check for is_admin attribute in JWT custom claims

## admission_clock.go

### `admissionClockKey`

admissionClockKey holds the per-request admission clock of an inference request (tokevo_inference_admission_stage_seconds).

### `admissionClock`

admissionClock is when core's handler chain first saw an inference request. One per generation request, nil (absent) for everything else, so a stage helper called on any other route is a single map miss.

### `admissionClock.route`

route is RouteAuto once the request was handed to the `tokevo/auto` router; it labels model_resolution and total.

### `isInferenceGeneration`

isInferenceGeneration is the generation route set traffic-guard protects (trafficguard.IsGeneration, which this package cannot import).

### `InferenceAdmissionClock`

InferenceAdmissionClock starts the admission clock for a generation request. Mount it as early as possible on the engine that serves /v1: everything from here to the upstream dispatch is "admission" (stage=total).

### `AdmissionTimed`

AdmissionTimed reports whether c is an inference request whose admission stages are timed. Callers use it to skip even the time.Now of a stage on every other route.

### `ObserveAdmissionStage`

ObserveAdmissionStage records one stage of a timed inference request, measured from start. A request without the clock records nothing.

### `MarkAdmissionAutoRoute`

MarkAdmissionAutoRoute records that a timed inference request named `tokevo/auto`, so its model_resolution and total carry route_kind=auto. Call it before those stages are observed.

### `AdmissionIdentityMark`

AdmissionIdentityMark closes the identity stage: clock start to here. Mount it as the first middleware of the /v1 group, after the auth chain.

### `ObserveAdmissionDispatch`

ObserveAdmissionDispatch closes stage=total for a request that is about to be sent upstream. Only the first call per request counts, so a BYOK forward that falls back to the platform path is one admission, measured to its first dispatch.

## auth.go

### `RequireGatewayPrincipal`

RequireGatewayPrincipal turns the caller AcceptGatewayJWT verified into the domain principal handlers read, and refuses a request that has none. Core checks no credential of its own: sessions, API keys and identity-provider tokens stop at the gateway.

### `principalFromAuthorizedRequest`

- `if ar.Principal.APIKeyID != "" {`: The canonical key id from the delegation JWT's tokevo.principal.api_key_id claim (billing A2a). Bridging it into Credentials is what makes APIKeyIDFromContext — and therefore usage-row key attribution — work on the gateway-fronted path, where core never sees the raw key.
- `if ar.Principal.AgentID != "" {`: The key's manual agent classification (tokevo.principal.agent_\*), bridged the same way so usage capture stamps what the credential carried at admission. buildAR already refused it on non-key principals.

### `PrincipalFromContext`

PrincipalFromContext returns the authenticated principal, if any.

### `IsAPIKeyPrincipal`

IsAPIKeyPrincipal reports whether the current request authenticated via API key.

### `APIKeyIDFromContext`

APIKeyIDFromContext returns the authenticated API key's id (the auth-side api_keys.id UUID) when the request authenticated with an API key: validated directly against core/auth, or gateway-fronted, where the delegation JWT's tokevo.principal.api_key_id claim is bridged into Credentials by principalFromAuthorizedRequest. Nil for any other principal, and for a delegation token minted without the claim.

### `AgentAttribution`

AgentAttribution is the API key's manual agent classification as the delegation token carried it: the grouping identity, its type and the assignment revision observed at admission. Zero value = unassigned.

### `AgentAttributionFromContext`

AgentAttributionFromContext returns the agent classification bridged from the tokevo.principal.agent_\* claims, or nil when the request did not authenticate with an assigned API key. It is attribution metadata for the usage fact and never an authorization input.

### `setPrincipal`

- `c.Set("user_id", principal.ID)`: expose commonly-used identity values for downstream handlers

### `GetUserIDFromContext`

GetUserIDFromContext returns the authenticated user's ID as a string

### `AuditUserRef`

AuditUserRef returns the caller's identity for uuid audit columns (created_by / updated_by), or nil when no UUID-shaped identity is available.

Principal.ID is the Keycloak subject (a UUID) for JWT logins but the numeric tokevo user id for API-key callers. Writing the numeric id into a uuid column fails with "invalid input syntax for type uuid", so callers must not pass Principal.ID directly. This helper prefers Principal.ID when it is a UUID, falls back to Principal.Subject (the Keycloak UUID, which API-key principals still carry), and otherwise returns nil so the column is stored NULL — matching rows created before attribution existed.

### `PrincipalUUIDRef`

PrincipalUUIDRef returns a pointer to the first UUID-valid identifier on the principal (ID, then Subject), or nil when neither is a UUID. Exposed for handlers that already hold a resolved principal.

## cors.go

### `CORSMiddlewareWithConfig`

CORSMiddlewareWithConfig returns a CORS middleware configured with optional extra origins. extraOrigins is a comma-separated string of additional allowed origins (from CORS_EXTRA_ORIGINS env).

## debug_logging.go

### `debugBodyCap`

debugBodyCap bounds every body the DEBUG logger keeps. A full-body log line is a second, unmanaged copy of the same prompts data capture governs, so it keeps a head only, with the same secret shapes masked (data-capture.md §9).

### `responseBodyWriter`

responseBodyWriter wraps gin.ResponseWriter to keep the head of the response.

### `boundedForLog`

boundedForLog masks secret shapes in a body head and marks truncation.

### `DebugRequestResponse`

DebugRequestResponse logs full request and response details at Debug level. Only active when the logger's level is set to Debug or lower.

### `maskSecret`

maskSecret masks a secret string, showing only the first 8 and last 4 characters.

## internal_email.go

### `RequireInternalEmail`

RequireInternalEmail ensures the authenticated principal has a verified email from one of the allowed internal domains. The allowed domains are configured via the INTERNAL_EMAIL environment variable (comma-separated). Default: none (empty), so no address is internal unless configured.

- `log.Warn().`: Log with masked email to avoid PII exposure

### `isInternalEmail`

isInternalEmail checks if the email belongs to one of the allowed internal domains.

- `if email == "preview@tokevo.local" {`: Explicit override for preview user — internal access for sandbox testing. Controlled by env-var gate so preview@tokevo.local never gets unconditional internal access in production.
- `suffix := "@" + domain`: Check if email ends with @domain

### `getInternalEmailDomains`

getInternalEmailDomains returns the list of allowed internal email domains from config. Falls back to invite.InternalEmailDomains (empty by default) when no env override is configured.

### `InviteChecker`

InviteChecker checks whether an email has an approved invite.

### `RequireInternalOrInvited`

RequireInternalOrInvited ensures the authenticated principal has a verified email from an internal domain or with an approved invite. Returns 403 otherwise.

- `email := verifiedEmail(c)`: Allow internal email users
- `if isAgentKeyPrincipal(c) {`: Allow an organization's agents. An agent is not a person and has no email or invitation; its access comes from the organization that owns it, where only a member holding org.agents.manage (who passed this gate) could create it. Admitted only on the gateway-signed service account claim of an api_key principal. RequireInternalEmail stays closed to agents.
- `if isMCPServicePrincipal(c) {`: Allow an MCP service token on the MCP resource only. Like an agent key it has no email: it acts as its organization's MCP principal, and only an administrator who passed this gate could issue it. The gateway has already checked the grant's shape, scopes and organization.
- `if isGatewayServicePrincipal(c) {`: Allow the gateway's own calls: runtime settings, session clean-up and its environment report.

### `verifiedEmail`

verifiedEmail returns the caller's address when auth vouches that it is theirs, and "" otherwise. An address nobody proved, one a person typed or an identity provider passed on without email_verified, opens nothing: anyone can type an address of an internal domain or of an invited person.

### `extractEmailDomain`

extractEmailDomain extracts the domain portion from an email address. Returns empty string if email format is invalid.

### `isAgentKeyPrincipal`

isAgentKeyPrincipal reports whether the request authenticated with an organization's agent key: an api_key principal whose verified delegation carries tokevo.principal.service_account_id.

### `isMCPServicePrincipal`

isMCPServicePrincipal reports whether the request authenticated on the MCP resource with a service token: a gateway-signed user principal carrying a service grant for its own organization.

### `isGatewayServicePrincipal`

isGatewayServicePrincipal reports whether the request is the gateway calling core for itself: the identity it signs for its own calls, on /v1/internal/ only. A caller the gateway forwards never carries this subject and email.

## logging.go

### `LoggingMiddleware`

LoggingMiddleware logs HTTP requests with OpenTelemetry trace context

- `if requestID := RequestIDFromContext(c); requestID != "" {`: Add request ID if available

## otlp_apikey.go

### `otlpAPIKeyIDKey`

otlpAPIKeyIDKey carries the canonical api_keys.id (UUID) of the validated key so ingest can attribute usage rows to the credential.

### `OTLPAPIKey`

OTLPAPIKey authenticates the export and carries its credential's organization and team into the trusted principal. Rejections are explicit 401 responses; an unavailable validator returns 503. Raw credentials are removed on success.

- `c.Request.Header.Del(headers.APIKey)`: Strip credentials before the handler runs.
- `c.Set(otlpPrincipalIDKey, uint(uid))`: Populate typed identity for the handler.

### `OTLPClientLabel`

OTLPClientLabel is the bounded client label of an export, for rejection logs only: the declared X-Client-Name, else the exporter's User-Agent product. Every OTel SDK's own User-Agent (OTel-OTLP-Exporter-JavaScript/…) is "unknown", so the declared label is what tells Cowork from Claude Code. Never authorization.

### `OTLPAPIKeyIDFromContext`

OTLPAPIKeyIDFromContext returns the canonical id of the API key the OTLP caller authenticated with, or nil when unset. The middleware resolved the key anyway — dropping its id was why source='otlp' rows never carried api_key_id.

### `OTLPPrincipalIDFromContext`

OTLPPrincipalIDFromContext returns the resolved principal id set by OTLPAPIKey middleware. Returns (0, false) when not set.

### `extractOTLPAPIKey`

extractOTLPAPIKey reads X-API-Key first (the OTEL_EXPORTER_OTLP_HEADERS canonical channel) then falls back to a Bearer Authorization.

## rate_limit.go

### `rateSweepInterval`

rateSweepInterval is how often idle, fully-refilled buckets are evicted. It also doubles as the idle threshold: a bucket untouched for at least this long and refilled to the burst limit is dropped, since the map is otherwise unbounded and grows one entry per distinct key (principal or IP) forever.

### `rateBucket`

simple token bucket per key (principal or IP).

### `rateLimiter`

rateLimiter is a per-key token-bucket limiter. Buckets are created lazily on first use and reclaimed by sweep once idle, so the backing map cannot grow without bound under key churn (e.g. random client IPs).

### `rateLimiter.rate`

- `rate    float64`: tokens refilled per second

### `rateLimiter.take`

take refills the bucket for key and consumes one token. It answers zero when the request is permitted, otherwise how long until one is.

### `rateLimiter.sweep`

sweep evicts buckets that have been idle for at least idle AND have refilled to the burst limit. Dropping such a bucket is observably identical to keeping it: the next request for that key lazily recreates it in the same full state.

### `rateLimiter.startSweeper`

startSweeper runs sweep on a ticker for the lifetime of the process. One goroutine per limiter — limiters are constructed once at route wire-up (RegisterRouter), never per request, so the goroutine count is bounded by the number of rate-limited route groups.

### `RateLimitMiddleware`

RateLimitMiddleware limits requests per key within a rolling window. The key is the caller's principal id when authenticated, otherwise the client IP.

### `clientIP`

Normalize IPv6-mapped IPv4 etc.

## raw_body.go

### `rawBodyContextKey`

rawBodyContextKey holds the untouched request body for handlers that must forward it verbatim.

### `rawBodyTooLargeKey`

rawBodyTooLargeKey marks a request whose body exceeded MaxRawBodyBytes.

### `MaxRawBodyBytes`

MaxRawBodyBytes bounds what CaptureRawBody will hold in memory. Passthrough buffers the whole request because it has to replay the exact bytes upstream, so this is the ceiling on that buffer. Generous enough for a large multi-turn Claude Code payload with inlined file contents.

### `CaptureRawBody`

CaptureRawBody reads the request body, stashes it on the context for later verbatim forwarding, and refills c.Request.Body so the normal ShouldBindJSON path still works.

Needed because gin's binding consumes the body: a passthrough forward that ran after binding would have to re-marshal the parsed struct, which silently drops any field Tokevo's request types do not declare — exactly the corruption passthrough exists to avoid.

Over-large bodies are left alone rather than rejected here: binding will fail on its own with the endpoint's own error shape, and this helper should not invent a second one. RawBody then reports false and the caller falls back to the transformed path.

Idempotent: a request already captured (the model gate captures generation bodies before traffic-guard) keeps its first capture, and the body is not read a second time.

- `c.Request.Body = io.NopCloser(bytes.NewReader(raw))`: Restore what we can; binding will surface the real failure.

### `RawBodyTooLarge`

RawBodyTooLarge reports that CaptureRawBody saw a body past MaxRawBodyBytes, so a handler can answer 413 instead of "body required".

### `RawBody`

RawBody returns the body captured by CaptureRawBody. ok is false when nothing was captured (no body, a read error, or a body past MaxRawBodyBytes), in which case callers must NOT attempt a byte-for-byte forward.

## rbac.go

### `rbacSnapshotKey`

Context keys written by the RBAC middleware family. Handlers should prefer the typed accessors below over c.Get(...) so the keys stay in one place.

### `RBACMiddlewares`

RBACMiddlewares is a small struct that closes over the auth-backed access reader (the single RBAC engine lives in the auth service). Wire DI constructs one instance per process.

### `NewRBACMiddlewares`

NewRBACMiddlewares wires the RBAC middlewares against the auth-backed access reader. It may be nil during cold construction (e.g. tests) — the middlewares short-circuit with sensible behavior in that case.

### `RBACMiddlewares.LoadAccessIntoContext`

LoadAccessIntoContext attaches the caller's RBAC snapshot to the gin context so downstream RequireXxx middlewares and handlers can answer permission checks without re-fetching. Anonymous callers (no app_user in context) get an empty snapshot, API-key principals collapse to the fixed Member-equivalent snapshot, and everyone else resolves through the auth service's permission snapshot (version-pinned by the delegation JWT's rbac_version when present). Errors during load are short-circuited to an empty snapshot — availability beats consistency for permission reads, since the actual gating still goes through the per-route Require checks afterwards.

Should run AFTER auth middleware + authhandler.ensureAppUser so the uint user id is available in the context.

### `RBACMiddlewares.AttachSnapshot`

AttachSnapshot loads the caller's permission snapshot into the context without advancing the chain. ensureAppUser calls this for every authenticated request so platform/org standing helpers (IsCentralPlatformAdmin etc.) work uniformly, independent of which route-family middlewares are mounted. Idempotent: a snapshot already in context is kept.

### `RBACMiddlewares.loadSnapshot`

loadSnapshot resolves the request principal's snapshot from the auth service, preserving the dispatch the retired core engine used to do internally (anonymous -> empty, API key -> fixed Member set).

- `minVersion := int64(0)`: The gateway stamps the rbac_version current at mint time into the delegation JWT; AcceptGatewayJWT surfaces it on the verified AuthorizedRequest. Passing it as minVersion lets the access client serve an exact cached answer. No AuthorizedRequest -> 0 (any reasonably fresh answer).
- `return rbac.NewEmptySnapshot(userID, isAPIKey)`: Don't fail the request — fall back to an empty snapshot. RequireXxx middlewares will still gate correctly (every check returns false, callers get 403) but reads against public routes keep working.

### `RBACMiddlewares.apiKeySnapshot`

apiKeySnapshot answers for an API-key principal. A key with no organization to act as keeps the legacy platform Member set. A bound key additionally carries its owner's standing in that one organization, which is what auth enforces for it — see rbac.NewAPIKeySnapshotForOrg for why the two used to disagree. Any failure to reach auth falls back to the legacy set rather than to an empty one: the key still works exactly as it did before this existed.

### `apiKeyOrganizationID`

apiKeyOrganizationID is the organization the key acts as: the gateway's verified principal first, then the auth middleware's resolved value.

### `delegationGrants`

delegationGrants reports whether the gateway-minted delegation token on this request carries the permission in its VERIFIED permission list. The gateway only embeds a permission after the auth service allowed this exact request for it (including auth's platform-admin fallbacks for org-scoped admin surfaces), so honoring it here keeps core's gate a defense-in-depth check on the same decision instead of a second engine that can disagree. Requests without a delegation envelope (loopback tests, jobs) fall through to the snapshot checks.

- `return ar.Permission == permission`: AcceptGatewayJWT surfaces the verified route permission (the first entry of the token's permission list — the gateway embeds exactly what auth allowed). "auth.authenticated" marks auth-only routes and never satisfies a permission gate.

### `RBACMiddlewares.RequirePermission`

RequirePermission gates a route on a permission. It infers the scope from the permission prefix: admin.\* and platform.\* require the platform bucket; org.\* uses the organization helper. A tenant grant never satisfies a platform permission, including on the Claude Pool administration routes. Unrecognized prefixes are denied rather than inferred from caller standing.

### `RBACMiddlewares.RequireOrgPermission`

RequireOrgPermission gates the route on the caller having permission at the org indicated by orgIDFn (typically derived from URL or session). When orgIDFn returns 0 the gate falls back to the platform-default org (single-org installs) by accepting the permission at any org scope.

### `RBACMiddlewares.RequireScopePermission`

RequireScopePermission gates the route on a permission at the entity scope resolved from URL paramName. Fallback chain:

1. Entity-scope assignment (the URL paramName id at scopeKind).
2. Team-scope baseline when ResolveTeamRef has populated one.

The first hit wins.

### `denyForbidden`

denyForbidden is the single 403 emitter shared by the Require\* trio so error UUIDs and message shape stay consistent.

### `ContextWithSnapshot`

ContextWithSnapshot stores a snapshot on the request context for handlers that only receive context.Context rather than gin.Context.

### `SnapshotFromRequestContext`

SnapshotFromRequestContext returns the RBAC snapshot placed on the request context by LoadAccessIntoContext.

### `SetSnapshotInContext`

SetSnapshotInContext stores a snapshot under the same key the auth middleware uses. Intended for tests and for code paths that build a snapshot outside the auth chain (e.g. internal services calling into permission-gated handlers).

### `SnapshotFromContext`

SnapshotFromContext returns the cached RBAC snapshot for the current request. Returns nil + false when LoadAccessIntoContext didn't run.

### `SnapshotForUserFromContext`

SnapshotForUserFromContext returns the request snapshot when it belongs to userID. It also falls back to the request.Context mirror for code paths that only carry context.Context further down.

### `SnapshotForUserFromRequestContext`

SnapshotForUserFromRequestContext returns the request snapshot when it belongs to userID.

### `SnapshotCanAnyOrgPermission`

SnapshotCanAnyOrgPermission reports whether a snapshot grants the permission at any org scope. This preserves the existing single-org fallback behavior for routes that do not carry an org id yet.

### `SnapshotCanOrgPermission`

SnapshotCanOrgPermission reports whether a snapshot grants the permission at the given org scope. orgID==0 falls back to "any org".

### `IsCentralPlatformAdmin`

IsCentralPlatformAdmin reports whether the snapshot holds an admin-tier permission at the platform scope. Replaces the legacy users.is_admin DB-column check throughout the handler layer.

The check is permission-based (not role-name based) so a custom platform role that grants admin.users.manage also passes — the same invariant the rest of the engine relies on.

### `HasPlatformAdminSignal`

HasPlatformAdminSignal reports platform-admin standing from EITHER signal core can see: the RBAC snapshot (durable grants), or the auth-issued principal (`roles:["admin"]` / `is_admin` claim). The principal leg matters for SYSTEM_ADMIN_EMAIL operators who have never logged in: seedPlatformOwners grants their durable assignment only on first login, so their snapshot is empty while their token already carries the admin role — the same dual acceptance RequireAdmin uses.

### `HasCentralPlatformAdminUserID`

HasCentralPlatformAdminUserID is a convenience for code paths that only have a user id (e.g. pre-app-user enrichment).

### `principalUserID`

principalUserID pulls the internal uint user id out of the gin context. Mirrors authhandler.GetUserFromContext but doesn't require the import (avoids a cycle since authhandler imports middlewares).

Returns (0, isAPIKey) when no app user has been ensured. The caller (LoadAccessIntoContext) treats user_id=0 as "anonymous / pre-auth" and the engine returns an empty snapshot for that case.

- `if rawID, ok := c.Get("user_id"); ok {`: Fall back to the auth middleware's user_id key, which holds the principal.ID string. Only useful when the int user id hasn't been ensured yet — which means RBAC will have nothing to load anyway.

### `InjectTestAdminSnapshot`

InjectTestAdminSnapshot writes a Snapshot into the gin context that reports the user as a platform admin. Used only by handler tests that previously relied on user.IsAdmin = true; production code paths read the snapshot loaded from the auth service's permission snapshot by LoadAccessIntoContext and never call this.

The shape mirrors what IsCentralPlatformAdmin inspects, so a test can swap "actor.IsAdmin = true" for "InjectTestAdminSnapshot(c, actor.ID)" with no other changes.

## request_id.go

### `ProviderRequestIDHeader`

ProviderRequestIDHeader is the Anthropic-style `request-id` response header. Agents record THAT name (Claude Code's api_request.request_id is the value of this header), so the response carries the gateway id under it too; a passthrough forward replaces it with the upstream's own when the upstream sent one, and the usage row records whichever the client saw.

### `RequestID`

RequestID injects an X-Request-Id header when missing and makes it available via gin context.

### `RequestIDFromContext`

RequestIDFromContext returns the request id stored in the gin context.

## strip_authz_headers.go

### `StripAuthzHeaders`

StripAuthzHeaders removes every header in the three lists owned by internal/contract on ingress, before any auth middleware runs. Plan §5.3 / §11 Phase 3 step 21.

What gets stripped:

- The whole X-Tokevo-Authz-\* family (the gateway → core auth contract; clients must never spoof it).
- X-Forwarded-{User,Email,Groups} (reverse-proxy spoofing surface).
- The legacy identity headers the legacy auth middleware used to set (X-Auth-Method, X-Principal-\*, X-User-\*, X-Scopes). Today's gateway no longer sets them, but stripping ensures a downstream proxy can't reintroduce them.

What does NOT get stripped:

- Bare X-Tokevo-\* application headers (X-Tokevo-Dispatch-Source, X-Tokevo-Event, X-Tokevo-TaskId, ...) — those are part of the application contract and must pass through.

Mount this middleware FIRST on the public gateway listener, before the auth chain. The unit test enumerates the three lists explicitly so adding a new header is a one-place change.

## trace_propagation.go

Trace propagation.

Extracts the W3C traceparent / tracestate / baggage headers from an inbound request into the gin request's Context(). The gateway → core span chain stays continuous regardless of whether a real OTel SDK is configured.

### `ExtractTraceparent`

ExtractTraceparent reads the W3C trace-context (traceparent + tracestate) and baggage headers from the inbound request and pulls them into the request's Context(). Cheap (header read + context copy); safe to mount unconditionally. Requests without a traceparent fall through with an empty span context.

The global propagator is initialized once at boot in internal/bootstrap/runtime/otel.go to the W3C composite (TraceContext + Baggage). Without a real OTel SDK installed the propagator still works — the trace-id flows across the gateway → core hop unchanged because httputil.ReverseProxy + otelhttp.Inject preserve the inbound trace-id when no new span is started.
