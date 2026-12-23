# Usage metering, limits and analytics

How Tokevo counts tokens, prices them, caps them and reports on them.

Paths are relative to `services/core/internal/`.

## The shape of it

```
admitted inference -> creditgate.Settle -> settlement transaction
                                          (usage + resolution + limit + outbox/observation)
bypassed inference -> durable journal -> batched replay -> raw + rollups
OTLP signals ------> clienttelemetry -> client_telemetry_events (nonbilling)
Submit callers ----> durable journal -> batched replay -> raw + rollups
```

Core configures durable intake before starting HTTP intake. Routed `Record` and
`Submit` persist normalized identity, timestamp, attribution and price before
returning ownership; one invalid record cannot roll back other events. Replay pages
use `USAGE_WRITER_BATCH` (default 200), polled every `USAGE_WRITER_FLUSH_MS`
(default 500ms). `USAGE_JOURNAL_MODE` selects the store; any other value fails boot.

### Database journal (`USAGE_JOURNAL_MODE=db`, the default)

Intake is one `INSERT ... ON CONFLICT (entry_key) DO NOTHING` into
`usage_journal_entries` (a regular logged table) bounded by 2s. `entry_key` is the event's execution id, so a redelivered execution is one
entry; an event that writes no usage row (reservation-only) gets a fresh key. The
payload is the normalized `UsageEvent` (money as exact decimal strings); no
prompt, response or credential is stored. If the insert fails or times out, the
event is parked in the file journal under `USAGE_JOURNAL_DIR` (default
`data/usage-journal`) and moved into the table once the database answers: at
startup (bounded to 30s) and on every replay tick, idempotent on the entry key.
That fallback is best effort: on ephemeral container disk it survives an outage,
not the loss of the pod. With neither store available `Submit` returns false and
the caller keeps reservation ownership. Client telemetry (OTLP) is refused at
intake; OTLP records found in a legacy file journal are inserted dead-lettered,
never metered.

Every replica drains the shared table (`usagetracking/durable_claim.go`,
`infra/usagejournal/db.go`):

- **Claim.** `FOR UPDATE SKIP LOCKED` over due, non-dead-lettered entries in
  `(next_attempt_at, id)` order, stamping a per-claim lease token and a 60s
  `lease_until` on the database clock. An unexpired lease is never taken; an
  expired one (a dead or stalled replica) is claimable by any replica.
- **Persist.** One transaction locks the entries the lease still holds, writes
  their `token_usage` rows and rollups (the token-usage repository joins the
  ambient transaction) and, in that same transaction, deletes the entries that
  need nothing else and marks the rest `persisted_at` with the priced event.
- **Settle.** For each persisted entry with a usage-limit reservation, one
  transaction locks it if still held, finalizes the reservation and deletes it.
  Settlement stays per entry, so a batch never holds usage-limit
  window locks (including the shared platform window) across many reservations;
  a persisted entry is only settled on redelivery, never written again.
- **Fencing.** A replica whose lease was taken over finds nothing held and does
  nothing; its release and failure writes match no row. A crash before a commit
  leaves the entry as it was; after it, the next step remains.
- **Failures.** Fresh entries share one transaction with the retry ladder; a
  failed batch is bisected with single attempts. A failing single entry counts
  an attempt, backs off exponentially (2s doubling to 1h), records a bounded
  UTF-8 `last_error` (1024 bytes) and is dead-lettered after 12 attempts (about
  68 minutes of failure); an `usage_identity_conflict` or an undecodable payload
  is dead-lettered at once. An entry that failed before is retried alone, so a
  poison entry cannot fail its neighbours again. A failure caused by the shared
  15s tick deadline is not counted: the entry is released. Dead-lettered entries
  are retained, never deleted automatically; requeue after repair with
  `UPDATE usage_journal_entries SET dead_lettered_at = NULL, attempts = 0,
  next_attempt_at = now() WHERE id = ...`.

Gauges come from the shared table (refreshed at most every 10s per replica, so
every replica reports the same value: aggregate with `max`, not `sum`):
`tokevo_usage_journal_pending`, `tokevo_usage_journal_oldest_pending_age_seconds`
(database clock) and `tokevo_usage_journal_dead_lettered`. Per replica:
`tokevo_usage_journal_intake_total{store="db|file_fallback|failed"}`,
`tokevo_usage_journal_fallback_drained_total` and
`tokevo_usage_write_results_total`. Alert on any `file_fallback` or `failed`
intake, a growing oldest-pending age and a non-zero dead-letter count.

Boot in db mode fails when the journal table is missing (apply the schema or choose file
mode). Only db-mode replicas drain the table: before switching a deployment to file
mode or rolling back to an image without it, wait for
`tokevo_usage_journal_pending` to reach 0; anything left stays retained, not lost,
until a db-mode replica runs again.

Billing settlement (`creditgate.Settle`) does not use the journal.

### File journal (`USAGE_JOURNAL_MODE=file`)

Each replica keeps its own journal under `USAGE_JOURNAL_DIR`; mount persistent
storage per replica (Compose provides a named volume). Pending events survive a
restart of that replica only. Monitor
`tokevo_usage_journal_pending`, `tokevo_usage_journal_oldest_pending_age_seconds`,
`tokevo_usage_journal_replay_suspects{state="suspect|quarantined"}` and
`tokevo_usage_write_results_total`, plus journal error logs. In this mode all
journal gauges are per replica.

A page whose batch insert fails is bisected to isolate the failing records, under
the one `flushTimeout` (15s) deadline per tick. Each replica remembers in memory,
per journal id (bounded to 4096 ids, forgotten after an hour unseen), the
smallest failing batch that held it, so a tick that runs out of time resumes the
bisection on the next tick instead of repeating it. Unsuspected entries replay
first, then suspects, and quarantined entries (failed alone) last on a single
attempt. A quarantined entry is never acknowledged, deleted or rewritten; it
stays in the journal and is retried on every page that holds it until it
persists or an operator repairs it. A restart loses only this hint.

OTLP uses a separate synchronous nonbilling store and returns 503 on failed
persistence so its exporter can retry; see [client telemetry](client-telemetry.md).

Partition creation and retention are described in
[usage partitioning](usage-partitioning.md). A bounded historical settlement sweep
revisits old facts independently of the live reconciliation watermark; its
persisted cursor is shared across replicas and restarts.

## Token usage capture

### `UsageEvent` — the normalized payload

`domain/usagetracking/entity.go`. The construction sites, all producing a
`UsageEvent` rather than a `TokenUsage` directly:

| Site | Covers |
|---|---|
| `handlers/passthrough/passthrough.go` (`RecordUsage`) | Every forwarded dialect: chat completions, messages, responses, images, transcriptions and System One |
| `handlers/realtime/meter.go` | Realtime turns, their input transcriptions, and speech |
| `handlers/websearch/handler.go` | `/v1/web_search` and `/v1/web_fetch` |
| `handlers/usagelimitguard/guard.go`, `infra/billing/limit_reserver.go` | Estimates only, never recorded |

`normalize()` defaults `Source` to `"proxy"`, derives
`TotalTokens = input + output + cacheRead + cacheCreation`, defaults `CreatedAt`
to now, and computes cost unless `HasExplicitCost` is set. An explicit zero, such
as a free internal price, is stored as zero.

The batch writer (or `Service.Record` on the sync path) then fills in the
organization and persists via `tokenusage.Service.RecordUsageBatch`. The
writer also owns finalizing each event's usage-limit reservation with actual
amounts — on acceptance `Submit` returns true and the handler's deferred
Finalize/Cancel stands down; on a drop it returns false and the deferral
keeps the reservation.

### Presence is observed, not asserted

`UsageKnown` (AT-28l) is a **separate fact from the counts**. A provider reporting
zero has *evidenced* a free generation and owes a zero-cost capture. One reporting
nothing has evidenced nothing, and AT-39 releases the hold with the whole ceiling
booked as platform exposure. The usage scanner therefore sets `Found` only when it
saw a counter; see [Passthrough metering](#passthrough-metering).

### Reliability

`withRetry` retries each write up to 3 attempts with backoff `{200ms, 1s}`.
After the last failure it emits the log line **`usage_record_dropped`** — Loki
alerts match on that exact string. Under the durable journal the event itself is
kept and retried, and finally dead-lettered, as described
[above](#database-journal-usage_journal_modedb-the-default).

### Rollups are part of the write statement

`tokenusagerepo.CreateBatchWithRollups` writes the raw rows and both rollups in
**one statement**: the raw insert's `RETURNING` set, which excludes duplicates,
feeds a grouped upsert per rollup table (`COALESCE(project_id,'')`,
`COALESCE(organization_id,0)`, 5-minute floor buckets, `DATE(created_at)`). There
are no per-row rollup triggers for these rows (they would cost two row-locking
upserts inside every insert), no materialized views and no rollup cron job.

### Who maintains the aggregates — all three writers, named

`token_usage_5min` and `token_usage_daily` have **exactly three writers**, and the
list is the whole contract. Anything else that touches them is refused: the
usage-maintenance boundary takes rollup DML away from the runtime role,
and both remaining guards **RAISE and abort the transaction** — an undeclared
direct INSERT (`token_usage_rollup_insert_is_derived`) and a declared write that
would *shrink* a total (`token_usage_rollup_key_frozen`). Neither is a silent skip.

| Writer | Verb it covers | How it reaches the rollups |
|---|---|---|
| `record_usage_batch(jsonb)` | every **unsettled** row — the routed batch writer's flush | SECURITY DEFINER, called by `CreateBatchWithRollups`; folds its own rows in the same statement, under `tokevo.usage_rollup_write = 'on'`, which the caller declares with `SET LOCAL` in the same transaction; migrations also attach it to the function, best-effort (a migration role without `SET ON PARAMETER` gets a `WARNING` and no attachment) |
| `token_usage_settled_rollup_fold()` | the settlement's **own INSERT** — `CreateForSettlement`'s insert branch | `AFTER INSERT` trigger on `token_usage`, fires only for a row that arrives with `settled_at` set |
| `correct_token_usage_rollups()`, keyed on all eight columns | the settlement's **adoption UPDATE** of a pre-existing analytics row | `AFTER UPDATE` trigger; applies the cost **delta**, so the bucket ends at the customer charge rather than at charge + estimate |

**The settlement path has its own definer function on purpose.** It cannot go
through `record_usage_batch`: that writer re-rates from the analytics estimate,
while AT-30 makes `token_usage.estimated_cost_usd` *the* customer charge
(`settlement_adapters.go`).

The two rollup-writing branches never both fire for one row. The trigger stands
down when `tokevo.usage_rollup_write` is declared — so a declared writer folding
its own rows keeps that job even if it later learns to write sealed rows — and it
covers `INSERT` only, leaving the `UPDATE` to the corrector.

**Both bucket keys are computed in UTC** (`SET "TimeZone" = 'UTC'` on all three
functions). `DATE(created_at)` on a `timestamptz` is evaluated in the *session's*
zone, while every reader computes its window in UTC, so without the pin a non-UTC
cluster would put a 02:00Z row in the previous day's bucket.

#### Repairing short rollup buckets

The boundary leaves the runtime unable to touch a bucket by hand. Two SQL verbs
find and repair buckets that are short of their settled rows:

- `settled_usage_rollup_shortfall(from, to)` — read-only. Reports key groups
  containing a sealed row whose bucket is **short of its own source rows**.
  Shortfall only: a bucket may legitimately outlive a dropped `token_usage`
  partition, so a negative difference is history rather than damage.
- `repair_settled_usage_rollups(from, to)` — adds each shortfall to its bucket,
  creating the bucket when absent, and returns how many it touched. It adds a
  positive delta and never writes a total, so it is **idempotent** (a second pass
  computes zero) and cannot erase a bucket whose facts have been pruned. It is
  `SECURITY INVOKER` and revoked from `PUBLIC`: run it **as the usage-maintenance
  owner** once the boundary is installed — through
  `cmd/repair_settled_usage_rollups`, which lists first and writes only with
  `-apply` (activation runbook §2.5). The reconciler evaluates the shortfall
  invariant over each settled row's own five-minute bucket and reports a hit as a
  `B2` inconsistency, so the damage is a number as well as a query.

#### Re-creating these functions by hand un-pins them

`CREATE OR REPLACE FUNCTION` replaces a function's `SET` options as well as its
body — every option the new definition does not name is **dropped**, not merged.
Re-applying an old definition of the rollup writers or the settled-usage fold
silently removes the UTC pin, and an old corrector restores the six-column key,
which aborts a settle transaction whenever two API keys share a bucket. The
ordered migration runner cannot cause this; the exposure is manual re-application
of an old definition. Always start from the definitions in the current schema.

### Prometheus

The writer emits (registered on the per-process registry by
`bootstrap/runtime/metrics.go`):
`tokevo_usage_requests_total{source,status_class}`,
`tokevo_usage_tokens_total{kind}` (`prompt`, `completion`, `cache_read`,
`cache_creation`, and `cache_creation_5m` + `cache_creation_1h`, which split
`cache_creation` by TTL and sum to it), `tokevo_usage_cost_usd_total`,
`tokevo_usage_request_duration_ms{stream}`,
`tokevo_usage_time_to_first_token_ms`, `tokevo_usage_writer_queue_depth`,
`tokevo_usage_writer_flush_rows`, and
`tokevo_usage_events_dropped_total{reason}` (`queue_full` | `write_failed`).

The inference path adds five series of its own (`domain/inferencemetrics`). Every label value comes from a fixed allow-list;
anything else is `other`.

| Series | Labels | Counts |
|---|---|---|
| `tokevo_inference_stream_end_total` | `reason` = `complete`, `client_gone`, `idle_timeout`, `max_lifetime`, `upstream_error` | How each streamed passthrough response ended. `idle_timeout` is `STREAM_IDLE_TIMEOUT` and `max_lifetime` is `STREAM_TIMEOUT`; see [stream lifetime](stream-lifetime.md). |
| `tokevo_inference_reject_total` | `stage` = `guard`, `model`, `cooldown`, `credit`; `code` | Requests refused before an upstream answered. `guard` is traffic-guard's scopes, `model` an unknown model or a failed `tokevo/auto` route, `cooldown` the provider capacity step (`upstream_cooldown` or the provider's own `concurrency_limit`/`rate_limit`), `credit` billing admission (the ADR-0001 §9 codes) and `usage_limit_exceeded`. A `model`/`model_not_found` request the model gate proved unservable ran no traffic-guard transaction first ([models.md](models.md#resolution-cache-and-the-model-gate)). |
| `tokevo_inference_cooldown_park_seconds` | `provider_kind` | How long one upstream 429 parked a scope, after every clamp. |
| `tokevo_upstream_conn_reused_total` | `reused` = `true`, `false` | Whether each upstream attempt got an idle pooled connection. |
| `tokevo_inference_repeat_prompt_total` | `client` = `claude`, `codex`, `omp`, `other` | Client resends: a `/v1/chat/completions`, `/v1/messages` or `/v1/responses` request whose hashed session key and prompt id this replica saw within the last 60 s. The prompt id is Claude Code's `X-Claude-Code-Prompt-Id` hint header when sent, else a digest of the last user message. It is fed only the HMAC session key ([models.md](models.md#session-aware-endpoint-choice)), never the raw id. It is counted before traffic-guard, so resends that traffic-guard refused are included. State is a per-replica LRU (10k entries, 60 s), so it undercounts across replicas. A request with no session is not counted. |

#### Request-stage timing

Four histograms say where an inference request spends its time before and
after the upstream dispatch (`domain/inferencemetrics/stages.go`). Their labels
are code-owned enums; no tenant, organization, user, key, session, request or
model id can become a label, and an unknown value is `other`.

| Series | Labels | Observes |
|---|---|---|
| `tokevo_inference_admission_stage_seconds` | `stage`, `outcome` = `ok`, `rejected`, `error`; `route_kind` = `auto`, `direct` on `model_resolution` and `total` only | One admission step on a generation route (`POST` `/v1/chat/completions`, `/v1/messages`, `/v1/responses`, `/v1/images/*`, `/v1/systemone`). `rejected` is a refusal on the request's merits; `error` is an infrastructure failure. Stages are listed below. `route_kind=auto` is a request that named `tokevo/auto` and was handed to the router, whose `model_resolution` includes any classifier wait; every other stage has an empty `route_kind`, which Prometheus stores as no label. Aggregate `without (route_kind)` for totals. |
| `tokevo_inference_upstream_headers_seconds` | `endpoint` = `chat`, `messages`, `responses`, `images`, `systemone`, `other`; `stream` | Upstream dispatch to the response headers of the attempt that was relayed. Capacity re-acquires and credential rotations between attempts are included. |
| `tokevo_inference_upstream_first_byte_seconds` | `endpoint`, `stream` | Those response headers to the first response byte relayed to the client. Keep-alives do not count. |
| `tokevo_inference_upstream_first_content_seconds` | `endpoint`, `stream` | Upstream dispatch to the first server-sent event carrying generated content. On `chat`, `messages` and `responses` that is a Messages `content_block_delta`, a Responses `response.*.delta`, or a chat chunk whose `delta` has non-empty `content`, `reasoning_content`, `reasoning` or `refusal`, or any `tool_calls`. On other families it is the first non-empty `data:` event other than `[DONE]`. Only 2xx event-stream answers are observed. |

The admission clock starts at core's first engine middleware after the inbound
server span (`middleware.InferenceAdmissionClock`). The `stage` values are:

| `stage` | Seam |
|---|---|
| `identity` | Clock start to the `/v1` group: the delegation-JWT check, the auth middleware, authorized-request population and the internal/invited email check. |
| `user_load` | The app-user load (`gateway/auth` `ensureAppUser`), including self-heal provisioning and the RBAC snapshot attach. |
| `model_gate` | The pre-traffic-guard model gate. A model proved unservable is `rejected`. |
| `model_resolution` | The dialect handler's `tokevo/auto` routing and provider-model selection. A model missing from the platform catalog is `rejected`, even when the organization's own key then serves it. |
| `traffic_acquire` | Traffic-guard's organization, user, team and key capacity transaction. |
| `byok_route` | The organization-key lookup, for an organization on the principal. |
| `pool_credential` | Claude Pool credential selection on `/v1/messages`. |
| `guardrail_input` | The guardrail request screen. A block or a refusal for an unavailable screen is `rejected`. |
| `provider_capacity` | The provider capacity acquire (cooldowns and the provider's own scopes). |
| `usage_limit_reserve` | The usage-limit reservation when billing does not authorize the request: billing off, the organization not enrolled, or an organization key. |
| `credit_authorize` | Billing admission through the coordinator. With billing enabled the usage-limit reservation is taken in the same transaction, so it is counted here rather than under `usage_limit_reserve`. |
| `billing_dispatch` | The credit gate's pre-dispatch step, which marks the attempt dispatched. It is observed only when a gate is wired in. |
| `total` | Clock start to the upstream dispatch, for dispatched requests only. A BYOK forward that falls back is one admission, measured to its first dispatch. |

The `ok` child of every stage (both route kinds of `model_resolution` and
`total`) and every `endpoint`/`stream` pair exist at zero from boot. The
`rejected` and `error` children are created on first use. The bound is
(13 stages + 2 split stages) × 3 outcomes and 6 × 2 children for each upstream
series.

Two counters cover `tokevo/auto` itself (`domain/inferencemetrics/modelrouter.go`),
for live routed requests only (previews are not counted):

| Series | Labels | Counts |
|---|---|---|
| `tokevo_model_router_classifications_total` | `result` = `cache_hit`, `coalesced`, `called`, `timeout`, `failed`, `backoff`, `skipped` | How a request that needed a classification got it. `coalesced` waited for an identical concurrent request's call; `timeout` gave no answer within the policy's classifier timeout (plus 100 ms router grace); `backoff` was not called after a recent failure; `skipped` is `count_tokens` with no earlier classification. Every result but `cache_hit`, `coalesced` and `called` routes to the fallback tier. |
| `tokevo_model_router_decisions_total` | `reason` = the routing reasons ([models.md](models.md)) plus `unroutable` | Each live decision. `classifier_failed`, `classifier_skipped` and `no_request_text` are fallback-tier decisions; `unroutable` is a request no candidate could serve. |

The success path resolves its child once at init, so an observation is an
array index plus one atomic histogram update with no allocation.

Each upstream attempt also gets an OpenTelemetry client span,
`inference.upstream_attempt`, from the process tracer. It records only when
`OTEL_ENABLED` installed the exporter. Its attributes are
`tokevo.inference.attempt` (1, 2, … within the forward), `.endpoint`, `.stream`,
`.provider_kind` (allow-listed) and `.status_class` (`2xx` … `5xx`, or `none`
when no status line arrived). A rotated or failed attempt ends its own span. The
relayed attempt's span ends when the forward returns. No URL, header,
credential, body or tenant id is attached. The upstream client is not
`otelhttp`-wrapped, so no `traceparent` is sent to a provider and the
forwarded bytes and headers are unchanged.

#### Core job freshness

`domain/jobmetrics` exports three gauges per background job, labelled by `job`
only (`insights_summary`, `insights_link`, `usage_report`; anything else is
`other`): `tokevo_core_job_last_run_timestamp_seconds` (the last run's end,
success or not), `tokevo_core_job_last_success_timestamp_seconds` and
`tokevo_core_job_last_run_duration_seconds`. All three are 0 until the job's
first run in the process. They are per replica, and only the replica that owns
the jobs updates them. A summary run is the generation pass plus the capture
sweep and succeeds when neither failed. A link run is one reconciler
`RunOnce`. Alert on `time() - last_success` exceeding a few intervals while
`last_run` is still moving.

A local dashboard for them, and the gateway's per-upstream series, is
provisioned as `ee/infra/docker/observability/grafana/provisioning/dashboards/tokevo-inference-path.json`.

## The `token_usage` table

GORM model: `domain/tokenusage/model.go` (`TokenUsage`). There is deliberately
**no `dbschema` struct** — the table is migration-managed. (Nothing is
GORM-auto-migrated in any case: `database.AutoMigrate` runs golang-migrate, and
`database.SchemaRegistry` is consumed only by `cmd/gormgen`.)

The model file is the authoritative column list. The columns whose meaning is not
obvious:

| Column | Meaning |
|---|---|
| `model` | The public id the caller asked for (after alias, bare-id and auto routing) |
| `routing_target` | The upstream model id actually executed |
| `estimated_cost_usd` | The price charged; on a settled row it *is* the customer charge |
| `provider_cost_usd` | The [cost to serve](#cost-to-serve-beside-the-price-charged); NULL means unpriced |
| `list_cost_usd` | Tokevo list value of a row served on an organization's own key, whose `estimated_cost_usd` is the organization's internal price |
| `credential_source`, `pool_credential_id`, `org_credential_id` | Which secret served the request |
| `cache_creation_1h_tokens` | The one-hour part of `cache_creation_tokens`; a subset, not added to `total_tokens` ([billing §2.3a](../../../ee/docs/billing.md#23a-core--1h-and-5m-cache-writes)) |
| `usage_limit_reservation_group_id` | Joins the row to its usage-limit reservations |
| `settled_at` | Set only by the settle transaction; the database then refuses to change the row |
| `workload_class`, `tags`, `agent_*` | Attribution, described below |

`guard_usage_identity` keeps a transactional global identity registry
(`usage_event_identities`). An identical replay never contributes twice, even with
a different created-at timestamp; conflicting evidence fails with
`usage_identity_conflict`.

Reasoning tokens are included in output tokens rather than added again.

### Cost to serve beside the price charged

`estimated_cost_usd` is the **price charged**: `usagetracking.EstimateCost`
prices it from the `provider_models.pricing` catalog by model id (the first
active priced row). `provider_cost_usd` is the **cost to serve**: what the
provider charged Tokevo for the same tokens, priced on the request path from
the serving provider model's catalog lines
(`provider_models.pricing`, micro-USD per thousand tokens) by
`passthrough.RateUsage` with integer arithmetic scaled once. It is NULL
when the model carries no price line — "unpriced" and "free" are different
facts — and NULL on the failure-only row, which has no counts to price.

The rollups do not carry it. Their eight-column keys are frozen and their one
writer is mirrored by the settled-row fold trigger, so the column is read from
the fact table, as reliability is:

```
GET /v1/admin/analytics/cost-to-serve
GET /v1/admin/active-org/usage/analytics/cost-to-serve
```

Both are registered only on surfaces with administrative standing (platform,
organization admin); a member's own analytics never carries it. The response
puts the price charged over the **priced** rows beside the provider cost and
derives `margin_usd`, `margin_pct` and `coverage` (priced ÷ all requests); a
low coverage means "we cannot price these", not "we make money on them". The
console renders it as the "Cost to serve" panel under the KPI tiles.

Under `PRICE_SOURCE=offerings` the cost comes from the serving offering's cost
version instead; see [models.md](models.md#price-source-price_source).

### Attribution dimensions

Each is nullable, copied from the request, and read from the fact table because
the rollup keys are frozen.

| Dimension | Source | Reference |
|---|---|---|
| Workload class | `X-Tokevo-Workload-Class`, declared by the caller | [workload-class.md](./workload-class.md) |
| Tags | `X-Tokevo-Tag`, declared by the caller. A request with two tags counts under both, so tag rows do not sum to the total | [tags.md](./tags.md) |
| Agent | The API key's agent assignment as it stood at admission, carried in the signed principal claims. Reassigning a key changes future rows only | [agents.md](./agents.md) |

The agent CHECK (`token_usage_agent_shape`) requires `agent_type`, `agent_id` and
`agent_revision` together, or all three NULL.

### Request-grade dimensions

All are nullable; a path that cannot capture a value reads NULL, never a fake
zero.

- `api_key_id` — the auth-side `api_keys.id`, NULL for a session caller. No FK on
  purpose: rows must outlive key deletion.
- `duration_ms` — upstream dispatch to last byte, or to the error.
- `time_to_first_token_ms` — streaming only: dispatch to the first response byte.
- `status` — what the client received. `upstream_status` — what the provider
  returned when the two differ.
- `error_class` — coarse machine class from `usagetracking.ClassifyStatus`:
  `upstream_error`, `upstream_rate_limited`, `timeout`, `client_cancelled`,
  `request_rejected`; plus `fallback` on an abandoned
  [virtual model](./models.md#virtual-models) candidate. NULL on success.
- `credential_source` — `provider_key`, `pool` (Claude Pool), `org_key` (the
  organization's own key) or `org_key_fallback` (served on Tokevo after that key
  failed). A pooled row is admitted, priced and settled exactly like a
  provider-key row. These columns are deliberately not rollup dimensions, so
  pooled reporting reads `token_usage` by day.
- `finish_reason` — the provider's stop reason (`stop`, `length`, `tool_calls`,
  `end_turn`, ...).
- `request_id` — the gateway request id.

**Failure rows.** An upstream failure produces a zero-token row with `status` and
`error_class` set. It carries **no usage-limit reservation group**: the
dispatcher's deferred Finalize/Cancel keeps owning the reservation. A successful
response that reports no usage writes no row.

**An abandoned stream writes its settled row, not a failure row.** A client that
disconnects mid-stream has already caused the tokens to be generated (AT-21), so
the request settles at the stream tail with its real counts, as AT-39 row 4
(`client_disconnect`).

### `project_id` is dead

`project_id` exists on `token_usage` (and on the rollups, settlement dimensions and request
archive that copy it), but **nothing writes it.** `UsageEvent.ProjectID` is copied to the row, and no
construction site sets it. Every row has `project_id IS NULL`.
It is a free-text column, not a foreign key. **The live billing-attribution dimension is
`organization_id`.**

### Organization attribution

`usagetracking.Service.withOrganization` → `ResolveOrganization` does a
sole-org-membership lookup against `organization_members`. A user who belongs to
exactly one org gets attributed to it; a multi-org user resolves to nil and the
row is written with a null `organization_id`.

Both rollup tables key on `organization_id` (`uk_token_usage_5min` / `uk_token_usage_daily`).

## Passthrough metering

Passthrough forwards bytes without parsing them, so token counts come from a
**stream scanner** that taps the response on its way to the client:
`usageScanner` in `infra/inference/passthrough_usage.go`.

Mechanics are documented in [models.md](./models.md#the-streaming-usage-scanner).
The metering-relevant parts:

- The scanner sits on the tee side of an `io.TeeReader`, so it sees exactly the
  client's bytes and cannot alter them. Its `Write` never errors and never
  short-writes.
- It parses both dialects across **all four priced token classes**, keeping the
  **larger** of each counter across SSE events:

  | | Anthropic | OpenAI |
  |---|---|---|
  | prompt | `input_tokens` (also the nested `message.usage` on `message_start`) | `prompt_tokens` |
  | completion | `output_tokens` | `completion_tokens` |
  | cache read | `cache_read_input_tokens` | `prompt_tokens_details.cached_tokens` |
  | cache write | `cache_creation_input_tokens` | *(no counterpart)* |
  | 1h part of cache write | `cache_creation.ephemeral_1h_input_tokens` | *(no counterpart)* |

  **The two dialects relate cache-read to the prompt figure in OPPOSITE ways, and
  the scanner normalizes both onto the disjoint shape the price catalog charges.**
  Anthropic's cache classes are *disjoint from* `input_tokens`, so they add to the
  prompt total; OpenAI's `cached_tokens` is a *subset of* `prompt_tokens`, so it is
  subtracted out — passing the raw pair through would charge every cached token
  twice, once at `per_1k_prompt_tokens` and again at `per_1k_cache_read_tokens`.
  A cached pair that cannot both be true (more cached than prompt, or a negative
  count) is **refused rather than repaired**: `PassthroughUsage.Inconsistent`
  settles with `UsageKnown: false`, because clamping the negative difference
  prices the whole prompt at the cheaper rate and invents a breakdown the provider
  never reported.
- The row's `total_tokens` and the usage-limit finalize both sum **all four**
  classes (`PassthroughUsage.TotalTokens()`), so cached tokens count toward limits.
- `Forward` records usage **only when `usage.Found`** — a provider that reports
  nothing produces no row, rather than a zero-token row that would look measured.

The event's `Source` defaults to `"passthrough"` (`passthrough.UsageSource`,
distinct from `"proxy"`) when a caller leaves it unset, and `RoutingTarget` is
set to the caller's model string. In practice every current caller — chat,
messages and responses alike — passes `Source: "proxy"` explicitly (under its
own billing classification, per [models.md](./models.md#api-dialects)), so no
row produced by those three dialects carries the `"passthrough"` label today;
the default remains for a producer that forwards without one.

A forwarded request passes usage limits and billing admission like any producer
(ADR-0002 AT-41). "A plain proxy" is a statement about response transformation,
not a licence to serve a request nobody paid for.

The gate lives **inside `passthrough.Forward`**, not in its callers, and it
runs **before** `ForwardPassthrough`. Both placements are load-bearing: gating in
each caller would be three copies of one money decision (and the copy that drifts
is the one nobody notices), and `ForwardPassthrough` writes the upstream status
line the moment it has one — after that no refusal envelope is expressible at all.

Passthrough is also the one dialect whose ceiling **cannot inject a limit**: the
forward is byte-for-byte, so its bound comes from a `max_tokens` found in the
caller's own body or from the catalog's `max_completion_tokens`, and a model with
neither is refused `422 not_safely_billable` rather than admitted unbounded. The
core-minted provider request key is deliberately **not** forwarded upstream, for
the same reason: adding an idempotency header would change the request the
customer sent.

`Forward` therefore reads two fields out of the body it otherwise treats as
opaque bytes: the output limit (under all three dialects' spellings — the largest
wins, because the provider honours one and this layer cannot know which) and `n`.
Reading them is not a contradiction of passthrough, which promises the bytes are
**forwarded** unchanged, not that they are never read; the usage scanner already
reads the response for the same reason. What the promise forbids is *mutation*,
which is why `n` above `TOKEVO_BILLING_MAX_CHOICES_PER_REQUEST` makes the
request **unboundable** rather than clamped. For a
credit-authorized org that surfaces as `422 not_safely_billable`; for a SHADOW or
unenrolled org it is served, because an org that is never charged has nothing for
a bound to protect.

One further passthrough-specific obligation: **the usage recorder reports whether
it took ownership of the usage-limit reservation, and `Forward` believes only that
answer.** Writing the row finalizes the reservation and finalizing twice would
double-count, so exactly one of the recorder and `Forward`'s deferred discharge
must release it — `UsageRecorder` therefore returns a `bool`, and `Forward`
suppresses its defer only when the recorder returns `true`. Having been *called*
is not the same claim as owning the group.
`RecordUsage` answers `true` only on paths where it discharges the group itself,
which includes a lost `token_usage` insert and a deployment with no
usage-tracking service wired in.

## Image metering

`/v1/images/generations` and `/v1/images/edits` are passthrough forwards
(`handlers/image`, `passthrough.Forward`) and meter like the text dialects,
with one difference: **the cost unit is an image.** `passthrough.Admission.Images`
carries the body's `n` (1 when absent) and the credit gate prices
`billingceiling.DialectImages` — the catalog's `per_image` / `per_request`
lines for that count — because an image model typically has no token line and
an image body has no output bound. A count over
`TOKEVO_BILLING_MAX_IMAGES_PER_REQUEST` (default 10) is **unboundable rather
than clamped**: the body goes out unchanged, so the gate cannot reduce it, and
a charged organization sees 422 while an uncharged one is served.

At settlement the usage scanner counts the top-level `data[]` of the provider's
answer (`PassthroughUsage.Images`) and the settler rates **what was produced**,
not what was authorized. A response with images is evidence even without a
`usage` block. The token figures on the row are the provider's own
(`usage.input_tokens` / `output_tokens`) or zero; the `source` is `image`.

Under a TPM policy an image body is bounded by `trafficlimit.PlanImagesReservation`
(text bytes + `n × ImageOutputTokens(quality)`) at both the traffic guard and
the provider capacity reservation, so it is neither refused as unbounded nor
counted at zero.

## Voice metering

`/v1/audio/transcriptions` meters like images with one difference: the unit
is a **second** of audio (`Admission.AudioSeconds` bound, `usage.seconds`
settled, `per_1k_audio_input_seconds` line, `source = transcription`).
Realtime sessions settle **one row per turn** (`source = realtime`, from
`response.done` usage split into text/audio/image and cached classes) and one
per input transcription (`source = realtime_transcribe`), each through its own
credit-gate admission; there is no session-level charge. The row's
`client_session_id` is the session or WebRTC call id, and its `request_id`
the turn's execution id, since all of a session's turns share one HTTP request.
Speech
(`/v1/audio/speech`, `source = speech`) settles one row per sentence attempt
on the Realtime model's token lines; a retried attempt is still billed and
carries `finish_reason = retried_unverified`. Voice paths reserve 0
tokens under a TPM policy (`trafficlimit.IsVoicePath`); requests and spend
limits still apply. See [voice.md](./voice.md).

`/v1/web_search` and `/v1/web_fetch` (`source = web_search` / `web_fetch`,
model `<engine>/web_search` or `<engine>/web_fetch`) settle one row per call,
priced from the answering provider's settings: one `per_web_search` unit for a
search that returned results, one `per_request` for a fetched page. An empty
search or a failed call is released uncharged. Both reserve 0 tokens under a
TPM policy (`trafficlimit.IsWebToolPath`). See [web-search.md](./web-search.md).

## OTLP ingest

Logs, metrics and traces go to a sanitized, nonbilling store. They never create
token usage, settlements or quota consumption. The [client telemetry reference](client-telemetry.md)
defines all routes, authenticated scope, bounds, replay identity, retention,
Tools analytics denominators and historical-rollup limitations.

## Usage limits

`domain/usagelimits/`, enforced from `handlers/usagelimitguard/`.

### Hierarchy

A policy's `scope_kind` is `platform`, `organization`, `team`, `user` or `agent`.
RBAC uses `org` instead of `organization` and answers authority questions; budget
policies answer admission and consumption questions. Applicable parents constrain
child limits, and an agent's tag budgets only narrow what that agent may spend.

- A team budget counts requests **attributed** to that team. Creating a team, or
  selecting one in a report, does not attribute a member's requests to it. How a
  key gets its team is in [usage budgets](../architecture/usage-budgets.md).
- Windows are fixed-duration or UTC `calendar_month`.
- `observe` records without blocking; `block` may return 429.
- Settlement resolves the reservation's original window, including across a month
  boundary. Resetting a counter does not refund wallet charges.

**Attributing older usage to teams.** Usage recorded before teams were captured
carries none. Run `backfill_token_usage_team_attribution()` as the
usage-maintenance owner to attribute it. It applies today's rosters, not the roster as it stood
then, and leaves a row it cannot resolve unattributed. A bucket that already has a
twin under the destination team is left for `fold_team_rollup_buckets(org_id)`
(`NULL` folds every organization), which adds the source into its twin, deletes the
source under a conservation check and returns the number folded.

### Tables

Created by the core baseline migration. Persistence and validation rules are in
[usage budgets](../architecture/usage-budgets.md); read them before changing these
tables.

**`usage_limit_policies`** — `scope_kind`, `scope_id` (null iff platform),
`allocation` (`shared` | `per_user` | `per_tag`), `window_seconds` (default **18000** = 5h),
`limit_usd` numeric(12,6), `limit_requests`, `limit_total_tokens`, optional
`provider` / `model` / `source` filters, `enabled`, `enforcement_mode`
(`observe` | `block`), `description`. Constraints: at least one limit non-null,
all limits ≥ 0.

**`usage_limit_windows`** — `policy_id` (CASCADE), `subject_key`,
`window_start`, `window_end`, `used_{requests,total_tokens,cost_usd}`,
`reserved_{requests,total_tokens,cost_usd}`, `extra_cost_usd` (an administrator's
extension of this window's USD limit; omitted from JSON when zero),
`status` (`active` | `reset`).

**`usage_limit_window_adjustments`** — the extend/reset log: `policy_id`,
`window_id` (both CASCADE), `subject_key`, `kind` (`extend` | `reset`),
`amount_usd`, `note`, `actor_user_id`, `created_at`.

**`usage_limit_reservations`** — uuid PK, `group_id` uuid, `policy_id`,
`window_id`, `status` (`reserved` | `finalized` | `canceled`), estimated and
actual amounts. Unique on `(group_id, window_id)`.

`token_usage.usage_limit_reservation_group_id` joins a usage row back to its
reservation group.

### Subject key

`"user:<id>"` when the policy is user-scoped **or** its allocation is
`per_user`; otherwise the constant `"shared"`.

### Windows

`currentOrCreateWindow` takes `pg_advisory_xact_lock(hashtext("usage-limit:<policyID>:<subjectKey>"))`,
looks for a row with `status = 'active' AND window_end > now()`, and creates one
if there is none: `window_end` is `now() + window_seconds`, or the end of the UTC
month for a `calendar_month` policy.

So a window resets **lazily**: once `window_end` passes, the next request opens a
fresh window and the stale row is simply never matched again. There is no
sweeper.

Manual reset (`POST …/usage-limits/windows/:id/reset`) locks `FOR UPDATE`, sets
`status = 'reset'` and `window_end = now()`, zeroes the three `reserved_*`
counters (leaving `used_*` as the historical record), and marks every
`reserved` reservation on that window `canceled`. The organization route logs it
in `usage_limit_window_adjustments`.

Extend (`POST /v1/admin/active-org/usage-limits/windows/:id/extend`) takes the
window's advisory lock, then `FOR UPDATE`, refuses a window that is not open now,
and adds `amount_usd` to `extra_cost_usd`; every decision on that window then
uses `limit_usd + extra_cost_usd`. See
[usage budgets](../architecture/usage-budgets.md#reservations-money-and-reset).

### Reserve → finalize / cancel

`CheckAndReserve` builds one decision per matching policy in a single
transaction. If any decision would exceed **and** that policy is
`enforcement_mode = 'block'`, the transaction aborts with `LimitExceededError`.
Otherwise it increments `reserved_*` and inserts one reservation per policy,
all sharing a fresh `group_id`.

`observe` policies produce decisions and metrics but never block.

`usagetracking.Service.Record` calls `FinalizeReservationGroup` with the actual
amount after a successful write; `usagelimitguard.Cancel` releases on the error
path.

`matchingPolicies` selects `platform`, plus the subject's `organization`, `team`,
`user` and `agent` policies — then filters on `provider` / `model` / `source`,
where a NULL filter column matches anything.

### Write-time hierarchy validation

| Check | Effect |
|---|---|
| `ValidateAgainstAncestors` | A child limit may not exceed a comparable ancestor. Compared on **rate** (limit ÷ window) when the windows differ. Violation → `ClampError` → HTTP **422** |
| `ValidateDescendants` | Warn-only. Populates `WriteWarnings.ChildrenExceeding`, capped at 100. Never blocks and never rewrites |
| `ResolveEffective` | Merges to the minimum rate per dimension (`usd`, `requests`, `total_tokens`); ties broken by scope specificity |

Runtime enforcement is min-wins across every matching scope.

Validation caps: `MaxLimitUSDExclusive` = 10^6 (mirrors `numeric(12,6)`),
`MaxWindowSeconds` = 366 days.

### Enforcement point

**There is no usage-limit middleware.** The reservation is taken by the **credit
gate** (`handlers/creditgate`), which every inference producer calls before it
contacts a provider: `passthrough.Forward` for the forwarded dialects, and the
realtime, audio and web search handlers for theirs.

**The gate owns the reservation in both modes**, and that is the reason it holds
the usage-limit service at all. When billing is on, the admission coordinator
takes the reservation inside the same transaction as the attempt row (ADR-0002
AT-6); when billing is off, there is no transaction to join and the gate takes it
directly. Producers therefore never branch on whether billing is enabled:
`Ticket.ReservationGroupID` makes each one's compensating `defer` identical in
both modes.

The pre-flight estimate always charges `Requests: 1` and estimates cost via
`usagetracking.EstimateCost`. Token estimation is a crude `ceil(runes / 4)`.

### Breach response

`usagelimitguard.WriteLimitExceeded` → **HTTP 429**:

```json
{
  "error": "usage_limit_exceeded",
  "message": "usage limit exceeded for <scope> policy <id>",
  "result": { "...": "full CheckResult" }
}
```

Headers: `X-RateLimit-Reset` (unix), `Retry-After` and
`X-RateLimit-Retry-After` (seconds), `X-RateLimit-Scope`, plus per configured
dimension `X-RateLimit-Limit-Cost-USD` / `-Remaining-Cost-USD`,
`X-RateLimit-Limit-Requests` / `-Remaining-Requests`,
`X-RateLimit-Limit-Tokens` / `-Remaining-Tokens`.

Producers call **`creditgate.WriteAdmissionRefusal`**, which renders whichever
admission refusal the error carries — the billing one below, or this 429 through
the writer above. It is one call rather than two on purpose: a usage limit and a
credit limit arrive at the same call site, they are different facts with different
remedies, and the one thing a handler must not do is render either with the
other's envelope (a customer with plenty of credit told to buy more, or a customer
out of credit handed rate-limit headers with no values in them). One entry point
means a producer cannot wire up one and forget the other.

### Billing admission refusals

Separate from the 429 above, and **one envelope shape across every dialect**
(ADR-0001 AZ-30). The reason is operational rather than aesthetic: a customer
whose balance ran out gets the same machine-readable answer whichever surface they
called, so a client library, a dashboard and a support query all read one field.
A frozen route can instead be switched to write this refusal, and the usage-limit
429, in its own error dialect (`TOKEVO_CORE_INFERENCE_DIALECT_REFUSALS`, B3); the
`billing` and `result` objects are unchanged there. See
[billing.md §4a](../../../ee/docs/billing.md#4a-dialect-bodies-on-the-frozen-routes-az-30-revision-b3).

| Condition | HTTP | `error` / `billing.code` | Retryable |
|---|---|---|---|
| confirmed insufficient credit, or outstanding debt | **402** | `insufficient_credit` | after funding |
| wallet frozen (dispute) | **403** | `billing_frozen` | no |
| billing unreachable, activation state unknown or past its `valid_until`, status lease unusable, tripped overage breaker, per-subject exposure cap | **503** + `Retry-After` | `billing_unavailable` | yes |
| request shape not safely billable | **422** | `not_safely_billable` | no |
| principal's organization not provisioned | **503** + `Retry-After` | `principal_provisioning` | yes |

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

Three properties worth stating because they are easy to get wrong:

- **503 is never 402** (AZ-31). Telling a funded customer to buy credits because
  billing was unreachable is a support incident and an accuracy failure, so the
  `billing_unavailable` message says explicitly that it is *not* a statement about
  the balance, and carries no top-up pointer.
- **The balance/top-up pointers appear only on 402.** A "top up here" link on a
  503 caused by an outage is the same accuracy failure in link form, and on a 422
  it points a client at a page that will not fix their request shape.
- **The client message is derived from the CODE, not from the refusal's detail.**
  The detail is written for an operator: it names activation modes, peer statuses,
  lease epochs, breaker triples and internal hosts. The 422 is the one exception,
  and not an exception to the rule — `not_safely_billable` is about the *caller's*
  request, so the detail is what makes the answer actionable, and it names token
  limits and price units rather than infrastructure.

## Pricing and cost

Under `PRICE_SOURCE=legacy` and `shadow` the one source is the
`provider_models.pricing` catalog; under `offerings` it is the versioned offering
prices ([models.md](models.md#price-source-price_source)). There is no hardcoded
price table beyond the fallback below.

### `provider_models.pricing` JSONB — per-model catalog rates

Who writes it, and how to change a price, is in
[models.md](models.md#writing-prices). Format:
`{lines: [{unit, amount_micro_usd, currency}]}` with units
`per_1k_prompt_tokens` / `per_1k_completion_tokens` and cache variants —
**micro-USD per 1K tokens**.

Read by `domain/analytics/pricing.DBSource`, cached 5 minutes in-process (a
failed read is not cached), and installed as the process-wide default at boot
(`bootstrap/runtime/data_initializer.go`, instance from
`infra.ProvidePricingDBSource`):

```go
tokenusage.SetDefaultPriceLookup(pricing.AsPriceLookup(d.PricingSource))
```

The same instance is the admission catalog, so an admin edit and its cache
invalidation reach the analytics estimate and the credit ceiling together.
Before that call, and in any process that never makes it (unit tests, offline
tools), `tokenusage` prices nothing.

### Calculation

```
cost = PromptPrice·prompt + CompletionPrice·completion
     + CacheCreationPrice·cacheCreation   (only when the rate is non-zero)
     + CacheReadPrice·cacheRead           (only when the rate is non-zero)
```

All arithmetic uses `shopspring/decimal`. A model the catalog does not price
falls back to $3 / $6 per 1M with a `fallback_pricing_used` warning and
`cost_basis = fallback_estimate`. A billing-enabled deployment never charges at
that rate: boot readiness (`pricing.CheckReadiness`) deactivates unpriced rows
under AUTHORITY, and admission refuses a credit-authorized request for an
unpriced model with 422 `not_safely_billable`.

A token class without a price line costs nothing, in this estimate and in a
billed charge alike (`billingceiling.RateLines`): with only a prompt and a
completion line, cache reads and ordinary cache writes are free, and with only a
cache line the uncached prompt is free. One-hour cache writes fall back to the
ordinary cache-write rate. Give a model every line it should charge for.

`RecordUsage` computes cost only when `EstimatedCostUSD.IsZero()`, the event did
not carry an explicit cost **and**
`shouldSkipAutomaticCostCalculation` is false — that guard returns true for
`Source == "otlp" && Provider == "codex"`, because Codex reports zero cost
explicitly and recomputing would invent charges. This guard remains for legacy rows; the current inference intake rejects OTLP before pricing, and client activity never calls this usage service.

`CacheSavings(model, cacheReadTokens)` = `(PromptPrice − CacheReadPrice) × tokens`,
zero unless the model has an explicit non-zero cache-read rate. Summed per model
onto `TotalUsage.CacheSavingsUSD`.

## Analytics

`domain/analytics/pricing` holds the `Source` interface, `DBSource` (a 5-minute
cache over `provider_models.pricing`) and `FallbackRate` ($3/$6 per 1M). It has no
tables and no jobs.

### Repository queries

`infra/database/repository/tokenusagerepo/`. Which table each read hits matters
for freshness — the rollups are trigger-maintained and therefore current, but
they aggregate at their own grain.

| Reads from | Methods |
|---|---|
| `token_usage` (raw) | `GetUserUsage`, `GetTopUsers`, `GetTotalUsage`, `GetUsageByModel`, `GetUsageByProvider`, `GetAllUsersUsage`, `GetUserUsageDetail`, `GetLeaderboard`, `GetPlatformStats`, `GetUserEnhancedDetails` |
| `token_usage_5min` | `GetActivityBuckets`, sub-day `GetUsageStatisticsWithGranularity`, sub-day `GetPlatformTrendsWithGranularity` |
| `token_usage_daily` | `GetDailyAggregates`, `GetUsageStatistics`, `GetPlatformDailyTrends`, `GetUserDailyUsageForLeaderboard` |

`tokenusage_repository_scoped.go` holds the org-scoped family, all filtering on
`token_usage.organization_id` via `applyScopeFilter`.

`tokenusage_repository_analytics.go` holds the analytics family
(`GetAnalyticsTotals`, `GetAnalyticsBreakdown`, `GetAnalyticsGroupedSeries`,
`GetAnalyticsReliability`, `GetAnalyticsReliabilitySeries`); `GetActivityPoints`
and `ListUserRequests` take the same `AnalyticsScope` predicates. Two builders spell the scope once per table
shape — `applyRollupScope` (sentinels: org 0, team 0, the all-zeros key) and
`applyRawScope` (NULLs) — so a level is never half-applied. Totals, breakdowns
and grouped series read the rollups; `rollupForWindow` picks the daily table
for day-aligned or multi-day windows and the 5-minute table for intra-day
ones. Only the request-grade questions the rollups cannot answer — outcomes,
latency percentiles, cache tokens, the raw listing — touch `token_usage`, each
bounded by the indexed scope columns and the time range.

`applyPlatformFilters` implements the `source` query parameter: empty for all,
`proxy` for proxy-only, `otlp` for historical OTLP-only rows. The Tools endpoint instead always restricts raw sources to `proxy`, `passthrough` and `image`.

### FOCUS export and value view

`GET …/analytics/export/focus` and `GET …/analytics/value` are mounted on every
surface. See [focus-export.md](./focus-export.md) (deferred from the verified
product scope) and [value-outcomes.md](./value-outcomes.md).

## Endpoints

Full paths in [api.md](./api.md). The gate split:

**Caller-facing** (`handlers/usage/route.go`, `RequireAuth` only):
`/v1/usage/me`, `/me/daily`, `/me/activity`, `/me/requests`, `/me/keys`,
`/limits/current`, `/active-org`, `/active-org/trends/daily`,
`/active-org/members`, and `/v1/generation`.

The caller's own views are owner-scoped:

- `GET /v1/generation?id=<execution_id>` — one generation's billing and metering
  record (`handlers/generation`). The id is the `X-Tokevo-Execution-Id` response
  header; another caller's generation reads as 404.
- `GET /v1/usage/me/activity` — activity buckets with `estimated_cost_usd`;
  `granularity=5min|day`, `model` and `provider` filter against the rollups.
- `GET /v1/usage/me/requests` — recent generations newest-first, keyset
  cursor pagination (`limit` 1..1000 default 50, opaque `cursor`), filters
  `model`, `provider`, `status=success|error`, bounded date range.
- `GET /v1/usage/me/keys` — per-API-key aggregates (requests, tokens, cost,
  error count, last-used); the null key groups session traffic and
  pre-attribution history.

Every range is validated to at most 366 days before any query runs.

### Usage analytics

`handlers/usage/handler_analytics.go` — one handler family mounted at five
scope levels. A level is an `analyticsSurface`: how the scope resolves from the
request, which query filters it honours, which breakdown dimensions it offers,
and whether it exposes the raw request listing. The handlers are closures over
a surface, so every level answers in the same shapes and validates by the same
rules. Filters always narrow *inside* the scope (an org admin's `team_id` is a
conjunct on `organization_id`), and a filter a surface does not honour is a
400, never silently ignored. `client` narrows the session (Insights) reads on the team
and organization levels; recorded usage has no client dimension, so every other
route answers 400 to it.

| Level | Mount | Gate | Filters beyond `model`, `provider`, `tag` | Dimensions beyond model, provider, `workload_class`, `tag` | Requests |
|---|---|---|---|---|---|
| caller | `/v1/usage/me/analytics/*` | `RequireAuth` | `api_key_id`, `organization_id`, `agent_id` | api_key, agent | yes |
| team (member view) | `/v1/usage/teams/:teamId/analytics/*` | `RequireAuth` + team in active org + caller on the roster (404 / 403) | `api_key_id`, `user_id`, `agent_id` | api_key, user, agent | no |
| org (member view) | `/v1/usage/active-org/analytics/*` | `RequireAuth` + the organization's `member_usage_transparency` (on by default) | `api_key_id`, `user_id`, `team_id`, `agent_id` | api_key, user, team, agent | no |
| org (admin) | `/v1/admin/active-org/usage/analytics/*` | gateway `org.usage_limits.manage` at the active org | same as member | same | yes |
| platform | `/v1/admin/analytics/*` | `RequireAdmin` + gateway `admin.workspace.manage` (platform) | `organization_id` | organization | no |

`agent_id` and `tag` filters are answered from the fact table, so their window is
bounded like reliability.

Each mount serves these routes (`/requests` only where the table says yes), plus
`/value`, `/tools`, `/routing` ([auto routing](./models.md#auto-routing-tokevoauto))
and `/export/focus`; administrative surfaces add `/cost-to-serve`:

- `GET …/summary` — `AnalyticsSummary`: rollup totals for the window
  (requests, tokens, cost, distinct users/keys/models) plus the same for the
  equal-length window before it.
- `GET …/series?granularity=5min|hour|day[&group_by=<dim>&top=1..8]` —
  `AnalyticsSeries`: the activity time-series, optionally split into the top
  groups of a dimension (the client folds the remainder into "other" from the
  ungrouped totals). Granularity defaults from the window (≤2d → 5min, ≤14d
  → hour, else day); 5-minute buckets are refused beyond 31 days.
- `GET …/breakdown?by=<dim>[&sort=tokens|cost|requests&limit=1..200&offset=]`
  — `BreakdownPage`: one page grouped by a dimension with the distinct-key
  total. Rows carry a `label` where core owns the entity (a member's email, a
  team's or organization's name); API keys are auth's and return unlabelled.
  The unattributed sentinel reads as key `none`, which is also the filter
  value that selects it again.
- `GET …/reliability` — `AnalyticsReliability`: outcomes, latency
  percentiles (p50/p95/p99, TTFT), cache tokens and the error classes seen,
  from the raw table.
- `GET …/reliability/series?granularity=` — the same per bucket.
- `GET …/requests?status=&limit=1..200&cursor=` — the scope's raw
  generations, keyset-paginated newest first.

`GET /v1/usage/me/teams` lists the caller's teams in the active org (with role)
for the member-facing picker; no active org yields an empty list.

Member and team views deliberately omit the raw listing: an aggregate of a
colleague's spend is the transparency the home org opted into
(`handler_scoped.go`'s DATA-EXPOSURE DECISION); their individual requests are
not. The platform level stops at cross-organization AGGREGATES — the
`organization_id` filter is one row of the by-organization directory with a
trend and a model/provider mix — and offers no member dimension and no raw
listing: those are a tenant's internals, which platform standing does not
read under the wall (R7); an operator impersonates the owner and uses the org
surface.

Windows use `[start, end)`. A date-only end includes the whole UTC day by moving
the exclusive edge to the following midnight. Previous periods are immediately
adjacent and equal in duration. Complete day/five-minute buckets read rollups;
unaligned windows read scoped raw facts so summaries, breakdowns, series and request
lists cover the same instants. Unaligned analytics windows remain capped at 31 days.

The `reliability` and `reliability/series` endpoints read raw `token_usage`
with `percentile_cont` sorts rather than the pre-summarised rollups, so their
window is bounded independently by `tokenusage.MaxReliabilitySpan` (92 days,
covering the 90-day preset); a wider window is a 400. The aggregate
endpoints (`summary`, `series`, `breakdown`) still answer the full range, and
the frontend checks the same bound so it skips the reliability request and
shows the outcome/latency figures as unavailable with an explanation instead
of an error.

Legacy platform readers follow the same half-open boundaries and use exact raw
facts for partial buckets. Cost-to-serve returns a disclosed Other models remainder
beyond its top 50 groups, from the same database snapshot as its totals.

Local data for the page: `scripts/dev/seed-usage-analytics.sh` builds two
organizations, three teams, members, keys and ~50k requests over 90 days
through the API where RBAC matters and direct SQL where it does not.

The member-facing `active-org` handlers go through `requireMemberOrgUsageAccess`:
an organization that has switched `member_usage_transparency` off answers 403, and
its usage stays on the gateway-gated `/v1/admin/active-org/usage*` surface.

**Platform** (mounted in `routes/v1/admin/admin_route.go`, not `route.go`):
`/v1/usage`, `/by-organization`, `/organizations/:orgId[/trends/daily|/members]`,
`/stats`, `/statistics`, `/trends/daily`, `/leaderboard`, `/users`,
`/users/:userId[/enhanced]`.

### The internal-email gate

```go
usageGroup := router.Group("/usage")
usageGroup.Use(
    middleware.EnrichPrincipalEmail(r.emailLookup),
    middleware.RequireInternalEmail(),
    middleware.RateLimitMiddleware(100),
)
```

`RequireAdmin` does **not** apply. This is a domain gate, not an RBAC gate — the
org-wide usage dashboard is meant to be reachable by any internal user, not just
platform admins.

1. **`EnrichPrincipalEmail`** — when `principal.Email` is empty and `Username`
   is not email-shaped, looks the user up by `(issuer, subject)`. Handles
   Keycloak tokens that carry no `email` claim.
2. **`RequireInternalEmail`** — no principal → **401**. Otherwise the email
   (falling back to `Username` if it contains `@`) is suffix-matched against
   `"@" + domain` for each domain in **`INTERNAL_EMAIL`** (empty by
   default: no domain is internal until a deployment sets it). No match → **403**, with a warning log carrying only the
   masked domain, never the address.
   One escape hatch: the literal address `preview@tokevo.local` passes when
   `ENABLE_PREVIEW_BYPASS=true`.
3. Rate limit 100.

Auth mirrors the same logic in `services/auth/internal/http/internal_email.go`.

## Related

- Endpoints and auth shapes: [api.md](./api.md)
- Passthrough forwarding and the scanner: [models.md](./models.md)
- `INTERNAL_EMAIL` and friends: [env.md](./env.md)
