# tokevo-services/services/auth/internal/http

## api_key_agent_handlers.go

Agent classification over HTTP (workspace redesign, Release A).

```text
PUT /auth/api-keys/{id}/agent   owner-only classification edit (CAS on expected_revision)
GET /auth/api-keys/agents       sanitized projection of an organization's key→agent assignments
```

The projection exists so the Agents page can join usage (core, grouped by agent_id) to the CURRENT linked keys without the browser enumerating every member's private key inventory. What it returns depends on standing IN THE ACTIVE ORGANIZATION, checked here against auth's own RBAC store:

```text
scope=me   the caller's own keys — always, with names;
scope=org  needs org.usage_limits.manage (the same authority the org
           usage analytics surface requires): per-agent key and owner
           COUNTS, plus the caller's own keys by name. Foreign key names
           and owner identities are included only for org.admin, the
           organization's configuration authority. Platform standing
           never satisfies either — the wall applies.
```

Nothing here returns a secret, a hash, a prefix or a suffix.

### `permOrgUsageView`

permOrgUsageView is the org-scope permission the org usage analytics surface is gated on (gateway route table, /v1/admin/active-org/usage).

### `permOrgAdmin`

permOrgAdmin is the organization's configuration authority.

### `setAPIKeyAgentRequest.ExpectedRevision`

ExpectedRevision is the agent_revision the client read. Required, so a client that never looked cannot overwrite what another tab just set.

### `handleSetAPIKeyAgent`

handleSetAPIKeyAgent implements PUT /auth/api-keys/{id}/agent.

### `maxProjectedKeysPerClass`

maxProjectedKeysPerClass bounds how many key identities one group carries per class (active / inactive). Acme's production organization holds 4,597 keys, 4,504 of them expired CLI and task keys, and the first projection listed every one of them (1.2 MB, a 4,600-row table). The page this feeds is about the CURRENT assignment, so a group gets its active keys first, its inactive keys only on request, and never more than a page of either. The counts are always complete.

### `agentGroupProjection.LinkedKeys`

LinkedKeys counts keys currently assigned to this agent that are ACTIVE — not revoked, expired or disabled — i.e. the keys that can still admit a request under it. ExpiredKeys, DisabledKeys and RevokedKeys count the rest, so the whole assignment is the sum of the four. All are CURRENT facts and distinct from historical usage attribution.

### `agentGroupProjection.LinkedOwners`

LinkedOwners is the number of distinct owners of the ACTIVE keys.

### `agentGroupProjection.Keys`

Keys carries the identities the caller may see (their own keys always; every key when they hold org.admin in the organization): active keys first, by name, at most maxProjectedKeysPerClass of them; inactive keys follow only when the request asked for them (include_inactive=true), most recently inactivated first — the EARLIEST of revoked_at, disabled_at and an already-passed expiry, i.e. when the key actually stopped working — under the same cap.

### `agentGroupProjection.KeysOmitted`

KeysOmitted is how many ACTIVE visible keys the cap left out. InactiveKeysOmitted is how many inactive visible keys are not in Keys — every one of them unless include_inactive was requested.

### `projectedKey`

projectedKey pairs a key's projection with the ordering fact the wire shape does not carry: when an inactive key stopped being usable. A revoked or disabled key may carry an expiry far in the future, so its own timestamp is the honest one; only an expired key is ordered by its expiry.

### `inactiveSince`

inactiveSince is the moment a key left the active class: the EARLIEST of the events that ended it. A key that expired and was revoked afterwards stopped working at its expiry, so that is the time it is ordered by even though its status class is "revoked". Zero for an active key.

### `groupAccumulator`

groupAccumulator collects one agent group's keys before the cap is applied.

### `groupAccumulator.finish`

finish orders and caps the collected keys into the wire shape.

### `agentAssignmentsResponse.CanViewIdentities`

CanViewIdentities says whether Keys carries EVERY key (org.admin) or only the caller's own. Counts are complete either way.

### `handleListAgentAssignments`

handleListAgentAssignments implements GET /auth/api-keys/agents.

- `identity, _, err := authz.storeIdentity(c.Request.Context(), c.Request.Header)`: Same default the identity endpoint applies: a caller who never switched acts in their first membership.
- `includeInactive := strings.EqualFold(strings.TrimSpace(c.Query("include_inactive")), "true")`: include_inactive=true adds the expired, disabled and revoked keys the caller may see to each group's key list (still capped). The default answer carries active keys only; the counts are complete either way.

### `projectAgentAssignments`

projectAgentAssignments groups an organization's (or a caller's) keys by agent identity and redacts what the caller may not see. Pure, so it is unit-tested without a store.

Every key is COUNTED in its status class (active / expired / disabled / revoked); only the keys the caller may see are LISTED, active ones first (by name) and inactive ones only when includeInactive is set (most recently inactivated first), each class capped at maxProjectedKeysPerClass.

- `hist := make([]agentIdentityProjection, 0)`: Historical identities: ever assigned in the organization but with no current key — a retired agent whose usage rows still exist.

## api_key_allowed_ips_handlers.go

### `rememberCallerIP`

`c.ClientIP()` is the first address in `X-Forwarded-For`. The gateway overwrites that header, so the first address is the one the gateway worked out. Auth is not published on its own.

### `bindAllowedIPs`

A missing field is an error, so a misspelled one does not clear the list.

### `refuseInferenceKeyIPChange`

Inference keys sit in the applications that leak them. Such a key must not lift the limit of another.

## api_key_handlers.go

### `createAPIKeyRequest.OrganizationID`

OrganizationID names the org to bind the key to. Membership is verified in the service (application.CreateAPIKeyInput.OrganizationID).

When omitted/0 the binding is resolved server-side: the caller's active org, else their sole org, else — for a caller with no orgs at all — a personal-org provisioning intent. It is no longer "leave the org NULL and float": under contract PB-1 every new inference-capable principal binds to exactly one payer, and PB-2 makes that binding immutable, so a key that followed its owner's live active org would be a mutable payer.

A caller who belongs to several orgs and has no active one gets a 400 rather than a guess (PB-4).

### `createAPIKeyRequest.Kind`

Kind is the key CLASS: "inference" (default) or "management". Management keys are refused on inference routes by the gateway.

### `createAPIKeyRequest.AgentType`

AgentType / AgentLabel are the optional manual agent classification (claude_code | codex | opencode | custom + label). Omitted means unassigned, which is exactly what every older client gets.

### `apiKeyResponse.AttributedTeamID`

AttributedTeamID is the team this key's requests attribute to right now: default_team_id when set, else the team derived from the owner's live membership (legacy keys minted before the team question), else absent. Equal to default_team_id ⇒ fixed at creation; present while default_team_id is absent ⇒ derived and follows membership changes.

### `apiKeyResponse.Kind`

Kind is the key class ("inference" | "management").

### `apiKeyResponse.OrganizationID`

OrganizationID is the numeric org the key is bound to (0 = unbound). It is the RBAC/analytics scope, NOT the payer — see BillingSubjectID.

### `apiKeyResponse.DisabledAt`

DisabledAt is the reversible-disable instant (null = enabled). Distinct from RevokedAt, which is terminal.

### `apiKeyResponse.BillingSubjectID`

BillingSubjectID is the canonical billing subject (`org_…`) this key spends against. Immutable once set (contract PB-2). Empty ⇒ unbound.

### `apiKeyResponse.BindingState`

BindingState is one of "bound", "pending_org" or "legacy_unbound" (contract PB-12). The last two both have no payer but mean opposite things — "not yet" vs "never, by grandfather" — so they are reported distinctly rather than collapsed into the Unbound flag.

### `apiKeyResponse.Unbound`

Unbound is true for a key with no payer. Such a key is free-models-only and excluded from billing enrollment (PB-3), and its other properties cannot be changed until it is bound (POST .../bind).

Reported as an explicit boolean, not left for clients to infer from an absent billing_subject_id, because "field missing" is exactly what an older client sees when talking to an older auth — and it would then read every key as unbound.

### `apiKeyResponse.BindingRequiredAfter`

BindingRequiredAfter is the configured API_KEY_BINDING_DEADLINE, surfaced only on unbound keys and only when a deadline is configured. Absent means no deadline has been announced.

### `apiKeyResponse.ProvisioningState`

ProvisioningState is the personal-org provisioning state this key is waiting on (REQUESTED / PROVISIONED_CORE / PROVISIONED_BOTH / ACTIVE / BLOCKED / FAILED / ABANDONED), empty when the key is not waiting on one. A key whose state is not ACTIVE cannot serve inference at all — not even free models (PP-2).

### `apiKeyResponse.ProvisioningIntentID`

ProvisioningIntentID is the intent's id, for support lookups and for core's transition calls.

### `apiKeyResponse.AgentType`

Agent classification. AgentType is empty when unassigned; AgentLabel only accompanies a custom type; AgentID is the stable grouping identity analytics filters on. AgentRevision is reported unconditionally (0 = never classified) because the edit endpoint requires it back as expected_revision — an absent field must never read as "unknown revision".

### `handleAPIKeyRoutes`

- `if c.Request.Method == http.MethodGet {`: The agent-assignment projection is a COLLECTION route that would otherwise read as key id "agents"; matched before the id shapes.
- `case c.Request.Method == http.MethodPut && action == apiKeyActionAgent:`: Unrecognized shape — decline so the dispatcher falls through to its 404 rather than reporting a bad id on a route that does not exist.

### `handleInternalSystemAPIKey`

- `created, err := svc.Create(c.Request.Context(), application.CreateAPIKeyInput{`: The active org is NOT zeroed any more: an inference-capable system key binds like any other (PB-1), and the owner's active org is the same binding the service would resolve for them anyway. A user with no orgs gets a provisioning intent, which is the designed answer rather than a key with a mutable payer.

### `handleCreateAPIKey`

- `if kind == apikey.KindManagement && mintedByAPIKey(caller) && caller.KeyClass != string(apikey.KindManageme...`: A management key may not be minted BY an inference key. The gateway refuses an inference key on management routes and tells the caller to "use a management-class key or a session" — but this account route is not class-gated by the gateway, so without this check an inference key could mint a management key here and walk straight through that wall. A human session may mint either class; a management key may mint one (rotation). Only an inference-class (or unclassed, fail-closed) API-key principal is refused.
- `created, err := svc.Create(c.Request.Context(), application.CreateAPIKeyInput{`: The org binding — including the membership check that authorizes an explicitly-requested org — is resolved by the service (PB-1/PB-4). It used to be done here, and the caller's active org had to be zeroed to stop it leaking into the mint; both moved so that every mint path (manual, system, CLI login) obeys one rule instead of three.
- `c.JSON(http.StatusCreated, apiKeyResponseFromKey(created.Key, created.Secret, svc.BindingDeadline()))`: 201 even when the key is parked on a provisioning intent: the key row exists and the secret is real. The response's provisioning_state and binding_state say it cannot serve inference yet, which is the honest answer — a 202 would imply the resource is not there.

### `handleSystemAPIKey`

- `created, err := svc.GetOrCreateSystem(c.Request.Context(), user, requestedTTL(req.ExpiresIn, req.ExpiresInS...`: The caller's active org is no longer zeroed — see handleInternalSystemAPIKey and APIKeyService.GetOrCreateSystem.

### `maxKeyIDsPerList`

maxKeyIDsPerList bounds ?ids= so the endpoint cannot be turned back into a full-inventory read one request at a time.

### `parseKeyIDsQuery`

parseKeyIDsQuery reads ?ids=a,b,c — comma-separated, trimmed, deduplicated. It answers 400 itself and returns ok=false for a malformed or oversized list; an absent parameter is ok with no ids.

### `handleListAPIKeys`

handleListAPIKeys implements GET /auth/api-keys. Without ?ids= it lists the caller's inventory (system keys only with include_system=true); with ?ids= it returns just the named keys, system keys included — the shape the analytics API-key dimension uses to label the few keys a breakdown shows.

### `listAPIKeysFor`

listAPIKeysFor is the authenticated body of GET /auth/api-keys: ?ids= wins over include_system (the named keys come back whatever their class), an id the caller does not own is simply absent, and a malformed list is 400. Split from the handler so it can be exercised without an identity store.

### `handleGetAPIKey`

handleGetAPIKey returns one of the caller's own keys, so a client can read back the class + disabled state after an enable/disable call.

### `handleSetAPIKeyDisabled`

handleSetAPIKeyDisabled implements POST /api/auth/api-keys/{id}/disable and .../enable — the reversible half of the key lifecycle. Disabling is idempotent; a revoked key can never be re-enabled (409).

### `handleBindAPIKey`

handleBindAPIKey implements POST /api/auth/api-keys/{id}/bind — the single seam through which a grandfathered UNBOUND key acquires a payer (contract PB-1a's migration window). It is not a "move": an already-bound key is refused 409, because PB-2 makes the binding immutable.

### `bindAPIKeyRequest.OrganizationID`

OrganizationID is the org to bind to. Required, and validated against the caller's active membership in the service — a caller may only bind their own key to an org they actually belong to.

### `validAPIKeyID`

validAPIKeyID rejects the empty/"null" id the frontend has historically been capable of sending, writing the 400 itself.

### `writeAPIKeyError`

writeAPIKeyError maps the api-key domain errors onto status codes once, so every api-key endpoint answers the same way for the same condition.

The client only ever sees the CANONICAL sentinel's own message — never err.Error(). Matching on errors.Is means the value can be a wrapper (fmt.Errorf("...: %w", ErrNotFound)), and forwarding the wrapper's text would leak whatever context the repository added: driver, DSN, schema, constraint or connection details. Unrecognized errors get a fixed generic body and are logged server-side.

- `c.JSON(http.StatusConflict, gin.H{"error": apikey.ErrRevoked.Error()})`: Terminal-state conflict: revocation forbids the requested transition.
- `c.JSON(http.StatusConflict, gin.H{"error": apikey.ErrConflict.Error()})`: A lost race the caller can simply retry. Also 409.
- `c.JSON(http.StatusConflict, gin.H{`: The client's expected_revision is behind. 409 with a stable code so the UI reloads the key and asks again instead of retrying blindly.
- `c.JSON(http.StatusBadRequest, gin.H{`: The caller must name a payer; the service refuses to guess (PB-4). A stable code so a UI can react by prompting for an org rather than showing a generic validation error.
- `c.JSON(http.StatusConflict, gin.H{`: PB-2. 409 rather than 400: the request is well-formed, it is the resource's state that forbids it.
- `c.Header("Retry-After", provisioningRetryAfterSeconds)`: PP-2: 503 + Retry-After, deliberately not 402 and not 403. This is a platform-side provisioning delay that will most likely succeed, and the "buy more credits" answer is reserved for confirmed insufficiency.
- `c.Header("Retry-After", provisioningRetryAfterSeconds)`: The org exists numerically but its mirrored public_id has not arrived from core yet. Retryable, and NOT a client error: minting against it would produce a key that is bound for RBAC and unbound for billing.
- `c.JSON(http.StatusUnprocessableEntity, gin.H{`: Cannot become valid by retrying, so 422 rather than the 503 an unresolved (but well-formed) subject gets.
- `c.Header("Retry-After", provisioningRetryAfterSeconds)`: The caller's personal org exists but is no longer usable as a payer — archived, membership removed, or owner grant revoked since it was provisioned. Nothing was minted. Retryable, because the common cause is outbox lag rather than a permanent revocation.
- `c.JSON(http.StatusServiceUnavailable, gin.H{`: The deploy gate: personal-org provisioning is off, so a zero-org caller cannot be given an org. 503 with Retry-After omitted — an operator has to enable it, no amount of client retrying will.
- `log.Warn().Err(err).Str("path", c.Request.URL.Path).Msg("api key endpoint unavailable: auth store not confi...`: The key store is not wired on this instance. That is an availability condition, not a client mistake, and it is retryable.

### `provisioningRetryAfterSeconds`

provisioningRetryAfterSeconds is the Retry-After the pending-provisioning refusals advertise. It is short relative to the 15-minute provisioning deadline on purpose: the handshake usually completes in seconds (one core insert plus one outbox hop), so a client that backs off for minutes would wait far longer than the work takes.

### `currentUser`

currentUser resolves the signed-in person, or writes the refusal and reports false; the handler must then return.

### `currentUserIdentity`

currentUserIdentity is currentUser plus the resolved identity, so a handler can see HOW the caller authenticated (AuthMethod, KeyClass) — not just who they are. A privileged mint uses this to require a human session rather than accept an API key acting as its owner.

- `if resp.ServiceAccountID != "" {`: An agent's backing principal is never a user of these routes, even if the dispatcher's guard were bypassed.

### `mintedByAPIKey`

mintedByAPIKey reports whether the caller authenticated with an API key rather than a human session. An API key's AuthMethod is "api_key"; a human session is "jwt" or "oidc" (the same split the GitHub-evidence and bootstrap handlers key off). Empty is treated as not-a-human-session, fail-closed.

### `apiKeyActionAgent`

apiKeyActionAgent is the classification-only edit (PUT). It is not a general key mutation route: the service touches nothing but agent_\*.

### `splitAPIKeyAction`

splitAPIKeyAction splits the path remainder after /api-keys/ into the key id and an optional trailing sub-action ("enable" | "disable").

The bool is the SHAPE verdict, kept separate from the id so the dispatcher can tell "this is one of my routes" from "this id is unusable". Without it, an unknown deeper path (`/api-keys/<id>/anything`) collapsed into an empty id and was answered 400 by the id validator, when the documented behaviour — and the pre-existing behaviour for such paths — is to decline and let the dispatcher fall through to its 404.

Recognized shapes:

```text
""                 -> ("",  "",      true)  // /api-keys/ : 400 "id required", as before
"<id>"             -> (id,  "",      true)
"<id>/enable"      -> (id,  enable,  true)
"<id>/disable"     -> (id,  disable, true)
"<id>/bind"        -> (id,  bind,    true)
anything else      -> ("",  "",      false) // decline; not our route
```

- `return "", "", true`: Preserved deliberately: a bare /api-keys/ keeps answering 400 "api key id required" rather than becoming a 404.

### `apiKeyResponseFromKey`

apiKeyResponseFromKey projects a key onto the wire shape. deadline is the configured API_KEY_BINDING_DEADLINE (nil when unset) and is surfaced only for unbound keys — advertising a binding deadline on a key that is already bound would read as "this will stop working", which is the opposite of true.

- `kind = apikey.KindInference`: Defensive: a store that predates the schema (or a fake in a test) can hand back an empty class. Report the default rather than an empty string so a client never has to guess.

## app_access_handlers.go

### `appsPrefix`

Connected applications (domain/appaccess).

```text
POST /auth/apps/eligibility                 application's realm token
GET|PUT /auth/apps/organization             org.admin (session)
POST /auth/apps/directory-tokens            org.admin (session)
DELETE /auth/apps/directory-tokens/{id}     org.admin (session)
GET|POST /auth/apps/delegations             the member (session)
DELETE /auth/apps/delegations/{id}          the member (session)
GET /auth/directory/v1/members              directory token
GET /auth/directory/v1/events               directory token
```

### `handleAppEligibility`

handleAppEligibility answers for the realm token in Authorization. 401 is a token the application must not trust; 503 is "unknown": the application must deny until it gets an answer.

### `startAppEventPrune`

startAppEventPrune trims the change feed to its retention window, hourly.

## authorize.go

### `orgStore`

orgStore is the subset of the auth store the organization-switcher handlers need. Kept as an interface so the handlers can be unit-tested with a fake.

### `identityResponse.APIKeyID`

APIKeyID is the CANONICAL api_keys.id (UUID) of the credential the caller authenticated with, empty for every non-API-key shape. The gateway mints it into the delegation JWT (tokevo.principal.api_key_id) so downstream services can attribute spend to a specific key.

### `identityResponse.KeyClass`

KeyClass mirrors api_keys.kind ("inference" | "management") and is empty for non-API-key credentials. The gateway enforces class routing on it: a management key is refused on inference routes. Empty must never be read as "management".

### `identityResponse.AgentType`

AgentType / AgentID / AgentRevision are the key's manual agent classification as it stood when this credential was validated. Empty for non-API-key credentials and unassigned keys. The gateway mints them as tokevo.principal.agent_\* for usage attribution.

### `identityResponse.ServiceAccountID`

ServiceAccountID is the owning agent's public id (sa_…) when the credential is an agent key. The gateway mints it as tokevo.principal.service_account_id; core admits the agent's backing principal, which has no email, on it.

### `identityResponse.CaptureCap`

CaptureCap is that agent's data-capture ceiling (inherit, metadata_only or off). The gateway mints it as tokevo.principal.capture_cap; core can only lower capture with it.

### `identityResponse.BillingSubjectID`

BillingSubjectID is the canonical billing subject (`org_…`) that pays for requests made with this credential — contract BS-1/PB-7. The gateway mints it as the tokevo.billing.subject_id delegation claim.

Empty means the principal is UNBOUND ⇒ free-models-only (PB-3). It is NOT interchangeable with organization_id below (PB-8): that one is a numeric RBAC/analytics scope, ambiguous between core's and auth's independently-sequenced org tables (BS-3), and for an API key it can resolve to a live active org that the key does not bill.

### `identityResponse.IsAdmin`

IsAdmin is true when the caller has platform-admin standing. Resolution: email is in SYSTEM_ADMIN_EMAIL OR the RBAC catalog grants the principal a platform-scope admin permission (admin.\* or org.admin). Frontend's checkAdminStatus reads `is_admin` so the route guard for /admin/\* and the admin sidebar gates rely on this field being populated.

### `identityResponse.HasInternalAccess`

HasInternalAccess gates the internal-only usage dashboards (/v1/usage, e.g. the usage leaderboard). It is true for platform admins OR any caller whose verified email is in an internal domain (INTERNAL_EMAIL, empty by default), matching tokevo-core's RequireInternalEmail. Deliberately broader than IsAdmin: non-admin internal users must still pass.

### `identityResponse.Roles`

Roles surfaces coarse access roles the web app's access gate reads. Today it carries "invited_users" for externally-invited accounts that were approved through the auth invite flow, so the frontend admits them without an internal email. Omitted when empty.

### `authorizer.handle`

- `return`: The gateway calls /authorize on every request, so this is the second place a pending_org key must not be reported as an authorization failure — a 401/502 here is indistinguishable from a broken credential or a broken auth service.
- `if req.Scope.Kind == contract.ScopeOrg && req.Scope.ID == 0 {`: Org-scoped routes with no resolved scope id must authorize against the caller's ACTIVE organization, which is the org Core will act on (contract.Principal.OrgID → orgscope). The gateway pins scope.Kind=org with no id for static admin routes (ScopeStatic → scope.ID=0).

  The bind is UNCONDITIONAL, not "only when req.OrganizationID == 0": OrganizationID reaches us from the gateway's request-scope resolution, which reads organization_id out of the query string and body. Honoring a caller-supplied value let an admin of org B send `?organization_id=B` at an org-A surface — auth checked org B, Core wrote org A. The gateway now strips it for ScopeStatic routes; overriding here too means neither service alone has to be right.
- `if a.isAllowlistedAdmin(identity) && adminEmailAllowsScope(req.Scope.Kind) {`: SYSTEM_ADMIN_EMAIL operators are platform admins everywhere else (populateAdminFlags' is_admin, core's RequireAdmin, JWT roles) — the permission gate must agree, or an allowlisted admin whose RBAC rows haven't been seeded yet (e.g. the preview-login account, or an operator added to the env list between deploys) passes the /admin/\* route guard but 403s on every platform admin API behind it.

  The allowlist grants PLATFORM standing only. Letting an env var carry its holder into an organization's own surfaces would reopen the wall through the back: an org's members, roles and settings answer to that org's admins, and a platform operator enters by impersonating its owner.

### `authorizer.permissionSnapshot`

- `if ok {`: User exists but has no RBAC assignments yet (e.g. fresh OIDC upsert before any role grant). Return an empty-but-valid snapshot so downstream Allows() correctly resolves to "permission denied" (403), not "permission snapshot unavailable" (502).

### `identityUserID`

identityUserID converts the identity's string id into the uint shape the snapshot carries. Returns 0 when the id is not parseable.

### `authorizer.withDefaultActiveOrg`

withDefaultActiveOrg defaults a caller's active organization to their first active membership when none is explicitly set (active_organization_id is NULL). Without this a multi-org member who has never switched orgs resolves to org 0, which makes core's org-scoped repositories skip the organization_id filter and fall back to an UNFILTERED, cross-org read (and default-org write) — the data-isolation hazard on the per-org admin surfaces (verified: a no-active-org caller saw every org's prompt templates).

Single-org deployments are unaffected: the only membership is the only org, so the resolved scope is identical to the previous fail-open. The membership lookup only runs when no org is set, so it adds no cost to the common path. A failed lookup is an error: answering "no organization" would misreport a member as having none.

### `resolveActiveOrgID`

resolveActiveOrgID picks the organization a caller is acting in when users.active_organization_id is NULL — someone who has never switched.

Prefer an org already flagged active (defensive); otherwise the first the store returns, which is deterministic because ListUserOrganizations orders by name. Shared with the switcher list so the two cannot disagree: the list reported `active: false` on every row for a caller who had never switched, while GET /v1/me/identity reported one of them as their active org, so the UI showed no organization selected while every request acted inside one.

### `writeProvisioningRefusal`

writeProvisioningRefusal answers a credential whose org provisioning has not reached ACTIVE, and reports whether it wrote a response.

This exists because every other credential failure in this file collapses into 401 "invalid credential", and that answer is actively wrong here. A pending_org key is a PERFECTLY GOOD credential whose personal org does not exist yet; telling its owner the key is invalid sends them off to regenerate it, which mints a second key on the same intent and does not help. Contract PP-2 requires the two distinguishable answers instead:

- 503 + Retry-After while provisioning is in progress. Deliberately not 402 — the "buy more credits" response is reserved for confirmed insufficiency, and this is a platform-side delay.
- 403 once provisioning cannot succeed (BLOCKED / FAILED / ABANDONED).

It is called BEFORE the fatalStoreError check on every path that resolves a credential, because these errors are fatal by that predicate's reckoning and would otherwise be swallowed into the 401.

### `adminEmailAllowsScope`

adminEmailAllowsScope reports the scopes the SYSTEM_ADMIN_EMAIL allowlist may short-circuit. Written as an explicit allow-list switch rather than a negated check so a scope kind added later defaults to DENY and has to be considered, instead of silently inheriting env-var superpowers.

### `authorizer.isAdminEmail`

isAdminEmail reports whether the email is on the SYSTEM_ADMIN_EMAIL allowlist (case-insensitive, whitespace-trimmed). Shared by the identity surface (is_admin) and the authorize permission gate so the two can never disagree about allowlisted operators.

### `authorizer.isAllowlistedAdmin`

isAllowlistedAdmin is isAdminEmail for a resolved caller. The address must be verified, as it must be to accept an invitation or link an account: an identity provider that lets people type an address, or that sends no email_verified claim, vouches for nothing.

### `authorizer.populateAdminFlags`

populateAdminFlags resolves the caller's admin status against the SYSTEM_ADMIN_EMAIL env allowlist and (when the store is wired) the RBAC platform-admin permission grants. Either signal makes the caller an admin. Frontend's checkAdminStatus reads `is_admin`, so without this populated the /admin/\* route guard always redirects.

- `log.Warn().Err(lookupErr).Int64("user_id", userID).`: Fail closed (admin stays false) but warn so operators can diagnose admin lockouts during DB/infra incidents.
- `identity.HasInternalAccess = isAdmin || identity.EmailVerified && isInternalEmail(identity.Email)`: Internal-only dashboards are reachable by any internal-domain user, not just platform admins (see HasInternalAccess doc). Admins always qualify; internal-email users qualify even when they are not admins. The address must be verified here and for an invitation, as it must be for the admin list.
- `if !identity.HasInternalAccess && identity.EmailVerified && a.store != nil {`: Surface invited-user access so the web access gate (which admits a caller when profile.roles includes "invited_users") lets in external accounts approved through the auth invite flow. Internal/admin users already pass via HasInternalAccess, so only pay the invite lookup for everyone else — keeps the per-identity DB hit off the staff hot path.

### `organizationResponse.IsPersonal`

IsPersonal flags the D2 auto-provisioned personal org (mirrored from core), so the web app never has to pattern-match the slug (PP-8). Always present, never omitempty.

### `authorizer.callerUserID`

callerUserID resolves the authenticated caller and returns their numeric user id. The bool is false (and a response already written) when the caller can't be resolved.

- `return 0, false`: Uniform with the identity/authorize paths. These are management surfaces, so refusing either way is defensible — but answering 401 "identity validation failed" for a credential that is merely not ready would send the user off to regenerate a working key, and the answer to one question about a credential should not depend on which endpoint asked it.

### `authorizer.handleListOrganizations`

handleListOrganizations returns the organizations the caller belongs to, flagging the active one. GET /v1/me/organizations.

- `activeID := resolveActiveOrgID(memberships)`: Report the org the caller is actually acting in, using the same rule the identity endpoint applies, rather than the raw column.

### `authorizer.handleSetActiveOrganization`

handleSetActiveOrganization points the caller's active organization at the requested org, after confirming membership. PUT /v1/me/active-organization.

### `identityFromStore`

- `APIKeyID: identity.APIKeyID,`: Canonical key id + class: the store resolves both when the credential is an API key, and the gateway needs them to mint the api_key_id claim and to enforce class routing. Dropping them here would make /api/auth/identity report an API-key caller as indistinguishable from a session caller.
- `AgentType:     identity.AgentType,`: The agent classification rides with the credential for the same reason: this projection is all the gateway sees.
- `ServiceAccountID: identity.ServiceAccountID,`: The agent, for an agent key: the gateway mints it so core can admit the agent's emailless backing principal.
- `BillingSubjectID: identity.BillingSubjectID,`: The payer. Threaded here for the same reason APIKeyID/KeyClass had to be: this projection is the ONLY thing the gateway sees, so a field dropped here is a claim the gateway cannot mint, and PB-9 makes an absent subject a fail-closed 503 for enforced orgs.
- `ActiveOrganizationID: identity.OrganizationID,`: The store resolves OrganizationID from the user's (live) active_organization_id, so surface it as active_organization_id too — otherwise /v1/me/identity reports active_organization_id:0 even though the gateway is enforcing that org.

### `writeIdentityFailure`

writeIdentityFailure answers a credential that did not resolve: 401 with message when the credential itself was refused, 503 when auth could not check it. The two must stay apart, because the gateway counts a 401 against the caller's address and the web apps end the session on one.

### `identityRetryAfterSeconds`

identityRetryAfterSeconds is short: an identity outage is usually a database failover or a restart.

### `credentialRejected`

credentialRejected reports whether err means "this caller is not authenticated" as opposed to "the identity service is broken".

The store's credential sentinels are deliberate rejections, but fatalStoreError deliberately excludes them (it answers a different question: whether to stop before the core-compat fallback). Handlers that reused it to pick an HTTP status therefore fell through to their StatusBadGateway default on an expired or malformed token — GET /v1/me/organizations answered 502 for a token that GET /v1/me/identity correctly rejected with 401, telling the client the server had failed when the only thing wrong was its own credential. A 502 is also the wrong signal to act on: SPAs refresh-and-retry on 401 and surface an outage on 5xx.

### `agentReportsOwnWork`

An agent has no role, so its permission snapshot is empty. Factories and CI jobs run on agent keys and must be able to start a run and report a merge, which any member may do. This allows that one permission and only together with the agent's own key: core ties runs and outcomes to the key, so an agent cannot reach another reporter's. Do not extend it to other permissions; give agents a decision of their own first.

## bootstrap_seed.go

### `startExpirySweeper`

startExpirySweeper hard-deletes expired assignments / scope grants on an hourly tick. Expired rows are inert (every read filters them) — this is hygiene, replacing the sweep job that lived next to the retired core RBAC engine. The goroutine exits when the parent context is cancelled.

Expired assignments protected by the owner floor (the scope's last owner) are skipped by the store and reported here at warn level: the scope needs an explicit ownership transfer, not silent deletion of its only owner.

### `startProvisioningReaper`

startProvisioningReaper enforces the personal-org provisioning deadline (contract PP-5): every intent whose deadline has passed while still live is driven to FAILED(timeout) and the keys waiting on it are revoked.

This is the guarantee that makes the intent state machine safe to expose. A zero-org user's first key is created UNUSABLE and stays that way until core completes the handshake; if core never does — it is down, the outbox is stuck, the feature is not deployed yet — the key would otherwise answer 503 forever and the user could not tell it from a transient fault. PP-5's answer is that the platform must eventually say "no": revoke the key so the user sees a dead credential and retries.

The tick is a minute rather than the hour the RBAC sweeper uses because the deadline is minutes (15 by default), so an hourly sweep would overshoot it by up to 4x and make the observed timeout mostly a function of the tick.

- `log.Warn().Int("intents", len(closed)).`: Warn, not info: a timed-out provisioning intent means a user asked for a key and the platform failed to deliver one. It should be visible even when nobody is looking at auth.

### `seedPlatformOwners`

seedPlatformOwners grants the platform/owner RBAC assignment to every SYSTEM_ADMIN_EMAIL operator who already has a users row. Auth is the authoritative RBAC store, so the seed runs here at startup — not in core — and converges on every deploy.

Operators who have never logged in have no users row yet; they are skipped (logged at info) and still pass admin gates through the email allowlist in the authorize/identity handlers until the next restart after first login picks them up.

- `log.Warn().Err(err).Str("email", email).`: Non-fatal: the email-allowlist path still admits the operator; the next boot retries the durable grant.

## cli_credentials.go

### `createCLIKeyRequest.DefaultTeamID`

DefaultTeamID attributes this key's usage to a team. Optional, and immutable once minted (api_keys the schema). Auth verifies the caller's live membership of it before the key exists.

### `handleCreateCLIKey`

A reusable inference credential cannot authorize issuing another device's credential. This endpoint requires the authenticated account login flow.

## cli_login_handlers.go

The CLI browser-approval login flow. Create and token are public (the CLI holds no credential yet); lookup and approve require the browser user's bearer. All four ride the gateway's unauthenticated /auth/\* pass-through.

```text
POST /auth/cli/sessions          {code_challenge, client_name?}
GET  /auth/cli/sessions/lookup   ?user_code=XXXX-XXXX          (auth)
POST /auth/cli/sessions/approve  {user_code, approve}          (auth)
POST /auth/cli/sessions/token    {session_id, code_verifier}
```

### `cliSessionCreateLimiter`

cliSessionCreateLimiter bounds unauthenticated session creation per client IP. Per-replica state is acceptable: the limit exists to stop dumb floods, not to be a precise global quota. ClientIP honors X-Forwarded-For, which an attacker hitting the service can vary — so the per-IP bucket is best-effort and cliSessionGlobalLimiter is the backstop no header game can evade. 30/min also keeps a deployment whose proxy strips XFF (everyone then shares one bucket) usable for a whole team.

### `cliSessionGlobalLimiter`

cliSessionGlobalLimiter caps total creates per replica per minute. Interactive logins are rare; 120/min is far above any legitimate burst while bounding what a spoofed-XFF flood can insert into the table.

### `handleCreateCLISession`

- `clientName = string(runes[:maxCLIClientNameLength])`: Truncate on a rune boundary: a byte slice can split a multi-byte character and Postgres rejects invalid UTF-8 on insert.

### `handleClaimCLISession`

- `"api_key": apiKeyResponseFromKey(claim.Key.Key, claim.Key.Secret, nil),`: No binding deadline is surfaced here: a CLI-minted key is always freshly bound (or freshly pending), never grandfathered, so the field would be dead weight on this response.

### `rateLimiter`

rateLimiter is a coarse fixed-window per-key counter. Windows reset lazily on access; stale keys are pruned when the map grows past a soft cap so a slow scan across many IPs cannot grow it unbounded.

## email_code_handlers.go

Sign-in by a one-time code or link sent by email. Public routes reached through the gateway's plain /auth mount, like the password routes: the gateway IP-limits them and counts a 401 from here toward its brute-force gate, so a wrong code is a 401.

### `handleEmailCodeVerify`

- `setRefreshCookie(c, resp.RefreshToken, resp.RefreshExpiresAt)`: Same shape and cookie as the other self-issued sessions, so the clients refresh it through /auth/refresh-token.

### `writeEmailCodeError`

- `writePasswordServiceError(c, err)`: Raised only after the code has been proven and spent, so it tells the inbox owner nothing they could not already learn by signing in.

## google_signin.go

### `googleSignIn.exchange`

- `err = g.setFlow(c, googleFlow{Purpose: "link", Email: credential.Email,`: Replace the authorization cookie with exactly one link cookie. A deletion and replacement for the same name on one response can leave the browser without proof after it follows the callback.

## idp_sync.go

### `IdPSyncConfig`

IdPSyncConfig is the IdP lifecycle sync's slice of the auth Config.

### `IdPSyncConfig.Enabled`

Enabled (IDP_SYNC_ENABLED, default false) starts the periodic sync. It requires the Keycloak settings and service client that password sign-in uses, KEYCLOAK_ISSUER and the auth database; boot fails when it is on without them.

### `IdPSyncConfig.Interval`

Interval (IDP_SYNC_INTERVAL, default 5m, minimum 30s) between runs.

### `IdPSyncConfig.BatchSize`

BatchSize (100) is the candidate page size.

### `IdPSyncConfig.RequestsPerSecond`

RequestsPerSecond (IDP_SYNC_REQUESTS_PER_SECOND, default 20; 0 = unthrottled) caps Keycloak admin reads.

### `IdPSyncConfig.MaxSuspensionsPerRun`

MaxSuspensionsPerRun (IDP_SYNC_MAX_SUSPENSIONS_PER_RUN, default 25; 0 = no absolute cap) and MaxSuspensionPercent (IDP_SYNC_MAX_SUSPENSION_PERCENT, default 10; 0 = off) form the mass-suspension guard.

### `IdPSyncConfig.RunTimeout`

RunTimeout (IDP_SYNC_RUN_TIMEOUT, default 2h) bounds one sweep. A run reads every candidate before it writes anything, so the budget must cover candidates / IDP_SYNC_REQUESTS_PER_SECOND: 2h at the default 20/s is 144,000 accounts. A run that hits it changes nothing and says so.

### `idpSyncFirstRunDelay`

idpSyncFirstRunDelay lets a fresh replica finish booting (and a rolling deploy settle) before the first pass.

### `newIdPSyncService`

newIdPSyncService builds the sync when it is switched on. A switch that is on while a dependency is missing stops boot, as the sign-in switches do: a deployment that believes directory disables are enforced and silently does not enforce them is the failure this feature exists to remove.

### `startIdPSync`

startIdPSync runs the sync on its interval until ctx ends. Every replica ticks; the advisory lock lets one of them work.

### `handleIdPSyncRoutes`

handleIdPSyncRoutes serves the operator surface, service-token gated with the same audience as the user-admin routes:

```text
GET  /api/auth/internal/idp-sync/status   settings, recent runs, users the sync holds suspended
POST /api/auth/internal/idp-sync/run      run now; {"allow_mass_suspension": true} overrides the guard once
```

## internal_email.go

### `isInternalEmail`

isInternalEmail reports whether email belongs to one of the allowed internal domains, configured via the INTERNAL_EMAIL env var (comma-separated). There is no built-in default: with the variable unset no domain is internal. Auth's HasInternalAccess gate and core's RequireInternalEmail middleware read the same variable so they agree on who counts as "internal". It backs HasInternalAccess: the internal-only usage dashboards (/v1/usage, e.g. the usage leaderboard) are reachable by any internal-domain user, not just platform admins.

### `internalEmailDomains`

internalEmailDomains returns the configured internal domains, normalized to lower-case and trimmed. Empty when the variable is unset.

### `emailInDomains`

emailInDomains reports whether email ends with "@\<domain>" for any of the supplied domains. Comparison is case-insensitive; domains are assumed already normalized (lower-case, trimmed).

## internal_rbac_handlers.go

### `handleInternalRBACRoutes`

handleInternalRBACRoutes serves the service-token-gated RBAC surface peer services consume. Core's /v1/admin/rbac/\* handlers forward here after enforcing the caller's own authorization (gateway permission + delegation JWT), so auth stays the single RBAC writer while public URL shapes are preserved:

```text
GET    /api/auth/internal/principals/{userId}/permission-snapshot
GET    /api/auth/internal/rbac/roles?scope_kind=&organization_id=
GET    /api/auth/internal/rbac/permissions
GET    /api/auth/internal/rbac/assignments?principal_kind=&principal_id=&scope_kind=&scope_id=
POST   /api/auth/internal/rbac/assignments
DELETE /api/auth/internal/rbac/assignments/{publicId}
GET    /api/auth/internal/rbac/scope-role-grants?scope_kind=&scope_id=
POST   /api/auth/internal/rbac/scope-role-grants
DELETE /api/auth/internal/rbac/scope-role-grants/{publicId}
```

### `optionalInt64Query`

optionalInt64Query parses an optional integer query parameter. Absent means 0 ("no filter"). A present but malformed value responds 400 and returns ok=false: a typo'd filter must not silently widen the result set to the unfiltered list.

### `handleInternalAuditLog`

- `for name, target := range map[string]**int64{"actor_id": &query.ActorID, "target_id": &query.TargetID} {`: A filter that does not parse is refused, never dropped: dropping it would answer with a wider list than the caller asked for.

### `handleInternalReassignGrants`

handleInternalReassignGrants moves a user's grants onto another user — the RBAC half of an admin user merge in core.

### `internalTransferOwnershipRequest.OrganizationID`

OrganizationID is the team's organization as core knows it (team scope; ignored at org scope). Optional for an older core.

### `handlePermissionSnapshotRoute`

handlePermissionSnapshotRoute serves the full permission snapshot peer services build their authorization context from. Callers cache it keyed by (principal, rbac_version) — the version rides in every delegation JWT.

### `handleRegisterPrincipal`

handleRegisterPrincipal mints (or resolves) a principal identity for a peer service. Auth owns ALL principal ids — core's synthetic agent users register here first so the agent's id is an auth id and credentials minted for it (API keys) validate without any identity copying.

### `handleInternalListScopeGrants`

- `grantID, ok := optionalInt64Query(c, "id")`: id narrows to one grant — the numeric-id → public_id resolution path core's admin forwarding uses for detach.

### `respondInternalRBACError`

respondInternalRBACError maps RBAC domain errors onto the statuses core's forwarding handlers translate back to the caller.

## invite_handlers.go

### `handleInviteRoutes`

- `if token, ok := publicInviteTokenFromPath(path); ok && method == http.MethodGet {`: Public token lookup: /api/auth/invites/:token (GET only, no admin).
- `if id, sub, ok := adminInviteIDFromPath(path); ok {`: Admin per-invite ops: /api/auth/admin/invites/:id[/approve|/reject].

### `internalInviteAudience`

internalInviteAudience is the service-token audience required to call the internal invite-status endpoint. It matches the audience the rest of the /api/auth/internal/\* surface uses, so the existing core→auth service token is accepted without a new scope grant.

### `handleInternalInviteApproved`

handleInternalInviteApproved answers GET /api/auth/internal/invites/approved for trusted services (Core's internal/invited gate). It is service-token gated — never reachable with a user credential — and returns only a boolean, leaking no invite details.

### `handleInternalEnsureApprovedInvite`

handleInternalEnsureApprovedInvite answers POST /api/auth/internal/invites/ensure-approved for trusted services. Core calls it when an org admin pre-adds an external email to a team, so the org's own invite flow yields a login-able account without platform-admin involvement. Service-token gated and idempotent; reviewer is recorded as system (NULL).

### `handleValidateInviteToken`

- `payload["valid"] = false`: Mark replies as not-valid for consistent shape.

### `adminInviteView`

adminInviteView is the per-row admin payload. It mirrors the contract the web admin UI already consumes from Core (invite_url instead of the raw token) so the frontend only has to swap the base path when invites move to Auth.

### `toAdminInviteView`

toAdminInviteView maps a domain row to the admin payload, deriving the shareable invite URL from API_PUBLIC_URL for approved invites that carry a token. When no base URL is configured the field is omitted and the UI simply hides its "Copy Invite URL" action.

### `handleListInvites`

- `if search := strings.ToLower(strings.TrimSpace(c.Query("search"))); search != "" {`: Optional case-insensitive email search (applied in-memory; the list is capped at 500 rows by the repository, so this stays cheap).
- `limit := parseIntQuery(c, "limit", 0)`: Pagination — limit \<= 0 means "return everything from offset". Matches the {invites,total,limit,offset,has_more} envelope the admin UI expects.

### `handleEnsureApprovedInvite`

handleEnsureApprovedInvite upserts an approved invite for an email so a pre-assigned external user passes the internal/invited access gate. Admin- gated; the admin/bulk-import UI calls it per external email alongside the core team pre-add. Idempotent.

### `publicInviteTokenFromPath`

publicInviteTokenFromPath matches GET /api/auth/invites/:token (or the /auth alias) but NOT the /api/auth/invites/request or /api/auth/invites/use sub-routes.

### `adminInviteIDFromPath`

adminInviteIDFromPath matches /api/auth/admin/invites/:id[/approve|/reject]. Returns (id, "" | "approve" | "reject", true).

- `if remainder == "pending-count" {`: Skip the special "pending-count" path; that's handled by the caller's static switch.

## key_class_wall.go

### `refuseInferenceKeyManagement`

The gateway forwards /auth without looking at the key class, so auth keeps inference keys off its own administration routes. A caller it cannot identify is left to the handler, which answers 401. `managementPath` leaves out /auth/rbac/snapshot, which returns the caller's own permissions, and /auth/service-tokens/validate, which checks the token in its body.

## local_signin.go

### `newLocalSignInServices`

newLocalSignInServices wires sign-in for a deployment where Tokevo checks passwords itself (PASSWORD_DIRECTORY=local, Tokevo Lite). Email and password is the only method; there is no emailed code and no self-service sign-up, because there is no identity provider or mail delivery to back them. Mixing it with Keycloak is a boot failure: two places holding a password for one address is how accounts get confused.

- `policy := application.NewSignInPolicy(localSignInOverrides{store},`: Local password remains available for operators and first-time Google linking, independent of the console's sign-in settings. Only the authenticator requirement is read from them.


### `localSignInOverrides`

Passes on the authenticator requirement alone. The other switches have no effect where Tokevo checks the passwords itself, and must not start to have one because a row exists.

## mcp_handlers.go

### `mcpRegisterLimiter`

Dynamic client registration is unauthenticated: per-address and global limits bound how fast anyone can fill the table (cleanup empties unused registrations after a day).

### `mcpAuthorizationQuery`

mcpAuthorizationQuery reads an authorization request. organization_id is optional; one that is present must be a positive integer (-1 refuses it).

### `handleMCPAuthorizeRedirect`

- `query, err := url.ParseQuery(c.Request.URL.RawQuery)`: Parse the raw query once and refuse it if any pair fails to decode: URL.Query() silently drops such a pair, which would turn a malformed scope into an absent one and hand out the default scope.
- `query.Set("scope", application.MCPRequestedScope(query.Get("scope")))`: A client that sends no scope gets the default; the consent page shows what it would grant.

### `handleMCPRegister`

handleMCPRegister is RFC 7591 dynamic client registration for public MCP clients. It needs no credential: a registration grants nothing until a member approves a connection on the consent page.

- `if trailing := decoder.Decode(new(any)); trailing != io.EOF {`: One JSON object and nothing after it. Read on to the end so a body padded past the cap is reported as too large.

### `handleMCPClient`

handleMCPClient tells the consent page which client asks for access and whether Tokevo vouches for it.

### `handleMCPIdentity`

- `if values, present := c.Request.Header[http.CanonicalHeaderKey(insightsaccess.EmailHeader)]; present && (le...`: A person's OAuth grant names its account, so a standard MCP client sends no email header; one that is sent must name that account. Presence decides, not content: a supplied blank email is a mismatch.
- `c.JSON(http.StatusOK, gin.H{"id": strconv.FormatInt(identity.UserID, 10), "subject": identity.Subject, "ema...`: Resolve checks the persisted verification state on every HTTP message.

### `mcpPermissions`

mcpPermissions is the organization read authority a member's live roles hold on the MCP resource.

### `writeMCPError`

- `c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_client", "error_description": "This client's regist...`: RFC 6749 §5.2: an unknown client is 401 invalid_client. MCP clients drop their cached registration on it and register again.

## mcp_service_token_handlers.go

MCP service tokens over HTTP (organization-owned since that schema change; docs/reference/insights-mcp.md).

```text
GET    /auth/mcp/service-tokens?organization_id=               list (org.admin there)
POST   /auth/mcp/service-tokens                                one-time secret (org.admin there)
DELETE /auth/mcp/service-tokens/{tokenId}?organization_id=     revoke (org.admin there)
```

A token belongs to its organization, not to an agent or a person. Managing tokens needs org.admin at that organization. Issuing a scope additionally needs the permission it conveys: usage needs org.usage_limits.manage, insights needs org.admin.

### `issuableMCPScopes`

issuableMCPScopes lists the scopes the caller's permissions let them issue.

### `handleMCPServiceTokens`

handleMCPServiceTokens dispatches the organization token surface.

### `mcpTokenAdministratorUser`

mcpTokenAdministratorUser admits a signed-in person holding org.admin at the organization, and answers which of the permissions a token may convey they hold there.

### `handleMCPServiceIdentity`

handleMCPServiceIdentity answers the gateway for a service token on the MCP resource. Application-bound tokens require Act-For and live delegation. An unbound token without an email acts as its organization's MCP principal, with its scopes' fixed authority. With one — sent by the trusted caller holding the token, never by a model — it acts for that live member: the member's identity, and the member's own permissions capped by the token's.

- `c.JSON(http.StatusForbidden, gin.H{"error": mcpgrant.ErrDelegation.Error(), "code": "delegation_required"})`: Application-bound credentials never fall back to organization or legacy email authority: their only authority is live member consent.
- `if legacy, err := service.LegacyEmailActor(c.Request.Context(), issued.OrganizationID); err != nil {`: Legacy: a member named by email, only while the organization allows it.

### `handleMCPDelegatedIdentity`

handleMCPDelegatedIdentity resolves a service token acting for a member by account id. The token must be issued to an application, and the member must hold a live delegation to it in the token's organization, which still has the application enabled. The grant reads as the member with the narrowest of the token's scopes, the delegation's scopes and the member's own permissions.

## mcp_settings.go

### `handleMCPSettings`

Both reads and writes bind an explicit organization. A member may read its switch; only org.admin at that same organization may change it.

## org_binding_handlers.go

Internal (core → auth) endpoints for the org-binding contract:

```text
POST /api/auth/internal/organizations/{id}/revoke-keys
     Terminally revoke every live API key bound to the org. Core's
     org-deletion flow MUST call this BEFORE deleting the org row.
```

```text
GET  /api/auth/internal/org-provisioning-intents?state=REQUESTED&limit=N
     The intents core needs to act on.
```

```text
POST /api/auth/internal/org-provisioning-intents/{id}/transition
     Advance one intent as each provisioning fact becomes durable.
```

See ee/docs/billing-subject-contract.md §2 and the "core-side handshake" section for the full protocol, including the ordering requirement that makes the fail-closed FK safe.

### `orgBindingAudience`

orgBindingAudience is the same service-token audience the sibling org-sync routes use: these are core→auth calls on the same trust boundary.

### `handleOrgKeyRevocationRoutes`

handleOrgKeyRevocationRoutes serves the org-deletion hook. It is a separate dispatcher from handleOrgSyncRoutes rather than another branch inside it because that function's DELETE branch parses `/{id}/members/{userId}` and declines anything else — folding a third shape into it would make its two path parsers interleave.

It MUST be registered BEFORE handleOrgSyncRoutes: both match the `/internal/organizations` prefix, and handleOrgSyncRoutes' POST branch would otherwise claim `/{id}/revoke-keys` and answer it as an org upsert with a malformed body.

- `c.JSON(http.StatusOK, gin.H{`: `remaining_live` is what makes this endpoint usable as a gate rather than fire-and-forget: a caller retries until it reads 0. A key minted between the UPDATE and the COUNT shows up here, so reporting the count turns a confusing failure into a retry the caller understands.

  Read it precisely: it counts LIVE (non-revoked) credentials, which is what "this org can no longer spend" means. It is NOT a hard-delete readiness check. Revocation deliberately does not clear organization_id — the binding is immutable (PB-2) and must survive for attribution — so a revoked key still REFERENCES the org row and `ON DELETE RESTRICT` still refuses a physical `DELETE FROM organizations`. That is by design: auth's org mirror is tombstoned in place (`deleted_at`), never hard-deleted, per BS-7. An operator who genuinely must remove the row has to clear the referencing keys by hand and accepts losing the ability to attribute their historical spend. See ee/docs/billing-subject-contract.md §2.3.

### `splitOrgAction`

splitOrgAction parses "/{id}/{action}" into its parts. The bool is the SHAPE verdict, kept separate from the values so this dispatcher can decline a path that belongs to a sibling (e.g. "/{id}/members") instead of reporting a bad id on a route it does not own.

### `trimInternalPrefix`

trimInternalPrefix strips whichever of the two mount prefixes the request used. Both are live (the gateway forwards /api/auth/... while in-cluster callers may use /auth/...), and every internal dispatcher has to handle both — so it is one helper rather than a repeated switch.

### `provisioningIntentResponse.FailureReason`

FailureReason is one of the closed set in contract PP-5. Present exactly when the state is FAILED / BLOCKED / ABANDONED.

### `provisioningIntentResponse.OrganizationID`

OrganizationID / BillingSubjectID are set from PROVISIONED_CORE onward.

### `provisioningIntentResponse.StateVersion`

StateVersion is the value a caller echoes back as expected_version to make its transition conditional. Advancing on every transition is what turns a redelivered command into a detected duplicate rather than a second application.

### `provisioningIntentResponse.UsableForInference`

UsableForInference mirrors contract PP-2 so a caller never has to re-derive the admission rule from the state name.

### `transitionIntentRequest.ExpectedVersion`

ExpectedVersion makes the write conditional. Optional, but core SHOULD send the version it read: without it two concurrent drivers can both apply a transition and the second one's effect silently wins.

### `ensureIntentRequest`

ensureIntentRequest is the body of POST "" — core's web-bootstrap entry point (D1) asking for the user's personal-org intent.

### `handleProvisioningIntentRoutes`

handleProvisioningIntentRoutes serves the four intent endpoints core drives.

Recognized shapes, and anything else DECLINES so the dispatcher falls through to its 404 rather than reporting a bad id on a route that does not exist (the same discipline splitAPIKeyAction documents):

```text
GET  ""                    -> list by state
POST ""                    -> ensure the intent for one zero-org user (D1)
GET  "<id>"                -> read one
POST "<id>/transition"     -> advance one
```

- `isGet := rest != "" && !strings.Contains(rest, "/") && c.Request.Method == http.MethodGet`: The no-slash requirement is what keeps a deeper unknown path (".../a/b/c") from being read as a single-intent GET whose id happens to contain slashes. Without it that path answered 404 intent_not_found — a plausible-looking lie about an id nobody sent.

### `handleTransitionProvisioningIntent`

- `reason := billingcontract.ProvisioningFailureReason(strings.ToLower(strings.TrimSpace(req.Reason)))`: The reason is lower-cased, unlike the state: the contract spells states in SCREAMING_CASE and reasons in snake_case, and normalizing each to its own convention means a caller's casing can never be the difference between an accepted and a rejected transition.

### `writeProvisioningError`

writeProvisioningError maps the provisioning errors onto status codes with stable machine-readable codes, because core's driver has to branch on them: a 409 means "re-read and decide again", a 422 means "this command is permanently wrong, stop retrying", and a 500 means "retry later".

- `c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "provisioning_readback_incomplete"})`: Retryable: the outbox has most likely not finished writing the mirror, the membership and the owner grant. 409 so core re-reads and tries again rather than treating it as a permanent rejection.
- `log.Error().Err(err).Str("path", c.Request.URL.Path).`: Not retryable and not self-healing: a key reached this intent's key set carrying the wrong payer. Log loudly — this is a data-integrity alert, not a client error.
- `c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "code": "intent_reason_conflict"})`: A redelivery naming a different failure reason is a different fact, not a duplicate. 409 so the caller re-reads and decides.
- `log.Error().Err(err).Str("path", c.Request.URL.Path).`: PP-3 calls this a hard stop and a P1: two views disagree about which org this key will bill, which is the corruption BS-3 exists to prevent. Log at error level so it pages rather than being read out of a 4xx counter.
- `c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "transition_not_permitted"})`: 422, not 400: the request is syntactically fine and the caller is authorized — it is the transition that the state machine forbids. Core's dispatcher treats 4xx-other-than-401/403 as a PERMANENT failure and stops retrying, which is the right response to a command that can never become legal.

## org_invite_handlers.go

Organization invitations, exposed to trusted services only.

Every route here is service-token gated and never reachable with a user credential. The user-facing surface lives in Core, under /v1/admin/active-org/invites (org.admin at org scope, so the Platform -> Organization wall applies unchanged) and /v1/invites/:token/accept.

The split is not arbitrary: acceptance has to write Core's roster AND Auth's membership + RBAC rows, and the only proven path that does all three is Core's upsertMemberForOrg with its outbox mirror. Auth owns the invitation record; Core owns the act of joining. Auth therefore exposes the record over this internal API rather than trying to grant membership itself.

### `orgInviteView`

orgInviteView is the wire shape for an invitation. The token is included only where the caller is entitled to it — see handleInternalCreateOrgInvite.

### `handleOrgInviteRoutes`

handleOrgInviteRoutes dispatches the internal organization-invite surface. Returns false when the path is not ours so the caller keeps matching.

### `internalOrgInvitePath`

internalOrgInvitePath matches both mount points the auth service answers on and returns the remainder after /org-invites.

### `handleInternalCreateOrgInvite`

handleInternalCreateOrgInvite issues an invitation. The response carries the token: the caller is Core acting for an authenticated org admin, and the admin may have to share the link themselves, because invitation mail is optional. Listings deliberately omit it (see handleInternalListOrgInvites).

### `handleInternalListOrgInvites`

handleInternalListOrgInvites lists one organization's invitations WITHOUT their tokens. A roster page is read by more people than may redeem an invitation, and a token in a list response is a credential sitting in every admin's browser cache.

### `handleInternalRevokeOrgInvite`

handleInternalRevokeOrgInvite withdraws an invitation. organization_id is required and enforced in the UPDATE, so an id belonging to another organization cannot be revoked by guessing it.

### `handleInternalLookupOrgInvite`

handleInternalLookupOrgInvite previews an invitation without consuming it, so an acceptance page can show who is inviting whom before the recipient commits. No token is echoed back — the caller already holds it.

### `handleInternalAcceptOrgInvite`

handleInternalAcceptOrgInvite consumes an invitation on behalf of the authenticated acceptor Core resolved. Auth verifies the recipient matches and burns the token; Core then writes the membership.

### `orgInviteErrorResponse`

orgInviteErrorResponse maps the domain's sentinels to status codes. Each carries a stable `code` so Core can translate without string-matching.

## org_lifecycle_handlers.go

The internal core→auth receiver for explicit org lifecycle facts (billing subject contract BS-16/BS-18, open question Q5):

```text
POST /api/auth/internal/organizations/lifecycle/{kind}
```

where {kind} is one of org.archived, org.unarchived, org.deleted, org.merged. One endpoint with the kind in the path, rather than four endpoints or a `kind` field in the body: the dispatcher then has one shape to recognise, and the receiver never has to trust a discriminator inside a body it also has to validate.

Why these exist at all when org.upsert already carries archived_at: an upsert is a state SNAPSHOT. A consumer that stores money cannot derive a transition from a snapshot, cannot derive a deletion from a MISSING snapshot, and must not derive one from scope.purge (an RBAC-cleanup instruction with no ordering guarantee relative to the org row) — BS-18.

### `orgLifecycleAudience`

orgLifecycleAudience is the same service-token audience the sibling org-sync routes use: this is a core→auth call on the same trust boundary.

### `orgLifecyclePathSuffix`

orgLifecyclePathSuffix is the mount, relative to the /api/auth or /auth prefix.

### `kindOrgArchived`

Lifecycle kinds, as they appear in the path. They are the wire contract with core's authsync.EventKind constants — change them only together.

### `orgLifecycleKinds`

orgLifecycleKinds is the total set this receiver handles. It is the single enumeration: applyOrgLifecycleFact's switch is proved total against it by TestOrgLifecycleSwitchIsTotal, so a kind added to core without a receiver here fails a test instead of being answered 400 in production and dropped.

### `errUnknownLifecycleKind`

Validation refusals. Each is a PERMANENT rejection: the fact as sent can never become acceptable, so core's dispatcher records it in auth_sync_outbox.last_error and stops retrying instead of wedging the queue.

### `canonicalSubject`

canonicalSubject is BS-1's literal form: `org_` plus exactly 16 lowercase hex characters. Anchored at both ends so a longer string cannot pass on a prefix match.

### `orgLifecycleStore`

orgLifecycleStore is the narrow store surface this receiver needs. Declared as an interface (unlike the sibling sync handlers, which take \*Store directly) so the lifecycle semantics — terminal-state refusal, tombstoning, key revocation — are unit-testable without a Postgres.

### `storeOrgLifecycleAdapter`

storeOrgLifecycleAdapter binds \*authpostgres.Store to orgLifecycleStore. It exists only to pass c.Request.Context() through: the store methods take a context.Context, and threading the gin context itself into the interface keeps the fake in tests from having to fabricate one.

### `handleOrgLifecycleRoutes`

handleOrgLifecycleRoutes serves the lifecycle receiver.

It MUST be registered BEFORE handleOrgSyncRoutes. Both match the `/internal/organizations` prefix; org-sync's POST branch claims `rest == ""` and `rest` ending in `/members` and declines everything else today, so the ordering is currently belt-and-braces — but a future branch there would otherwise claim `/lifecycle/...` and answer it as a malformed org upsert.

- `c.Header("Allow", http.MethodPost)`: 405, not a fall-through. Declining a path this dispatcher OWNS lets a later hand-written dispatcher — or the core-compat reverse proxy — claim the lifecycle URL and answer it as something else. Claiming it with an explicit refusal keeps the mount unambiguous.

### `orgLifecycleKindFromPath`

orgLifecycleKindFromPath extracts the kind from a lifecycle path, reporting false for anything that is not one. An UNKNOWN kind under the lifecycle mount still reports true (with the raw segment) so the handler can answer a deliberate 400 rather than let the request fall through to the core-compat proxy, which would forward a financial fact to a service that has no idea what it is.

### `orgLifecycleRequest`

orgLifecycleRequest is the wire shape core's authsync payloads produce. The field names are the contract with core/internal/domain/people/authsync — change them only together.

### `orgLifecycleRequest.FromOrgID`

org.merged sends the two sides under their own names. `from` is the absorbed org, `into` is the survivor.

### `serveOrgLifecycleFact`

- `recordOrgLifecycleRejection(c, store, fact, err)`: 400 makes core's dispatcher record a PERMANENT rejection in auth_sync_outbox.last_error. That is the right answer for a malformed fact — retrying reproduces it — and the row stays in the outbox forever as the durable record that it arrived.

  The rejection is ALSO recorded on the auth side, best-effort and only when there is enough of a fact to key on. Without this, a malformed financial fact left no trace whatsoever in the store that received it: the only record was in core's outbox, which an auth-side investigation does not read.
- `c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})`: Defensive: orgLifecycleFactFrom already refused it. A 500 here would make core retry a fact that can never be applied.
- `if err := store.RecordOrgLifecycleFact(c, fact, outcome); err != nil {`: Recorded for EVERY fact that got this far, applied or not — including the ones auth cannot materialize (a merge alias) and the ones it refuses (a reversible transition on a tombstoned row, a subject that disagrees with the mirror).

  A FAILURE TO RECORD FAILS THE REQUEST. Answering 200 with the record missing is exactly the silently-dropped event BS-11 forbids: core would mark the outbox row dispatched and never send it again. 503 instead, so core retries — the materializing writes above are idempotent, so the retry re-asserts the same state and then records it.

### `recordOrgLifecycleRejection`

recordOrgLifecycleRejection records a refused fact, best-effort.

Best-effort HERE and not for accepted facts, because the two failures differ: an accepted fact that cannot be recorded must be retried (the state changed and the record is the only trace), whereas a REJECTED fact changed nothing and core already holds the durable record in auth_sync_outbox.last_error. Escalating this to a 5xx would also convert a permanent rejection into an infinite retry, which is the opposite of what a malformed fact needs.

Skipped entirely when there is no org id to key the row on — a row with target_id 0 would be unattributable noise.

### `orgLifecycleFactFrom`

orgLifecycleFactFrom validates the request and normalizes it into the store fact. It is where the two payload shapes (single-subject vs merge) converge.

- `return authpostgres.OrgLifecycleFact{Kind: kind}, errUnknownLifecycleKind`: Rejected here, before any write, so an unknown kind can never reach applyOrgLifecycleFact's switch. That switch keeps its own default anyway — the two guards fail in opposite directions, and only the pair makes "no kind is silently applied as something else" true.
- `fact.OrgID = req.FromOrgID`: For a merge the subject under transition is the ABSORBED side, so it becomes the fact's primary org and the survivor travels alongside.
- `return fact, errSelfMerge`: Two org ids claiming one subject. Either the payload is corrupt or the merge is a self-merge in disguise; both must be refused before anything is tombstoned.
- `return fact, errMissingBillingSubject`: A lifecycle fact with no billing subject is unattributable: BS-1 makes public_id the only org identifier a financial row may carry, so a fact that omits it cannot be replayed to billing later.
- `return fact, errMalformedSubject`: A non-empty check is not enough. Without the shape check, any string — whitespace, a numeric id, another tenant's identifier — is accepted as the subject a tombstone and a key revocation are attributed to. The store then also cross-checks it against the mirror row's public_id (RefusalSubjectMismatch), so a well-shaped but WRONG subject cannot silently terminalize the wrong org either.
- `return fact, errMissingVersion`: The order-carrier of BS-11a. A fact with no version cannot be ordered against any other, so accepting it would put an unorderable row in the ledger that records what auth saw.

### `applyOrgLifecycleFact`

applyOrgLifecycleFact is the single canonical translation point from a kind to auth's materializing writes. The switch is TOTAL over orgLifecycleKinds() — proved by TestOrgLifecycleSwitchIsTotal — and its default is an explicit refusal rather than a silent success.

- `return store.TerminalizeOrganizationMirror(c, fact.OrgID, fact.BillingSubjectID, fact.OccurredAt)`: Both are terminal for the subject and have the same auth-side materialization: tombstone the mirror row in place and revoke the credentials bound to it, in ONE transaction (see TerminalizeOrganizationMirror for why the two cannot be separate statements). They differ only in what auth CANNOT do — a merge's alias (BS-12) has no table here, so it lives in the audit row RecordOrgLifecycleFact writes.

  Memberships and rbac_assignments are deliberately untouched. Assignment cleanup at a dead scope is scope.purge's job (R8 — "do not duplicate cleanup in application code"), and the membership row is what keeps a revoked key's history attributable. The org-switcher query already filters on organizations.deleted_at, so a tombstoned org disappears from it without deleting anything.

### `logOrgLifecycleOutcome`

- `event = log.Error()`: The numeric org id and the canonical subject in one event name DIFFERENT organizations. That is the corruption BS-3 exists to prevent, so it pages rather than being read out of a warn counter.
- `event = log.Warn()`: A refusal is an operator-visible fact, not a debug line: something tried to reverse a terminal state.
- `event = log.Warn()`: BS-11b's delete-before-create ordering. Expected under at-least-once delivery, worth seeing.

### `parseOrgLifecycleTime`

parseOrgLifecycleTime parses occurred_at.

An ABSENT timestamp falls back to receipt time: the fact is still a fact, and refusing it over a missing clock would drop a transition that has already happened. A PRESENT-BUT-UNPARSEABLE one is REFUSED, because substituting now() for it silently rewrites the fact — the timestamp is stamped into the tombstone (deleted_at/archived_at) and into the audit row, so inventing one puts a wrong date on a permanent financial record. A malformed value is also a producer bug worth surfacing rather than papering over.

## org_sync_handlers.go

### `handleOrgSyncRoutes`

handleOrgSyncRoutes serves the internal core→auth organization sync endpoints, authenticated by the core service token:

```text
POST   /api/auth/internal/organizations                        upsert an org row
POST   /api/auth/internal/organizations/{id}/members           upsert a membership + RBAC
DELETE /api/auth/internal/organizations/{id}/members/{userId}  remove membership + RBAC
```

Core calls these from its organization business flows (via the auth-sync outbox) so org tenancy and the RBAC grants it implies are written exactly once, here, in the authoritative store.

- `if _, ok := requireServiceToken(c, serviceTokenSvc, "tokevo-auth"); !ok {`: Internal service-to-service credential: the core service token, whose audience is the auth service ("tokevo-auth"). No extra scope is required beyond presenting a valid auth-audience service token.

### `splitMemberRemovalPath`

splitMemberRemovalPath parses "/{id}/members/{userId}" into its two ids.

### `syncOrganizationRequest.IsPersonal`

IsPersonal is a POINTER so "absent" is distinguishable from "false": a core older than the schema sends no field at all, and for that payload the mirror falls back to the slug shape core's PersonalOrgSlug mints. A core that sends the field is believed as-is.

### `personalOrgSlugShape`

personalOrgSlugShape is the exact slug core's PersonalOrgSlug produces (`personal-` + the intent UUID's 32 hex digits). NOT a bare prefix match: a customer who named their org "Personal" has the slug `personal-<8 hex>`.

### `isPersonalOrg`

isPersonalOrg resolves the mirror's is_personal from the payload, falling back to the slug shape when the field is absent (older core).

### `syncMembershipRequest.Disabled`

Disabled is the per-organization disable state. Set, the request is a STATE fact: the role is ignored. Absent, it is a role fact and the state is left as it is.

### `syncMembershipRequest.TeamIDs`

TeamIDs are core's ids of every team of the organization, sent with a state fact so auth can give their team grants the organization id the disabled-membership checks read.

### `handleSyncMembership`

- `if req.UserID <= 0 || (req.Disabled == nil && strings.TrimSpace(req.Role) == "") {`: A state fact (disabled set, disable / re-enable) carries no role and auth never takes one from it; a role fact needs its role.

## password_handlers.go

The invitation routes use the limit of the other links (`passwordLinkIPLimiter`), not that of sign-up: a whole office can share one address.

Tokevo's own email-and-password sign-in. Every route is public — the caller holds no credential yet — and reaches this service through the gateway's plain /auth mount, which IP-limits it and counts a 401 from here toward its brute-force gate. The limiters below add per-account bounds that an IP limit cannot express.

Error bodies carry a stable `code` the clients branch on, and never echo a password or say whether an address has an account.

### `handlePasswordEmailRequest`

handlePasswordEmailRequest serves the two "email me a link" routes. Both answer 202 whether or not the address has an account.

### `handlePasswordReset`

- `if result.Tokens == nil {`: sessions_ended is the truth about the other sessions: false means the password changed but at least one kind could not be ended, and the page must say so rather than claim they were.

### `writeTokenSet`

writeTokenSet answers with the same shape as the OIDC token response the redirect flow produces, so both clients store and refresh it unchanged.

### `writePasswordServiceError`

writePasswordServiceError maps the flow's typed refusals to HTTP. A wrong password and an outage are deliberately different answers: the first is the caller's to fix, the second is ours.

## principal_scopes_handlers.go

### `handlePrincipalScopesRoutes`

handlePrincipalScopesRoutes serves the bulk authorization read peer services use for row filtering, authenticated by a service token:

```text
GET /api/auth/internal/principals/{userId}/scopes?kind=team&permission=team.board.read
```

Response: {scope_ids, admin_org_ids, platform_admin, rbac_version}. Callers cache the result keyed by (principal, rbac_version) — the version rides in every delegation JWT, so invalidation is exact.

## provider_apikey_handlers.go

### `handleProviderAPIKeyRoutes`

- `var providerID string`: Match /api/auth/internal/providers/{provider_id}/api-key
- `var ok bool`: Require service token auth (core service token). Audience is "tokevo-auth" — matches the single service token core is actually configured with (cfg.AuthServiceToken), the same one used for the RBAC permission-snapshot calls. PUT/DELETE require provider:write; GET requires provider:read.
- `switch method {`: Org-scoping: the core service token is trusted to act on behalf of any org — it is an internal service-to-service credential issued by the auth service itself. The calling service (core) is responsible for enforcing that the caller's context (e.g. the end-user's session) is authorized for the org_id they pass here before making the request.

### `handleDeleteProviderAPIKey`

- `orgID, err := orgIDFromRequest(c)`: Returns 204 No Content even if the key did not exist (idempotent delete). The caller (core service) uses upsert semantics so the distinction doesn't matter.

### `orgIDFromRequest`

orgIDFromRequest extracts org_id from ?org_id= query param.

## rbac_handlers.go

### `handleCreateRole`

- `status, payload := rbacErrorResponse(err, "failed to create role")`: Through rbacErrorResponse, as handleUpdateRole and handleDeleteRole already do. A blanket 500 reported a deliberate policy refusal as a server fault, and made the ErrRoleModelFrozen case below unreachable on this surface.

### `requirePlatformAdmin`

requirePlatformAdmin gates a handler on the caller having a platform-admin assignment in tokevo_auth.rbac_assignments. Returns the caller, or false when the request was rejected; the handler must return immediately.

### `requirePlatformScope`

requirePlatformScope refuses an assignment outside platform scope. Platform standing carries no authority inside an organization or a team: those grants are made by that organization's own admins, through core. Without this a platform admin could give themselves org.admin in any organization.

### `rbacErrorResponse`

- `case errors.Is(err, rbac.ErrLastPlatformAdminFloor), errors.Is(err, rbac.ErrScopeOwnerFloor):`: Both floors, and both carry the code the internal mapper already sends.

  ErrScopeOwnerFloor was missing here, so a revoke refused by the org/team owner floor came back 500 on the PUBLIC route while the identical refusal came back 409 internally. A 500 reads as "auth broke, retry", which is the opposite of the truth: the request was understood, and correctly refused, and retrying will refuse again.

### `rbacRoleIDFromPath`

rbacRoleIDFromPath returns (roleID, true) when path matches /api{,/auth,/auth}/rbac/roles/{id} with no further segments. Both the /api/auth and /auth aliases are accepted.

### `rbacAssignmentPublicIDFromPath`

rbacAssignmentPublicIDFromPath returns (publicID, true) when path matches /api{,/auth,/auth}/rbac/assignments/{publicID}.

## scope_sync_handlers.go

### `handleScopeSyncRoutes`

handleScopeSyncRoutes serves the internal core→auth scope-lifecycle sync endpoint, authenticated by the core service token:

```text
POST /api/auth/internal/scopes/purge   drop all grants of a deleted scope
```

The sibling /api/auth/internal/teams/\* routes (member upsert/removal, owner seed) are served by team_sync_handlers.go. Organization membership sync lives in org_sync_handlers.go and is unaffected.

Together with the organization sync routes these are the single write channel for membership-driven RBAC. The scoped owner-floor (R8) lives in the store methods; a violation surfaces as HTTP 409 so core can bubble the same conflict its in-process engine used to raise.

### `respondMembershipSyncError`

respondMembershipSyncError maps membership-sync domain errors to HTTP. The owner floor is a 409 with a stable code so core's outbox dispatcher can distinguish "business conflict, drop the event" from transient failures it should retry.

- `c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error(), "code": "unknown_principal"})`: Pre-consolidation user id with no auth identity: a permanent, recorded skip for the dispatcher — first login mints a fresh id and re-emits enrollment under it.

## second_factor_handlers.go

### `handleSecondFactorRoutes`

Two groups under `/auth/password/`, which the gateway already marks as never cached: `login/second-factor` for someone who is signing in and holds only a challenge, and `second-factor` for a signed-in person. Both take the password limits before any work is done.

### `handleSecondFactorAccount`

A session is needed. A session made from an API key is refused: whoever holds a key must not change how its owner signs in.

## server.go

### `Config.RefreshCookieSecure`

nil means Secure=true, including programmatically built configurations.

### `Config.APIKeyLastUsedInterval`

APIKeyLastUsedInterval (5m) is how often an accepted key's last_used_at is written: at most once per key per interval, so the column means "used within the interval". 0 writes on every validation (the earlier behaviour).

### `Config.APIKeyBindingDeadline`

APIKeyBindingDeadline is the optional API_KEY_BINDING_DEADLINE (RFC3339): the instant after which grandfathered UNBOUND API keys are expected to have been bound to an organization (contract PB-1a/PB-4).

nil (the default, and the value for an absent or unparseable env var) means no deadline is advertised and nothing is enforced on one. That is deliberate: the cutoff is an operational decision per deployment, and a date compiled into the binary could not be moved without a release. The deadline does NOT refuse unbound keys — the admission gate is the billing path's (plan C1). Here it is surfaced on unbound keys so clients can warn, and referenced when an unbound key's properties are edited.

### `Config.OrgProvisioningDeadline`

OrgProvisioningDeadline bounds one personal-org provisioning intent (contract PP-5, default 15 minutes). Past it the reaper fails the intent and revokes the keys waiting on it.

### `Config.OrgProvisioningEnabled`

OrgProvisioningEnabled gates the personal-org path for zero-org users (ORG_PROVISIONING_ENABLED). Default FALSE.

Auth can create a provisioning intent, but only core's provisioning driver job can advance one. With this on and that job not running, a zero-org user's first key is minted, answers 503 on every request, and is revoked by the reaper when the deadline passes. Off, the mint is refused up front with a 503 that says so. Set it the same way on auth and core.

### `Config.KeycloakEnabled`

OIDC configuration. KeycloakEnabled gates RS256 validation; when false the Auth service ignores the JWKS / issuer / client settings.

### `Config.PasswordLoginEnabled`

Tokevo's own email-and-password sign-in (Keycloak stays the credential store). PasswordLoginEnabled turns on the sign-in form's backend; SelfSignupEnabled allows self-service registration, which also needs the account emails (SMTP) to work.

KeycloakBaseURL / KeycloakRealm address the realm from THIS service (often an in-cluster URL). The password grant uses KeycloakClientID — the browser's public client — so its refresh token works with core's existing token proxy. Account administration uses the confidential service client, whose service account needs realm-management's manage-users and view-users roles.

### `Config.PasswordDirectory`

PasswordDirectory is who checks a password: "keycloak" (the default, the realm holds the hash) or "local", where Tokevo stores an argon2id hash itself and issues its own sessions (Tokevo Lite). "local" has no self-service sign-up, verification or reset email; an operator sets passwords with the auth local-user command.

### `Config.EmailCodeLoginEnabled`

EmailCodeLoginEnabled turns on sign-in by a one-time code or link sent by email. It shares the Keycloak settings above (to resolve the address to an account), the invitation SMTP settings, and issues Tokevo's own session, so it also needs JWT_SIGNING_SECRET.

### `Config.IdPSync`

IdPSync is the directory lifecycle sync; see idp_sync.go.

### `Config.Applications`

Applications are the connected applications (domain/appaccess): TOKEVO_AUTH_APPLICATIONS, comma-separated id=client_id[=name].

### `Config.AppEligibilityTTL`

AppEligibilityTTL bounds an eligibility allow.

### `Config.IdentityEventRetention`

IdentityEventRetention is how long the change feed keeps events.

### `Config.RebindFromIssuers`

RebindFromIssuers are the issuers an account may be re-keyed away from by verified email (authpostgres.DefaultRebindIssuers).

### `LoadConfig`

- `secure, err := strconv.ParseBool(serviceruntime.Env("TOKEVO_AUTH_REFRESH_COOKIE_SECURE", "true"))`: configenv rejects malformed booleans before this loader. Direct callers also fail secure rather than treating an invalid value as local opt-out.

### `Run`

- `if strings.TrimSpace(cfg.DBDSN) == "" {`: Migrations always run on boot — deliberately not configurable. The runner is idempotent (tracked in schema_migrations), and the old TOKEVO_AUTH_AUTO_MIGRATE opt-in let prod run binaries newer than the schema they query. Only a DB-less deployment (core-compat proxy mode) skips, since it has nothing to migrate.

### `NewRouter`

NewRouter builds the auth service router. ctx bounds the lifecycle of the background goroutines it starts (expiry sweeper).

- `orgProvisioningSvc.SetProvisioningEnabled(cfg.OrgProvisioningEnabled)`: The web-bootstrap entry point (D1) shares the API-key path's deploy gate: an intent nobody drives is a "pending" the web app shows forever.

### `authProxyDeps`

authProxyDeps carries the collaborators the auth proxy dispatch needs.

### `newAuthProxy`

newAuthProxy builds the single gin handler mounted at the auth prefixes. It dispatches to the first matching route group and otherwise falls through to the core-compat reverse proxy (or 404). Extracted from NewRouter, and the per-group matching kept in small handle\*Routes helpers, so each function stays within the cognitive-complexity budget.

- `if strings.TrimPrefix(c.Request.URL.Path, "/api") == "/auth/logout" && c.Request.Method != http.MethodPost {`: Unsupported logout methods must never reach CoreCompat or auth checks.
- `if refuseServicePrincipal(c, deps.store) {`: Agent keys reach only the credential checks the gateway makes on their behalf; every account route answers 403.
- `if handleUserDirectoryRoutes(c, deps.store, deps.serviceTokenSvc) {`: Shares the /internal/users/ prefix with the two dispatchers on either side of it: the suspend verbs above (POST {id}/activate | deactivate) and the system-key mint in handleAPIKeyRoutes (POST {id}/system-key). All three decline paths they do not own, so order between them is not load-bearing — but keeping the read surface adjacent to the write surface it reports on is.
- `if handleOrgInviteRoutes(c, deps.inviteSvc, deps.serviceTokenSvc) {`: Organization invitations. Matched before nothing in particular, but kept adjacent to the platform invite surface it shares a table with.
- `if handleOrgLifecycleRoutes(c, deps.store, deps.serviceTokenSvc) {`: BEFORE handleOrgSyncRoutes: both match the /internal/organizations prefix, and org-sync's POST branch would otherwise be free to claim /lifecycle/... and answer a financial fact as a malformed org upsert.
- `if handleOrgKeyRevocationRoutes(c, deps.store, deps.serviceTokenSvc) {`: Same prefix, same reason: this dispatcher's POST branch would otherwise claim /{id}/revoke-keys and read it as an org upsert body.

### `handleSelfIdentityRoutes`

handleSelfIdentityRoutes dispatches the caller-self auth endpoints (authorize, identity, org list/switch, the deprecated /me redirect, and api-key validation). It returns true when it has fully handled the request. For the identity and validate-api-key endpoints, when the handler declines and a core-compat proxy is configured, it returns false so the caller falls through to the proxy — preserving the original dispatch semantics.

### `timeEnv`

timeEnv parses an RFC3339 instant, returning nil when the variable is absent, blank, or unparseable.

An unparseable value degrades to nil rather than failing boot, and warns. The alternative was considered and rejected: this deadline is advisory (it surfaces a date and colours a refusal message; it gates nothing), so refusing to start the auth service over a typo'd date would trade a cosmetic problem for an outage.

### `newKeycloakDirectory`

newKeycloakDirectory builds the Keycloak account client shared by the sign-in methods and the IdP lifecycle sync. A nil directory comes with the human-readable reason it could not be built.

### `newSignInServices`

newSignInServices wires Tokevo's own sign-in methods: the email and password form, and the emailed one-time code.

A method is BUILT whenever the deployment can serve it (Keycloak, SMTP and the signing secrets are configured) and is ON according to a live policy: the env switch is only the default, and a platform admin may override it from the console. A method the deployment cannot serve is never built and can never be switched on.

An env switch that is on while its dependencies are missing is still a boot failure: that is a deployment mistake, and answering every sign-in attempt with an outage would hide it.

- `signupCapable := sender != nil && (passwordCapable || emailCodeCapable)`: Sign-up needs a way to email the person back, through either method.

### `newPasswordAuthService`

- `var mailer application.AccountMailer`: Assign through the interface only when non-nil: a nil \*Sender stored in an interface is not a nil interface.
- `if store != nil {`: A nil store must not become a non-nil interface holding a nil pointer.

### `newAppAccessService`

newAppAccessService wires connected applications. The eligibility validator checks the realm's signature, issuer and expiry only; the service applies the strict per-application audience itself. A bad application registry is a boot failure: it is deployment configuration.

### `newSSOService`

newSSOService wires organization single sign-on (domain/sso). The policy check runs on every session credential whenever the database is available; creating connections additionally needs the Keycloak service client, which must hold realm-management's manage-identity-providers and manage-clients.

- `fetcher := ssofetch.NewGuard(serviceruntime.Env("SSO_ALLOWED_PRIVATE_HOSTS", ""))`: The metadata URL is tenant-supplied: auth fetches it only to public addresses, except hosts the operator lists (a private IdP, the local stack's Keycloak).

## service_account_handlers.go

Agents on service accounts over HTTP.

```text
GET    /auth/service-accounts                       list (view)
POST   /auth/service-accounts                       create + first key (manage the requested owner)
GET    /auth/service-accounts/{id}                  one agent (view)
PATCH  /auth/service-accounts/{id}                  edit, CAS on expected_revision (manage)
DELETE /auth/service-accounts/{id}                  revoke keys, soft delete (manage)
POST   /auth/service-accounts/{id}/disable|enable   (manage)
GET    /auth/service-accounts/{id}/keys             (manage)
POST   /auth/service-accounts/{id}/keys             one-time secret (manage)
DELETE /auth/service-accounts/{id}/keys/{keyId}     revoke (manage)
GET    /auth/service-accounts/{id}/activity         audit trail (manage)
```

View is org.members.view (every member) or any agent authority. Manage follows the agent's owner (serviceaccount.Authority): an organization agent needs org.agents.manage (org owner/admin); a team's agent needs that or team.admin at that exact team (the team's owner/admin). The service enforces it per agent; responses carry can_manage so the UI follows it.

Everything acts in the caller's ACTIVE organization, the org the gateway and web client agree on, and is checked here against auth's own RBAC store. Platform standing never satisfies an org check (the wall). An agent id from another organization reads as 404. Nothing returns a secret except the create responses, once, and nothing returns a key hash.

### `serviceAccountResponse.CanManage`

CanManage reports whether the caller may change this agent, its keys and its lifecycle (the agent's owner decides who may; see Authority).

### `serviceAccountResponse.PrincipalUserID`

PrincipalUserID is the backing principal's numeric id, the value token_usage.user_id carries for this agent's requests. The Agents page filters usage with it, including the clients seen on its keys.

### `serviceAccountResponse.CaptureMode`

CaptureMode is the agent's data-capture ceiling: inherit, metadata_only or off.

### `serviceAccountPath`

serviceAccountPath splits /auth/service-accounts[/{id}[/{action}[/{keyId}]]].

### `handleServiceAccountRoutes`

handleServiceAccountRoutes dispatches the agent surface.

### `agentCaller.Permissions`

Permissions are the caller's MCP-conveyable organization permissions (usage and insights); an MCP token never carries more.

### `withAgentCaller`

withAgentCaller resolves the caller, their active organization and their agent authority there, then runs next — or answers 401/403/400 and does not. It admits anyone who may VIEW agents; whether the caller may change a given agent is decided per agent by the service from cl.Authority.

### `teamAdminIDs`

teamAdminIDs lists the teams where the snapshot holds team.admin, in any organization; the service narrows them to the active one. Exact buckets only: a parent team's admin is not an admin of its sub-teams.

### `manageableTeamIDs`

manageableTeamIDs is the sorted team list a caller below organization standing may create agents in; empty for an org owner/admin, who reach every team.

### `listServiceAccounts`

- `"can_manage":            cl.Authority.Any(),`: can_manage: the caller may create an agent somewhere. Which owners they may pick: the organization when can_manage_org_agents, else only manageable_team_ids.

### `validExpiryDays`

validExpiryDays admits 0 (the default lifetime) or 1–365 days. The service still clamps to the platform's key TTL ceiling.

### `refuseServicePrincipal`

refuseServicePrincipal keeps agent keys off every account route. An agent key calls models through the gateway; it must not mint keys, read identities, switch organizations or administer anything. Only the credential-check endpoints the gateway itself calls stay open to it.

## service_token_handlers.go

### `handleValidateServiceToken`

handleValidateServiceToken is called by peer services (e.g. an ingest service) to validate an inbound `svc_*` token. The caller may supply the token in JSON body or in the `Authorization: Bearer ...` header. The caller does NOT need to be a platform admin — service tokens are exactly the credential that does the calling. We treat the presence of the token itself as the credential.

### `serviceTokenIDFromPath`

- `if remainder == "" || strings.Contains(remainder, "/") || remainder == "validate" {`: Skip the /validate sub-route — it isn't a token id.

## signin_settings_handlers.go

### `signInSettingsAudience`

signInSettingsAudience is the service-token audience the internal routes require, the same one core's other internal calls into auth use.

### `handleSignInSettingsRoutes`

Two surfaces over the live sign-in policy:

- GET /auth/signin-methods is PUBLIC. The sign-in pages read it to decide which Tokevo-served forms to draw. It names only what is on, never why something is off, and carries no secret.
- /api/auth/internal/signin-settings is for core's platform-admin endpoint, behind a service token. It reads and writes the overrides.

Enforcement does not depend on either: the sign-in services consult the same policy on every request, so a hidden form is not a bypass.

### `signInSettingsPutRequest.Settings`

Settings maps a switch name to its new value. Only the named switches change; the others keep whatever they have.

### `putSignInSettings`

- `if enabled && !capable.Get(key) {`: Switching a method OFF is always allowed. Switching one ON needs the deployment to be able to serve it; the console must not be a way to enable a method whose Keycloak, SMTP or secrets are absent.

## sso_handlers.go

### `ssoDiscoverLimiter`

ssoDiscoverLimiter bounds the unauthenticated discovery probe, which tells a caller whether a domain uses single sign-on.

### `handleSSORoutes`

handleSSORoutes serves organization single sign-on:

```text
POST /auth/sso/discover {"email"}               public: which provider a domain uses
GET|PUT|DELETE /api/auth/internal/sso-connections/{orgId}
DELETE /api/auth/internal/sso-connections/{orgId}/domains/{domain}
```

The internal routes take core's service token. Core has already checked the caller is the organization's admin and that every domain is verified for it.

### `handleSSOLoginGuard`

handleSSOLoginGuard refuses a password sign-in or an emailed-code request for a domain whose organization requires its own SSO, with the provider to use instead. The session check in the store refuses such credentials anyway; this only answers early and explains. It never consumes the request: on anything but a refusal the body is restored for the real handler.

## swagger_docs.go

Annotation-only stubs for swag init.

IMPORTANT: every function in this file is intentionally uncallable — they exist solely so `swag init` can parse the godoc-style `@Summary / @Tags / @Router` lines above them. The real handlers live in token_handlers.go, authorize.go, api_key_handlers.go, etc. If you're tempted to delete the "dead code", don't: the function bodies must stay (empty), and they must reference the `Swagger*` request/response types below so swag emits them into the OpenAPI components.

## team_sync_handlers.go

### `handleTeamSyncRoutes`

handleTeamSyncRoutes serves the internal core→auth team sync endpoints, authenticated by the core service token:

```text
POST   /api/auth/internal/teams/{id}/owner              seed the team's Owner
POST   /api/auth/internal/teams/{id}/members            upsert a membership + RBAC
DELETE /api/auth/internal/teams/{id}/members/{userId}   remove membership + RBAC
```

The team scope is an organization's grouping of its members. The store methods behind these routes are SyncTeamOwner, SyncTeamMember and SyncTeamMemberRemoval.

Core calls them from its team business flows via the auth-sync outbox, so team membership and the RBAC grants it implies are written exactly once, here, in the authoritative store (R7).

The scoped owner-floor (R8) lives in the store methods; a violation surfaces as HTTP 409 so core's outbox dispatcher can tell "business conflict, drop the event" from a transient failure worth retrying.

- `if _, ok := requireServiceToken(c, serviceTokenSvc, "tokevo-auth"); !ok {`: Internal service-to-service credential: the core service token, whose audience is the auth service ("tokevo-auth").

### `syncTeamOwnerRequest`

syncTeamOwnerRequest seeds the team's Owner. OrganizationID is carried so the assignment records the org the team belongs to, matching how org-scope assignments are written.

### `parsePositiveID`

parsePositiveID parses a path id, responding 400 and returning false when it is not a positive integer.

## token_handlers.go

### `credentialRouteCacheHeaders`

- `c.Writer = &credentialCacheWriter{ResponseWriter: c.Writer}`: CoreCompat may copy upstream cache headers later. Reassert policy at commit so an upstream response cannot make credentials cacheable.

### `handleTokenRoutes`

- `if c.Request.Method != http.MethodPost {`: Match independently of service availability, so GET logout can never fall through to CoreCompat, revoke a token or mutate a cookie.

### `sessionOriginAllowed`

Session-setting routes validate every supplied Origin; requests carrying a refresh cookie must supply it. Origin-less non-browser clients without a cookie retain the explicit credential contract.

### `refreshTokenFromRequest`

refreshTokenFromRequest picks the refresh token to act on. An explicit body token names the session the client means, so it wins: the cookie belongs to the API host and can be another account's, left by a different app or an earlier sign-in. A request that carries the cookie must pass the Origin check whichever token is used (see sessionOriginAllowed).

## user_admin_handlers.go

### `internalUserAdminAudience`

internalUserAdminAudience is the service-token audience for the internal user-admin surface. Same audience as the RBAC internal routes — core's existing AUTH_SERVICE_TOKEN already carries it, so no new credential wiring.

### `handleUserAdminRoutes`

handleUserAdminRoutes serves the service-token-gated user-lifecycle surface peer services (tokevo-core's admin People page) call:

```text
POST /api/auth/internal/users/{id}/deactivate   suspend an account
POST /api/auth/internal/users/{id}/activate     re-activate an account
GET  /api/auth/internal/users/disabled?ids=1,2  which of ids are suspended
```

Suspending gates every credential path (API keys + JWT/OIDC bearer), so this is the authoritative kill switch — distinct from disabling the account in the external IdP, which cannot touch API keys. Returns true once it has handled (or rejected) the request; returns false so sibling dispatchers (e.g. the api-key system-key route, which shares the /internal/users/ prefix) still run.

- `if action != "deactivate" && action != "activate" {`: Leave every other /internal/users/{id}/... verb (e.g. system-key) to its own dispatcher.

### `handleInternalListDisabledUsers`

- `if isTruthy(c.Query("all")) {`: ?all=1 asks for every suspended account rather than the intersection with a given page. The People list needs that to apply its Enabled / Disabled filter before it paginates; without it the filter could only hide rows from a page it had already chosen, reporting wrong totals.

### `isTruthy`

isTruthy reads the conventional query-flag spellings.

### `internalUserActionFromPath`

internalUserActionFromPath parses /api/auth/internal/users/{id}/{action}.

## user_directory_handlers.go

user_directory_handlers.go — the service-token-gated surface core's platform-admin People page reads to answer "what has this person got, and when did they last use it".

```text
GET  /api/auth/internal/users/{id}/api-keys       keys the person owns
GET  /api/auth/internal/users/{id}/sessions       credential leases + CLI device logins
POST /api/auth/internal/users/{id}/sessions/revoke  sign the person out everywhere
GET  /api/auth/internal/users/{id}/organizations  memberships, personal org flagged
GET  /api/auth/internal/users/directory?ids=1,2   one page of People rows, rolled up
GET  /api/auth/internal/users/directory/platform-roles?roles=admin,owner
                                                  who holds which platform role (complete set)
GET  /api/auth/internal/users/directory/platform-role-names
                                                  the platform-scope role catalog, by name
```

Distinct from user_admin_handlers.go, which owns the suspend/activate kill switch, and from the self-serve /auth/api-keys surface, which pins the caller's own id. This file is the only place auth answers those questions about SOMEONE ELSE, and it does so only for a peer service holding the tokevo-auth service-token audience — core gates the human behind admin.users.manage before it ever calls here.

No hash, no token, no secret leaves this file.

### `directoryKeyResponse`

directoryKeyResponse is the key projection the People page renders.

Deliberately NOT apiKeyResponse: that shape carries binding-deadline and provisioning fields whose meaning is "what must this key's OWNER do next", which is advice for the owner, not a fact about them. The operator view needs identity, lifecycle instants and what the key is being used as.

### `handleUserDirectoryRoutes`

handleUserDirectoryRoutes dispatches the read surface above. Returns true once it has handled (or rejected) the request; false leaves the path to the sibling dispatchers that share the /internal/users/ prefix — the suspend verbs in user_admin_handlers.go and the system-key mint in api_key_handlers.go.

### `handleDirectoryAPIKeys`

- `keys, err := store.ListAPIKeys(c.Request.Context(), userID, true)`: includeSystem=true: an operator investigating a fault wants to see the system key too. The self-serve list hides them because they are not the owner's to manage, which is a different question.

### `handleDirectorySessions`

- `cli, err := store.ListCLILogins(ctx, userID, 20)`: CLI device-flow rows are swept shortly after they expire, so this list is "in flight right now", never a history. Reported under its own key so the console can say that rather than implying the person never used the CLI.

### `handleDirectorySummaries`

- `if len(ids) > 200 {`: One page of People is twenty rows; the cap is generous enough for a wider page and small enough that a mistyped query cannot ask auth to roll up the whole platform in one statement.

### `handlePlatformRoleHolders`

handlePlatformRoleHolders answers the People list's Platform role filter with the COMPLETE holder set: core applies it in SQL before paginating, so a partial answer would be a wrong page, not a short one. `complete: true` lets core tell this answer apart from an older auth that does not know the route. No roles (or roles=\*) means every platform role.

### `validRoleName`

validRoleName admits the catalog's role-name shape (lowercase words joined by underscores) and nothing else, so a filter value can never carry a separator or SQL into the array literal.

### `internalUserPathSegments`

internalUserPathSegments parses /api/auth/internal/users/{id}/{rest...} and returns the id plus the remaining segments. Unlike internalUserActionFromPath it does not fix the segment count, because the revoke verb is two deep.
