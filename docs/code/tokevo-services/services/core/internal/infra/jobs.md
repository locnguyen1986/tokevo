# tokevo-services/services/core/internal/infra/jobs

## auth_sync_dispatcher_job.go

### `stallLogInterval`

AuthSyncDispatcherJob drains the auth-sync outbox on a short tick so membership facts reach the auth service (the single RBAC writer) within seconds of the business write, and survive auth downtime via the outbox's retry/backoff. stallLogInterval throttles the repeat warning for a queue that is still stuck on the same event. The loop ticks every few seconds, so logging every cycle would bury the signal it exists to raise; a new or changed stall is always reported immediately regardless.

### `AuthSyncDispatcherJob.wake`

wake drains the outbox between ticks when a writer asks for it (authsync.Recorder.RequestDispatch); nil never fires.

### `AuthSyncDispatcherJob.stalledID`

stalledID / stalledLoggedAt track the current stall so it is reported on arrival and then at most once per stallLogInterval while it lasts.

### `NewAuthSyncDispatcherJob`

NewAuthSyncDispatcherJob constructs the dispatcher job. interval \<= 0 falls back to 5s.

### `AuthSyncDispatcherJob.WithWake`

WithWake makes the loop also drain whenever wake fires, so a fact whose effect must land at once (a member disabled or removed) does not wait for the next tick.

### `AuthSyncDispatcherJob.Start`

Start kicks off the dispatch loop in a background goroutine.

### `AuthSyncDispatcherJob.Stop`

Stop signals the dispatch loop to exit.

### `AuthSyncDispatcherJob.run`

- `j.dispatch()`: Drain immediately at startup so events stranded across a restart are delivered without waiting a full interval.

### `AuthSyncDispatcherJob.dispatch`

- `return`: Another replica holds the dispatch lock, so this cycle attempted nothing. Its zero result says nothing about the queue's health — treating it as a clean cycle would log a false recovery while the queue is still stalled on the replica that does hold the lock.
- `j.log.Error().Int("rejected", result.Rejected).`: Permanent rejections are operator-visible facts: the business write succeeded in core but auth refused the resulting grant.

### `AuthSyncDispatcherJob.reportStall`

reportStall makes a blocked queue visible. See authsync.StalledEvent for why a stall is an outage rather than a delay.

Only ever called for a cycle that actually ran: a lost dispatch-lock race also yields a nil Stalled, and acting on it would log a false recovery.

WARN rather than ERROR: a brief stall during an auth deploy is normal and self-healing. Age and attempts are what distinguish that from a real outage, so both are on the line.

- `if stalled.ID == j.stalledID && now.Sub(j.stalledLoggedAt) < stallLogInterval {`: Report a new stall (or one that moved to a different event) at once; otherwise only after the throttle window.
- `Str("age", stalled.Age.Round(time.Second).String()).`: Rendered as a duration string ("2m0s"), not zerolog's raw millisecond number: this line is read by a human under time pressure, and "age: 120000" invites a unit misread.

## billing_jobs.go

### `BillingAdmissionReaperJob`

BillingAdmissionReaperJob sweeps incomplete admissions on a tick.

It is the process that makes ADR-0002's crash lattice actually recover: an attempt whose admission died mid-flight holds a customer's credit until something releases it, and nothing else in the system will. The interval is therefore a bound on how long a crashed request can keep money reserved.

### `BillingAdmissionReaperJob.panics`

panics counts recovered cycle panics — see recoverCycle.

### `BillingAdmissionReaperJob.mismatches`

mismatches is the billing client's off-protocol counter, and this loop is what turns it into something an operator sees. See the note in sweep().

### `BillingAdmissionReaperJob.lastMismatches`

lastMismatches is the total at the previous pass, so the loop reports a DELTA rather than re-announcing a monotonic total every 30 seconds forever.

### `BillingAdmissionReaperJob.enabled`

enabled is the operator's request; pending is what can override it. See pendingWorkDecision.

### `BillingAdmissionReaperJob.ctx`

ctx is cancelled by Stop, and every sweep derives its timeout from it so a pass cannot outlive shutdown. See newJobContext.

### `ProtocolMismatchCounter`

ProtocolMismatchCounter reports how many billing answers a client has refused as off-protocol (ADR-0001 AZ-31).

It is an interface here rather than the concrete client because this package has no business knowing how core talks to billing — and because a nil one has to be a working configuration, since the reaper runs in deployments where billing is DISABLED.

### `NewBillingAdmissionReaperJob`

NewBillingAdmissionReaperJob constructs the job. interval \<= 0 falls back to 30s — shorter than the auth-sync dispatcher's 5s would be wasteful (the queue is normally empty), and much longer would leave holds outstanding for no reason.

### `PendingWorkCounter`

PendingWorkCounter reports how much durable work a loop still owes.

It is what makes "disabled" safe. Disabling PRODUCTION is a legitimate operator choice; disabling RECOVERY is not, and the two share one flag. A deployment that once ran with billing enabled and is then restarted with the loops off would otherwise abandon every nonterminal attempt — and for the CREDIT_AUTHORIZED ones that means a hold with nothing left running to release it — along with every undrained outbox row.

So the flag is a request, not a command: it is honoured only while the durable queue is empty, rechecked on a slow tick rather than trusted once at boot.

### `PendingWorkCounter.Pending`

Pending returns the number of outstanding items, or an error.

### `probeTimeout`

probeTimeout bounds one pending-work query. A slow or unreachable database must not hold up boot, or wedge the idle watcher.

### `disabledProbeInterval`

disabledProbeInterval is how often a switched-off loop re-checks for work it would owe.

A ONE-SHOT CHECK AT BOOT IS NOT ENOUGH, and a rolling deploy is the proof: a new pod starting with the flag off probes an empty queue and idles; an old pod still running with the flag on then commits an attempt and dies before draining it. Nothing probes again and the work is abandoned. The same shape occurs with a transaction that was uncommitted at probe time, with mixed-configuration replicas, and with an outbox item becoming eligible again after another worker's claim lapses.

Five minutes because this is a safety net, not a queue drain: it exists to notice that the assumption "nothing to do" has stopped being true. Once it does find work, the real loop takes over at its own interval.

The cost per tick is the probe's, and for the reaper that is three counts whose predicates match the partial indexes the schema installs, so the planner is ELIGIBLE to answer each from an index rather than scanning a mostly-SETTLED table. Eligible, not guaranteed: whether it is index-only also depends on planning and visibility-map coverage.

### `pendingWorkDecision`

pendingWorkDecision reports whether a switched-off loop must run after all.

FAIL-SAFE DIRECTION: if the probe cannot answer, the loop RUNS. An unreadable queue is not evidence of an empty one, and the cost of running needlessly is a query per tick, while the cost of wrongly staying idle is durable work — for CREDIT_AUTHORIZED attempts, a customer's credit — that nothing will resolve.

- `log.Warn().Int64("pending", n).`: A negative count is a broken probe, not an empty queue.

### `awaitWork`

awaitWork blocks until a disabled loop discovers work it owes, returning false if the process is shutting down first.

This is what closes the rolling-deploy race: the check repeats for the life of the process instead of happening once at boot.

The stop checks here are an OPTIMISATION, not the shutdown guarantee. Any check-then-act has a window — Stop() can land between the check and run() entering its first pass — so the guarantee comes from the pass context being derived from a context Stop() cancels (see newJobContext). These checks just avoid starting a pass that would immediately abort.

### `stopped`

stopped reports whether the shutdown channel has been closed, without blocking.

### `newJobContext`

newJobContext returns the context every pass of a billing loop derives from, and the cancel its Stop must call.

THIS IS THE SHUTDOWN GUARANTEE, and a stop-channel check cannot be. run() performs its first sweep or drain BEFORE it ever selects on the stop channel, so a watcher that observed the channel open, lost the race to Stop(), and then entered run() would begin a pass the process is trying to end — and hold the exit open for that pass's whole timeout. Adding another check before run() only narrows the window; it cannot close it.

Deriving each pass from a cancelled-on-Stop parent closes it instead of narrowing it: a pass that starts after Stop() gets an already-cancelled context and returns at once, whichever order the goroutines happened to run in.

### `BillingAdmissionReaperJob.Start`

Start begins the sweep loop, or — when disabled — a watcher that starts it if outstanding work ever appears.

### `BillingAdmissionReaperJob.Stop`

Stop signals the loop to exit.

sync.Once, unlike the auth-sync job's bare close(): a double Stop there panics, and a panic during shutdown can mask the error that caused the shutdown.

- `if j.cancelCtx != nil {`: Cancel BEFORE closing the channel. A pass already running, or one that wins the race to start, aborts on the context rather than running to its 60s timeout and holding up shutdown.

### `BillingAdmissionReaperJob.jobContext`

jobContext returns the cancelled-on-Stop parent, tolerating a zero-valued job so a test that builds one by hand does not panic.

### `BillingAdmissionReaperJob.run`

- `j.sweep()`: Sweep immediately: the attempts most in need of compensation are the ones stranded by the restart that just happened.

### `BillingAdmissionReaperJob.recoverCycle`

recoverCycle keeps one poisoned record from taking down all of core.

An unrecovered panic in a goroutine kills the PROCESS, and core is serving gateway traffic in the same one. These loops read externally-sourced provider and attempt data, which is exactly the case the sibling jobs (org_provisioning_driver_job, usage_partition_job) already wrap for. The panic is COUNTED as well as logged, so "this loop is crash-looping on one bad row" is a number rather than an exercise in log archaeology.

### `BillingAdmissionReaperJob.PanicCount`

PanicCount is the observable half of recoverCycle.

### `BillingAdmissionReaperJob.sweep`

- `j.log.Error().Int("failed", res.Failed).`: A compensation that keeps failing is a customer's credit staying reserved, so it is an error-level fact rather than a counter.

### `BillingAdmissionReaperJob.reportProtocolMismatches`

reportProtocolMismatches surfaces the billing client's off-protocol counter on the sweep tick.

The client already alerts at the MOMENT of a mismatch, which is what pages. This is the standing count, and it exists because the two answer different questions: the per-mismatch line says "this one answer was wrong" and can be lost in a log rotation, while a rising total says "the peer is still wrong" — and a peer whose codes have drifted does not heal itself, so somebody has to keep being told.

It reports the DELTA since the previous pass rather than the total, so a single transient mismatch does not re-announce itself every interval for the life of the process. The total travels with it, because the delta alone cannot say whether this is the first or the thousandth.

### `BillingLifecycleDispatcherJob`

BillingLifecycleDispatcherJob drains the org-lifecycle outbox.

It is a thin adaptation of AuthSyncDispatcherJob, and the differences are all in the dispatcher rather than here: the gate that keeps it inert while billing is DISABLED, and the absence of a permanent-rejection path (BS-17 makes these facts, which billing has no lawful reason to refuse forever).

### `BillingLifecycleDispatcherJob.panics`

panics counts recovered cycle panics — see recoverCycle.

### `BillingLifecycleDispatcherJob.reported`

reported is when source last recorded what billing had missed.

### `BillingLifecycleDispatcherJob.ctx`

ctx is cancelled by Stop; every drain derives its timeout from it.

### `LifecycleSource`

LifecycleSource records the facts this job delivers.

### `LifecycleSource.ReportMissing`

ReportMissing records facts about organizations that changed while emission was off, and returns how many.

### `LifecycleSource.DispatchRequests`

DispatchRequests fires when a fact should be delivered at once.

### `BillingLifecycleDispatcherJob.WithSource`

WithSource makes the job catch up on organizations billing never heard of, at start and every disabledProbeInterval, and deliver new facts at once.

### `NewBillingLifecycleDispatcherJob`

NewBillingLifecycleDispatcherJob constructs the job. interval \<= 0 falls back to 5s, matching the auth-sync dispatcher: a lifecycle fact should reach billing within seconds of the org write, so a subject's state is never stale for long.

### `BillingLifecycleDispatcherJob.Start`

Start begins the drain loop, or — when disabled — a watcher that starts it if the outbox is ever non-empty.

The watcher matters more here than for the reaper: emission is gated by the same flag, so turning it off stops production in THIS process, but a pod that still has it on keeps appending, and rows already in the outbox have to be delivered by somebody.

### `BillingLifecycleDispatcherJob.Stop`

Stop signals the loop to exit.

- `if j.cancelCtx != nil {`: Cancel before closing, for the same reason as the reaper: a drain that wins the race to start must abort rather than run out its timeout.

### `BillingLifecycleDispatcherJob.jobContext`

jobContext returns the cancelled-on-Stop parent.

### `BillingLifecycleDispatcherJob.run`

- `j.dispatch()`: Drain immediately so events stranded across a restart are delivered without waiting a full interval.

### `BillingLifecycleDispatcherJob.recoverCycle`

recoverCycle keeps one poisoned record from taking down all of core.

An unrecovered panic in a goroutine kills the PROCESS, and core is serving gateway traffic in the same one. These loops read externally-sourced provider and attempt data, which is exactly the case the sibling jobs (org_provisioning_driver_job, usage_partition_job) already wrap for. The panic is COUNTED as well as logged, so "this loop is crash-looping on one bad row" is a number rather than an exercise in log archaeology.

### `BillingLifecycleDispatcherJob.PanicCount`

PanicCount is the observable half of recoverCycle.

### `BillingLifecycleDispatcherJob.dispatch`

- `j.log.Debug().Msg("billing lifecycle delivery is disabled; events are accumulating")`: Billing is DISABLED. Events accumulate on purpose: the backlog IS the org lifecycle billing will need when an operator enables it, and BS-16a's version check makes replaying it from the beginning safe.

### `BillingLifecycleDispatcherJob.reportMissing`

reportMissing runs only while billing is on: with it off, the facts it would record are recorded when it is switched on.

## billing_settlement_jobs.go

The three settlement jobs

They are three loops rather than one because they answer three different questions on three different cadences, and merging them would tie the fastest to the slowest:

```text
the CHARGE DISPATCHER   how quickly a committed resolution reaches billing.
                        Seconds: until it lands, the customer's hold is
                        standing and the charge is untaken.
the FINALIZER           how long an abandoned attempt holds a customer's
                        credit. Tens of seconds: every pass is a batch of
                        provider queries and fence claims.
the RECONCILER          how quickly a broken settlement is noticed. A minute
                        is fine, and it is behind a FLAG because it is the one
                        of the three that only reads.
```

Each follows the shape the existing billing jobs set: nil dependencies are a silent no-op (they must be constructible in a DISABLED deployment), the first pass fires IMMEDIATELY rather than after one interval (the work most in need of it is what the restart just stranded), Stop is idempotent under sync.Once, and every pass gets its own bounded context DERIVED FROM newJobContext() so that Stop() actually cancels it.

Panic recovery, which these three lacked

### `chargeDispatcherLoop`

Loop names for the panic counter. A CLOSED SET OF BUILD-TIME CONSTANTS: the label's cardinality is the number of lines below and can never be anything else, which is the only kind of label a metrics backend can be trusted with.

### `recoverSettlementCycle`

recoverSettlementCycle keeps one poisoned row from taking down all of core.

AN UNRECOVERED PANIC IN A GOROUTINE KILLS THE PROCESS, and these three loops run inside the process that is serving gateway traffic. So a single malformed attempt, a nil envelope field, or a decimal that overflows on one row would take every in-flight request down with it — while the sibling loops in this same package (BillingAdmissionReaperJob, BillingLifecycleDispatcherJob, OrgProvisioningDriverJob) have been wrapped against exactly that for releases. The three that touch money were the three without it.

Skipping one pass is strictly better: the work is durable, the claim expires, and the next tick tries again. What is NOT acceptable is skipping it silently — a loop that panics every pass is a total outage of settlement delivery wearing the costume of a healthy process — so the panic is COUNTED on a metric and LOGGED with its value and stack.

It is one function rather than a method copied onto each of the three jobs (which is what billing_jobs.go does) because the three copies would differ the first time one of them was edited, and the only per-job input is the loop name. `debug.Stack()` still reaches the panic site: a deferred function runs on top of the panicking frames, so the recorded stack names the row-level call that failed and not just this file.

### `BillingChargeDispatcherJob`

BillingChargeDispatcherJob drains the AT-19 resolution outbox.

The interval is a bound on how long a committed settlement can be unknown to billing — which is a bound on how long a customer's hold stands after their request finished — so it is the shortest of the three.

### `BillingChargeDispatcherJob.panics`

panics counts recovered cycle panics — see recoverSettlementCycle.

### `BillingChargeDispatcherJob.ctx`

ctx is cancelled by Stop, and every pass derives its timeout from it so a pass cannot outlive shutdown. See newJobContext.

### `BillingChargeDispatcherJob.lastDLQ`

lastDLQ is the previous pass's dead-letter depth, so the loop reports a CHANGE rather than re-announcing a standing total every interval. The depth itself is a gauge; a new arrival is an event.

### `NewBillingChargeDispatcherJob`

NewBillingChargeDispatcherJob constructs the job. interval \<= 0 falls back to 5s, matching the lifecycle dispatcher: a resolution should reach billing within seconds of the settlement that committed it.

### `BillingChargeDispatcherJob.jobContext`

jobContext returns the cancelled-on-Stop parent, tolerating a zero-valued job so a test that builds one by hand does not panic.

### `BillingChargeDispatcherJob.PanicCount`

PanicCount is the in-process half of recoverSettlementCycle, for tests and for a deployment with no metrics sink.

### `BillingChargeDispatcherJob.Start`

Start begins the drain loop.

### `BillingChargeDispatcherJob.Stop`

Stop signals the loop to exit.

- `if j.cancelCtx != nil {`: Cancel BEFORE closing the channel. run() performs its first pass before it ever selects on the stop channel, so a pass that wins the race to start would otherwise run out its whole 60s timeout and hold up shutdown; a stop-channel check can only narrow that window, not close it.

### `BillingChargeDispatcherJob.run`

- `j.dispatch()`: Immediately: the resolutions most in need of delivery are the ones the restart interrupted mid-send.

### `BillingChargeDispatcherJob.reportOutboxLag`

reportOutboxLag publishes the three backlog figures, and it publishes them on a FAILED cycle too — as the UNKNOWN sentinel, which is the whole point of the sentinel. It returns false when the cycle failed, so the caller stops there.

The gauges used to be left alone when DispatchPending errored, so a sustained database outage froze them at their last healthy reading: a deployment that could not read its outbox reported nothing pending, nothing old and nothing dead-lettered, indistinguishable from one that had finished its work. That is the exact failure billing-settlement-observability.md §1.1 documents the sentinel as closing, reachable from the one branch that did not use it. Extracted from dispatch() so it can be driven by a test: the loop reads from a concrete \*billingcharge.Dispatcher whose failure cannot be staged in isolation.

### `BillingChargeDispatcherJob.markOutboxLagUnknown`

markOutboxLagUnknown publishes the UNKNOWN sentinel on all three outbox figures.

It is the one write shared by every way a pass can fail to measure: the error return above, and the PANIC path in dispatch(). A pass that panics inside DispatchPending never reaches reportOutboxLag at all, so the recovery alone — which counts and logs — would have left the gauges at their last healthy reading: the frozen-gauge failure the error branch was fixed for, still reachable through the other exit.

### `BillingChargeDispatcherJob.dispatch`

- `measured := false`: measured records that this pass got as far as publishing the backlog. The deferred check runs BEFORE the recovery above (defers unwind in reverse), so a pass abandoned by a panic still tells the dashboard the backlog is unmeasured rather than leaving it showing the previous pass's figures. It is registered after the nil check on purpose: a DISABLED deployment has no outbox to be unsure about.
- `j.log.Debug().Msg("billing resolution delivery is disabled; envelopes are accumulating")`: Billing delivery is disabled. Envelopes accumulate on purpose: a DISABLED deployment never obtained an authorization, so there is nothing on the other side for them to resolve, and the rows exist for the reconciler and the audit rather than for delivery.

### `BillingChargeDispatcherJob.reportDLQ`

reportDLQ announces GROWTH in the dead-letter queue, and only growth.

A METHOD OF ITS OWN so the sentinel interaction below is reachable from a test: `dispatch()` takes its figures from a concrete `*billingcharge.Dispatcher` whose DLQ count cannot be failed in isolation, which is precisely why nothing covered this rule when it was three lines inline.

AN UNKNOWN DEPTH TOUCHES NOTHING — not the comparison, and not the tracker. `DLQDepth` is `UnknownCount` (-1) when the count query failed, which is the whole point of the sentinel: a failed read must not be published as a figure. But a sentinel that reaches the delta check turns one transient query failure into a false page that outlives it — `lastDLQ` would be left at -1, and the next HEALTHY pass, even at a real depth of zero, satisfies `0 > -1` and reports "accumulating" with a fabricated `new_since_last_pass` of 1. The trap the sentinel's own documentation names for the Prometheus rules ("any `< N` or `== 0` comparison must also carry `>= 0`") applies just as well to this in-process comparison.

So the tracker keeps the last value it actually knew, and the next real reading is compared against that.

- `j.log.Error().`: A CHANGE in the dead-letter depth, not the standing total. Each individual arrival already pages once from the dispatcher; this is the loop's own account of the queue growing, and re-announcing an unchanged depth every five seconds is how an alert gets muted.

### `BillingSettlementFinalizerJob`

BillingSettlementFinalizerJob resolves abandoned attempts (ADR-0002 §5, §8).

Its interval is a bound on how long a crashed request's hold stays reserved past the reaper's strand — and, at the other end, on how soon after the AT-34 evidence window closes the AT-36 audited release happens.

### `BillingSettlementFinalizerJob.panics`

panics counts recovered cycle panics — see recoverSettlementCycle.

### `BillingSettlementFinalizerJob.settler`

settler is held for its breaker-work drain, which shares this loop's cadence: an owed trip is a route that may be mispriced and is still serving, so it wants the same attention an abandoned hold does.

### `BillingSettlementFinalizerJob.ctx`

ctx is cancelled by Stop, and every pass derives its timeout from it so a pass cannot outlive shutdown. It matters most on this job: its sweep budget is five minutes.

### `NewBillingSettlementFinalizerJob`

NewBillingSettlementFinalizerJob constructs the job. interval \<= 0 falls back to 30s, matching the admission reaper: the two sweep the same table for complementary reasons and there is no value in them running at different rates.

### `BillingSettlementFinalizerJob.jobContext`

jobContext returns the cancelled-on-Stop parent, tolerating a zero-valued job.

### `BillingSettlementFinalizerJob.PanicCount`

PanicCount is the in-process half of recoverSettlementCycle.

### `BillingSettlementFinalizerJob.Start`

Start begins the sweep loop.

### `BillingSettlementFinalizerJob.Stop`

Stop signals the loop to exit.

- `if j.cancelCtx != nil {`: Cancel first — see the note on the charge dispatcher's Stop. This loop's pass budget is FIVE MINUTES, so a pass that started just after Stop would hold a shutdown open for that long.

### `breakerWorkBatch`

breakerWorkBatch bounds one drain. It is small because each row is one indexed write and the backlog is expected to be empty — a large batch would only matter in the case where something is broken, which is the case that most wants short passes.

### `BillingSettlementFinalizerJob.drainBreakerWork`

drainBreakerWork discharges the trips owed by failed provider interactions (AT-14).

It runs on this loop's cadence because a row in billing_breaker_work is a route that may be mispriced and is STILL SERVING, so it wants the same attention an abandoned hold does — and on its OWN deadline, because the settlements behind it are somebody else's held credit and must not queue behind somebody's unreachable breaker store.

- `defer recoverSettlementCycle(j.log, &j.panics, j.metrics, breakerWorkLoop)`: ITS OWN GUARD, for the same reason it has its own deadline: a panic on one poisoned breaker-work row must not cost the finalizer pass behind it, which is somebody else's held credit. A single guard on sweep() would recover the panic and still skip every abandoned authorization this pass was going to release.
- `depthReported := false`: The depth is published on EVERY exit from here. A drain that failed to read its work, or panicked on a row, never reaches reportBreakerWorkDepth — and a gauge nobody wrote holds the previous pass's figure, so a breaker store that has been unreachable for an hour would show the backlog it had when it was last reachable. The sentinel says "unmeasured" instead; see billing-settlement-observability.md §1.1.

### `BillingSettlementFinalizerJob.reportBreakerWorkDepth`

reportBreakerWorkDepth reads the standing depth on its OWN deadline.

Not the drain's: a drain that spent its minute on hung trips would hand this an already-expired context, and the gauge would go stale during exactly the failure it exists to expose — the reading an operator needs most is the one they would not get. It is read on every pass including the ones that drain nothing, so the series answers "is the backlog falling" rather than holding its last non-zero value.

A FAILED READ PUBLISHES THE UNKNOWN SENTINEL rather than nothing. Returning on the error used to leave the gauge at its last reading, so during a database outage the series claimed a depth nobody had measured — the same frozen-gauge defect the charge-outbox figures were fixed for, closed by the same convention: -1 is never a depth, so a rule on `< 0` is what says the store cannot be read.

### `breakerWorkDrainTimeout`

breakerWorkDrainTimeout bounds the whole drain, INDEPENDENTLY of the finalizer pass that follows it.

The two share a loop because they share a cadence, and they must not share a deadline. A breaker store that hangs would otherwise spend the pass's whole budget before the finalizer ran at all — and then every iteration would repeat it, starving other customers' abandoned authorizations behind somebody else's route protection. The drain gets its own, smaller budget; the sweep always starts with a full one.

### `BillingSettlementFinalizerJob.sweep`

- `j.drainBreakerWork()`: THE DRAIN COMES FIRST, and does not depend on a finalizer being wired. It used to sit behind the nil check below, so a deployment with a settler and no finalizer never discharged a single owed breaker trip — the rows that say "this route may be mispriced and is still serving" piled up with nothing reading them. The drain guards itself on `j.settler` and runs on its own deadline, so it needs nothing from this pass.
- `backlogReported := false`: The UNCERTAIN backlog is AT-11's open alert as a number, so it is the one gauge here that must never freeze: a sweep that cannot list its attempts is a pass during which every UNCERTAIN row is still holding a customer's credit, and a gauge left at the last healthy reading would report that backlog as whatever it was before the outage began. Every exit that did not measure it — the error return below, or a panic inside Sweep — publishes the UNKNOWN sentinel instead. The drain above owns its own gauge the same way.
- `ctx, cancel := context.WithTimeout(j.jobContext(), 5*time.Minute)`: LONGER THAN THE OTHER TWO, because a pass may query a provider per attempt. It is still bounded: an unbounded pass on a large backlog would hold a connection for as long as the slowest provider takes to answer, times the batch.

  Created AFTER the drain, so it is a fresh five minutes whatever the drain cost.

### `BillingSettlementReconcilerJob`

BillingSettlementReconcilerJob checks the row-level settlement invariants at a moving watermark.

It is BEHIND A FLAG, and it is the only one of the three that is: it writes nothing but its own cursor, so a deployment can leave it off without changing any money behaviour — and turning it on is the cheapest way to find out whether the other two are correct. The other two are not optional in the same sense: without the dispatcher, settlements never reach billing; without the finalizer, abandoned holds never release.

### `BillingSettlementReconcilerJob.panics`

panics counts recovered cycle panics — see recoverSettlementCycle.

### `BillingSettlementReconcilerJob.ctx`

ctx is cancelled by Stop, and every pass derives its timeout from it so a pass cannot outlive shutdown. See newJobContext.

### `NewBillingSettlementReconcilerJob`

NewBillingSettlementReconcilerJob constructs the job. interval \<= 0 falls back to 60s: a broken settlement should be noticed within a minute, and the pass is proportional to what has settled since the last one rather than to the table.

### `BillingSettlementReconcilerJob.jobContext`

jobContext returns the cancelled-on-Stop parent, tolerating a zero-valued job.

### `BillingSettlementReconcilerJob.PanicCount`

PanicCount is the in-process half of recoverSettlementCycle.

### `BillingSettlementReconcilerJob.Start`

Start begins the check loop, or logs that it is off.

- `j.log.Warn().Msg("billing settlement reconciliation is DISABLED " +`: SAID OUT LOUD, once. A reconciler nobody knows is switched off is indistinguishable from one that keeps finding nothing, and the second is what an operator will assume.

### `BillingSettlementReconcilerJob.Stop`

Stop signals the loop to exit.

- `if j.cancelCtx != nil {`: Cancel first — see the note on the charge dispatcher's Stop. Cancelled unconditionally, including when the loop never started: a disabled job is still Stop()ped by runJob's defer, and leaking the context would leak the cancel func with it.

### `BillingSettlementReconcilerJob.markReconcileStateUnknown`

markReconcileStateUnknown publishes the UNKNOWN sentinel on both reconciler figures. One write shared by every way a pass can fail to measure — the error return and the panic exit — so neither can leave a gauge frozen at a reading the pass never took.

### `BillingSettlementReconcilerJob.check`

- `reported := false`: reported records that this pass got as far as publishing its two figures. The same shape as the dispatcher's `measured`: the deferred check runs BEFORE the recovery above (defers unwind in reverse), so a pass that errors out of Check — a pool exhausted, a watermark that cannot be read — or PANICS on a row publishes the UNKNOWN sentinel instead of leaving `tokevo_billing_reconcile_inconsistent` and `_undelivered` at the last clean reading while a real backlog grows. Registered after the nil check on purpose: a deployment with no reconciler has nothing to be unsure about.
- `history, err := j.reconciler.CheckHistorical(ctx)`: TWO FIGURES, not three. The dead-letter depth used to be published from here as well as from the dispatcher, which gave one gauge two writers on different cadences — so its value was whichever loop ran last, and a reconciler pass that read a stale or failed count could overwrite the dispatcher's reading of a real backlog. The dispatcher owns that series now; the reconciler's own view of it is a cross-check and rides on the log line below. Set BEFORE the write, as the dispatcher's `measured` is: the figures are in hand, so a panic inside the gauge write itself must not also publish the sentinel over them from the defer.
- `j.log.Error().`: The per-finding pages come from the reconciler itself, which names the ADR clause each one violates. This is the pass-level summary, and it exists because a systemic break produces one finding per row and the COUNT is what says "systemic" rather than "one bad row".

## billing_settlement_metrics.go

### `SettlementMetrics`

SettlementMetrics is the lag-SLO sink for the three settlement jobs.

It is a PORT rather than a direct write into the process's Prometheus registry, and the direction is forced rather than chosen: the registry lives in bootstrap/runtime, and runtime already imports this package to construct the jobs — so a write the other way would be an import cycle. Declaring the interface here and letting runtime implement it is the only arrangement that keeps one registry and one exposition endpoint.

A NIL SINK IS A WORKING CONFIGURATION. Every one of these jobs must be constructible in a deployment that has not enabled billing, and a metric is observability rather than correctness: the log lines carry the same facts, so a missing sink degrades a dashboard and not the money.

### `SettlementMetrics.ChargeOutboxLag`

ChargeOutboxLag reports the AT-19 delivery backlog.

THREE FIGURES, because they answer three different questions: a backlog of ten thousand YOUNG rows is a throughput problem, ONE row three hours old is a stuck resolution — a customer's hold standing on the billing side — and a dead-letter depth above zero is money nobody is trying to deliver at all. An alert on the count alone fires on the first and misses the other two.

### `SettlementMetrics.UncertainBacklog`

UncertainBacklog reports AT-11's open alert as a number, so it can be alerted on rather than grepped for.

### `SettlementMetrics.ReconcileState`

ReconcileState reports the settlement invariant check: how many inconsistencies the last pass found, and how many envelopes it still sees outstanding.

IT DOES NOT CARRY THE DEAD-LETTER DEPTH, deliberately. It used to, and the dispatcher publishes the same series every 5s — so one gauge had two writers and its value depended on which loop ran last. The dispatcher owns that series; the reconciler's own view of it is a cross-check and belongs on the pass's log line, not on a gauge somebody else is already setting.

### `SettlementMetrics.CyclePanic`

CyclePanic records that one pass of `loop` panicked and was recovered.

IT IS A COUNTER BECAUSE THE QUESTION IS A RATE. A recovered panic that is only logged makes "this loop has been crash-looping on one poisoned row for an hour" an exercise in log archaeology, and these three loops run inside the process that serves gateway traffic — so the recovery is what keeps core alive, and the counter is the only thing that says the recovery is happening at all. `loop` is a small closed set of build-time constants (see chargeDispatcherLoop and its siblings), never a row id or an error string.

### `SettlementMetrics.BreakerWorkPending`

BreakerWorkPending reports the standing depth of AT-14 trips that are owed and not yet discharged.

A GAUGE RATHER THAN THE PER-ROW PAGE, which already exists: the page says one trip failed, and only the depth says whether the backlog is draining. Every row is a (route, provider, pricing_version) triple that may be mispriced and is STILL SERVING, so a depth that does not fall is unbounded platform loss accumulating behind a breaker that was never armed.

### `noSettlementMetrics`

noSettlementMetrics is the nil-safe default.

### `settlementMetricsOr`

settlementMetricsOr returns m, or a sink that drops everything.

## billing_uncertain_alert.go

The standing UNCERTAIN backlog is observed by two jobs on the same tick, and AT-11 says that condition MUST carry an open alert until it resolves — repeated every pass rather than only on transition, because each row is a customer's credit held on the billing side.

ONE of them raises that alert. Both the admission reaper and the settlement finalizer read the same standing count (billingattempt.Repository .CountUncertain) and both sweep every 30 seconds, so an error from each meant two pages per tick for one condition. In a staging environment that was the only thing in core's error log: dozens of lines an hour for a few attempts that the finalizer was already deferring, correctly, until their evidence window closed.

The finalizer owns the alert because it is the job that can act on it and the only one that can tell the two causes apart — a window that has not closed yet versus settlements that are failing — from the counters it reports alongside. The reaper reports the same fact at warn so the backlog is still visible from its pass (and does not go silent if the finalizer is not running), without a second page.

### `reportUncertainBacklogSeen`

reportUncertainBacklogSeen is the admission reaper's non-alerting note that the backlog stands. It deliberately does not restate the finalizer's alert.

Its predecessor said "no finalizer exists until PR C2, so these require operator attention". The finalizer shipped; the message kept demanding manual resolution of rows that were being resolved automatically. An alert that repeats a falsehood about the system's own state is how an error log stops being read, so the claim is gone rather than reworded.

### `reportUncertainBacklogAlert`

reportUncertainBacklogAlert is the AT-11 open alert, raised by the settlement finalizer. deferred rides along because the count alone cannot separate a protocol that is working from one that is stuck: a backlog equal to the number deferred this pass is waiting on evidence windows, while a backlog that nothing deferred is settlements that are not completing.

## budget_alert_job.go

### `BudgetAlertJob`

BudgetAlertJob drains the notification outbox that budget threshold crossings fill at settlement. Every core pod runs it; the outbox lease makes concurrent dispatchers take disjoint rows.

### `BudgetAlertJob.tick`

- `for {`: Keep claiming until a pass finds nothing due. Every claimed row leaves the due set — delivered, closed, or rescheduled into the future — so the loop ends, and a batch with unloadable rows does not end the tick early.

## byok_maintenance_job.go

### `BYOKMaintenanceJob`

BYOKMaintenanceJob keeps organizations' own provider keys healthy in the background (bring your own key):

- hourly, it re-seals keys that are not under the current encryption key, so a previous key can be retired after a rotation;
- once a day, it re-checks every active key against its provider, free of charge: a rejected key is disabled and a model the account lost stops serving from it, before a member's request finds out.

Runs on the core that owns background work; inert without a service.

### `NewBYOKMaintenanceJob`

NewBYOKMaintenanceJob constructs the job.

- `lastVerify:  time.Now(),`: the first daily check runs a day after boot, not in a restart storm

### `BYOKMaintenanceJob.Start`

Start launches the loop.

### `BYOKMaintenanceJob.Stop`

Stop halts the loop.

### `BYOKMaintenanceJob.reverify`

- `ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)`: Each key is a model listing plus one probe per mapped model.

## claude_pool_rekey_job.go

### `ClaudePoolRekeyJob`

ClaudePoolRekeyJob re-encrypts pool credentials that are not under the current key: rows copied from the earlier pool_contributions table (key id legacy-mps) and rows written under a previous key after a rotation. It runs once at boot and then hourly; each pass is bounded so a large legacy set drains across a few passes rather than one long one.

Inert when the pool is disabled: Start is a no-op, so the job costs nothing on a deployment that never enabled the feature.

### `NewClaudePoolRekeyJob`

NewClaudePoolRekeyJob constructs the job.

### `ClaudePoolRekeyJob.Start`

Start launches the loop.

### `ClaudePoolRekeyJob.Stop`

Stop halts the loop.

## insights_link_job.go

### `InsightsLinkJob`

InsightsLinkJob runs the Insights reconciler on a short cadence: new metered rows are joined to client sessions (backfill-bounded per tick), weak links inside the lookback are re-evaluated, and links older than the telemetry retention are swept. Always constructed; a deployment without Insights organizations finds nothing to link and the tick is a few cheap queries. Every core replica runs this job; the service makes each tick single-owner (a non-blocking advisory lock), so a replica that finds another mid-tick skips its own.

### `InsightsLinkJob.tick`

- `ctx, cancel := context.WithTimeout(ctx, 5*j.interval)`: A tick may run the whole backfill budget; give it up to five intervals so a large first pass does not get cut off half-applied.
- `defer func() {`: The service turns a panic inside the tick into its error; this guard covers the rest of RunOnce, so the loop (and the process) survives.

## insights_summary_job.go

### `InsightsSummaryJob`

InsightsSummaryJob turns captured prompts into session summaries on a short cadence and sweeps captures that outlived their retention. Which model a session is summarised with is the organization's choice (its internal model in the platform console) or the deployment default; sessions of organizations with neither are left out of the sweep and their captures expire unsummarised.

### `InsightsSummaryJob.sweep`

- `start := time.Now()`: Freshness (jobmetrics): one run is the generation pass and the capture sweep together; it succeeded when neither failed.
- `cleanupCtx, cancelCleanup := context.WithTimeout(ctx, 15*time.Second)`: Retention has a separate budget: a slow/outage generation pass must not keep raw prompts past their retention just because its budget ran out.

## org_domain_recheck_job.go

### `OrgDomainRecheckJob`

OrgDomainRecheckJob re-verifies DNS-proven organization domains. A record that stays missing past the 72-hour grace returns its domain to pending, which stops email auto-join for it (domain/people/orgdomain).

The tick is a fraction of the interval so a domain falls due close to its interval; each pass looks up at most batch domains, oldest check first. Every replica may run it: a domain two replicas check at once is only looked up twice.

### `NewOrgDomainRecheckJob`

NewOrgDomainRecheckJob constructs the job; interval \<= 0 disables it.

### `OrgDomainRecheckJob.Start`

Start begins the loop unless the job is disabled.

### `OrgDomainRecheckJob.Stop`

Stop ends the loop; safe to call twice or after a no-op Start.

### `OrgDomainRecheckJob.pass`

- `event = j.log.Warn()`: Auto-join just stopped for these domains; their org admins need to restore the record.

## org_provisioning_driver_job.go

### `OrgProvisioningDriverJob`

OrgProvisioningDriverJob polls auth's provisioning-intent API and drives each intent forward as the facts become durable (billing subject contract §2.3).

GATED OFF BY DEFAULT. ORG_PROVISIONING_ENABLED must be true, matching the same flag on the auth side. With it false the job starts, logs why it is not running, and does nothing — rather than being absent from the wiring, so a misconfigured deployment produces a log line instead of silence.

When auth does not answer its endpoints, every cycle fails its List call with a transient error; the job logs and retries, and nothing else is affected.

### `OrgProvisioningDriverJob.wake`

wake drives a cycle between ticks while a user waits for one; nil never fires.

### `OrgProvisioningDriverJob.panics`

panics counts recovered cycle panics for the lifetime of the process. See drive/recoverCycle: a recovered panic must be COUNTED as well as logged, so "this loop is crash-looping on one poisoned intent" is a number and not an exercise in log archaeology.

### `NewOrgProvisioningDriverJob`

NewOrgProvisioningDriverJob constructs the job. interval \<= 0 falls back to 15s: the intents it drives gate a credential the user is waiting on, and PP-5's deadline is 15 minutes, so a slow tick would spend the whole budget on polling latency.

### `OrgProvisioningDriverJob.WithWake`

WithWake makes the loop also run a cycle whenever wake fires, so a person signing in for the first time does not wait out several ticks.

### `OrgProvisioningDriverJob.Start`

Start kicks off the drive loop, unless the feature is off or the driver is unwired.

- `j.log.Error().Msg("org provisioning driver enabled but not configured; check AUTH_SERVICE_URL and TOKEVO_AU...`: Enabled but unwired is a misconfiguration, not a quiet no-op: the operator asked for personal-org provisioning and would otherwise see keys stuck at 503 with nothing explaining it.

### `OrgProvisioningDriverJob.Stop`

Stop signals the loop to exit. Safe to call when Start declined to run, and safe to call twice — runJob's deferred Stop fires for a job whose Start was a no-op.

### `OrgProvisioningDriverJob.run`

- `j.drive()`: Drive immediately so intents stranded across a restart are picked up without waiting a full interval — they are inside a 15-minute deadline.

### `OrgProvisioningDriverJob.PanicCount`

PanicCount reports how many cycles have panicked and been recovered. It is the observable half of recoverCycle — jobs has no metrics registry to reach (core's is private to bootstrap/runtime), so this accessor plus the error log is the whole surface.

### `OrgProvisioningDriverJob.recoverCycle`

recoverCycle contains a panicking cycle to that cycle.

Without it a single malformed intent takes the WHOLE CORE PROCESS down: the loop runs in its own goroutine, and an unrecovered panic in a goroutine is not recoverable by anyone else — it kills the program, including the gateway traffic core is serving. Skipping one 15-second cycle is strictly better than that, and the intent that caused it is still there next tick, so nothing is silently dropped.

It is NOT a swallow. The panic is logged at error level with its stack and counted, because a loop that panics every cycle is a hard outage of provisioning wearing the costume of a healthy process — the one failure mode a bare recover() would create.

### `OrgProvisioningDriverJob.drive`

- `if err != nil {`: The stats are logged even on error: RunOnce stops the cycle at the first transient failure, so what it managed BEFORE the failure is the useful half of the report.
- `j.log.Info().`: No metric is emitted here: core's Prometheus registry is private to bootstrap/runtime (metrics.go) and infra/jobs may not import bootstrap, so there is no jobs-level metrics pattern to follow. These fields are the observability surface, and the two error-level ones below are the alertable signals.
- `j.log.Error().Int("permanent_drops", stats.PermanentDrops).`: A permanent drop is a command auth refused as illegal, an intent that vanished, or PP-3's subject divergence. All three are bugs or corruption, never load.
- `j.log.Error().Int("blocked", stats.Blocked).`: BLOCKED revokes the user's key (PP-7a). Worth an operator's attention even though it is the correct outcome.

## response_route_reaper_job.go

### `ResponseRouteReaperJob`

ResponseRouteReaperJob prunes response_routes — the index that remembers which provider minted a Responses-API id — once the rows are older than the retention window. Every successful POST /v1/responses writes one row and nothing else ever removes it (a DELETE is forwarded to the provider, not mirrored locally), so without this sweep the table grows without bound. A provider keeps a stored response for a bounded time (OpenAI: 30 days); a route older than that could only ever resolve to the provider's own 404.

### `maxRetentionDays`

maxRetentionDays bounds the configured window: ten years is already far past any provider's retention, and it keeps the day→Duration conversion from overflowing into a negative window that would prune everything.

### `NewResponseRouteReaperJob`

NewResponseRouteReaperJob constructs the reaper: one sweep at start, then daily; retention is 30 days.

### `ResponseRouteReaperJob.Start`

Start kicks off the reaper loop in a background goroutine.

### `ResponseRouteReaperJob.Stop`

Stop cancels an in-flight sweep and waits for the loop to exit, so shutdown never proceeds into database teardown with a DELETE still running.

## usage_partition_job.go

### `UsagePartitionJob`

UsagePartitionJob maintains monthly raw-usage partitions. Automatic deletion is blocked until archival can preserve report and settlement evidence.

### `NewUsagePartitionJob`

NewUsagePartitionJob constructs the maintainer: daily sweep, partitions created ahead. No partition is ever dropped: a positive retentionDays only logs that retention needs archival first.

### `UsagePartitionJob.Start`

Start kicks off the maintenance loop in a background goroutine.

### `UsagePartitionJob.Stop`

Stop signals the loop to exit.

### `UsagePartitionJob.run`

- `j.sweep()`: Run once at startup so a long-stopped server catches up immediately.

### `partitionAdvisoryLock`

partitionAdvisoryLock is the cluster-wide key this sweep serializes on. Any stable arbitrary int64 works; it only has to differ from other advisory-lock users in this database.

### `UsagePartitionJob.sweep`

- `j.log.Debug().Msg("token_usage is not partitioned; partition maintenance idle")`: the schema skipped the conversion on a large table, and the maintenance window has not run yet. Nothing to maintain, and nothing is wrong — say so once per sweep at debug level rather than warning about every failed CREATE ... PARTITION OF.

### `UsagePartitionJob.withLock`

withLock runs fn while holding the cluster-wide partition-maintenance advisory lock, so horizontally scaled core replicas do not race each other. Concurrent CREATE TABLE IF NOT EXISTS ... PARTITION OF for the same month can still raise duplicate_table in Postgres, and a lost race would otherwise wait a whole day for the next sweep. Returns false when the lock was not acquired (another replica is sweeping) or on error.

- `err := j.db.WithContext(ctx).Connection(func(tx *gorm.DB) error {`: Advisory locks are SESSION scoped, and gorm hands out a different pooled connection per call — so lock and unlock must be pinned to one physical session with Connection(). Without that pin the unlock can land on a different session, return false, and leave the real holder holding the lock until its connection is recycled; every later sweep on every replica would then see "someone else is sweeping" and skip forever, which is the opposite of what this lock is for.

### `UsagePartitionJob.isPartitioned`

isPartitioned reports whether token_usage is a partitioned table. It is not, on any deployment where the schema declined to rewrite a large table.

### `UsagePartitionJob.ensureUpcoming`

ensureUpcoming creates empty partitions online for the current and next month. Existing partitions require no table lock. A busy/populated DEFAULT is left intact for operator maintenance; the daily job never relocates facts.

### `UsagePartitionJob.reportBlockedRetention`

Automatic deletion is unsafe while request reports and settlement reconciliation depend on raw evidence. Keep all attached history until an archive/read-through contract is implemented; a retention setting must never silently erase facts.

### `UsagePartitionJob.pruneClientTelemetry`

Supplemental client activity has a fixed 93-day lifetime. Financial usage retention remains independent and is never affected by this cleanup.

- `` if err := j.db.WithContext(ctx).Exec(`DELETE FROM client_sessions WHERE last_seen_at < NOW() - INTERVAL '93... ``: The session projection is folded from those events and shares their lifetime: a session whose last report is past the horizon has no events left to explain it.
