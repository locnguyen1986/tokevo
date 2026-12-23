# Billing signals and alerts

What the money path measures, the alert rules, and what to do when one fires. Sections 1 to 4 are core's half (settlement, the charge outbox, margin). Sections 5 to 7 are the billing service's deposit loops. Section 8 is the recovery procedure when settlement failures block admission.

[billing.md §3](./billing.md#3-signals-and-what-each-one-means) is the index of every billing metric, and the [activation runbook §13.5](./billing-activation-runbook.md#135-alert-rules) is the minimum alert list for a deployment.

**Two registries, so every rule must name the service.** Core's series are on `tokevo-core:9091`, billing's on `tokevo-billing:9094`. Two similar names exist with different label sets; see section 3.

## 1. The charge-outbox backlog, and why `-1` is a value

| Metric (core) | Meaning |
|---|---|
| `tokevo_billing_charge_outbox_pending` | Settlement resolutions committed in core and not yet delivered to billing. Each one is a customer hold still standing. |
| `tokevo_billing_charge_outbox_oldest_seconds` | Age of the oldest undelivered resolution. `0` when the outbox is empty. |
| `tokevo_billing_charge_outbox_dead_lettered` | Resolutions parked as undeliverable. Above zero needs an audited operator redrive. |

```promql
tokevo_billing_charge_outbox_pending > 100                 for: 10m   # throughput
tokevo_billing_charge_outbox_oldest_seconds > 900          for: 5m    # one stuck row
tokevo_billing_charge_outbox_dead_lettered >= 1            for: 5m    # needs a human

# The backlog is not zero, it is unmeasured.
tokevo_billing_charge_outbox_pending < 0                   for: 5m
tokevo_billing_charge_outbox_oldest_seconds < 0            for: 5m
tokevo_billing_charge_outbox_dead_lettered < 0             for: 5m
```

Alert on all three: an alert on the count alone misses one old row and every dead letter.

### 1.1 `-1` means UNKNOWN, and it is never `0`

A negative reading means the query behind that figure did not answer. Zero would silently resolve every money-is-outstanding alert, and a skipped write would leave the last healthy value with nothing to say it is stale.

- The three outbox gauges are `-1` before the dispatcher's first pass and whenever their query fails.
- `tokevo_billing_reconcile_inconsistent` is `-1` until the first pass runs.
- `tokevo_billing_reconcile_undelivered`, `tokevo_billing_attempts_uncertain` and `tokevo_billing_breaker_work_pending` are `-1` at boot and on any pass that could not read them, a panicking pass included. Alert on `< 0 for 5m` for each of them too.

**The rule for both services is *unknown is never published as zero*; the marker differs.** Do not mix the two inside one process.

| Process | Marker | Because |
|---|---|---|
| core | the series itself goes to `-1` | Core's settlement loops publish no per-job liveness stamp, so a skipped write would look healthy. |
| billing (sections 5 to 7) | the gauge **keeps its last value** and `tokevo_billing_job_last_success_timestamp_seconds{job}` stops advancing | Every billing pass stamps liveness on a clean run, so staleness shows for all of that job's gauges at once. |

**Write every threshold rule so a negative value cannot satisfy it.** The `>` forms are safe. A `< N` or `== 0` rule on these series must also carry `>= 0`.

**When a `< 0` alert fires**, treat the backlog as *at least* the last good reading. Grep core for the event; each figure is a separate query and is logged on its own, with the driver error:

```
event=billing_charge_outbox_backlog_unreadable
figure=pending | oldest_pending_age | dead_lettered
```

It is almost always a database or connection-pool problem. Fix that and the next pass (5s) publishes a real figure.

### 1.2 The dead-letter series has exactly one writer

Only the dispatcher writes `tokevo_billing_charge_outbox_dead_lettered`. The reconciler runs on another cadence, so it reports its own view only on its pass log line, as `dead_lettered=`.

## 2. Settlement outcomes: is the platform actually charging for anything

A customer charge requires durable evidence attributable to the serving provider (AT-39). A CAPTURE with no rated figure is therefore *downgraded* to a RELEASE, with the ceiling booked as platform exposure (`loss_kind = EXPOSURE_ONLY`). That is right when evidence is missing. It is also what a bug looks like when core cannot read usage it was sent: the platform serves for free, the records agree with each other, and the reconciler calls them consistent. These metrics are the only signal for it.

| Metric (core) | Meaning |
|---|---|
| `tokevo_billing_settlements_total{resolution,outcome,evidence_kind,downgraded}` | One increment per **committed** settlement. `downgraded="true"` means the platform could not prove a charge. |
| `tokevo_billing_settled_charge_usd_total` | Sum of `customer_charge` over committed settlements, in USD, the deployment's single currency. |
| `tokevo_billing_settlements_charge_without_usage_total{outcome}` | Committed settlements with a **positive** `customer_charge` and nothing observed in any priced unit (tokens, images, web searches). Expected to stay at zero. |

All are written after the settle transaction commits. A rollback or an idempotent replay (`Stored: true`) emits nothing.

### 2.1 Cardinality

All four labels are closed enums, 168 series at most, and a test asserts the bound.

| Label | Values | Source |
|---|---|---|
| `resolution` | 3 | `billingcontract.AllSettlementResolutions()` |
| `outcome` | 7 | `billingsettle.AllOutcomes()` |
| `evidence_kind` | 4 | `AllEvidenceKinds()` (3) plus `unspecified` |
| `downgraded` | 2 | `true` / `false` |

Subject, route, provider, model and `release_reason` are on the log line, never on a label. `evidence_kind` is the kind recorded on the resolution: a CAPTURE reads `unspecified`, a downgrade reads `absent` or `partial`.

### 2.2 Not every downgrade is a defect: scope the alert by `outcome`

| Outcome | Downgrade means | Verdict |
|---|---|---|
| `provider_success` | The provider served the **whole** request and reported nothing. | **Suspicious.** Either that provider never reports usage (rare, and flat per route) or core fails to *read* it. |
| `client_disconnect` | The stream was cancelled or dropped before the provider's final usage frame. | **Lawful and routine.** |
| `provider_error_after_work` | The provider failed after doing work and reported nothing. | **Lawful.** |
| `safety_kill_after_work` | We stopped the stream; usage was not obtainable. | **Lawful.** |

`provider_rejected_before_work`, `local_policy_rejection` and `evidence_window_expired` are not chargeable, so they cannot downgrade. An alert on the unscoped ratio fires on every cancelled stream.

```promql
# THE ANOMALY. A successful completion that cannot be charged.
  sum(rate(tokevo_billing_settlements_total{outcome="provider_success",downgraded="true"}[15m]))
/ sum(rate(tokevo_billing_settlements_total{outcome="provider_success"}[15m]))
  > 0.05                                                                   for: 15m

# THE COLLAPSE, which no ratio can catch: every request settles as a release.
  rate(tokevo_billing_settled_charge_usd_total[30m]) == 0
and sum(rate(tokevo_billing_settlements_total{resolution="CAPTURE"}[30m])) == 0
and sum(rate(tokevo_billing_settlements_total[30m])) > 0                   for: 30m

# OPTIONAL, ticket not page. The lawful downgrades, as a trend.
sum by (outcome, evidence_kind) (
  rate(tokevo_billing_settlements_total{downgraded="true",outcome!="provider_success"}[1h])
)

# Money moved against a settlement that observed nothing. Any increase is a page.
increase(tokevo_billing_settlements_charge_without_usage_total[15m]) > 0
```

Both of the first two are needed.

A charge-without-usage hit logs one Warn line, `event=billing_settlement_charge_without_usage`, with `execution_id`, `billing_subject_id`, `route_producer`, `provider`, `outcome`, `resolution`, `customer_charge` and `evidence_kind`. One route on one provider is a parser that lost a field; every route at once is the settlement request assembly.

Do not alert on `release_reason = "no_provider_evidence"` in the table: a caller-supplied `ReleaseReasonHint` wins over it. The `downgraded` label is the fact.

### 2.3 The log line

Once per downgraded settlement:

```
event=billing_settlement_capture_downgraded   downgrade_expected=false   level=warn
event=billing_settlement_capture_downgraded   downgrade_expected=true    level=info
```

It carries `execution_id`, `billing_subject_id`, `route_producer`, `provider`, `outcome`, `resolution`, `evidence_kind`, `release_reason`, `loss_kind`, `authorized_amount` and `exposure_bound`. `downgrade_expected` is false only for `provider_success`. A log-based rule must key on the `event` field, not on the message text.

### 2.4 What to do when the downgrade alert fires

1. Read the log line and take the `provider` and `route_producer`.
2. **One provider, one route, sustained**: core is failing to *read* the usage that provider sends. Compare the streaming and non-streaming paths, which parse usage separately. Every request on that route is free until it is fixed.
3. **Spread across providers, starting at a deploy**: a change to a shared usage decoder or to the settlement request assembly. Check what the deploy touched under `internal/infra/inference/` and the handler tails.
4. **Low and flat on one provider**: probably real. Some providers return no usage on some request shapes. `EXPOSURE_ONLY` is the right classification (AT-29 forbids counting an evidence-free ceiling as realized loss). Note the route and move on.
5. **On `client_disconnect` only**: not an incident.

**Do not** "fix" a downgrade by making the settlement capture without evidence. The platform could not defend that charge to the customer.

## 3. Settlement loop health: a loop that is alive and doing nothing

The charge dispatcher, finalizer, reconciler and breaker-work drain run inside the process that serves gateway traffic. A panic in a pass is recovered, the pass is abandoned and the loop keeps ticking; the work is durable, so one skipped pass loses nothing. A loop that panics on **every** pass moves no money while `/healthz` stays green. This counter shows it:

| Metric (core) | Meaning |
|---|---|
| `tokevo_billing_settlement_job_panics_total{loop}` | Recovered panics. `loop` is `billing_charge_dispatcher`, `billing_settlement_finalizer`, `billing_breaker_work_drain` or `billing_settlement_reconciler`. |

> This is **not** `tokevo_billing_job_panics_total{job}`, the *billing* service's counter for its deposit loops (section 5). Do not aggregate the two, and name the service in every rule.

```promql
# Any panic at all is a bug worth a ticket.
increase(tokevo_billing_settlement_job_panics_total[1h]) > 0

# A loop stuck on one poisoned row: money work has stopped for that loop. Page.
rate(tokevo_billing_settlement_job_panics_total[10m]) > 0.05              for: 10m
```

**What to do.** Grep for the line, which carries the panic value and a full stack:

```
PAGE: a billing settlement cycle panicked     loop=<name>   panics_total=<n>
```

Expect **one** record to be the cause: it stops the whole pass and is read again every interval.

- `billing_charge_dispatcher` has an operator verb. `GET /v1/admin/billing/settlements/{execution_id}` shows why the row stopped; `POST .../repair` with `{"action": "dead_letter", "reason": "..."}` takes the envelope out of the pass.
- The finalizer, the reconciler and the breaker-work drain have **no such verb**. The code needs the fix, and the panic value and stack say which field was wrong.
- Do not clean up the row with SQL. A resolution is immutable by trigger, an attempt's fence token keeps two writers apart, and a hand edit leaves no audit row.

A crash-looping dispatcher also shows in §1 as a rising `pending` with a growing `oldest_seconds`. If you see only one of the two, the other rule is misconfigured.

### 3.1 Shutdown

`Stop()` cancels the context every pass derives from, so a pass that begins after shutdown aborts at once. If core takes minutes to exit, check that wiring first: a finalizer pass may otherwise run for five minutes.

## 4. Negative catalog margin

For each committed `CAPTURE`, core compares the usage row's known `provider_cost_usd` with the actual customer charge (after ceiling capping), in decimal arithmetic. If the provider cost is higher, it increments:

| Metric (core) | Meaning |
|---|---|
| `tokevo_billing_negative_margin_total` | Number of captures with negative catalog margin |
| `tokevo_billing_negative_margin_usd_total` | Approximate sum of the positive cost-minus-charge differences in USD (float64) |

Neither counter has per-request, model, tenant or provider labels. A zero charge with positive provider cost counts. Rollbacks, idempotent replays, shadow observations, free and BYOK traffic, releases and unknown provider costs do not. Missing cost is unknown, not evidence of profit.

The warning event `billing_settlement_negative_margin` carries `execution_id`, `route_producer`, `provider`, `model`, `pricing_version`, `customer_charge`, `provider_cost_usd` and `shortfall_usd`. None of this is financial evidence or realized ledger loss: provider cost is catalog-priced, and a committed resolution may still await delivery.

The [alert rule](../infra/docker/observability/rules/billing-margin.yml) fires on any increase in a ten-minute window, grouped by cluster and namespace, with no pending interval. When it fires, inspect the warning's execution and pricing version, compare the catalog's provider and customer prices with the authorization ceiling, then investigate the settlement records. Do not automatically reprice or debit a customer because of an alert.

The Docker monitoring profile loads the rule through `rule_files` and fires it in Prometheus, but configures no external notification. On other platforms, install the same rule in the deployment's rule manager and route it through your Alertmanager. Before activating billing, verify that both series are scraped and record a synthetic firing test. Counters are process-local: a crash between commit and scrape can lose an event, and `increase` needs a baseline sample. Durable financial reconciliation is the backstop.

Validate firing, expiry, reset and absent-series behavior from the repository root:

```bash
docker run --rm --entrypoint /bin/promtool \
  --mount type=bind,src="$PWD/ee/infra/docker/observability",dst=/work,readonly \
  --workdir /work/tests prom/prometheus:v3.13.2 \
  test rules billing-margin.test.yml
```

## 5. Job liveness (billing)

A billing gauge that is not written keeps its last value, so only the liveness stamp separates a healthy pass from a dead one. Each pass runs independently: one failing query does not stop the others.

| Metric (billing) | Type | Meaning |
|---|---|---|
| `tokevo_billing_job_last_success_timestamp_seconds{job}` | gauge | Unix time at which that job last completed a **clean** pass. |
| `tokevo_billing_job_panics_total{job}` | counter | Background cycles that panicked and were recovered. Never expected. |

| Family | `job` | Cadence (default) | Stamps when |
|---|---|---|---|
| The **loops** | `inbox-drain` | 10s | the whole cycle returned no error |
| | `deposit-scan-short` | 60s | " |
| | `deposit-scan-full` | 15m | " (all the passes below succeeded) |
| | `auto-topup` | 30s | " |
| The **passes** inside the full sweep | `deposit-sweep`, `inbox-sweep`, `dispute-sweep`, `refund-order-sweep` | 15m | that query answered and its gauges were published |
| | `dispute-discovery` | 15m | the discovery pass completed, also when no configured provider can list disputes |

### 5.1 The alerts

```promql
# STALENESS: the 15-minute jobs. `max by (job)` is not optional: the work runs under
# a ShedLock lease, so only one replica stamps per tick.
(time() - max by (job) (tokevo_billing_job_last_success_timestamp_seconds{job=~"deposit-sweep|inbox-sweep|dispute-sweep|dispute-discovery|refund-order-sweep|deposit-scan-full"})) > 3600
  for: 10m

# STALENESS: the fast loops (10s to 60s intervals).
(time() - max by (job) (tokevo_billing_job_last_success_timestamp_seconds{job=~"inbox-drain|deposit-scan-short|auto-topup"})) > 600
  for: 10m

# NEVER RAN. The series is ABSENT until the first clean pass, so absence needs its own alert.
absent(tokevo_billing_job_last_success_timestamp_seconds{job="deposit-sweep"})
  for: 30m

# A RECOVERED PANIC. Any increment is a bug in this service.
increase(tokevo_billing_job_panics_total[15m]) > 0

# THE LEDGER JOBS (15 minutes each): `credit-expiry` and `wallet-reconcile`.
(time() - max by (job) (tokevo_billing_ledger_job_last_success_timestamp_seconds)) > 3600
  for: 10m
increase(tokevo_billing_ledger_job_panics_total[15m]) > 0

# A WALLET BROKE AN ACCOUNTING RULE. `rule` is the ADR-0003 or ADR-0001 rule id.
increase(tokevo_billing_wallet_invariant_failures_total[1h]) > 0
```

The thresholds are many multiples of each interval, because a lost lease, a slow provider or a rolling restart skips ticks legitimately. **Do not** alert on `absent()` for `auto-topup` unless the deployment has the saved-card ports: without them the loop never starts.

`credit-expiry` and `wallet-reconcile` run whether or not a payment provider is configured, each under its own lease. `credit-expiry` is described in [billing.md §2.6](billing.md#26-billing-service--money-and-the-replay-horizon). `wallet-reconcile` is read-only: it checks 200 wallets per pass against the ledger rules, each in one repeatable-read transaction, then starts again after the last. A restart begins a new rotation. The log line names a failing wallet: stop money operations on it and compare its `ledger_effects` with the rule before changing anything.

### 5.2 What to do

| Symptom | Read as | Action |
|---|---|---|
| One pass stale, siblings fresh | one broken query | Read the billing log: `billing background job failed` with `job=`, and one line per failed pass (`the deposit reconcile sweep failed; the remaining passes still ran`, `could not refresh the open-dispute gauges`, …). The other passes' gauges are current. |
| Every job stale at once | the database, or the lease table | Check billing's `/readyz` and the `shedlock` table. Payments are not reconciled and webhooks are not applied, but nothing is lost: the inbox and the sweep both catch up. |
| Stale with nothing in the log | the work happens elsewhere, or nowhere | Confirm that exactly one replica wins the lease. `tokevo_billing_reconcile_sweeps_total{outcome="skipped_lock"}` rising on **every** replica with no other outcome is a lease nobody released. |
| `tokevo_billing_job_panics_total` rising | a poisoned row | The line `PAGE: a billing background cycle panicked` carries the stack. The panic repeats on every tick until the row is dealt with. |

### 5.3 Lock contention

`tokevo_billing_reconcile_sweeps_total{kind,outcome}` counts one per sweep-cycle outcome.

- `kind` is `short`, `full` and `disputes` for the sweeps, plus `drain` and `auto-topup`, which record only `skipped_lock`.
- `outcome` for the two deposit scans is `ok`, `partial` (some deposits failed), `gauge_error` (the gauges keep their previous values), `partial_gauge_error` or `error`. The dispute sweep records `closed`, `repaired`, `unchanged` or `failed` per dispute.
- `skipped_lock` means another replica held the lease. Every loop can record it.

```promql
# Contention is NORMAL on N replicas. A scan that only ever skips is not. Only the
# two scans record a success outcome here, so limit the rule to them.
sum by (kind) (increase(tokevo_billing_reconcile_sweeps_total{kind=~"short|full",outcome="skipped_lock"}[1h]))
  > 0
  unless sum by (kind) (increase(tokevo_billing_reconcile_sweeps_total{kind=~"short|full",outcome!="skipped_lock"}[1h])) > 0
```

Page on the staleness rule of 5.1 and use this one as the explanation: it means a stale lease row, not a broken query.

## 6. Nonterminal deposits

| Metric (billing) | Type | Meaning |
|---|---|---|
| `tokevo_billing_deposits_nonterminal` | gauge | Deposits still waiting for the provider's last word. Excludes parked and manually closed rows. |
| `tokevo_billing_deposits_oldest_nonterminal_age_seconds` | gauge | Age of the oldest such deposit since `created_at`: how long a customer has been waiting. |

Both come from one aggregate query without a `LIMIT` (`DepositGauges`). When it fails, the gauges keep their last values and the job's stamp stops advancing (section 5).

```promql
# The age is what pages: ten young deposits are healthy, one three-day-old deposit is not.
tokevo_billing_deposits_oldest_nonterminal_age_seconds > 21600     # TOKEVO_BILLING_STUCK_ALERT_HOURS
  and tokevo_billing_deposits_nonterminal > 0
  for: 15m
```

**What to do:** `GET /internal/v1/ops/deposits?min_age_seconds=21600`, which lists **oldest first**. A nonterminal deposit is a payment whose outcome we do not know yet; the sweep keeps asking.

## 7. Parked deposits

| Metric (billing) | Type | Meaning |
|---|---|---|
| `tokevo_billing_deposits_parked` | gauge | Deposits handed to an operator that nobody has closed. No sweep visits them again, by design. |
| `tokevo_billing_deposits_oldest_parked_age_seconds` | gauge | Seconds since the oldest still-parked deposit was **parked**. |

```promql
tokevo_billing_deposits_parked > 0
  for: 15m
# Nobody has worked the queue in a day.
tokevo_billing_deposits_oldest_parked_age_seconds > 86400
  for: 15m
```

Sections 6 and 7 partition the unfinished deposits, so alert on **both**. A manual close takes a row off the parked gauge. `tokevo_billing_checkout_redrives_parked_total` and the park's own log line mark the arrival; these gauges are the standing depth, and nothing is logged per pass.

**What to do:**

1. `GET /internal/v1/ops/deposits` includes parked rows and puts `parked_at` and `park_reason` first.
2. Every automatic park happens to a deposit with **no recorded session**. Find the session at Stripe by customer, amount and time; a crashed create may have left one whose response we lost.
3. Send it to `POST /internal/v1/ops/deposits/{depositId}/reconcile` as `checkout_session_id`. It is read again through our own credential and must carry that deposit's product binding before anything is written. Any failure leaves the deposit parked, unbound and uncredited.

A **manual close is not payment recovery**: it credits nothing.

The customer's deposit view shows `needs_attention` (always present) and `needs_attention_since` (the park time), because the payment status alone would stay `pending`. The park reason stays on the ops view.

## 8. Recovering admission after settlement failures

`503 billing_unavailable` can mean that the organization's unsettled authorization count reached `TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT` (default 64), even when billing is healthy and credit is available. Core logs `billing_admission_refused` with the request ID and the internal reason; the public response stays generic and must not expose internal billing details.

### 8.1 What makes recovery possible

The live settlement tail commits its typed observation to `billing_settlement_evidence` **before** it attempts the accounting transaction. The record holds the rated amount, outcome and usage dimensions, not prompts, provider credentials or a reusable settlement fence.

- Repeated writes return the first final observation. An ambient transaction is refused, so a later rollback cannot erase the evidence.
- While a credit-charged answer streams, core also saves what the provider has reported so far, marked provisional, at most every ten seconds. A later report replaces it. The finalizer charges from it only when core died before the final report, the request can no longer be running and the provider cannot be asked; the platform absorbs the rest. A provider that reports nothing before the last chunk (OpenAI's schedule) leaves nothing to save, and that request is released when its evidence window ends.
- If evidence storage is unavailable, the handler logs it and still makes one bounded attempt at the ordinary settlement. Invalid observations do not take this fallback. Evidence storage gets half the remaining persistence budget.
- The finalizer replays saved observations under its newly claimed fence, before partial child evidence and before window expiry. The ordinary atomic settlement still owns the resolution, usage, limit finalize and billing outbox, so replay never calls the model again and never creates a second charge.
- Evidence is kept with its parent attempt. There is no pruning job, so budget for one evidence row per attempt.

### 8.2 Procedure

1. Watch `billing_admission_refused`, settlement failures, the uncertain backlog and resolution-outbox delivery. Confirm that the count falls below the admission cap and that billing releases the reservations after delivery.
2. Allow the normal stale-request and finalizer cycle to replay saved observations. Confirm one resolution and one usage row per execution, with the same customer charge.
3. Where neither saved nor obtainable provider evidence exists, the evidence window (`TOKEVO_BILLING_EVIDENCE_WINDOW`, default 24 hours from dispatch) must expire before the finalizer issues its audited discretionary release. Check `evidence_window_until` for each pending attempt, then confirm `billing_settlement_discretionary_release` and successful outbox delivery. Those releases charge the customer zero and record platform exposure.
4. Do not fabricate usage, delete reservations, change attempt states directly, shorten existing evidence deadlines, or disable billing to clear the backlog. Raising the count cap only adds temporary headroom and can accumulate more exposure; it is not the repair.

`token_usage.estimated_cost_usd` and its partitions must be `numeric(24,12)`: at a smaller scale the usage row rounds the charge and AT-30 correctly rejects the settlement transaction. Reconciliation compares exact decimal values and stored microseconds, so a difference it reports is real.
