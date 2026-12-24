# tokevo-admin/src/services

## admin-service.ts

Catalog admin: models, offerings and versioned prices

Platform settings (formerly adminConfigService) moved to the dedicated service in src/services/platform-settings-service.ts.

Organization Admin — active-org member & settings management.

Targets /v1/admin/active-org/\* (org.admin at org scope), which operates on the caller's ACTIVE organization. This is the ONLY member/settings surface: the platform-scoped singleton /v1/admin/organization/\* that used to sit beside it was retired with the Platform -> Organization wall, because it let a platform grant read and write one org's internals. A platform operator reaches an org's members by impersonating its owner.

Platform Organization Management (multi-org, platform admins only)

Claude Pool (platform admin) Mirrors services/core/internal/handlers/routing/claudepooladmin. The pool is a server-side credential source: admins register Claude setup-tokens for an organization and core serves that org's Anthropic traffic on them through the ordinary metered /v1/messages funnel. Members never see any of this.

### `userManagementService`

- `` return fetchJsonWithAuthShared<UserProfile>(`${TOKEVO_API_BASE_URL}auth/me`); ``: Shared: the shell's access check and the sidebar's admin/internal checks all ask at boot; one request answers them.
- `assignAdminRole: async (userId: string): Promise<void> => {`: Grant the user a platform-scope admin role through the centralized RBAC engine. Replaces the legacy /v1/admin/users/:id/roles/admin endpoint, which still works but writes through the same engine on the server side. Doing the swap on the client too means the People page is portable to multi-org installs where role ids differ per organization.

  Side-effect: on success, notifyAdminWriteOccurred() invalidates the admin-status Zustand store on this tab AND broadcasts to every other open tab via the localStorage `storage` event so a freshly demoted admin's UI catches up before the 15s cache TTL.
- `revokeAdminRole: async (userId: string): Promise<void> => {`: Revoke the user's platform-scope admin assignment by looking up the existing assignment id, then DELETE-ing it. The principal-kind / principal-id query params are required so the server can invalidate the right cached snapshot.

### `RBACRole`

GET /v1/admin/rbac/roles serializes core's rbac.Role struct, which has no JSON tags, so the wire shape is PascalCase (Name/ScopeKind/ID) — the same contract rbac-service.ts and the RBAC admin UI consume. Match it here; reading r.name/r.scope_kind silently finds nothing.

### `RBACAssignment`

Same PascalCase wire contract as assignAdminRole: the assignments endpoint serializes core's rbac.Assignment (no JSON tags), so match ScopeKind/RoleName/ID rather than snake_case.

### `providerManagementService`

- `if (Array.isArray(response)) {`: Backend may return plain array, transform to ListResponse format

### `modelAliasService`

modelAliasService publishes the one client-visible alias a model may carry (for example anthropic/claude-opus-5-5[1m]). The id in the path may contain slashes; the backend route is a wildcard, so it goes through unencoded.

### `providerModelService`

providerModelService reads provider_models rows and edits their display attributes. Prices and activation moved to catalogAdminService: the old PATCH refuses a change to pricing, pricing_source or active with 409, so this client never sends them.

### `modelCatalogService`

- `updateModelCatalog: async (`: Activation moved to the model lifecycle in catalogAdminService; the old PATCH refuses a change to active with 409.

### `GoLiveRefusedError`

The go-live check refused the change: a 409 whose body lists what blocks it.

### `catalogAdminService`

Every write takes a reason: it is recorded on the version written and in the audit log. Reads and writes need admin.models.manage on the platform.

- `changeLifecycle: async (`: A refused go-live throws GoLiveRefusedError with the server's blocks.
- `data: { discovered_model_id: number; active: boolean; reason: string; offering_id?: number },`: offering_id: remap that existing offering of the model (same provider) onto the discovered upstream id instead of creating one; the server keeps everything else about it, active included.
- `reorderOfferings: async (`: offeringIds: every offering of the model, first to serve first.
- `appendSellPrice: async (`: Without offeringId: the model default. With it: that offering's override.
- `data: {`: expected_open_version_id: the open version of the target the editor read (0: none open); the server refuses a mismatch with 409. expected_upstream_model_id (with offering_id only): the upstream id the offering forwarded to when the editor opened; a remap meanwhile is refused with 409.
- `closeSellOverride: async (`: expected_open_version_id: the override the dialog was opened on; the server refuses a newer one with the stale-version 409.
- `setUnlinkedOfferingPrice: async (`: The price of an offering with no model (it has no sell versions). expected_price: the price the editor opened on; the server refuses a changed one with the stale-version 409, and a remapped offering (expected_upstream_model_id) with the stale-upstream 409.
- `decideCost: async (`: accept=true lets the synced cost apply (closes the manual one); false keeps the manual cost. Both mark the change as seen. `seen` names the cost versions the admin was shown; the server answers 409 when they changed.

### `adminService`

- `checkIsAdmin: async (): Promise<boolean> => {`: Single source of truth: profile.is_admin is computed server-side by the GetMe handler from JWT realm-role + JWT custom claim + SYSTEM_ADMIN_EMAIL list + the centralized RBAC engine. The legacy `profile.role === "admin"` and `profile.roles.includes("admin")` fallbacks were removed when users.is_admin was dropped — those fields are no longer populated by /auth/me on the post-cutover backend, so checking them lets a stale frontend grant admin to someone the backend would 403.

  Only a refusal is a "no". Any other failure (offline, a restarting service) rejects, because it says nothing about the person.

### `organizationActiveService`

- `updateSettings: async (settings: {`: Partial update — omitted fields are left unchanged on the server.

### `PlatformOrganization.enabled_features`

Resolved per-org feature map (feature key -> enabled). Keys mirror the backend catalog (e.g. analytics).

### `PlatformOrganization.internal_model`

Per-org model for server-side "internal" (housekeeping) calls, e.g. the CLI session summary. A ModelCatalog public_id; empty = platform env default.

### `PlatformOrganization.owner_id`

The org's owner. Absent means the org is ORPHANED — nobody can administer it and "Impersonate owner" has no target until one is assigned.

### `ImpersonationSession`

The session an impersonation call hands back. Same shape for both doors (email-targeted and organization-owner).

### `ImpersonationSession.organization_id`

The organization this session was opened to act on. Present on the organization-owner path only: impersonation mints a session for the target USER, whose own active organization may be a different one entirely, so the entered org has to be reported separately or the caller cannot tell which one the audit row recorded.

### `OrganizationTemplate`

Built-in feature presets selectable at org creation.

### `platformOrganizationsService`

- `setOwner: async (`: Assign, transfer or recover an org's owner. The previous owner keeps their membership as an admin.
- `impersonateOwner: async (id: number): Promise<ImpersonationSession> =>`: Act as this org's owner. The one sanctioned way into an org's internals from the platform side — audited server-side, and refused with `no_owner` when the org has no owner to become.

### `ClaudePoolSettings.platform_enabled`

False when TOKEVO_CLAUDE_POOL_ENABLED is off on core; nothing can be enabled.

### `claudePoolService`

- `addCredential: async (`: The token travels once, in this request body, and is never returned.

## analytics-service.ts

### `VALUE_DOCS`

Where the analytics Value tab sends a reader who has no outcomes yet.

### `fetchBlobWithAuth`

The FOCUS export is a file, not JSON: fetch it with the app's credentials and hand the body back as a blob for the browser to save.

### `platformAnalyticsSource`

The platform level of the usage analytics API: every organization, for platform operators. This is the only cross-organization surface, and it is why the analytics page lives in this console rather than the customer app — the Platform -> Organization wall keeps platform standing out of one org's internals, but reading across all of them is exactly the platform's job.

Gate: gateway /v1/admin/analytics -> admin.workspace.manage (platform). AGGREGATES ONLY: the organization_id filter narrows to one tenant's totals and model/provider mix — one row of the by-organization directory with a trend — and the surface offers no member dimension and no raw requests. Those are a tenant's internals; an operator who needs them impersonates that organization's owner and reads its own analytics page.

The cache key carries the operator's identity so a later sign-in as somebody else on the same SPA never sees this principal's answers.

## audio-settings-service.ts

Audio — the typed surface over the speech and Realtime settings at /v1/admin/audio-settings, gated by admin.settings.manage.

The thirteen settings are also rows in Platform settings; this endpoint edits them as one form and validates a save whole, so a refused field never leaves it half-applied. Storage is shared with the generic path (same override rows, audit records and hot-reload publish), and every setting is hot: core reads it per request.

### `AudioSettingsResponse.defaults`

What "Restore defaults" returns each field to: the deployment value.

### `audioSettingsService`

- `update: async (changes: Partial<AudioSettings>): Promise<AudioSettingsResponse> => {`: Stores the given fields as admin overrides; the others are untouched. An optional model sent empty drops its override.
- `reset: async (): Promise<AudioSettingsResponse> => {`: Drops every audio override, restoring the deployment values.

## billing-admin-service.ts

The admin console's client for billing's operator surface, relayed by core under /v1/admin/billing/ops. Core holds the ops token; the console never sees it. Every mutation carries a `reason` — billing records why each operator action was taken, and core refuses a mutation without one — and core stamps `on_behalf_of` with the signed-in administrator, so nothing here sends an actor name.

### `OpsWallet.provider_customers`

One customer id per provider the wallet is bound at.

### `InboxEvent.provider_event_id`

The QUALIFIED key the replay verb takes: the bare id for Stripe, `<provider>:<id>` otherwise. `provider` names the adapter it came from.

### `Dispute.dispute_id`

The QUALIFIED key; `provider` and `provider_dispute_id` are its halves.

### `Dispute.write_off_review_amount`

Written-off credit in a debit nobody has decided yet; "0" when there is none.

### `ReconcileRequest.checkout_session_id`

The provider object an operator FOUND for a parked deposit: a hosted session for a provider that has them, or a payment intent for one that does not. At most one.

### `BillingUnavailableError`

BillingUnavailableError: this deployment ships no billing service (Tokevo Lite advertises `billing_enabled: false`), so no request was sent.

### `opsFetch`

Every billing ops request passes here: nothing is sent where billing is absent.

### `billingAdminService`

- `` report: (days?: number) => opsFetch<BillingReport>(`${OPS}/report${qs({ days })}`), ``: reads

  `count` on every list response is the size of the page returned — at most `limit` rows — not the number of matches. The pages show a CapNotice when a page is full so a capped list is never read as the whole population.
- `setActivation: (subject: string, body: ActivationChange) =>`: mutations — every one needs a reason; core names the administrator

## byok-admin-service.ts

Bring your own key (BYOK), platform side. Contract: tokevo-services/docs/reference/byok.md § "Platform console" (admin.workspace.manage). A platform admin sees which organizations route through their own provider keys, sets the per-org platform fee, the fallback switch and the allowed provider kinds. Keys are key METADATA only: the secret is write-only on the customer side and never reaches this console; `secret_hint` (e.g. `sk-ant-…4f2a`) is all there is.

The `byok` flag itself is the ordinary organization feature, toggled through platformOrganizationsService.updateFeatures.

fee_bps ↔ percent The server stores basis points (an integer, 0–10000); the console edits a percentage with at most two decimals (0–100). 1 bp = 0.01 %, so every accepted input maps to an exact integer and back.

### `BYOK_PROVIDER_KINDS`

The kinds the console offers as allow-list toggles, in display order.

### `ByokSettings.fee_bps`

Platform fee in basis points of list value on your-key requests (0–10000).

### `ByokCredential.upstream_header_names`

Names of the extra upstream headers the org configured on this key. The platform view never carries their values: those stay with the org.

### `ByokOrganizationRow.internal_value_usd`

Decimal string, USD: the org's internal price for key-served requests.

### `ByokOrganizationRow.fallback_usd`

Decimal string, USD: charged at list price after an org key failed.

### `ByokOverviewKpis.fee_revenue_usd`

Not in the contract today. Read when the server reports it; until then the overview derives what it can from the per-org fee rates.

### `unwrapData`

The contract draws these responses bare; the rest of /v1/admin wraps its answers in `{ data }`. Accept either so the console does not depend on which one the handler settles on.

### `dec`

Money stays a decimal string; a missing value reads as zero, never NaN.

### `parseSettings`

- `allow_fallback: s.allow_fallback !== false,`: The platform switch defaults on; only an explicit false turns it off.

### `byokAdminService`

- `getOrganization: async (orgId: number): Promise<ByokOrganizationDetail> =>`: Settings and key metadata for one org. Never a secret.
- `deleteCredential: async (orgId: number, credentialId: string): Promise<unknown> =>`: Remove one of the organization's stored keys; works while BYOK is off.

## capture-admin-service.ts

Data capture, platform side (tokevo-services/docs/reference/data-capture.md): an organization's capture settings, where its records go and the counters. Never a record body — member grain is the organization's own admins'.

Mirrors GET /v1/admin/organizations/:id/capture and PUT /v1/admin/organizations/:id/capture-settings.

## guardrail-admin-service.ts

Guardrails, platform side: the platform-wide enforcement lever and each organization's content-free summary (counts, the default policy's name and version, failure mode). The console never receives rule definitions, patterns or matched content — those are the organization's owners' and admins'. Switching the feature itself goes through the generic PATCH /v1/admin/organizations/:id/features path.

Mirrors GET /v1/admin/organizations/:id/guardrails, GET /v1/admin/guardrails/organizations and GET|PUT /v1/admin/guardrails/platform.

### `GuardrailOrgSummary.by_action`

Matches per action over the last 7 days.

### `GuardrailOrgSummary.by_stage`

Matches per stage (input/output), then per action.

### `parsePlatformOverview`

Normalizes the overview answer: missing lists and counters read as empty.

### `totalMatches`

Sum of a 7-day action map.

### `overviewRows`

The overview table's rows: every summary the server reported, named from the organization list when the summary carries no name, plus each live organization whose `guardrails` feature is on but which has nothing to report yet. Feature-on first, then by 7-day matches, then by name.

## model-router-service.ts

The `tokevo/auto` routing policies (core domain/routing/modelrouter): a request that names the virtual model is classified by a Jev (TypeSafe) System One model into one of the policy's tiers, cheapest first, and served by the first available model of that tier. Platform scope, admin.models.manage.

### `ModelRouterTier.strengths`

Per candidate, the kinds of work (tasks) it goes first for within this tier.

### `ModelRouterTask`

One kind of work the classifier names alongside the tier.

### `ModelRouterPolicyInput.tasks`

Empty: no kind-of-work question, and no strengths.

### `ModelRouterPolicyInput.prefer_native_api`

Try the model family of the request's API first (anthropic/\* for Messages, openai/\* for Responses).

### `ModelRouterPolicyInput.escalate_on_correction`

Start a follow-up that corrects the previous answer one tier above that answer's.

### `ModelRouterPolicyInput.sticky_min_context_tokens`

Keep a session on its model from this request size on (tokens); 0 is off.

### `ModelRouterDefaults.tasks`

The evaluated kinds of work, to start a policy's taxonomy from.

### `ModelRouterDefaults.escalate_on_correction`

What a new policy is offered; a stored policy without them has both off.

### `ModelRouterDecision.tier_rank`

Tier's position in the policy, 0 = the cheapest.

### `ModelRouterDecision.task`

The kind of work the classifier named; task_applied when it was confident enough to order the tier.

### `ModelRouterDecision.picked_by`

Why a model other than the tier's first servable one served.

### `ModelRouterDecision.correction`

The follow-up corrects an earlier answer (asked only when there are earlier prompts).

### `ModelRouterDecision.previous_model`

How the previous turn was routed: the session memory's, or the preview's stated model.

### `ModelRouterDecision.sticky`

Kept on the previous turn's model for its prompt cache.

### `ModelRouterDecision.baseline_model`

The always-strongest-tier alternative the usage row prices the request at.

### `dialect`

The API the sample arrives on; what prefer_native_api orders by.

### `previous_model`

The model that answered the earlier prompts, as a session would remember it.

### `context_tokens`

The request size to assume, for the stickiness threshold and context windows.

### `policyInput`

policyInput strips a stored policy down to the fields a save accepts.

### `draftFromDefaults`

draftFromDefaults is the starting point for a new policy.

## people-service.ts

people-service.ts — the platform People directory and the person page.

Every endpoint here is platform-admin only; the gateway gates the /v1/admin/users, /v1/admin/directory and /v1/admin/audit prefixes on admin.users.manage before a request reaches core.

Two things the shapes encode, because getting them wrong would be a lie rather than a bug:

- `keys.known` distinguishes "this person has no API keys" from "auth could not be reached". The console renders the second as a dash.
- usage figures are METERED — core's own token_usage, the billing authority. They are never blended with client-reported Insights telemetry, which counts something else.

### `PersonKeys.known`

False when auth could not be reached — render as unknown, not zero.

### `Person`

One row of the directory. A superset of the old admin user DTO.

### `Person.platform_roles`

Direct platform-scope roles from auth. null/absent when auth did not answer (render as unknown), [] when the person holds none.

### `Person.org_teams`

The person's teams in the filtered organization; only with `org_id`.

### `Person.org_disabled`

Only with `org_id`: whether the person's membership in that organization is disabled, and since when. Disabled members are listed only with `include_disabled`.

### `PersonTeamRef.path`

Root-first, "Engineering / Research".

### `OrgTeamOption`

One team of an organization, names only (the console's Team filter).

### `OrgOption`

The fields of an organization the Organization filter needs.

### `DirectoryStats.disabled`

Absent when auth could not be reached.

### `PersonSessionsResponse.cli_ephemeral`

CLI device rows are swept; an empty list is "none in flight".

### `PersonDetailResponse.login_history_from`

When login history started being kept. Absent means never.

### `PersonListParams.activity`

One of the activity filters the backend can answer exactly.

### `PersonListParams.orgId`

Organization id or public id.

### `PersonListParams.teamId`

Team id or public id; requires orgId.

### `PersonListParams.includeDescendants`

With teamId: include sub-teams.

### `PersonListParams.orgRoles`

owner, admin, billing_admin, member.

### `PersonListParams.platformRoles`

Platform role names and/or "none".

### `PersonListParams.includeDisabled`

With orgId: also list members disabled in that organization.

### `peopleService`

- `searchOrganizations: async (search: string, limit = 20): Promise<OrgOption[]> => {`: Organizations for the Organization filter, by name/slug/public id.
- `orgTeams: async (orgRef: string | number): Promise<OrgTeamOption[]> => {`: An organization's teams (names only) for the Team filter.
- `platformRoles: async (): Promise<string[]> => {`: Platform-scope role names from auth's catalog, for the Platform role filter.

## platform-settings-service.ts

Platform settings — the typed env-settings surface at /v1/admin/config. Requires the platform permission admin.settings.manage (enforced by the gateway route row and core's route middleware).

Writes are classed by the backend: reload_class "hot" applies online through the running core's configuration snapshot; "restart" is stored and applied at the next core boot (pending_restart marks the gap).

## platform-status-service.ts

Mirrors core's domain/platform/platformstatus JSON.

### `StatusSnapshot.notices`

Collection problems that weaken the whole snapshot (e.g. reports unreadable).

### `platformStatusService`

- `` publicUrl: (): string => new URL(`${TOKEVO_API_BASE_URL}v1/status`, window.location.href).toString(), ``: The public, unauthenticated summary a status site polls.

## rbac-service.ts

Centralized RBAC admin client. Wraps /v1/admin/rbac/\* and the caller-self introspection at /v1/me/permissions.

helpers for UI gates

### `RBACPermission.Name`

- `Name: string;`: canonical "{scope}.{resource}.{action}"

### `rbacService`

- `listScopeRoleGrants: (`: Scope role grants: a role attached to the platform or an organization, whose permissions every member has. New ones are refused by the server.
- `detachScopeRole: (`: The detach endpoint authorizes against the scope the grant is attached at, so the caller must name the scope it listed the grant from — org admins detaching without it are refused (platform admins may omit it).

### `snapshotCan`

snapshotCan reports whether the snapshot grants the permission at the given (scopeKind, scopeId) tuple. Mirrors snapshot.go's Can() exactly — the bucket key is "scopeKind:" for platform, "scopeKind:id" for everything else.

## sign-in-methods-service.ts

Sign-in methods — the typed surface at /v1/admin/sign-in-methods, gated by admin.settings.manage.

How people sign in is held in two services: core owns which provider buttons (Google, Microsoft) are drawn, and tokevo-auth owns the email methods and self sign-up and enforces them on every request. This endpoint hides that split: one read returns every method with whether it is on, whether the deployment can serve it, and why not; one write changes any subset of them.

Env stays the default and the deployment's configuration stays the ceiling, so a method whose Keycloak client, SMTP or secret is missing comes back `available: false` and cannot be turned on here.

### `SignInMethod.kind`

"identity_provider" is a Keycloak-brokered button; "tokevo" is served by tokevo-auth itself.

### `SignInMethod.available`

Whether the switch can be turned on here.

### `SignInMethod.reason`

What is missing, when it is not available.

### `SignInMethod.source`

"console" when an admin override is in force, "env" when the deployment's own setting is.

### `SignInMethodsResponse.auth_reachable`

False when the auth service did not answer; its methods are then shown as unavailable rather than guessed.

### `SignInMethodsResponse.hot`

A save applies without a restart.

### `SignInMethodsPatch`

A partial update: only the named switches change.

### `reset`

Removes every override, so each switch returns to the deployment's own setting.

## traffic-policy-service.ts

Traffic limits — the typed surface over INFERENCE_TRAFFIC_POLICY at /v1/admin/traffic-policy, gated by admin.settings.manage.

The same setting is reachable through the generic /v1/admin/config editor as a JSON string. This endpoint exists so the console never has to render or parse that: admission limits are a safety control, and a misplaced brace in a textarea is how rate limiting silently comes off. Everything here is numbers in named fields.

Storage is shared with the generic path, so a save here produces the same override row, the same audit record and the same hot-reload publish.

### `TRAFFIC_SCOPES`

The six scopes admission control buckets by, in the order the page shows them: broadest containment first.

### `TrafficLimit`

Zero means UNLIMITED on every dimension — that is the backend's meaning, not a UI convention, and the form labels say so.

### `TrafficEnforcement`

The per-refusal kill switches.

Named as DISABLES on purpose. These are safety controls, so the value that must never arrive by accident is "enforcement off" — and with this spelling a missing field, a default-constructed object or a truncated body all mean "enforce everything". The UI presents them as "Enforce X" switches and inverts; the wire keeps the safe default.

### `TrafficPolicyBounds.min_cooldown_seconds`

Seconds, matching the field they bound. The minimum is not zero: the router parks a refused scope for at least a second whatever it is told.

### `TrafficPolicyResponse.default`

What "restore defaults" produces; served by the backend so the console never hard-codes numbers that live in the domain.

### `TrafficPolicyResponse.source`

"admin" when an override is stored, "env" when the deployed value is in force.

### `TrafficPolicyResponse.hot`

Whether a save applies without restarting core. Read from the config registry, so the page cannot promise more than the classification gives.

### `TrafficPolicyResponse.cooldown_max_seconds`

INFERENCE_COOLDOWN_MAX in seconds: the ceiling on how long ONE upstream 429 parks a provider for every caller. Carried here rather than on its own page because an operator shortening a cooldown is almost always doing it while the stale one is holding their traffic down.

It only ever shortens — the router clamps at max_cooldown_seconds, so this moves the ceiling DOWN from the shipped value and can never raise it.

### `trafficPolicyService`

- `reset: async (): Promise<TrafficPolicyResponse> => {`: Drops BOTH admin overrides — the policy and the cooldown ceiling — restoring the deployed environment values. The page presents them as one setting, so clearing half of it would leave a stored value behind under a badge saying "Environment value".

## usage-limits-service.ts

Usage-limit policies for platform administrators (/v1/admin/usage-limits).

Usage of one organization

### `UsageLimitClampError`

Thrown when a write is rejected because a child limit exceeds a parent policy (HTTP 422 limit_exceeds_parent). Carries the per-dimension violations so forms can render inline field errors.

### `writePolicy`

- `}`: fall through to the generic error below

### `UsageLimitScopedService.allowedScopes`

Scopes this surface may create policies for.

### `platformUsageLimitService`

Platform admins: every scope, gated by admin.workspace.manage.

### `platformOrgUsageService`

Platform-admin view of a specific organization (no active-org switch needed) — backed by /v1/usage/organizations/:orgId on the internal-email platform usage surface.

## virtual-models-service.ts

Virtual models (ADR-0005): a model id that names an ordered chain of catalog models. A Messages request naming it is served by the first candidate that accepts it, falling back down the chain before anything reaches the client.

### `itemUrl`

The id contains a slash and is matched by a wildcard: each segment is encoded, the slashes are kept.
