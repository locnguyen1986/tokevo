# tokevo-services/services/core/internal/infra/auth

## access_client.go

### `errAuthRejected`

errAuthRejected marks definitive auth-service rejections — HTTP 4xx other than 429. Those are answers ("unknown principal", "bad credential"), not outages, so the degraded-mode stale fallback must not mask them with old grants. 5xx, network failures, and 429 stay eligible for the fallback.

### `classifyAuthStatus`

classifyAuthStatus wraps a non-200 response in errAuthRejected when the status is a definitive rejection.

### `AccessClient`

AccessClient implements authz.AccessReader against the auth service's principal-scopes endpoint, with an in-memory cache keyed by (user, scope kind, permission) and validated by rbac_version.

Freshness contract: every delegation JWT carries the rbac_version current at mint time. Callers pass it as minVersion; a cached answer computed at or above that version is exact (grants can only have changed by bumping the version). A short TTL bounds staleness for callers without a version (background jobs).

### `maxAccessEntries`

Cache caps. Entries are tiny (a permission key plus a scope-id set), so the caps are generous; they exist to bound a long-running process serving many principals, where the maps would otherwise grow monotonically.

### `AccessClient.pruneAccessLocked`

pruneAccessLocked bounds the access cache. Call with mu held after an insert. Entries idle past 4×TTL go first; if the map is still over cap, the oldest-fetched entry goes. Evicted entries are refetched on next use — the stale-on-error fallback only weakens for principals idle long enough to be evicted, which is the memory bound doing its job.

### `AccessClient.pruneSnapshotsLocked`

pruneSnapshotsLocked bounds the snapshot cache; same policy as pruneAccessLocked.

### `AccessClient.ScopeAccess`

ScopeAccess resolves the principal's standing for (scopeKind, permission), serving from cache when the cached answer is at least minVersion fresh (or within the TTL when minVersion is 0).

- `if access, ok := c.cached(key, minVersion); ok {`: Re-check under the flight: a concurrent fetch may have satisfied us.
- `if !errors.Is(err, errAuthRejected) {`: Fail-degraded: serve a stale cached answer (even below minVersion) rather than denying every row when auth is briefly unreachable. Staleness is bounded by the last successful fetch; permission REVOCATIONS may take effect up to that staleness late, grants are never invented. Definitive 4xx rejections are NOT outages and propagate instead — stale grants must not mask a revoked credential or an unknown principal.

### `shared`

shared collapses concurrent fetches of one key. The fetch does not end when the caller that started it disconnects (the HTTP client bounds it), while each caller still stops waiting when its own context ends. A caller that joined a fetch started before its version existed asks once more; that second fetch cannot have started before the caller did.

### `principalScopesResponse`

principalScopesResponse mirrors auth's wire shape.

### `AccessClient.PermissionSnapshot`

PermissionSnapshot resolves the principal's full permission snapshot, serving from cache when the cached answer is at least minVersion fresh (or within the TTL when minVersion is 0). Same freshness + degraded-mode contract as ScopeAccess: singleflight collapses concurrent fetches and a stale cached snapshot is served when auth is briefly unreachable.

- `key := fmt.Sprintf("snapshot|%d", userID)`: "snapshot|\<id>" cannot collide with the ScopeAccess keys, whose first segment is always the numeric user id.
- `if snap, ok := c.cachedSnapshot(userID, minVersion); ok {`: Re-check under the flight: a concurrent fetch may have satisfied us.
- `if !errors.Is(err, errAuthRejected) {`: Fail-degraded: serve a stale cached answer (even below minVersion) rather than denying every check when auth is briefly unreachable. Staleness is bounded by the last successful fetch; permission REVOCATIONS may take effect up to that staleness late, grants are never invented. Definitive 4xx rejections are NOT outages and propagate instead — stale grants must not mask a revoked credential or an unknown principal.

### `permissionSnapshotResponse`

permissionSnapshotResponse mirrors auth's wire shape for GET /api/auth/internal/principals/{userId}/permission-snapshot.

### `AccessClient.fetchSnapshot`

- `permissions = map[string]map[string]bool{}`: Auth serves the zero snapshot (permissions: null) for principals with no grants; normalize so callers can index without nil checks.
- `UserID:      userID,`: The requested principal, not payload.UserID: the zero snapshot auth serves for grantless principals carries user_id 0.

## apikey_cache.go

### `apiKeyCacheTTL`

apiKeyCacheTTL is how long a resolved auth-service key is served from memory before the auth service is queried again. Short enough that key rotations a caller did not make (e.g. via another instance) take effect quickly, long enough to spare the auth service a round-trip on every inference call.

### `apiKeyCacheMaxEntries`

apiKeyCacheMaxEntries bounds the cache so a large or adversarial number of distinct providers cannot grow it without limit.

### `cachedAPIKey`

cachedAPIKey is a single cache entry: the resolved key and when it expires.

### `apiKeyCache`

apiKeyCache is a small, thread-safe, TTL-bounded cache for resolved provider API keys. It is intentionally tiny — get/set/delete plus size-bounded eviction.

Note on consistency: each ProviderAPIKeyClient owns its own cache. Store/Delete invalidate only the calling client's cache, so after a key rotation the other clients may serve the previous key until their entries expire (≤ apiKeyCacheTTL). This eventual-consistency window is acceptable for rotation; inject a single shared client if strict immediacy is ever required.

### `apiKeyCache.now`

- `now     func() time.Time`: injectable for tests; defaults to time.Now

### `newAPIKeyCache`

newAPIKeyCache builds a cache with the given TTL and maximum entry count.

### `apiKeyCache.get`

get returns the cached value for key when present and unexpired. Expired entries are evicted lazily. A nil receiver is treated as an empty cache (always a miss).

- `if cur, still := c.entries[key]; still && c.expired(cur) {`: Re-check under the write lock so we never drop an entry a concurrent set() just refreshed.

### `apiKeyCache.set`

set stores value under key with a fresh TTL, evicting if the cache is full.

### `apiKeyCache.delete`

delete removes any cached value for key. Used to invalidate immediately on store/delete so rotations and removals are never served stale.

### `apiKeyCache.evictLocked`

evictLocked frees space. The caller must hold the write lock. It first drops all expired entries; if the cache is still at capacity it removes the entry with the earliest expiry. O(n) over a cap-bounded map.

## apikey_validator.go

### `validateCacheTTL`

validateCacheTTL bounds how long a positive verdict is served from memory. Key revocations made elsewhere take up to this long to bite.

### `validateNegativeTTL`

validateNegativeTTL is deliberately shorter: a CLI key is typically used seconds after it is minted, and a stale rejection must not block it for a full minute.

### `APIKeyValidator`

APIKeyValidator answers core's API-key validation against the auth service, which owns API keys.

Verdicts are cached briefly keyed by the key's sha256 — OTLP exporters flush every few seconds, and without the cache every batch would be an auth round-trip. The validation endpoint authenticates by the key itself, so no service token is required.

It satisfies apikey.Validator.

### `NewAPIKeyValidator`

NewAPIKeyValidator builds a validator pointed at the auth service. authBaseURL comes from cfg.AuthServiceURL.

### `APIKeyValidator.ValidateAPIKey`

The caller's address is part of the cache key: a key that is limited by address has a different answer for each caller.

ValidateAPIKey resolves rawKey via POST /api/auth/validate-api-key. Returns (identity, true, nil) on a vouched key, (nil, false, nil) when auth rejects it, and an error only when auth cannot be consulted.

### `APIKeyValidator.storeVerdict`

- `if len(v.cache) >= 4096 {`: Bound the cache; a flood of distinct invalid keys must not grow it without limit.

## auth_sync_sender.go

### `SyncSender`

SyncSender delivers outbox events to the auth service's internal membership-sync API using the shared core service token. It is the only transport between core business flows and auth's RBAC store.

### `SyncSender.Send`

Send routes one event to its auth endpoint. Auth 4xx responses mean the event itself is unacceptable (validation, owner-floor conflict) — they wrap authsync.ErrPermanent so the dispatcher records and skips instead of retrying forever. Everything else (network, 5xx) is transient.

- `return fmt.Errorf("authsync sender not configured (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN)")`: Treat as transient: the operator can wire AUTH_SERVICE_URL/TOKEN and the queue drains without losing events.
- `body, err := authsync.StampSubjectVersion(event)`: Lifecycle kinds carry the BS-11a monotone subject_version, stamped from the outbox row id here rather than at enqueue (the id does not exist yet then). A malformed stored payload can never become well-formed, so it is permanent.

### `OrgLifecyclePath`

OrgLifecyclePath is the auth endpoint that receives every org lifecycle fact. One endpoint for all four kinds, with the kind in the path's last segment, because auth applies them through one receiver whose switch is proved total — see services/auth/internal/http/org_lifecycle_handlers.go.

### `SyncSender.route`

route maps an event kind to its auth internal endpoint. Payload field names are the wire contract defined in the authsync domain package.

- `return http.MethodPost, OrgLifecyclePath + string(event.Kind), nil`: The kind travels in the path so auth's receiver never has to trust a `kind` field inside a body it also has to validate; the body then carries only facts about the subject.

### `SyncSender.do`

- `return fmt.Errorf("auth sync unauthorized (%d): check AUTH_SERVICE_TOKEN", resp.StatusCode)`: Misconfigured/rotated service token — fixable by the operator, so keep retrying rather than dropping membership facts.

## invite_checker.go

### `InviteChecker`

InviteChecker answers the internal/invited access gate's "is this email invited?" question by consulting the auth service, which owns the canonical tokevo_auth.invite_requests table. Core's own tokevo_core.invite_requests is legacy compat (pre-microservices-split) and no longer receives approvals, so the gate must NOT read it — doing so locked out every externally-invited user approved through the auth admin flow.

It satisfies middleware.InviteChecker. Results are cached briefly to keep the per-request gate from hammering auth on every protected call.

### `NewInviteChecker`

NewInviteChecker builds a checker pointed at the auth service. authBaseURL and serviceToken come from cfg.AuthServiceURL / cfg.AuthServiceToken — the same pair the system-key minter uses.

### `InviteChecker.HasApprovedInvite`

HasApprovedInvite reports whether the email has an approved invite per the auth service. On any lookup failure it fails closed (returns false): an unreachable auth service must not silently admit uninvited external users. Internal-domain users never reach here — the gate's domain check admits them before calling this.

### `InviteChecker.EnsureApprovedInvite`

EnsureApprovedInvite asks auth to upsert an approved invite for email so the internal/invited gate and the login flow admit it. Idempotent on the auth side; satisfies pm.ExternalInviteApprover for the org-admin invite flow. A success is cached as approved so the next gate check skips the round-trip.

## jwt_issuer.go

### `TokenIssuer`

TokenIssuer signs the access token of an operator impersonation, which the gateway checks like any other session.

### `NewTokenIssuer`

NewTokenIssuer creates a token issuer. signingKey must be at least 32 bytes.

### `TokenIssuer.IssueImpersonationAccessToken`

IssueImpersonationAccessToken creates a signed access token for the target user with additional claims identifying the admin who initiated the impersonation.

### `TokenIssuer.AccessTTL`

AccessTTL returns the configured access token TTL.

## member_fact_sync.go

### `MemberFactOutbox`

MemberFactOutbox is the part of the auth-sync outbox MemberFactSync needs: an enqueue that returns the row id, the state of one row, and the per-user state of the latest membership facts. Implemented by authsyncoutboxrepo.PostgresRepository.

### `FactDrainer`

FactDrainer drains the outbox once (authsync.Dispatcher).

### `DefaultMemberFactBound`

DefaultMemberFactBound is how long a People action waits for auth to acknowledge its fact before answering 202 pending.

### `MemberFactSync`

MemberFactSync is organization.MemberSync over the auth-sync outbox. The facts are appended inside the People action's transaction; after commit, AwaitApplied drains the queue itself (the same dispatcher, under the same cluster-wide advisory lock as the background job, so there is still one sender at a time and the head-of-line order holds) until the fact is delivered or refused, or the bound passes.

### `NewMemberFactSync`

NewMemberFactSync builds the adapter; bound \<= 0 means DefaultMemberFactBound.

### `MemberFactSync.RecordMemberState`

RecordMemberState records a STATE fact carrying the organization's team ids (read in the People action's transaction), so auth can give those teams' grants the organization id its disabled-membership checks read.

### `MemberFactSync.AwaitApplied`

AwaitApplied returns applied once the fact is dispatched without an error, rejected (with auth's code) once it is dispatched with one, and pending when the bound passes first. The bound is total: a head event backed off for minutes, an auth that does not answer, or another replica holding the dispatch lock all end in pending at the bound, never later. The drain runs under a context with that deadline, so a send in flight is cut off too (its transaction rolls back and the fact is re-delivered later).

- `continue`: progress: re-read the fact at once

### `refusalCode`

refusalCode extracts auth's stable code ("last_team_owner", "owner_floor", "unknown_principal") from the recorded refusal body.

## org_invite_client.go

### `orgInviteBodyLimit`

orgInviteBodyLimit bounds the response we will read from auth. Invitation payloads are small; anything larger is a misconfigured upstream, not data.

### `OrgInviteClient`

OrgInviteClient reaches auth's internal organization-invitation API.

Auth owns the invitation record (it lives in tokevo_auth.invite_requests alongside platform access requests, which the access gate reads across). Core owns the act of joining, because granting a membership means writing core's roster AND auth's membership + RBAC rows, and the only path that does all three is core's upsertMemberForOrg with its outbox mirror.

Service-token authenticated, mirroring InviteChecker — these routes are never reachable with a user credential.

### `NewOrgInviteClient`

NewOrgInviteClient reads the same auth URL + service-token pair the RBAC admin client and invite checker use.

### `OrgInviteError`

OrgInviteError carries auth's stable error code and status so core's handlers can map them without string-matching the message.

### `OrgInviteError.OrgInviteCode`

OrgInviteCode satisfies contract.OrgInviteCoded so handlers can branch on the store's stable code without matching message text.

### `OrgInviteClient.do`

do performs the request and decodes either {"data": ...} or an error body.

### `OrgInviteClient.Create`

Create persists the link and attempts delivery when configured.

### `OrgInviteClient.List`

List returns orgID's invitations. Tokens are omitted by auth.

### `OrgInviteClient.Revoke`

Revoke withdraws an invitation. orgID is enforced server-side, so an id from another organization cannot be revoked by guessing it.

### `OrgInviteClient.Lookup`

Lookup previews an invitation without consuming it.

### `OrgInviteClient.Accept`

Accept binds the invitation to this recipient for recoverable grants.

## org_ownership.go

### `OrgOwnershipTransferrer`

OrgOwnershipTransferrer adapts the RBAC admin client to the organization domain's OwnershipTransferrer port.

Ownership is the one membership change that cannot go through the auth-sync outbox: the owner floor (R8) rejects any write that would leave the scope without an owner, so demote-then-promote is refused outright, and promote-then-demote as two independent events leaves the org with two owners whenever the second event fails. Auth's transfer-ownership endpoint performs both sides in a single transaction — promote first, then demote — which is the only ordering that satisfies the floor at every intermediate state.

### `OrgOwnershipTransferrer.TransferOrgOwnership`

TransferOrgOwnership moves the org-scope owner role from fromUserID to toUserID.

## org_provisioning_client.go

HTTP client for auth's internal personal-org provisioning-intent API (ee/docs/billing-subject-contract.md §2.3):

```text
GET  /api/auth/internal/org-provisioning-intents?state=<STATE>&limit=<n>
POST /api/auth/internal/org-provisioning-intents                 (D1: ensure for a user)
POST /api/auth/internal/org-provisioning-intents/{intentId}/transition
```

All are gated by the core SERVICE TOKEN (audience tokevo-auth), the same credential the org-sync routes already use — so this shares TOKEVO_AUTH_SERVICE_TOKEN with SyncSender rather than introducing another.

The driver this feeds, and the web-bootstrap path that asks for intents, are both gated behind ORG_PROVISIONING_ENABLED (default false) so the two halves are switched on together.

### `codeIntentNotFound`

Stable machine-readable codes auth returns alongside its 4xx bodies. Branching on the CODE rather than on the status is required because two different 422s mean different things: one is a driver bug, the other is a P1 data-corruption stop.

### `OrgProvisioningClient`

OrgProvisioningClient implements orgprovisioning.IntentClient.

### `OrgProvisioningClient.Configured`

Configured reports whether the client can reach auth at all.

### `intentDTO`

intentDTO is auth's wire shape for one intent.

### `intentDTO.toDomain`

- `if d.OwnerUserID > 0 {`: Negative ids cannot exist and would wrap on conversion to uint, so they are dropped rather than converted into a plausible-looking large id.

### `OrgProvisioningClient.List`

List fetches intents in one state. Auth orders them by deadline ascending.

- `continue`: A row we cannot interpret is skipped rather than acted on: the driver's next step would be derived from a state it does not know, and guessing is how an intent gets advanced wrongly.

### `OrgProvisioningClient.EnsureIntentForUser`

EnsureIntentForUser asks auth for the user's personal-org intent, creating a REQUESTED one when none exists (D1, the web-bootstrap entry point). Auth converges on the PP-4 anchor, so calling this twice returns one intent.

Two auth refusals are mapped onto sentinels the bootstrap service branches on; they are read from the (status, code) pair BEFORE the generic classifier, because that classifier treats every 5xx as transient and a 503 provisioning_disabled is a configuration fact, not a blip.

### `transitionRequestDTO.ExpectedVersion`

ExpectedVersion carries the CAS guard and is therefore always on the wire, with no `omitempty`.

A fresh intent's first transition has StateVersion == 0, and `omitempty` drops a zero int — so exactly the request that opens the race would have travelled with no guard at all, and auth would have had nothing to compare. Every driver call site sets this field unconditionally, so "absent" never meant "no expectation"; it only ever meant "expected version zero", which is a real and checkable value.

### `OrgProvisioningClient.Transition`

Transition applies one state change and returns the intent auth reports back.

### `OrgProvisioningClient.do`

do performs the request and maps auth's response onto the driver's error taxonomy. Anything not mapped to a sentinel is transient by definition — the driver retries it on the next tick — so the mapping is where "retry forever" and "stop now" are decided.

### `OrgProvisioningClient.doRaw`

doRaw performs the request and returns the status and body unclassified, for callers whose (status, code) vocabulary differs from the driver's.

### `classifyProvisioningError`

- `switch {`: TRANSIENT DECISIONS COME FIRST, and they are made on the STATUS ALONE.

  An earlier version switched on the body `code` before looking at the status, which meant a 503 that happened to carry a stale or proxied `subject_divergence` body was classified as a permanent P1 stop. Every 5xx must retry regardless of what its body says: the body of a server-error response is not a statement about the command.
- `return fmt.Errorf("provisioning request unauthorized (%d): check TOKEVO_AUTH_SERVICE_TOKEN", status)`: A rotated or misconfigured service token. Transient on purpose: an operator can fix it and the handshake resumes, whereas treating it as permanent would strand every in-flight intent.
- `switch {`: Then the documented (status, code) PAIRS. Matching the pair rather than the code alone keeps a body from overriding a status it does not belong to; matching the code rather than the status alone is still required because 409 and 422 each cover two outcomes that need opposite handling (re-read vs stop, driver bug vs P1 corruption).
- `return fmt.Errorf("%w: %s", orgprovisioning.ErrTransitionNotPermitted, detail)`: The driver sent a subject that cannot be a billing subject. Not a divergence — nothing disagrees — but equally not retryable, and equally a driver bug.
- `switch status {`: Finally, 4xx statuses with no code we recognise.
- `return fmt.Errorf("provisioning request returned 404 with no error code (is auth deployed with the provisio...`: Deliberately NOT mapped to ErrIntentNotFound. An uncoded 404 is at least as likely to be a missing ROUTE — auth not yet deployed with the provisioning endpoints, or a gateway path that does not exist — as a missing intent, and treating a whole undeployed API as "this intent is gone" would silently drop every in-flight handshake. Transient, so it resolves itself once the endpoint exists.
- `return fmt.Errorf("%w: auth returned %d: %s", orgprovisioning.ErrTransitionNotPermitted, status, detail)`: Permanent rather than retried: auth is telling us the command is wrong, and hammering it would neither fix the command nor surface the problem.

## outbox_sync_adapter.go

### `OutboxSyncAdapter`

OutboxSyncAdapter satisfies the membership-sync ports the business services expose (organization.RBACMirror/OrgSync, pm/team.RBACMirror, pm/group.TeamOwnerMirror, pm/group.ScopePurger) by enqueueing authsync outbox events. The auth service is the single writer of RBAC state; core records facts, the dispatcher delivers them.

Enqueue joins the caller's ambient DB transaction, so "business write + event emitted" is atomic wherever the business write is transactional.

### `_`

Compile-time proof that the adapter still satisfies the org ports it is wired into. Without these, dropping a method would only fail at the ProvideRBACMirrorWiring call site, which is easy to mis-read as a DI problem.

### `OutboxSyncAdapter.MirrorOrgRole`

MirrorOrgRole records an org membership upsert. Auth derives the org-scope RBAC assignment (replace-at-scope) from the role name.

### `OutboxSyncAdapter.MirrorOrgRoleRemoval`

MirrorOrgRoleRemoval records an org membership removal. Auth drops the membership mirror row and org-scope grants (owner-floor guarded).

### `OutboxSyncAdapter.MirrorOrgMemberState`

MirrorOrgMemberState records a per-organization disable / re-enable as a STATE fact (no role). The People actions use MemberFactSync, which also returns the fact's id; this is the port for setups without it.

### `OutboxSyncAdapter.RequestDispatch`

RequestDispatch asks the dispatcher to deliver pending facts now. Called after a business write committed.

### `OutboxSyncAdapter.SyncOrganization`

SyncOrganization records an org create/rename/archive so the tenancy mirror auth serves the org switcher from stays current.

### `OutboxSyncAdapter.OrgArchived`

OrgArchived records the explicit org.archived fact. Emitted alongside (not instead of) the org.upsert snapshot: the snapshot keeps auth's switcher current, the fact is what a financial consumer orders its projection by.

occurred_at is the row's archived_at when the caller re-read it — the moment the fact became durable, which is what BS-11a asks the version to order. It falls back to now() only if the re-read lost the column.

### `OutboxSyncAdapter.OrgUnarchived`

OrgUnarchived records the explicit org.unarchived fact. There is no column recording when an org was un-archived (archived_at is simply cleared), so occurred_at is emission time.

### `OutboxSyncAdapter.OrgDeleted`

OrgDeleted records the terminal org.deleted fact. occurred_at is emission time: core has no organizations.deleted_at column, which is precisely why the fact has to be an event rather than a column a consumer could poll.

### `OutboxSyncAdapter.OrgMerged`

OrgMerged records the terminal org.merged fact for the absorbed org.

- `return fmt.Errorf("%w: merge from=(%s) into=(%s)",`: FAIL, do not skip. A merge with a missing side is not emittable — the consumer cannot tell which subject survived, and guessing is how a merged-away org keeps a spendable wallet. Returning nil here would report success to a caller that may already have mutated state, turning an unemittable financial fact into a silent omission. The caller must abort instead.

### `ErrLifecycleFactUnemittable`

ErrLifecycleFactUnemittable is returned when a lifecycle fact cannot be built because the organization has no billing subject (BS-1 makes organizations.public_id the only org identifier a financial row may carry, so a fact without one can never be attributed or replayed).

It is an ERROR rather than a skip on purpose. The previous shape returned nil — reporting success for a fact that was never enqueued — which is precisely the "silently-dropped lifecycle event" BS-11 forbids: indistinguishable from one that never arrived.

### `lifecyclePayload`

lifecyclePayload builds the common part of a lifecycle payload, or an error when the org cannot produce an emittable fact.

An unwired adapter (nil recorder) is NOT an error: the port is documented as optional so tests and single-store deployments can run without an outbox.

### `describeOrg`

describeOrg renders just enough of an org to make an unemittable-fact error actionable, without logging attributes an operator does not need.

### `OutboxSyncAdapter.MirrorTeamOwner`

MirrorTeamOwner records the team's owner. Auth seeds the team-scope 'owner' assignment through SyncTeamOwner — the one write its owner floor (R8) admits into a scope that has none yet, which is why team creation emits this before any member event.

orgID is the caller's, and there is no lookup fallback on purpose. Auth denormalizes organization_id onto the assignment, and at create time the team row may not be visible to a separate read yet — the caller already knows the org it just scoped the team to, so asking it is both cheaper and correct earlier.

### `OutboxSyncAdapter.MirrorTeamRole`

MirrorTeamRole records a team membership upsert. Auth derives the team-scope assignment (replace-at-scope) from the role name and leaves a current owner untouched.

### `OutboxSyncAdapter.MirrorTeamMemberRemoval`

MirrorTeamMemberRemoval records a team membership removal. Auth drops the team-scope grants, owner-floor guarded (409 if this would strip the last healthy owner).

### `OutboxSyncAdapter.PurgeScope`

PurgeScope is team.RBACMirror's scope-purge leg. It takes the kind as a string so the port stays free of infra vocabulary.

## principal_registrar.go

### `RBACAdminClient.RegisterPrincipal`

RegisterPrincipal mints (or resolves) a principal identity in the auth service — the owner of ALL principal ids. Core's synthetic agent users register here before their core profile row is written, so the agent's id is an auth id and credentials minted for it validate against auth.

POST {auth}/api/auth/internal/principals/register (service token)

### `RBACAdminClient.ReassignPrincipalGrants`

ReassignPrincipalGrants moves every live grant from one user principal to another in the auth store — the RBAC half of an admin user merge. Idempotent: a re-run moves zero rows.

POST {auth}/api/auth/internal/rbac/reassign-grants (service token)

## provider_apikey_client.go

Package auth provides infrastructure-level authentication clients.

### `AuthServiceKeyMarker`

AuthServiceKeyMarker and SystemOrgID are re-exported from domain/catalog/model, their canonical owner, so the client and the domain share one source of truth without the domain having to import this infra package.

### `reasonAuthServiceNotConfigured`

reasonAuthServiceNotConfigured is the platform error code returned when the auth service URL/token are missing for a provider API key operation.

### `ProviderAPIKeyClient`

ProviderAPIKeyClient is a client for managing provider API keys in the auth service.

### `NewProviderAPIKeyClient`

NewProviderAPIKeyClient creates a new ProviderAPIKeyClient.

### `ProviderAPIKeyClient.apiKeyEndpoint`

apiKeyEndpoint builds the auth-service URL for a provider's API key. The provider ID is URL-encoded so path-special characters cannot alter routing.

### `cacheKey`

cacheKey scopes a cache entry by org and provider so it matches the keys used by StoreProviderAPIKey / DeleteProviderAPIKey for invalidation.

### `ProviderAPIKeyClient.ResolveAPIKey`

ResolveAPIKey returns the plaintext provider API key given the value stored in core's EncryptedAPIKey column. It centralizes the read path shared by every inference/OCR/image client:

- AuthServiceKeyMarker      → fetch the key from the auth service
- any other non-empty value → legacy local ciphertext, decrypt with the model-provider secret
- empty                     → no key configured, returns ("", nil)

- `key := cacheKey(SystemOrgID, providerID)`: Serve auth-service-backed keys from a short-lived cache so we don't make a blocking HTTP round-trip on every inference/OCR/image call. The cache is invalidated on store/delete so rotations take effect immediately.

### `ProviderAPIKeyResponse`

ProviderAPIKeyResponse is the response from auth service GET API key endpoint.

### `ProviderAPIKeyClient.StoreProviderAPIKey`

StoreProviderAPIKey stores (PUT) the provider API key in the auth service. orgID is the organization ID - auth service uses this to scope the key.

- `c.cache.delete(cacheKey(orgID, providerID))`: The stored key changed; drop any cached copy so the next read sees the update.

### `ProviderAPIKeyClient.GetProviderAPIKey`

GetProviderAPIKey retrieves the provider API key from the auth service. orgID is the organization ID - auth service uses this to scope the key. Returns (apiKey, found, error). found=false means key not in auth service (not an error).

- `return "", false, nil`: Key not found is not an error

### `ProviderAPIKeyClient.DeleteProviderAPIKey`

DeleteProviderAPIKey deletes the provider API key from the auth service. orgID is the organization ID - auth service uses this to scope the key.

- `c.cache.delete(cacheKey(orgID, providerID))`: The key is gone; drop any cached copy so the next read does not serve it.

## rbac_admin_client.go

rbac_admin_client.go — HTTP client for tokevo-auth's service-token-gated internal RBAC admin API. Core's /v1/admin/rbac/\* handlers forward through this client so auth stays the single RBAC store; core no longer reads or writes its own rbac tables on the admin path.

Wire contract (see auth's internal_rbac_handlers.go):

```text
GET    /api/auth/internal/rbac/roles?scope_kind=&organization_id=
GET    /api/auth/internal/rbac/role-details?scope_kind=&organization_id=
POST   /api/auth/internal/rbac/roles
GET    /api/auth/internal/rbac/roles/{id}/detail
PATCH  /api/auth/internal/rbac/roles/{id}
DELETE /api/auth/internal/rbac/roles/{id}
PUT    /api/auth/internal/rbac/roles/{id}/grants
POST   /api/auth/internal/rbac/roles/{id}/inheritance
DELETE /api/auth/internal/rbac/roles/{id}/inheritance/{parentId}
GET    /api/auth/internal/rbac/permissions
GET    /api/auth/internal/rbac/permissions/{id}/roles
GET    /api/auth/internal/rbac/assignments?principal_kind=&principal_id=&scope_kind=&scope_id=
POST   /api/auth/internal/rbac/assignments
DELETE /api/auth/internal/rbac/assignments/{publicId}
GET    /api/auth/internal/rbac/scope-role-grants?scope_kind=&scope_id=
POST   /api/auth/internal/rbac/scope-role-grants
DELETE /api/auth/internal/rbac/scope-role-grants/{publicId}
GET    /api/auth/internal/rbac/audit-log?...
POST   /api/auth/internal/rbac/transfer-ownership
GET    /api/auth/internal/principals/{id}/effective-permissions?principal_kind=
```

Auth principal ids are STRINGS on the wire; core uses uint — converted at this boundary. Deletes are by public_id on the auth side while core's REST surface keys on numeric ids, so Revoke / DetachScopeRole resolve the numeric id to the matching public_id via a list read first.

wire DTOs (auth's JSON shapes)

### `RBACAdminClient`

RBACAdminClient forwards core's RBAC admin surface to tokevo-auth. It implements the consumer-side ports declared by handlers/people/rbac (rbacadmin.RBACAdmin) and handlers/pm (RBACAssignmentReader).

### `NewRBACAdminClient`

NewRBACAdminClient builds the client from core's config (AUTH_SERVICE_URL / AUTH_SERVICE_TOKEN). Mirrors the construction style of NewAccessClient and NewSyncSender in this package.

### `authErrorBody`

authErrorBody is auth's error envelope: {"error": "...", "code": "..."}.

### `RBACAdminClient.do`

do issues one request against auth and maps non-2xx statuses onto the platformerrors the handlers already surface to the web UI:

```text
400               -> ErrorTypeValidation (HTTP 400)
403 system_role_immutable -> ErrorTypeForbidden wrapping rbac.ErrSystemRoleProtected (HTTP 403)
404               -> ErrorTypeNotFound wrapping rbac.ErrNotFound (HTTP 404)
409 owner_floor   -> ErrorTypeConflict wrapping rbac.ErrOwnerFloorViolation (HTTP 409)
409 hierarchy_cycle / not_owner / other -> ErrorTypeConflict (HTTP 409)
401/403 (service token) and everything else -> ErrorTypeInternal (HTTP 500)
```

- `if resp.StatusCode == http.StatusForbidden && authErr.Code == "system_role_immutable" {`: Auth uses 403 {"code":"system_role_immutable"} for system-role mutations (update/delete/grant replace). The legacy engine wrapped rbac.ErrSystemRoleProtected in an ErrorTypeForbidden, so this maps the same way to keep the handler's 403 and errors.Is contract.

### `RBACAdminClient.ListRoles`

ListRoles returns role definitions matching the scope/org filter. Routed through role-details so each row carries its direct PermissionIDs, matching the legacy engine's list shape.

### `RBACAdminClient.ListRoleDetails`

ListRoleDetails returns RoleDetail rows for the admin Roles tab.

Org-filter parity: the legacy engine treated a nil organizationID as "global rows only" (organization_id IS NULL), while auth's unfiltered list returns every org's custom roles. The nil case is re-filtered client-side so an org admin can't enumerate another org's roles.

### `RBACAdminClient.listRolesLite`

listRolesLite fetches the raw (unfiltered) role list without the per-role detail fan-out. Used for role-name enrichment only.

### `RBACAdminClient.GetRoleDetail`

GetRoleDetail returns one role with hierarchy + permission metadata.

### `RBACAdminClient.CreateRole`

CreateRole authors a custom role in auth and back-fills the created row's identifiers onto role so the handler's 201 echo keeps its shape.

When the caller supplied permissionIDs, the grants are forwarded after the create via PUT roles/{id}/grants (replace-all, like the legacy engine's single-txn create+grants). Create and grant-replace are two HTTP calls, so a grant failure (e.g. unknown permission id -> 400) leaves the role existing grantless in auth while this call returns the error.

- `detail, err := c.GetRoleDetail(ctx, mapped.ID)`: Re-fetch the detail so the handler's 201 echo carries the authoritative grant set on Role.PermissionIDs, matching the legacy engine's response.
- `role.PermissionIDs = append([]uint(nil), permissionIDs...)`: Role + grants are already committed in auth — degrade to echoing the supplied ids rather than failing a write that succeeded.

### `RBACAdminClient.UpdateRole`

UpdateRole rewrites a custom role's display fields. When the caller supplied permission_ids (non-nil — an explicit empty list clears every grant), the grant set is then replaced wholesale via PUT roles/{id}/grants, matching the legacy engine's replace-all semantics. A nil slice (field omitted from the payload) leaves grants untouched.

### `RBACAdminClient.replaceRoleGrants`

replaceRoleGrants rewrites a role's direct permission grants to exactly permissionIDs (PUT semantics). Auth answers 204 on success, 403 {"code":"system_role_immutable"} for system rows, and 400 on unknown permission ids — all mapped by do().

### `RBACAdminClient.DeleteRole`

DeleteRole removes a custom role; system rows are refused by auth.

### `RBACAdminClient.AddRoleInheritance`

AddRoleInheritance creates one inheritance edge. Cycles surface as a 409 {"code":"hierarchy_cycle"} which maps to an ErrorTypeConflict (HTTP 409), matching the legacy engine's cycle conflict.

### `RBACAdminClient.DeleteRoleInheritance`

DeleteRoleInheritance removes one inheritance edge.

### `RBACAdminClient.ListPermissions`

ListPermissions returns the permission catalog with core's call-site counts overlaid (the manifest lives in core, not auth).

### `permissionRolesResponse`

permissionRolesResponse is the combined direct + inherited payload.

### `RBACAdminClient.RolesForPermission`

RolesForPermission returns roles that directly grant a permission.

### `RBACAdminClient.InheritedRolesForPermission`

InheritedRolesForPermission returns roles that inherit a permission, with the single-element Via chain auth provides.

### `RBACAdminClient.ListAssignmentsByPrincipal`

ListAssignmentsByPrincipal returns the principal's active assignments.

### `RBACAdminClient.ListAssignmentsByScope`

ListAssignmentsByScope returns every active assignment at a scope.

### `RBACAdminClient.EffectivePermissionsForPrincipal`

EffectivePermissionsForPrincipal flattens assignments × role permissions. The principal kind rides as ?principal_kind= (auth defaults a missing value to "user"), so api_key principals resolve like users do.

### `RBACAdminClient.Assign`

Assign grants a role to a principal at a scope. Auth's internal assign API carries no reason field (auth records its own audit row); the caller-supplied reason is echoed back on the created assignment so the 201 response keeps the legacy shape.

- `mapped = rbac.Assignment{`: Principal id didn't round-trip as numeric — return the essentials rather than failing a write that already committed.

### `RBACAdminClient.Revoke`

Revoke deletes one assignment. Core's REST surface keys on the numeric assignment id while auth deletes by public_id, so the id is resolved via the principal's assignment list first (the handler already requires principal_kind + principal_id for cache invalidation).

### `RBACAdminClient.TransferOwnership`

TransferOwnership atomically promotes toUserID and demotes fromUserID at the scope. A 409 {"code":"not_owner"} (caller is not the current owner) maps to an ErrorTypeConflict.

### `RBACAdminClient.TransferOwnershipInOrg`

TransferOwnershipInOrg is TransferOwnership naming the scope's organization (team scope; 0 = not sent).

### `RBACAdminClient.ListScopeRoleGrants`

ListScopeRoleGrants returns active entity-attached role grants at a scope.

### `RBACAdminClient.AttachScopeRole`

AttachScopeRole binds a role to an entity scope.

### `RBACAdminClient.DetachScopeRole`

DetachScopeRole removes one grant. Core's REST surface keys on the numeric grant id; auth deletes by public_id, so resolve the public_id through the id-filtered grant list first.

### `RBACAdminClient.ListAuditLog`

ListAuditLog reads append-only RBAC audit rows from auth.

### `RBACAdminClient.roleNamesByID`

roleNamesByID fetches the full role list once and indexes id → name so assignment / scope-grant rows keep the RoleName the legacy engine joined in SQL. Degrades to an empty map on error — name enrichment is cosmetic and must not fail the primary read.

### `coreRoleDetailFromAuth`

- `detail.PermissionIDs = uintsFromInt64s(in.DirectPermissionIDs)`: Mirror the legacy engine: Role.PermissionIDs carried the direct grants.

### `coreAssignmentFromAuth`

coreAssignmentFromAuth converts one wire assignment. Returns ok=false when the auth principal id is not numeric (cannot be represented as core uint).

## service_account_names.go

### `RBACAdminClient.AgentOrganization`

AgentOrganization reports the organization of the live agent whose backing principal is principalUserID. It reads the same directory page the name job does, starting just before the id. An unknown principal, a deleted agent or an auth build that does not report organizations answers found=false.

## signin_settings_client.go

### `SignInSettingsClient`

SignInSettingsClient is the HTTP implementation of signinsettings.Client: it reads and writes the auth service's sign-in overrides.

The overrides live in auth's own database, written through its internal API with the same service token core's other calls use, so auth needs no credential to reach core and a change is live the moment it is saved.

GET/PUT/DELETE {auth}/api/auth/internal/signin-settings (service token)

### `NewSignInSettingsClient`

NewSignInSettingsClient builds the client from core's auth settings.

### `SignInSettingsClient.Get`

Get returns the live state.

### `SignInSettingsClient.Put`

Put stores overrides for the named switches and returns the new state.

### `SignInSettingsClient.Reset`

Reset removes the named overrides, or every override when none are named.

## sso_client.go

### `SSOClient`

SSOClient reaches auth's organization single sign-on endpoints (auth domain/sso). Auth owns the connections and the Keycloak providers; core decides who may change them and which domains they may claim.

### `NewSSOClient`

NewSSOClient builds the client from the shared auth service settings.

- `httpClient: &http.Client{Timeout: 45 * time.Second},`: Saving a connection makes Keycloak fetch the provider's metadata.

### `SSOClient.Configured`

Configured reports whether auth can be reached.

### `SSOClient.Do`

Do sends one request for organizationID's connection and returns auth's status and body unchanged. suffix is appended after the organization id.

### `SSOClient.ReleaseDomain`

ReleaseDomain removes a domain from the organization's SSO connection, if it has one. Called before a domain is removed or loses verification.

- `return nil`: No auth service means no connection could hold the domain.

## team_ownership.go

### `TeamOwnershipTransferrer`

TeamOwnershipTransferrer adapts the RBAC admin client to the team domain's OwnershipTransferrer port.

Ownership is the one team membership change that cannot go through the auth-sync outbox, for two independent reasons:

- The owner floor (R8) rejects any write that would leave the scope without an owner, so demote-then-promote is refused outright.
- Auth's SyncTeamMember — the member-sync path the outbox uses — deliberately leaves a current owner untouched and returns success. Promote-then-demote through it therefore SILENTLY no-ops the demote: core records the old owner as an admin while auth still holds their owner assignment, and the team ends up with two owners in the authoritative store and one in core.

Auth's transfer-ownership endpoint performs both sides in a single transaction — promote first, then demote — which is the only ordering that satisfies the floor at every intermediate state. Same reasoning, and the same endpoint, as OrgOwnershipTransferrer.

### `TeamOwnershipTransferrer.TransferTeamOwnership`

TransferTeamOwnership moves the team-scope owner role from fromUserID to toUserID. The team's organization travels with the request: auth has no team table, and locks both members' memberships in that organization.

## user_admin_client.go

### `RBACAdminClient.SetUserDisabled`

SetUserDisabled suspends (disabled=true) or re-activates (disabled=false) a user in the auth store — the authoritative account kill switch. Suspending gates the user's API keys AND live JWT/OIDC sessions in tokevo_auth, which disabling the account in the external IdP cannot do.

POST {auth}/api/auth/internal/users/{id}/(deactivate|activate) (service token)

### `RBACAdminClient.DisabledUserIDs`

DisabledUserIDs returns, of the given user ids, the subset currently suspended. Best-effort: an unconfigured client or empty input yields an empty map (never an error), so the admin People list still renders — the credential gate is enforced independently in auth, so a display miss is never a security gap.

GET {auth}/api/auth/internal/users/disabled?ids=1,2,3 (service token)

## user_directory_client.go

user_directory_client.go — the core half of auth's internal People directory surface (auth: internal/http/user_directory_handlers.go).

Everything here is DISPLAY data for the platform console: what keys a person holds, whether a credential lease is live, which organizations auth believes they are in. None of it is an authorization input — core gates the operator on admin.users.manage before calling, and auth re-checks the service token on arrival.

Every method degrades rather than fails. An unreachable auth means the People page renders with the key and session columns unknown, which is a visibly incomplete page; a propagated error would mean no page at all, and the core-owned half (usage, activity, logins, memberships) is most of what an operator came for.

### `RBACAdminClient.UserAPIKeys`

UserAPIKeys lists the keys a user owns.

### `RBACAdminClient.UserSessions`

UserSessions lists credential leases and in-flight CLI device logins.

### `RBACAdminClient.UserOrganizations`

UserOrganizations lists auth's view of the person's memberships.

### `RBACAdminClient.DirectorySummaries`

DirectorySummaries rolls up a whole page of people in one call.

Returned keyed by numeric user id so the caller can merge without parsing; ids auth did not answer for are simply absent, which the caller renders as "no keys" rather than "unknown" — auth answering for a user at all means it looked, and a user with no keys produces zeroes.

### `RBACAdminClient.RevokeUserSessions`

RevokeUserSessions revokes every live lease the user holds and reports how many were touched. Unlike the reads, a failure here IS propagated: an operator told the console to sign someone out, and reporting success without having done it would be a lie about a security action.

### `RBACAdminClient.ResetSecondFactor`

Reports whether there was an authenticator to remove. A failure is propagated, as for RevokeUserSessions.

### `RBACAdminClient.directoryGet`

directoryGet is the shared read path: service token in, JSON out, body bounded so a misbehaving peer cannot exhaust core's memory.

### `RBACAdminClient.directoryGetLimit`

directoryGetLimit is directoryGet with an explicit body bound, for the one read whose answer scales with the number of accounts.

### `RBACAdminClient.AllDisabledUserIDs`

AllDisabledUserIDs returns every suspended account on the platform.

The People list's Enabled / Disabled filter has to narrow the candidate set BEFORE it paginates, and suspension lives in auth. The set is small by nature — a suspension is a deliberate operator action — so fetching it whole is cheaper than any per-page negotiation would be.

- `return out, fmt.Errorf("auth did not answer the complete disabled set")`: An older auth ignores ?all and answers for the (absent) id list, i.e. with an empty set. Treating that as "nobody is suspended" would silently show suspended people under the Enabled filter, so say so instead and let the caller drop the filter.

### `RBACAdminClient.PlatformRoleHolders`

PlatformRoleHolders returns every user holding a direct, unexpired platform-scope assignment of one of roles (nil: any platform role), mapped to the matching role names. The People list's Platform role filter applies this set in SQL before paginating, so unlike the display reads above an incomplete answer is an ERROR, never a degraded result: an auth that does not mark its answer complete (an older auth without the route) fails.

### `RBACAdminClient.PlatformRoleNames`

PlatformRoleNames lists the platform-scope roles in auth's catalog.
