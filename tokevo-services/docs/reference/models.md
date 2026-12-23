# Providers and models

The catalog that makes Tokevo a router: what a provider is, how its models are
discovered, how a request picks one, and how a request is forwarded to it
byte-for-byte.

Paths are relative to `services/core/internal/` unless they start at `services/`
or `scripts/`.

## The three entities

```
Provider (prov_…)  ──<  ProviderModel (pmdl_…)  ──>  ModelCatalog (vendor/model)
  an upstream               one model on one           the vendor-neutral
  endpoint + credential     specific provider          description of a model
```

| Entity | Package | Table | Public id |
|---|---|---|---|
| `Provider` | `domain/model/provider.go` | `providers` | `prov_` + 16 lowercase alnum |
| `ProviderModel` | `domain/model/provider_model.go` | `provider_models` | `pmdl_` + 16 lowercase alnum |
| `ModelCatalog` | `domain/model/model_catalog.go` | `model_catalogs` | **no prefix** — the canonical `vendor/model` key |

GORM schema structs live in `infra/database/dbschema/{provider,provider_model,model_catalog}.go`.

`ProviderModel.ModelCatalogID` is the foreign key; `ProviderModel.ModelPublicID`
is a redundant string copy of the catalog's public id, and it is what routing
lookups match on. `(provider_id, model_public_id)` is unique
(`ux_provider_model_public_id`), and `model_catalogs.public_id` is globally
unique.

### Provider

Key fields: `PublicID`, `DisplayName`, `Kind`, `Category`, `BaseURL`,
`Endpoints` (JSONB), `EncryptedAPIKey` (never serialised), `APIKeyHint` (last
four characters), `Active`, `IsModerated`, `UpstreamHeaders` (extra plain-text headers
sent with the provider's own key), `Metadata` (JSONB), `LastSyncedAt`.
`OrganizationID` is nullable in SQL; `0` in
Go means platform-wide.

`BaseURL` **includes the `/v1` suffix** — every path the router appends is a
bare dialect suffix like `/messages`.

**Provider kinds** (`domain/model/provider.go`): `jan`, `openai`, `openrouter`,
`anthropic`, `google`, `mistral`, `groq`, `cohere`, `ollama`, `replicate`,
`azure_openai`, `aws_bedrock`, `perplexity`, `togetherai`, `huggingface`,
`vercel_ai`, `deepinfra`, `custom`, `ocr`, `jev`. The web search kinds `serper`,
`exa` and `deepseek_search` are described in [web search](./web-search.md).

`ProviderKindFromVendor` also accepts aliases — `gemini`/`googleai` → `google`,
`azure-openai`, `bedrock`, `together`, `vercel`/`vercel-ai`,
`docling`, `typesafe`/`typesafe.ai`/`typesafe_ai`/`typesafe-ai` → `jev` — and
falls back to `custom` for anything unrecognised.

**`jev` is the one kind that is not a chat provider.** TypeSafe's Jev
(<https://docs.typesafe.ai>) is a "System One" model: `POST /systemone` takes a
`state` plus a map of typed `questions` (`noul`, `choice`, `score`) and answers
each with a probability, a choice or a score. Its models are served on
Tokevo's `POST /v1/systemone` (see [API dialects](#api-dialects)), never on
the three chat dialects; a `/v1/chat/completions` call naming a Jev model is
forwarded to a path the upstream does not have and answers 404. Register it
with `base_url` `https://api.typesafe.ai/v1` (the `/v1` suffix, like every
other provider) and a `Bearer` key. `domain/model/jev.go` holds the constants
and the defaults below.

**Categories**: `llm` (default), `ocr`, `docling` (legacy), `embedding` and
`web_search`. Only `llm` providers are ever probed for models.

**Metadata keys**: `image_input`, `file_attachment`, `description`,
`environment`, `auto_enable_new_models`, `tool_support`, `model`, `dimension`,
`provider_tier`, `sync_exclude_pattern`, `sync_keep_unlisted_pattern`,
`manual_model_ids`.

`provider_tier` is `budget` (rank 0), `standard` (1) or `premium` (2); unknown
values normalise to `standard`. It is a display label for filtering and
grouping; routing does not read it.

### ProviderModel

Carries everything provider-specific about one model: `ProviderOriginalModelID`
(the upstream's own id, which often differs from the canonical key), `Pricing`,
`TokenLimits`, `SupportsAutoMode`, `SupportsThinkingMode`,
`DefaultConversationMode`, `ReasoningConfig`, `ProviderFlags`, ordering numbers,
and `Active` — the enable flag that decides whether the model is listed and
routable.

Pricing is stored as `MicroUSD int64` against a unit. Units:
`per_1k_prompt_tokens`, `per_1k_completion_tokens`,
`per_1k_cache_creation_tokens`, `per_1k_cache_creation_1h_tokens` (one-hour cache writes; a catalog without it prices them at the 5m rate), `per_1k_cache_read_tokens`, `per_request`,
`per_image`, `per_web_search`, `per_internal_reasoning`, and the voice units
`per_1k_audio_input_tokens`, `per_1k_audio_cache_read_tokens`,
`per_1k_audio_output_tokens`, `per_1k_image_input_tokens`,
`per_1k_image_cache_read_tokens` and `per_1k_audio_input_seconds` (per 1,000
**seconds**; see [voice.md](./voice.md#pricing-units)).

### ModelCatalog

The vendor-neutral description: display name, description,
`SupportedParameters`, `Architecture`, `Tags`, `ContextLength`, `Family`,
`Experimental`, `RequiresFeatureFlag`, and the capability booleans
`SupportsImages` / `Embeddings` / `Reasoning` / `Instruct` / `Audio` / `Video` /
`Tools` / `Browser` (`supports_tools` defaults **true**, the rest false).

**`Status` is the sync guard**:

| Status | Meaning |
|---|---|
| `init` | Freshly created |
| `filled` | Auto-populated from a provider sync; a later sync may overwrite it |
| `updated` | **Manually edited by an admin. Sync will never overwrite it again.** |

`PATCH /v1/admin/models/catalogs/*modelPublicId` sets `updated`, permanently
opting the row out of sync. Changing `model_display_name` there cascades to
every `provider_model` pointing at the catalog.

## Provider API keys

Provider secrets live in the **auth service**, not core.

`infra/auth/provider_apikey_client.go` talks to
`{TOKEVO_AUTH_URL}/api/auth/internal/providers/{public_id}/api-key?org_id=…`
with `Authorization: Bearer {TOKEVO_AUTH_SERVICE_TOKEN}`. `org_id` is always
`SystemOrgID = 1` on the read path — provider keys are global, not per-tenant.

`Provider.EncryptedAPIKey` holds one of two things:

| Value | Meaning |
|---|---|
| `___auth_service_stored___` (`AuthServiceKeyMarker`) | Fetch from the auth service |
| anything else | Legacy local ciphertext, decrypted with `MODEL_PROVIDER_SECRET` |

`ResolveAPIKey` is the single read path. An empty stored key resolves to an
empty key (no auth header sent at all). A marker with no key in auth is an
error.

Keys are cached for **60 seconds**, max 1024 entries, keyed
`"<orgID>:<providerID>"`, invalidated on store and delete. Several services
construct their own client and therefore their own cache, so a rotation can be
served stale for up to a minute by the others.

Registration is not atomic: `RegisterProvider` stores the key in auth *then*
creates the provider row, so a failure between the two leaves an orphan key.

**Organization keys are separate.** An organization's own Anthropic or OpenAI key (bring your own key)
is not a `Provider` row and does not live in auth. It lives in core's `org_provider_credentials`,
encrypted with the Claude Pool cipher, and becomes a per-request synthetic provider only after catalog
resolution. See [byok.md](byok.md).

### Outbound auth header by kind

| Kind | Header |
|---|---|
| `azure_openai` | `api-key: <key>` |
| `anthropic` | `X-API-Key: <key>` and `Anthropic-Version: 2023-06-01` |
| everything else | `Authorization: Bearer <key>` |

A key of `""` or a case-insensitive `"none"` suppresses the header entirely.

## Endpoints and routing

`Provider.Endpoints` is a JSONB list of `{URL, Weight, Healthy, Priority}`.
`Weight` and `Priority` are **reserved and currently ignored** — the only
implementation is `infra/router.NewRoundRobinRouter()`.

Endpoint selection ladder, the same for every dialect's forward:

1. `router.Pick(provider.PublicID, endpoints, sessionKey)`: session hashing
   when the request carries a session (below), else round-robin
   (`NextEndpoint`)
2. `provider.BaseURL`
3. validation error — "provider has no endpoints configured"

### Session-aware endpoint choice

Self-hosted upstreams (vLLM, SGLang) cache prompt prefixes per replica, so a
passthrough forward whose request carries a session is placed by **rendezvous
hashing with bounded load** (`infra/router/session_hash.go`):

- **The key** is `HMAC(server secret, org ‖ session)`
  (`domain/sessionrouting`), with length-prefixed fields. Two organizations
  that send the same session id never share a placement, and nothing outside
  core can recompute the key. Every core replica ranks a session's endpoints
  identically, so the placement needs no shared state.
- **The session** is derived once per request (`handlers/sessionroute`): the
  body session (the `session_id` in Claude Code's `metadata.user_id`, else
  `prompt_cache_key`), then the session headers (`Session-Id` and the other
  usage-metadata spellings, then `X-Claude-Code-Session-Id`), then
  `X-Tokevo-Launch-Id` as a routing-only fallback. The raw id is never
  logged, used as a metric label or sent upstream, and a launch id never
  becomes a usage row's `client_session_id`.
- **Bounded load** is a correctness guard: an endpoint may hold at most
  `ceil(1.25 × (in-flight + 1) / healthy endpoints)` of this core process's
  in-flight forwards to the provider. A very busy session spills to its
  next-ranked endpoint instead of overloading its replica. Round-robin
  forwards count toward the same in-flight numbers.
- Removing or marking an endpoint unhealthy moves only the sessions it owned.
- **Secret:** derived from `MODEL_PROVIDER_SECRET` (an HMAC of it, never that
  secret itself), which every replica already shares, so there is no separate
  routing secret to configure. Rotating `MODEL_PROVIDER_SECRET` re-places
  every session once: prefix caches and pool affinity go cold, nothing fails.
  Core warns at boot while it is still the built-in default.

## Model discovery and sync

**Every LLM provider is probed at `GET {base_url}/models`.** There is no
per-kind endpoint switch: the response is decoded as an OpenAI-shaped
`{object, data[]}`, and each entry's whole raw JSON object is kept so the
catalog and pricing extractors can read vendor-specific fields. Non-`llm`
providers are never probed; `POST /v1/admin/providers/:id/sync` answers
"provider category does not support model sync".

The decoder also accepts TypeSafe's listing,
`{"models":[{"name","description","release_date"}]}`. That list names only the
aliases (`jev-latest`, `jev-preview`) and carries no pricing or limits, so
`ApplyProviderKindDefaults` fills a `jev` row with the published list price, the
documented 64k context budget and text-only modalities. Anything the upstream
states wins. A pinned version such as `jev-1.13.0` is accepted by the upstream
but not listed; add it as a provider model by hand.

The provider metadata key `manual_model_ids` (comma or line separated, at most
100) names models the provider serves but does not list. Preview and sync add
them to the list, and they replace it when the provider answers its list request
with `404`, `405` or `501`; any other error is still an error.

### Sync modes

`TOKEVO_CORE_CATALOG_SYNC_MODE` sets what every sync writes: the provider
registration, `POST /v1/admin/providers/:id/sync`, the periodic cron, the
bootstrap provider and the native refresh on a Messages miss. It is read once at
startup, so switching needs a restart. The console shows it read-only, and the
platform status page shows it as "Discovery inbox sync". An unknown value runs
as `legacy` and is logged.

| Mode | What sync writes |
|---|---|
| `legacy` (default) | Models and provider models, as in the [legacy sync algorithm](#legacy-sync-algorithm). A model this sync creates is `live`. It records no discovered rows and no `synced` cost versions, and writes a price only on a row still `synced`. After the [offerings backfill](#offerings-backfill) no row is, so upstream price changes are not picked up until inbox mode. |
| `inbox` | The Discovery inbox (`provider_discovered_models`), `synced` cost versions and the missed-sync state of offerings. It never creates a model, publishes, activates or prices anything, never writes `provider_models.pricing` or `active`, and ignores `auto_enable_new_models`, so adding a provider serves nothing new. The one offering it creates is an **inactive**, unpriced one, when a discovered model's normalized key exactly matches an existing model's public id and the provider has no offering of that key. |

#### What an inbox sync does

1. **Records** a discovered row per listed model, with the reported price and
   limits. An entry the database cannot store (an id over 255 characters, NUL
   bytes, invalid UTF-8) is skipped or trimmed on its own; it never fails the
   rest of the listing.
2. **Links** a new row to the provider's offering with the same upstream id. A
   row whose id differs but normalizes to a key the provider already offers
   stays under "new": an administrator maps it, either as a new offering or, by
   sending `offering_id`, as the new upstream id of the existing one. A remap
   keeps the offering's id, public route, prices, order and state.
3. **Appends a `synced` cost version** when the reported price differs from the
   newest one. A manual cost still applies, and sell prices never change; the
   change shows under "price changed".
4. **Resets** the missed-sync count of every offering it lists and resumes one
   that sync paused. An administrator's pause (`paused_reason = admin`) is never
   resumed by sync.
5. **Counts misses.** A miss counts only when the sync was full (no selection),
   its list fetch succeeded with at least one model, the provider is not a
   native (Claude price-feed) provider, and no other qualifying sync counted
   misses within half of `MODEL_SYNC_INTERVAL_MINUTES`. At two misses the
   offering is paused with `paused_reason = missed_syncs` and shows under
   "gone". **Keep paused** in the console turns that into an administrator's
   pause.

Rules the implementation keeps, and a change here must keep too:

- A listing's time is when the fetch **started** (`ProviderService.ListingStart()`),
  so a slow old listing never overrides a newer one.
- Sync pauses or resumes an offering only when that leaves the key's
  [routed offering](#the-routed-offering-guard) billable. Otherwise it leaves
  the offering as it is, logs an error and raises
  `tokevo_catalog_last_offering_at_risk`.
- Evidence (price, listing or miss) applies only while the offering still
  forwards the upstream id the evidence is about.

Each inbox transaction runs at READ COMMITTED with a 5 s `lock_timeout` and a
30 s `statement_timeout`. One that runs out is rolled back (`ErrCatalogBusy`)
and the next sync retries.

#### Metrics

| Metric | Meaning |
|---|---|
| `tokevo_catalog_last_offering_at_risk{provider}` | Offerings sync found gone and left running, or listed again and left paused, because routing would otherwise select a missing or unbillable offering. **Alert when above 0.** |
| `tokevo_catalog_last_offering_gone_total` | Goes up once per such sync and offering, so it measures duration, not incidents |
| `tokevo_catalog_offering_paused_total{reason}`, `tokevo_catalog_offering_resumed_total` | Automatic pauses and resumes |
| `tokevo_catalog_inbox_rows{view}` | Rows under `new`, `price_changed` and `gone` |

Counters and gauges are per core process.

#### Switching to inbox mode

Run the [offerings backfill](#offerings-backfill) first. Then:

1. Set `TOKEVO_CORE_CATALOG_SYNC_MODE=inbox` for core and restart every replica.
   The first sync of each provider links its existing offerings to their
   discovered rows.
2. Run `cmd/backfill_model_offerings -reconcile` to give the rows legacy sync
   added since the backfill their position and versions, and to set every
   model's lifecycle from `active`.
3. To go back, set `legacy` and restart. Discovered rows, costs and pauses stay;
   legacy sync ignores them, and only an administrator lifts a sync pause.

### Legacy sync algorithm

`ProviderService.SyncProviderModelsWithSelection`:

1. Snapshot the canonical keys of **all** upstream models before any selection
   filtering. Filtering first would read "operator synced a subset" as
   "everything else was deleted".
2. Apply the operator's selection. An entry matches the upstream id, the model
   public id or the catalog public id, case-insensitively. A non-nil but empty
   selection selects nothing.
3. `BatchUpsertCatalogs`: per model, skip if `status == "updated"`, else update,
   else create. An update keeps the row's id, `created_at`, `active`,
   `lifecycle` and `public_id`, and a `context_length` the upstream does not
   report.
4. Existing provider models are skipped, except that native sync refreshes their
   token limits, catalog link and display name.
5. A new row is enabled only when `auto_enable_new_models` is on **and** the
   catalog was created by this same sync.
6. `deactivateRemovedProviderModels` deactivates an active provider model whose
   stored upstream id (or, when it has none, whose key) is absent from the
   step 1 snapshot.
7. Stamp `providers.last_synced_at`, and only that column, so an operator's
   concurrent edit is never overwritten.

`auto_enable_new_models` defaults to **false** for registration, for a manual
sync and for the `REMOTE_LLM_*` bootstrap provider. The default applies when a
provider is created; an existing provider keeps its stored setting. Change it
with `PATCH /v1/admin/providers/:id`, which replaces the metadata object
wholesale, so send the provider's other metadata keys with it.

### Preview

`POST /v1/admin/providers/preview-models` and
`POST /v1/admin/providers/:providerPublicId/models/preview` run the same
extraction as a sync and persist **nothing**. Each row reports `already_synced`,
the existing `active` state and the existing provider-model public id. The first
form builds a transient provider from the request body, including the API key, so
a provider can be validated before it is created.

A model whose provider reports no price sync can read may carry a suggestion:
`reference_pricing`, with `reference_pricing_source` set to `provider`
(per-token prices in the provider's own list, in OpenRouter's format) or
`public_list` (the list at `TOKEVO_CORE_REFERENCE_PRICES_URL`, read at most once
an hour, for OpenAI, Anthropic, Google, Mistral, Cohere and Perplexity). Only
the model list is requested; no key or model id is sent. A suggestion is never
saved and never bills: an administrator confirms it as a price. When the list
cannot be read, the preview answers without suggestions.

The customer app's setup page (`/setup`) adds a provider with these calls, for
callers with `admin.models.manage` in the platform scope.

## Prices and offerings

An **offering** is one provider model as the Models area (`/v1/admin/models/manage`)
sees it: a model on a provider, with an order (`route_position`), a state and
prices. Sell prices (a model default, with per-offering overrides) and costs (per
offering: `manual`, `synced` or `legacy`) are append-only versions.

Every catalog price write also keeps `provider_models.pricing` equal to the
offering's resolved sell price. [`PRICE_SOURCE`](#price-source-price_source)
decides which of the two a request is charged from.

### Writing prices

Each provider model has a `pricing_source`, `synced` (the default) or `manual`.
Four writers set `provider_models.pricing`:

| Writer | When it writes |
|---|---|
| Native sync, legacy mode | Only on a row still `synced`; the condition is part of the write |
| Legacy sync of a provider that lists a price | Only on a row still `synced`. A listing without price lines writes no price |
| The Models area (`/v1/admin/models/manage`) | Writes the resolved sell price and marks the row `manual`. An override write or close, a map and an activation affect the offering they name. A model default affects offerings that inherit it and already have a price: before the switch to `offerings` it never makes an unpriced offering billable, so price such an offering with an override |
| [Offerings backfill](#offerings-backfill) | Marks every row of a key it processes `manual` |

`PATCH /v1/admin/models/provider-models/:providerModelPublicId` does not write a
price. A `pricing` that differs from the row's, or
`"revert_pricing_to_synced": true` on a row that is not `synced`, is refused with
409. No endpoint sets a row back to `synced`.

**Stale edits are refused.** These fields make a write conditional on what the
caller read. A mismatch answers 409 and writes nothing:

| Field | Compared with |
|---|---|
| `expected_open_version_id` | The open sell version of the target (`0` when none was open). Optional on `POST .../models/:modelId/prices`, **required** on `DELETE .../offerings/:offeringId/sell-override` |
| `expected_upstream_model_id` | The upstream id the offering forwards to |
| `expected_price` | The current price of an offering with no model |
| `seen_synced_cost_id`, `seen_effective_cost_id` | The costs the "price changed" row showed |

`scripts/ops/sync-model-pricing.py` prices from the command line. It prices each
offering as the upstream model it forwards to (`upstream_model_key` in the
provider-model listing), writes one override per offering, never writes a model
default and never replaces an open override; it reports those as skipped.

A write that cannot get its locks answers 409 "the catalog is busy with another
change; retry".

### Billable prices

Admission refuses a credit-authorized request whose price does not carry the
units its dialect needs (`PricesRequiredUnits`). An offering is judged for the
one dialect it serves (`ServedDialect`):

| Dialect | Recognised by | Needs |
|---|---|---|
| Transcription | An id containing `whisper` or `transcribe`, or a price with `per_1k_audio_input_seconds` | `per_1k_audio_input_seconds` |
| Realtime | Any other voice model id | Prompt, completion, audio input and audio output rates |
| Images | An image category, or an id `dall-e-*` or `gpt-image-*` | `per_image` or `per_request` |
| Web tools | A web search provider | `per_web_search` or `per_request` |
| Text | Everything else | An input-token rate (prompt or cache) and a completion rate |

A price carrying a unit this build cannot price is not billable at all.

Under `legacy` and `shadow`, an offering with no price of its own is billed at
the **model-wide rate** of its key (`ModelKeyRate`): per unit, the highest amount
across every active row serving the key, whatever its provider's state.

### The routed-offering guard

Admission refuses a request on an unbillable selected offering without trying a
sibling, so one bad price can take a model down. One rule (`keepRoutedBillable`)
therefore covers every administrator write that can change which offering a model
key routes to, or whether it is billable: the write is refused with 409 when the
selected offering was billable before and would be missing or unbillable after.

- The candidates are the eligible rows (active, not paused, on an active
  provider) of every live model serving the key, plus rows with no model
  (`KeyRouting`, `domain/model/key_routing.go`). A draft or retired model's
  offerings are not candidates, but an active one still counts in the
  model-wide rate.
- It applies to price writes, override closes, pause, resume, activation,
  deactivation, map, remap, retirement and a draft's rename. Pausing a cheap
  offering can be refused because the next-cheapest one is incomplete, even
  though a complete dearer one exists.
- Go-live is blocked by the same rule for every key the model's offerings serve.
  The message names the offering, its key and the missing units.
- A key that was not billable before the write is not refused: the write leaves
  it no worse. A key nothing else serves is withdrawn with its model, which is
  allowed.
- Inbox sync applies the rule to its automatic pauses and resumes.

**Lock order.** Every catalog admin write and every inbox model group first locks
the row of its model and of every other model serving one of its keys, in
ascending id (`LockKeyModels`), then the key's offering rows, then the providers
`FOR SHARE`. Keep that order in any new writer, or two of them can deadlock.

### Price preview

`POST /v1/admin/models/manage/models/:modelId/prices/preview` re-rates recorded
usage at the current and the proposed price, through the rule settlement uses.
`charged_usd` is settled charges only; `unsettled_estimate_usd` is an analytics
estimate that may never be charged. Rows it cannot re-rate are counted and left
out of every total:

| Count | Why |
|---|---|
| `ambiguous_fallback_rows` | The row cannot be attributed to one offering |
| `voice_rows` | Realtime and speech rows store no per-class token split |
| `unreported_rows` | The provider reported no usage |
| `unknown_dialect_rows` | The row's source names no billing dialect |
| `unrateable_rows` | The stored counts do not reconcile |

### Discovery decisions

The "price changed" view lists an offering whose newest synced cost is not
acknowledged and differs from the cost in effect. Keeping the current cost
(`accept: false`) marks it as seen and works in every mode. Accepting the synced
cost (`accept: true`) closes the manual cost and answers 409 until
`PRICE_SOURCE=offerings`, as do the manual cost edits. Ignoring a discovered row
is idempotent.

### Offerings backfill

`cmd/backfill_model_offerings` is a one-shot command that turns an existing
catalog into models, ordered offerings and cost and sell-price versions, without
changing what any request is routed to or charged.

```sh
cd tokevo-services/services/core
go run ./cmd/backfill_model_offerings -schema llm_api -dry-run   # DSN from -dsn or BACKFILL_DSN
go run ./cmd/backfill_model_offerings -schema llm_api
```

It works per model key, one transaction per key. A rerun writes nothing;
`-reconcile` picks up rows added since. `-dry-run` locks every model until it
finishes, so model edits wait meanwhile. Afterwards:

- Every priced row has a cost version, and an override wherever its price differs
  from the model default.
- The model default is the price of its first-ranked priced and routable
  offering. A model with priced offerings but no routable one gets no default
  and is counted in `no_routable_priced_models`; the seeded `tokevo-1-preview` is
  one.
- Rows with no model are linked to the model with their key, created when
  missing. A key longer than a model id's 64 characters stays unlinked, with a
  `note:` line; see [offerings with no model](#offerings-with-no-model).
- A `refused:` line names an offering whose open manual cost differs from its
  price. Set that cost in the Models area.
- Every processed row is `manual`, so native sync stops writing its price.
  Re-price through the Models area, or switch to inbox mode.

### Offerings with no model

An offering with no model (`model_catalog_id` NULL) has no sell-price versions,
yet inference routes it and charges its `provider_models.pricing`. Price it with
`PUT /v1/admin/models/manage/offerings/:offeringId/price`, which requires
`expected_price` and applies the [routed-offering guard](#the-routed-offering-guard).
For an offering that has a model the route answers 409.

The console's **Models → Pricing** page offers that editor and Activate /
Deactivate on such rows. The guard preserves only a billable route the key
already had, so set a complete price before activating.

### Console access

The console's Models area is shown when `GET /v1/me/permissions` holds
`admin.models.manage`. When it does not, the console asks the manage API itself:
a 200 shows the area, a 403 shows that the permission is required, and any other
failure shows the error with a retry. The server checks the permission on every
manage call.

### Price source (`PRICE_SOURCE`)

`TOKEVO_CORE_PRICE_SOURCE` sets where inference reads a price from. It is read
once at startup (`domain/pricesource`), so switching needs a restart. The
console shows it read-only.

| Mode | Routing | Hold | Charge | `provider_cost_usd` |
|---|---|---|---|---|
| `legacy` (default) | The lowest price line (`LegacySelect`) | The serving row's `provider_models.pricing`, else the model-wide rate of its key | The hold's snapshot | The serving row's `provider_models.pricing` |
| `shadow` | as `legacy` | as `legacy` | as `legacy` | as `legacy` |
| `offerings` | The administrators' order (`route_position`, lowest first, a missing position last) over the priced candidates; ties keep the legacy winner | The highest ceiling over every offering the router may pick, each at its own sell price and token limits | The serving offering's sell price: its override, else the model default | The serving offering's cost version: manual, else synced, else legacy |

Development and production run `legacy` and staging runs `shadow`
(`services/contract/configenv/environments/<env>/core.json`). A new Tokevo Lite
install starts on `offerings` with `CATALOG_SYNC_MODE=inbox`; see
[deployment](../../../docs/deployment.md).

#### Offerings mode

- **Candidate rule (decision D-6a1).** An offering is a routing candidate only
  while it has an open sell version that prices every unit its dialect requires
  and an open cost version, judged on every request (`pricesource.Candidate`). One
  that is not is skipped, logged and counted in
  `tokevo_price_source_unpriced_candidates_total{mode="offerings"}`, and its
  priced siblings serve. This request-time rule, not the catalog, is what
  guarantees that nothing is charged from a price an offering lacks: provider
  activation, a category change and accepting a historical synced cost are not
  guarded writes.
- A key with no priced candidate is unpriced: a credit-authorized request on it
  answers 422. It never borrows the model-wide rate.
- Every request reads its candidates' versions and routing identity from the
  database in one statement, with no process-local cache, so a price or a remap
  another replica committed applies to the next request.
- A price that cannot be read is a retryable error, never a fallback to the
  legacy price.
- The charge snapshot gains `price_ref` (`offering_id`, `sell_version_id`,
  `sell_override`, `cost_version_id`) and, when the hold was raised,
  `serving_amount`. Its `pricing_version` stays the content hash of the serving
  lines (the AZ-29 breaker key).
- **Realtime and speech stay on legacy pricing in every mode (decision D-6a2).**
  They are selected, held, settled and costed from `provider_models.pricing`,
  which every sell write keeps equal to the offering's current sell price.

#### Shadow mode

Shadow resolves the offering versions beside the legacy price and counts every
comparison in `tokevo_price_source_shadow_total{stage, result}`, with the
absolute USD difference in `tokevo_price_source_shadow_diff_usd_total{stage}`.
Nothing it computes is admitted, charged or written.

| Stage | Compares |
|---|---|
| `route` | Whether the route order would serve the same offering and upstream id |
| `hold` | The admission ceilings |
| `settle` | The observed usage at the admitted snapshot against the served offering's sell version |
| `cost` | `provider_cost_usd` against the cost version |

`result` is `match`, `differs`, `offering_unpriced`, `legacy_unpriced`, `error`
(the offering side could not be read or rated), `unavailable` (no comparison was
possible) or `realtime_legacy` (a realtime admission, never compared).

#### Preflight

Boot refuses `offerings` unless `CATALOG_SYNC_MODE=inbox`, before the database is
opened. It also refuses, naming each offering, while any routable offering lacks
a model, an open sell version, an open cost version or a sell price with every
unit its dialect requires. The offerings backfill gives every priced row its
versions; an offering with no model must be linked first. `shadow` runs the same
preflight and only logs what `offerings` would refuse.

`cmd/backfill_token_usage_cost` refuses to run under `offerings`.

#### Rollout and rollback

For an install that charges money, run `shadow` on staging with billing in
`AUTHORITY` and representative traffic (every routed model; chat, messages,
images, transcription and realtime) for 7 days. Move on only when:

- `settle` and `cost` have no `differs` that a price change does not explain, and
  no `offering_unpriced`, `legacy_unpriced`, `error` or `unavailable`;
- `hold` has no unexplained result. A hold above the legacy one is expected where
  the key has a dearer priced sibling;
- every `route` `differs` is reviewed;
- `tokevo_price_source_unpriced_candidates_total{mode="shadow"}` is zero, or each
  skipped offering is priced or deliberately left out;
- the preflight log is clean.

Before switching, run section 10 of
[`scripts/catalog-inventory.sql`](../../scripts/catalog-inventory.sql): it lists
routing ties between offerings with different tariffs. Resolve each by repricing,
pausing or deactivating one side.

Then set `CATALOG_SYNC_MODE=inbox` and `PRICE_SOURCE=offerings` on staging, and
the same on production. Roll back with `PRICE_SOURCE=legacy` and a restart;
`provider_models.pricing` is kept current in every mode for that purpose.

## API dialects

Three inbound dialects, all frozen (see [api.md](./api.md)), all forwarded to
the selected provider [byte-for-byte](#byte-for-byte-forwarding) through
`handlers/passthrough` and `infra/inference.ForwardPassthrough`:

| Inbound | Handler | Upstream path |
|---|---|---|
| `POST /v1/chat/completions` | `handlers/chat` | `{base}/chat/completions` |
| `POST /v1/messages` | `handlers/messages` | `{base}/messages` |
| `POST /v1/responses` | `handlers/responses` | `{base}/responses` |

A fourth, non-frozen dialect is forwarded the same way:

| Inbound | Handler | Upstream path |
|---|---|---|
| `POST /v1/systemone` | `handlers/systemone` | `{base}/systemone` |

It admits only a provider of kind `jev`: the handler resolves the model like
the others (a bare `jev-latest` is retried as `jev/jev-latest`), then refuses
with 400 when the selected provider is any other kind, before anything is
spent. Errors core itself produces use the upstream's own envelope,
`{"detail":{"error_type","message"}}`. Usage is read from the answer's
top-level `usage.input_tokens` / `usage.output_tokens`, which the scanner
below already understands as the Anthropic pair; there is no streaming.

The traffic guard and the passthrough capacity reservation both count it like
the other generation routes, through one dispatch
(`trafficlimit.TokenReservationForDialect`) that selects the dialect's own TPM
estimator, `SystemOneTokenReservation`: the body declares no
`max_tokens`, but every answer echoes only its question's option keys and
level descriptions, so the reservation is the body's bytes plus twice the
`questions` bytes plus 64 per question. A body without a non-empty `questions`
object is unbounded and refused `422 traffic_token_bound_required` under a
token policy, exactly as an unbounded chat body is.

No dialect is translated into another. A caller's thinking blocks,
`cache_control`, citations and tool definitions reach the provider as declared,
and a provider that does not understand one answers however it answers.

### Rate limits

On an upstream 429 the caller receives the provider's own error, with no retry
against a different provider. Two features retry before anything is produced:

- The Claude Pool rotates across its **own** pooled credentials on a 401, 403 or
  429 (`domain/claudepool`). That is a credential choice; the provider and model
  that answer never change.
- A request that names a [virtual model](#virtual-models) falls back down its
  chain of models ([ADR-0005](../../../docs/adr/0005-virtual-models-fallback.md)).

## Model visibility

Two independent paths, which the code explicitly requires to agree.

**Listing** (`GET /v1/models`): `providers.active = true` AND
`provider_models.active = true` AND, when the row has a catalog, the catalog is
active and not deleted (`ListActiveProviderByIDs`). Catalog-level
`experimental` is **not** consulted. `GET /v1/models/providers` lists active
providers. The merged list (no `X-PROVIDER-DATA`), which coding agents pick
from, and the default chat model (`GetFirstActiveModelID`) also leave out
voice-only models (`domainmodel.IsVoiceModel`; either signal is enough: a
`per_1k_audio_output_tokens` or `per_1k_audio_input_seconds` price line, or
an upstream or public id starting `gpt-realtime`, `gpt-live-`, `whisper-` or
`tts-`, or containing `transcribe`, `-tts` or `-realtime`, checked on every
row).
Routing by id is unaffected, an organization's own-key models are filtered
by the same id rule, and the provider-data rows keep them for admin forms.

**Routing** (`SelectProviderModelForModelPublicID`):

1. `FindActiveByModelKey(modelPublicID)` — filters on `provider_models.active` and drops rows whose catalog is inactive or deleted (`dropUnlistedCatalogs`, the listing's own check).
2. `filterServableProviderModels` — drops any candidate whose parent provider is
   missing, soft-deleted, or inactive.
3. The [price source](#price-source-price_source) picks one: under `legacy` and
   `shadow` the lowest price line wins, a priced candidate beats an unpriced one,
   then kind `jan`, then the lowest id; under `offerings`, the administrators'
   order.

Step 2 matters because the baseline seeds a deliberately **inactive** "Tokevo
(in-house)" provider carrying an active `provider_models` row for
`tokevo-1-preview`, purely as an admin-editable pricing source. It has no
`base_url` and no endpoints, so routing must never select it.

Variants:

| Function | Relaxes |
|---|---|
| `…ForProviderOriginalModelID` | Matches the upstream's own id instead of the canonical key |
| `…IncludingInactive` | Relaxes the **provider model** active check only — the provider must still be active. Used only by the model router's policy catalog check (`jevclassifier.Catalog`), so a policy may name a paused model; no inference route calls it. It picks with the legacy selection and reads no offering price in every `PRICE_SOURCE` mode, so a model whose offerings are all inactive is known as in `legacy` |

Every inference route, and the model gate in front of them, resolves **active**,
unpaused provider models whose catalog is listed, for every principal. An
inactive model answers 404 like an unknown one.

The billing boot readiness check (`CheckReadiness`,
`domain/analytics/pricing/readiness.go`) counts the same rows and requires each to
carry a [billable price](#billable-prices), its own or the model-wide rate of its
key ([billing.md](../../../ee/docs/billing.md)). A draft's offering is hidden from
inference, so it never fails that check.

`experimental` and `requires_feature_flag` gating exists **only** on
`GET /v1/models/catalogs/*modelPublicId`. It does not apply to `/v1/models` or
to any inference route.

### Model aliases

A model may carry **one** client-visible alias (`model_aliases`; one alias per model, one model per alias). The alias is a rename at
the edge; `model_public_id` stays the identity everywhere else.

| Surface | Behaviour |
|---|---|
| `GET /v1/models` | The alias is listed **in place of** the model id. Display name, owner, order and metadata are the model's own. |
| `GET /v1/models` with `X-PROVIDER-DATA: true` | Keeps the canonical `id` and carries the alias in `alias`. This shape feeds admin forms (usage-limit policies pick a model from it), and limits match the canonical id. |
| Request resolution (chat, responses, messages, systemone) | Exact `model_public_id` first; the alias table is consulted only when nothing carries the requested spelling, so a real id is never shadowed. Matching is case-insensitive on the trimmed string. The provider receives `provider_original_model_id` either way. |
| `GET /v1/models/catalogs/*modelPublicId` | Accepts the alias on a miss of the exact id. |
| Recording | `token_usage.model`, the credit gate `ModelKey`, the limit reservation, access policies and the archive all use the resolved `model_public_id` (`passthrough.CanonicalModelKey`). An aliased request never creates an unpriced usage line. |
| Sync | Never touches the table; a provider resync cannot remove an alias. |

Why: Claude Code sizes its context window from the model id string alone —
`anthropic/claude-opus-5-5[1m]` is a 1M-window session, `anthropic/claude-opus-5-5`
is 200k on any non-Anthropic base URL — and `NormalizeModelKey` strips the
brackets, so the catalog could never list the tagged spelling. Publishing
`anthropic/claude-opus-5-5[1m]` as the alias makes a `/model` pick inside Claude
Code keep the 1M window; Claude Code strips the marker on the wire, and any
other client that sends it literally resolves through the alias.

Aliases are stored normalised (trimmed, lowercase) and must match
`^[a-z0-9][a-z0-9._:/-]*(\[[a-z0-9]+\])?$` — a model-id shape plus at most one
trailing bracketed tag. `tokevo/auto` is refused (400): it is the auto-routing
virtual model, which the router answers before any alias is consulted and which
the listing appends as its own row. An alias equal to any existing
`model_public_id`, or already used by another model, is rejected (409).

A provider sync can still add a model whose id equals an existing alias. The
exact id then wins resolution (any `provider_models` row with that id, active
or not, whatever its provider's state), so the alias is **shadowed**: `/v1/models` leaves
it out and lists its target under the target's own id (never two rows with one
id), core logs a warning once per process, and `GET /v1/admin/models/aliases` returns the row with
`shadowed: true`. The admin console marks it "shadowed by a model id". Change
or clear the alias to fix it.

### Ids from gateways on a custom provider

A `custom` provider in front of several vendors (CLIProxyAPI, Bedrock Mantle)
lists ids with no owner namespace. Legacy sync and the inbox give each one
key (`NormalizeModelKey` → `inferFromFamily`):

- A Bedrock-style `vendor.model` id becomes `vendor/model`, with a
  cross-region prefix (`us.`, `eu.`, `apac.`, `global.`, …) and a
  `:version` suffix dropped: `minimax.minimax-m2.5` → `minimax/minimax-m2.5`,
  `us.anthropic.claude-opus-5-5` → `anthropic/claude-opus-5-5`. Only the
  listed Bedrock vendor prefixes split (`dottedVendors`), so a version dot
  (`qwen2.5-7b`, `gpt-6.2-sol`) never does.
- A bare id of a vendor whose own ids carry no namespace gets that vendor by
  family: `deepseek-*` → `deepseek/`, `minimax-*` → `minimax/`, `kimi-*` and
  `moonshot-*` → `moonshot/`, `grok-*` → `xai/`. Owner-qualified ids keep
  their owner (`minimaxai/minimax-m3` is unchanged).
- OpenAI is recognised by family (`gpt`, `o1-`, `o3-`, `o4-`) and never overrides
  a Claude id.
- An id no rule recognises stays bare (`codex-auto-review`).

**Skipping listed ids.** Provider metadata `sync_exclude_pattern` is a
case-insensitive regular expression over the upstream ids a provider lists;
every sync mode skips a matching id (`ExcludeSyncedModels`). For a gateway
that lists effort variants of one model (`claude-opus-5-5-high`),
`-(minimal|low|medium|high|xhigh)$` keeps only the base ids. An existing
offering of an excluded id reads as no longer listed, so legacy sync
deactivates it. The pattern is validated when the provider is saved, and
the console's provider dialog edits it ("Skip listed models matching").

**Keeping unlisted offerings.** Provider metadata
`sync_keep_unlisted_pattern` is a case-insensitive regular expression over
offerings' upstream ids (model key when none is stored). Legacy sync never
deactivates, and inbox sync never counts a miss for or pauses, a matching
offering the listing omits: for an upstream that serves models it does not
list, such as a gateway's subscription accounts serving a newer id. The
console edits it as "Keep offerings even when not listed".

### Bare model ids

A requested id without a vendor namespace (`gpt-6-astra`) that neither a
model nor an alias carries resolves to the one catalog id holding it under a
single namespace (`openai/gpt-6-astra`). This is the third step, after the
exact id and the alias, on every inference route that resolves through the
provider handler (chat, responses, messages, systemone, images and the model
gate). Like an alias it returns the target's own rows, so recording uses the
resolved `model_public_id` and the provider receives
`provider_original_model_id`. `GET /v1/models` is unchanged. Only ACTIVE rows take part
(`ListActiveModelPublicIDs`): a retired bare row (`deepseek-flash`) neither
answers a bare request nor stops it reaching the namespaced model that
replaced it (`deepseek/deepseek-flash`). The rows come back in id order, like the
exact-id lookup (`modelKeyOrder`), so a routing tie has one fixed winner, the
one the catalog checks judge (`RoutedOffering`). Between tied offerings with
different tariffs that winner decides the charge;
[`scripts/catalog-inventory.sql`](../../scripts/catalog-inventory.sql) section 10
lists such ties.

The router's policy catalog check does not take this step. A routing policy
stores the ids it was saved with, so it accepts catalog ids only: a bare id
it stored could become ambiguous after a later sync.

| Request | Catalog | Result |
|---|---|---|
| `gpt-6-astra` | `openai/gpt-6-astra` | Served as `openai/gpt-6-astra` |
| `gpt-oss` | `openai/gpt-oss` and `groq/gpt-oss`, both servable | 404: two vendors, never guessed |
| `gpt-6-astra` | `openai/gpt-6-astra`, and `azure/gpt-6-astra` under a disabled or deleted provider | Served as `openai/gpt-6-astra` |
| `tokevo-1-preview` | `tokevo-1-preview` and `acme/tokevo-1-preview` | The exact id wins |
| `acme/gpt-6-astra` | `openai/gpt-6-astra` | 404: a namespaced id is never retried under another |
| `deep` | `hf/org/deep` | 404: only one namespace segment counts |

Vendors are counted among rows that could serve: active rows whose catalog
is listed and whose provider is active and not deleted. A duplicate nothing
can serve therefore never makes a served model ambiguous. A bare id whose one vendor has no live provider answers like that
id would ("model has no active provider").

Families a dialect already pins keep their vendor: a bare `claude-…` id
counts only `anthropic/claude-…` (the Messages retry) and a bare `jev-…` id
only `jev/jev-…` (the System One retry), on every route. Another vendor's
`acme/claude-x` therefore never answers `claude-x`. When Anthropic's row is
missing, the bare step misses and the Messages handler discovers Anthropic's
models instead, and BYOK looks up `anthropic/claude-x`. A gate test pins the
two lists together (`handlers/modelgate/bare_id_families_test.go`).

Case: the exact step matches the stored spelling, while the alias step and
this one are case-insensitive. `GPT-6-Astra` is served; `OpenAI/GPT-6-Astra`
is not, because a namespaced id only ever takes the exact and alias steps.
A case variant of a catalog id that has no namespace (`Tokevo-1-Preview`
when `tokevo-1-preview` exists) misses the exact step and is not resolved by
this one either, even when `acme/tokevo-1-preview` exists: it answers 404.

The step never scans `provider_models` by pattern: core keeps an in-memory index
of catalog ids, rebuilt after a catalog write in the same process or after the
resolution cache's 30 s TTL, which also bounds how long another replica's write
takes to reach it.

Why: the Codex app fetches its picker from the provider's `/models` in Codex's
own `{"models":[…]}` format, cannot parse Tokevo's OpenAI-shaped list, and
falls back to Codex's built-in OpenAI models, whose bare ids it then sends.
See [the Codex app](../../../tokevo-cli/docs/codex-app.md).

### Resolution cache and the model gate

Resolving a public id (the exact lookup, the alias on a miss, the namespaced
id for a bare one through its own id index, the servable provider filter) is
cached per process for **30 s**
(`domainmodel.ResolutionCache`, `ResolutionCacheTTL`). What is cached is the
servable candidate list, or which kind of miss it was ("no such model", "no
active provider"). `routingcost.Select` still runs per request, so the
request's own units still rank the candidates. A failed lookup is never
cached. The key is the trimmed lookup string plus whether inactive provider
models are allowed (only the router's policy catalog check allows them). The Messages and System One
retries under `anthropic/` and `jev/` are their own keys. The cache holds at
most 4096 entries, and lookup strings over 512 bytes are never stored.

Any repository write to `providers`, `provider_models`, `model_catalogs` or `model_aliases` bumps
a process-wide catalog version (`domainmodel.NoteCatalogWrite`), so the writing
replica drops every entry at once. **Other replicas keep theirs until the TTL
runs out.** A model, alias or provider an admin adds, enables or disables can
therefore take up to 30 s to appear or disappear elsewhere. The admin console
says so on the Providers and Provider Models pages. Nothing is shared across
replicas: no pub/sub, and Redis is not used.

`handlers/modelgate` runs this resolution for chat, messages, responses and
systemone **before** traffic-guard (`routes/v1/v1_route.go`,
`generationGuards`). Each request keeps its answer in a per-request memo, so
the dialect handler reuses it instead of resolving again. When nothing can
serve the model, the gate marks the request. That means no platform candidate,
and on the BYOK dialects an organization with no stored key
(`orgcredential.Service.OrgHasNoKeys`). Traffic-guard then skips its capacity
transaction for that request, and the handler answers its usual 404 with the
body unchanged. The gate leaves every request it cannot decide cheaply to the
full path: an unreadable or oversized body, no `model`, `tokevo/auto`, a failed
lookup, a `claude-*` id the Messages handler may still discover, an
organization that holds keys, or a principal without an organization.
`passthrough.Forward` refuses a marked request (503
`traffic_capacity_unavailable`), so a marked request can never reach an
upstream.

Consequences:

- An unknown-model 404 does not count toward RPM windows and writes no lease
  rows. After the first miss it costs no database round trip.
- It comes **before** traffic-guard's 422, 429 and 503. A body past 32 MiB
  still gets 413, because its model is never read.
- `tokevo_inference_reject_total{stage="model",code="model_not_found"}`
  still counts every one of these requests.
- Clients can send unknown-model requests without a core rate limit. The
  gateway's per-key 404 budget only observes by default (below).

#### Unknown-model replay

A repeat is cheaper still. When the gate marks a request and its handler
answers the 404, the gate records that answer (`handlers/modelgate/replay.go`):
the status, the `Content-Type` and the body. The record is keyed by route,
organization and model. The next request from the same organization that names
the same model on the same route gets the recorded answer from the gate. That
answer comes before the route's user load, before the body is validated
(`json.Valid`) and before it is parsed: only the top-level `model` is read,
with `peekModel`.

- Only an authenticated principal with an organization is replayed. An
  anonymous caller cannot reach the record.
- One organization's record never answers another organization's request,
  because bring-your-own-key makes availability org-specific.
- Before every replay the gate checks again, through its caches, that the
  model does not resolve and that the organization has no key of its own. A
  failed or positive answer drops the record and takes the full path.
  Records also end on a catalog-version bump and after
  `UNKNOWN_MODEL_REJECT_TTL` (default `30s`; `0` turns the replay off). A
  model therefore becomes servable on the replay path exactly when it does on
  the full path.
- The replayed bytes are the handler's own. A handler response that set any
  header besides `Content-Type` is not recorded.
- At most 2048 records are kept, each with a body of at most 2 KiB, for model
  ids of at most 256 bytes.

The replay has two documented differences from the full path. Both are
refusals, and neither forwards anything:

- The user load is skipped. A principal that the gateway authenticated but
  whose core user row is missing or disabled gets the 404 instead of the
  route's 401.
- A body whose top level and `model` are readable but which is malformed
  elsewhere gets the recorded 404 instead of the handler's 400. A body whose
  top level cannot be read, or whose `model` is escaped or is not a string,
  always takes the full path.

Every unknown-model 404 is also counted on
`tokevo_inference_unknown_model_total{endpoint,path}`. `path` is `handler`
for the full path or `replayed` for the gate's answer. Every such 404 is also
logged as `[inference] unknown model requested`, at most once per credential
per minute. The line names the model (truncated to 128 bytes), the
organization, the user, the principal type and the API key's row id, and how
many lines were suppressed since the last one. It never carries the body or
key material.

The gateway adds a per-key budget for inference 404s
(`GATEWAY_NOTFOUND_LIMIT_MODE`, default `observe`, and
`GATEWAY_RL_KEY_NOTFOUND_RPM`, default 120). It is checked before a request is
forwarded and charged only when core answered 404. In observe mode it counts
`tokevo_gateway_ratelimit_events_total{dimension="key_not_found",outcome="would_block"}`
and changes no response. `enforce` answers the gateway's own 429, which is not
in the route's dialect, so turning it on for the frozen routes needs its own
review. The gateway also publishes
`tokevo_gateway_request_outcome_duration_seconds{class,outcome}` beside the
unchanged `tokevo_gateway_request_duration_seconds{class}`, so latency panels
can exclude `not_found` and other refusals.

The golden tests are `routes/v1/unknown_model_golden_test.go`, which pins the
four dialects' 404 bodies, zero capacity transactions and the new order, and
`routes/v1/unknown_model_replay_test.go`, which pins a byte-identical replay
with no user load.

## Auto routing: `tokevo/auto`

`tokevo/auto` is a virtual model (`domain/modelrouter`): a request naming it is
served by a real catalog model chosen **per request**, and from the moment of
the choice it *is* a request for that model. The chosen catalog id replaces the
requested one before the dialect handler resolves it
(`handlers/modelroute.Resolve`, called by chat, messages — including
`count_tokens` — and responses), so admission, usage limits (a model-scoped
limit on the chosen model applies), pricing, the Claude Pool, the byte-for-byte
forward and the usage row are exactly those of a request that had named it.
`token_usage.model` is the chosen model; nothing is recorded under
`tokevo/auto`.

**Policy.** `model_router_policies` holds one platform
default (`organization_id` NULL) and at most one row per organization. An
organization's row replaces the default entirely: it can narrow the candidates,
change the bar, or switch the virtual model off (`enabled = false`) for that
organization alone. With no enabled policy, `tokevo/auto` is resolved like any
other id and answers the same 404; it is also not listed. A policy is:

| Field | Meaning |
|---|---|
| `tiers` | 2–6 tiers, **cheapest first**: `{name, description, models[]}`. The description is what the classifier judges the request against; `models` (1–8 catalog ids) are candidates in preference order. The tier list is the candidate list, its ordering and the quality ceiling at once |
| `classifier_model` | A catalog model served by a provider of kind `jev` (default `jev/jev-latest`) |
| `min_confidence` | Below it, the classified tier is escalated one step (default 0.5) |
| `classifier_timeout_ms` | 100–10000 (default 1500); past it the fallback tier serves |
| `fallback_tier` | Serves requests the classifier could not judge; empty = the strongest tier |
| `tasks` | 0 or 2–12 kinds of work `{name, description}` the classifier names alongside the tier; `defaults.tasks` offers ten (chat, coding, frontend, debugging, architecture, security, math, writing, research, other). Empty asks no task question |
| `tiers[].strengths` | Per candidate, the kinds of work it goes first for within its tier: `{"anthropic/claude-fable-5": ["coding", "frontend"], "openai/gpt-6-astra": ["math", "research"]}` |
| `task_min_confidence` | Below it the classified kind is recorded but does not reorder (default 0.5) |
| `prefer_native_api` | Order a tier's candidates so a request tries the family of the API it speaks first (default off) |
| `escalate_on_correction` | A follow-up the classifier judges a correction of the previous answer starts one tier above the tier that gave it (default off, `defaults` offers on) |
| `sticky_min_context_tokens` | From this request estimate on, a new turn of a session stays on the previous turn's model rather than moving to the same or a cheaper tier (0–2000000; 0 = off, the default; `defaults` offers 20000) |

Saving validates the shape and the catalog: the classifier must be a `jev`
model, every candidate a catalog model that is **not** one (Jev does not
generate text).

**Classification.** One TypeSafe System One call (`infra/jevclassifier`, through
the same `ForwardPassthrough` as every dialect — the provider's stored
credential, capacity reservation and 429 cooldown) asks one Choice question over
the tier names with the tier descriptions as criteria. The `state` is
`{request, earlier_requests}`: the latest **human-authored** turn and up to two
before it, read from `messages[]` (chat, Anthropic) or `input` (responses).
Tool results, assistant turns, system prompts and images are left out, as are
the blocks coding agents inject into user turns (`<system-reminder>`,
`<environment_context>`, `<user_instructions>`, local-command echoes); a turn
that is nothing but those is not a human turn. The request is cut to 4000
characters (head and tail), each earlier turn to 600. The earlier turns are what
keep a bare follow-up ("yes, do it") on the tier of the conversation it
continues.

**What leaves the deployment.** Enabling a policy sends that extracted text —
the latest human turn and up to two before it, nothing else from the body — to
the classifier's provider (TypeSafe, api.typesafe.ai) on every classification.
TypeSafe states that Jev is not trained on customer requests and offers zero
data retention to enterprise customers (docs.typesafe.ai/models#data-handling);
whether that is enough is a per-deployment decision to make before switching a
policy on.

A failed classification (error, timeout, a non-200 answer) routes to the
fallback tier and skips the classifier **for that policy** for 30 seconds, so an
outage costs one timeout per policy rather than one per request, and an
organization whose own timeout is too short backs off alone. A request whose
caller went away does not count as a failure. Previews always call the
classifier. `count_tokens` never does: it reuses a classification of the same
turns when there is one and otherwise takes the fallback tier
(`classifier_skipped`), because it generates nothing to justify the call.

**Continuations.** A Responses request with `previous_response_id` continues a
conversation the provider holds, and its own text ("yes, do it") says little
about it. The response route (`response_routes.model_public_id`) remembers which catalog model produced each response id, so the
follow-up stays on that model (`continuation`) while the policy still lists it
and it passes every check. Otherwise it is classified as usual but restricted
to candidates on the provider that holds the conversation (`other_provider`
rejections); only when that provider serves no candidate is it routed without
the pin (`continuation_unpinned`). The Conversations API's `conversation` id is
not tracked.

The classification is cached per process on (caller scope, policy scope,
owning organization, revision and classifier model, extracted state), so every
tool-loop request of one human turn reuses the first answer and stays on one
model; the classifier is stable but not bit-identical across calls. The caller
scope is the requester's organization (or, with none, its user and API key):
under the platform default policy, two organizations sending the same text are
two classifications, never one shared answer. User, team, key within an
organization and session are not in the key, since none changes the answer;
access policies and the context window are applied per request after
classification. An entry lives 15 minutes from its last use, capped at one
hour from the call, so a long agent turn is not reclassified halfway through
and an answer from a classifier version `jev-latest` has moved past does not
live forever. Identical concurrent misses on one replica share one classifier
call (`coalesced` in the record, with `cached`): it runs detached from every
caller, so a client that disconnects stops waiting without cancelling it for
the others, and it is bounded by the policy's `classifier_timeout` plus 100 ms,
after which every waiter takes the fallback tier and the backoff starts. A
failed call is handed only to the requests waiting on it and is never cached.
The call is not metered as its own usage row: its input tokens
(about 500–700, at 42 µUSD per 1K) and latency are recorded on the decision of
the request that made it — a cached or coalesced decision records neither, so a
sum counts each call once. The classification runs before admission, so a caller refused
for credit or limits has still cost one classification; the traffic guard,
which runs first, bounds that.

**Dialects.** Tokevo forwards each dialect byte-for-byte and has no per-model
dialect catalog, so a candidate is checked for being servable, not for speaking
the request's dialect. A policy's candidates must be models the organization's
clients can reach on the dialects they use — for Claude Code (`/v1/messages`),
models a Messages-speaking provider serves. A request routed to a model that
cannot answer that dialect fails exactly as a request naming that model
directly would.

**Kinds of work and strengths.** A policy with `tasks` asks a second Choice in
the same System One call — "what kind of work does the `request` mainly ask
for? Judge the work the user wants done, not the subject they mention" — over
the task descriptions (one call, about 300 more input tokens).
When its confidence reaches
`task_min_confidence`, each tier walked tries its candidates **strong at that
kind first**, in their listed order, then the rest; below the floor, or when
the call failed, the tier's own order serves. `prefer_native_api` then breaks
ties by the request's API: `anthropic/*` models first for Messages (Claude
Code), `openai/*` first for Responses, nothing for Chat Completions (every
family's second API). The catalog id's vendor prefix is the signal, because one
router provider commonly serves every family on every API. The decision records
`task`, `task_confidence`, `task_applied` and `picked_by` (`strength` or
`native_api` when a preference moved another model ahead of the tier's first
servable candidate; absent when the order decided). Strengths are the
administrator's claim; the routing report's kind-of-work × model table
(`task_models`) is the evidence to set them from.

**Follow-ups: corrections and stickiness.** On a request with earlier human
turns the same call also asks a Noul — "is the `request` a complaint,
correction or retry because an earlier answer was wrong, incomplete or did not
work?" — when the policy uses either follow-up setting below
(`escalate_on_correction`, or `sticky_min_context_tokens`, because a
correction must not stick); a policy with neither asks nothing new and routes
exactly as before (about 90 more input tokens).
At probability 0.5 or more the decision records `correction`. The router keeps
a **per-session memory** of routes (in process, 16384 sessions globally,
1024 per authenticated organization, 2 hours; organization-less requests instead
receive a separate 1024-entry bucket per authenticated user/API-key pair): the
session is the client's own id — the one the usage row records as
`client_session_id` (`X-Session-Id` and the other session headers, Claude
Code's `metadata.user_id` and, when the body has none, its `X-Claude-Code-Session-Id` header, Codex's `prompt_cache_key`) — else a hash of the
conversation's first human turn when it has at least 24 characters (a "hi"
opens too many conversations to name one), always scoped to organization,
user and API key. The memory holds the latest routed turn and the one before, so every
tool-loop request of a turn sees the same previous turn. With
`escalate_on_correction`, a correction starts at the tier above the one the
previous answer came from (the strongest stays the strongest) unless the
classifier already chose higher (`correction_escalated`). With
`sticky_min_context_tokens`, a turn whose estimate reaches it and whose tier is
the same as the previous turn's or cheaper stays on the previous model when it
still passes every check, because moving would forfeit that model's prompt
cache — a stronger tier still wins, and a correction never sticks. `sticky` is
set only where that changed the model the walk chose.
`count_tokens` calls and previews are no turn of any session; the preview takes
`previous_model` and `context_tokens` instead. A replica remembers only the
sessions it served, so a session spread over replicas loses the memory for a
turn, never correctness.

**Candidate walk.** From the chosen tier upward (stronger), then downward, the
first candidate that passes every check serves — within each tier in the order
the preferences above give:

| Rejection | When |
|---|---|
| `unavailable` | The id does not resolve to an active provider model on an active provider |
| `not_generative` | It resolves to a `jev` provider |
| `access_policy` | An enabled **block**-mode access policy on the subject's platform, org, team, user or API-key attach point refuses it (an observe-mode refusal dispatches and sets `access_policy_observed`) |
| `context_window` | The request estimate (body bytes / 4) exceeds the model's `token_limits.context_length` |
| `other_provider` | A continuation's conversation is held by another provider |

A candidate refused only for its window is kept as a last resort
(`context_window_ignored`), because bytes/4 overstates real tokens. No
candidate at all answers **403** when every candidate was refused by an access
policy and **503** otherwise; so does a failure to load the access policies —
the router fails closed rather than dispatch a model it cannot show is
permitted. Access policies are read by this walk only; direct model requests
still do not consult them.

Each core process caches a subject's access policies and an organization's
effective routing policy for 15 seconds, so a change reaches every replica
within 15 s. A routing policy saved through the admin API applies at once on the
replica that saved it. Candidate checks resolve through the 30 s resolution cache ([Resolution cache and the model gate](#resolution-cache-and-the-model-gate)), so a provider or provider model switched on or off elsewhere reaches them within 30 s.

| Reason | Tier used |
|---|---|
| `classified` | The classifier's choice, at or above the floor |
| `low_confidence_escalated` | One tier above the classifier's choice |
| `classifier_failed` | The fallback tier (error, timeout, an option that is not a tier) |
| `no_request_text` | The fallback tier (no human text in the body) |
| `classifier_skipped` | The fallback tier (`count_tokens` with no earlier classification of its turns) |
| `continuation` | The model that produced the previous response (Responses `previous_response_id`) |
| `correction_escalated` | One tier above the tier that gave the corrected answer (`escalate_on_correction`) |

**Record.** The decision is `token_usage.routing_decision.model_route`:
`requested`, `model`, `tier`, `classified_tier`, `reason`, `confidence`,
`probabilities`, `classifier`, `classifier_version` (the versioned model that
answered, e.g. `jev-1.13.0`), `classifier_latency_ms`,
`classifier_input_tokens`, `classifier_error`, `cached`, `coalesced`, `policy_scope`,
`policy_version`, `tier_rank` (the tier's position, 0 = cheapest), `task`,
`task_confidence`, `task_applied`, `picked_by`, `correction`,
`correction_probability`, `previous_model`, `previous_tier`,
`previous_tier_rank`, `sticky`, the
`rejected` candidates (at most 16), and `baseline_model` — what the request
would have run on had every request gone to the strongest tier: the model
itself when it did, otherwise that tier's first candidate that passes the
checks a pick applies (servable, permitted, fits the context window) — one the
request never reached is checked for it. Both writers of the usage row price
the request's own tokens at the baseline and add `baseline_cost_usd` (a decimal
string, `tokenusage/route_baseline.go`) when the baseline has a catalog price:
the analytics recorder when the served cost is a catalog price too (never a `byok_internal` row: an organization key's internal price would report its discount as a saving), and the
billing settlement when the row's charge is a capture's full rated figure — not
for a shadow observation, a release or a capture capped at its ceiling
(`billingsettle/route_baseline.go`). The `/v1/usage/*/requests` rows carry a
`model_route` summary (`requested`, `tier`, `classified_tier`, `reason`,
`confidence`, `cached`, `baseline_model`, `baseline_cost_usd`, `task`,
`picked_by`, `correction`, `previous_model`, `previous_tier`, `sticky`) and accept
`routed=true`, `route_tier` and `route_reason` filters; the response carries
`X-Tokevo-Routed-Model: <chosen id>`; the provider's body is unchanged.

**Routing report.** `GET <analytics surface>/routing` (every surface: `me`,
team, org member, org admin, platform; 92-day windows, `granularity=hour|day`)
reads the routing records of the scope and window in one `GROUPING SETS` scan
(`tokenusagerepo/routing_insights.go`, domain `routinginsights`):

| Section | What it says |
|---|---|
| `totals` | Routed requests and their share of `all_requests`, spend, **savings** (`baseline_cost_usd − baseline_spend_usd` over the `baseline_requests` whose both prices are known), error and truncation (`finish_reason` length/max_tokens) rates, escalations, fallbacks |
| `totals.classifier` | Calls (first decisions; a cached one made none), input tokens, p50/p95 latency, cost at the classifier's catalog price (null when unpriced), fallback / reused / escalated shares |
| `by_tier`, `by_model` | The same metrics per tier (ordered by `rank`, cheapest first) and per served model (top 25 by requests, the rest in `model_remainder`), with p50/p95 latency, TTFT and mean confidence |
| `series` | Requests, spend and baseline per bucket per tier |
| `reasons`, `confidence` | The decision reasons, and ten confidence buckets |
| `rejections` | Candidates passed over, by model, tier and reason (top 50) |
| `policies` | Each policy revision seen in the window, with first/last use — change markers for the series |
| `by_task`, `task_models` | The same metrics per classified kind of work (`""` = none), and per kind × served model with the share taken of the kind's own requests (top 120 pairs) |
| `picked_by` | How often a strength or the API preference, rather than the tier's order, chose the model |
| `totals.sessions` | Follow-up turns the correction question was asked on (first requests only: a cached tool-loop repeat is the same turn, and a turn whose human text exactly matches one already classified reuses that answer and is not counted either), corrections and their rate, how many had a remembered previous route, corrections escalated (each turn once, like the corrections), and requests kept on their model (`sticky`, with its share) |
| `by_previous_tier`, `by_previous_model` | Follow-ups and corrections charged to the route that answered the turn before — a high rate after a cheap tier is the sign it is sent work it cannot do |
| `recent_corrections` | The 20 latest corrected follow-ups (previous route → the one that served the correction, kind, probability, request id); only on surfaces with a `/requests` listing (`me`, org admin), `null` on the team, org-member and platform surfaces |

Apart from `recent_corrections` it is aggregates only, so the platform surface serves it too (one
organization's totals with `organization_id`); the rows behind a figure are the
`/requests` listing's, where the surface has one. Savings are a list-price
estimate: the same tokens at the baseline model, not what that model would
have produced. The customer app shows it as **Analytics › Auto routing**
(Advanced); the console shows the platform aggregate on **Models › Auto
router** and in **Usage analytics**.

Not in scope: learned or cost-model selection (the tier list is the only
selection input), USD budget ceilings (usage limits already cap spend), and a
shared session memory — each replica remembers its own sessions, so below
`sticky_min_context_tokens`, or on another replica, a new human message may land
on a different model and start a new provider-side prompt cache.

## Virtual models

A virtual model is a platform-wide model id, for example `acme/high`, that
names an ordered chain of catalog models
([ADR-0005](../../../docs/adr/0005-virtual-models-fallback.md)). Clients call the id, and
the admin can change the chain without changing what clients call. A platform
admin manages them on **Models › Virtual models** or at
`/v1/admin/models/virtual`.

| Field | Meaning |
|---|---|
| `id` | Lowercase with a namespace (`acme/high`). It cannot be a catalog model id, a model alias or `tokevo/auto`, and it cannot change |
| `candidates` | 1 to 8 catalog model ids in fallback order. A virtual model cannot be a candidate |
| `fallback_on` | Upstream statuses that move to the next candidate. Allowed: 401, 403, 404, 429, 500, 502, 503, 504, 529. Default: 429, 500, 502, 503, 504, 529. A 400 is never retried |
| `max_attempts` | Candidates one request tries, 1 to 8. Default: the chain length |
| `enabled` | Off answers 404, like an unknown model |

**On `/v1/messages`** (`messages/virtual.go`):

1. The chain is resolved in order. A candidate with no active offering is
   skipped without an attempt, up to `max_attempts` servable candidates.
2. Each candidate is forwarded as its own request: its own admission at its own
   price, its own limit reservation and capacity lease, and its own Claude Pool
   session. Only the `model` value differs between attempts.
3. An upstream status in `fallback_on`, received before core commits the
   response, abandons the candidate (`passthrough.Admission.AbandonOnRejection`).
   A transport failure counts as 502. Within a candidate, the Claude Pool
   rotates its accounts first; the candidate is abandoned only after the pool
   declines.
4. An abandoned attempt is recorded as a failed request (its status, no tokens,
   `error_class = fallback`) and settled like any upstream error, so its hold is
   released and nothing is charged (`RecordAbandoned`).
5. The last candidate's answer reaches the client as sent. Nothing is retried
   once the response has started, so an overload reported inside a started
   stream is not covered.

`count_tokens` uses the first servable candidate without fallback. The
organization's own keys (BYOK) are not consulted: a virtual model is served on
Tokevo capacity.

**On `/v1/chat/completions` and `/v1/responses`**, a virtual model is served by
its first servable candidate, without fallback. A Responses continuation never
moves to another provider.

**Attribution.** The response carries `X-Tokevo-Virtual-Model`,
`X-Tokevo-Routed-Model` (the catalog model that answered) and
`X-Tokevo-Fallback-Attempts`. The usage row, price and limits are the serving
model's.

**Listing.** `/v1/models` lists an enabled virtual model when at least one of
its candidates is listed for the caller. Its context window and completion cap
are the smallest among its candidates, as for `tokevo/auto`.

**Cache.** Each replica serves virtual models from a snapshot refreshed every
30 seconds and at once after a write on that replica. A failed refresh keeps
the last snapshot.

**Not covered.** Dialect translation: every candidate must accept the
request's API, so a Claude Code chain needs models served over Anthropic
Messages. A fallback serves the turn on another model, so the provider's prompt
cache misses for that turn; the conversation itself is resent by the client.

## Public endpoints

### `GET /v1/models`

`FindAllActiveProviders` → `ListActiveProviderByIDs`. A row is listed only when
the provider model is active, its provider is active and not deleted, and its
catalog (when it has one) is active and not deleted. The catalog check matters
because `PATCH /v1/admin/models/catalogs/*modelPublicId` with `active: false`
does not cascade to the catalog's provider models; only `bulk-toggle` does.
Two shapes, selected by the `X-PROVIDER-DATA` header:

| Header | Shape |
|---|---|
| `X-PROVIDER-DATA: true` | One row per provider model, plus `provider_id`, `provider_vendor`, `provider_name` |
| anything else | One row per merged canonical model |

Row: `id` is the canonical `vendor/model` key, `object: "model"`, `created` is
the provider model's creation time, `owned_by` is the provider display name,
plus `model_display_name`, `category`, `category_order_number`,
`model_order_number`. Rows with order number `0` sort last.

Both shapes also carry what a caller needs to choose and budget a model, when
the catalog knows it (each key is omitted otherwise, so the OpenAI shape is
unchanged for a bare row):

| Key | What |
|---|---|
| `pricing` | Decimal strings, never floats, derived by integer arithmetic from the catalog's micro-USD price lines. Per-token: `prompt`, `completion`, `input_cache_read`, `input_cache_write`; per-unit: `request`, `image`, `web_search`, `internal_reasoning`; `currency`; and `per_million_tokens` with the same token prices in USD per million, the unit the admin console prices in. |
| `context_length`, `max_completion_tokens` | From the provider model's token limits. |
| `max_input_tokens` | The same value as `context_length`, under the name Anthropic's model list and Claude Desktop's gateway discovery read: Cowork offers a model's 1M context only when it is at least 1,000,000. |
| `capabilities` | `thinking_mode`, `auto_mode`, `reasoning_efforts` from the provider model; `vision`, `tools`, `reasoning` from the catalog's Capabilities checkboxes (`supports_images`, `supports_tools`, `supports_reasoning`). Each is omitted when false; the block is present only when at least one is set. |
| `architecture` | `input_modalities`, `output_modalities` in OpenRouter's shape. Input is the catalog's declared list as written, extended by any modality Vision, Audio or Video Support implies; with no declared list, it is `text` followed by the modalities those flags imply. `text` is never added to a declared list, so an audio-only model stays audio-only. Omitted when the catalog declares nothing, so an unfilled catalog reads as unknown rather than text-only. Coding clients that configure per-model modalities (OpenCode's `modalities.input`) refuse image input without `image` here. |

A caller arriving from another gateway can read `pricing.prompt` the way it
did there; a human compares `per_million_tokens`; both come from the same
integers accounting charges.

An empty catalog returns **200 with an empty list, not 404** — OpenAI-compatible
clients treat 404 as a hard failure.

When the caller's organization has an enabled [auto-routing](#auto-routing-tokevoauto)
policy, both shapes end with a `tokevo/auto` row (`display_name`
"Tokevo Auto", `owned_by` "Tokevo"; the provider-data shape names provider
`tokevo`). Its `context_length` (and `max_input_tokens`) and `max_completion_tokens` are the
**smallest** among the policy's candidates, since any of them may serve the next
request; it carries no `pricing`.

### `GET /v1/models/catalogs/*modelPublicId`

Wildcard param so ids containing `/` work. Answers only for a catalog
`/v1/models` would list: 404 when the catalog is inactive or deleted, or when no
active provider model under an active provider serves it. Also 404 when the
catalog is `experimental` and the caller lacks the `experimental_models` feature
flag, or when `requires_feature_flag` is set and the caller lacks that flag.

When the catalog row has no `context_length`, the response carries the
**smallest** `token_limits.context_length` among those serving provider models,
the window `/v1/models` lists; tokevo-cli reads this endpoint first. The admin `GET /v1/admin/models/catalogs/*modelPublicId` returns the
stored value only, inactive catalogs included, so the console edits what is saved.

### `GET /v1/models/providers`

All active providers. Returns a **bare JSON array**, not the
`{object, data}` wrapper the swagger annotation claims. Each entry includes
`base_url`, `endpoints` and the **full `metadata` map** — so `provider_tier`
and the capability hints are visible to any authenticated caller.

## Admin endpoints

See [api.md](./api.md) for the full path list. Behavioural notes:

| Endpoint | Notes |
|---|---|
| `GET /v1/admin/models/catalogs` | Paginated `{data, total, limit}`; filters `status`, `is_moderated`, `active`, the `supports_*` booleans, `family` |
| `POST /v1/admin/models/catalogs/bulk-toggle` | Enables/disables **provider models** by catalog. Empty `catalog_ids` means all catalogs; `except_models` is capped at 1000 |
| `PATCH /v1/admin/models/catalogs/*modelPublicId` | Sets status `updated`; display-name changes cascade to provider models; an empty `requires_feature_flag` clears it |
| `GET /v1/admin/models/provider-models` | Filters `provider_id`, `model_key`, `active`, `supports_images`, `search` |
| `POST /v1/admin/models/provider-models/bulk-toggle` | `{enable, provider_id?, except_models[]}` |
| `GET /v1/admin/models/aliases` | `{data[], total}` — every published alias; `shadowed` is true when a synced model now uses the alias as its id |
| `PUT /v1/admin/models/aliases/*modelPublicId` | `{alias}`; publishes or replaces the model's one alias. 400 bad shape, 404 unknown model, 409 collision |
| `DELETE /v1/admin/models/aliases/*modelPublicId` | 204; 404 when the model has no alias |
| `GET` / `POST /v1/admin/models/virtual` | `{object, data[]}` / create a [virtual model](#virtual-models): `{id, display_name?, description?, enabled?, candidates[], fallback_on?, max_attempts?}`. 400 invalid, 409 the id collides with a model, an alias or another virtual model |
| `GET` / `PUT` / `DELETE /v1/admin/models/virtual/*virtualModelId` | One virtual model; `PUT` replaces everything but the id. 404 when unknown |
| `GET /v1/admin/providers` | Adds `model_count` and `model_active_count`; `?search=` is free-text |
| `POST /v1/admin/providers` | Rejects a duplicate vendor unless the existing provider's kind is `custom`. `selected_model_ids: []` skips sync entirely |
| `DELETE /v1/admin/providers/:providerPublicId` | 204 |
| `GET /v1/admin/models/router` | `{defaults, platform, organizations[]}` — every [auto-routing](#auto-routing-tokevoauto) policy plus the defaults a new one starts from (a three-tier template) |
| `PUT /v1/admin/models/router/platform` | Creates or replaces the platform default; 400 names the invalid field or the model that is not in the catalog |
| `PUT` / `DELETE /v1/admin/models/router/organizations/:organizationId` | One organization's override; 404 for an unknown organization, and for a DELETE with no override |
| `POST /v1/admin/models/router/preview` | `{prompt, earlier_prompts?, organization_id?, policy?, dialect?, previous_model?, context_tokens?}` → the decision, classifier call included, without forwarding, caching or session memory. `dialect` (`chat`, `messages`, `responses`) is what `prefer_native_api` orders by; `previous_model` and `context_tokens` stand in for a session's previous turn and size. `policy` previews a draft after the same checks a save makes |

## Byte-for-byte forwarding

Every request on the three frozen dialects has its body forwarded to the selected
provider **byte-for-byte**, unconditionally and with no per-provider switch. Only
two edits are made (`RewriteBody`): the provider's own model id, and
`stream_options.include_usage` on a streaming Chat Completions body. A guardrail
policy's mask or cloak is the one organization-configured edit beyond them.

`model`, `stream` and `stream_options` are read as a provider reads them: exact
key names only, escapes decoded, and the last value of a repeated key wins. A
top-level key that differs from one of them only in letter case (`Model`,
`STREAM`) is refused with 400, because providers disagree on whether it counts.
Inside a nested object these names mean nothing and are forwarded as sent. Every top-level `model` is replaced, and usage is
requested when any `stream` is `true`. A metered Chat Completions body whose
`stream` is neither a boolean nor `null` is refused with 400, since its usage
might not be reported.

Implementation: `handlers/passthrough/passthrough.go` (the decision + metering)
and `infra/inference/passthrough.go` + `passthrough_usage.go` (the forward + the
usage scanner).

### The body is parsed once

The model gate, traffic-guard, the dialect handler and `passthrough.Forward`
all read facts from the same captured body. Each fact is read once per
request and shared through the gin context, keyed to the
captured buffer itself (a different buffer is always read afresh):

- the JSON-object check (`IsJSONObjectRequest`) and the body shape (model,
  stream, output bounds, `n`, and the client session usage metadata records;
  `ModelOfRequest`), used by the gate, the handler and `Forward`;
- the token-reservation parse (`trafficlimit.ReservationPlan`): traffic-guard
  plans on the captured body and `Forward` prices the body it sends from that
  plan. The model and `stream_options` rewrite touches none of the fields the
  plan reads, so the figure is exactly what a fresh estimate of the rewritten
  body gives; the byte length and multimodal markers are re-checked on the
  body sent.

The body sent upstream and every figure derived from it are unchanged; tests
pin each shared value against the function it replaced.

### What is forwarded

**Body**: the raw captured bytes, unmodified apart from the upstream `model`
substitution and, on a metered Chat Completions stream,
`stream_options.include_usage`. When the organization's guardrail policy masks
or cloaks a match, whole JSON string values are replaced and every other byte is
kept ([guardrails](./guardrails.md#on-the-request-path)). `Content-Length` is
recomputed to describe what is actually sent, not whatever the caller declared.

**URL**: `strings.TrimRight(selectedURL, "/") + "/" + strings.TrimLeft(path, "/")`,
where `path` is the dialect suffix only (`/messages`, `/chat/completions`,
`/responses`, `/systemone`) and the `/v1` comes from `base_url`.

**Headers stripped from the caller's request:**

| Group | Headers |
|---|---|
| Hop-by-hop | `Connection`, `Keep-Alive`, `Proxy-Authenticate`, `Proxy-Authorization`, `Te`, `Trailer`, `Transfer-Encoding`, `Upgrade` |
| Caller credentials | `Authorization`, `X-Api-Key`, `Cookie`, `X-Auth-Method` |
| Caller identity (set by core's auth middleware) | `X-Principal-Id`, `X-User-ID`, `X-User-Subject`, `X-User-Username`, `X-User-Email`, `X-Scopes`, and every `X-Tokevo-Authz-*` header |
| The caller's network path (addresses, public host, proxies) | `Forwarded`, `Via`, `X-Forwarded-*`, `X-Real-Ip`, `Cf-*`, and the client-address headers of other proxies and content networks |
| Tokevo client metadata (read by core for attribution, by no upstream) | `X-Tokevo-Launch-Id`, `X-Tokevo-Run-Id`, `X-Tokevo-Workload-Class`, `X-Client-Name`, `X-Tokevo-Tag`, `Tokevo-Tag`, `X-Tokevo-Capture` |
| Recomputed | `Content-Length` |

**Everything else is forwarded verbatim** — including `anthropic-version`,
`anthropic-beta`, `Accept`, `Content-Type` and unknown custom headers. Three
are kept on purpose. `X-Claude-Code-Session-Id` is kept because the upstream
relay uses it for
session affinity. The `anthropic-*` family is part of the Messages API.
`x-codex-turn-metadata` (Codex's installation id, git remote and commit) is
kept because the relay reads it, can scrub its identity fields, and forwards
it upstream. Stripping it here would change what the relay sends upstream. Its
privacy lever is Codex's own analytics setting or the relay's scrubbing.

**Headers added**: the provider credential, keyed per provider kind (or the
Claude Pool's chosen credential on an eligible Anthropic request — see
`domain/claudepool`). `Anthropic-Version: 2023-06-01` is added only if the
caller did not already send one.

**Response**: upstream headers are mirrored minus hop-by-hop, so SSE framing,
content type and rate-limit headers survive. The body is copied through a
`flushWriter` that flushes after every write, so SSE chunks are not buffered.

Every successful SSE response gets `X-Accel-Buffering: no`, compressed or
not, and even if the upstream sent its own value: that header was meant for
the upstream's proxy, not Tokevo's edge.

An SSE response sent as plain text (no `Content-Encoding`) also gets a
`: keep-alive` comment whenever the upstream has been silent for
`STREAM_KEEPALIVE_INTERVAL` (15s). The comment goes straight to the client,
only between events, and never reaches the usage scanner or the first-byte
time (`passthrough_keepalive.go`). A compressed stream gets none, because
plain text written into it would corrupt the client's decoder.

Timeouts:

- `STREAM_TIMEOUT` (3600s) bounds the whole exchange, including the drain
  after a client hangs up.
- `STREAM_IDLE_TIMEOUT` (300s) is armed when the request is sent. It ends an
  exchange whose upstream sent nothing for that long: no headers (a
  non-streaming answer included), then no body byte. Before headers the
  forward fails; after headers the row records `upstream_error`. An event that
  carries a non-empty top-level `error` records the same.

**Early commit** (`passthrough_commit.go`). Some upstreams send no response
headers until their first token, so there is nothing to keep alive. For a
streaming request (`PassthroughRequest.Stream`) on chat, messages or
responses, core waits `STREAM_EARLY_COMMIT_AFTER` (30s) for the upstream's
headers:

- **An upstream that answers inside the window** is relayed exactly as above,
  with its real status and headers. That includes every fast 429, 401 and
  400.
- **Past the window, core commits the stream itself.** It sends a `200`
  `text/event-stream` with Tokevo's own headers, one keep-alive at once, and
  more every interval.
- **When the upstream answers after the commit:**
  - an event stream is relayed as usual (decoded, if the provider
    compressed it);
  - an error status ends the stream with one error event in the dialect's
    own mid-stream error shape (`streamErrorEvent`), and the forward still
    returns the upstream's real status for the usage row;
  - a whole non-streaming answer (a provider that ignored `stream: true`) is
    re-sent as the stream the dialect would have produced
    (`synthesizeStream`, with the delta events clients render text from), so
    the client receives what the row charges for.
    If the body isn't that dialect's answer, the stream ends with an error
    event and the row keeps no usage evidence, so nothing is charged for an
    answer the client never got.
  - an encoding core cannot decode (it promised the client a plain stream)
    stops the upstream at once and ends the stream with an error event, not
    charged.
- **If no upstream status is ever obtained** (transport failure, idle timeout),
  the forward returns `CommittedStreamError`. `passthrough.Forward` records it
  like any failed forward (a 502 row, the reservation handed back), but
  renders nothing, because the client already has its answer.
- **The upstream's own response headers can't reach the client after a
  commit.** This covers its rate-limit headers and its request id. They stay
  on `usage.ResponseHeader` for the credential source. The usage row's
  `upstream_request_id` is the gateway id the client did see
  (`PassthroughUsage.EarlyCommitted`), so Insights still joins it to Claude
  Code's `api_request` event.

All three stream settings are read on every forward, so an admin edit applies
without a restart.

### The streaming usage scanner

`usageScanner` (`infra/inference/passthrough_usage.go`) sits on the tee side of
an `io.TeeReader`, so it sees exactly the bytes the client receives and cannot
alter them.

`Write` **never returns an error and never short-writes** — a short write would
make `io.Copy` abort and truncate the client's response.

Buffering is capped at 1 MiB:

| Mode | Strategy |
|---|---|
| Non-SSE | Keep the head; past the cap set `truncated`, and `Usage()` then returns empty rather than mis-parse a partial document |
| SSE (`Content-Type` contains `text/event-stream`) | Keep a sliding **tail**, compacted only past 2 MiB — eager trimming would be O(n²) in memmove |

Parsing: non-SSE unmarshals the whole buffer; SSE splits the tail on newlines,
keeps `data:` lines, skips blanks and `[DONE]`, and silently ignores unmarshal
failures (a truncated first line is expected once the tail window slides).

Fields read, all as `*int` so absent is distinguishable from zero:

| Dialect | Fields |
|---|---|
| Anthropic | `usage.input_tokens`, `usage.output_tokens`, `usage.cache_read_input_tokens`, `usage.cache_creation_input_tokens` and its TTL split `usage.cache_creation.ephemeral_5m_input_tokens` / `ephemeral_1h_input_tokens` (their sum stands in when the flat figure is absent), plus the nested `message.usage.*` from the `message_start` event |
| OpenAI Chat Completions | `usage.prompt_tokens`, `usage.completion_tokens`, `usage.prompt_tokens_details.cached_tokens` |
| OpenAI Responses | `response.usage.input_tokens`, `output_tokens`, `input_tokens_details.cached_tokens` |

`mergeWireUsage` keeps the **larger** of each counter across events, which is
how Anthropic's split stream reassembles — `input_tokens` arrives in
`message_start`, the final `output_tokens` in `message_delta`. `model` is
captured for observability and never used to rewrite anything.

`Found` is set only when a counter was actually seen. When a provider reports
nothing, `Forward` skips recording rather than writing a zero-token row that
would look measured.

### Fail-closed when the raw body was not captured

Forwarding needs the untouched request bytes, which only exist if the route ran
`middlewares.CaptureRawBody` before binding. The generating routes do:
`/v1/chat/completions`, `/v1/messages`, `/v1/responses`, and the id-addressed
`/v1/responses/:response_id` sub-resources (which pass `AllowEmptyBody: true`,
since a GET or DELETE has no body to require). `/v1/messages/count_tokens`
still forwards, and still needs the capture, even though it is never billed.

If the raw body is unavailable, and the route does not allow an empty one,
`Forward` logs a warning and returns `handled=false, err=nil`.
`handled=false` means the caller (`handlers/chat`, `handlers/messages` or
`handlers/responses`) renders its own 500 and nothing was written to the
response. Forwarding a body that was not captured would send an empty request
upstream, which is worse than refusing.

The body is missing in three cases: the route never called `CaptureRawBody`, the read
errored, or the body exceeded `MaxRawBodyBytes = 32 MiB`. An oversize body is
deliberately not rejected either — binding is left to produce the endpoint's own
error shape.

### Upstream failure

Once forwarding has started and `ForwardPassthrough` returns an error, `Forward`
returns `handled=true` with a `ForwardError` and writes nothing. Each caller
renders its own envelope with **HTTP 502**. `ForwardError.ClientMessage()` is
the fixed string `"upstream request failed"` — deliberately generic, because
`client.Do` failures surface as a `*url.Error` whose text embeds the provider's
internal scheme, host, IP and port. The real cause is logged server-side only.

### What is still recorded

Byte-for-byte forwarding does not mean unmetered. Usage-limit reservations
(spend caps) are taken and discharged the same as any other producer — see
`admitForward` in `handlers/passthrough/passthrough.go` — and request archives
(`handlers/passthrough/archive.go`) capture the forwarded request bytes and
the first `ArchiveCaptureBytes` of the provider's response for chat, messages
and responses alike, when archival is enabled. Token usage is recorded with
`Source = "proxy"` (or `"passthrough"` on a route without its own billing
classification) and `RoutingTarget` set to the provider's own model id. See
[usage-metering.md](./usage-metering.md).

## Embeddings

Embeddings are metadata only: the `embedding` category, the `model` and
`dimension` metadata keys and the `supports_embeddings` filter exist, but there
is no `/v1/embeddings` route.

## Related

- Endpoint list and auth shapes: [api.md](./api.md)
- Pricing, cost and metering: [usage-metering.md](./usage-metering.md)
- Image generation providers: [media.md](./media.md)
- Self-hosted inference as a provider: [remote-llm-provider.md](./remote-llm-provider.md)
