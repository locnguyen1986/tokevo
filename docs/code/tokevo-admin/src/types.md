# tokevo-admin/src/types

## admin.d.ts

Admin Types for User, Provider, Model, and Tool Management

Catalog admin: models, provider offerings and versioned prices. The API is /v1/admin/models/manage. Ids are numeric. Prices are the Pricing shape in micro-USD (per 1K for the per_1k_\* units, per occurrence for the flat ones); preview totals are USD decimal strings.

### `Provider.kind`

Provider kind resolved by the backend from vendor (e.g. "openai", "serper", "exa", "deepseek_search").

### `Provider.upstream_headers`

Extra headers sent with the provider's own key upstream (canonical names).

### `PriceLine`

Single line in the canonical Pricing shape returned by the backend. `amount_micro_usd` is the rate per 1K tokens in micro-USD ($1 = 1_000_000 µUSD), so $15/1M tokens = $0.015/1K = 15000 µUSD/1K.

### `ModelAlias`

One client-visible second name for a model. /v1/models lists the alias in place of the model's id; requests naming either resolve to the model and usage is recorded on the id. One alias per model, one model per alias.

### `ModelAlias.shadowed`

A synced model now uses this alias as its own id, so requests naming it reach that model and /v1/models lists this model under its id instead.

### `ProviderModel.offering_id`

The numeric id the Models area's offering routes take.

### `ProviderModel.pricing`

Canonical pricing shape from the backend: a flexible Lines[] list where each line carries a per-1K-tokens rate in micro-USD ($1 = 1_000_000 µUSD). The admin UI flattens these to per-million-token rates for editing via flattenPricing() in model-pricing.tsx.

### `ProviderModel.pricing_source`

"manual" once an admin has set the price: native sync then leaves it alone.

### `OrganizationMember.is_owner`

Marks the org's single owner. The roster row still carries role "admin" — ownership lives on the organization (owner_id) and in the RBAC owner grant, so it is reported separately. Ownership is transferred from the platform Organizations page, never by editing this row.

### `OrganizationMember.email`

Populated by the active-org members endpoint (server-side users join) so the org Members page can show people by name/email.

### `UserUsageDetail.name`

Display name: a person's, or the agent's when principal_kind is "agent" (agents have no email).

### `AdminConfigEntry`

Platform settings (admin config). Editable rows are core-owned settings persisted as admin_config overrides; read-only rows (editable=false) carry catalog metadata only — peer-service rows never claim live values.

### `CatalogPricing.lines`

null when the backend has no lines at all.

### `CatalogOffering.upstream_model_id`

What is sent upstream (provider_original_model_id).

### `CatalogOffering.eligible`

Active, not paused, on an active provider.

### `CatalogOffering.route_position`

Lowest serves first; null sorts last.

### `CatalogModelDetail.offerings`

Route order: first to serve first.

### `CatalogModelAttributes`

The editable attributes of a model. An absent field is left unchanged.

### `UpdateCatalogModelRequest.public_id`

Changeable only while the model is a draft.

### `UpdateCatalogOfferingRequest.expected_upstream_model_id`

The upstream id the confirmation was made for; the server refuses the write with 409 once the offering forwards to another one.

### `CatalogSellPriceVersion.offering_id`

null for the model default.

### `CatalogPricePreview.charged_usd`

USD decimal strings. Settled customer charges of the settled_requests that carry one.

### `CatalogPricePreview.unsettled_estimate_usd`

Recorded estimated_cost_usd of the other requests: an analytics estimate, never a charge (billing bypassed or off, shadow/free, not settled yet).

### `CatalogPricePreview.fallback_share`

Share of requests matched by model and provider name (no routing decision).

### `CatalogPricePreview.ambiguous_fallback_rows`

Requests with no routing decision whose provider serves several of the offerings at different prices. Left out of requests and every total.

### `CatalogPricePreview.voice_rows`

Realtime turns and speech requests: their token counts are not split by class, so they cannot be re-rated. Left out of requests and every total.

### `CatalogPricePreview.unrateable_rows`

Requests whose stored token counts the rater refuses (for example more 1-hour cache writes than cache writes). Left out of requests and every total.

### `CatalogPricePreview.unreported_rows`

Requests recorded without reported usage (an upstream failure): settlement charged nothing. Left out of requests and every total.

### `CatalogPricePreview.unknown_dialect_rows`

Requests whose recorded source names no billing dialect, so which counts settlement charged is unknown. Left out of requests and every total.

### `CatalogPricePreview.unrated_units`

Priced units the stored usage cannot reconstruct; the totals leave them out.

### `SeenCostVersions`

The cost versions an inbox row showed when the admin decided; null when it showed none. The server refuses the decision (409) if either has changed.

### `CatalogDiscoveredModel.missed_syncs`

Set on list rows only (mapped rows).
