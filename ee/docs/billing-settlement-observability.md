# Billing signals and alerts

What the money path measures, the alert rules, and what to do when one fires. Sections 1 to 4 are core's half (settlement, the charge outbox, margin); sections 5 to 7 are the billing service's deposit loops; section 8 is the recovery procedure when settlement failures block admission.

[billing.md §3](./billing.md#3-signals-and-what-each-one-means) is the index of every billing metric, and the [activation runbook §13.5](./billing-activation-runbook.md#135-alert-rules) is the minimum alert list for a deployment.

**Two registries, so every rule must name the service.** Core's series are on
`tokevo-core:9091`, billing's on `tokevo-billing:9094`. Two similar names exist on
the two sides with different label sets: see the warning under section 3.

## 1. The charge-outbox backlog, and why `-1` is a value

| Metric | Service | Meaning |
|---|---|---|
| `tokevo_billing_charge_outbox_pending` | core | Settlement resolutions committed in core and not yet delivered to billing. Each one is a customer hold still standing. |
| `tokevo_billing_charge_outbox_oldest_seconds` | core | Age of the oldest undelivered resolution. `0` when the outbox is empty. |
| `tokevo_billing_charge_outbox_dead_lettered` | core | Resolutions parked as undeliverable. Above zero needs an audited operator redrive. |

```promql
tokevo_billing_charge_outbox_pending > 100                 for: 10m   # throughput
tokevo_billing_charge_outbox_oldest_seconds > 900          for: 5m     # one stuck row
tokevo_billing_charge_outbox_dead_lettered >= 1            for: 5m    # needs a human
```

Three series and not one, because they fail differently: ten thousand young rows
is a throughput problem, **one** three-hour-old row is a stuck resolution, and a
dead-letter depth above zero is money nobody is trying to deliver at all. An
alert on the count alone fires on the first and misses the other two.

### 1.1 `-1` means UNKNOWN, and it is never `0`

**A negative reading on any of the three is not a count. It means the query
behind that figure did not answer.**

It is published deliberately. A gauge left at zero when its query fails *silently
resolves every money-is-outstanding alert on the outbox*: a deployment holding a
thousand undelivered resolutions would report nothing pending, nothing old and
nothing dead-lettered, at exactly the moment nobody can read the queue.

All three figures are counts or ages, so they are non-negative by construction
and a negative value cannot be confused with a real one. The same convention
already governs `tokevo_billing_reconcile_inconsistent` (`-1` until the first
pass runs).

**Every "how much is outstanding" gauge follows it, not just the outbox
three.** `tokevo_billing_reconcile_undelivered`,
`tokevo_billing_attempts_uncertain` and `tokevo_billing_breaker_work_pending`
are `-1` at boot and `-1` on any pass that could not read them — a finalizer
sweep that fails to list its attempts, a breaker-work drain or depth read that
fails, and a pass that PANICS before it publishes. Each loop publishes the sentinel from a deferred check rather
than from the error branch alone, so there is no exit from a pass that leaves a
gauge holding the previous pass's figure. Alert on `< 0 for 5m` for each of
them exactly as for the outbox figures below.

**The rule for both services is *unknown is never published as zero*; the marker differs.**

| Process | Marker | Because |
|---|---|---|
| core | the series itself goes to `-1` | Core's settlement loops publish **no per-job liveness stamp**, so a skipped write would look like a healthy reading. Every threshold rule must exclude negative values as a consequence. |
| billing (sections 5 to 7) | the gauge **keeps its last value** and `tokevo_billing_job_last_success_timestamp_seconds{job}` stops advancing | Every billing pass stamps liveness on a clean run, so staleness is observable for **all** of that job's gauges at once, including ages, where a sentinel would put a negative age into rules written as `> N and count > 0`. |

**Do not mix the two inside one process**: a rule author must be able to tell from
the service which marker a series uses. A new core gauge whose query can fail uses
`-1`; a new billing gauge skips the write and relies on its job's stamp. Converge on
the retained-value form only if core gains a per-loop liveness stamp.

**Skipping the write in core would not do.** The gauge would hold its last
*healthy* value with nothing anywhere saying it was stale, so "the outbox is
genuinely empty" and "nobody has been able to read it for an hour" would again
look identical on the dashboard. A sentinel is scrapable; a missing write is not.

The three are also `-1` **before the dispatcher's first pass**, so a scrape during
process start does not report an empty outbox either.

```promql
# Unknown-figure alerts. The backlog is not zero — it is unmeasured.
tokevo_billing_charge_outbox_pending < 0                   for: 5m
tokevo_billing_charge_outbox_oldest_seconds < 0            for: 5m
tokevo_billing_charge_outbox_dead_lettered < 0             for: 5m
```

**Write every threshold rule so a negative value cannot satisfy it.** The `>`
forms above are safe. A `< N` or `== 0` rule on any of these series must carry
`>= 0` as well, or it fires on the sentinel and gets muted — which would
reintroduce the original defect through the alert file instead of the code.

**What to do when a `< 0` alert fires.** The depth is unknown, not zero: treat
the backlog as *at least* whatever the last good reading was. Grep core for the
event name, which names the figure and carries the driver error:

```
event=billing_charge_outbox_backlog_unreadable
figure=pending | oldest_pending_age | dead_lettered
```

Each figure is a separate query and **each is logged independently** — two
healthy readings alongside one failure is an ordinary result, and the log says
which one failed. It is almost always a database or connection-pool problem rather than a billing one;
fix that and the next pass (5s) republishes a real figure.

### 1.2 The dead-letter series has exactly one writer

`tokevo_billing_charge_outbox_dead_lettered` is written by the **dispatcher
only**. The reconciler runs on a different cadence behind a flag, so a second
writer would let a stale count overwrite the dispatcher's reading of a real
backlog. The reconciler reports its own view of the depth on its pass log line as
`dead_lettered=`.

## 2. Settlement outcomes — is the platform actually charging for anything

This pair catches the failure mode nothing else here can see: a settlement that
is **correct, self-consistent, and wrong about the world**.

Under AT-39 a customer charge requires durable evidence attributable to the
serving provider, so a policy row that says CAPTURE with no rated figure is
*downgraded* to a RELEASE with the ceiling booked as platform exposure. That is
the right answer to missing evidence. It is also what a bug looks like when core
cannot read usage it was in fact sent — and the resolution row, the envelope and
the reconciler all agree with each other, because the record is internally
perfect. The reconciler calls it consistent, and it is.

The effect is that the platform serves for free with `loss_kind = EXPOSURE_ONLY`
on every row, and nothing else in the system disagrees.

| Metric | Service | Meaning |
|---|---|---|
| `tokevo_billing_settlements_total{resolution,outcome,evidence_kind,downgraded}` | core | One increment per **committed** settlement. `downgraded="true"` is the platform stating it could not prove a charge. |
| `tokevo_billing_settled_charge_usd_total` | core | Sum of `customer_charge` over committed settlements, in USD. |
| `tokevo_billing_settlements_charge_without_usage_total{outcome}` | core | Committed settlements with a **positive** `customer_charge` and **nothing observed** in any priced unit — zero tokens, zero images, zero web searches. Expected to stay at zero. |

Both are written **after the settle transaction commits**, never inside it. A
counter lives in process memory and a transaction does not, so an increment
written inside would survive a rollback and leave a series claiming money moved
that no row supports — and reconciling the metric against the table would then
find a discrepancy that is purely an artefact of the metric. That spends the
credibility of the one number an operator has. The idempotent replay path
(`Stored: true`) emits nothing either: it settled nothing.

`tokevo_billing_settled_charge_usd_total` is denominated in the deployment's single configured
currency, which is USD. A multi-currency deployment needs a labelled sibling
rather than a re-reading of this series.

### 2.1 Cardinality

All four labels are closed build-time enums:

| Label | Values | Source |
|---|---|---|
| `resolution` | 3 | `billingcontract.AllSettlementResolutions()` |
| `outcome` | 7 | `billingsettle.AllOutcomes()` |
| `evidence_kind` | 4 | `AllEvidenceKinds()` (3) plus `unspecified` |
| `downgraded` | 2 | `true` / `false` |

168 series at most, and a test asserts the bound as arithmetic over the
enumerations themselves so that adding an outcome moves it rather than leaving a
stale number in a comment. Nothing per-request is on a label — subject, route,
provider, model and `release_reason` are on the log line instead.

`evidence_kind` is the kind **recorded on the resolution**, so a CAPTURE reads
`unspecified` (AT-19c: a capture makes no evidence statement) and a downgrade
reads `absent` or `partial`.

### 2.2 Not every downgrade is a defect — scope the alert by `outcome`

**This is the part to get right.** Four of the seven outcomes carry
`Chargeable: true`, so four can downgrade, and they do not mean the same thing:

| Outcome | Downgrade means | Verdict |
|---|---|---|
| `provider_success` | The provider served the **whole** request and reported nothing. | **Suspicious.** Either that provider never reports usage (rare, and flat per route) or core is failing to *read* usage it was sent. |
| `client_disconnect` | The stream was cancelled or dropped and the provider's final usage frame never arrived. AT-21 settles independently of client delivery. | **Lawful, and routine.** Core settles on disconnect, so this is ordinary production traffic. |
| `provider_error_after_work` | The provider failed after doing work and reported nothing. | **Lawful.** Usage is often unavailable for the same reason the request failed. |
| `safety_kill_after_work` | We stopped the stream; usage was not obtainable. | **Lawful.** |

The other three outcomes (`provider_rejected_before_work`,
`local_policy_rejection`, `evidence_window_expired`) are not chargeable, so they
cannot downgrade at all.

**An alert on the unscoped downgrade ratio fires on every cancelled stream.**
Scope it:

```promql
# THE ANOMALY. A successful completion that cannot be charged.
  sum(rate(tokevo_billing_settlements_total{outcome="provider_success",downgraded="true"}[15m]))
/ sum(rate(tokevo_billing_settlements_total{outcome="provider_success"}[15m]))
  > 0.05                                                                   for: 15m

# THE COLLAPSE, which no ratio can catch. A bug that makes every request settle
# as a well-formed release leaves every ratio flat and the revenue at zero.
  rate(tokevo_billing_settled_charge_usd_total[30m]) == 0
and sum(rate(tokevo_billing_settlements_total{resolution="CAPTURE"}[30m])) == 0
and sum(rate(tokevo_billing_settlements_total[30m])) > 0                   for: 30m

# OPTIONAL, ticket not page. The lawful downgrades, as a trend. A step change on
# one provider is worth knowing about even when each instance is legitimate.
sum by (outcome, evidence_kind) (
  rate(tokevo_billing_settlements_total{downgraded="true",outcome!="provider_success"}[1h])
)

# THE OPPOSITE OF A DOWNGRADE: money moved against a settlement that observed
# nothing. Any increase is a page. Image generation does not reach this series —
# it carries its image count — so a hit is token figures lost between the
# producer and the settlement, or a rating that priced something the settlement
# did not record.
increase(tokevo_billing_settlements_charge_without_usage_total[15m]) > 0
```

The charge-without-usage line is emitted once per hit at Warn under
`event=billing_settlement_charge_without_usage`, carrying `execution_id`,
`billing_subject_id`, `route_producer`, `provider`, `outcome`, `resolution`,
`customer_charge` and `evidence_kind`. Read `route_producer` and `provider`
first: one route on one provider is a parser that lost a field; every route at
once is the settlement request assembly.

Both of the first two are needed. The ratio catches "captures are turning into
releases"; the collapse catches "nothing is being captured at all", including the
case where the downgrade path is not the one that broke.

**Do not** alert on `release_reason = "no_provider_evidence"` in the table
instead. It is not a reliable discriminator: a caller-supplied
`ReleaseReasonHint` wins over it, so a downgrade can carry any reason. The
`downgraded` label is the fact.

### 2.3 The log line

Emitted **once per committed settlement**, under one stable event name at both
levels, so a grep by event finds every downgrade and only the level varies:

```
event=billing_settlement_capture_downgraded   downgrade_expected=false   level=warn
event=billing_settlement_capture_downgraded   downgrade_expected=true    level=info
```

It carries `execution_id`, `billing_subject_id`, `route_producer`, `provider`,
`outcome`, `resolution`, `evidence_kind`, `release_reason`, `loss_kind`,
`authorized_amount` and `exposure_bound`.

`downgrade_expected` mirrors the table in §2.2, and the level follows it. Warn is
reserved for `provider_success` because warning on every cancelled stream is how
the downgrades that matter get buried — this codebase's own rule, stated for the
deposit grace window: *an alert that fires on the normal case is an alert that
gets muted.* Warn and not Error, because a downgrade is the **correct**
resolution of missing evidence and a provider that legitimately reports nothing
would page forever. The rate is the alert; the line is how you find the route.

**A log-based rule must key on the `event` field, not on the message text.**

### 2.4 What to do when the downgrade alert fires

1. Read the log line and take the `provider` and `route_producer`.
2. **One provider, one route, sustained** — core is failing to *read* the usage
   that provider sends, not the provider failing to send it. Compare the
   streaming and non-streaming paths for that provider: they parse usage
   separately, so one can break while the other stays correct. Every request on that route is
   being served for free until it is fixed.
3. **Spread across providers, starting at a deploy** — a change to a shared usage
   decoder or to the settlement request assembly. Check what that deploy touched
   under `internal/infra/inference/` and the handler tails.
4. **Low and flat on one provider** — probably real. Some providers return no
   usage on some request shapes. The exposure is recorded, not charged, and
   `loss_kind = EXPOSURE_ONLY` is the honest classification (AT-29 forbids
   aggregating an evidence-free ceiling as realized loss). Note the route and
   move on.
5. **On `client_disconnect` only** — not an incident. See §2.2.

**Do not** "fix" a downgrade by making the settlement capture without evidence.
AT-39's default rule is the whole point: a charge the platform cannot evidence is
a charge it cannot defend to the customer.

## 3. Settlement loop health — a loop that is alive and doing nothing

The three settlement loops (charge dispatcher, finalizer, reconciler) plus the
breaker-work drain run **inside the process that serves gateway traffic**. An
unrecovered panic in one of their goroutines takes core down with every in-flight
request — because one settlement row was malformed. So each pass is wrapped: the
panic is recovered, the pass is abandoned, the loop keeps ticking. The work is
durable (the claim expires, the next tick retries), so nothing is lost by
skipping one pass.

What that recovery creates is a second failure mode: a loop that panics on
**every** pass is a total outage of settlement delivery wearing the costume of a
healthy process. `/healthz` is green, the goroutine is alive, and no money moves.
The counter is what makes that a number instead of an exercise in log archaeology.

| Metric | Service | Meaning |
|---|---|---|
| `tokevo_billing_settlement_job_panics_total{loop}` | core | Recovered settlement-loop panics. `loop` is one of `billing_charge_dispatcher`, `billing_settlement_finalizer`, `billing_breaker_work_drain`, `billing_settlement_reconciler`. |

> **Name collision, on purpose distinct.** This is **not**
> `tokevo_billing_job_panics_total{job}`, which is the *billing* service's
> counter for its deposit loops (section 5). Different process,
> different registry, different label. Do not aggregate the two, and name the
> service in every rule.

```promql
# Any panic at all is a bug worth a ticket.
increase(tokevo_billing_settlement_job_panics_total[1h]) > 0

# A loop stuck on one poisoned row: panicking about once per interval, so money
# work has stopped for that loop. Page.
rate(tokevo_billing_settlement_job_panics_total[10m]) > 0.05              for: 10m
```

The breaker-work drain is counted as its own loop even though it shares the
finalizer's goroutine, for the same reason it already has its own deadline: the
settlements behind it are somebody else's held credit and must not queue behind
somebody's unreachable breaker store. A single guard on the sweep would recover
the panic and still skip every abandoned authorization that pass was going to
release.

**What to do.** Grep for the line:

```
PAGE: a billing settlement cycle panicked     loop=<name>   panics_total=<n>
```

It carries the panic value and a full stack that reaches the row-level call that
failed. Expect the cause to be **one** record: these loops are batch sweeps, so a
single malformed row stops the whole pass and the same row is re-read every
interval — which is why the rate is roughly one per interval rather than a burst.

The remedy depends on the loop. `billing_charge_dispatcher` is the only one with
an operator verb: `GET /v1/admin/billing/settlements/{execution_id}` to see why
the row stopped, then `POST .../repair` with
`{"action": "dead_letter", "reason": "..."}` to take the poisoned envelope out of
the pass. The finalizer, the reconciler and the breaker-work drain have **no such
verb** — a row that panics one of those needs the code fixed, and the panic value
plus the stack is what says which field was not what the code assumed. Do not
reach for SQL to clean up the row: a settlement resolution is immutable by trigger, an attempt's fence token is what keeps two writers
apart, and a hand-edit leaves no audit row.

Cross-check with §1: a crash-looping dispatcher shows here as a panic rate **and**
in §1 as a rising `outbox_pending` with a growing `oldest_seconds`. Seeing only
one of the two means the other rule is misconfigured.

### 3.1 Shutdown

`Stop()` cancels the context every pass derives from, so a pass that begins after
shutdown starts aborts at once instead of running out its timeout — up to five
minutes on the finalizer. If core starts taking minutes to exit, that wiring is the first
thing to check.

## 4. Negative catalog margin

For each committed `CAPTURE`, core compares the usage row's known
`provider_cost_usd` with the settlement's actual customer charge, using decimal
arithmetic. If the provider cost is higher, it increments:

| Metric | Meaning |
|---|---|
| `tokevo_billing_negative_margin_total` | Number of captures with negative catalog margin |
| `tokevo_billing_negative_margin_usd_total` | Approximate sum of their positive cost-minus-charge differences in USD |

Both counters have no per-request, model, tenant or provider labels. Comparisons
use the committed charge after ceiling capping, including a zero charge with
positive provider cost. A rollback or an idempotent settlement replay emits
nothing. Shadow observations, free/BYOK traffic, releases and unknown provider
costs are excluded. Missing cost is unknown, not evidence of profitable traffic.

The warning event `billing_settlement_negative_margin` carries `execution_id`,
`route_producer`, `provider`, `model`, `pricing_version`, `customer_charge`,
`provider_cost_usd` and `shortfall_usd`. Money in the log stays decimal text.
Prometheus converts the shortfall to float64 only for operational telemetry.
Neither counter is financial evidence or realized ledger loss: provider cost is
catalog-priced, and a committed resolution may still await delivery to billing.

The [alert rule](../infra/docker/observability/rules/billing-margin.yml)
fires when the counter increases in a ten-minute window, grouped by cluster and
namespace. It has no additional pending interval, so a single observed event is
actionable. Inspect the warning's execution and pricing version, compare the
catalog's provider/customer prices and the authorization ceiling, then investigate
the settlement records. Do not automatically reprice or debit a customer based on
an alert. Normal release/loss and missing-evidence alerts remain separate.

The Docker monitoring profile loads this rule through `rule_files`. Operators on
other platforms must install the same rule into the deployment's rule manager and
route it through their Alertmanager; this repository's Compose setup provides
the firing alert in Prometheus but does not configure external notifications.
Before activating billing, verify both counter series are scraped and record a
synthetic firing test. Counters are process-local: a crash between commit and
observation/scrape can lose an event, and Prometheus `increase` needs a baseline
sample. Durable financial reconciliation remains the backstop.

Validate firing, expiry, reset and absent-series behavior from the repository root:

```bash
docker run --rm --entrypoint /bin/promtool \
  --mount type=bind,src="$PWD/ee/infra/docker/observability",dst=/work,readonly \
  --workdir /work/tests prom/prometheus:v3.13.2 \
  test rules billing-margin.test.yml
```

## 5. Job liveness (billing)

A billing gauge that is not written **keeps its last value**, so a pass that stopped, a pass that died and a healthy pass look identical on a dashboard. The liveness stamp is what separates them. Each pass runs independently: one failing query does not stop the others.

| Metric | Type | Meaning |
|---|---|---|
| `tokevo_billing_job_last_success_timestamp_seconds{job}` | gauge | Unix time at which that job last completed a **clean** pass. |
| `tokevo_billing_job_panics_total{job}` | counter | Background cycles that panicked and were recovered. Never expected. |

`job` takes two families:

| Family | Labels | Cadence (default) | Stamps when |
|---|---|---|---|
| The **loops** | `inbox-drain` | 10s | the whole cycle returned no error |
| | `deposit-scan-short` | 60s | " |
| | `deposit-scan-full` | 15m | " (all the passes below succeeded) |
| | `auto-topup` | 30s | " |
| The **passes** inside the full sweep | `deposit-sweep` | 15m | that query answered and its gauges published |
| | `inbox-sweep` | 15m | " |
| | `dispute-sweep` | 15m | " |
| | `dispute-discovery` | 15m | the discovery pass completed; it is stamped also when no configured provider supports listing disputes |
| | `refund-order-sweep` | 15m | " |

Both families exist because "the cycle ran" and
"the dispute gauges are fresh" are different facts — and the second one is what an
operator needs when a gauge is holding a value.

### 5.1 The alerts

```promql
# STALENESS — the 15-minute jobs.
# `max by (job)` is not optional: the work runs under a ShedLock lease, so on N
# replicas exactly one instance stamps per tick and the others are correctly
# idle. A per-instance rule pages for every replica that lost the race.
(time() - max by (job) (tokevo_billing_job_last_success_timestamp_seconds{job=~"deposit-sweep|inbox-sweep|dispute-sweep|dispute-discovery|refund-order-sweep|deposit-scan-full"})) > 3600
  for: 10m

# STALENESS — the fast loops (10s to 60s intervals).
(time() - max by (job) (tokevo_billing_job_last_success_timestamp_seconds{job=~"inbox-drain|deposit-scan-short|auto-topup"})) > 600
  for: 10m

# NEVER RAN. The series is ABSENT until the first clean pass, so the rules above
# cannot fire on it — absence has to be its own alert.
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

`credit-expiry` and `wallet-reconcile` run whether or not a payment provider is
configured, each under its own lease. `wallet-reconcile` is read-only: it checks 200
wallets per pass against the ledger rules, each wallet in one repeatable-read
transaction, and starts again from the first after the last. It keeps its place in
memory, so a restart begins a new rotation. The log line names the wallet; stop money
operations on that wallet and compare its `ledger_effects` with the rule before
changing anything. What `credit-expiry` does is in
[billing.md §2.6](billing.md#26-billing-service--money-and-the-replay-horizon).

The thresholds are deliberately many multiples of each job's interval: a lease
lost to a peer, a slow provider and a rolling restart all skip ticks legitimately.

**Do not** alert on `absent()` for `auto-topup` unless the deployment has the
saved-card ports. The loop is not started at
all when the store does not implement them, and the series is legitimately
missing.

### 5.2 What to do

| Symptom | Read as | Action |
|---|---|---|
| One pass stale, siblings fresh | one broken query | The billing pod's log carries the reason: the loop logs `billing background job failed` with `job=`, and the full sweep logs a line per failed pass (`the deposit reconcile sweep failed; the remaining passes still ran`, `could not refresh the open-dispute gauges`, …). The other passes' gauges are current, so read them for blast radius. |
| Every job stale at once | the database, or the lease table | Check billing's `/readyz` and the `shedlock` table. Nothing in the deposit machinery is running: payments are not being reconciled and webhooks are not being applied, though nothing is being lost — the inbox and the sweep are both catch-up designs. |
| Stale with nothing in the log | the work is happening elsewhere, or nowhere | Confirm exactly one replica is winning the lease. `tokevo_billing_reconcile_sweeps_total{outcome="skipped_lock"}` rising on **every** replica with no other outcome anywhere is a lease nobody released. |
| `tokevo_billing_job_panics_total` rising | a poisoned row | The recovery log line is `PAGE: a billing background cycle panicked` and it carries the stack. The cycle was abandoned and the loop continues, so the row is still there and will be tried again on the next tick — the panic will repeat until the row is dealt with. |

### 5.3 Lock contention

| Metric | Type | Meaning |
|---|---|---|
| `tokevo_billing_reconcile_sweeps_total{kind,outcome}` | counter | One increment per sweep-cycle outcome. |

- `kind` is `short`, `full` and `disputes` for the sweeps, plus `drain` and `auto-topup`, which record only `skipped_lock`.
- `outcome` for the two deposit scans is `ok`, `partial` (some deposits failed), `gauge_error` (the gauge aggregate could not be read, so the gauges keep their previous values), `partial_gauge_error` (both) or `error`. The dispute sweep records `closed`, `repaired`, `unchanged` or `failed` per dispute.
- `outcome=skipped_lock` means another replica held the lease. The loop wrapper records it for every loop.

```promql
# Lock contention is NORMAL on N replicas. What is not normal is a scan that only
# ever skips: nobody is doing the work. Only the two scans record a success
# outcome here, so the rule must be limited to them.
sum by (kind) (increase(tokevo_billing_reconcile_sweeps_total{kind=~"short|full",outcome="skipped_lock"}[1h]))
  > 0
  unless sum by (kind) (increase(tokevo_billing_reconcile_sweeps_total{kind=~"short|full",outcome!="skipped_lock"}[1h])) > 0
```

Prefer the staleness rule of 5.1 as the page and treat this one as the explanation:
`skipped_lock` everywhere with no other outcome anywhere means a stale lease row, not a
broken query.

## 6. Nonterminal deposits

| Metric | Type | Meaning |
|---|---|---|
| `tokevo_billing_deposits_nonterminal` | gauge | Deposits the provider has not had its last word on. **No `LIMIT`.** Excludes parked and manually closed rows. |
| `tokevo_billing_deposits_oldest_nonterminal_age_seconds` | gauge | Age of the oldest such deposit, measured from `created_at` — how long a customer has been waiting. |

Both come from one aggregate query (`DepositGauges`), never from the sweep's page: the page is
ordered by backoff deadline, so the oldest deposits sort last and a `LIMIT` would drop them.

```promql
# The age is what pages. The count alone cannot: ten young deposits are healthy
# and one three-day-old deposit is not.
tokevo_billing_deposits_oldest_nonterminal_age_seconds > 21600     # TOKEVO_BILLING_STUCK_ALERT_HOURS
  and tokevo_billing_deposits_nonterminal > 0
  for: 15m
```

**A failed aggregate publishes nothing.** The gauges keep their last values, the
pass returns an error, and its `last_success_timestamp_seconds` therefore does not
advance. Publishing zeroes instead would silently resolve every
money-is-outstanding alert, which is indistinguishable from the problem being
fixed. The staleness signal in section 5 is what makes the retained value safe: it is the
"something saying this figure is old" that a skipped write otherwise lacks.

**What to do:** `GET /internal/v1/ops/deposits?min_age_seconds=21600` — the ops
listing is ordered **oldest-first**, which is the opposite of the sweep's backoff
order and is the ordering the symptom lives in. A nonterminal deposit is a payment
whose outcome we do not know yet; the sweep will keep asking, so age is the
signal, not depth.

## 7. Parked deposits

| Metric | Type | Meaning |
|---|---|---|
| `tokevo_billing_deposits_parked` | gauge | Deposits the machine handed to an operator and nobody has closed. No sweep will visit them again, by design. |
| `tokevo_billing_deposits_oldest_parked_age_seconds` | gauge | Seconds since the oldest still-parked deposit was **parked** — how long a payment has been waiting for a person. |

```promql
# Something is in the queue, and has been long enough not to be a blip.
tokevo_billing_deposits_parked > 0
  for: 15m
# Nobody has worked the queue in a day.
tokevo_billing_deposits_oldest_parked_age_seconds > 86400
  for: 15m
```

Parking takes a deposit out of every automatic sweep, because only a person can
change its condition. The two pairs (section 6 and this one) **partition** the unfinished deposits, so
**both** have to be alerted on to cover the set: `nonterminal` is what the machine
is still working on, `parked` is what it has stopped working on. A manual close
takes a row off the parked gauge, which is what keeps it a queue rather than a
running total of everything that ever needed attention.

The **arrival** is still `tokevo_billing_checkout_redrives_parked_total` plus the
park's own log line; these gauges are the **standing depth**. Nothing logs per pass
about a parked deposit, deliberately.

**What to do:** `GET /internal/v1/ops/deposits` — the ops listing includes parked
rows (parking must not mean hiding) and puts `parked_at` and `park_reason` first.
Every automatic park happens to a deposit with **no recorded session**, so the
recovery is to find the session at Stripe (by customer, amount and time — a
crashed create may have left one whose response we lost) and offer it to
`POST /internal/v1/ops/deposits/{depositId}/reconcile` as `checkout_session_id`.
It is re-read through our own credential and must carry that deposit's product
binding before anything is written; any failure leaves the deposit parked, unbound
and uncredited. A **manual close is not payment recovery** — it credits nothing
and turns a recoverable payment into an abandoned one with paperwork.

The customer sees it too: the caller-facing deposit view publishes `needs_attention` (always present) and `needs_attention_since` (the park time), because a park is not a payment status and the row would otherwise show `pending` forever. The park **reason** stays on the ops view: it is machine text about our own idempotency window and provider bookkeeping.

## 8. Recovering admission after settlement failures

`503 billing_unavailable` can mean that the organization's unsettled authorization count reached `TOKEVO_BILLING_MAX_IN_FLIGHT_PER_SUBJECT` (default 64), even when billing is healthy and the organization has available credit. Core logs `billing_admission_refused` with the request ID and the internal reason; the public response stays generic and must not expose internal billing details.

### 8.1 What makes recovery possible

The live settlement tail commits its typed observation to `billing_settlement_evidence` **before** it attempts the accounting transaction. The record holds the rated amount, outcome and usage dimensions, not prompts, provider credentials or a reusable settlement fence.

- Repeated writes return the first final observation. An ambient transaction is refused, so a later rollback cannot erase the evidence.
- While a credit-charged answer is still streaming, core also saves what the provider has reported so far, marked provisional, at most every ten seconds. Any later report replaces it. The finalizer charges from it only when core died before the final report, the request can no longer be running and the provider cannot be asked. The platform absorbs whatever came after that report. A provider that reports nothing before the last chunk (OpenAI's own schedule) leaves nothing to save, and that request is released when its evidence window ends.
- If evidence storage is unavailable, the handler logs the failure and still makes one bounded attempt to commit the ordinary settlement. Invalid observations do not take this fallback. Evidence storage gets half the remaining persistence budget, so a storage timeout cannot double the tail.
- The finalizer replays saved observations under its newly claimed fence. The ordinary atomic settlement still owns the resolution, usage, limit finalize and billing outbox: replay neither calls the model again nor creates a second charge. It runs before partial child evidence and before window expiry, because the saved observation is complete.
- Evidence is kept with its parent attempt. There is no pruning job, so budget for one evidence row per attempt.

### 8.2 Procedure

1. Watch `billing_admission_refused`, settlement failures, the uncertain backlog and resolution-outbox delivery. Confirm that the reported count falls below the admission cap, and that billing releases the reservations after delivery.
2. Allow the normal stale-request and finalizer cycle to replay saved observations. Confirm one resolution and one usage row per execution, with the same customer charge.
3. Where neither saved nor obtainable provider evidence exists, the evidence window (`TOKEVO_BILLING_EVIDENCE_WINDOW`, default 24 hours from dispatch) must expire before the finalizer issues its audited discretionary release. Check `evidence_window_until` for each pending attempt, then confirm `billing_settlement_discretionary_release` and successful outbox delivery. Those releases charge the customer zero and record platform exposure.
4. Do not fabricate usage, delete reservations, change attempt states directly, shorten existing evidence deadlines, or disable billing to clear the backlog. Raising the count cap only adds temporary headroom and can accumulate more exposure; it is not the repair.

`token_usage.estimated_cost_usd` and its partitions must be `numeric(24,12)`: at a smaller scale the usage row rounds the charge and AT-30 correctly rejects the settlement transaction. Reconciliation compares exact decimal values and stored microseconds, so a difference it reports is real.
