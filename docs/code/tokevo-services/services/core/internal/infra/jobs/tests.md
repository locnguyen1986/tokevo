# tokevo-services/services/core/internal/infra/jobs: tests

## auth_sync_dispatcher_job_stall_test.go

end-to-end through dispatch(), the path the bots' finding lives on

### `captureLogger`

captureLogger returns a logger writing JSON lines into buf so the test can assert on what an operator would actually see.

### `TestReportStall_WarnsImmediatelyOnNewStall`

A newly stalled queue must be reported at once, with the numbers that separate a transient blip from an outage.

### `TestReportStall_ThrottlesRepeatsOfTheSameStall`

The loop ticks every few seconds; repeating the same warning every cycle would bury the signal. The same stall must stay quiet inside the window.

### `TestReportStall_ReportsWhenTheStalledEventChanges`

A stall that moves to a DIFFERENT event is new information — the previous head drained and the next one is now stuck — so it must not be throttled.

### `TestReportStall_LogsRecoveryOnceWhenTheQueueDrains`

Recovery must be stated, or an operator who saw the warning has no way to know from the log that it cleared.

### `TestReportStall_SilentWhenNeverStalled`

A queue that never stalled must stay silent — otherwise every healthy deployment logs a recovery it never needed.

### `stuckOutbox`

stuckOutbox holds one event that a failing sender can never deliver, and applies MarkRetry the way the real repository does (attempts + 1, and a next_attempt_at in the future) so cycle 2 breaks at a backed-off head.

### `TestDispatch_StuckQueueNeverLogsRecovery`

The headline regression: a permanently stuck queue driven across several ticks spanning its backoff window must warn once and NEVER claim recovery. Before the fix, ticks that broke at the backed-off head returned a nil Stalled and flapped WARN -> false "recovered" -> WARN for the whole outage.

- `for range 4 {`: Cycle 1 attempts the send and fails; cycles 2-4 break at the backed-off head without attempting anything.

### `TestDispatch_LostLockRaceDoesNotLogRecovery`

A replica that loses the dispatch-lock race attempted nothing, so it must not interpret its zero result as the queue having drained.

- `j.dispatch()`: observes and warns about the stall

### `TestDispatch_RealRecoveryIsStillLogged`

Recovery must still be reported when the queue genuinely drains, or the warning has no closing bracket.

- `outbox.event = authsync.Event{}`: The event delivers: an empty pending list is what a drained queue looks like to the dispatcher.

## auth_sync_dispatcher_job_wake_test.go

### `drainCounter`

drainCounter is an empty outbox that reports every drain on a channel.

### `TestAuthSyncDispatcherJobDrainsOnRequest`

A RequestDispatch drains the outbox between ticks: with an hour-long tick, the only way a second drain happens inside the bound is the wake.

### `TestRecorderRequestDispatchNeverBlocks`

RequestDispatch never blocks, even with nobody listening and a hint pending.

## billing_jobs_test.go

### `countStub`

countStub is a ProtocolMismatchCounter whose value a test moves.

### `TestReaperJob_ReportsProtocolMismatchesAsADelta`

TestReaperJob_ReportsProtocolMismatchesAsADelta pins the two properties that make this line worth having.

A rising count means billing is answering outside ADR-0001, and every one of those answers was failed closed with its obligation still owed — a hold not released, or an alarm not raised. A peer whose codes have drifted does not heal itself, so an operator has to keep being told. But re-announcing a monotonic total every interval for the life of the process turns that into noise nobody reads, so the line reports the change since the previous sweep and goes quiet when the peer recovers.

- `job.reportProtocolMismatches()`: Nothing wrong yet: silence.
- `logged.Reset()`: Unchanged: the peer is no longer answering wrongly, so the line stops.
- `stub.n = 5`: Rising again: reported as the DELTA, with the total for context.

### `TestReaperJob_ToleratesNoCounter`

TestReaperJob_ToleratesNoCounter: the reaper runs in deployments where billing is DISABLED and there is no client to read, so a nil counter has to be a working configuration rather than a panic on the first tick.

- `job.sweep()`: And a sweep with no reaper is a no-op rather than a nil dereference.

### `pendingStub`

pendingStub is a PendingWorkCounter with a fixed answer.

### `TestPendingWorkDecision_RecoveryCannotBeDisabledWhileItIsOwed`

TestPendingWorkDecision_RecoveryCannotBeDisabledWhileItIsOwed is the money-safety guard on the default-off flag.

Disabling PRODUCTION is a legitimate operator choice. Disabling RECOVERY is not, and one flag governs both — so a deployment that once ran with billing on and restarts with the flag off would abandon every nonterminal attempt, and for the CREDIT_AUTHORIZED ones that means a hold nothing left running will release.

### `TestAwaitWork_ReturnsImmediatelyWhenWorkExists`

TestAwaitWork_ReturnsImmediatelyWhenWorkExists covers the fast path: the watcher must not wait out a tick before starting a loop that is already owed.

### `TestAwaitWork_ShutdownBeatsPendingWork`

TestAwaitWork_ShutdownBeatsPendingWork covers the cheap half: a watcher that already knows the process is stopping must not start a pass.

It is NOT the shutdown guarantee — see TestStop_CancelsThePassContext for that. Any check-then-act leaves a window in which Stop() lands after the check and before run() begins its first sweep.

### `TestStop_CancelsThePassContext`

TestStop_CancelsThePassContext is the shutdown guarantee.

run() performs its first sweep or drain BEFORE it ever selects on the stop channel, and each pass uses its own 60s timeout. So a pass that wins the race to start after Stop() would hold shutdown open for a minute if its context were rooted at context.Background(). Rooting it at a context Stop() cancels closes the race instead of narrowing it: the pass sees an already-cancelled context whichever order the goroutines ran in.

- `ctx, cancel := context.WithTimeout(j.jobContext(), time.Minute)`: A pass started after Stop gets an already-dead context.
- `var reaper BillingAdmissionReaperJob`: Guards the nil-ctx fallback: existing tests construct jobs by hand.

### `TestAwaitWork_StopsOnShutdown`

TestAwaitWork_StopsOnShutdown pins that an idle watcher does not outlive the process — the goroutine must exit when Stop closes the channel, or a shutdown would hang on it.

### `TestAwaitWork_NoProbeDoesNotSpin`

TestAwaitWork_NoProbeDoesNotSpin: with no way to detect work there is nothing to watch for, so the watcher must return rather than tick forever.

### `TestStart_DisabledJobsDoNotLoopImmediately`

TestStart_DisabledJobsDoNotLoopImmediately pins that the decision is wired into Start for both jobs, not merely available as a helper.

- `require.Eventually(t, func() bool {`: Give the watcher goroutines a moment to log their idle line.
- `reaper.Stop()`: Stop must stay safe on a job whose loop never started, and must release the watcher goroutines.

### `syncBuffer`

syncBuffer is a bytes.Buffer safe for the watcher goroutine to write while the test reads.

### `TestLifecycleDispatcherCatchesUpAndWakes`

The job catches up once at start, delivers when a fact asks for it, and does not search for missed organizations each time.

## billing_settlement_jobs_test.go

E3: the three settlement loops run inside the process serving traffic

An unrecovered panic in a goroutine kills the PROCESS, and core is answering gateway requests in the same one. So one malformed attempt row, one nil envelope field, one decimal that overflows, and every in-flight customer request dies — because a settlement loop touched a bad row. The sibling loops in this package (BillingAdmissionReaperJob, BillingLifecycleDispatcherJob, OrgProvisioningDriverJob) have been wrapped against exactly that for releases. The three that move money were the three without it.

Skipping one pass is strictly better: the work is durable, the claim expires, and the next tick retries. What is NOT acceptable is skipping it silently, so each test below asserts three things — it survived, it was COUNTED on a metric, and it was logged at error level with the panic value and a stack.

Stubs that panic on first touch

Each embeds its port as a NIL interface, so the one method the pass reaches is the only one that needs writing and any other call would fail loudly rather than quietly returning a zero value.

### `panicSink`

panicSink is a SettlementMetrics that records which loops reported a panic.

### `panickingGate`

panickingGate is the charge dispatcher's first call.

### `panickingAttempts`

panickingAttempts is the finalizer's first data access.

### `panickingReconcileRepo`

panickingReconcileRepo is the reconciler's first data access.

### `erroringReconcileRepo`

erroringReconcileRepo fails the reconciler's first read, the way a database outage does.

### `reconcileSink`

reconcileSink records the reconciler's two gauges.

### `TestTheChargeDispatcherSurvivesAPanickingPass`

TestTheChargeDispatcherSurvivesAPanickingPass.

Every undelivered envelope is a customer's hold still standing. A dispatcher loop that dies takes the whole core process with it; one that dies silently leaves the holds standing with a healthy-looking /metrics.

- `job.dispatch()`: Called directly: if dispatch() re-panics, this test binary dies — which is exactly the production failure being pinned.

### `TestTheFinalizerSurvivesAPanickingPass`

TestTheFinalizerSurvivesAPanickingPass. Every UNCERTAIN attempt this loop fails to sweep is a customer's credit held on the billing side (AT-11).

### `TestTheReconcilerSurvivesAPanickingPass`

TestTheReconcilerSurvivesAPanickingPass. The reconciler is the only one of the three that writes nothing, so a panic here costs no money directly — it costs the process, and with it every request core was serving.

### `TestTheBreakerWorkDrainHasItsOwnGuard`

TestTheBreakerWorkDrainHasItsOwnGuard.

The drain shares the finalizer's loop and already has its OWN deadline, for a reason the file states: the settlements behind it are somebody else's held credit and must not queue behind somebody's unreachable breaker store. The same argument applies to a panic — a single guard on sweep() would recover it and still skip every abandoned authorization that pass was going to release.

### `assertPanicObserved`

assertPanicObserved is the three-part contract every recovered panic owes: counted, logged at error level with its value, and located by a stack.

- `if !strings.Contains(logged, "billing_settlement_jobs.go") {`: A `"stack"` KEY proves nothing — an empty string would satisfy it. The stack has to actually locate the panic, so it must name this job's file.

### `TestASettlementLoopSurvivesRepeatedPanics`

TestASettlementLoopSurvivesRepeatedPanics is the half a single pass cannot show: the TICKER keeps firing. A recover that contained the panic but left the goroutine dead would satisfy every assertion above and still leave settlement delivery stopped for the life of the process.

### `TestSettlementJobsStopCancelsThePassContext`

TestSettlementJobsStopCancelsThePassContext is the shutdown guarantee, and the three settlement loops did not have it.

run() performs its first pass BEFORE it ever selects on the stop channel, and each pass carried its own timeout rooted at context.Background() — up to five minutes for the finalizer. So a pass that won the race to start after Stop() held shutdown open for its whole budget, and Stop() could not cancel it at all. Adding another stop-channel check before run() only narrows that window; rooting each pass at a context Stop() cancels closes it, whichever order the goroutines happened to run in.

- `ctx, cancel := context.WithTimeout(j.jobContext(), time.Minute)`: A pass that begins after Stop gets an already-dead context rather than running out its 60s timeout.
- `j := NewBillingSettlementReconcilerJob(nil, nil, false, 0, testJobLogger())`: The job is wired unconditionally so a misconfigured deployment gets a log line rather than silence, which means Stop() runs for a job whose Start declined. Leaking the context there leaks the cancel func with it.
- `j.Stop()`: idempotent: runJob's defer plus an explicit stop
- `var dispatcher BillingChargeDispatcherJob`: Guards the nil-ctx fallback: tests elsewhere construct jobs by hand.

### `TestAnUnknownDLQDepthDoesNotBecomeAFalsePage`

TestAnUnknownDLQDepthDoesNotBecomeAFalsePage.

The dead-letter depth is `billingcharge.UnknownCount` (-1) when its count query fails — the sentinel exists so a failed read is never published as a figure. The delta check that announces GROWTH in the queue must therefore leave both the comparison and the tracker alone: a sentinel that lands in `lastDLQ` makes the next healthy pass, even at a real depth of zero, satisfy `0 > -1` and page "undeliverable billing resolutions are accumulating" with a fabricated arrival that never happened. One transient query failure would otherwise produce an alert that outlives it, on the loop whose whole purpose is to tell an operator that customers' holds are stuck.

- `job.reportDLQ(0)`: THE POINT: the next honest reading of zero must be silent.
- `job.lastDLQ = 4`: a depth the loop has already announced
- `job.reportDLQ(4)`: the SAME standing depth, re-read successfully
- `job.reportDLQ(5)`: And real growth still pages, so the tracker was not simply frozen.

### `lagSink`

lagSink records the last outbox-lag figures a job published.

### `TestAFailedDispatchCyclePublishesTheUnknownSentinel`

TestAFailedDispatchCyclePublishesTheUnknownSentinel — the gauges used to be left alone when the cycle failed, so an outage froze them at the last healthy reading and every money-is-outstanding alert stayed green for its duration. A failed cycle now publishes the sentinel the documentation already promises.

- `if !job.reportOutboxLag(billingcharge.DispatchResult{Pending: 3, OldestPending: time.Minute, DLQDepth: 1}, ...`: And a healthy cycle publishes what it read.

### `TestAPanickingDispatchCyclePublishesTheUnknownSentinel`

TestAPanickingDispatchCyclePublishesTheUnknownSentinel — the other exit.

The error return was fixed to publish the sentinel; a pass that PANICS inside DispatchPending never reaches that code. Recovery alone counts and logs, and leaves the gauges at the previous pass's figures — so a dispatcher crash-looping on one poisoned outbox row would report the backlog it had before the row arrived, for as long as the row stays. The recovery has to mark the backlog unmeasured too.

- `idle := &lagSink{}`: A disabled deployment (no dispatcher) publishes NOTHING — it has no outbox to be unsure about, and a sentinel there would page on every scrape forever.

### `finalizerSink`

finalizerSink records the finalizer loop's two gauges.

### `erroringAttempts`

erroringAttempts fails the finalizer's first read, the way a database outage does.

### `erroringBreakerWork`

erroringBreakerWork is a breaker store that cannot be read; `depthOnly` keeps the drain healthy so only the depth query fails.

### `TestTheFinalizerGaugesDoNotFreezeDuringAnOutage`

TestTheFinalizerGaugesDoNotFreezeDuringAnOutage extends the outbox fix to the finalizer's two gauges. Both used to be written only on a HEALTHY pass, so a database outage froze `tokevo_billing_attempts_uncertain` — AT-11's open alert as a number — and `tokevo_billing_breaker_work_pending` at whatever the last good pass read, for the whole outage. Every exit that did not measure must publish the sentinel: the error return, and the panic the recovery absorbs.

- `sink := &finalizerSink{}`: No finalizer and no settler: there is nothing to be unsure about, and a standing sentinel would page on every scrape.

### `TestTheReconcilerGaugesDoNotFreezeDuringAnOutage`

TestTheReconcilerGaugesDoNotFreezeDuringAnOutage extends the outbox and finalizer fix to the reconciler's two gauges. check() returned on a failed Check without writing them, and the panic recovery only counted, so during a reconciler outage `tokevo_billing_reconcile_inconsistent` and `_undelivered` held the last clean reading — "no backlog" — for as long as the outage lasted. Every exit that did not measure publishes the sentinel.

### `recordingBreakerWork`

recordingBreakerWork counts the drain's claims and owes nothing, so a pass can prove the drain RAN without a panic standing in for the evidence.

### `TestASettlerWithoutAFinalizerStillDrainsBreakerWork`

TestASettlerWithoutAFinalizerStillDrainsBreakerWork: sweep() returned on `j.finalizer == nil` BEFORE calling drainBreakerWork(), so a deployment wired with a settler and no finalizer never discharged an owed trip: every failed provider interaction's breaker work sat in the table forever, and nothing said so.

## billing_uncertain_alert_test.go

### `captureLine`

captureLine runs one log call and returns the single JSON record it wrote.

### `TestUncertainBacklogRaisesExactlyOneAlert`

TestUncertainBacklogRaisesExactlyOneAlert pins the division of labour between the two jobs that observe the same standing UNCERTAIN count: the settlement finalizer raises the AT-11 open alert at error level, and the admission reaper reports the same fact at warn instead of raising a second one. Two error lines per tick for one condition is what made core's error log unreadable in staging.

- `for name, line := range map[string]map[string]any{"reaper": seen, "finalizer": alert} {`: Both still name the condition, so a search for it finds either pass.

### `TestUncertainAlertsDoNotClaimTheFinalizerIsMissing`

TestUncertainAlertsDoNotClaimTheFinalizerIsMissing: the reaper's old text asserted "no finalizer exists until PR C2, so these require operator attention" long after the finalizer shipped and began deferring exactly these rows. An alert that repeats a falsehood about the system's own state stops being read.

### `TestUncertainAlertCarriesTheCountsThatSeparateTheCauses`

TestUncertainAlertCarriesTheCountsThatSeparateTheCauses: the backlog count alone cannot tell a protocol that is working from one that is stuck, so the alert reports what the pass deferred alongside it.

## org_provisioning_driver_job_test.go

### `panickingIntentClient`

panickingIntentClient stands in for the one malformed intent that takes a cycle down. The driver calls List first, so the panic happens inside RunOnce with nothing else mocked out.

### `stubProvisioner`

stubProvisioner exists only so Driver.Configured() is true; it is never reached, because List panics first.

### `syncWriter`

syncWriter makes a bytes.Buffer safe to read while the drive loop writes.

### `TestDriveRecoversLogsAndCountsAPanic`

TestDriveRecoversLogsAndCountsAPanic.

The loop runs in its own goroutine, and a panic in a goroutine cannot be recovered by anyone else — it takes the WHOLE CORE PROCESS down, including the traffic core is serving, because one provisioning intent was malformed. Skipping a 15-second cycle is strictly better, and the intent is still there next tick so nothing is dropped.

The recovery must not be a bare `recover()` either. A loop that panics every cycle is a total outage of provisioning wearing the costume of a healthy process, so the assertions below are three: it survived, it was COUNTED, and it was LOGGED at error level with the panic value and a stack.

- `job.drive()`: Called directly: if drive() re-panics, this test binary dies, which is exactly the production failure being pinned.
- `if !strings.Contains(logged, "org_provisioning_driver_job.go") {`: A `"stack"` KEY proves nothing — an empty string would satisfy it. The stack has to actually locate the panic, so it must name this job's file.

### `TestTheLoopSurvivesRepeatedPanics`

TestTheLoopSurvivesRepeatedPanics is the half a single drive() call cannot show: the TICKER keeps firing. A recover that contained the panic but left the goroutine dead would pass the test above and still leave provisioning silently stopped for the life of the process.

### `TestDisabledJobNeverStartsAndStopsCleanly`

TestDisabledJobNeverStartsAndStopsCleanly. The job is wired unconditionally so a misconfigured deployment gets a log line rather than silence, which means Stop() runs (via runJob's defer) for a job whose Start declined. A close of an already-closed channel there would panic the whole process at shutdown.

- `job.Stop()`: idempotent: runJob's defer plus an explicit stop

### `TestEnabledButUnconfiguredJobDoesNotStart`

TestEnabledButUnconfiguredJobDoesNotStart: an operator asked for provisioning and the client is unwired. The job must refuse to loop (every cycle would fail) while still being stoppable.

### `TestJobIntervalFallsBackToADefault`

- `if job.interval >= 15*time.Minute {`: PP-5's deadline is 15 minutes; a poll period near it would spend the whole budget on latency.

### `listCounter`

listCounter reports every cycle: the driver lists intents first.

### `TestOrgProvisioningDriverJobRunsWhenSomeoneWaits`

With an hour-long tick, only the wake can run a second cycle in the bound.

## response_route_reaper_job_test.go

### `slowRoutes.Prune`

- `<-ctx.Done()`: a "slow" delete that only ends when the context does

### `TestResponseRouteReaper_StopCancelsAndWaits`

TestResponseRouteReaper_StopCancelsAndWaits: Stop must not return while a sweep is still running against the database.

### `TestResponseRouteReaper_RetentionIsBounded`

TestResponseRouteReaper_RetentionIsBounded: a huge configured window cannot overflow into a negative retention that would prune every row.
