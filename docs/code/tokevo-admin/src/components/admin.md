# tokevo-admin/src/components/admin

## admin-settings.tsx

### `MOVED_TABS`

Legacy ?tab= bookmarks for tabs that moved to their own pages: the former "Environment Variable" tab grew into /platform-settings (typed widgets, hot reload), and the per-source "Pricing" tab was retired: sell prices and costs are versioned per model and offering in the Models area.

## audio-settings-model.ts

Audio settings — the page's pure logic (no React), tested on its own.

### `FieldMeta.models`

model fields: which catalog models fit (Realtime or transcription).

### `FieldMeta.emptyLabel`

model fields that may be empty, and what empty means.

### `Draft`

The form's values: numbers as typed strings, so a blank stays blank.

### `validateDraft`

Validates the draft against the server's bounds and options, and answers the fields that differ from what is applied.

### `describeChange`

A change shown in the confirm dialog, in display terms.

### `ModelOption.perMinute`

USD per minute of audio, at list rates; undefined when not priced.

### `AUDIO_OUT_K_PER_MINUTE`

A Realtime model speaks 20 audio tokens per second (measured 2026-11-03), so a minute of speech is 1.2 thousand audio output tokens.

### `modelOptions`

The active catalog models a model field may name: Realtime models (priced on audio output) or transcription models (priced per second).

- `const perK = line.amount_micro_usd / 1_000_000;`: µUSD per 1K → USD per minute: realtime 1.2K tokens a minute, transcription 60 seconds = 0.06K.

### `isUnservable`

True when the configured model is not an active, priced catalog model — requests would then be answered 404, so the page warns.

## audio-settings.tsx

Audio — every speech and Realtime setting on one page: the model text is read aloud with (a Realtime model; mini is the recommended default), its fallback, voice, format and retries, and the Realtime session limits. A dedicated page rather than thirteen rows in Platform settings because the model fields need the catalog beside them (which models can serve, at what price per minute), and a save is validated whole.

### `AudioSettingsForm`

- `const loadModels = useCallback(async () => {`: Apart from load(), so that a retry keeps what the operator has typed.

Initial data fetch, the console-wide idiom (no query cache in this app). Every state update inside load() happens after the first await.

### `optionsKnown`

False when the model list could not be loaded, so `options` says nothing.

## byok-overview.tsx

The platform's view of Bring your own key: which organizations route through their own provider keys, how much traffic those keys serve, what fell back to platform capacity (and was charged at list price) and what the platform fee earns. A row opens that organization's side panel on its BYOK tab, where the fallback switch and allowed kinds are edited.

Reads GET /v1/admin/byok/organizations (admin.workspace.manage).

### `feeRevenue`

The fee-revenue tile. The contract's KPIs do not carry it; when the server reports `fee_revenue_usd` it is shown as is. Otherwise the one figure that can be stated exactly is zero — when no BYOK organization carries a fee.

### `ByokOverviewPage`

- `const rows = [...data.organizations].sort(`: Busiest first; organizations with BYOK off sink to the bottom.
- `const idle = !o.byok_enabled && o.keys === 0;`: An org with the flag off and no keys has nothing to report.

## byok-panel.tsx

Bring your own key, per organization, in the org side sheet. A platform admin decides whether the org may use its own provider keys (the `byok` feature flag, same switch as the Features tab), what the platform charges on key-served requests, whether a failed key may fall back to platform capacity at list price, and which provider kinds the org may add. The keys themselves belong to the org's owner and admins in the customer app; this panel only shows their metadata and health.

Mirrors GET/PUT /v1/admin/organizations/:id/byok (tokevo-services/docs/reference/byok.md § Platform console).

### `allowedSet`

The list is read as the server reads it: exactly the kinds it names. The server refuses an empty list; switching BYOK off is how to allow none.

### `enabled`

The resolved `byok` feature flag, as the Features tab reads it.

### `ByokPanel`

- `const [deleting, setDeleting] = useState<ByokCredential | null>(null);`: The key a platform admin is about to delete (confirmation open).
- `const last = on && allowed.size === 1;`: Clearing the last kind would store an empty list, which reads as "every kind" — so the last one cannot be turned off.

## capture-panel.tsx

Data capture, per organization, in the org side sheet. A platform admin switches the `data_capture` feature (same switch as the Features tab) and can set the mode and retention; the organization's own admins choose the rest — destination bucket, images, opt-out, default tags — in the customer app. The console shows counts only: record bodies are the organization's.

Mirrors GET /v1/admin/organizations/:id/capture (tokevo-services/docs/reference/data-capture.md § Controls).

### `enabled`

The resolved `data_capture` feature flag, as the Features tab reads it.

## claude-pool-panel.tsx

The Claude Pool, per organization. This is the ONLY surface the pool has: a platform admin switches it on, picks the two policy answers, and registers setup-tokens. Members never see any of it — their `tokevo launch claude` simply gets served on the pool.

Mirrors services/core/internal/handlers/routing/claudepooladmin.

## connected-computers.tsx

Shows nothing until a computer has connected once. A failed refresh keeps the list and marks every computer offline, because an old "online" would be a claim nobody checked.

## guardrails-overview.tsx

Platform → Guardrails: the one platform-wide lever for incidents (Enforce / Flag only / Off, confirmed before it applies), the detection ruleset this deployment runs, and every organization using the feature — counts only. A row opens that organization's side panel on its Guardrails tab.

Reads GET /v1/admin/guardrails/organizations; writes PUT /v1/admin/guardrails/platform.

### `EnforcementCard`

- `{overview?.platform.updated_at && !overview.platform.updated_at.startsWith("0001-") && (`: A platform that never changed it answers the zero time.

## guardrails-panel.tsx

Guardrails, per organization, in the org side sheet. A platform admin switches the `guardrails` feature (the same switch as the Features tab) and sees counts only: the default policy's name and version, how many policies and per-key policies exist, 7-day matches by action and stage, and resolve errors. Rule definitions and matched content stay with the organization.

Mirrors GET /v1/admin/organizations/:id/guardrails.

### `enabled`

The resolved `guardrails` feature flag, as the Features tab reads it.

## model-pricing.tsx

The backend stores pricing as Lines[] in micro-USD per 1K tokens ($1 = 1_000_000 µUSD), but admins think in $ per 1M tokens. µUSD/1K → $/1M divides by 1000 (250 µUSD/1K = $0.25/1M). This page writes one kind of price only: that of an offering with no model.

### `ModelPricing`

- `const [toggling, setToggling] = useState<(ProviderModel & { offering_id: number }) | null>(null);`: An offering with no model is activated or deactivated here: it has no model page, yet inference routes it.
- `try {`: Made for the upstream id the list showed: a remap meanwhile is refused, with the reload-and-reconfirm note.
- `if (isStaleOverrideClose(err)) await loadModels(true);`: The list then shows the offering as it is now.

### `loadModels`

Resolves to the list (and so each row's current price) as fetched, or null when the read failed. quiet: keep the page (and an open editor) mounted instead of swapping in the loading or error view; the caller reports a failure.

### `reloadPrices`

The unlinked price editor's reload: it closes only once the list was fetched and still holds the edited offering, linked to no model, so the editor is reopened on that offering's current price. Otherwise it stays open with the error.

## organization-admin.tsx

### `FEATURE_LABELS`

Per-org feature catalog, mirroring the backend (services/core/internal/domain/people/organization/features.go). The always-on surfaces (Model API, API keys, usage) are intentionally absent. The backend resolves every known key to its default — on — before it answers, so the checkbox reads the resolved value and an organization narrows what it wants narrowed by storing an explicit false. `defaultEnabled: false` marks an opt-in feature, so a key an older backend does not report yet reads as off.

### `OrganizationAdmin`

OrganizationAdmin is the console's home: every tenant on the platform, one row each, with the row's actions in a menu and everything that used to open inline (features, Claude Pool, owner, usage) in a side panel. The table stays scannable at any number of organizations; the panel is where you work on one.

`initialOrgId` / `initialTab` deep-link into the panel (/organizations?org= 12&tab=byok, used by the BYOK overview); `onSheetClose` lets the route drop that link so a reload does not reopen a panel the operator closed.

- `const wantsCatalogs = inspectId != null;`: The catalog only feeds the internal-model picker in an organization's sheet, so it is read the first time a sheet opens, not on every visit to the list.
- `setImpersonated({ orgID: session.organization_id ?? o.id, orgName: o.name });`: No active-organization switch here, unlike the customer app: every route this console ships is platform scope. Report which organization the session was opened against — the server resolves it from the org's recorded owner, so it is the same value the audit row carries.

### `RowDialogs`

- `const [value, setValue] = useState(dialog?.kind === "rename" && org ? org.name : "");`: The parent keys this component on (kind, org), so a different dialog mounts fresh and the initial value is the right one without an effect.

## platform-settings.tsx

Platform Settings — typed editor over the non-sensitive, admin-manageable runtime settings core exposes at /v1/admin/config. Core rows apply to core itself: hot ones online, restart ones at the next core boot.

A bounded set of PEER rows is editable too — today the gateway's rate-limit and admission-control knobs. Core cannot see another binary's environment, so those are not written anywhere near the gateway: core stores the override, and the gateway polls for it and republishes it into its own running configuration. The edit is therefore durable at once and live within about a poll interval, on every replica. Every other peer row stays catalog metadata, and credentials and security/financial policy never appear here at all.

### `rowId`

Entry identity is the (service, config_key) pair — core rows use the legacy reader key while peer-service rows use the runtime name, and the two namespaces are only disjoint by convention. Every per-row state map keys on this, never on the bare config_key.

### `serviceName`

The tab labels carry a "(read-only)" suffix for services with nothing editable; prose wants the bare name.

### `savedMessage`

- `` return `${entry.config_key} saved — ${serviceName(entry.service)} picks it up within about a minute`; ``: A peer service pulls its overrides from core on a timer, so the write is durable immediately but the running binary is a poll behind. Saying "applied" here would have the operator watching for an effect that has not happened yet and concluding the setting does not work.

### `PlatformSettings`

- `const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);`: Opening this page directly loads no platform access, so it does so itself; with an empty permission set every operator would be refused.

### `load`

No synchronous setState before the first await: `loading` starts true, and manual retries flip it back in their event handlers.

- `const quiet = new Set<string>();`: Collapse quiet categories by default; keep overridden/pending ones open.

### `SettingsEditor`

Initial data fetch, the console-wide idiom (no query cache in this app). All state updates inside load() happen after the first await.

- `const overriddenCount = entries.filter(`: Counted per tab: an override on another service's tab is not something the number beside "N settings" can honestly claim.

### `SettingControl`

SettingControl picks the widget from the declared value type: booleans get a switch and option lists a select (both save immediately); everything else is a draft input saved explicitly.

- `<SelectValue`: A peer row with no override has no stored value — core cannot

  ```text
  read the gateway's environment — so name the catalog default
  rather than showing a bare "Select…" that reads as "unset".
  ```

## platform-status-model.ts

### `groupFeatures`

groupFeatures keeps the server's order: groups by first appearance.

## platform-status.tsx

Status — one page that says, for every feature and integration of this deployment, whether it is switched on, whether its settings are present and whether it actually works. Core builds the snapshot from the environment reports every service publishes plus live probes; nothing here is a secret.

### `PlatformStatus`

- `const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);`: Opening this page directly loads no platform access, so it does so itself.

## provider-endpoints.ts

The addresses a provider form sends. The backend uses `endpoints` whenever it is present and reads `base_url` only without it, and a provider's API key goes to whatever address is stored, so an edit sends only what the operator changed.

### `endpointsText`

The Endpoints box text for a stored provider.

### `providerAddressUpdate`

The address fields of a provider PATCH: nothing when neither box changed. The Base URL is the first endpoint, so changing it alone keeps the others.

- `const endpoints = parseEndpointsInput(form.endpoints).map(`: The box lists only addresses; a line that is still there keeps its weight and priority.
- `return baseUrl ? { base_url: baseUrl } : { error: "Enter a Base URL or at least one endpoint." };`: An emptied box means "use the Base URL".

## provider-models-management.tsx

### `ModelFormData.alias`

The one client-visible alias of the model (empty = none). Saved through the aliases API, not the provider-model PATCH, because it belongs to the model id and is shared by every provider serving it.

### `ProviderModelsManagement`

- `const [shadowedAliases, setShadowedAliases] = useState<Set<string>>(new Set());`: Model ids whose alias a synced model has since taken as its own id.
- `<div className="space-y-0.5">`: Read-only: prices and activation are set in the Models area.
- `<Dialog`: Edit Provider Model Dialog

### `loadModels`

- `const rows = await fetchAllPages(`: Every row is read, not one page: the search below covers them all.
- `try {`: Aliases are presentation data; a failure here must not hide the models.

### `handleUpdate`

- `const nextAlias = formData.alias.trim().toLowerCase();`: The model is saved at this point. The alias is a separate call, so a rejected alias (409: another model holds it, or it is a model id) must not read as "nothing was saved": say which half failed and why, and keep the dialog open so the alias can be corrected.

## providers-management.tsx

### `FILTER_PROVIDER_TYPES`

The list filter also offers the web search types so admins can find them.

### `METADATA_KEY_EMBEDDING_MODEL`

Category-specific metadata keys — must match backend provider metadata keys in tokevo-services/services/core/internal/domain/catalog/model/provider.go.

### `METADATA_KEY_SYNC_EXCLUDE`

Regular expression over listed upstream ids that every sync skips (MetadataKeySyncExcludePattern in the backend's provider.go).

### `METADATA_KEY_SYNC_KEEP`

Regular expression over offerings' upstream ids that sync never deactivates for being unlisted (MetadataKeySyncKeepUnlistedPattern).

### `ProvidersManagement`

- `const [expandedProviderIds, setExpandedProviderIds] = useState<Set<string>>(`: Expandable per-provider model list. Models are fetched lazily on first expand and cached by provider id so re-collapsing/expanding is instant.
- `<Dialog`: Create/Edit Provider Dialog
- `{editDialogOpen && providerToEdit && (`: Provider ID (read-only, only shown when editing)

### `checkWebSearchForm`

Returns false (and toasts the first problem) when the web search fields are invalid; always true for other categories.

### `handleUpdate`

- `const updateData: Parameters<typeof providerManagementService.updateProvider>[1] = {`: The type and category are fixed at creation; the backend changes neither.
- `updateData.upstream_headers = headersFromRows(formData.upstream_headers);`: The whole set is sent: the backend replaces it, and {} clears it.
- `const managed: Record<string, string> = { description: formData.description };`: The backend replaces metadata wholesale, so merge onto what is stored to keep keys this form does not manage. Blank values (a cleared pattern, an unchecked default flag) are dropped by the backend, which removes them.

### `handleCategoryChange`

- `return {`: Leaving web search: drop the web search type and its default URL so the normal vendor field starts clean.

### `handleWebSearchVendorChange`

- `web_search: {`: A new provider picks up the type's capability default (Serper starts with fetch off).

## rbac-copy.ts

Single source of truth for RBAC admin UX strings. Every new component or modified part of rbac-management.tsx that references user-facing copy MUST import from here — no inline literals.

## rbac-diagram.tsx

### `LevelLabelsOverlay`

- `const totalSpan =`: The label column is positioned absolutely inside the diagram container and does not pan/zoom with the React Flow viewport. We use the laid-out Y coordinates to size each band approximately; the height of the React Flow viewport vs. the laid-out coordinate space is unknown, so we render a simple proportional band stack at the left edge.

## rbac-management.tsx

### `RBACDiagram`

Lazy-loaded so the reactflow + elkjs bundle is fetched only when the user opens Diagram view. List/Tree modes (default) are unaffected.

### `RoleEditor`

Changes a custom role that already exists. The server refuses new roles and new inheritance, so a parent can only be removed here.

### `PermissionsTab`

- `const groupedByScopeResource = useMemo(() => {`: Group visible perms by (scope, resource) for a cleaner read.

### `PeopleTab`

- `const loadUserAccess = async (user: UserProfile) => {`: Rows are only ever shown for the person they were loaded for: they are dropped before each load, and an answer that a later load overtook is ignored.

### `PrincipalCell`

- `return (`: TODO: resolve API-key labels when the backend exposes a listing endpoint.

### `isStartingRole`

The two roles most people need; every other role is listed under Advanced.

## rbac-scope-tree.ts

### `SCOPES`

Roles are granted for the whole platform or inside one organization. Everything else (models, usage limits, members) is a resource inside an organization, not a scope.

## scope-role-grants-panel.tsx

### `ScopeRoleGrantsPanel`

The roles attached to a whole organization or to the platform: every member has their permissions. Attached roles can be detached; the server refuses new ones. Pass scopeID=null for the platform.

## sign-in-methods-model.ts

The pure half of the Sign-in methods page: turning the server's answer into an editable draft, working out what a save changes, and refusing a draft that would leave nobody able to sign in. The server enforces the same rules; repeating the lockout check here lets the page say so before the request.

### `WAYS_IN`

The four ways in. Self sign-up is a modifier, not a way in by itself.

### `ALL_SWITCHES`

Every switch the page edits, in the order the page lists them.

### `buildPatch`

The request body: only what the operator actually changed.

### `draftProblem`

Why this draft cannot be saved, or null. A method the deployment cannot serve never counts as "on", because the server would not let it be.

### `describeChanges`

A line per change, for the confirmation dialog.

### `hasConsoleOverride`

Whether any switch is currently held by a console override.

### `isRisky`

Turning one of these off ends sign-in for people who rely on it today.

## sign-in-methods.tsx

Sign-in methods — which ways people can sign in to Tokevo.

The deployment's environment decides what CAN run (Keycloak, mail delivery and signing secrets) and supplies each switch's default. This page decides what DOES run, live, without a restart. A method the deployment is not set up for says what is missing and cannot be turned on from here.

Google and Microsoft are enabled in the Keycloak realm; turning one off here hides its button, it does not disable the provider. The page cannot tell whether a provider is working, so the one thing it guards is that something stays on.

### `SignInMethods`

Initial data fetch, the console-wide idiom (no query cache in this app).

### `save`

- `await load();`: The server may have refused for a reason the page could not see; re-read so the switches show what is actually in force.

## traffic-limits-model.ts

The pure half of the traffic-limits page: turning a policy into editable text, validating it, and describing what a save would change.

It is separated from the component because this is the part that must not be wrong. These limits are the platform's admission control; a form that silently coerces a bad value into a number is how a stray keystroke removes a limit. Every rule below is tested directly.

### `DraftLimit`

A limit while it is being edited: the raw strings from the inputs, so a half-typed or emptied field stays exactly what the operator typed instead of collapsing to 0 — which would mean unlimited.

### `DraftOverride.rowId`

Stable across re-renders so React keys survive editing the scope or target; not sent to the server.

### `REFUSALS`

The three refusals a switch can suppress, in the order the page lists them: the one that comes from upstream first, then our own.

### `REFUSAL_FIELD`

Field name on the wire. The mapping is written out, but its value type is `keyof TrafficEnforcement`, so renaming a field on the wire interface fails to compile here rather than silently sending a key the server ignores.

### `DraftEnforcement`

The page edits ENFORCEMENT; the wire carries DISABLES. Kept as enforcement in the draft because that is what the operator is deciding, and inverted at exactly one place in each direction.

### `Draft.cooldownSeconds`

Raw text, for the same reason the limits are: an emptied box must stay empty rather than collapse to 0, which here means "a 429 parks nothing".

### `splitOverrideKey`

Splits a stored override key into its scope and target.

Keys are `kind:id` and the id may itself contain a colon (provider account identifiers do), so only the FIRST colon separates. A key whose kind is not one of the six buckets cannot be produced by the router and is surfaced as an organization row rather than dropped — silently discarding a stored override on load would delete it on the next save.

### `enforcementToDraft`

Builds the editable draft.

The cooldown is a SEPARATE argument because it is a separate setting (INFERENCE_COOLDOWN_MAX) that this page edits alongside the policy. It is required rather than defaulted so every call site has to say which cooldown it means — the one in force, or the shipped default.

- `out[refusal] = !(enforce?.[REFUSAL_FIELD[refusal]] ?? false);`: Absent means ENFORCED, matching the server. Reading a missing field as "off" would show admission control disabled on a deployment that has it fully on, and then save that back.

### `fieldError`

Validates one field, returning an operator-readable message or null.

Empty is an error rather than a zero: the difference between "I have not filled this in" and "I mean unlimited" is the whole point of the field.

### `cooldownError`

Validates the cooldown box against the range the ROUTER honours.

Both ends are real. The router parks a refused scope for at least a second whatever it is told, and clamps at the maximum, so a value outside the range would be saved, echoed back, and then ignored — the worst outcome for a field someone reaches for mid-incident.

### `formatCooldown`

Renders a cooldown the way an operator reads it: as a duration.

### `diffCooldown`

The cooldown line for the confirmation table, or null when it is unchanged. Kept out of diffPolicy because the cooldown is not part of the policy — it is a second setting saved in the same request.

### `looksLikeAWholeKey`

True when a target looks like a full `scope:id` key rather than a bare id. Ids may legitimately contain colons (upstream account identifiers do), so only a known scope prefix counts.

### `DraftErrors`

Field path -> message. Paths are `<scope>.<dimension>` for the scope grid and `<rowId>.<dimension>` / `<rowId>.target` for overrides.

### `ValidationResult.policy`

Present only when errors is empty.

### `ValidationResult.cooldownSeconds`

Present only when errors is empty. Seconds.

### `validateDraft`

- `` errors[`${row.rowId}.target`] = "Enter the id only, without the scope prefix"; ``: A whole key pasted into the id box would be stored as `organization:organization:42` and match nothing — the override would appear saved and do nothing at all.
- `policy.enforce = draftToEnforcement(draft.enforce);`: Always sent, never omitted: leaving it out would silently re-enable whatever the operator had switched off.

### `draftFingerprint`

A value identity for a draft, used to decide whether anything has been edited.

"Has it changed?" CANNOT be answered by diffing the parsed policies, because an invalid draft has no policy to parse: typing a bad value would then read as "no changes", the Save button would grey out, and the operator would have no way to reach the message explaining what is wrong. Comparing the raw text keeps an invalid edit visible as an edit.

Row order is not part of the identity — overrides are stored as a map, so dragging rows around changes nothing.

### `formatLimitValue`

Formats a limit value the way the page speaks about it: 0 is the absence of a limit, not the number zero.

### `diffPolicy`

Every difference between two policies, as lines an operator can read before confirming a save. Removed overrides are reported explicitly, because deleting a row raises that target's limits back to its scope default — the least obvious thing this page can do.

- `const before = enforcementToDraft(current.enforce);`: Listed FIRST in the change table. Switching enforcement off is the single most consequential thing this page does, and it must not scroll away below a list of number changes.

## traffic-limits.tsx

Traffic limits — admission control for live inference work.

This is a dedicated page rather than a row in Platform settings because the underlying setting is one JSON object, and editing admission limits as raw JSON in a textarea is how a misplaced brace takes rate limiting off across the platform. Here every limit is its own labelled numeric field, the ceilings come from the server, and a save shows exactly which numbers move before it is committed.

The one thing that must stay loud on every surface: ZERO MEANS UNLIMITED. Zero is the most likely value to be typed by accident and the only one that removes a control rather than tightening it.

The upstream 429 cooldown (INFERENCE_COOLDOWN_MAX) lives here too. It is a different setting, but it is the same decision — the limits say how much traffic a scope may have, the cooldown says how long ONE upstream refusal takes that scope out entirely — and it used to require a core restart, which meant the one number an operator wants during an incident was the one they could not reach.

### `TrafficLimits`

- `const [errors, setErrors] = useState<DraftErrors>({});`: Errors are shown only after a save is attempted. Validating while typing would put "Required" under every box the moment one is cleared to retype.

Initial data fetch, the console-wide idiom (no query cache in this app). Every state update inside load() happens after the first await.

- `const turningOff = useMemo(() => {`: Switches that this save would turn OFF. Confirming a number change and confirming "stop refusing" are not the same decision, and the dialog should not present them in the same voice.
- `const enforcementOff = useMemo(`: Read from the SAVED state, not the draft: this banner reports what is in force right now, and an unsaved switch has refused nothing yet.
- `const dirty = useMemo(`: Compared as TEXT, not as parsed policies: an invalid draft parses to nothing, so a policy-level comparison would report "no changes" and leave Save disabled with the operator unable to reach the error message.

### `fillWithDefaults`

Loads the shipped defaults into the form WITHOUT saving, so the operator sees the diff and still has to confirm. Restoring limits is as consequential as raising them — the defaults are far tighter than a tuned deployment.

## upstream-headers-editor.tsx

### `UpstreamHeadersEditor`

UpstreamHeadersEditor edits a provider's extra upstream headers as name/value rows. Values are configuration, not secrets: they are shown.

## upstream-headers.ts

Upstream headers: extra request headers sent with a provider's own key on every upstream call (for example Anthropic's anthropic-workspace-id). The backend validates them (credentialsource.NormalizeUpstreamHeaders); this mirrors its rules so the form can say what is wrong before saving.

### `RESERVED`

Names Tokevo sets itself; mirrors reservedUpstreamHeaders in tokevo-services/services/core/internal/domain/routing/credentialsource/headers.go.

### `headersFromRows`

headersFromRows drops rows left entirely blank (an added row never filled).

### `upstreamHeadersError`

upstreamHeadersError is the first problem with the rows, or null.

## usage-limits-management.tsx

### `UsageLimitsManagement`

Usage limits of the whole platform (/usage-limits). An operator chooses the organization or user of a policy explicitly; the console has no active organization to start from.

## web-search-provider.ts

Pure helpers for web search providers (category "web_search") in the admin Providers page. A web search provider is an ordinary provider row whose settings all live in string-valued metadata; the keys and vendor strings below must match the core service's provider metadata contract.

### `WEB_SEARCH_VENDORS`

- `defaultSupportsFetch: false,`: Serper's page-fetch API is unverified, so fetch starts disabled.

### `stringMetadata`

Coerces provider metadata (typed loosely in API responses) to strings.

### `webSearchMetadataFromForm`

Builds the managed web search metadata keys from the form. Keys that should be absent are sent as "" — the core service drops empty values, so an empty string removes a previously stored key when merged into an update.

### `mergeMetadata`

Overlays `updates` onto `existing`, keeping keys the form does not manage.

### `compactMetadata`

Drops empty values (what the backend would drop anyway), for create payloads.

### `isValidPricePer1k`

A per-1k USD price: non-negative decimal with at most 3 decimal places.

### `baseUrlForVendorChange`

Base URL to show after the type changes: prefill the new type's default when the field is empty or still holds another web search type's default, and keep anything the admin typed.

### `WebSearchProviderSummary`

Summary used by the provider list: type label, Exa mode and default flags.
