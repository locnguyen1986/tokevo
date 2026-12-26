# Providers and models

What a provider is, how its models are discovered and priced, how a request picks one, and how the
request is forwarded byte-for-byte.

Paths are relative to `services/core/internal/` unless they start at `services/` or `scripts/`.

## The three entities

```
Provider (prov_…)  ──<  ProviderModel (pmdl_…)  ──>  ModelCatalog (vendor/model)
  an upstream               one model on one           the vendor-neutral
  endpoint + credential     specific provider          description of a model
```

| Entity | Package | Table | Public id |
|---|---|---|---|
| `Provider` | `domain/catalog/model/provider.go` | `providers` | `prov_` + 16 lowercase alnum |
| `ProviderModel` | `domain/catalog/model/provider_model.go` | `provider_models` | `pmdl_` + 16 lowercase alnum |
| `ModelCatalog` | `domain/catalog/model/model_catalog.go` | `model_catalogs` | no prefix: the canonical `vendor/model` key |

The GORM schemas are in `infra/database/dbschema/{provider,provider_model,model_catalog}.go`.
`ProviderModel.ModelCatalogID` is the foreign key. `ProviderModel.ModelPublicID` copies the catalog's
public id, and routing matches on it. `(provider_id, model_public_id)` is unique
(`ux_provider_model_public_id`), and so is `model_catalogs.public_id`.

### Provider

- `BaseURL` **includes the `/v1` suffix**. The router appends only a dialect suffix such as `/messages`.
- `EncryptedAPIKey` is never serialised; `APIKeyHint` holds the last four characters.
- `UpstreamHeaders` are extra plain-text headers sent with the provider's own key.
- `OrganizationID` is nullable in SQL; `0` in Go means platform-wide.

**Kinds**: `jan`, `openai`, `openrouter`, `anthropic`, `google`, `mistral`, `groq`, `cohere`,
`ollama`, `replicate`, `azure_openai`, `aws_bedrock`, `perplexity`, `togetherai`, `huggingface`,
`vercel_ai`, `deepinfra`, `custom`, `ocr`, `jev`, and the [web search](./web-search.md) kinds
`serper`, `exa` and `deepseek_search`. `ProviderKindFromVendor` also accepts aliases such as
`gemini`, `bedrock` and `typesafe`, and falls back to `custom`.

**`jev` is the one kind that is not a chat provider.** TypeSafe's Jev (<https://docs.typesafe.ai>)
answers typed `questions` (`noul`, `choice`, `score`) about a `state`. Its models are served only on
`POST /v1/systemone` ([API dialects](#api-dialects)); on a chat dialect the upstream answers 404.
Register it with `base_url` `https://api.typesafe.ai/v1` and a `Bearer` key. The constants and
defaults are in `domain/catalog/model/jev.go`.

**Categories**: `llm` (default), `ocr`, `docling` (legacy), `embedding`, `web_search`. Only `llm`
providers are probed for models.

**Metadata keys**: `image_input`, `file_attachment`, `description`, `environment`,
`auto_enable_new_models`, `tool_support`, `model`, `dimension`, `provider_tier`,
`sync_exclude_pattern`, `sync_keep_unlisted_pattern`, `manual_model_ids`. `provider_tier` (`budget`,
`standard` or `premium`; unknown values become `standard`) is a display label that routing ignores.

### ProviderModel

Holds what is specific to one provider: `ProviderOriginalModelID` (the upstream's own id, which often
differs from the canonical key), `Pricing`, `TokenLimits`, `SupportsAutoMode`,
`SupportsThinkingMode`, `DefaultConversationMode`, `ReasoningConfig`, `ProviderFlags`, order numbers
and `Active`, which decides whether the model is listed and routable.

Prices are `MicroUSD int64` per unit:

| Group | Units |
|---|---|
| Text | `per_1k_prompt_tokens`, `per_1k_completion_tokens`, `per_internal_reasoning` |
| Cache | `per_1k_cache_creation_tokens`, `per_1k_cache_creation_1h_tokens` (when absent, the 5m rate applies), `per_1k_cache_read_tokens` (when absent, the prompt rate applies; a zero line is free) |
| Per item | `per_request`, `per_image`, `per_web_search` |
| Voice | `per_1k_audio_input_tokens`, `per_1k_audio_cache_read_tokens`, `per_1k_audio_output_tokens`, `per_1k_image_input_tokens`, `per_1k_image_cache_read_tokens`, `per_1k_audio_input_seconds` (per 1,000 **seconds**; see [voice.md](./voice.md#pricing-units)) |

### ModelCatalog

The vendor-neutral description: names, `SupportedParameters`, `Architecture`, `Tags`,
`ContextLength`, `Family`, `Experimental`, and the capability booleans `SupportsImages`,
`Embeddings`, `Reasoning`, `Instruct`, `Audio`, `Video`, `Tools` and `Browser`. `supports_tools`
defaults to true, the rest to false. `experimental` is a label and limits nothing.

**`Status` is the sync guard**:

| Status | Meaning |
|---|---|
| `init` | Freshly created |
| `filled` | Filled by a provider sync; a later sync may overwrite it |
| `updated` | Edited by an administrator. **Sync never overwrites it again** |

`PATCH /v1/admin/models/catalogs/*modelPublicId` sets `updated`. A changed `model_display_name`
cascades to every `provider_model` of the catalog.

## Provider API keys

Provider secrets live in the **auth service**, not in core. `infra/auth/provider_apikey_client.go`
calls `{TOKEVO_AUTH_URL}/api/auth/internal/providers/{public_id}/api-key?org_id=…` with
`Authorization: Bearer {TOKEVO_AUTH_SERVICE_TOKEN}`. On the read path `org_id` is always
`SystemOrgID = 1`, because provider keys are global.

| `Provider.EncryptedAPIKey` | Meaning |
|---|---|
| `___auth_service_stored___` (`AuthServiceKeyMarker`) | Fetch from auth. No key there is an error |
| empty | No auth header is sent |
| anything else | Legacy local ciphertext, decrypted with `MODEL_PROVIDER_SECRET` |

`ResolveAPIKey` is the single read path. Keys are cached for **60 seconds** (at most 1024 entries)
and dropped on store and delete. Each client has its own cache, so a rotation can take up to a minute
to reach every service. `RegisterProvider` stores the key before it creates the provider row, so a
failure between the two leaves an orphan key in auth.

**An organization's own key** (BYOK) is not a `Provider` row and does not live in auth. It is stored
in core's `org_provider_credentials`, encrypted with the Claude Pool cipher, and becomes a per-request
synthetic provider after catalog resolution. See [byok.md](byok.md).

### Outbound auth header by kind

| Kind | Header |
|---|---|
| `azure_openai` | `api-key: <key>` |
| `anthropic` | `X-API-Key: <key>` and `Anthropic-Version: 2023-06-01` |
| everything else | `Authorization: Bearer <key>` |

An empty key, or `none` in any letter case, sends no header.

## Endpoints and routing

`Provider.Endpoints` is a JSONB list of `{URL, Weight, Healthy, Priority}`. `Weight` and `Priority`
are ignored. For every dialect the endpoint is:

1. `router.Pick(provider.PublicID, endpoints, sessionKey)`: session hashing when the request carries
   a session, else round-robin.
2. `provider.BaseURL`.
3. A validation error, "provider has no endpoints configured".

### Session-aware endpoint choice

Self-hosted upstreams (vLLM, SGLang) cache prompt prefixes per replica, so a request with a session is
placed by rendezvous hashing with bounded load (`infra/router/session_hash.go`).

- **Key**: `HMAC(server secret, org ‖ session)` (`domain/routing/sessionrouting`). Two organizations never
  share a placement, and every core replica ranks the endpoints the same way.
- **Session** (`handlers/inference/sessionroute`), first match: the body session (`session_id` in Claude Code's
  `metadata.user_id`, else `prompt_cache_key`); the session headers (`Session-Id` and the other
  usage-metadata spellings, then `X-Claude-Code-Session-Id`); `X-Tokevo-Launch-Id`, for routing only.
  The raw id is never logged, used as a metric label or sent upstream, and a launch id never becomes
  `client_session_id`.
- **Bounded load**: an endpoint holds at most `ceil(1.25 × (in-flight + 1) / healthy endpoints)` of
  this process's in-flight forwards to the provider. A busy session spills to its next endpoint.
- Removing an endpoint, or marking it unhealthy, moves only the sessions it owned.
- **Secret**: derived from `MODEL_PROVIDER_SECRET`. Rotating it re-places every session once: caches
  go cold and nothing fails. Core warns at boot while it is still the built-in default.

## Model discovery and sync

**Every LLM provider is probed at `GET {base_url}/models`**, whatever its kind. The answer is read as
an OpenAI-shaped `{object, data[]}`, and each entry's raw JSON is kept for the catalog and price
extractors. `POST /v1/admin/providers/:id/sync` on another category answers "provider category does
not support model sync".

- TypeSafe's `{"models":[{"name","description","release_date"}]}` is accepted too. It lists only
  aliases (`jev-latest`, `jev-preview`) without prices or limits, so `ApplyProviderKindDefaults` fills
  in the published list price, the 64k context budget and text-only modalities. Anything the upstream
  states wins. Add a pinned version such as `jev-1.13.0` by hand.
- `manual_model_ids` (comma or line separated, at most 100) names models the provider serves but does
  not list. Preview and sync add them, and use them alone when the list request answers `404`, `405`
  or `501`. Any other error is still an error.

### Sync modes

`TOKEVO_CORE_CATALOG_SYNC_MODE` sets what every sync writes: registration,
`POST /v1/admin/providers/:id/sync`, the cron, the bootstrap provider and the native refresh on a
Messages miss. It is read at startup, so a change needs a restart. The console shows it read-only; the
platform status page calls it "Discovery inbox sync". An unknown value runs as `legacy` and is logged.

| Mode | What sync writes |
|---|---|
| `legacy` (default) | Models and provider models ([legacy sync algorithm](#legacy-sync-algorithm)). A model it creates is `live`. It records no discovered rows and no `synced` cost versions, and writes a price only on a row still `synced`. After the [offerings backfill](#offerings-backfill) no row is, so upstream price changes are not picked up |
| `inbox` | The Discovery inbox (`provider_discovered_models`), `synced` cost versions and the missed-sync state of offerings. It never creates a model, publishes, activates or prices anything, never writes `provider_models.pricing` or `active`, and ignores `auto_enable_new_models`. The one offering it creates is **inactive** and unpriced, when a discovered model's normalized key exactly matches an existing model's public id and the provider has no offering of that key |

#### What an inbox sync does

1. **Records** a discovered row per listed model, with its reported price and limits. An entry the
   database cannot store (an id over 255 characters, NUL bytes, invalid UTF-8) is skipped or trimmed
   alone.
2. **Links** a new row to the provider's offering with the same upstream id. A row whose id differs
   but normalizes to a key the provider already offers stays under "new". An administrator maps it as
   a new offering or, by sending `offering_id`, as the new upstream id of the existing one. A remap
   keeps the offering's id, public route, prices, order and state.
3. **Appends a `synced` cost version** when the reported price differs from the newest one. A manual
   cost still applies and sell prices never change; the change shows under "price changed".
4. **Resets** the missed-sync count of every offering it lists and resumes one that sync paused. It
   never resumes an administrator's pause (`paused_reason = admin`).
5. **Counts misses.** A miss counts only when the sync was full, its fetch succeeded with at least one
   model, the provider is not native (Claude price feed), and no other qualifying sync counted misses
   within half of `MODEL_SYNC_INTERVAL_MINUTES`. At two misses the offering is paused with
   `paused_reason = missed_syncs` and shows under "gone". **Keep paused** makes that an
   administrator's pause.

A change here must keep these rules:

- A listing's time is when the fetch **started** (`ProviderService.ListingStart()`), so a slow old
  listing never overrides a newer one.
- Sync pauses or resumes an offering only when that leaves the key's
  [routed offering](#the-routed-offering-guard) billable. Otherwise it leaves the offering as it is,
  logs an error and raises `tokevo_catalog_last_offering_at_risk`.
- Evidence applies only while the offering still forwards the upstream id the evidence is about.

Each inbox transaction runs at READ COMMITTED with a 5 s `lock_timeout` and a 30 s
`statement_timeout`. One that runs out is rolled back (`ErrCatalogBusy`); the next sync retries.

#### Metrics

| Metric | Meaning |
|---|---|
| `tokevo_catalog_last_offering_at_risk{provider}` | Offerings sync left as they were because routing would otherwise select a missing or unbillable one. **Alert when above 0** |
| `tokevo_catalog_last_offering_gone_total` | Goes up once per such sync and offering, so it measures duration, not incidents |
| `tokevo_catalog_offering_paused_total{reason}`, `tokevo_catalog_offering_resumed_total` | Automatic pauses and resumes |
| `tokevo_catalog_inbox_rows{view}` | Rows under `new`, `price_changed` and `gone` |

Counters and gauges are per core process.

#### Switching to inbox mode

Run the [offerings backfill](#offerings-backfill) first. Then:

1. Set `TOKEVO_CORE_CATALOG_SYNC_MODE=inbox` for core and restart every replica. The first sync of
   each provider links its existing offerings to their discovered rows.
2. Run `cmd/backfill_model_offerings -reconcile`. It gives rows that legacy sync added since the
   backfill their position and versions, and sets every model's lifecycle from `active`.
3. To go back, set `legacy` and restart. Discovered rows, costs and pauses stay; legacy sync ignores
   them, and only an administrator lifts a sync pause.

### Legacy sync algorithm

`ProviderService.SyncProviderModelsWithSelection`:

1. Snapshot the keys of **all** upstream models before the selection is applied, so that syncing a
   subset is not read as deleting the rest.
2. Apply the selection, matching the upstream id, model public id or catalog public id without case. A
   non-nil empty selection selects nothing.
3. `BatchUpsertCatalogs`: skip a catalog whose `status` is `updated`, else update or create. An update
   keeps the row's id, `created_at`, `active`, `lifecycle`, `public_id`, and a `context_length` the
   upstream does not report.
4. Skip existing provider models, except that native sync refreshes their token limits, catalog link
   and display name.
5. Enable a new row only when `auto_enable_new_models` is on **and** this sync created its catalog.
6. `deactivateRemovedProviderModels` deactivates an active provider model whose upstream id (or key,
   when it has none) is absent from the step 1 snapshot.
7. Stamp only `providers.last_synced_at`, so a concurrent edit is not overwritten.

`auto_enable_new_models` defaults to **false** for registration, manual sync and the `REMOTE_LLM_*`
bootstrap provider. The default applies at creation. `PATCH /v1/admin/providers/:id` replaces the
whole metadata object, so send the other keys with it.

### Preview

`POST /v1/admin/providers/preview-models` and
`POST /v1/admin/providers/:providerPublicId/models/preview` run the same extraction and persist
**nothing**. Each row reports `already_synced`, the existing `active` state and the provider-model
public id. The first form takes the provider, API key included, from the body, so a provider can be
checked before it is created.

A model without a readable price may carry a suggestion: `reference_pricing`, with
`reference_pricing_source` `provider` (per-token prices in the provider's list, in OpenRouter's
format; `pricing_usd` is read before `pricing`) or `public_list` (the list at `TOKEVO_CORE_REFERENCE_PRICES_URL`, read at most once an hour,
for OpenAI, Anthropic, Google, Mistral, Cohere and Perplexity). No key or model id is sent to that
list. A suggestion is never saved and never bills until an administrator confirms it as a price.

`suggested` marks the models to start with: every chat model of a list with at most four, otherwise the
newest priced model of up to four families that coding tools use (`domain/catalog/model/suggested_models.go`).
`recommended` marks every current one, and `left_out` says why another is not: `not_chat`, `no_price`, `variant`
(a preview or a dated copy of a listed model), `older` (a list longer than 24 keeps the newest of each family) or `more`
(past 24, the families above come first, then the other well-known makers in turns). A model whose listed
`output_modalities` have no `text` is `not_chat`.

The customer app's `/setup` page and `tokevo admin provider add` use these calls, for callers with `admin.models.manage` in the
platform scope.

### Automatic setup

The setup page and `tokevo admin provider add --auto` run these steps after the preview
([ADR-0031](../../../docs/adr/0031-one-confirmation-sets-up-the-rest.md)). Each is safe to repeat.

| Step | Call | What it does |
|---|---|---|
| Test | `POST /v1/admin/providers/check-models` with `provider` and `model_ids`, or `/v1/admin/providers/:providerPublicId/models/check` with `model_ids` | Sends each model (30 at most) one request for up to 16 tokens, in the API format it accepts. Saves nothing |
| Save | the provider call or a sync, then `POST /v1/admin/models/manage/publish` | Adds the models that were not refused from the discovery inbox, gives each the confirmed price, and makes it live. A model that fails is named and does not stop the others |
| Fallback | `POST /v1/admin/models/routing-setup` | Creates the [model groups](#virtual-models) `tokevo/best` and `tokevo/fast` from the live models, and a first `tokevo/auto` policy when a classifier is in the catalog and no policy exists |
| Insights | `POST /v1/admin/organizations/:id/insights-setup` | Tries up to five of the cheapest live chat models until one writes, saves it as the internal model and turns on `insights`. With `summaries: true` it also turns on `insights_prompt_summaries` |

A test answers `ready`, `refused` (with the provider's status and message; anything that looks like a key is removed)
or `unknown` when the provider was busy, slow or down. The last two calls take `dry_run`. They answer `added`, `kept`
or `not_possible` with a `reason` for each part, and never change what exists.

These test requests go to the provider and may cost a few tokens there. They are not in Tokevo's usage.

## Prices and offerings

An **offering** is one provider model as the Models area (`/v1/admin/models/manage`) sees it: a model
on a provider with an order (`route_position`), a state and prices. Sell prices (a model default, with
overrides per offering) and costs (per offering: `manual`, `synced` or `legacy`) are append-only
versions.

Every catalog price write also keeps `provider_models.pricing` equal to the offering's resolved sell
price. [`PRICE_SOURCE`](#price-source-price_source) decides which of the two a request is charged from.

### Writing prices

Each provider model has a `pricing_source`, `synced` (default) or `manual`. Four writers set
`provider_models.pricing`:

| Writer | When it writes |
|---|---|
| Native sync, legacy mode | Only on a row still `synced` |
| Legacy sync of a provider that lists a price | Only on a row still `synced`. A listing without price lines writes none |
| The Models area | Writes the resolved sell price and marks the row `manual`. An override write or close, a map and an activation affect the offering they name. A model default affects offerings that inherit it and already have a price; before the switch to `offerings` it never makes an unpriced offering billable, so price that one with an override |
| [Offerings backfill](#offerings-backfill) | Marks every row of a key it processes `manual` |

`PATCH /v1/admin/models/provider-models/:providerModelPublicId` does not write a price. A different
`pricing`, or `"revert_pricing_to_synced": true` on a row that is not `synced`, is refused with 409.
No endpoint sets a row back to `synced`.

**Stale edits are refused.** These fields make a write conditional on what the caller read. A mismatch
answers 409 and writes nothing:

| Field | Compared with |
|---|---|
| `expected_open_version_id` | The open sell version of the target (`0` when none). Optional on `POST .../models/:modelId/prices`, **required** on `DELETE .../offerings/:offeringId/sell-override` |
| `expected_upstream_model_id` | The upstream id the offering forwards to |
| `expected_price` | The current price of an offering with no model |
| `seen_synced_cost_id`, `seen_effective_cost_id` | The costs the "price changed" row showed |

A write that cannot get its locks answers 409 "the catalog is busy with another change; retry".

`scripts/ops/sync-model-pricing.py` prices from the command line. It prices each offering as the
upstream model it forwards to (`upstream_model_key`), writes one override per offering and never a
model default, and skips and reports an offering whose override is open.

### Billable prices

Admission refuses a credit-authorized request whose price lacks a unit its dialect needs
(`PricesRequiredUnits`). An offering is judged for the one dialect it serves (`ServedDialect`):

| Dialect | Recognised by | Needs |
|---|---|---|
| Transcription | An id containing `whisper` or `transcribe`, or a price with `per_1k_audio_input_seconds` | `per_1k_audio_input_seconds` |
| Realtime | Any other voice model id | Prompt, completion, audio input and audio output rates |
| Images | An image category, or an id `dall-e-*` or `gpt-image-*` | `per_image` or `per_request` |
| Web tools | A web search provider | `per_web_search` or `per_request` |
| Text | Everything else | An input-token rate (prompt or cache) and a completion rate |

A price with a unit this build cannot price is not billable at all. Under `legacy` and `shadow`, an
offering without its own price is billed at the **model-wide rate** of its key (`ModelKeyRate`): per
unit, the highest amount across every active row serving the key, whatever its provider's state.

### The routed-offering guard

Admission refuses a request on an unbillable selected offering without trying a sibling, so one bad
price can take a model down. `keepRoutedBillable` therefore refuses with 409 any administrator write
after which a selected offering that was billable would be missing or unbillable.

- It covers price writes, override closes, pause, resume, activation, deactivation, map, remap,
  retirement and a draft's rename. Pausing a cheap offering can be refused because the next-cheapest
  is incomplete, even when a complete dearer one exists.
- The candidates are the eligible rows (active, not paused, on an active provider) of every live model
  serving the key, plus rows with no model (`KeyRouting`, `domain/catalog/model/key_routing.go`). A draft or
  retired model's offerings are not candidates, but an active one still counts in the model-wide rate.
- Go-live applies the same rule to every key the model's offerings serve. The message names the
  offering, its key and the missing units.
- A key that was not billable before the write is not protected. A key nothing else serves may be
  withdrawn with its model.
- Inbox sync applies the rule to its automatic pauses and resumes.

**Lock order.** Every catalog admin write and inbox model group first locks the row of its model and of
every other model serving one of its keys, in ascending id (`LockKeyModels`), then the key's offering
rows, then the providers `FOR SHARE`. A new writer must keep that order to avoid deadlocks.

### Price preview

`POST /v1/admin/models/manage/models/:modelId/prices/preview` re-rates recorded usage at the current
and the proposed price, with settlement's own rule. `charged_usd` is settled charges only;
`unsettled_estimate_usd` is an estimate that may never be charged. Rows it cannot re-rate are counted
and left out of every total:

| Count | Why |
|---|---|
| `ambiguous_fallback_rows` | The row cannot be attributed to one offering |
| `voice_rows` | Realtime and speech rows store no per-class token split |
| `unreported_rows` | The provider reported no usage |
| `unknown_dialect_rows` | The row's source names no billing dialect |
| `unrateable_rows` | The stored counts do not reconcile |

### Discovery decisions

The "price changed" view lists an offering whose newest synced cost is not acknowledged and differs
from the cost in effect. `accept: false` keeps the current cost and marks the new one as seen.
`accept: true` closes the manual cost; it and the manual cost edits answer 409 until
`PRICE_SOURCE=offerings`.

### Offerings backfill

`cmd/backfill_model_offerings` is a one-shot command that turns an existing catalog into models,
ordered offerings, and cost and sell-price versions. It does not change routing or charges.

```sh
cd tokevo-services/services/core
go run ./cmd/backfill_model_offerings -schema llm_api -dry-run   # DSN from -dsn or BACKFILL_DSN
go run ./cmd/backfill_model_offerings -schema llm_api
```

It uses one transaction per model key. A rerun writes nothing; `-reconcile` picks up rows added since.
`-dry-run` locks every model until it finishes, so model edits wait. Afterwards:

- Every priced row has a cost version, and an override where its price differs from the model default.
- The model default is the price of its first-ranked priced and routable offering. A model with priced
  offerings but no routable one gets no default and is counted in `no_routable_priced_models`; the
  seeded `tokevo-1-preview` is one.
- Rows with no model are linked to the model with their key, created when missing. A key longer than a
  model id's 64 characters stays unlinked, with a `note:` line.
- A `refused:` line names an offering whose open manual cost differs from its price. Set that cost in
  the Models area.
- Every processed row is `manual`, so native sync stops writing its price. Re-price in the Models area
  or switch to inbox mode.

### Offerings with no model

An offering with no model (`model_catalog_id` NULL) has no sell-price versions, yet inference routes
it and charges its `provider_models.pricing`. Price it with
`PUT /v1/admin/models/manage/offerings/:offeringId/price`, which requires `expected_price`, applies the
[guard](#the-routed-offering-guard) and answers 409 for an offering that has a model. The console's
**Models → Pricing** page offers this and Activate / Deactivate. Set a complete price before
activating: the guard protects only a key that was already billable.

### Price source (`PRICE_SOURCE`)

`TOKEVO_CORE_PRICE_SOURCE` sets where inference reads a price from (`domain/catalog/pricesource`). It is read
at startup, so a change needs a restart. The console shows it read-only.

| Mode | Routing | Hold | Charge | `provider_cost_usd` |
|---|---|---|---|---|
| `legacy` (default) | The lowest price line (`LegacySelect`) | The serving row's `provider_models.pricing`, else the model-wide rate of its key | The hold's snapshot | The serving row's `provider_models.pricing` |
| `shadow` | as `legacy` | as `legacy` | as `legacy` | as `legacy` |
| `offerings` | `route_position` over the priced candidates, lowest first, a missing position last; ties keep the legacy winner | The highest ceiling over every offering the router may pick, each at its own sell price and token limits | The serving offering's sell price: its override, else the model default | The serving offering's cost version: manual, else synced, else legacy |

Development and production run `legacy` and staging runs `shadow`
(`services/contract/configenv/environments/<env>/core.json`). A new Tokevo Lite install starts on
`offerings` with `CATALOG_SYNC_MODE=inbox`; see [deployment](../../../docs/deployment.md).

#### Offerings mode

- **Candidate rule.** An offering is a routing candidate only while it has an open sell version that
  prices every unit its dialect needs, and an open cost version, judged on every request
  (`pricesource.Candidate`). Any other is skipped, logged and counted in
  `tokevo_price_source_unpriced_candidates_total{mode="offerings"}`, and its priced siblings serve.
  This check, not the catalog guard, is the guarantee: provider activation, a category change and
  accepting a historical synced cost are not guarded writes.
- A key with no priced candidate is unpriced: a credit-authorized request on it answers 422. It never
  borrows the model-wide rate.
- Every request reads its candidates' versions and routing identity from the database in one
  statement, without a cache, so a committed price or remap applies to the next request everywhere.
- A price that cannot be read is a retryable error, never a fallback to the legacy price.
- The charge snapshot gains `price_ref` (`offering_id`, `sell_version_id`, `sell_override`,
  `cost_version_id`) and, when the hold was raised, `serving_amount`. Its `pricing_version` is still the
  content hash of the serving lines, which keys the settlement breaker.
- **Realtime and speech use legacy pricing in every mode**: they are selected, held, settled and costed
  from `provider_models.pricing`.

#### Shadow mode

Shadow resolves the offering versions beside the legacy price and counts every comparison in
`tokevo_price_source_shadow_total{stage, result}`, with the absolute USD difference in
`tokevo_price_source_shadow_diff_usd_total{stage}`. It admits, charges and writes nothing.

| Stage | Compares |
|---|---|
| `route` | Whether the route order would serve the same offering and upstream id |
| `hold` | The admission ceilings |
| `settle` | The observed usage at the admitted snapshot against the served offering's sell version |
| `cost` | `provider_cost_usd` against the cost version |

`result` is `match`, `differs`, `offering_unpriced`, `legacy_unpriced`, `error` (the offering side could
not be read or rated), `unavailable` (no comparison was possible) or `realtime_legacy` (never compared).

#### Preflight

Before it opens the database, boot refuses `offerings` unless `CATALOG_SYNC_MODE=inbox`. It then
refuses, naming each offering, while any routable offering lacks a model, an open sell version, an open
cost version, or a sell price with every unit its dialect needs. The offerings backfill gives priced
rows their versions; an offering with no model must be linked first. `shadow` runs the same preflight
and only logs it. `cmd/backfill_token_usage_cost` refuses to run under `offerings`.

#### Rollout and rollback

For an install that charges money, run `shadow` on staging with billing in `AUTHORITY` and
representative traffic (every routed model; chat, messages, images, transcription and realtime) for 7
days. Move on only when:

- `settle` and `cost` have no `differs` that a price change does not explain, and no
  `offering_unpriced`, `legacy_unpriced`, `error` or `unavailable`;
- `hold` has no unexplained result (a higher hold is expected where the key has a dearer sibling);
- every `route` `differs` is reviewed;
- `tokevo_price_source_unpriced_candidates_total{mode="shadow"}` is zero, or each skipped offering is
  priced or deliberately left out;
- the preflight log is clean.

Then:

1. Run section 10 of [`scripts/catalog-inventory.sql`](../../scripts/catalog-inventory.sql), which
   lists routing ties between offerings with different tariffs. Resolve each by repricing, pausing or
   deactivating one side.
2. Set `CATALOG_SYNC_MODE=inbox` and `PRICE_SOURCE=offerings` on staging, then on production.
3. To roll back, set `PRICE_SOURCE=legacy` and restart. `provider_models.pricing` is current in every
   mode.

## API dialects

Every dialect is forwarded [byte-for-byte](#byte-for-byte-forwarding) through `handlers/inference/passthrough`
and `infra/inference.ForwardPassthrough`. The first three are frozen (see [api.md](./api.md)).

| Inbound | Handler | Upstream path |
|---|---|---|
| `POST /v1/chat/completions` | `handlers/inference/chat` | `{base}/chat/completions` |
| `POST /v1/messages` | `handlers/inference/messages` | `{base}/messages` |
| `POST /v1/responses` | `handlers/inference/responses` | `{base}/responses` |
| `POST /v1/systemone` (not frozen) | `handlers/inference/systemone` | `{base}/systemone` |

No dialect is translated into another. Thinking blocks, `cache_control`, citations and tool
definitions reach the provider as declared.

`/v1/systemone` admits only a provider of kind `jev` and refuses any other with 400 before anything is
spent. A bare `jev-latest` is retried as `jev/jev-latest`. Core's own errors use the upstream's
envelope, `{"detail":{"error_type","message"}}`. There is no streaming. Its token reservation
(`SystemOneTokenReservation`) is the body's bytes, plus twice the `questions` bytes, plus 64 per
question. Under a token policy, a body without a non-empty `questions` object is refused with
`422 traffic_token_bound_required`, like an unbounded chat body.

### Rate limits

An upstream 429 reaches the caller as sent, with no retry on another provider. Two features retry
before anything is produced:

- The Claude Pool rotates across its **own** credentials on a 401, 403 or 429 (`domain/routing/claudepool`).
  The provider and model do not change.
- A virtual model, `tokevo/auto` and a request that names its own backups move to another model: see
  [fallback](#fallback).

## Model visibility

Listing and routing use separate code paths that must agree.

**Listing** (`GET /v1/models`, `ListActiveProviderByIDs`) needs an active provider, an active provider
model and, when the row has a catalog, one that is active and not deleted. The merged list and the
default chat model (`GetFirstActiveModelID`) also leave out voice-only models
(`domainmodel.IsVoiceModel`): a `per_1k_audio_output_tokens` or `per_1k_audio_input_seconds` price
line, or an id starting `gpt-realtime`, `gpt-live-`, `whisper-` or `tts-`, or containing `transcribe`,
`-tts` or `-realtime`. Such a model still routes by id and still appears in the provider-data rows.

**Routing** (`SelectProviderModelForModelPublicID`):

1. `FindActiveByModelKey(modelPublicID)` keeps active provider models and drops rows whose catalog is
   inactive or deleted (`dropUnlistedCatalogs`).
2. `filterServableProviderModels` drops a candidate whose provider is missing, deleted or inactive. The
   baseline seeds an **inactive** "Tokevo (in-house)" provider with an active `tokevo-1-preview` row as
   an editable price source, and this step keeps it from being routed.
3. The [price source](#price-source-price_source) picks one. Under `legacy` and `shadow` the lowest
   price line wins, a priced candidate beats an unpriced one, then kind `jan`, then the lowest id.
   Under `offerings` the administrators' order wins.

An inactive model answers 404 like an unknown one, for every principal. Two variants exist:
`…ForProviderOriginalModelID` matches the upstream's id. `…IncludingInactive` accepts an inactive
provider model on an active provider; only the router's policy check (`jevclassifier.Catalog`) uses it,
so a policy may name a paused model.

The billing boot check (`CheckReadiness`, `domain/usage/analytics/pricing/readiness.go`) counts the same rows
and requires each to carry a [billable price](#billable-prices), its own or the model-wide rate
([billing.md](../../../ee/docs/billing.md)). A draft's offering is hidden and never fails it.

### Model aliases

A model may carry **one** client-visible alias (`model_aliases`). It is a rename at the edge;
`model_public_id` stays the identity everywhere else.

| Surface | Behaviour |
|---|---|
| `GET /v1/models` | Lists the alias **in place of** the model id |
| `GET /v1/models` with `X-PROVIDER-DATA: true` | Keeps the canonical `id` and carries the alias in `alias`, because limits match the canonical id |
| Request resolution | Exact `model_public_id` first; the alias table only on a miss, without case. The provider receives `provider_original_model_id` either way |
| `GET /v1/models/catalogs/*modelPublicId` | Accepts the alias on a miss of the exact id |
| Usage (`token_usage.model`), credit, limits, access policies | Use the resolved `model_public_id` (`passthrough.CanonicalModelKey`) |
| Sync | Never touches the table |

Aliases exist because Claude Code sizes its context window from the model id alone:
`anthropic/claude-opus-5-5[1m]` is a 1M session, and `NormalizeModelKey` strips the brackets, so the
catalog cannot list that spelling itself.

An alias is stored trimmed and lowercase and must match
`^[a-z0-9][a-z0-9._:/-]*(\[[a-z0-9]+\])?$`. `tokevo/auto` is refused with 400. An alias equal to an
existing `model_public_id`, or used by another model, is refused with 409.

A later sync can add a model whose id equals an alias. The exact id then wins and the alias is
**shadowed**: `/v1/models` lists its target under the target's own id, core logs a warning once per
process, and `GET /v1/admin/models/aliases` returns `shadowed: true`. Change or clear the alias.

### Ids from gateways on a custom provider

A `custom` provider in front of several vendors lists ids with no owner. `NormalizeModelKey` →
`inferFromFamily` gives each one key:

- `vendor.model` (Bedrock style) becomes `vendor/model`, without a cross-region prefix (`us.`, `eu.`,
  `apac.`, `global.`, …) or `:version` suffix: `us.anthropic.claude-opus-5-5` →
  `anthropic/claude-opus-5-5`. Only the vendor prefixes in `dottedVendors` split, so `qwen2.5-7b` does
  not.
- A bare id gets its vendor by family: `deepseek-*` → `deepseek/`, `minimax-*` → `minimax/`, `kimi-*`
  and `moonshot-*` → `moonshot/`, `grok-*` → `xai/`. An id with an owner keeps it.
- OpenAI is recognised by family (`gpt`, `o1-`, `o3-`, `o4-`) and never overrides a Claude id.
- Any other id stays bare (`codex-auto-review`).

Two provider metadata keys hold case-insensitive regular expressions over upstream ids. Both are
validated on save and edited in the console's provider dialog:

| Key | Console label | Effect |
|---|---|---|
| `sync_exclude_pattern` | Skip listed models matching | Every sync skips a matching id (`ExcludeSyncedModels`); legacy sync deactivates an existing offering of it. `-(minimal\|low\|medium\|high\|xhigh)$` drops effort variants |
| `sync_keep_unlisted_pattern` | Keep offerings even when not listed | Legacy sync never deactivates, and inbox sync never counts a miss for or pauses, a matching offering (by model key when no upstream id is stored). For an upstream that serves models it does not list |

### Bare model ids

A requested id without a namespace (`gpt-6-astra`) that neither a model nor an alias carries resolves
to the one catalog id that holds it under a single namespace (`openai/gpt-6-astra`). It is the third
step, after the exact id and the alias, for chat, responses, messages, systemone, images and the model
gate. It exists because the Codex app cannot parse Tokevo's model list and sends its built-in bare ids
([the Codex app](../../../tokevo-cli/docs/codex-app.md)). `GET /v1/models` does not change, and usage
records the resolved `model_public_id`.

| Request | Catalog | Result |
|---|---|---|
| `gpt-6-astra` | `openai/gpt-6-astra` | Served as `openai/gpt-6-astra` |
| `gpt-oss` | `openai/gpt-oss` and `groq/gpt-oss`, both servable | 404: two vendors, never guessed |
| `gpt-6-astra` | `openai/gpt-6-astra`, and `azure/gpt-6-astra` under a disabled or deleted provider | Served as `openai/gpt-6-astra` |
| `tokevo-1-preview` | `tokevo-1-preview` and `acme/tokevo-1-preview` | The exact id wins |
| `acme/gpt-6-astra` | `openai/gpt-6-astra` | 404: a namespaced id is never retried under another |
| `deep` | `hf/org/deep` | 404: only one namespace segment counts |

- Only rows that could serve count (`ListActiveModelPublicIDs`, listed catalog, live provider). When
  the one vendor has no live provider, the answer is "model has no active provider".
- Rows come back in id order (`modelKeyOrder`), so a routing tie has one fixed winner, the one the
  catalog checks judge (`RoutedOffering`).
- A bare `claude-…` id counts only `anthropic/claude-…`, and a bare `jev-…` id only `jev/jev-…`. When
  Anthropic's row is missing, the Messages handler discovers Anthropic's models.
  `handlers/inference/modelgate/bare_id_families_test.go` pins the lists together.
- The exact step matches case; the alias and bare steps do not. `GPT-6-Astra` is served and
  `OpenAI/GPT-6-Astra` is not. A case variant of a catalog id without a namespace
  (`Tokevo-1-Preview`) answers 404.
- Core uses an in-memory index of catalog ids, rebuilt after a catalog write in the same process or
  after the resolution cache's 30 s TTL.
- The router's policy check skips this step: a policy stores full catalog ids only.

### Resolution cache and the model gate

Resolving a public id is cached per process for **30 s** (`domainmodel.ResolutionCache`,
`ResolutionCacheTTL`; at most 4096 entries, ids up to 512 bytes). The cache holds the servable
candidates or the kind of miss, never a failed lookup. The price choice still runs per request.

A repository write to `providers`, `provider_models`, `model_catalogs` or `model_aliases` bumps a
process-wide catalog version (`domainmodel.NoteCatalogWrite`), so the writing replica drops every entry
at once. **Other replicas keep theirs until the TTL ends**, so an admin change can take up to 30 s to
show elsewhere.

`handlers/inference/modelgate` runs this resolution for chat, messages, responses and systemone **before**
traffic-guard (`routes/v1/v1_route.go`, `generationGuards`), and the handler reuses its answer. When
nothing can serve the model (no platform candidate and, on the BYOK dialects, no stored organization
key, `orgcredential.Service.OrgHasNoKeys`), traffic-guard skips its capacity transaction and the
handler answers its usual 404. `passthrough.Forward` refuses such a request (503
`traffic_capacity_unavailable`), so it can never reach an upstream. The gate leaves to the full path
what it cannot decide cheaply: an unreadable or oversized body, no `model`, `tokevo/auto`, a failed
lookup, a `claude-*` id the Messages handler may discover, an organization with keys, or a principal
without an organization.

- An unknown-model 404 does not count toward RPM windows and writes no lease rows.
- It comes before traffic-guard's 422, 429 and 503. A body past 32 MiB still gets 413.
- `tokevo_inference_reject_total{stage="model",code="model_not_found"}` counts it.

#### Unknown-model replay

The gate records the handler's 404 by route, organization and model, and answers the next such request
from that record, before the user load and before the body is validated
(`handlers/inference/modelgate/replay.go`).

- Only an authenticated principal with an organization is replayed, never from another organization's
  record, and only while the model still does not resolve and the organization has no key.
- A record ends on a catalog-version bump and after 30 seconds. At most 2048 records are kept.
- Two refusals differ from the full path: a principal whose core user row is missing or disabled gets
  the 404 instead of 401, and a malformed body with a readable `model` gets it instead of 400.

Every unknown-model 404 is counted on `tokevo_inference_unknown_model_total{endpoint,path}` (`path` is
`handler` or `replayed`) and logged as `[inference] unknown model requested`, at most once per
credential per minute, without the body or key material.

The gateway has a per-key budget for inference 404s: `GATEWAY_NOTFOUND_LIMIT_MODE` (default `observe`)
and `GATEWAY_RL_KEY_NOTFOUND_RPM` (default 120). Observe mode only counts
`tokevo_gateway_ratelimit_events_total{dimension="key_not_found",outcome="would_block"}`. `enforce`
answers the gateway's own 429, which is not in the route's dialect.
`tokevo_gateway_request_outcome_duration_seconds{class,outcome}` lets latency panels exclude
`not_found`; `tokevo_gateway_request_duration_seconds{class}` has every request.

## Auto routing: `tokevo/auto`

`tokevo/auto` is a virtual model (`domain/routing/modelrouter`). Each request naming it is served by a real
catalog model, and the chosen id replaces the requested one before the handler resolves it
(`handlers/inference/modelroute.Resolve`; chat, messages, `count_tokens`, responses). Admission, limits, pricing,
the Claude Pool, the forward and the usage row are those of a request that named the chosen model.
Nothing is recorded under `tokevo/auto`.

### Policy

`model_router_policies` holds one platform default (`organization_id` NULL) and at most one row per
organization, which replaces the default entirely; `enabled = false` switches the model off for that
organization. Without an enabled policy, `tokevo/auto` answers 404 and is not listed.

| Field | Meaning |
|---|---|
| `tiers` | 2 to 6 tiers, **cheapest first**: `{name, description, models[]}`. The classifier judges the request against the descriptions; `models` (1 to 8 catalog ids) are candidates in preference order |
| `classifier_model` | A catalog model on a `jev` provider (default `jev/jev-latest`) |
| `min_confidence` | Below it, the classified tier moves up one step (default 0.5) |
| `classifier_timeout_ms` | 100 to 10000 (default 1500); past it the fallback tier serves |
| `fallback_tier` | Serves requests the classifier could not judge; empty = the strongest tier |
| `tasks` | 0 or 2 to 12 kinds of work `{name, description}`; `defaults.tasks` offers ten. Empty asks no task question |
| `tiers[].strengths` | Per candidate, the kinds of work it goes first for: `{"openai/gpt-6-astra": ["math", "research"]}` |
| `task_min_confidence` | Below it, the kind is recorded but does not reorder (default 0.5) |
| `prefer_native_api` | Try the family of the request's API first (default off) |
| `escalate_on_correction` | A correction of the previous answer starts one tier above the tier that gave it (default off; `defaults` offers on) |
| `escalate_on_tool_failures` | `{failures, max_turns, max_spend_share}`: [repeated tool failures](#repeated-tool-failures) move a turn up (absent = off; `defaults` offers 3, 5 and 0.25) |
| `rules` | 0 to 20 [rules](#rules), tried in order before the policy decides |
| `sticky_min_context_tokens` | From this estimate on, a new turn stays on the previous turn's model rather than move to the same or a cheaper tier (0 to 2000000; default 0 = off; `defaults` offers 20000) |

Saving checks the shape and the catalog: the classifier must be a `jev` model, and no candidate may be
one. Candidates are checked for being servable, not for speaking the request's dialect, so list models
that clients can reach on the dialects they use (for Claude Code, a Messages-speaking provider).

### Classification

One System One call (`infra/jevclassifier`) asks which tier fits. Its `state` is
`{request, earlier_requests}`: the latest **human-authored** turn (cut to 4000 characters) and up to
two before it (600 each), from `messages[]` or `input`. Tool results, assistant turns, system prompts,
images and the blocks coding agents inject (`<system-reminder>`, `<environment_context>`,
`<user_instructions>`, local-command echoes) are left out.

**Enabling a policy sends that text, and nothing else from the body, to the classifier's provider**
(TypeSafe, api.typesafe.ai). Decide whether its data handling terms
(docs.typesafe.ai/models#data-handling) are acceptable before you enable one.

- **Failure** (error, timeout, a non-200 answer) routes to the fallback tier and skips the classifier
  for that policy for 30 seconds. A caller that went away does not count. Previews always call it.
- **`count_tokens`** never calls it: it reuses a classification of the same turns, else takes the
  fallback tier.
- **Cache**: per process, by caller organization (or user and API key), policy scope, owning
  organization, revision, classifier model and extracted state. The tool-loop requests of one turn thus
  stay on one model, and two organizations never share an answer. An entry lives 15 minutes from its
  last use, at most one hour. A failed call is never cached.
- **Concurrent misses** on one replica share one call (`coalesced`), bounded by the policy's timeout
  plus 100 ms. A client that disconnects does not cancel it.
- **Cost**: the call has no usage row. Its input tokens (about 500 to 700) and latency are on the
  decision of the request that made it, so a sum counts each call once. It runs after the traffic guard
  and before admission, so a request refused for credit has still cost one.

**Kinds of work.** With `tasks`, the same call asks what kind of work is requested. At
`task_min_confidence` or more, each tier tries its candidates strong at that kind first.
`prefer_native_api` then breaks ties by the catalog id's vendor prefix: `anthropic/*` first for
Messages, `openai/*` first for Responses, nothing for Chat Completions.

**Corrections and stickiness.** When the policy uses either follow-up setting, the same call asks
whether the request corrects an earlier answer; a probability of 0.5 or more records `correction`. Each
process remembers the latest two routed turns per session: 16384 sessions in all, 1024 per
organization (or per user and API key without one), for 2 hours. The session is the client's own id
(the one in `client_session_id`), else a hash of the first human turn when it has at least 24
characters, scoped to organization, user and API key. A stronger tier still wins over stickiness, and a
correction never sticks. Another replica does not know the session, which costs a cold prompt cache.

**Continuations.** A Responses request with `previous_response_id` stays on the model that produced it
(`response_routes.model_public_id`) while the policy lists that model and it passes every check.
Otherwise only candidates on the provider holding the conversation are considered, and when it serves
none the request is routed without the pin (`continuation_unpinned`). The Conversations API's
`conversation` id is not tracked.

### Repeated tool failures

With `escalate_on_tool_failures`, each time `failures` (2 to 20) tool steps in a row have failed since the last human message,
the turn is served one tier higher (`escalation.go`, [ADR-0017](../../../docs/adr/0017-escalate-on-tool-failures.md)). The count
comes from the request body, so nothing is stored and replicas agree.

- **A step** is the tool results between two model answers. It failed when all of them failed: `is_error` on Messages; on the
  other APIs an output that starts with an error, or names a non-zero exit code in its first or last 400 characters.
- **`max_turns`** (0 to 100, 0 = no cap): once more turns than this have had such a run in the conversation, the turn stays.
- **`max_spend_share`** (0 to 1, 0 = no cap): the turn stays when moved-up requests took more than this share of the
  organization's `tokevo/auto` spend in the last 24 hours. The figure is cached for a minute and ignored below 20 requests. If it
  cannot be read, the turn stays.
- **Recorded** as the reason `tool_failures_escalated` and `tool_failures`. A turn held back has `escalation_held`: `max_turns`,
  `max_spend_share` or `spend_unknown`.
- The next human turn starts from its own tier, and stickiness does not hold it on the stronger model. Continuations and
  requests a [rule](#rules) decided do not move up.

### Rules

`rules` (`rules.go`, [ADR-0016](../../../docs/adr/0016-routing-rules.md)) send the requests they match to a tier or to models
of the policy. They are tried in order, and the first live match decides with the reason `rule`.

```json
{"name": "nightly", "mode": "canary", "percent": 10,
 "when": {"tag": ["job:*"], "max_input_tokens": 4000}, "use": {"tier": "fast"}}
```

| `when` | Matches |
|---|---|
| `team` | The key's team id |
| `tag` | A request tag (`X-Tokevo-Tag`); a trailing `*` matches any ending |
| `api` | `chat`, `messages` or `responses` |
| `tools` | Whether the body has a non-empty `tools` list |
| `min_input_tokens`, `max_input_tokens` | The estimate (body bytes / 4), both ends included |
| `tier` | The tier the policy would have started from, after escalation |
| `task` | The kind of work, at `task_min_confidence` or more |

Every field that is set must hold; one of its values is enough; none set matches every request. An unknown field is refused.

- **`use`** names a `tier`, or `models` that are in the policy's tiers. Models are tried in order, then the walk goes on from
  the first one's tier. Every candidate passes the checks below.
- **`mode`** is `on`, `shadow` (recorded, never applied) or `canary` with a `percent` of 1 to 99. The side of a canary comes
  from a hash of the rule's name and the session, so a conversation stays on it.
- **Classifier.** It is called only when a rule with `tier` or `task` is reached and its other conditions hold, or when no live
  rule matched. A classification that failed matches no `tier` and no `task`.
- **Not applied** to a continuation. A request a rule decided is neither escalated for a correction nor kept on its previous
  model.

### Candidate walk

From the chosen tier upward, then downward, the first candidate that passes every check serves:

| Rejection | When |
|---|---|
| `unavailable` | No active provider model on an active provider |
| `not_generative` | It resolves to a `jev` provider |
| `access_policy` | An enabled **block**-mode access policy on the subject's platform, org, team, user or API-key attach point refuses it. An observe-mode refusal dispatches and sets `access_policy_observed` |
| `context_window` | The estimate (body bytes / 4) exceeds `token_limits.context_length`. It is kept as a last resort (`context_window_ignored`) |
| `other_provider` | Another provider holds the continuation's conversation |

No candidate answers **403** when access policies refused every one, and **503** otherwise. A failure to
load the access policies also refuses. Only this walk reads access policies; direct model requests do
not. Access policies and routing policies are cached per process for 15 seconds; a routing policy saved
through the admin API applies at once on that replica. Provider and model state follows the
[30 s resolution cache](#resolution-cache-and-the-model-gate).

| Reason | Tier used |
|---|---|
| `classified` | The classifier's choice, at or above the floor |
| `low_confidence_escalated` | One tier above the classifier's choice |
| `classifier_failed` | The fallback tier |
| `no_request_text` | The fallback tier (no human text in the body) |
| `classifier_skipped` | The fallback tier (`count_tokens` with no earlier classification) |
| `continuation` | The model that produced the previous response |
| `correction_escalated` | One tier above the tier that gave the corrected answer |
| `tool_failures_escalated` | One tier higher for each run of failed tool steps in the turn |
| `rule` | The tier or models of the first live [rule](#rules) that matched |

### Record

The decision is `token_usage.routing_decision.model_route`:

| Group | Fields |
|---|---|
| Choice | `requested`, `model`, `fallback_from`, `tier`, `tier_rank` (0 = cheapest), `classified_tier`, `reason`, `confidence`, `probabilities`, `rejected` (at most 16), `picked_by` (`strength` or `native_api`, when a preference changed the order) |
| Classifier | `classifier`, `classifier_version`, `classifier_latency_ms`, `classifier_input_tokens`, `classifier_error`, `cached`, `coalesced` |
| Policy | `policy_scope`, `policy_version` |
| Task and follow-up | `task`, `task_confidence`, `task_applied`, `correction`, `correction_probability`, `previous_model`, `previous_tier`, `previous_tier_rank`, `sticky` (set only where it changed the model) |
| Rules | `rule` and `rule_mode` (`on` or `canary`), the rule that decided; `rule_trials`, at most 4 that matched without deciding: `rule`, `outcome` (`shadow` or `control`), `model`, `tier`, and `cost_usd`, the request's tokens at that model's catalog price |
| Tool failures | `tool_failures`, `escalation_held` |
| Baseline | `baseline_model`, the model the request would have run on in the strongest tier, and `baseline_cost_usd` |

`baseline_cost_usd` prices the request's own tokens at the baseline when it has a catalog price
(`tokenusage/route_baseline.go`, `billingsettle/route_baseline.go`). It is left out for a
`byok_internal` row, a shadow observation, a release and a capture capped at its ceiling.

When the chosen model fails before it answers, up to two alternates from the same walk are tried
([fallback](#fallback)). The row of the model that answered names the others in `fallback_from`.

`/v1/usage/*/requests` rows carry a `model_route` summary and accept `routed=true`, `route_tier` and
`route_reason` filters. The response carries `X-Tokevo-Routed-Model: <chosen id>`.

### Routing report

`GET <analytics surface>/routing` serves every surface (`me`, team, org member, org admin, platform)
with windows up to 92 days and `granularity=hour|day` (`tokenusagerepo/routing_insights.go`, domain
`routinginsights`):

| Section | What it says |
|---|---|
| `totals`, `series` | Routed requests (an attempt a fallback abandoned is not one), spend, savings (`baseline_cost_usd − baseline_spend_usd` over the `baseline_requests` with both prices), errors, escalations and fallbacks |
| `totals.classifier` | Calls, input tokens, latency, cost (null when unpriced), and fallback, reused and escalated shares |
| `by_tier`, `by_model` | The same metrics per tier and served model (top 25; the rest in `model_remainder`) |
| `reasons`, `confidence`, `rejections`, `policies`, `picked_by` | Why models were chosen or passed over, and under which policy revision |
| `totals.tool_failures` | Requests moved up for failing tools, their spend and share of it, and requests a limit held back |
| `by_rule` | Per rule and outcome (`on`, `canary`, `control`, `shadow`): requests, spend and errors, and for the last two what the priced requests cost (`priced_spend_usd`) and would have cost on the rule's model (`rule_cost_usd`) |
| `by_task`, `task_models` | Per kind of work (`""` = none), and per kind and model: the evidence for setting strengths |
| `totals.sessions`, `by_previous_tier`, `by_previous_model` | Corrections, charged to the route that answered the turn before, and `sticky` requests |
| `recent_corrections` | The 20 latest corrected follow-ups; only on `me` and org admin, `null` elsewhere |

Savings are a list-price estimate for the same tokens. The customer app shows the report as
**Analytics › Auto routing** (Advanced); the console shows it on **Models › Auto router** and in **Usage
analytics**. There is no learned model and no USD ceiling per policy.

### Suggestions

`GET /v1/admin/models/router/suggestions` (`domain/routing/routeadvice`, [ADR-0021](../../../docs/adr/0021-routing-suggestions.md))
answers the changes to a policy that the evidence supports. It reads the routing report since the policy last changed, at most 28
days back, and the newest saved [evaluation](#evaluations) of each test set, at most 20 and 90 days old.

| `kind` | Change | Needs |
|---|---|---|
| `strength` | A candidate goes first in its tier for a kind of work | It wins the paired test cases (at least 10; exact sign test, 1%), or passes as many of at least 20 for 20% less |
| `try_cheaper` | A shadow rule that sends a kind of work one tier lower | The lower tier's first model passes as many of at least 20 cases of that tier and kind, for 20% less. Platform policy only: evaluations are classified by it |
| `start_canary` | A shadow rule becomes a 10% canary | At least 100 priced requests that would have cost 20% less |
| `back_to_shadow` | A canary goes back to shadow | At least 50 requests on each side, and an error rate whose 95% interval lies above the control's |
| `reorder` | Another candidate comes first in its tier | At least 50 follow-ups after each, and a correction rate whose 95% interval lies above the other's |

Each entry carries `evidence`, an optional `caution` and `policy`, the whole policy with that one change. To accept it, send that
policy to the `PUT` below, or use **Review** on **Models › Auto router**. Nothing is stored or applied by the request.

## Virtual models

A virtual model is a platform-wide id, for example `acme/high`, that names an ordered chain of catalog
models ([ADR-0005](../../../docs/adr/0005-virtual-models-fallback.md)). A platform admin manages them on
**Models › Virtual models** or at `/v1/admin/models/virtual`.

| Field | Meaning |
|---|---|
| `id` | Lowercase with a namespace. It cannot be a catalog model id, an alias or `tokevo/auto`, and it cannot change |
| `candidates` | 1 to 8 catalog model ids in fallback order, never another virtual model |
| `fallback_on` | Upstream statuses that move to the next candidate. Allowed: 401, 403, 404, 429, 500, 502, 503, 504, 529. Default: 429, 500, 502, 503, 504, 529 |
| `max_attempts` | Candidates one request tries, 1 to 8. Default: the chain length |
| `judge` | A catalog model id. Set, it makes this a [fusion model](#fusion) with 2 to 4 `candidates`; `fallback_on` and `max_attempts` are then unused |
| `enabled` | Off answers 404, like an unknown model |

A request that names it is served by the first candidate that answers: see [fallback](#fallback).

- `/v1/models` lists an enabled virtual model when a candidate is listed for the caller, with the
  smallest context window and completion cap among its candidates.
- Each replica refreshes its snapshot every 30 seconds and after its own writes. A failed refresh keeps
  the last one.

### Fusion

With a `judge`, every candidate answers and the judge writes the reply ([ADR-0022](../../../docs/adr/0022-fusion-models.md),
`handlers/inference/fusion`).

1. Each candidate gets the request at the same time, with its own `model` and without `stream`, `stream_options` and `n`.
2. The judge gets the request with its own `model` and one more user message: the answers, numbered, each cut at 64 KiB. A tool
   call in an answer is written out as text. The judge's reply goes to the client as it comes, streamed when asked.
3. Each of these passes admission, limits, guardrails, capture and usage recording as a request of its own. The usage row holds
   `routing_decision.fusion`: `id`, `model`, `part` (`panel` or `judge`) and `of`, the number of requests. The request lists return
   it as `fusion`. With no `X-Client-Request-Id` of the caller's own, the parts carry the fusion id there, so
   `GET /v1/generations?client_request_id=` lists their charges.

- The response carries `X-Tokevo-Fusion-Id`, `X-Tokevo-Fusion-Answers` (such as `2/3`), `X-Tokevo-Virtual-Model` and
  `X-Tokevo-Routed-Model`, the judge. `X-Tokevo-Execution-Id` is the judge's request.
- A candidate that fails, answers nothing or takes more than 4 minutes is left out. With no answer at all the client gets the first
  failure, and the judge is not asked.
- `X-Tokevo-Fallback-Models` and `Idempotency-Key` are not passed on to the parts.
- 400: `previous_response_id`, `conversation`, `background: true`, or a conversation that ends with an assistant message.
- `count_tokens` counts for the judge. `/v1/models` lists the model when the judge and a candidate are listed.

## Fallback

One loop serves `/v1/messages`, `/v1/chat/completions` and `/v1/responses`
(`handlers/inference/modelroute/chain.go`, [ADR-0015](../../../docs/adr/0015-fallback-for-any-request.md)).

| The request names | Models tried | Statuses that move on |
|---|---|---|
| A [virtual model](#virtual-models) | Its servable candidates, up to `max_attempts` | Its `fallback_on` |
| `tokevo/auto` | The routed model and up to two alternates | 429, 500, 502, 503, 504, 529 |
| A model, with `X-Tokevo-Fallback-Models: a, b` | That model, then the header's (at most 4, 1024 characters; more answers 400) | The same |
| A model, without the header | That model only | None |

1. A model with no active offering is skipped without an attempt. The model a request names itself is not
   skipped: an unknown one answers 404.
2. Each attempt is its own request, with its own admission, price, limit reservation, capacity lease and
   Claude Pool session. Only the `model` value differs.
3. A status that moves on, received before core commits the response, abandons the attempt
   (`passthrough.Admission.AbandonOnRejection`). A transport failure counts as 502. The Claude Pool rotates
   its accounts first. A usage limit that refuses the model at admission moves on too.
4. An abandoned attempt is recorded as a failed request (its status, no tokens,
   `error_class = fallback`), its hold is released and nothing is charged (`RecordAbandoned`).
5. The last model's answer reaches the client as sent. Nothing is retried once the response has started.

- The response carries `X-Tokevo-Routed-Model` and `X-Tokevo-Fallback-Attempts`, and
  `X-Tokevo-Virtual-Model` for a virtual model. Usage, price and limits are the serving model's.
- The header is ignored for a virtual model and for `tokevo/auto`, and is never sent to a provider.
- `count_tokens` and a Responses request that continues a stored conversation (`previous_response_id`,
  `conversation`) use one model.
- An organization's own key is tried for each model as for a direct request, except for a virtual model on
  `/v1/messages`, which uses Tokevo's providers only.
- Dialects are not translated, so every model must accept the request's API. A fallback misses the
  provider's prompt cache for that turn.

## Public endpoints

### `GET /v1/models`

Listed rows follow [model visibility](#model-visibility). `PATCH` on a catalog with `active: false`
hides its models without changing the provider models; only `bulk-toggle` changes those.

| Header | Shape |
|---|---|
| `X-PROVIDER-DATA: true` | One row per provider model, plus `provider_id`, `provider_vendor`, `provider_name` |
| anything else | One row per merged canonical model |

A row has `id` (the canonical key), `object: "model"`, `created`, `owned_by` (the provider's display
name), `model_display_name`, `category`, `category_order_number` and `model_order_number` (`0` sorts
last). These keys appear when the catalog knows them:

| Key | What |
|---|---|
| `pricing` | Decimal strings. Per token: `prompt`, `completion`, `input_cache_read`, `input_cache_write`. Per unit: `request`, `image`, `web_search`, `internal_reasoning`. Also `currency`, and `per_million_tokens` with the token prices per million |
| `context_length`, `max_completion_tokens` | From the provider model's token limits |
| `max_input_tokens` | Equal to `context_length`, the name Anthropic clients read: Claude Desktop offers a 1M context only when it is at least 1,000,000 |
| `capabilities` | `thinking_mode`, `auto_mode`, `reasoning_efforts`, `vision`, `tools`, `reasoning`; each omitted when false |
| `architecture` | `input_modalities`, `output_modalities` in OpenRouter's shape: the declared input list plus what the Vision, Audio and Video flags imply. `text` is assumed only when nothing is declared. OpenCode refuses image input without `image` here |

An empty catalog answers **200 with an empty list**, because OpenAI clients treat 404 as a hard failure.
With an enabled [auto-routing](#auto-routing-tokevoauto) policy, both shapes end with a `tokevo/auto` row
("Tokevo Auto", owner "Tokevo") that has the smallest limits among the policy's candidates and no
`pricing`.

### `GET /v1/models/catalogs/*modelPublicId`

The parameter is a wildcard, so ids with `/` work. It answers 404 for a catalog `/v1/models` would not
list. When the catalog has no `context_length`, the answer carries the **smallest**
`token_limits.context_length` among the serving provider models. The admin route
`GET /v1/admin/models/catalogs/*modelPublicId` returns the stored value and includes inactive catalogs.

### `GET /v1/models/providers`

All active providers, as a **bare JSON array** (the swagger annotation shows a `{object, data}` wrapper
that is not there). Each entry has `base_url`, `endpoints` and the full `metadata` map.

## Admin endpoints

The path list is in [api.md](./api.md). Behaviour worth knowing:

| Endpoint | Notes |
|---|---|
| `GET /v1/admin/models/catalogs` | `{data, total, limit}`; filters `status`, `is_moderated`, `active`, `supports_*`, `family` |
| `POST /v1/admin/models/catalogs/bulk-toggle` | Toggles **provider models** by catalog. Empty `catalog_ids` means all; `except_models` holds at most 1000 |
| `GET /v1/admin/models/provider-models` | Filters `provider_id`, `model_key`, `active`, `supports_images`, `search` |
| `POST /v1/admin/models/provider-models/bulk-toggle` | `{enable, provider_id?, except_models[]}` |
| `GET /v1/admin/models/aliases` | `{data[], total}`, with `shadowed` |
| `PUT` / `DELETE /v1/admin/models/aliases/*modelPublicId` | `{alias}` publishes or replaces the one alias: 400 bad shape, 404 unknown model, 409 collision. `DELETE` answers 204, or 404 without an alias |
| `GET` / `POST /v1/admin/models/virtual` | List or create a [virtual model](#virtual-models): 400 invalid, 409 id collision |
| `GET` / `PUT` / `DELETE /v1/admin/models/virtual/*virtualModelId` | `PUT` replaces everything but the id |
| `GET /v1/admin/providers` | Adds `model_count` and `model_active_count`; `?search=` is free text |
| `POST /v1/admin/providers` | Rejects a duplicate vendor unless the existing provider's kind is `custom`. `selected_model_ids: []` skips sync |
| `GET /v1/admin/models/router` | `{defaults, platform, organizations[]}` |
| `PUT /v1/admin/models/router/platform` | Creates or replaces the platform default; 400 names the invalid field or missing model |
| `PUT` / `DELETE /v1/admin/models/router/organizations/:organizationId` | One organization's policy; 404 for an unknown organization or a missing override |
| `POST /v1/admin/models/router/preview` | `{prompt, earlier_prompts?, organization_id?, policy?, dialect?, previous_model?, context_tokens?}` returns the decision, classifier call included, without forwarding, caching or session memory. `policy` previews a draft |
| `GET /v1/admin/models/router/suggestions` | The [changes the evidence supports](#suggestions) for the platform policy, or for `?organization_id=`; 404 without such a policy |
| `GET` / `POST /v1/admin/models/evals` | Newest saved [evaluations](#evaluations) without case results (`?name=`, `?limit=` up to 200), or save one |
| `GET` / `DELETE /v1/admin/models/evals/:evalId` | One run with every case; 404 for an unknown run |
| `GET /v1/admin/models/computers`, `DELETE /v1/admin/models/computers/:computerId` | The [connected computers](connected-computers.md), or disconnect one |

## Evaluations

`tokevo admin eval <file>` sends each case of a test set to each candidate through `POST /v1/chat/completions`, as the signed-in
administrator, and checks the answers ([ADR-0019](../../../docs/adr/0019-evals-are-ordinary-requests.md)). Every request carries one tag,
`eval:<run>`, so usage can be filtered to the run. The cost of each answer is read back from usage by execution id.

`--save` posts the run to `/v1/admin/models/evals` with `admin.models.manage`. The server:

- recounts `passed`, `failed`, `errors`, `unpriced`, `cost_usd` and `median_ms` of each candidate from the case results;
- refuses more than 500 cases or 8 candidates, a case without one outcome per candidate, and a negative cost;
- keeps case names, the classifier's tier and kind of work, outcomes and the name of the failed check, never prompts or answers.

`set_digest` is the SHA-256 of the test set without its model list. Runs with the same digest can be compared.

## Byte-for-byte forwarding

Every request on the frozen dialects has its body forwarded **byte-for-byte**, with no per-provider
switch. `RewriteBody` makes only two edits: the provider's own model id, and
`stream_options.include_usage` on a streaming Chat Completions body. The one other edit is an
organization's guardrail mask or cloak, which replaces whole JSON string values
([guardrails](./guardrails.md#on-the-request-path)).

- `model`, `stream` and `stream_options` are read as a provider reads them: exact names, escapes
  decoded, last repeated key wins. A top-level key that differs only in letter case (`Model`) is refused
  with 400, because providers disagree on it. Nested keys mean nothing.
- Every top-level `model` is replaced, and usage is requested when any `stream` is `true`.
- A metered Chat Completions body whose `stream` is neither a boolean nor `null` is refused with 400,
  because its usage might not be reported.

The code is `handlers/inference/passthrough/passthrough.go` (decision and metering) and
`infra/inference/passthrough.go` + `passthrough_usage.go` (forward and scanner).

### The body is parsed once

The model gate, traffic-guard, the handler and `passthrough.Forward` share facts read from the captured
body through the gin context, keyed to that buffer: the JSON-object check (`IsJSONObjectRequest`), the
body shape (`ModelOfRequest`) and the token-reservation parse (`trafficlimit.ReservationPlan`). Byte
length and multimodal markers are checked again on the body sent.

### What is forwarded

**URL**: the selected URL plus the dialect suffix (`/messages`, `/chat/completions`, `/responses`,
`/systemone`); the `/v1` comes from `base_url`.

**Headers stripped from the caller's request:**

| Group | Headers |
|---|---|
| Hop-by-hop | `Connection`, `Keep-Alive`, `Proxy-Authenticate`, `Proxy-Authorization`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade` |
| Caller credentials | `Authorization`, `X-Api-Key`, `Cookie`, `X-Auth-Method` |
| Caller identity (set by core) | `X-Principal-Id`, `X-User-ID`, `X-User-Subject`, `X-User-Username`, `X-User-Email`, `X-Scopes`, `X-Tokevo-Authz-*` |
| Network path | `Forwarded`, `Via`, `X-Forwarded-*`, `X-Real-Ip`, `Cf-*`, and other proxies' client-address headers |
| Tokevo client metadata | `X-Tokevo-Launch-Id`, `X-Tokevo-Run-Id`, `X-Tokevo-Workload-Class`, `X-Client-Name`, `X-Tokevo-Tag`, `Tokevo-Tag`, `X-Tokevo-Capture`, `X-Tokevo-Fallback-Models` |
| Recomputed | `Content-Length` |

**Everything else is forwarded verbatim**, including `anthropic-version`, `anthropic-beta`, `Accept` and
unknown headers. `X-Claude-Code-Session-Id` (session affinity) and `x-codex-turn-metadata` (Codex's
installation id, git remote and commit) are kept because the upstream relay reads them; control the
latter in Codex's analytics setting or the relay.

**Headers added**: the provider credential by kind, or the Claude Pool's chosen credential, and
`Anthropic-Version: 2023-06-01` when the caller sent none.

**Response**: upstream headers are mirrored without the hop-by-hop ones, and `flushWriter` flushes after
every write. A successful SSE response always gets `X-Accel-Buffering: no`. An uncompressed one gets a
`: keep-alive` comment between events when the upstream is silent for `STREAM_KEEPALIVE_INTERVAL` (15s);
it never reaches the usage scanner or the first-byte time (`passthrough_keepalive.go`).

**Timeouts**: `STREAM_TIMEOUT` (3600s) bounds the whole exchange, including the drain after a client
hangs up. `STREAM_IDLE_TIMEOUT` (300s) ends an exchange whose upstream sent nothing for that long.
Before headers the forward fails; after headers the row records `upstream_error`, as does an event with
a non-empty top-level `error`.

**Early commit** (`passthrough_commit.go`). Some upstreams send no headers until their first token. On a
streaming chat, messages or responses request, core waits `STREAM_EARLY_COMMIT_AFTER` (30s) for headers.
An answer inside the window is relayed with its real status. Past it, core sends `200`
`text/event-stream` and keep-alives itself. What the upstream does next then decides the stream:

| Upstream after the commit | Client gets | Usage row |
|---|---|---|
| An event stream | The stream, decoded if compressed | As usual |
| An error status | One error event in the dialect's shape (`streamErrorEvent`) | The real status |
| A whole non-streaming answer | The stream the dialect would have produced (`synthesizeStream`) | As usual |
| A body that is not the dialect's answer | An error event | No usage evidence, no charge |
| An encoding core cannot decode | An error event; the upstream is stopped | No charge |
| No status at all (`CommittedStreamError`) | An error event | 502, reservation handed back |

After a commit the upstream's own headers cannot reach the client. The row's `upstream_request_id` is
then the gateway id the client saw (`PassthroughUsage.EarlyCommitted`), so Insights still joins it to
Claude Code's `api_request` event.

The stream settings are read on every forward, so an admin edit needs no restart.

### The streaming usage scanner

`usageScanner` (`infra/inference/passthrough_usage.go`) reads the client's bytes through an
`io.TeeReader` and cannot alter them. Its `Write` never fails and never short-writes, because that would
truncate the client's response. Its buffer is capped at 1 MiB:

| Mode | Strategy |
|---|---|
| Non-SSE | Keep the head. Past the cap, `Usage()` returns empty rather than parse a partial document |
| SSE | Keep a sliding **tail**, compacted past 2 MiB. Blank lines, `[DONE]` and lines that do not parse are skipped |

| Dialect | Fields read (all `*int`, so absent differs from zero) |
|---|---|
| Anthropic | `usage.input_tokens`, `usage.output_tokens`, `usage.cache_read_input_tokens`, `usage.cache_creation_input_tokens` and its split `usage.cache_creation.ephemeral_5m_input_tokens` / `ephemeral_1h_input_tokens` (their sum stands in for an absent total), and `message.usage.*` in `message_start` |
| OpenAI Chat Completions | `usage.prompt_tokens`, `usage.completion_tokens`, `usage.prompt_tokens_details.cached_tokens` |
| OpenAI Responses | `response.usage.input_tokens`, `output_tokens`, `input_tokens_details.cached_tokens` |

`mergeWireUsage` keeps the **larger** of each counter across events, which reassembles Anthropic's split
stream. `Found` is set only when a counter was seen; when none was, `Forward` records no zero-token row.

### Fail-closed when the raw body was not captured

Forwarding needs the bytes from `middlewares.CaptureRawBody`, which the generating routes,
`/v1/messages/count_tokens` and the `/v1/responses/:response_id` sub-resources run before binding (the
last with `AllowEmptyBody: true`). When the body is missing (not captured, a read error, or over
`MaxRawBodyBytes = 32 MiB`), `Forward` logs a warning and returns `handled=false, err=nil`, and the
handler renders its own 500. Sending an empty request upstream would be worse.

### Upstream failure

When `ForwardPassthrough` fails, `Forward` returns `handled=true` with a `ForwardError` and writes
nothing. The caller renders its own envelope with **HTTP 502** and the fixed text `"upstream request
failed"` (`ForwardError.ClientMessage()`), because the real error can name the provider's internal
address. The cause is only logged.

### What is still recorded

Limit reservations are taken and discharged as for any producer (`admitForward`). [Data capture](./data-capture.md)
records the forward when the organization has it on. Token usage has `Source = "proxy"` (or `"passthrough"` on a route without its own billing
class) and `RoutingTarget` set to the provider's model id. See [usage-metering.md](./usage-metering.md).

## Embeddings

Embeddings are metadata only (the `embedding` category, the `model` and `dimension` metadata keys, the
`supports_embeddings` filter). There is no `/v1/embeddings` route.

## Related

- Endpoint list and auth shapes: [api.md](./api.md)
- Pricing, cost and metering: [usage-metering.md](./usage-metering.md)
- Image generation providers: [media.md](./media.md)
- Self-hosted inference as a provider: [remote-llm-provider.md](./remote-llm-provider.md)
