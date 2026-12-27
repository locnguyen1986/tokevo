# Usage metering, limits and analytics

How Tokevo counts tokens, prices them, limits them and reports on them. Paths are relative to
`services/core/internal/`.

## The shape of it

```
admitted inference -> creditgate.Settle -> settlement transaction
                                          (usage + resolution + limit + outbox/observation)
bypassed inference -> durable journal -> batched replay -> raw + rollups
OTLP signals ------> clienttelemetry -> client_telemetry_events (nonbilling)
Submit callers ----> durable journal -> batched replay -> raw + rollups
```

`Record` and `Submit` store the normalized event before they return, so a caller gives up ownership only
of a stored event. Replay runs every 500 ms in pages of
200. `USAGE_JOURNAL_MODE` selects the store; an unknown value fails boot.
Billing settlement does not use the journal.

### Database journal (`USAGE_JOURNAL_MODE=db`, the default)

Intake is one `INSERT ... ON CONFLICT (entry_key) DO NOTHING` into `usage_journal_entries`, bounded by 2s.
`entry_key` is the execution id, so a redelivered execution is one entry; a reservation-only event gets a
fresh key. The payload is the normalized `UsageEvent`. No prompt, response or credential is stored.

When the insert fails, the event goes to the file journal under `USAGE_JOURNAL_DIR` (default
`data/usage-journal`) and moves into the table at startup (bounded to 30s) and on every tick. On ephemeral
disk that survives a database outage, not the loss of the pod. With neither store available, `Submit`
returns false and the caller keeps the reservation. OTLP is refused at intake; OTLP records in an old file
journal are dead-lettered.

Every replica drains the shared table (`usagetracking/durable_claim.go`, `infra/usagejournal/db.go`):

- **Claim**: `FOR UPDATE SKIP LOCKED` over due entries in `(next_attempt_at, id)` order, with a lease token
  and a 60s `lease_until` on the database clock. Any replica may claim an expired lease.
- **Persist**: one transaction writes the `token_usage` rows and rollups, deletes the entries that need
  nothing else and marks the rest `persisted_at`.
- **Settle**: one transaction per remaining entry finalizes its usage-limit reservation and deletes it, so
  a batch never holds the limit windows' locks. A persisted entry is never written again.
- **Fencing**: a replica that lost its lease matches no rows. A crash leaves the entry at its last
  committed step.
- **Failures**: a failed batch is bisected. A failing entry backs off from 2s to 1h, keeps `last_error`
  (1024 bytes), is retried alone, and is dead-lettered after 12 attempts (about 68 minutes). A
  `usage_identity_conflict` or an undecodable payload is dead-lettered at once. A failure caused by the
  15s tick deadline does not count.

Dead-lettered entries are kept until you act. After a repair, requeue one with
`UPDATE usage_journal_entries SET dead_lettered_at = NULL, attempts = 0, next_attempt_at = now() WHERE id = ...`.

| Metric | Scope |
|---|---|
| `tokevo_usage_journal_pending`, `tokevo_usage_journal_oldest_pending_age_seconds`, `tokevo_usage_journal_dead_lettered` | The shared table: aggregate with `max`, not `sum` |
| `tokevo_usage_journal_intake_total{store="db\|file_fallback\|failed"}`, `tokevo_usage_journal_fallback_drained_total`, `tokevo_usage_write_results_total` | Per replica |

Alert on any `file_fallback` or `failed` intake, a growing oldest-pending age and any dead letter.

Boot in db mode fails when the journal table is missing. Before you switch to file mode or roll back to an
image without the table, wait for `tokevo_usage_journal_pending` to reach 0; what is left stays in the
table until a db-mode replica runs again.

### File journal (`USAGE_JOURNAL_MODE=file`)

Each replica keeps its own journal under `USAGE_JOURNAL_DIR`, so mount persistent storage per replica. All
journal gauges are per replica, and `tokevo_usage_journal_replay_suspects{state="suspect|quarantined"}` is
added. A failed page is bisected under one 15s deadline (`flushTimeout`) and resumes on the next tick.
Healthy entries replay first, suspects next, quarantined entries (failed alone) last. A quarantined entry is
never deleted; it is retried until it persists or an operator repairs it.

OTLP uses a separate synchronous store and answers 503 when it cannot persist
([client telemetry](client-telemetry.md)). Partitions and retention are in
[usage partitioning](usage-partitioning.md). A bounded historical settlement sweep revisits old facts apart
from the live reconciliation watermark; its cursor is shared across replicas.

## Token usage capture

### `UsageEvent` — the normalized payload

`domain/usage/usagetracking/entity.go`. The construction sites:

| Site | Covers |
|---|---|
| `handlers/inference/passthrough/passthrough.go` (`RecordUsage`) | Every forwarded dialect: chat completions, messages, responses, images, transcriptions and System One |
| `handlers/inference/realtime/meter.go` | Realtime turns, their input transcriptions, and speech |
| `handlers/inference/websearch/handler.go` | `/v1/web_search` and `/v1/web_fetch` |
| `handlers/inference/usagelimitguard/guard.go`, `infra/billing/limit_reserver.go` | Estimates only, never recorded |

`normalize()` defaults `Source` to `"proxy"`, sets `TotalTokens = input + output + cacheRead + cacheCreation`,
defaults `CreatedAt` to now, and computes the cost unless `HasExplicitCost` is set. An explicit zero is stored
as zero.

**`UsageKnown` is separate from the counts.** A provider that reports zero evidences a free generation. One
that reports nothing evidences nothing: the hold is released and the ceiling is booked as platform exposure.

`withRetry` tries each write 3 times (`{200ms, 1s}`) and then logs **`usage_record_dropped`**, which Loki
alerts match exactly. The journal still holds the event.

### Who maintains the aggregates

`tokenusagerepo.CreateBatchWithRollups` writes the raw rows and both rollups in **one statement**. The rollups
key on UTC 5-minute floor buckets and UTC days. `token_usage_5min` and `token_usage_daily` have **exactly three
writers**:

| Writer | Covers | How |
|---|---|---|
| `record_usage_batch(jsonb)` | Every **unsettled** row | SECURITY DEFINER; folds its own rows under `tokevo.usage_rollup_write = 'on'`, which the caller sets with `SET LOCAL` |
| `token_usage_settled_rollup_fold()` | The settlement's **INSERT** (`CreateForSettlement`) | `AFTER INSERT` trigger, only for a row that arrives with `settled_at` |
| `correct_token_usage_rollups()`, keyed on all eight columns | The settlement's **UPDATE** of an existing analytics row | `AFTER UPDATE` trigger; applies the cost **delta**, so the bucket ends at the customer charge |

Any other write **raises and aborts the transaction**: an undeclared insert
(`token_usage_rollup_insert_is_derived`), or a write that would shrink a total
(`token_usage_rollup_key_frozen`). The settlement has its own function because `record_usage_batch` rates from
the analytics estimate, while on a settled row `estimated_cost_usd` *is* the customer charge.

#### Repairing short rollup buckets

- `settled_usage_rollup_shortfall(from, to)` reads the buckets that are **short of their settled rows**. A
  bucket larger than its rows is normal: it can outlive a dropped `token_usage` partition.
- `repair_settled_usage_rollups(from, to)` adds each shortfall, creates a missing bucket and returns the
  count. It is idempotent and never lowers a total.

The repair is revoked from `PUBLIC`: run it **as the usage-maintenance owner** through
`cmd/repair_settled_usage_rollups`, which lists first and writes only with `-apply`
([activation runbook §2.5](../../../ee/docs/billing-activation-runbook.md#25-repairing-the-usage-rollups-as-the-maintenance-owner)).
The reconciler reports a shortfall as a `B2` inconsistency.

#### Re-creating these functions by hand

`CREATE OR REPLACE FUNCTION` drops every `SET` option the new definition does not name. Applying an old
definition removes the `SET "TimeZone" = 'UTC'` pin, so rows land in the wrong day, or restores a six-column key
that aborts settlements. Start from the definitions in the current schema.

### Prometheus

The writer emits `tokevo_usage_requests_total{source,status_class}`, `tokevo_usage_tokens_total{kind}`
(`prompt`, `completion`, `cache_read`, `cache_creation`, and its split `cache_creation_5m` +
`cache_creation_1h`), `tokevo_usage_cost_usd_total`, `tokevo_usage_request_duration_ms{stream}`,
`tokevo_usage_time_to_first_token_ms`, `tokevo_usage_writer_queue_depth`, `tokevo_usage_writer_flush_rows` and
`tokevo_usage_events_dropped_total{reason}` (`queue_full` | `write_failed`).

The inference path (`domain/routing/inferencemetrics`) adds these. Labels come from fixed lists; anything else is
`other`.

| Series | Labels | Counts |
|---|---|---|
| `tokevo_inference_stream_end_total` | `reason` = `complete`, `client_gone`, `idle_timeout` (`STREAM_IDLE_TIMEOUT`), `max_lifetime` (`STREAM_TIMEOUT`), `upstream_error` | How each stream ended ([stream lifetime](stream-lifetime.md)) |
| `tokevo_inference_reject_total` | `stage` = `guard`, `model`, `cooldown`, `credit`; `code` | Requests refused before an upstream answered: traffic-guard; an unknown model or failed `tokevo/auto` route; provider capacity (`upstream_cooldown`, `concurrency_limit`, `rate_limit`); billing admission and `usage_limit_exceeded` |
| `tokevo_inference_cooldown_park_seconds` | `provider_kind` | How long an upstream 429 parked a scope |
| `tokevo_upstream_conn_reused_total` | `reused` | Whether an upstream attempt got a pooled connection |
| `tokevo_inference_repeat_prompt_total` | `client` = `claude`, `codex`, `omp`, `other` | Resends: a request on a frozen dialect whose hashed session and prompt id this replica saw in the last 60 s, before traffic-guard. The prompt id is `X-Claude-Code-Prompt-Id`, else a digest of the last user message. It undercounts across replicas |
| `tokevo_model_router_classifications_total` | `result` = `cache_hit`, `coalesced`, `called`, `timeout`, `failed`, `backoff`, `skipped` | How a live `tokevo/auto` request got its classification. All but the first three use the fallback tier |
| `tokevo_model_router_decisions_total` | `reason` = the [routing reasons](models.md#candidate-walk) plus `unroutable` | Each live decision |

#### Request-stage timing

Where an inference request spends its time (`domain/routing/inferencemetrics/stages.go`). No tenant, user, key, request
or model id is ever a label.

| Series | Labels | Observes |
|---|---|---|
| `tokevo_inference_admission_stage_seconds` | `stage`; `outcome` = `ok`, `rejected` (refused on its merits), `error` (infrastructure); `route_kind` = `auto`, `direct`, on `model_resolution` and `total` only | One admission step on a generation route. Aggregate `without (route_kind)` for totals |
| `tokevo_inference_upstream_headers_seconds` | `endpoint`, `stream` | Dispatch to the relayed attempt's response headers, including capacity re-acquires and credential rotations |
| `tokevo_inference_upstream_first_byte_seconds` | `endpoint`, `stream` | Those headers to the first byte relayed. Keep-alives do not count |
| `tokevo_inference_upstream_first_content_seconds` | `endpoint`, `stream` | Dispatch to the first event with generated content, for 2xx streams |

The clock starts at core's first engine middleware (`middleware.InferenceAdmissionClock`). Stages, in order:

| `stage` | Seam |
|---|---|
| `identity` | Delegation JWT, auth middleware and the internal/invited email check |
| `user_load` | The app-user load, including self-heal provisioning and the RBAC snapshot |
| `model_gate` | The [model gate](models.md#resolution-cache-and-the-model-gate) before traffic-guard |
| `model_resolution` | `tokevo/auto` routing (classifier wait included) and provider-model selection. A model missing from the platform catalog is `rejected`, even when the organization's own key then serves it |
| `traffic_acquire` | Traffic-guard's organization, user, team and key capacity |
| `byok_route` | The organization-key lookup |
| `pool_credential` | Claude Pool credential selection on `/v1/messages` |
| `guardrail_input` | The guardrail request screen |
| `provider_capacity` | Cooldowns and the provider's own scopes |
| `usage_limit_reserve` | The usage-limit reservation when billing does not authorize the request |
| `credit_authorize` | Billing admission. With billing on it includes the usage-limit reservation |
| `billing_dispatch` | Marking the attempt dispatched |
| `total` | Clock start to the first dispatch, for dispatched requests only |

Each upstream attempt also gets an OpenTelemetry client span, `inference.upstream_attempt`, when
`OTEL_ENABLED` is on. Its attributes are `tokevo.inference.attempt`, `.endpoint`, `.stream`, `.provider_kind`
and `.status_class`. No `traceparent` is sent to a provider.

#### Core job freshness

`domain/platform/jobmetrics` exports `tokevo_core_job_last_run_timestamp_seconds`,
`tokevo_core_job_last_success_timestamp_seconds` and `tokevo_core_job_last_run_duration_seconds` by `job`
(`insights_summary`, `insights_link`, `usage_report`). They are per replica, 0 until the first run, and only the
replica that owns the jobs updates them. Alert when `time() - last_success` exceeds a few intervals while
`last_run` still moves.

The local dashboard is `ee/infra/docker/observability/grafana/provisioning/dashboards/tokevo-inference-path.json`.

## The `token_usage` table

The GORM model `domain/usage/tokenusage/model.go` (`TokenUsage`) is the column list. The table is managed by
migrations, so there is no `dbschema` struct. The columns whose meaning is not obvious:

| Column | Meaning |
|---|---|
| `model` | The public id the caller asked for (after alias, bare-id and auto routing) |
| `routing_target` | The upstream model id executed |
| `estimated_cost_usd` | The price charged; on a settled row it *is* the customer charge |
| `provider_cost_usd` | The [cost to serve](#cost-to-serve-beside-the-price-charged); NULL means unpriced |
| `list_cost_usd` | Tokevo's list value of a row served on an organization's own key, whose `estimated_cost_usd` is the organization's internal price |
| `credential_source`, `pool_credential_id`, `org_credential_id` | Which secret served the request |
| `cache_creation_1h_tokens` | The one-hour part of `cache_creation_tokens`, not added to `total_tokens` ([billing §2.3a](../../../ee/docs/billing.md#23a-core--1h-and-5m-cache-writes)) |
| `usage_limit_reservation_group_id` | Joins the row to its usage-limit reservations |
| `settled_at` | Set only by the settle transaction; the database then refuses to change the row |
| `workload_class`, `tags`, `agent_*` | Attribution, below |
| `project_id` | Unused: always NULL. Billing attribution is `organization_id` |

`guard_usage_identity` keeps a global registry (`usage_event_identities`). An identical replay never counts
twice; conflicting evidence fails with `usage_identity_conflict`. Reasoning tokens are part of output tokens.

`organization_id` comes from the request. Without one, `ResolveOrganization` uses the user's organization when
they belong to exactly one, else it stays NULL.

### Cost to serve beside the price charged

`provider_cost_usd` is what the provider charged Tokevo for the same tokens, priced on the request path by
`passthrough.RateUsage` from the serving provider model's catalog lines, or under `PRICE_SOURCE=offerings` from
the serving offering's cost version. NULL means unpriced, which is not free; failure rows are NULL too.

`GET /v1/admin/analytics/cost-to-serve` and `GET /v1/admin/active-org/usage/analytics/cost-to-serve` read it from
the fact table. They return the price charged over the **priced** rows beside the provider cost, with
`margin_usd`, `margin_pct` and `coverage` (priced ÷ all requests). Low coverage means unpriced requests, not
profit. Members never see it.

### Attribution dimensions

Nullable, copied from the request, and read from the fact table because the rollup keys are frozen.

| Dimension | Source | Reference |
|---|---|---|
| Workload class | `X-Tokevo-Workload-Class`, declared by the caller | [workload-class.md](./workload-class.md) |
| Tags | `X-Tokevo-Tag`, declared by the caller. A request with two tags counts under both, so tag rows do not sum to the total | [tags.md](./tags.md) |
| Agent | The API key's agent assignment at admission, from the signed claims. Reassigning a key changes future rows only | [agents.md](./agents.md) |

`token_usage_agent_shape` requires `agent_type`, `agent_id` and `agent_revision` together, or all three NULL.

### Request-grade dimensions

A value that cannot be captured is NULL, never zero.

- `api_key_id`: auth's `api_keys.id`, NULL for a session. It has no foreign key, because rows outlive keys.
- `duration_ms`: upstream dispatch to the last byte or the error. `time_to_first_token_ms`: streaming only.
- `status`: what the client received. `upstream_status`: what the provider returned, when it differs.
- `error_class` (`usagetracking.ClassifyStatus`): `upstream_error`, `upstream_rate_limited`, `timeout`,
  `client_cancelled`, `request_rejected`, or `fallback` on an abandoned
  [virtual model](./models.md#virtual-models) candidate. NULL on success.
- `credential_source`: `provider_key`, `pool` (Claude Pool), `org_key`, or `org_key_fallback` (served on Tokevo
  after the organization's key failed). A pooled row is priced and settled like a provider-key row.
- `finish_reason`: the provider's stop reason. `request_id`: the gateway request id.

**An upstream failure** writes a zero-token row with `status` and `error_class` and no reservation group. A
successful response that reports no usage writes no row. **A client that disconnects mid-stream** has already
caused the tokens, so the request settles with its real counts (`client_disconnect`).

## Passthrough metering

A [stream scanner](./models.md#the-streaming-usage-scanner) reads the counts from the provider's response. It
covers all four priced token classes:

| | Anthropic | OpenAI |
|---|---|---|
| prompt | `input_tokens` (also in `message_start`) | `prompt_tokens` |
| completion | `output_tokens` | `completion_tokens` |
| cache read | `cache_read_input_tokens` | `prompt_tokens_details.cached_tokens` |
| cache write | `cache_creation_input_tokens` | none |
| 1h part of cache write | `cache_creation.ephemeral_1h_input_tokens` | none |

- **The dialects count cache reads in opposite ways.** Anthropic's cache classes are *disjoint from*
  `input_tokens`. OpenAI's `cached_tokens` is a *subset of* `prompt_tokens`, so the scanner subtracts it;
  otherwise each cached token would be charged twice.
- A pair that cannot be true (more cached than prompt, or a negative count) is refused, not repaired:
  `PassthroughUsage.Inconsistent` settles with `UsageKnown: false`.
- `total_tokens` and the limits count **all four** classes (`PassthroughUsage.TotalTokens()`).

**The credit gate lives inside `passthrough.Forward`, before `ForwardPassthrough`.** One place holds the money
decision, and after the forward starts no refusal can be written.

**The ceiling cannot be injected**, because the body goes out unchanged. It comes from the largest output limit
in the caller's body or from the catalog's `max_completion_tokens`. A model with neither is refused `422
not_safely_billable`, and so is an `n` above `TOKEVO_BILLING_MAX_CHOICES_PER_REQUEST`. An organization that is
not charged (SHADOW or not enrolled) is served instead. Core's provider request key is not sent upstream.

**Exactly one owner releases the reservation.** `UsageRecorder` returns `true` only when it took ownership of the
usage-limit group, and only then does `Forward` skip its deferred discharge. `RecordUsage` also answers `true`
for a lost `token_usage` insert and when no usage-tracking service is wired.

## Image metering

`/v1/images/generations` and `/v1/images/edits` meter like the text dialects, but **the unit is an image**.
`passthrough.Admission.Images` carries the body's `n` (1 when absent), and the gate prices the `per_image` or
`per_request` line (`billingceiling.DialectImages`). A count above `TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST`
(default 10) is refused with 422 for a charged organization.

Settlement rates the images **produced**, counted from the answer's top-level `data[]`
(`PassthroughUsage.Images`). Token figures are the provider's own or zero; `source` is `image`. Under a TPM policy
`trafficlimit.PlanImagesReservation` reserves the text bytes plus `n × ImageOutputTokens(quality)`.

## Voice metering

| Route | Unit and rows | `source` |
|---|---|---|
| `/v1/audio/transcriptions` | Seconds of audio (`Admission.AudioSeconds` reserved, `usage.seconds` settled, `per_1k_audio_input_seconds`) | `transcription` |
| Realtime | **One row per turn**, from `response.done`, split into text, audio, image and cached classes | `realtime` |
| Realtime input transcription | One row per transcription | `realtime_transcribe` |
| `/v1/audio/speech` | One row per sentence attempt on the Realtime token lines; a retried attempt is billed and has `finish_reason = retried_unverified` | `speech` |
| `/v1/web_search`, `/v1/web_fetch` | One row per call, one `per_web_search` or `per_request` unit; model `<engine>/web_search` or `<engine>/web_fetch`. An empty search or failed call is released uncharged | `web_search`, `web_fetch` |

A Realtime row's `client_session_id` is the session or call id and its `request_id` is the turn's execution id.
Voice and web tool paths reserve 0 tokens under a TPM policy (`trafficlimit.IsVoicePath`, `IsWebToolPath`);
request and spend limits still apply. See [voice.md](./voice.md) and [web-search.md](./web-search.md).

## OTLP ingest

Logs, metrics and traces go to a sanitized, nonbilling store. They never create token usage, settlements or
quota consumption. See the [client telemetry reference](client-telemetry.md).

## Usage limits

`domain/limits/usagelimits/`, enforced from `handlers/inference/usagelimitguard/`. Persistence and validation rules are in
[usage budgets](../architecture/usage-budgets.md); read them before changing the tables.

### Hierarchy

A policy's `scope_kind` is `platform`, `organization`, `team`, `user` or `agent`. RBAC answers who may act;
limits answer what may be consumed.

- Parents constrain children, and an agent's tag budgets only narrow what that agent may spend.
- A team budget counts requests **attributed** to that team. Creating a team, or selecting one in a report, does
  not attribute a member's requests to it.
- Windows have a fixed duration or are a UTC `calendar_month`.
- `observe` records without blocking; `block` may answer 429.
- Settlement uses the reservation's original window, also across a month boundary. Resetting a counter does not
  refund wallet charges.

**Attributing older usage to teams.** Run `backfill_token_usage_team_attribution()` as the usage-maintenance owner.
It uses today's rosters and leaves rows it cannot resolve. A bucket that already has a twin under the team is left
for `fold_team_rollup_buckets(org_id)` (`NULL` folds every organization), which merges it under a conservation
check and returns the number folded.

### Tables

| Table | Holds |
|---|---|
| `usage_limit_policies` | `scope_kind`, `scope_id` (null iff platform), `allocation` (`shared`, `per_user`, `per_tag`), `window_seconds` (default **18000** = 5h), `limit_usd` numeric(12,6), `limit_requests`, `limit_total_tokens` (at least one, all ≥ 0), optional `provider` / `model` / `source` filters, `enabled`, `enforcement_mode` |
| `usage_limit_windows` | `policy_id`, `subject_key`, `window_start`, `window_end`, `used_*` and `reserved_*` (`requests`, `total_tokens`, `cost_usd`), `extra_cost_usd` (an administrator's extension), `status` (`active`, `reset`) |
| `usage_limit_window_adjustments` | The extend and reset log: `kind`, `amount_usd`, `note`, `actor_user_id` |
| `usage_limit_reservations` | `group_id`, `policy_id`, `window_id`, `status` (`reserved`, `finalized`, `canceled`), estimated and actual amounts. Unique on `(group_id, window_id)` |

The subject key is `"user:<id>"` for a user policy or `per_user` allocation, otherwise `"shared"`.

### Windows

`currentOrCreateWindow` takes an advisory lock on the policy and subject, then finds the open window or creates one.
A window therefore resets **lazily**: the next request after `window_end` opens a new one, and there is no sweeper.

- **Reset** (`POST …/usage-limits/windows/:id/reset`) sets `status = 'reset'` and `window_end = now()`, zeroes
  `reserved_*`, keeps `used_*` as history and cancels the window's open reservations.
- **Extend** (`POST /v1/admin/active-org/usage-limits/windows/:id/extend`) adds `amount_usd` to `extra_cost_usd` of an
  open window; decisions then use `limit_usd + extra_cost_usd`. See
  [usage budgets](../architecture/usage-budgets.md#reservations-money-and-reset).

### Reserve → finalize / cancel

`matchingPolicies` selects the `platform` policies and the subject's `organization`, `team`, `user` and `agent`
policies, then filters on `provider`, `model` and `source` (NULL matches anything). `CheckAndReserve` decides them in
one transaction. When a `block` policy would be exceeded, the transaction aborts with `LimitExceededError`;
otherwise it inserts one reservation per policy under a shared `group_id`. A successful write finalizes the group
with the actual amount (`FinalizeReservationGroup`); the error path releases it (`usagelimitguard.Cancel`).

### Write-time hierarchy validation

| Check | Effect |
|---|---|
| `ValidateAgainstAncestors` | A child limit may not exceed a comparable ancestor, compared as a **rate** when the windows differ. `ClampError` → HTTP **422** |
| `ValidateDescendants` | Warns only (`WriteWarnings.ChildrenExceeding`, at most 100) |
| `ResolveEffective` | The minimum rate per dimension (`usd`, `requests`, `total_tokens`); ties go to the more specific scope |

At runtime the lowest matching limit wins. `MaxLimitUSDExclusive` is 10^6 and `MaxWindowSeconds` is 366 days.

### Enforcement point

**There is no usage-limit middleware.** The **credit gate** (`handlers/inference/creditgate`), which every producer calls before
it contacts a provider, takes the reservation. With billing on it joins the transaction that writes the attempt; with
billing off it stands alone. `Ticket.ReservationGroupID` is the same either way, so producers never branch on billing.
The estimate is one request, `ceil(runes / 4)` tokens and `usagetracking.EstimateCost`.

### Breach response

`usagelimitguard.WriteLimitExceeded` → **HTTP 429**:

```json
{
  "error": "usage_limit_exceeded",
  "message": "usage limit exceeded for <scope> policy <id>",
  "result": { "...": "full CheckResult" }
}
```

Headers: `X-RateLimit-Reset` (unix), `Retry-After` and `X-RateLimit-Retry-After` (seconds), `X-RateLimit-Scope`, and
for each configured dimension `X-RateLimit-Limit-Cost-USD`, `X-RateLimit-Limit-Requests`, `X-RateLimit-Limit-Tokens`
with the matching `-Remaining-` headers.

Producers call **`creditgate.WriteAdmissionRefusal`**, which renders this or a billing refusal, so neither is ever
sent in the other's envelope.

### Billing admission refusals

One envelope on every dialect:

| Condition | HTTP | `error` / `billing.code` | Retryable |
|---|---|---|---|
| Confirmed insufficient credit, or outstanding debt | **402** | `insufficient_credit` | after funding |
| Wallet frozen (dispute) | **403** | `billing_frozen` | no |
| Billing unreachable, activation state unknown or past its `valid_until`, status lease unusable, tripped overage breaker, per-subject exposure cap | **503** + `Retry-After` | `billing_unavailable` | yes |
| Request shape not safely billable | **422** | `not_safely_billable` | no |
| Principal's organization not provisioned | **503** + `Retry-After` | `principal_provisioning` | yes |

```json
{
  "error": "insufficient_credit",
  "message": "Insufficient credit for this request. Add funds and retry; ...",
  "billing": {
    "code": "insufficient_credit",
    "retryable": false,
    "balance_url": "/v1/billing/credits",
    "top_up_url": "/v1/billing/deposits"
  }
}
```

- **503 is never 402.** An outage says nothing about the balance, and the message says so.
- `balance_url` and `top_up_url` appear only on 402.
- The message comes from the code, because the internal detail names hosts and leases. Only 422 includes the detail,
  since it is about the caller's own request.
- `TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS` can write this and the 429 in a frozen route's own dialect
  ([billing.md §4a](../../../ee/docs/billing.md#4a-dialect-bodies-on-the-frozen-routes-az-30-revision-b3)).

## Pricing and cost

Under `PRICE_SOURCE=legacy` and `shadow` prices come from `provider_models.pricing`; under `offerings`, from the
versioned offering prices ([models.md](models.md#price-source-price_source)). How to change a price is in
[models.md](models.md#writing-prices).

`provider_models.pricing` holds `{lines: [{unit, amount_micro_usd, currency}]}`. `domain/usage/analytics/pricing.DBSource`
reads it with a 5-minute in-process cache and is installed at boot by `tokenusage.SetDefaultPriceLookup`
(`bootstrap/runtime/data_initializer.go`). Admission uses the same instance, so an edit reaches the estimate and the
credit ceiling together. A process that skips that call prices nothing.

```
cost = PromptPrice·prompt + CompletionPrice·completion
     + CacheCreationPrice·cacheCreation
     + CacheReadPrice·cacheRead
```

- Arithmetic uses `shopspring/decimal`.
- **A model without a price** falls back to $3 / $6 per 1M (`FallbackPrice`) with a `fallback_pricing_used` warning and
  `cost_basis = fallback_estimate`. A charged request never uses it: boot readiness (`pricing.CheckReadiness`)
  deactivates unpriced rows under AUTHORITY, and admission answers 422 `not_safely_billable`.
- **Cache fallback** (`domain/catalog/price`, the one calculator behind estimates, charges and routing quotes): cache reads and writes without a
  line cost the prompt rate, and one-hour writes use the cache-write line first. A line set to zero is free.
- Any other class without a line costs nothing, so give a model every line it should charge for.
- `CacheSavings` is `(PromptPrice − CacheReadPrice) × tokens` when the model has a non-zero cache-read rate, summed on
  `TotalUsage.CacheSavingsUSD`.

## Analytics

### Repository queries

`infra/database/repository/usage/tokenusagerepo/`. The table a read uses decides what it can answer:

| Reads from | Used by |
|---|---|
| `token_usage` (raw) | User, model, provider, leaderboard and platform totals (`GetUserUsage`, `GetTotalUsage`, `GetPlatformStats` and similar); reliability, latency percentiles, cache tokens and request listings |
| `token_usage_5min` | `GetActivityBuckets`, and sub-day statistics and trends |
| `token_usage_daily` | `GetDailyAggregates`, `GetUsageStatistics`, `GetPlatformDailyTrends`, `GetUserDailyUsageForLeaderboard` |

In `tokenusage_repository_analytics.go`, `applyRollupScope` (sentinels: org 0, team 0, the all-zeros key) and
`applyRawScope` (NULLs) spell one `AnalyticsScope` per table shape, and `rollupForWindow` picks the daily or 5-minute
table. `applyPlatformFilters` implements `source`: empty for all, `proxy`, or `otlp` for historical rows. The Tools
endpoint always reads `proxy`, `passthrough` and `image`.

[focus-export.md](./focus-export.md) covers `export/focus` (not a verified feature) and
[value-outcomes.md](./value-outcomes.md) covers `value`.

## Endpoints

Full paths are in [api.md](./api.md). The caller's own reads (`handlers/usage/usage/route.go`, `RequireAuth` only) are
limited to the caller, and every range to 366 days.

- `GET /v1/generation?id=<execution_id>`: one generation's record. The id is the `X-Tokevo-Execution-Id` response
  header; another caller's generation is 404.
- `GET /v1/usage/me/activity`: buckets with `estimated_cost_usd`; `granularity=5min|hour|day`, `model`, `provider`.
- `GET /v1/usage/me/requests`: newest first, cursor pagination (`limit` 1..1000, default 50), `model`, `provider`,
  `status=success|error`.
- `GET /v1/usage/me/keys`: per-key totals; the null key groups session and unattributed traffic.

### Usage analytics

`handlers/usage/usage/handler_analytics.go` mounts one handler family at five levels (`analyticsSurface`). Filters narrow
*inside* the scope. A filter a level does not honour is a 400, never ignored.

| Level | Mount | Gate | Filters beyond `model`, `provider`, `tag` | Dimensions beyond model, provider, `workload_class`, `tag` | Requests |
|---|---|---|---|---|---|
| caller | `/v1/usage/me/analytics/*` | `RequireAuth` | `api_key_id`, `organization_id`, `agent_id` | api_key, agent | yes |
| team (member view) | `/v1/usage/teams/:teamId/analytics/*` | `RequireAuth` + team in active org + caller on the roster (404 / 403) | `api_key_id`, `user_id`, `agent_id` | api_key, user, agent | no |
| org (member view) | `/v1/usage/active-org/analytics/*` | `RequireAuth` + the organization's `member_usage_transparency` (on by default, else 403) | `api_key_id`, `user_id`, `team_id`, `agent_id` | api_key, user, team, agent | no |
| org (admin) | `/v1/admin/active-org/usage/analytics/*` | gateway `org.usage_limits.manage` at the active org | same as member | same | yes |
| platform | `/v1/admin/analytics/*` | `RequireAdmin` + gateway `admin.workspace.manage` (platform) | `organization_id` | organization | no |

`client` narrows only the session (Insights) reads. Member and team views have no raw listing, because a colleague's
total is shared and their requests are not. The platform level has aggregates only; an operator impersonates the owner
to see more.

| Route | Answers |
|---|---|
| `GET …/summary` | `AnalyticsSummary`: requests, tokens, cost, distinct users, keys and models, and the same for the window before |
| `GET …/series?granularity=5min\|hour\|day[&group_by=<dim>&top=1..8]` | `AnalyticsSeries`. Default granularity: up to 2 days 5min, up to 14 days hour, else day. 5-minute buckets are refused beyond 31 days |
| `GET …/breakdown?by=<dim>[&sort=tokens\|cost\|requests&limit=1..200&offset=]` | `BreakdownPage` with the distinct-key total. API keys come back without a `label`, because auth owns them. The key `none` is unattributed usage and also the filter that selects it |
| `GET …/reliability` | `AnalyticsReliability`: outcomes, p50/p95/p99 latency, TTFT, cache tokens, error classes |
| `GET …/reliability/series?granularity=` | The same per bucket |
| `GET …/waste` | `AnalyticsWaste`: spend worth a look, see [below](#spend-worth-a-look) |
| `GET …/forecast` | `SpendForecast`: this calendar month at the current pace, and unusual days, see [below](#forecast-and-unusual-days) |
| `GET …/cache` | `AnalyticsCache`: what prompt caching saved, see [below](#cache-savings) |
| `GET …/requests?status=&limit=1..200&cursor=` | The scope's generations, newest first |

`/value`, `/tools` and `/routing` ([auto routing](./models.md#auto-routing-tokevoauto)) are on every level;
`/cost-to-serve` on the administrative ones.

- Windows are `[start, end)`. A date-only end includes that whole UTC day.
- Complete buckets read rollups. A window that does not align reads raw facts, so every view covers the same
  instants, and is capped at 31 days.
- Reliability, `agent_id` and `tag` reads use raw rows and are capped at 92 days (`tokenusage.MaxReliabilitySpan`); a
  wider window is a 400, and the page then shows those figures as unavailable.
- Cost-to-serve returns its top 50 groups and an Other models remainder.

#### Spend worth a look

`/waste` adds up requests that had a cost and may have given nothing. A request has one reason, the first that fits:

| `key` | Rule |
|---|---|
| `failed` | it has an `error_class` other than `client_cancelled` |
| `cancelled` | the client closed it (`client_cancelled`) |
| `repeated` | an answered request of the same person, key, client session, model and input size came at most 10 minutes before. Input is prompt, cache read and cache write tokens together, and at least 1,000 |
| `cut_short` | the finish reason says that the output limit was reached |

This is where to look, not proof. Two different requests can have the same size, and a stopped answer can be exactly
what someone wanted. A request without a client session id is never `repeated`. An attempt that a provider charged before
Tokevo moved to the next provider is not included.

`share` is `null` without spend. `by_model` and `by_client` hold the top 10. `sessions` holds the top 20 with the main
reason and the cost of the whole session, only on the levels that may list requests; elsewhere it is empty and
`sessions_available` is false. Windows are capped at 92 days.

#### Cache savings

`/cache` compares each request with the same request without a prompt cache:

- **Saved on reads:** cache read tokens × (input price − cache read price).
- **Extra on writes:** cache write tokens × (write price − input price), with one-hour writes at their own price. Providers
  that write for free or at the input price add nothing.
- **Net savings:** the first less the second. It can be negative.

`token_usage` does not store prices. For every group of requests with one model, client, cost basis and `pricing_version`,
Tokevo looks for the price that explains the recorded cost to within 0.5%. It tries the current price, every earlier sell
price of the model, and the organization's own prices. Requests whose cost no price explains, and requests charged at
the fallback estimate, are left out of the savings; `spend_usd` less `priced_spend_usd` is how much that is. Requests without
a cost are not read.

`hit_rate` is cache reads ÷ (new input + cache reads + cache writes). `note` marks a model or tool whose caching
`costs_more` than it saves, or that has `hardly_used` a cheaper cached price: under 20% of at least a million input tokens.
Windows are capped at 92 days. `cache_savings_usd` on the older `/v1/usage/me` summaries is a different figure: reads only,
at today's price.

#### Forecast and unusual days

`/forecast` is about the current calendar month in UTC. It ignores the window of the query and applies its filters.

- **Forecast:** the month so far, and for each day left the average of the same weekday in the last 28 complete days. Today
  counts as at least its weekday average. With less history, the days since the first request are used, and `forecast_usd` is
  null with fewer than seven.
- **Range:** the part still to come, scaled to the cheapest and the dearest of the complete weeks. It is what those weeks
  did, not a statistical confidence. Null with fewer than two weeks.
- **Unusual day:** one of the last 28 days that cost over $5 and over three times the median of the days with a cost among
  the 14 before it. At least seven of those are needed.

An organization can email its owners and admins about an unusual day ([projects.md](projects.md#email-about-unusual-spending)).

`scripts/dev/seed-usage-analytics.sh` seeds two organizations and about 50k requests over 90 days.

### The internal-email gate

The platform reads under `/v1/usage` use `RequireInternalEmail` and 100 requests a minute. `RequireAdmin` does **not**
apply: any internal user may see the organization-wide dashboard. No principal answers **401**. The caller's verified
email must end in `"@" + domain` for a domain in **`INTERNAL_EMAIL`** (empty by default), else **403**.
`preview@tokevo.local` passes when `ENABLE_PREVIEW_BYPASS=true`. Auth has the same logic in
`services/auth/internal/http/internal_email.go`.

## Related

- Endpoints and auth shapes: [api.md](./api.md)
- Forwarding and the scanner: [models.md](./models.md)
- `INTERNAL_EMAIL` and friends: [env.md](./env.md)
