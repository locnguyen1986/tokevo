# tokevo-web/src/components/providers

## activity-tab.tsx

### `EVENT_KEYS`

Recent events come from each key's detail; a handful of keys is the norm, and the feed stops at this many so a large fleet does not fan out.

### `ActivityTab`

The usage split by credential source, and the latest events across keys.

## add-key-sheet.tsx

### `AddKeySheet`

Add provider key: provider and secret (with a live probe that writes no usage), then which template models the key serves, then routing and the starting internal price. The wizard's state — the pasted secret included — lives inside the sheet's content and is dropped when the sheet closes.

- `return (`: The wizard mounts per opening, so a closed sheet holds no secret and the next opening starts at the first step.

### `Wizard`

- `setHeaderRows(rows);`: The probe runs with the headers, so a change asks for a new test.

## analytics-credential-source.tsx

### `AnalyticsViewSwitch`

The Analytics page's switch between the shared usage workspace and the organization's credential-source split. The workspace's own tab strip lives in @tokevo/analytics, so the split is a page-level view (`view=credential-source`) rather than a fifth workspace tab.

### `AnalyticsCredentialSource`

Credential source for the active organization over a 7 / 30 / 90-day window carried in `range`.

## byok-disabled.tsx

### `ByokDisabled`

The organization has not switched BYOK on (the feature flag, or a 403 byok_disabled).

## byok-hooks.ts

### `useByokAccess`

What the active organization's BYOK surfaces may show the caller.

Every permission is read from the ACTIVE organization's bucket (never the flattened snapshot), and every answer fails closed until both the feature map and the permission snapshot are in. The gateway re-authorizes each call.

- `canViewUsage: isOrgAdmin || canViewBilling,`: GET byok/usage answers org.admin or org.billing.view.

### `useByokLoad`

Loads `load()` whenever `key` changes (null: nothing to load) and on reload(). A response is kept WITH the key it was fetched for and shown only while that key is current, so an organization switch never displays the previous organization's answer, and a late response for an old key is dropped.

### `runKeyTest`

Runs a key's probe and reports it; the list reloads so status and last-used stay current.

### `useByokUsage`

GET byok/usage for the active organization, keyed so a switch never shows another org's split.

## byok-model.ts

Pure rules behind the Providers (BYOK) screens: provider copy, exact per-line price arithmetic, the add-key wizard's model selection and the labels every screen shares. No React here, so each rule is tested as shipped.

Exact decimal arithmetic for per-1M prices

Add-key wizard: which template models are selected

Custom mappings (a Tokevo model sent upstream under another id)

### `ADDABLE_KINDS`

Kinds a customer can add today; Google is shown as "Coming soon".

### `kindAllowed`

A kind is offered when allowed_kinds lists it, as the server decides; before settings load, every kind is.

### `SCALE_DIGITS`

Prices are decimal strings; float math would turn a 20% discount on $0.20 into 0.16000000000000003. Values are scaled to 1e-9 as BigInt instead.

### `STORED_PRICE_DIGITS`

The server stores a price as whole micro-USD per 1K tokens: $0.001 per 1M. The editor shows and accepts only what will be stored.

### `isPriceText`

A non-negative decimal with at most three fractional digits, the stored precision.

### `applyDiscount`

`value` less `bps` basis points, rounded half-up to the stored $0.001, as the server does.

### `pctToBps`

"20" → 2000, "12.5" → 1250. Null unless 0 \< pct \< 100 with ≤ 2 decimals.

### `formatPerM`

Per-1M price as the mocks read it: "$4", "$3.20", "$0.075"; "—" when absent.

### `draftPrice`

The price a draft would store, or null while the draft is not valid.

### `initialDraft`

Where the editor opens: the row's current source, discount and rates.

### `internalVsList`

Relative gap between internal cost and list value: −0.2 for 20% under list.

### `selectable`

A model the provider refused (403) cannot be enabled for this key.

### `presetSelection`

Recommended: the template's recommended models the key verifiably reaches.

### `matchingPreset`

Which preset the current selection equals, if any (drives the segmented control).

### `mappingsFor`

The create body's mappings: every template model, enabled where selected, so the key's model list keeps the unselected ones as switches to turn on later ("7 / 9 models"). A denied model is never sent enabled.

### `nextSortOrder`

Next priority for a new key: after the last existing one.

### `formatEventTime`

"Sep 27, 09:12" in the viewer's zone.

### `formatShortDate`

"Sep 22" in the viewer's zone.

### `byokDaysForRange`

The byok/usage window for an analytics range preset (the endpoint takes whole days).

### `budgetCountsModel`

Whether a budget counts requests for this model, as core decides it: a model set replaces the single `model`.

### `modelTail`

Short catalog name: "anthropic/claude-opus-5-5" → "claude-opus-5-5".

### `claudeCodeEnvLines`

Claude Code's model env lines from a template's tier defaults, in opus / sonnet / haiku order.

### `sourceRowLabel`

How a by-source row reads: who served it, and on what price basis.

### `modelFallsBack`

Whether Tokevo serves a member's request for the model while its key is down; the server decides (falls_back).

### `customMappingError`

Why a row cannot be saved, or null when it can.

### `withCustomMappings`

Custom rows over the template's: a custom row for a template model replaces it; empty rows are dropped.

## byok-surfaces.tsx

BYOK's footprint on pages it does not own: billing, budgets, the setup guide and Insights. Each renders nothing unless the active organization has `byok` on and the caller may read what it shows, so the host page is unchanged for everybody else.

### `ByokBillingSection`

Billing & credits: where key-served traffic is billed, and what reached the credit.

### `ByokBudgetsCallout`

Budgets & limits: budgets see key-served traffic at the internal price.

### `ByokSetupCards`

Setup guide: the models the organization's keys serve, and the template's Claude Code tier defaults. Model ids stay Tokevo ids, so a tool needs no change; the lines are for configuring Claude Code by hand.

### `ByokInsightsStrip`

Insights: the share of metered requests the organization's keys served. One strip above the workspace; cost there already uses the internal price for key-served requests.

## byok-ui.tsx

Presentational pieces the BYOK screens share. Colour identity is fixed on every screen: blue is "your key", the primary orange is Tokevo, amber is fallback.

### `RadioCard`

A selectable card with a radio dot; a real radio input underneath for keyboard and screen readers.

### `ModelCell`

A Tokevo model id: short name over the full catalog id, with an optional colour swatch.

### `DataTable`

Small table primitives matching the analytics tables (dense, uppercase headings).

## credential-source-panel.tsx

### `CredentialSourcePanel`

Who served the organization's requests: usage cost at the internal price for key-served requests and list price for the rest, next to the one wallet figure — "Charged by Tokevo".

### `SourceTooltip`

recharts injects active/payload/label; styled like the analytics tooltip.

## custom-mapping.tsx

A custom mapping sends a Tokevo model to an upstream id the template does not use, e.g. a pinned snapshot. The Tokevo id must exist in the catalog and belong to the key's provider; the server checks both, and these rules catch what can be caught before a request.

### `CustomMappingEditor`

The add-key wizard's custom rows.

### `AddMappingForm`

One custom row added to an existing key (key detail).

## empty-providers.tsx

### `EmptyProviders`

Providers before the first key: the promise, how it works, and where to start.

## key-detail-sheet.tsx

### `Props.rotateOnOpen`

Open the rotate dialog as soon as the key loads (the list's "Rotate key").

### `KeyDetailSheet`

One key: health, metadata, per-model switches and its event feed. Never its secret.

### `Detail`

- `const [headerRows, setHeaderRows] = useState<UpstreamHeaderRow[] | null>(null);`: The header rows being edited; null when the headers are only shown.
- `const [pending, setPending] = useState<Record<string, boolean>>({});`: Optimistic switch positions while a PUT is in flight, by model id.

## key-dialogs.tsx

### `RotateKeyDialog`

Rotate: a new secret replaces the old one and re-enables the key in one step. The pasted value lives only in this dialog's state, which unmounts (and so forgets it) when the dialog closes.

## keys-tab.tsx

### `KeysTab`

- `<div className="flex items-center justify-end gap-2" onClick={(e) => e.stopPropagation()}>`: Row actions must not also open the detail sheet.

## member-view.tsx

### `servedBy`

Where a member's request for this model is served, given the key's health and the routing choice.

### `MemberProvidersView`

Providers for a member without org.providers.manage: which models the organization's keys serve and their health. No controls, no prices.

## price-edit-dialog.tsx

### `PriceEditDialog`

Edit one model's internal price: list, an exact discount, or custom per-line rates.

### `previewQuery`

The preview query a valid draft maps to; null for list (nothing to preview) or an invalid draft.

### `useAffectedBudgets`

The organization's budgets a new internal price moves: they count this model's key-served traffic at the internal price. null when they cannot be read (no budget permission) — the preview then says nothing about budgets.

### `BulkDiscountDialog`

One discount for every model a kind's keys serve (or every kind).

## prices-tab.tsx

### `PricesTab`

Tokevo list vs the organization's internal price, per model its keys serve. Internal prices apply only to key-served traffic; they are read and written under org.models.manage.

### `downloadPriceSheet`

A CSV of the loaded price table (list vs internal, per line); built client-side from what is shown.

## providers-page.tsx

### `ProvidersPage`

Providers (BYOK): the organization's own provider keys. Holders of org.providers.manage (owners and admins) manage keys, mappings and routing; org.models.manage edits internal prices; every other member sees which models the organization's keys serve. Nothing renders until the `byok` feature resolves ON for the active organization.

## routing-card.tsx

### `RoutingCard`

What happens when the organization's key cannot serve a request. The choice is org-wide (PUT settings); the platform's own switch and fee are shown next to it because they bound what the choice can do.

## upstream-headers-editor.tsx

### `Props.hint`

Shown under the rows when they are valid.

### `UpstreamHeadersEditor`

Extra headers sent with this key on every request to the provider, such as Anthropic's anthropic-workspace-id. Configuration, not secrets: values are shown. The key and auth headers are set by Tokevo and cannot be listed.

## upstream-headers.ts

Upstream headers: extra request headers sent with an organization key on every upstream call (for example Anthropic's anthropic-workspace-id). The backend validates them (credentialsource.NormalizeUpstreamHeaders); this mirrors its rules so the form can say what is wrong before saving.

### `RESERVED`

Names Tokevo sets itself; mirrors reservedUpstreamHeaders in tokevo-services/services/core/internal/domain/routing/credentialsource/headers.go.

### `headersFromRows`

headersFromRows drops rows left entirely blank (an added row never filled).

### `upstreamHeadersError`

upstreamHeadersError is the first problem with the rows, or null.
