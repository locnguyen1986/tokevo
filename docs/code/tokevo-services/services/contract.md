# tokevo-services/services/contract

## app_user.go

### `AppUserContextKey`

AppUserContextKey is the gin.Context key under which the gateway's auth chain stashes the ensured application user. Lives in contract (not internal/gateway/auth/) because core handlers need to read the user without depending on the gateway tree — depguard forbids internal/core → internal/gateway imports.

### `AppUser`

AppUser carries the fields of the application user that cross the gateway → core boundary. It mirrors internal/domain/people/user.User by design so the conversion is a field-for-field copy at the gateway (see gateway/auth.toContractAppUser).

Contract intentionally does NOT import internal/domain/people/user — that would create an inward dependency on a domain package that lives on the core side once contract becomes its own Go module. Duplicating the field set here is the explicit duplication the split plan trades for module independence.

### `AppUserFromContext`

AppUserFromContext returns the application user stashed by the gateway's ensureAppUser middleware. Returns (nil, false) when no user was resolved — public routes and pre-auth middleware reach handlers without a user.

Core handlers read user state through this contract function (or through AuthorizedRequest, which carries the numeric Principal.ID). Direct access to gateway/auth's GetUserFromContext is forbidden by depguard once the import-fence rules are enabled.

### `SetAppUser`

SetAppUser stores the resolved application user on the gin context. Only gateway-side middleware (ensureAppUser) should call this; handlers should read via AppUserFromContext.

### `AuthGate`

AuthGate is the narrow interface core route files need from the gateway's auth chain: a single method that returns the gin middleware which resolves the application user (calling ensureAppUser → SetAppUser under the hood).

Core route structs hold contract.AuthGate instead of \*authhandler.AuthHandler so they don't import the gateway tree. Wire binds \*gatewayauth.AuthHandler → contract.AuthGate at the composition root (cmd/server/wire.go's allProviders set).

The credential itself is checked at the gateway: core trusts the gateway-issued JWT (AcceptGatewayJWT middleware) and reads user state via AppUserFromContext.

### `AuthGate.WithAppUserAuthChain`

WithAppUserAuthChain prepends the app-user-resolution middleware to a handler chain. Used where a single route needs the auth chain as part of a multi-handler slice (e.g. routes registered with extra per-route middleware).

## authz_check.go

### `AuthorizationCheckRequest`

AuthorizationCheckRequest is the Gateway -> Auth permission-check contract. It is deliberately small: Gateway resolves the route policy/scope, while Auth decides whether the current caller is allowed at that scope.

### `AuthorizationCheckResponse`

AuthorizationCheckResponse is returned by tokevo-auth after evaluating the caller identity and RBAC snapshot.

## delegation.go

### `DelegatedTokenClaims`

DelegatedTokenClaims is the in-process alias for the verifier-side claim shape exposed by contract/authz/delegation. Re-exporting here means internal callers don't need to import that package directly, and a future rename of the underlying type stays a one-line change.

## delegation_purposes.go

### `PurposeMCPConnectorOutbound`

Delegation purposes — kept here so handler packages reference shared constants instead of magic strings.

### `PurposeCoreAccess`

PurposeCoreAccess is the gateway→core envelope purpose. Every request the gateway proxies to tokevo-core carries `purpose=core-access` in its delegation JWT. AcceptGatewayJWT on the core engine accepts only purpose ∈ { core-access, mcp.connector.outbound, responses.tool-call } and rejects everything else with 401.

### `PurposeBillingAccess`

PurposeBillingAccess is the gateway→billing envelope purpose. Every request the gateway proxies to tokevo-billing carries `purpose=billing-access`; billing's AcceptGatewayJWT accepts only this purpose and rejects everything else with 401.

### `AudienceCore`

AudienceCore is the cluster-private core service. The gateway uses it on every proxied request; only tokens whose aud claim equals this string are accepted by core's AcceptGatewayJWT middleware.

### `AudienceBilling`

AudienceBilling is the cluster-private billing service. The gateway mints it on every /v1/billing/\* hop; only tokens whose aud claim equals this string are accepted by billing's AcceptGatewayJWT.

## headers.go

### `AllAuthzHeaders`

AllAuthzHeaders enumerates every X-Tokevo-Authz-\* header name. Used by the gateway header-strip middleware and its unit test.

Internal callers that need a single header name should import pkg/authz/headers directly — there's no value in re-exporting the individual constants here.

### `LegacyIdentityHeaders`

LegacyIdentityHeaders enumerates the legacy header names that the gateway must strip on ingress. They're kept in this list so the same package owns BOTH the auth-contract header names and the "do not let clients spoof identity" deny-list.

### `ActingOrganizationHeader`

ActingOrganizationHeader is the RESPONSE header naming the organization a request was actually scoped to.

It exists because the acting organization is server-side session state. A client asks for "my billing" and the gateway decides whose; another tab, or another device, can change that answer between the moment a client decides to ask and the moment the gateway answers. Before this header, nothing on the wire named the tenant a response belonged to, so a client could narrow that window and never close it — it had to trust its own belief about a value it does not own.

It carries the NUMERIC organization id, which is what the gateway resolves and mints (`tokevo.principal.organization_id`). The `org_<16hex>` billing subject is not available here: the gateway has no path to an organization's public id on this branch, and inventing one would mean a second resolution that could disagree with the token.

It is set from the same value that goes into the delegation JWT, and it is STRIPPED on ingress and from every upstream response — a header a client or an upstream can write is not an assertion by the gateway.

### `ForwardedIdentityHeaders`

ForwardedIdentityHeaders enumerates the reverse-proxy header names that the gateway must strip on ingress.

## impersonation.go

### `ImpersonationTokenIssuer`

ImpersonationTokenIssuer is what the admin-impersonation handler needs to open a session on behalf of a target user. The interface lives in contract so the handler can depend on it without importing the package that holds the signing key; wire binds the adapter in core/internal/gateway/auth.

An impersonation session is an access token only. It is not renewable: a refreshed token would carry neither the time limit nor the impersonator's identity.

### `ImpersonationTokenIssuer.IssueImpersonationAccessToken`

IssueImpersonationAccessToken mints a signed access token for the target user, carrying impersonator metadata in the JWT attributes claim.

### `ImpersonationTokenIssuer.AccessTTL`

AccessTTL is the configured access token lifetime. Handler uses it to populate the response's `expires_in` field.

## manifest.go

### `Service`

Service names the binary that owns a route.

### `ServiceBilling`

ServiceBilling is the tokevo-billing binary (ee/services/billing, `tokevo_billing` schema). It owns credit grants, authorizations and Stripe effects; the gateway proxies /v1/billing/\* to it.

### `AuthorizationKind`

AuthorizationKind enumerates how the gateway authorizes the route. Standard kinds are enforced by gateway middleware; nonstandard kinds are checked inside core handlers.

### `AuthzUnset`

AuthzUnset is the zero value; a registered route names a kind.

### `AuthzNone`

- `AuthzNone          AuthorizationKind = "none"`: explicit public route, no auth

### `AuthzAuthOnly`

- `AuthzAuthOnly      AuthorizationKind = "auth-only"`: standard JWT/API-key, no permission gate

### `AuthzAPIKeyOrJWT`

- `AuthzAPIKeyOrJWT AuthorizationKind = "apikey-or-jwt"`: FROZEN public-API surface

### `AuthzOTLPAPIKey`

The handler's own middleware checks the key.

### `ScopeSource`

ScopeSource tells the gateway where to find the scope ID at request time. Each value implies a different extraction strategy.

### `ScopeSourceUnset`

ScopeSourceUnset is the zero value; a registered route names a source.

### `ScopeNotApplicable`

ScopeNotApplicable declares no scope extraction policy for ScopeNone. It does not strip request-derived scope attribution; identity-only routes that must ignore caller-supplied scope use ScopeStatic instead.

### `ScopeStatic`

ScopeStatic means there is no caller-selected scope ID. The gateway clears request-derived scope, organization and parent-team IDs. Used for platform scope, implicit active-organization scope, and identity-only ScopeNone routes such as media/files; it does not clear the principal's organization.

### `ScopeFromPath`

ScopeFromPath: ScopeParam names a path token like ":teamId".

### `ScopeFromBody`

ScopeFromBody: ScopeParam names a JSON field on the request body. Gateway middleware MUST buffer-and-restore the body so the handler can re-read it.

### `RoutePolicy`

RoutePolicy is the manifest entry attached to every registered route. Literals use named fields.

### `RoutePolicy.Method`

Method and Path are filled in by Registrar.Register from the call site; authors leave them zero in the literal.

### `RoutePolicy.Service`

Service is filled in from the registrar's ownership; authors leave it zero in the literal.

### `RoutePolicy.AuthzKind`

AuthzKind is what the gateway enforces TODAY.

### `RoutePolicy.TargetAuthzKind`

TargetAuthzKind is the post-migration goal. Equal to AuthzKind once the migration completes. The graduation lint reads this to decide what middleware must exist before a row leaves nonstandard_auth_in_core.txt.

### `RoutePolicy.ScopeParam`

- `ScopeParam  string`: path-param name OR body-JSON field name

### `RoutePolicy.Permission`

Permission is empty unless AuthzKind == AuthzPermission.

### `RoutePolicy.Frozen`

Frozen marks the §3 stable public API surface — exempt from path-param standardization (§8) and auth-mechanism changes.

## manifest_collector.go

### `processManifest`

Process-wide route-policy collector.

A Registrar built without an explicit slice writes here, so route files need no slice threaded through their constructors. Tests read it to check what an HTTP server registered.

### `recordPolicy`

recordPolicy appends to the process-wide buffer. It is intentionally unexported — call sites should always go through Registrar.Register.

### `ProcessManifest`

ProcessManifest returns a snapshot of every RoutePolicy that has been registered through any Registrar built without an explicit slice.

### `ResetProcessManifest`

ResetProcessManifest clears the buffer. Tests use it; production code must not.

## org_invite.go

### `OrgInvite`

OrgInvite is one organization invitation as the invitation store reports it.

Timestamps are RFC 3339 strings rather than time.Time: they cross a service boundary as JSON and are only ever rendered, never arithmetic'd, so parsing them into a time only to format them again would add a failure mode for no gain.

### `OrgInvite.InviteToken`

InviteToken is the single-use bearer credential for acceptance. It is populated on create and deliberately empty everywhere else.

### `OrgInviteCoded`

OrgInviteCoded is implemented by errors that carry the invitation store's stable error code, so handlers can map a failure to a status without matching on message text.

Codes: invalid_email, invalid_role, invalid_organization, already_invited, already_used, expired, wrong_recipient, not_found.

### `OrgInviteDirectory`

OrgInviteDirectory is the narrow capability the core organization-invite handler needs from the invitation store, which lives in the auth service.

The interface lives in contract because the handler sits under core/internal/handlers/, which the depguard fence forbids from importing core/internal/infra/auth/ — the same reason ImpersonationTokenIssuer exists. Wire binds the concrete auth-side client at the composition root.

Note what is NOT here: granting the membership. Auth owns the invitation record; core owns the act of joining, because a membership means core's roster row AND auth's membership + RBAC rows, and the only path that writes all three is the organization service's member upsert with its outbox mirror. Acceptance binds the token here; core grants and then records completion.

### `OrgInviteDirectory.Create`

Create issues an invitation. The returned invitation carries its token.

### `OrgInviteDirectory.List`

List returns an organization's invitations, without their tokens.

### `OrgInviteDirectory.Revoke`

Revoke withdraws an invitation. orgID is enforced by the store, so an id belonging to another organization cannot be revoked by guessing it.

### `OrgInviteDirectory.Lookup`

Lookup previews an invitation without consuming it.

### `OrgInviteDirectory.Accept`

Accept binds consumption to the recipient. Interrupted grants can be resumed by that same user; completed grants must never be replayed.

### `OrgInviteOptions`

OrgInviteOptions carries org-validated presentation and team selection.

## principal.go

Package contract is the only internal package both internal/gateway/... and internal/core/... may import. It defines the gateway → core handoff: who the caller is, what scope they have access to, and what the gateway already verified before invoking core.

Today these values flow through gin.Context. Tomorrow, when the binary splits, gateway code serializes them into the X-Tokevo-Authz-\* headers from contract/authz/headers and core deserializes them via FromHeaders.

### `PrincipalType`

PrincipalType enumerates who is calling. The wire value matches the X-Tokevo-Authz-Principal-Type header.

### `PrincipalUnknown`

PrincipalUnknown is produced when the upstream auth method cannot be classified (a future-added domain.AuthMethod that this layer has not learned yet). Handlers MUST treat it as "not a recognized principal" — never as authenticated. Distinct from the zero value "" which means "no principal context populated at all".

### `KeyClass`

KeyClass is the CLASS of an API key: what the credential is allowed to invoke. The wire values match tokevo_auth.api_keys.kind (auth migration the schema) and the `key_class` field of the /api/auth/identity payload.

### `KeyClassUnset`

KeyClassUnset is the zero value: the caller did not authenticate with an API key (session bearer, service token), or the key predates the class column. It MUST never be treated as KeyClassManagement.

### `KeyClassInference`

KeyClassInference is the default class — the LLM dialects (/v1/chat/completions, /v1/messages, /v1/responses, byte-for-byte passthrough, /v1/images/\*).

### `KeyClassManagement`

KeyClassManagement is a control-plane-only key. It is refused on any route policy declaring KeyClassInference, so a leaked automation key cannot spend credits.

### `Principal`

Principal describes the authenticated caller. Numeric IDs are used throughout because slug → id resolution is a gateway concern and core must never re-resolve.

### `Principal.TeamID`

TeamID is the CREDENTIAL's container: the team a service-account key belongs to, or a personal key's validated default team. Derived from the key at authentication time and carried in a signed claim.

This is the ONLY team attribution that may be trusted for usage attribution or budget. Do not confuse it with a request-derived team id (ScopeRef.ID at team scope, or the X-Tokevo-Team-ID header), which originates in caller-controlled input.

Zero for a personal key with no default team, for session/JWT callers, and on delegation tokens minted before the claim existed.

### `Principal.Email`

Email is empty for non-user principals.

### `Principal.EmailVerified`

EmailVerified reports that auth vouches the address is the person's. It is set for a session and for a person's API key, never for an agent.

### `Principal.Subject`

Subject mirrors the JWT `sub` claim. Held for audit only — never used for authz decisions inside core.

### `Principal.APIKeyID`

APIKeyID is the canonical tokevo_auth.api_keys id (UUID) of the key the caller authenticated with, carried by the delegation JWT's tokevo.principal.api_key_id claim. Empty for session/bearer and service principals — so it identifies a credential, never a caller, and must not be used as an authorization input. It exists so per-key accounting (billing plan C3 spend limits, per-key cost rollups) can attribute a request to one specific key rather than to its owning user.

### `Principal.KeyClass`

KeyClass is the class of the credential (A2a's api_keys.kind), carried by the tokevo.principal.credential_class claim. KeyClassUnset for session/bearer and service principals — and, during a rolling deploy, for an API-key principal minted by a gateway that predates the claim. It MUST NOT be read as KeyClassManagement in either case.

The gateway is the enforcement point (route policies + enforceKeyClass); core holds the value for defence in depth and for attribution, never as its primary authorization input.

### `Principal.BillingSubjectID`

BillingSubjectID is the canonical billing_subject_id (core organizations.public_id, `org_…`) of the org that pays for this request, carried by the tokevo.billing.subject_id claim.

Contract BS-3/PB-8: it is NOT interchangeable with OrgID. OrgID is a numeric scope/analytics id whose meaning depends on which of two independently-sequenced tables produced it; this is the opaque, permanent identifier financial rows are keyed on. Empty means the principal is unbound and therefore free-models-only (PB-3) — never "fall back to OrgID".

Treat it as opaque: at most 64 bytes, case-sensitive, matching ^org_[0-9a-f]{16}$ at the ingress boundary (BS-2). Do not parse it and do not derive a numeric id from it.

### `Principal.AgentType`

AgentType, AgentID and AgentRevision are the API key's MANUAL agent classification (contract/agentattr) as auth observed it when it validated the credential for this request, carried by the tokevo.principal.agent_\* claims. Empty/zero for session and service principals, for unassigned keys, and for tokens minted before the claims existed. Attribution metadata only: core stamps them on the usage fact and never reads them as an authorization input.

### `Principal.ServiceAccountID`

ServiceAccountID is the owning agent's public id (sa_…) when this api_key principal is an agent key, from the tokevo.principal.service_account_id claim. Empty for people.

### `Principal.CaptureCap`

CaptureCap is the agent's data-capture ceiling from the tokevo.principal.capture_cap claim (contract/capturecap). Empty means inherit. Only set alongside ServiceAccountID; it can only lower the organization's capture decision.

### `Principal.ServiceAccountName`

ServiceAccountName is the agent's display name from the tokevo.principal.service_account_name claim. Only set alongside ServiceAccountID; core mirrors it onto the agent's backing user so analytics can label the agent. Never an authorization input.

### `ScopeKind`

ScopeKind enumerates the resource scopes RBAC understands. The wire value matches the X-Tokevo-Authz-Scope-Kind header.

### `ScopeUnset`

ScopeUnset is the zero value; a registered route names a kind.

### `ScopeNone`

ScopeNone marks a route that legitimately has no resource scope (public routes, frozen public-API endpoints).

### `ScopeRef`

ScopeRef pins a request to a specific scope instance.

### `AuthorizedRequest`

AuthorizedRequest is everything a core handler legitimately needs from the gateway. The handler must read it via AuthorizedRequestFromContext rather than dipping into raw headers.

### `AuthorizedRequest.DelegatedToken`

DelegatedToken is non-empty only for the narrow paths that need it (MCP connector outbound, /v1/responses tool calls).

### `authorizedRequestRequestKeyType`

authorizedRequestRequestKey is the typed key used to stash AuthorizedRequest on the \*http.Request's context.Context. We use a dedicated unexported type so other packages cannot accidentally collide on a string key.

It is stored twice so code that has only the \*http.Request finds it too.

### `SetAuthorizedRequest`

SetAuthorizedRequest stores ar on both the gin context and the underlying \*http.Request's context.Context. Only gateway-side middleware should call this; handlers should read via AuthorizedRequestFromContext.

### `AuthorizedRequestFromContext`

AuthorizedRequestFromContext returns the AuthorizedRequest associated with the request, plus a boolean that is false when no gateway middleware ran. New core handlers must use this and never read X-Tokevo-Authz-\* headers directly — that responsibility belongs to the gateway-side adapter that populates the context.

Checks gin's c.Keys first and falls back to the \*http.Request's context.

### `ContextWithAuthorizedRequest`

ContextWithAuthorizedRequest stashes an AuthorizedRequest on a plain context under the same key AuthorizedRequestFromRequestContext reads.

The gin middleware sets this for real traffic; this exists for callers that only have a context.Context — background workers replaying a request's identity, and tests that need to exercise attribution without a gin stack.

### `AuthorizedRequestFromRequestContext`

AuthorizedRequestFromRequestContext is the gin-agnostic accessor used by the gateway HTTP dispatcher (which sits below gin and only sees an \*http.Request). When the gateway proxies a request to core, the AR set by the gateway-side auth middleware must travel via the request-context key, since gin's c.Keys never reaches the reverse-proxy Director.

## registry.go

Static-file mounts (gin.Static / StaticFile / StaticFS / StaticFileFS) are intentionally not exposed by Registrar. The routemanifest check forbids them everywhere, which means a future contributor who needs a static asset is forced to reintroduce a wrapper here that records a RoutePolicy alongside the gin call. That keeps static mounts visible in the manifest; an unannotated static helper would let a static path slip into a protected prefix unnoticed.

### `Registrar`

Registrar is the only allowed entry point into gin's route registration surface. Every production route registration must go through it so the manifest stays the single source of truth.

Register is a thin wrapper around gin's Handle that records the policy.

### `Registrar.pathPrefix`

pathPrefix mirrors gin's internal BasePath so the manifest records the full URL the gateway serves, even though Register receives a path relative to the group.

### `basePath`

basePath extracts the effective prefix from a gin.IRoutes value when possible (gin.Engine and \*gin.RouterGroup both expose BasePath). Returns "" for unrecognized types.

### `NewRegistrar`

NewRegistrar constructs a Registrar bound to a specific gin router and service ownership. The engine pointer is optional; pass it only on the root registrar where fallbacks/static helpers may legitimately be registered.

Pass out=nil to write into the process-wide manifest collector (ProcessManifest). Pass an explicit slice when the caller needs an isolated buffer.

### `Registrar.Group`

Group returns a child registrar bound to a sub-path group. The returned Registrar inherits the parent's policy collector so all entries land in one manifest.

### `Registrar.Use`

Use installs middleware on the underlying gin router. Provided so call sites do not have to reach for r.Underlying() for the common case.

### `Registrar.Underlying`

Underlying returns the wrapped gin.IRoutes. Use sparingly — every production-time route mount should go through Register.

### `Registrar.Service`

Service returns the service ownership this registrar enforces.

### `Registrar.Register`

Register registers a route through gin AND captures its policy in the manifest. The handler runs after the supplied middleware chain.

Authors leave p.Method, p.Path, and p.Service zero in the literal; this method fills them in.

### `Registrar.RegisterFallback`

RegisterFallback installs a NoRoute handler on the root engine. Only callable on a registrar built with a non-nil engine.

### `catchAllMethods`

catchAllMethods are the HTTP methods registered by RegisterCatchAll. Matches gin.IRoutes.Any's coverage so a caller migrating from a raw gin Any() call keeps identical method semantics.

### `Registrar.RegisterCatchAll`

RegisterCatchAll mounts a single handler for every standard HTTP method on `path` (which typically ends in `/*proxy` or `/*any`) and records ONE manifest entry with Method="\*". Used by gateway-side proxy mounts where the downstream service owns the actual route surface and we only need a single manifest row to mark the prefix as proxied.

### `joinPath`

joinPath combines a group prefix with a relative path, normalizing the boundary so the manifest matches what gin actually serves. Empty prefix returns the path unchanged. Empty rel resolves to the prefix (or "/" at the root) — gin's joinPaths behavior for the "register at group root" idiom.
