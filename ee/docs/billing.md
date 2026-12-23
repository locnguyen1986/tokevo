# Billing reference for operators

Open this page when an alert fires, or when support asks "why was this customer refused". It holds the settings, the signals and the refusal codes. The reasons behind the design are in the ADRs. To turn billing on, use the [activation runbook](./billing-activation-runbook.md).

## 1. The shape, in one paragraph

Every billable request obtains a durable **credit authorization** from the billing service before a provider is contacted. The settlement resolves it exactly once, to `CAPTURE` (customer charge ≤ authorized) or `RELEASE`. Core owns metering: the attempt state machine, admission, settlement, the resolution outbox and the reconciler. The `tokevo-billing` service owns money: wallets, grants, the append-only ledger, the debt account, deposits, disputes and refunds. Core holds no balance, and billing does not know what a token costs.

- Protocol: [ADR-0001 credit authorization](adr/0001-credit-authorization-protocol.md) · [ADR-0002 attempt / admission / settlement](adr/0002-attempt-admission-settlement.md) · [ADR-0003 ledger, grants, debt](adr/0003-ledger-grants-debt.md)
- Who gets billed: [billing-subject-contract.md](billing-subject-contract.md)
- The admission pre-flight read: [billing-internal-status-contract.md](billing-internal-status-contract.md)
- The settlement half: [microservices.md § Billing settlement](../../tokevo-services/docs/architecture/microservices.md#billing-settlement-core-owned)
- What customers see: [billing-parity-surfaces.md](./billing-parity-surfaces.md)
- Alert rules and what to do: [billing-settlement-observability.md](./billing-settlement-observability.md)
- Metering and pricing underneath it: [usage-metering.md](../../tokevo-services/docs/reference/usage-metering.md)

## 2. Every knob

Defaults are the ones the binaries apply. [env.md](../../tokevo-services/docs/reference/env.md) leads to the generated catalog of every variable.

### 2.1 Core — the activation ceiling

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_MODE` | `DISABLED` | The **ceiling** on what billing's per-org answer may mean here. `DISABLED`: billing is not consulted. `SHADOW`: consulted, and capped at SHADOW, so an ENFORCED org is observed and never charged ([activation runbook](billing-activation-runbook.md#5-per-org-shadow-from-a-declared-cutoff)). `AUTHORITY`: the answer is used verbatim; **money moves only under this setting.** The per-org state names (`ENFORCING`/`ENFORCED`/`PAUSED_CLOSED`) are refused at boot. |
| `TOKEVO_BILLING_URL` | *(none)* | The billing peer. Core refuses to boot above `DISABLED` without it. |
| `TOKEVO_BILLING_SERVICE_TOKEN` | *(none)* | Core's credential for billing's `/internal/v1/*`. Same rule. |
| `TOKEVO_BILLING_OPS_TOKEN` | *(none)* | Core's credential for billing's operator surface, relayed to the admin console under `/v1/admin/billing/ops`. Must be a different secret from the service token. |
| `TOKEVO_BILLING_SERVICE_TOKEN_SCOPE` | `billing:internal` | Logged only; billing verifies the token. |
| `TOKEVO_BILLING_HTTP_TIMEOUT` | `3s` | One admission call, and the most latency admission can add before the provider is contacted. |
| `TOKEVO_BILLING_ACTIVATION_LEASE_TTL` | `30s` | The activation cache's bound. A status lease may not outlive it (AZ-35). |

**Unpriced models at boot.** Under `SHADOW` or `AUTHORITY`, core checks every servable provider-model row for a catalog price, by the units admission requires of its dialect (`AdmissionBillable`; the rules for which rows count and how they are judged are in [models.md](../../tokevo-services/docs/reference/models.md#model-visibility)).

- `SHADOW` only logs unpriced rows. `AUTHORITY` deactivates each active one (audited as `provider_model.deactivate_unpriced`), so it answers 404 for every organization.
- A deactivated row stays inactive after it is priced. In the console's Models area, set the sell price first (`POST /v1/admin/models/manage/models/:modelId/prices`, or `PUT /v1/admin/models/manage/offerings/:offeringId/price` for an offering with no model). Then activate the offering (`PATCH /v1/admin/models/manage/offerings/:offeringId` with `"active": true`). The provider-model PATCH refuses both changes with 409.
- Boot fails when no servable row is priced at all, or the catalog cannot be read.
- A model that loses its price while core runs is refused `422 not_safely_billable` for an `ENFORCED` organization.

### 2.2 Core — the attempt clock

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_MAX_REQUEST_DURATION` | `1h` | With the skew below, derives `stale_after` (AT-9) and the reaper's minimum age, so an abandoned hold is recovered after at least 61 minutes. Boot refuses a value shorter than `STREAM_TIMEOUT` above `DISABLED`. For faster recovery lower both bounds together; do not shorten the reaper alone. |
| `TOKEVO_BILLING_CLOCK_SKEW` | `1m` | The skew allowance in `stale_after` and in activation expiry. |
| `TOKEVO_BILLING_EVIDENCE_WINDOW` | `24h` | How long an UNCERTAIN attempt waits for evidence (AT-34). At expiry the finalizer releases at `EXPOSURE_ONLY` and pages. |
| `TOKEVO_BILLING_REAPER_INTERVAL` | `30s` | Compensation sweep cadence. |
| `TOKEVO_BILLING_SETTLE_PERSIST_TIMEOUT` | `30s` | Bounds the synchronous settlement tail. A client disconnect does **not** cancel it (AT-21). |

### 2.3 Core — ceilings and per-subject caps

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_CEILING_INPUT_SAFETY_BPS` | `2500` (+25%) | Margin on the prompt estimate before it is priced into the ceiling. An under-estimate lets the settlement exceed its ceiling and trips the AZ-29 breaker. `0` uses the default; a **negative** value means no margin. |
| `TOKEVO_CORE_BILLING_CEILING_OPAQUE_INPUT_ENVELOPE_TOKENS` | `1024` | Deployment name of the allowance for provider-side framing and injected instructions. Zero uses the default; a negative value fails startup. |
| `TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT` | `64` | Cap on unsettled authorizations per subject. `0` disables. |
| `TOKEVO_BILLING_MAX_EXPOSURE_PER_SUBJECT` | `"250"` | Cap on the SUM of ceilings per subject, as a decimal **string**. Empty or `0` disables. |
| `TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST` | `10` | The most images one `/v1/images/*` request may ask for. The body is forwarded unchanged, so a larger `n` cannot be clamped: it is unboundable → 422 for an org that is charged, and served unchanged otherwise. `0` does **not** disable it. |
| `TOKEVO_BILLING_MAX_WEB_SEARCHES_PER_REQUEST` | `5` | The `per_web_search` bound for a request that declares server-side search without its own limit. No request path declares it today, so the setting has no effect. `POST /v1/web_search` declares exactly one search per call ([web-search.md](../../tokevo-services/docs/reference/web-search.md)). |
| `TOKEVO_BILLING_MAX_CHOICES_PER_REQUEST` | `8` | Caps OpenAI `n`. The body is forwarded unchanged, so a larger `n` is unboundable → 422 for an org that needs a bounded ceiling, and served unchanged for DISABLED, SHADOW and unenrolled orgs. `0` disables. |

**The input reserve.** For an opaque request it starts at the larger of the outbound UTF-8 body size and the token estimate, adds the envelope allowance, then applies the percentage margin and the catalog context cap. This changes the temporary hold, never the token price or the settlement. The pricing snapshot records `input_bytes` and `input_envelope_tokens`, and fallback repricing does not add the allowance twice. The allowance is a budget, not a count of a provider's hidden prompt; the overage breaker is the loss guard.

**Recovering from a tripped breaker.** A trip refuses every model that shares the `(route, provider, pricing version)` triple.

1. Deploy the fix for whatever made the settlement exceed its ceiling.
2. Review the affected triple: `GET /v1/admin/billing/pricing-breakers`.
3. Clear it: `POST /v1/admin/billing/pricing-breakers/clear` with `producer`, `provider`, `pricing_version` and a `reason`. It needs `admin.workspace.manage` at platform scope and records who cleared it ([incident controls](../../tokevo-services/docs/reference/operator-incident-controls.md)).

Keep the trip history. Do not change correct catalog prices, delete breaker rows or disable billing to re-enable the route.

### 2.3a Core — 1h and 5m cache writes

Anthropic lists a cache write with `cache_control.ttl: "1h"` at 2x base input and a default five-minute write at 1.25x. Core meters the two separately.

- **Parse.** `usage.cache_creation.ephemeral_1h_input_tokens` is the 1h part of `cache_creation_input_tokens`. A flat figure alone is all 5m. A 1h figure larger than the total settles with no rated figure.
- **Store.** `token_usage.cache_creation_1h_tokens` is a subset of `cache_creation_tokens`; `total_tokens` does not count it twice. Older rows read 0 and are not backfilled.
- **Catalog unit.** `per_1k_cache_creation_1h_tokens` prices 1h writes. Without it they cost `per_1k_cache_creation_tokens`, never zero. A price with no cache line charges cache reads and writes at the prompt rate; a cache line set to zero makes them free.
- **Ceiling.** The prompt side is priced at the highest of the prompt, cache-write, 1h cache-write and cache-read rates. A model with a 1h line therefore reserves at the 1h rate on every request (about 60% more held on the prompt side at list ratios).
- **Metrics.** In `tokevo_usage_tokens_total{kind}`, `cache_creation_5m` and `cache_creation_1h` sum to `cache_creation`. Never add all three.

**Add 1h catalog lines last.** A replica on a build without the 1h unit refuses any model whose catalog carries it.

1. Deploy a build that knows the 1h unit to every core replica and confirm that no replica runs an older image.
2. Watch `tokevo_usage_tokens_total{kind="cache_creation_1h"}` for 1h traffic, and confirm that `tokevo_billing_breaker_work_pending` is flat.
3. Only then add `per_1k_cache_creation_1h_tokens` lines (2x base input at Anthropic list price) to the models served by metered upstreams.
4. `tokevo_billing_breaker_work_pending` should stay flat. A rise means a settlement exceeded its ceiling: review it before you clear the breaker.

The 1h client opt-ins (the CLI's Claude Code `promptCacheTtl` and omp `PI_CACHE_RETENTION=long`) are off by default. Offer them only after step 1.

### 2.4 Core — the background loops

The charge dispatcher, the finalizer and the reconciler loop start in **every** deployment. The admission reaper and the lifecycle dispatcher follow `TOKEVO_BILLING_JOBS_ENABLED`; while it is off they check every five minutes whether durable work is waiting, and drain it if so.

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_JOBS_ENABLED` | `false` | Lifecycle emission, the lifecycle dispatcher and the admission reaper. **Any mode above `DISABLED` forces it on.** Organization changes made while it is off leave no durable fact for billing ([runbook §11](billing-activation-runbook.md#11-organization-changes-made-while-billing-was-off)). Setting it `true` with mode `DISABLED` rehearses the emit and drain round trip. |
| `TOKEVO_BILLING_CHARGE_DISPATCH_INTERVAL` | `5s` | Charge-outbox drain cadence. |
| `TOKEVO_BILLING_CHARGE_DISPATCH_BATCH` | `50` | Rows per pass. |
| `TOKEVO_BILLING_CHARGE_CLAIM_LEASE` | `2m` | Dispatch claim exclusivity. **Must exceed `TOKEVO_BILLING_HTTP_TIMEOUT`** (boot-checked). |
| `TOKEVO_BILLING_CHARGE_BACKOFF_BASE` | `5s` | Doubles per delivery failure. |
| `TOKEVO_BILLING_CHARGE_BACKOFF_MAX` | `10m` | Backoff cap. |
| `TOKEVO_BILLING_CHARGE_MAX_ATTEMPTS` | `12` | Attempts before dead-letter. A dead-lettered row is money owed and needs a human. |
| `TOKEVO_BILLING_FINALIZER_INTERVAL` | `30s` | Abandoned-attempt sweep cadence. |
| `TOKEVO_BILLING_FINALIZER_BATCH` | `50` | Attempts per pass. |
| `TOKEVO_BILLING_FINALIZER_LEASE` | `2m` | Fence-claim exclusivity. Must exceed `TOKEVO_BILLING_HTTP_TIMEOUT` (boot-checked). |
| `TOKEVO_BILLING_RECONCILE_ENABLED` | `false` | Row-level reconciliation. **Off by default; turning it on is an [activation gate](billing-activation-runbook.md#6-1-week-of-green-reconciliation-at-the-watermark).** |
| `TOKEVO_BILLING_RECONCILE_INTERVAL` | `1m` | Pass cadence, forward from the watermark. |
| `TOKEVO_BILLING_RECONCILE_BATCH` | `500` | Settled attempts per pass. |
| `TOKEVO_BILLING_OUTBOX_DISPATCH_INTERVAL` | `5s` | The **lifecycle** outbox (org facts to billing), not the charge outbox. |

### 2.5 Billing service — boot and identity

| Variable | Default | What it decides |
|---|---|---|
| `HTTP_PORT` / `METRICS_PORT` | `8093` / `9094` | Listen ports. |
| `TOKEVO_BILLING_DB_DSN` | *(falls back to `DB_POSTGRESQL_WRITE_DSN`, then required)* | No DSN, no process. |
| `TOKEVO_BILLING_DB_SCHEMA` | `tokevo_billing` | Validated as a Postgres identifier. |
| `TOKEVO_BILLING_DB_MAX_CONNS` | `16` | The real concurrency bound: every money operation holds a wallet row lock. |
| `TOKEVO_DELEGATION_JWKS_URL` | *(empty)* | The gateway's JWKS. **Unset ⇒ `/v1/billing/*` is not registered** (404). |
| `TOKEVO_BILLING_DELEGATION_AUDIENCE` | `tokevo-billing` | Expected `aud`. Blank is a boot error. |
| `TOKEVO_DELEGATION_PERMISSIVE_REVOCATION` | *(off)* | **Dev/CI only.** `1` replaces the strict revocation checker (`delegation_revocations`, which fails closed when unreadable) with a permissive stub. Production refuses to boot with it. |
| `TOKEVO_BILLING_INTERNAL_TOKENS` | *(empty, csv)* | Core-facing `/internal/v1/*` money API. ≥32 chars each. Unset ⇒ routes absent. |
| `TOKEVO_BILLING_OPS_TOKENS` | *(empty, csv)* | `/internal/v1/ops/*`: the operator verbs (stuck inbox, replay, provider re-read, manual close, refund, activation, freeze override) and reads (`/report`, `/wallets`, `/wallets/{subject}`, `/fee-schedules`). ≥32 chars each. |

### 2.5a Billing service — the status surface

These bound the [internal status read](billing-internal-status-contract.md). The `PEER` variables mirror what core accepts, so billing can refuse to boot with bounds core would reject.

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_ACTIVATION_TTL_SECONDS` | `90` | Lifetime of an activation entry. |
| `TOKEVO_BILLING_STATUS_LEASE_TTL_SECONDS` | `30` | Lifetime of a status lease. |
| `TOKEVO_BILLING_PEER_CLOCK_SKEW_SECONDS` | `60` | Core's `TOKEVO_BILLING_CLOCK_SKEW`. |
| `TOKEVO_BILLING_PEER_LEASE_CEILING_SECONDS` | `30` | Core's `TOKEVO_BILLING_ACTIVATION_LEASE_TTL`. |
| `TOKEVO_BILLING_PEER_DELIVERY_ALLOWANCE_SECONDS` | `5` | Time allowed for the answer to reach core. |

### 2.6 Billing service — money and the replay horizon

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_CURRENCY` | `USD` | The one currency this deployment sells credit in. **Published on `GET /v1/billing/credits`**, so a client never has to assume it. |
| `TOKEVO_BILLING_REPLAY_HORIZON_HOURS` | `720` (30d) | State-creating operations older than this are refused `410 outside_replay_horizon`. |
| `TOKEVO_BILLING_TOMBSTONE_RETENTION_HOURS` | `9600` (400d) | **Must be ≥ the replay horizon or billing refuses to boot** (AZ-I10): a tombstone that expires inside the replay window turns a replayed cancel into a new authorization. |
| `TOKEVO_BILLING_CLOCK_SKEW_SECONDS` | `120` | Future-epoch allowance (AZ-20). |
| `TOKEVO_BILLING_CREDIT_LIFETIME_HOURS` | `8760` (365d) | Purchased-lot lifetime. `0` = never expires. |
| `TOKEVO_BILLING_CREDIT_EXPIRY_WRITEOFF` | *(off)* | Writes lapsed credit off the ledger; see below. |
| `TOKEVO_BILLING_REFUND_WINDOW_HOURS` | `24` | LG-22 R1's unused-refund window. |

**Expired credit.** A lot that reaches its expiry leaves `available` at once, but stays in the ledger balance. With `TOKEVO_BILLING_CREDIT_EXPIRY_WRITEOFF=1` a background job writes such lots off as `expiry_debit` effects, up to 500 every 15 minutes. **This cannot be undone**, and it removes credit customers paid for. While the setting is off, the job only publishes the amount.

- Lots with a live hold, lots reserved for a refund and lots of a frozen wallet wait.
- After a write-off, a chargeback on that deposit waits for a person: the wallet is frozen, billing logs an error, and the dispute shows **Decide** in the console (Billing, Refunds, Disputes) or a `write_off_review_amount` above zero in the ops listing. `POST /internal/v1/ops/disputes/{id}/write-off` with `decision` `customer_debt` or `platform_loss` and a `reason` books the debit once. Credit the customer spent is debt either way.
- A refund made in the provider's own dashboard is not reviewed and becomes debt.

| Metric | Meaning |
|---|---|
| `tokevo_billing_lapsed_credit_usd` · `tokevo_billing_lapsed_credit_lots` | Lapsed credit still in the ledger, and its number of lots. |
| `tokevo_billing_credit_expiries_total{outcome}` | Write-offs: `written`, `deferred` or `error`. |

### 2.7 Billing service — payment providers and the deposit flow

The deposit flow uses one port with two adapters, Stripe and Airwallex ([ADR-0006](adr/0006-multi-provider-billing.md)). Each adapter is registered by its own credential. Every stored row carries the `provider` that created it and is routed back to that adapter, never to the default (MP-4). The default decides only where NEW purchases and saved-card setups go.

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER` | *(none)* | **The payments switch.** Unset ⇒ payments are off: billing drops every provider credential at load, and the production boot check needs no live band. Set ⇒ `stripe` or `airwallex`, and it must be a configured provider; it is never inferred (MP-5). Published as `default_provider` on `GET /v1/billing/config`. Moving a deployment to `airwallex` is gated on ADR-0006 Q1/Q2. |
| `TOKEVO_BILLING_STRIPE_SECRET_KEY` | *(empty)* | `sk_`/`rk_`. Registers the Stripe adapter when a default provider is set. **No credential of any provider, or no default provider ⇒ no checkout, callback or webhook route.** Credits and the money API still serve. |
| `TOKEVO_BILLING_DEPLOYMENT_BAND` | *(none)* | `test` or `live`, verified against the key prefix **at boot**; a mismatch is fatal. In production, a set default provider requires `live`. |
| `TOKEVO_BILLING_STRIPE_WEBHOOK_SECRET` | *(empty)* | `whsec_`. Presence gates mounting the webhook route. |
| `TOKEVO_BILLING_DEPOSIT_BINDING_SECRETS` | *(empty, csv)* | HMAC secrets that bind a deposit to the metadata of its provider object. The first mints and all verify, which is how they are rotated. ≥32 chars. |
| `TOKEVO_BILLING_CHECKOUT_RETURN_BASE_URL` | *(required with a key)* | Absolute base for checkout redirects. **Never client-supplied**: it would be an open redirect that leaks the capability token. |
| `TOKEVO_BILLING_CHECKOUT_APP_RETURN_URL` | *(empty)* | Where the browser goes after the callback. Empty ⇒ a JSON response. |
| `TOKEVO_BILLING_CHECKOUT_SESSION_TTL_SECONDS` | `3600` | Must be inside Stripe's [30m, 24h], or boot fails. |
| `TOKEVO_BILLING_CHECKOUT_CALLBACK_TTL_HOURS` | `48` | **Must exceed the session TTL**, or boot is refused. |
| `TOKEVO_BILLING_PROVIDER_IDEMPOTENCY_WINDOW_HOURS` | `24` | Bounds automatic checkout re-drive. Negative disables it. |
| `TOKEVO_BILLING_STRIPE_PUBLISHABLE_KEY` | *(empty)* | `pk_test_`/`pk_live_`, for Stripe.js; band-checked at boot. **Empty is allowed**: an `elements` purchase is then refused `503 card_entry_unavailable`, and `checkout` mode still works. |
| `TOKEVO_BILLING_CARD_ENTRY` | `elements` | The **default** card-entry surface: `elements` (in-page form) or `checkout` (hosted session). A purchase may name either in its `mode`. An unknown value is a boot failure. |
| `TOKEVO_BILLING_RECEIPT_MODE` | `both` | Which receipt links a deposit publishes: `stripe` (`receipt_url`), `tokevo` (`tokevo_receipt_url` → `GET /v1/billing/deposits/{id}/receipt`, SUCCEEDED only) or `both`. |
| `TOKEVO_BILLING_STRIPE_BASE_URL` | *(empty = api.stripe.com)* | Points the Stripe client at `ee/devtools/fakestripe` or a test server. **A boot failure on the `live` band.** |
| `TOKEVO_BILLING_AIRWALLEX_CLIENT_ID` + `TOKEVO_BILLING_AIRWALLEX_API_KEY` | *(empty)* | Registers the Airwallex adapter. Set **both or neither**. A rejected credential **refuses boot**; an unreachable Airwallex registers the adapter as *unavailable* (its purchases answer `503`) and retries in the background (MP-12). |
| `TOKEVO_BILLING_AIRWALLEX_ENV` | *(none, required with a credential)* | `demo` or `prod`. `prod` ⇔ `live`, otherwise boot is refused (MP-8). Every intent and consent carries `tokevo_livemode` in its metadata, and every event is checked against it. Published as `providers.airwallex.env`. |
| `TOKEVO_BILLING_AIRWALLEX_WEBHOOK_SECRET` | *(empty)* | HMAC secret. Presence gates mounting `POST /v1/billing/webhooks/airwallex` (signature over `x-timestamp` ‖ body, 5-minute tolerance). |
| `TOKEVO_BILLING_AIRWALLEX_BASE_URL` | *(empty = the env's API base)* | Points the adapter at `ee/devtools/fakeairwallex`. Refused on the `live` band. |
| `TOKEVO_BILLING_AIRWALLEX_IDEMPOTENCY_WINDOW_HOURS` | `0` = **unknown** | The `request_id` retention this deployment asserts; Airwallex documents none (ADR-0006 Q1). Unknown means a crashed create is **parked**, never re-driven (MP-10). For the first five minutes a repeated request answers `409 purchase_in_progress` (retry with the same key) and nothing is parked. |

The adapters differ by declared **capability** (MP-13):

| Capability | Stripe | Airwallex | Consequence in billing |
|---|---|---|---|
| hosted sessions / server-minted checkout URL | yes | no | An Airwallex purchase anchors on a PaymentIntent. In `checkout` mode the response carries `hosted_launch {intent_id, client_secret}` and the browser launches the hosted page through the SDK |
| provider receipt URL | yes | no | `receipt_url` is empty; the Tokevo receipt is always published (MP-14) |
| customer-level default card | yes | no | `payment_methods.is_default` is Tokevo's, mirrored to Stripe only |
| `livemode` on events | yes | no | Airwallex events are band-checked through `tokevo_livemode` |
| separate confirm | no | yes | the confirm body is persisted before the call (MP-15); a merchant-triggered confirm that answers `REQUIRES_CUSTOMER_ACTION` is a **decline** |
| dispute listing by time | no | yes | the **discovery pass** runs for Airwallex only (§2.8) |
| pausable cards | no | yes | a `PAUSED` consent stays attached and is refused `card_unusable` |
| save a card during a payment | yes | no | `save_payment_method: true` on an Airwallex purchase is refused 422 (ADR-0006 Q4) |

**Returning from an Airwallex page.** The success callback (`GET /v1/billing/checkout/success/:depositId`) accepts the one-shot capability token or Stripe's `session_id`. It has no credential it can verify for an Airwallex return (ADR-0006 Q3), so it **refuses** one. The customer app launches the Airwallex page with its own return URL (`/settings/billing?deposit=`) and reads the deposit again there.

**Airwallex mapping.**

- Amounts cross the port as **integer minor units**; a value that is not a whole number of minor units is refused, never rounded (MP-9).
- `payment_intent.payment_failed`, `payment_attempt.*_failed` and `payment_intent.cancelled` only trigger a re-read (MP-16); the read decides.
- Refund `SUCCEEDED` is the terminal success state; `SETTLED` is also accepted.
- Dispute `reason` is an object whose `type` gives the local reason. Dispute lists return `page_after`; send it as `page`, and a null or empty cursor ends the listing. See the provider's [refund API](https://www.airwallex.com/docs/api/2022-09-09/payments/refunds) and [dispute API](https://www.airwallex.com/docs/api/2022-09-09/payments/payment_disputes).

Saved-card listing reconciles each bound provider independently and returns an error if any of them is unavailable or unconfigured. A failed read keeps that provider's existing card rows.

### 2.8 Billing service — the sweeps

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_INBOX_DRAIN_SECONDS` | `10` | Inbox drain interval. |
| `TOKEVO_BILLING_INBOX_LEASE_SECONDS` | `120` | Inbox claim lease. |
| `TOKEVO_BILLING_INBOX_DRAIN_LIMIT` | `50` | Events per pass. |
| `TOKEVO_BILLING_SCAN_SHORT_SECONDS` | `60` | The responsive pass. |
| `TOKEVO_BILLING_SCAN_SHORT_WINDOW_HOURS` | `2` | Its recency window. |
| `TOKEVO_BILLING_SCAN_SHORT_LIMIT` | `100` | Rows per short scan. |
| `TOKEVO_BILLING_SWEEP_FULL_SECONDS` | `900` | The correctness pass: every nonterminal deposit. |
| `TOKEVO_BILLING_SWEEP_FULL_LIMIT` | `500` | Rows per full sweep. |
| `TOKEVO_BILLING_TERMINAL_GRACE_HOURS` | `72` | How long FAILED/CANCELLED deposits that were never credited are read again, because a declined card can be retried and an expired session can settle late. Negative disables; `0` takes the default. |
| `TOKEVO_BILLING_STUCK_ALERT_HOURS` | `6` | The age at which a nonterminal deposit error-logs and moves the stuck gauges. |
| `TOKEVO_BILLING_AUTOTOPUP_INTERVAL_SECONDS` | `30` | The auto top-up cadence, under its own ShedLock lease. It also sizes the idempotency **bucket** (`autotopup:<wallet>:<bucket>`), so a crash or a second replica replays instead of charging twice. A second auto top-up is also refused while one for the wallet is in flight. The job runs only when the store implements the saved-card and auto top-up ports. |
| `TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES` | `2` | Consecutive **declines** after which the wallet's policy is switched off, with the decline code as `disabled_reason` (`card_declined`, `authentication_required`, …). A provider outage does not count, and re-enabling resets the count. When a tightened fee schedule makes the stored amount unsellable, the first pass switches the policy off with `amount_not_purchasable`; the remedy is a new amount. |

**The dispute discovery pass** has no variable of its own. It rides the full sweep's lease and runs for every provider that declares `DisputeListingByTime` (Airwallex). It is defence in depth behind the webhook, not a guarantee (ADR-0006 Q11).

- It lists a **closed window** of disputes by update time, from the watermark minus 24 h to `min(now, watermark + window)`, 200 per page and ten pages per pass, and settles each through the ordinary idempotent settlement.
- A pass that spends its page budget or 60 s halves the window (floor 1 h) and does not advance. A complete pass advances the watermark and doubles the window back toward 7 days. A 1 h window that still exceeds the budget is an incident.
- An item that cannot be read or settled leaves the watermark unmoved while the others settle. A dispute with no deposit becomes a failed, replayable inbox event (`<provider>:discovery:<id>:<ms>`, reason `dispute_unattributable`).
- The watermark's first value is the adapter's boot time.
- Signals: `tokevo_billing_dispute_discovery_truncated_total{provider,reason}`, `tokevo_billing_dispute_discovery_watermark_age_seconds{provider}` (alert above `2 × TOKEVO_BILLING_SWEEP_FULL_SECONDS + 7 days`) and the `dispute-discovery` job stamp.

### 2.9 Gateway

| Variable | Default | What it decides |
|---|---|---|
| `TOKEVO_BILLING_URL` | *(empty)* | **Presence is what mounts `/v1/billing/*`.** Empty ⇒ 404 rather than 502. Gateway readiness does not depend on billing, so a billing outage degrades one route family. |

### 2.9a The local dev stack (no Stripe or Airwallex account)

`ee/infra/docker/compose.dev.yml` runs local stand-ins for every outside service: `fakestripe` (`/pay/<session>`) and `fakeairwallex` (`/pay/<intent>`). It gives billing `test`-band credentials for both, points `TOKEVO_BILLING_STRIPE_BASE_URL` at `http://fakestripe:12111` and `TOKEVO_BILLING_AIRWALLEX_BASE_URL` at `http://fakeairwallex:12112`, keeps `stripe` as the default provider, runs core at `TOKEVO_BILLING_MODE=AUTHORITY` and switches personal-org provisioning on. The webhook, binding and internal secrets come from `.env`, which `make -C tokevo-services setup` generates.

```
make -C ee/infra/docker up-billing-dev          # build + start
make -C ee/infra/docker billing-dev-provision   # read the balance once => wallet exists
make -C ee/infra/docker billing-dev-enroll ORG=org_<16hex> STATE=ENFORCED
make -C tokevo-services test-e2e-billing            # the Go money e2e (TEST_PREVIEW_LOGIN=1)
make -C ee/infra/docker billing-dev-reset       # drop tokevo_billing, restart billing + fakes
make -C ee/infra/docker billing-dev-default PROVIDER=airwallex   # switch the default provider (and back with =stripe)
```

`make test-e2e-billing` runs the same purchase, saved-card, dispute and refund flows against both fakes: a purchase cannot name its provider, so it switches the default to Airwallex for the second half and back afterwards.

Under `AUTHORITY`, an org whose wallet does not exist yet is refused `503 billing_unavailable` on paid models until its balance is read once or its `org.created` fact arrives.

### 2.10 Web (build-time)

`TOKEVO_CHECKOUT_ORIGINS` is a comma-separated allow-list of origins the browser may be redirected to for checkout. It defaults to Stripe's hosted checkout. It prevents an open redirect, so **a deployment that changes payment provider must set it, or purchases refuse to open**.

Each entry is `origin` or `provider=origin`. A prefixed entry applies to that provider only (MP-4): `stripe=https://checkout.stripe.com,airwallex=https://…`. A bare entry applies to every provider **except Airwallex**, which must be named explicitly (ADR-0006 Q3). The dev stack uses `stripe=http://localhost:12111,airwallex=http://localhost:12112`.

The web app reads the currency and the purchase bounds from `GET /v1/billing/credits` at run time.

## 3. Signals, and what each one means

Core's metrics are on `tokevo-core:9091`, billing's on `tokevo-billing:9094`, so an alert has to name which. Alert expressions, the `-1` convention and the remedies are in [signals and alerts](billing-settlement-observability.md).

### 3.1 Outbox lag: a resolution the customer's hold is waiting on

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_charge_outbox_pending` | core | A rising backlog is a delivery problem. |
| `tokevo_billing_charge_outbox_oldest_seconds` | core | **One** old row is a stuck resolution, which the count cannot show. |
| `tokevo_billing_charge_outbox_dead_lettered` | core | Money owed that needs a human. The per-row page fires once; this is the standing depth. |

**What to do:** read `GET /v1/admin/billing/settlements/{execution_id}` first to see *why* the row stopped. Then `POST .../repair {"action": "redrive"|"dead_letter"|"requeue_from_dlq", "reason": "..."}`. The actor comes from the verified principal, and the audit row is written in the same transaction.

**Do not** switch billing off to stop the noise. The dispatcher runs whenever a peer is configured, so a rollback to `DISABLED` does not strand outstanding authorizations.

### 3.2 Inbox stuck: a payment notification nobody applied

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_inbox_stuck_events` | billing | Any event older than `TOKEVO_BILLING_STUCK_ALERT_HOURS` is unprocessed. |
| `tokevo_billing_deposits_nonterminal` · `tokevo_billing_deposits_oldest_nonterminal_age_seconds` | billing | Payments still waiting for the provider's last word, without parked ones. Page on the age. |
| `tokevo_billing_deposits_parked` · `tokevo_billing_deposits_oldest_parked_age_seconds` | billing | Payments handed to an operator that nobody has closed. See [parked deposits](billing-settlement-observability.md#7-parked-deposits). |
| `tokevo_billing_inbox_events_total{outcome}` | billing | Traffic shape: applied, deduped or refused. |
| `tokevo_billing_payment_verification_refused_total{field}` | billing | A provider object did not match the deposit; `field` names the fact. Never expected in steady state. |

**What to do:** `/internal/v1/ops/inbox` lists the stuck set, and the ops replay verb re-runs one. A stuck event does not mean the money was not taken.

### 3.3 Stranded authorizations: money held with no resolution

`tokevo_billing_attempts_uncertain` (core) counts UNCERTAIN attempts, each an open alert (AT-11). The reaper's `Stranded` and `StrandsRetried` counts are logged, not exported, so when the gauge moves, read the reaper's log lines to find which path produced the rows.

**Do not** settle an UNCERTAIN attempt without evidence inside its window: that would turn every provider outage into platform-absorbed releases.

### 3.4 Reconciliation drift, and the pinned watermark

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_reconcile_inconsistent` | core | **`-1` until the first pass runs.** `> 0` is a row whose resolution, envelope, observation and usage row do not agree. An envelope that is only waiting for the dispatcher counts once it is a minute old. |
| `tokevo_billing_reconcile_undelivered` | core | The reconciler's own view of outstanding envelopes, a cross-check on the outbox gauges. |
| `tokevo_billing_reconcile_sweeps_total{kind,outcome}` | billing | Billing's background loops. `skipped_lock` is recorded for every loop and is normal under multiple replicas; `gauge_error` means the pass could not refresh its gauges. See [lock contention](billing-settlement-observability.md#53-lock-contention). |
| `tokevo_billing_job_last_success_timestamp_seconds{job}` | billing | A job stopped completing clean passes. See [job liveness](billing-settlement-observability.md#5-job-liveness-billing). |

**The watermark advances only past rows it proved consistent.** One unrepaired row pins it, so a pinned watermark with a flat `reconcile_inconsistent` means "stuck on the same row", not "stable".

> **Rule `B2`.** The reconciler also checks whether each settled row's five-minute bucket is short of its sealed source rows. The remedy is not SQL by hand: run `cmd/repair_settled_usage_rollups` as the usage-maintenance owner ([activation runbook §2.5](billing-activation-runbook.md#25-repairing-the-usage-rollups-as-the-maintenance-owner)), which adds exactly the reported shortfall.

### 3.5 Platform loss and the overage breaker

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_breaker_work_pending` | core | AZ-29 trips owed and not yet discharged. **Every row is a route that may be mispriced and is still serving.** |
| `tokevo_billing_reversal_platform_loss_exposure_total` | billing | An exposure **bound**: what could be lost. |
| `tokevo_billing_reversal_platform_loss_total` | billing | **Realized** loss. |
| `tokevo_billing_external_refund_platform_loss_total` | billing | **Realized** loss from refunds issued outside our refund flow. A crash can drop an increment. |
| `tokevo_billing_negative_margin_total` · `tokevo_billing_negative_margin_usd_total` | core | Captures whose catalog provider cost exceeded the charge. See [negative catalog margin](billing-settlement-observability.md#4-negative-catalog-margin). |

**Never sum the exposure bound with realized loss.** `loss_amount`, `loss_estimate` and `exposure_bound` mean different things throughout the system.

### 3.6 Refunds

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_refund_orders_in_flight` | billing | Refund sagas not yet in a terminal state. |
| `tokevo_billing_refund_oldest_in_flight_seconds` | billing | One old saga is a customer waiting for money. |
| `tokevo_billing_refund_reserved_usd` | billing | Value reserved for refunds: not spendable and not yet returned. |
| `tokevo_billing_refunds_total{outcome}` | billing | Traffic shape. |
| `tokevo_billing_external_refunds_total{outcome}` | billing | Refunds made in the Stripe dashboard. A non-zero rate means someone is bypassing the saga. |

### 3.7 Disputes and freezes

| Metric | Service | Page when |
|---|---|---|
| `tokevo_billing_disputes_open` · `tokevo_billing_disputes_oldest_open_age_seconds` | billing | Open chargebacks. Evidence has deadlines, so page on the age. |
| `tokevo_billing_wallets_frozen_by_dispute` | billing | Frozen orgs: each is a customer who cannot use models. |
| `tokevo_billing_disputes_total{outcome}` | billing | Won, lost, opened. |
| `tokevo_billing_dispute_discovery_truncated_total{provider,reason}` · `tokevo_billing_dispute_discovery_watermark_age_seconds{provider}` · `tokevo_billing_dispute_discovery_items_total{provider,outcome}` | billing | The [discovery pass](#28-billing-service--the-sweeps) for providers that list disputes by time. |

### 3.8 The grace-revisit / late-settlement pair

| Metric | Service | Read as |
|---|---|---|
| `tokevo_billing_deposit_grace_revisits_total` | billing | The **cost**: how often we asked the provider again about a failed payment. |
| `tokevo_billing_deposit_late_settlements_total` | billing | The **yield**: how often that found money. |

Read both before you change `TOKEVO_BILLING_TERMINAL_GRACE_HOURS`. Revisits without late settlements mean the window is too long; late settlements at its edge mean it is too short.

### 3.9 Deposits and checkout

| Metric | Service | Read as |
|---|---|---|
| `tokevo_billing_deposits_credited_total{outcome}` | billing | The success path. |
| `tokevo_billing_metadata_recoveries_total{outcome}` | billing | A deposit found through Stripe metadata instead of our own unique column. A rising rate means the authoritative lookup is failing. |
| `tokevo_billing_candidate_sessions_total{outcome}` | billing | Candidate-session resolution during recovery. |
| `tokevo_billing_checkout_redrives_parked_total` | billing | A checkout handed to an operator. Every one needs a human. |
| `tokevo_billing_autotopup_runs_total{outcome}` | billing | Auto top-up attempts. |
| `tokevo_billing_autotopup_disabled_wallets` | billing | Wallets whose auto top-up was switched off after repeated declines. |

## 4. The error-envelope truth table (support-grade)

One envelope shape for every dialect (AZ-30), unless a route is switched to its own dialect (§4a):

```json
{
  "error":   "<code>",
  "message": "<a sentence the customer can act on>",
  "billing": {
    "code": "<same code>",
    "retryable": true,
    "retry_after_seconds": 5,
    "balance_url": "/v1/billing/credits",
    "top_up_url":  "/v1/billing/deposits"
  }
}
```

`retry_after_seconds` is present only when `retryable`, and mirrors the `Retry-After` header. `balance_url` and `top_up_url` are present **only** for `insufficient_credit`.

### 4a. Dialect bodies on the frozen routes (AZ-30 revision, B3)

Agent CLIs do not parse the flat envelope: Claude Code and omp read Anthropic's error object, Codex and the OpenAI SDKs read OpenAI's. `TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS` names the routes that write refusals in their own dialect (`messages`, `chat`, `responses` or `all`; empty by default). Only the place of the code and message changes; `billing` stays a top-level sibling.

`POST /v1/messages` (Anthropic):

```json
{
  "type":  "error",
  "error": {"type": "billing_error", "message": "<same sentence>", "code": "<code>"},
  "billing": { "...": "unchanged" }
}
```

`POST /v1/chat/completions` and `/v1/responses` (OpenAI):

```json
{
  "error": {"message": "<same sentence>", "type": "billing_error", "param": null, "code": "<code>"},
  "billing": { "...": "unchanged" }
}
```

`error.type` follows the status: `billing_error` (402), `permission_error` (403), `invalid_request_error` (422), `rate_limit_error` (429), and `api_error` (Anthropic) or `server_error` (OpenAI) for 503. A client that reads the top-level `error` as a string must move to `billing.code` before its route is switched. The usage-limit 429 and traffic-guard's refusals follow the same rule. Images and System One keep the flat envelope. Every body is pinned under `services/core/internal/testhelpers/refusalgolden/testdata/`.

### 4b. The codes

| Code | HTTP | Retryable | What actually happened | What support tells the customer |
|---|---|---|---|---|
| `insufficient_credit` | **402** | no | Not enough available credit **or** `outstanding_debt > 0`. A wallet in debt refuses free models too. | "Add funds." If they insist they have a balance, check `reserved` and expired credit: `available = ledger_balance − reserved − expired`. |
| `billing_frozen` | **403** | no | The wallet is frozen pending review of a payment dispute. | "A payment on this account is disputed; inference is refused until it is resolved. Your balance is still visible and you can still deposit. Deposits repay debt first." |
| `billing_unavailable` | **503** | **yes** | Billing is unreachable, the activation state is unknown, a status lease expired, an authorize hit a cancellation tombstone (AZ-8), the in-flight cap was reached, **or the AZ-29 overage breaker is tripped for this route/provider/pricing-version.** | "This is **not** a statement about your balance. Retry shortly." Never suggest topping up. |
| `not_safely_billable` | **422** | no | The request cannot be given a bounded ceiling: too large an `n`, too many images, or a model with no usable price line. | Read the message; it names the parameter. This is the **one** code whose `Detail` the caller sees. |
| `principal_provisioning` | **503** | **yes** | The credential is not bound to a billing subject (PP-2). Two causes, below. | "Retry shortly." If it persists, it is one of the causes below. |

**`principal_provisioning`** means the delegation token carries no `tokevo.billing.subject_id` claim.

1. **Provisioning is in flight**: the org exists in one view and not the other. This clears by itself.
2. **The caller may no longer pay for the organization they name.** Auth requires a live `ACTIVE` membership in a non-archived org, so a removed member keeps `organization_id` (the RBAC scope, PB-8) and loses the subject. This does **not** clear by waiting: restore the membership, or let the caller switch to an org they belong to.

Core's log tells them apart: a `billing.payer_claim_absent` WARN beside the 503 is cause 2. `GET /v1/billing/credits` answers the same code for the same credential.

Under a **SHADOW** ceiling, and for **free** models under any ceiling, an unbound credential is served unbilled (PB-3). "It works for one model and 503s for another" is expected here.

**Anything unrecognized fails closed to `503 billing_unavailable, retryable`.**

**A tripped breaker looks like an outage and is not one.** If `billing_unavailable` is returned for one route or model only, check `tokevo_billing_breaker_work_pending` and `GET /v1/admin/billing/pricing-breakers` before you chase connectivity.

## 5. Reading a customer's state

```
GET /v1/billing/credits          # ledger_balance, available, reserved,
                                 # outstanding_debt, purchased_principal,
                                 # lifetime_settled_spend, activation_state,
                                 # frozen/frozen_at/frozen_reason, currency,
                                 # purchase (the active fee schedule's bounds)
GET /v1/billing/deposits         # the purchase history, newest first, keyset-paged
GET /v1/billing/deposits/{id}    # one purchase, support-grade
GET /v1/generation?id={exec_id}  # one generation's charge and its settlement
GET /v1/generations?client_request_id=...   # correlation search (returns a list)
```

`available = max(0, ledger_balance − reserved − expired)` is **computed on read**, never stored.

A deposit row publishes separate aggregates rather than one status: `credited_principal`, `refunded_total`, `reversed_total` (a chargeback, not a refund), `reversal_compensated_total`, and `debt_repaid_amount`, the usual reason a purchase cannot be refunded.

## 6. Things that will bite you

- **A `503 principal_provisioning` on `/v1/billing/*` means the caller has no billing subject.** The gateway mints `tokevo.billing.subject_id` from auth's copy of `organizations.public_id` (`sessionBillingSubject` for sessions, the key's immutable binding for API keys); see [the runbook §1.1](./billing-activation-runbook.md#11-where-tokevobillingsubject_id-comes-from). The caller is one of: a session whose active org they are no longer an ACTIVE member of; a user whose personal org is still `pending` (`POST /v1/me/bootstrap` reports it, and `ORG_PROVISIONING_ENABLED=true` is needed on BOTH core and auth to advance it); or an API key parked on a provisioning intent. Billing never guesses a payer from the numeric org id (PB-8/BS-3), so fix the identity side.
- **No provider is queryable for the cost of a past interaction.** The finalizer therefore uses the child record, as `PARTIAL` evidence (AT-26).
- **A failed provider's own cost does not reach the ledger.** It stays on `billing_attempt_providers`, and it does trip the breaker when that interaction alone exceeded the hold.
- **`corrected` is not a status core can emit.** A correction is a linked effect on the billing side.
- **The correlation search sees only billing attempts.** `GET /v1/generations` is empty in a `DISABLED` deployment. `SHADOW` orgs do get attempt rows.
- **The usage-maintenance role boundary is a deployment step.** Until a DBA runs the installer, `llm_api.usage_maintenance_boundary_installed('<runtime role>')` is `false`. See the [runbook](./billing-activation-runbook.md#2-the-usage-maintenance-role-boundary).

For precision failures and unsettled-request admission limits, see [recovering admission after settlement failures](billing-settlement-observability.md#8-recovering-admission-after-settlement-failures).
