# tokevo-services/services/core/internal/domain/billing/billingcharge: tests

## backlog_test.go

E1: a failed backlog count must not publish 0

### `TestAFailedBacklogCountIsNotZero`

TestAFailedBacklogCountIsNotZero pins the money-gauge failure mode.

The three figures are published on gauges an alert reads as "money is outstanding". A query error used to leave them at their zero value, so ONE transient database failure silently RESOLVED every one of those alerts: a deployment holding a thousand undelivered resolutions reported nothing pending, nothing old and nothing dead-lettered — indistinguishable from a system that had finished its work. The alarm went quiet at exactly the moment nobody could read the queue.

Each figure is broken on its own, because they are three separate statements in production and two succeeding while the third fails is the ordinary case.

- `if got := out.OldestPending.Seconds(); got != -1 {`: The gauge is denominated in seconds, and the value an operator sees has to be unmistakably not a reading.
- `row := validRow(testNow.Add(-3 * time.Hour))`: A REAL BACKLOG behind the broken query, so a zero reading is provably a lie rather than an accurate reading of an empty queue.
- `line := logged.String()`: EVERY failed figure is logged, under a stable event name an alert rule can key on. Only PendingCount was logged before, so a failure of the other two published a sentinel with no explanation anywhere.

### `quoted`

quoted renders a JSON string token, so the assertions above can look for `"figure":"pending"` without a wall of escapes.

### `TestAllThreeFiguresAreReportedIndependently`

TestAllThreeFiguresAreReportedIndependently: one failure must not take the other two readings with it, and it must not be the only one reported.

### `TestAnInertDispatcherReportsUnknownRatherThanEmpty`

TestAnInertDispatcherReportsUnknownRatherThanEmpty.

A dispatcher with no store read nothing, so it knows nothing. A zero-valued result there hands the job loop an "empty outbox" reading to publish — the same lie by a different route.

### `TestAFailedClaimLeavesTheFiguresUnknown`

TestAFailedClaimLeavesTheFiguresUnknown: the pass aborted before observe() ran, so nothing read the backlog — and a claim that fails is exactly when the queue is most likely to be growing.

### `claimFailRepo`

claimFailRepo breaks only the claim.

### `TestAHealthyPassStillReportsRealZeroes`

TestAHealthyPassStillReportsRealZeroes guards the other direction: the sentinel must not swallow a genuine empty queue, or the alert fires forever on an idle deployment and gets muted.

## dispatcher_test.go

Fakes

memRepo models the ONE property the dispatcher's correctness rests on: the claim, and the fence on the claim. A fake that ignored claim_generation would let every fenced-out test pass by accident, which is the opposite of useful — the whole reason MarkDelivered is fenced is that a worker whose lease expired cannot prove its own send is the one that landed.

### `memRepo.failPending`

failPending, failOldest and failDLQ break the three backlog queries INDEPENDENTLY, because they are three separate statements in production and the whole point of E1 is that a failure of any one of them must not publish a figure of zero on a money gauge.

### `memRepo.ClaimBatch`

ClaimBatch bumps the claim generation, which is what makes the exclusion outlive the transaction (and what a stale worker's fenced write then fails against).

### `stubResolver`

stubResolver answers a scripted sequence, so a test can say "fail twice then succeed" without a bespoke type per case.

### `refusal`

refusal is a peer answer the transport has proved terminal.

### `TestDeliveredOnlyOnABillingSuccess`

TestDeliveredOnlyOnABillingSuccess.

The Resolver contract is "nil only on a 2xx", and the dispatcher's job is to honour it: a row marked delivered that billing did not apply leaves a hold standing or a charge untaken with a row that says otherwise.

- `out2, err := d.DispatchPending(context.Background())`: A delivered row is TERMINAL: the next pass must not send it again.

### `TestTheEnvelopeIsSentByteIdentically`

TestTheEnvelopeIsSentBYTE-IDENTICALLY, which is AT-19b/AT-I11a.

Nothing downstream re-derives a resolution at delivery time: current attempt state changes after settlement, so a re-derived envelope could silently differ from one already delivered — and ADR-0001 AZ-22a is licensed to evaluate fence precedence BEFORE payload equality only because a lower fence proves a fenced-out writer rather than an artefact of re-derivation.

- `res := &stubResolver{errs: []error{errors.New("503"), errors.New("timeout")}}`: Two failures, then success: three sends of the same stored bytes.

### `TestBackoffIsDeterministicAndCapped`

TestBackoffIsDeterministicAndCapped.

The schedule is stored on the row, so a worker computing a random delay would write a next_attempt_at another worker cannot reason about — and the operator queue's "when will this retry" column would be a guess.

### `TestAPermanentRefusalSkipsTheRetryScheduleEntirely`

TestAPermanentRefusalSkipsTheRetryScheduleEntirely.

A `noncanonical_payload` or a `capture_conflict` is a statement about the STORED envelope, and the envelope is immutable — so every retry produces the identical refusal forever. Those rows go straight to the DLQ where a human sees them, instead of consuming the backoff schedule and hiding behind a lag metric that only counts age.

### `TestATransportFailureIsNotPermanent`

TestATransportFailureIsNotPermanent is the other half, and getting it wrong the other way would dead-letter every resolution during a peer restart.

- `if stored.ClaimUntil != nil {`: The claim was RELEASED, so the next pass can pick the row up rather than waiting for the lease to expire.

### `TestTheDLQCatchesAnExhaustedRetrySchedule`

TestTheDLQCatchesAnExhaustedRetrySchedule.

MaxAttempts zero would disable the DLQ, which is NOT the safe default: a resolution that can never be delivered would then retry forever behind a lag metric — the "alert nobody looks at" failure in slow motion.

### `TestAClaimExcludesASecondWorkerUntilItExpires`

TestAClaimExcludesASecondWorkerUntilItExpires.

FOR UPDATE SKIP LOCKED alone serialises one PASS, and the pass ends when the transaction commits — so two replicas whose passes do not overlap would both pick up the same row and both send it. The claim is what makes the exclusion outlive the transaction, and it EXPIRES so a worker that dies mid-send does not park the row forever.

- `claimed, err := repo.ClaimBatch(context.Background(), "worker-A", testNow,`: Worker A claims and its send hangs (no result recorded).
- `res := &stubResolver{}`: Worker B, one second later, sees nothing.
- `b2 := NewDispatcher(repo, res, openGate{on: true}, &stubClock{at: testNow.Add(3 * time.Minute)},`: Once the claim EXPIRES, worker B takes it — and worker A's stale write is then fenced out, which is the property that keeps a dead worker from reporting a delivery it cannot prove.

### `TestAMalformedStoredEnvelopeIsParkedRatherThanSent`

TestAMalformedStoredEnvelopeIsParkedRatherThanSent.

A malformed envelope is not a transport problem and retrying it is not a recovery: the row is immutable, so every retry produces the identical refusal.

### `TestTheGateSkipsDeliveryWithoutLosingTheBacklog`

TestTheGateSkipsDeliveryWithoutLosingTheBacklog.

Settlement always writes its envelope, so a deployment that later enables billing has the complete history rather than a hole. Skipped is reported distinctly from "nothing to do" so a stuck deployment can be told from an idle one.

- `if out.Pending != 1 {`: And it is REPORTED — see TestASkippedPassStillMeasuresTheBacklog for why that is the half that matters.

### `TestASkippedPassStillMeasuresTheBacklog`

TestASkippedPassStillMeasuresTheBacklog.

The gate returning early before observe() was a defect with a specific shape: a deployment holding undeliverable money messages reported a pending count of zero and an oldest-age of zero, so the one state that most needs an alarm looked identical to an idle system.

### `TestOneBadRowDoesNotAbortThePass`

TestOneBadRowDoesNotAbortThePass.

One subject's resolution failing must not stop every other subject's from being delivered.

### `TestTheLagSLOReportsBothNumbers`

TestTheLagSLOReportsBothNumbers.

A backlog of 10 000 young rows is a throughput problem; a backlog of one row three hours old is a stuck resolution. An alert that can only see the first will not fire on the second.

- `old.NextAttemptAt = testNow.Add(time.Hour)`: Not due yet, so the pass leaves it pending — which is exactly the row an age-based alert has to see.

### `TestDeliveryEnabledWithNoResolverIsAnError`

TestDeliveryEnabledWithNoResolverIsAnError, because it is a wiring mistake with money behind it: envelopes would accumulate silently while the deployment believes it is delivering them.

- `var nilD *Dispatcher`: And a nil dispatcher is inert, because the job registers unconditionally.

### `TestASecondEnvelopeForOneAttemptIsRefused`

TestASecondEnvelopeForOneAttemptIsRefused is AT-I11 at the port.

### `TestDecodeEnvelopeRefusesAnUnknownVersion`

TestDecodeEnvelopeRefusesAnUnknownVersion.

A redrive or a disaster replay may run against a build newer than the one that stored the row, and an envelope from a version this build does not understand must be refused rather than sent with fields it would silently drop.
