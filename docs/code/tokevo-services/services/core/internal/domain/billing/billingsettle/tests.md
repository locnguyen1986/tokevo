# tokevo-services/services/core/internal/domain/billing/billingsettle: tests

## fakes_test.go

Fakes

They are IN-MEMORY AND TRANSACTIONAL, which is the property the kill matrix needs. AT-17's claim is "no partial settlement is observable", and a set of fakes that committed each write independently could not distinguish a settler that respects the transaction from one that does not — every crash point would leave debris and the test would pass for the wrong reason.

So `memUOW` snapshots every store on entry and RESTORES the snapshot on failure. A crash injected at any point inside Settle therefore has to leave the stores exactly as they were, and that is what the kill-matrix test asserts.

The unit of work

### `errBoom`

errBoom is the injected failure. It is a distinct sentinel so a test can tell the crash it caused from one the code produced.

### `memStores`

memStores is everything one settlement writes, snapshot-able as a unit.

### `memStores.failAt`

failAt names the port that should fail, so the kill matrix can drive one crash point per run without a bespoke fake per point.

### `memStores.snapshot`

snapshot copies every store. Cheap at test sizes and exact, which is what matters: the rollback must restore the state a reader would have seen.

### `memStores.fail`

fail reports whether this port is the injected crash point, and consumes it so a retry in the same test proceeds.

### `memAttempts.Apply`

Apply reproduces the repository's own three-way answer, which is the part the settler's correctness rests on: a fence mismatch is ErrFenceLost (the holder must not retry, AT-24), a state mismatch is ErrStateConflict, and a row already at the target is OutcomeAlreadyAtTarget.

### `memAttempts.ListFinalizable`

ListFinalizable mirrors the real query INCLUDING its staleness predicate. That matters more than the state filter: a fake that returned every lease-free PROVIDER_ACCEPTED row would let the fencing tests pass while the production query raced every live streaming request.

- `continue`: Its request may still be running.

### `memAttempts.CountUnfinished`

CountUnfinished counts what has not reached a terminal state, derived from the held attempts for the reason CountUncertain is: settlement's tests assert the backlog a pass leaves behind, and a stubbed zero would satisfy that without measuring anything.

### `memAttempts.ClaimForCompensation`

The rest of the port is the compensation half, which settlement never calls.

### `memUOW.Within`

Within snapshots on entry and restores on failure, so a settlement that fails part-way is not observable — which is the AT-17 property under test.

### `memBreakerWork`

memBreakerWork is the durable owed-trip queue, modelled with the one property the settler's correctness rests on: Enqueue is idempotent on (execution_id, child_seq), so a retried settlement owes one trip rather than two.

### `billableAttempt`

billableAttempt is a CREDIT_AUTHORIZED attempt at PROVIDER_ACCEPTED holding the ceiling `authorized`, i.e. the ordinary shape a live handler settles.

ITS stale_after IS IN THE FUTURE, because that is what a live request's row looks like: MarkDispatching writes `now + max_request_duration + clock_skew`. The finalizer must NOT be able to claim it — see abandon() for the rows that are its business.

### `shadowAttempt`

shadowAttempt is the AT-4 counterfactual shape: no charge event, no ceiling.

### `abandon`

abandon makes an attempt the FINALIZER's business: its request cannot still be running, because stale_after has passed.

It is a separate step from creating the attempt on purpose. Every finalizer test has to say which rows are abandoned, so a test that forgot would fail rather than silently exercising the race that used to exist.

### `observedCost`

observedCost is the ordinary "the provider reported usage and we rated it" shape.

### `ptrTime`

ptrTime is the pointer-to-time helper the attempt's optional timestamps need.

## finalizer_test.go

### `stubEvidence`

stubEvidence is a ProviderEvidence whose three answers are the three cases AT-26 distinguishes: not queryable, queryable-and-found, queryable-and-absent.

### `annotatedChild`

annotatedChild attaches a provider child carrying the usage the provider reported. It is the fallback evidence AT-26 permits: the record was committed before the outbound call and annotated afterwards.

### `TestTheFinalizerAndALiveHandlerCannotBothSettle`

TestTheFinalizerAndALiveHandlerCannotBothSettle is AT-23/AT-24 and the single most important property of the fence.

The finalizer claims a strictly higher token; the handler still holds the one it read at admission. Exactly one of them commits, the loser writes NOTHING, and the winner's envelope is the only one — so billing is told once.

- `handlerCopy := *a`: The handler's own copy of the row, read before the finalizer touched it.
- `_, err = testSettler(s).Settle(context.Background(), SettleRequest{`: The handler now finishes and tries to settle under its stale token.
- `fin := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow})`: The finalizer sweeps afterwards. A SETTLED attempt is terminal, so it is not even a candidate — which is what keeps a settled charge from being touched.

### `TestALiveRequestIsNotTheFinalizersBusiness`

TestALiveRequestIsNotTheFinalizersBusiness is the regression test for the worst defect this package had.

PROVIDER_ACCEPTED is the NORMAL state of a live streaming request between the provider's first byte and the settlement at the end of the response, and it holds no settlement lease — so a candidate query that filtered only on the lease returned every in-flight request in the fleet. The finalizer, running every 30 seconds, would claim their fences; the handler that actually watched the generation would be fenced out and its evidence discarded; and the settlement would be made from the child record's partial figures or released as EXPOSURE_ONLY platform loss when there was none. On every long request.

`stale_after` is the bound that makes it a finalizer rather than a race: MarkDispatching writes `now + max_request_duration + clock_skew`, and past it a request cannot legitimately still be running.

- `live := billableAttempt(s, "2.000000000000")`: A live request: PROVIDER_ACCEPTED, no lease, stale_after in the future.
- `stale := abandon(s, billableAttempt(s, "2.000000000000"))`: And one that really is abandoned, so the pass is not trivially empty.
- `later := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(12 * time.Minute)})`: Past its stale_after the live one becomes the finalizer's business, because by then its request cannot still be running.

### `TestALiveLeaseExcludesASecondFinalizer`

TestALiveLeaseExcludesASecondFinalizer.

The lease is what makes two finalizer pods not duplicate work. It is not a correctness requirement — ClaimFence would refuse anyway — but a pass that returned rows the claim rejects would look like a batch of failures.

- `a.EvidenceWindowUntil = ptrTime(testNow.Add(time.Hour))`: No evidence anywhere and the window still open, so the first pass DEFERS and leaves its lease in place.
- `third := testFinalizer(s, providers, &stubEvidence{}, &fixedClock{at: testNow.Add(2 * time.Minute)})`: Once the lease EXPIRES the work becomes claimable again, or a crashed finalizer would park an attempt forever.

### `TestTheFinalizerPrefersAuthoritativeEvidence`

TestTheFinalizerPrefersAuthoritativeEvidence is AT-26's ordering, asserted as an ordering rather than as "it used something".

- `if res.Kind != billingcontract.ResolutionCapture {`: A provider that has a lookup surface and does not recognise the request is making a POSITIVE statement: it never billed us. That is the one path that legitimately produces a zero-cost capture rather than a release.
- `if got := s.usage[a.ExecutionID].Source; got != "settlement_finalizer" {`: AT-26 requires the FALLBACK to be recorded, not merely permitted. The evidence kind on a CAPTURE is unspecified per AZ-6b, so what records the fallback is the release reason on the settlement — asserted below via the usage row's source, which is the operator-visible half.
- `if got := s.usage[a.ExecutionID]; got.UserID != 7 || got.Model != "gpt-5" ||`: And the row is ATTRIBUTABLE, which is the whole reason the attempt carries the analytics identity: a row with user 0 and an empty model would poison three trigger-maintained rollups that cannot be recomputed.

### `TestNoEvidenceInsideTheWindowIsDeferredRatherThanAbsorbed`

TestNoEvidenceInsideTheWindowIsDeferredRatherThanAbsorbed.

Settling now would turn every transient provider outage into a wave of platform-absorbed releases, which is AT-34's window existing for no reason. The row stays UNCERTAIN and keeps alarming, which is what AT-11 asks for.

- `if out.Backlog != 1 {`: AT-11 makes the backlog an open alert rather than a gauge somebody may consult.

### `TestTheEvidenceWindowExpiryIsAnAuditedRelease`

TestTheEvidenceWindowExpiryIsAnAuditedRelease is AT-36.

It is the one place the platform deliberately eats an unknown rather than hold a customer's credit indefinitely, and the conservative direction is the customer's: nobody is charged for a generation nobody can evidence.

- `if _, ok := s.envelopes[a.ExecutionID]; !ok {`: The customer is UNBLOCKED: the envelope that releases the hold exists and is queued, which is the half that actually gives the credit back.

### `TestANilEvidenceWindowIsNotTreatedAsExpired`

TestANilEvidenceWindowIsNotTreatedAsExpired.

The window is written on the DISPATCHING edge, so a nil one on a post-dispatch row should not happen — and if it does, the absence of a deadline is not evidence that time has run out. Treating it as expired would release holds for LIVE requests, which is a revenue leak dressed as a cleanup.

### `TestOneResolutionForAnUncertainAttemptAcrossManyPasses`

TestOneResolutionForAnUncertainAttemptAcrossManyPasses is AT-34's "resolves exactly once", driven the way it would actually break: repeated passes.

### `TestOneFailingAttemptDoesNotAbortThePass`

TestOneFailingAttemptDoesNotAbortThePass.

One attempt whose provider is unreachable must not stop every other attempt's hold from being released.

### `TestTheServingChildIsTheLastOne`

TestTheServingChildIsTheLastOne is AT-13 plus AT-39's fallback row.

A fallback appends a second child, and the provider that actually served the request is the later one. Attributing the settlement to the first would name a provider that may have been perfectly healthy — and the AZ-29 breaker is keyed on that name.

- `failed := &billingattempt.ProviderAttempt{`: The primary failed with no figure; the fallback served and reported one.
- `res, ok := s.resolutions[a.ExecutionID]`: The usage row keeps the attempt's admission-time provider label, which is analytics. The MONEY side is what has to name the serving interaction, and the resolution's pricing version is where that is visible without a breaker trip.
- `if res.PricingVersion == "" {`: The fallback child carries its own pricing version (annotatedChild writes "pv1", and the attempt's is "pv1" too, so this asserts the plumbing rather than a difference) — the sharper assertion is the breaker key, below.
- `s2 := newStores()`: AND THE BREAKER KEY. A capped capture on the same attempt must name the FALLBACK's provider and the FALLBACK's pricing version, or a mispriced fallback takes the primary's healthy route offline (AT-13, AZ-29).

### `ptrDecimal`

ptrDecimal is the pointer-to-decimal helper a provider child's rated figure needs.

### `TestSweepWithNothingToDoIsCheap`

TestSweepWithNothingToDoIsCheap guards the inert case: every deployment starts these loops, and a deployment where nothing settles must not pay for it.

- `var nilFin *Finalizer`: And a nil finalizer is safe, because the job registers unconditionally.

### `TestAFailedProviderTripsItsOwnBreaker`

TestAFailedProviderTripsItsOwnBreaker is AT-14's safety half.

A provider that failed AFTER doing work still cost the platform money. Its cost is not in the settlement's rated figure — that figure is the serving child's, and the ADR-0001 envelope has room for exactly one — so the LEDGER half of AT-14 is a cross-module gap. The breaker half is not: without it, the AZ-29 breaker is armed only for whichever provider happened to rescue the request, so a primary that keeps failing expensively accumulates unbounded platform loss with nothing to stop it serving.

- `failedPrimary := &billingattempt.ProviderAttempt{`: The primary did expensive work and then failed; the fallback served cheaply and stayed WITHIN the hold, so the settlement itself owes no trip.
- `if !res.Money.CustomerCharge.Equal(decimal.RequireFromString("0.5")) {`: The CUSTOMER pays for what served them and no more: the failed primary's cost is platform loss, not a debit.
- `if len(s.breakerWork) != 1 {`: THE TRIP IS OWED AS DURABLE WORK, not attempted inline. Neither the customer's authorization nor the settle transaction depends on the breaker store being reachable — see billingsettle.BreakerWork for the two shapes that came before.
- `drained, failed, err := testSettler(s).DrainBreakerWork(context.Background(), 10)`: The DRAIN discharges it, naming the failed interaction's own triple.
- `drained, _, err = testSettler(s).DrainBreakerWork(context.Background(), 10)`: AND A SECOND DRAIN DOES NOTHING, because the work is closed. Re-tripping would be harmless (the breaker is idempotent on the triple) and re-doing it forever would not be.

### `TestABreakerStoreOutageDoesNotHoldTheCustomersCredit`

TestABreakerStoreOutageDoesNotHoldTheCustomersCredit is the liveness property the durable work exists for.

An earlier version tripped inside the settle transaction, which made the customer's authorization the retry lease for somebody else's route protection: while the breaker write kept failing, the route kept serving ANYWAY — the trip was not landing either way — so holding their credit bought no safety and could hold it indefinitely, because a permanent constraint error never converges.

- `if _, ok := s.resolutions[a.ExecutionID]; !ok {`: THE SETTLEMENT COMMITTED. The customer's hold is resolved and their usage-limit reservation is finalized, whatever the breaker store is doing.
- `s.failAt = "breaker.Trip"`: The breaker store is down. The drain reports the failure and RETAINS the work.
- `drained, failed, err = testSettler(s).DrainBreakerWork(context.Background(), 10)`: And the next pass discharges it once the store is back.

### `TestTheOwedTripSurvivesARetriedSettlement`

TestTheOwedTripSurvivesARetriedSettlement.

Enqueue is idempotent on (execution_id, child_seq): one failed interaction owes ONE trip however many times the settlement is attempted, or a crash-retry would trip the same route twice and reset a backoff the drain had already advanced.

- `s.failAt = "outbox.Append"`: The first attempt crashes on the outbox append, so nothing commits.
- `if _, err := settler.Settle(context.Background(), req); err != nil {`: The retry commits, and records the trip once.

### `hangingBreaker`

hangingBreaker never answers. It is the failure the error-returning fake could not express: a store that accepts the call and then holds it until the deadline.

### `ctxAwareWork`

ctxAwareWork is memBreakerWork with the one property the real repository has and the fake did not: a write on a finished context FAILS. Without it a test cannot tell a deferral written on a live context from one written on the context the trip just exhausted — which is exactly the bug.

### `TestAHungBreakerStoreCannotStarveTheSweepBehindIt`

TestAHungBreakerStoreCannotStarveTheSweepBehindIt.

The drain shares the finalizer's loop, and for one release it shared its deadline too. A single Trip that blocked until that deadline left the settlement sweep with an already-expired context AND lost the deferral that would have backed the row off — so the row stayed immediately due and every later pass repeated the stall, holding other customers' abandoned authorizations behind somebody else's route protection.

Two properties, and the second is the one that makes the first survive a restart: the pass RETURNS, and the failure is RECORDED.

- `if len(s.breakerDeferred) != 1 {`: THE DEFERRAL LANDED even though the trip consumed the caller's deadline. Written on the caller's context it would have been dropped, leaving the row immediately due and the next pass repeating the same stall.

### `TestAFailedProviderUnderTheHoldTripsNothing`

TestAFailedProviderUnderTheHoldTripsNothing, because the breaker exists to stop a MISPRICED route and an interaction that stayed inside the ceiling is not evidence of one. Tripping here would take a healthy provider offline every time it timed out.

### `TestAFailedChildWithNoEvidencedCostTripsNothing`

TestAFailedChildWithNoEvidencedCostTripsNothing is AT-28l once more: not knowing what an interaction cost is not the same as it having cost nothing, and neither is an overage.

## metrics_test.go

E2: a downgraded CAPTURE must be observable

The defect these tests pin is not an incorrect record. `plan()`'s downgrade is right, the resolution row is well-formed, and the reconciler calls it consistent — because it IS consistent. What was missing is any signal that it happened, so a bug that downgraded EVERY capture (this branch fixed one) ran unnoticed until somebody drove a browser at a real stack.

The counters are package-level collectors, so every assertion below is a DELTA across the call under test. Reading absolute values would couple these tests to whatever else in the package happened to settle first.

### `counterSnapshot`

counterSnapshot reads the settlement collectors into a flat map keyed `name{label=value,...}`.

It registers them in a THROWAWAY registry rather than reaching for the process-wide one: a collector may belong to several registries, the package deliberately does not use the global registerer, and a test that gathered from the live registry would depend on bootstrap having run.

### `delta`

delta is the increase in one series across a snapshot pair. A series absent from both reads as zero, which is what "nothing was emitted" means.

### `settlementKey`

settlementKey spells the label set the same way the production code does, so a renamed label breaks the test rather than silently reading zero.

### `loggingSettler`

loggingSettler mirrors testSettler with a capturable logger, because the downgrade WARNING is half of what E2 delivers: the counter says how often, and the line says on which route, provider and outcome.

### `keysOf`

keysOf names the series a gather saw, so a failing assertion says what WAS emitted rather than only what was not.

### `TestADowngradedCaptureIsCountedAndLogged`

TestADowngradedCaptureIsCountedAndLogged.

Under AT-39 a downgrade is the system stating it could not prove a charge. The customer is not debited and the ceiling is booked as platform exposure — so every one of these is revenue given up, and the ONLY places the fact existed before this were a boolean local to plan() and a 64-character text column.

- `if res.Resolution.Kind != billingcontract.ResolutionRelease {`: The settlement itself is unchanged — this is telemetry, not a behaviour change.
- `key := settlementKey(`: THE COUNTER CARRIES downgraded=true AND THE EVIDENCE KIND. Without the evidence label a downgrade cannot be told from a release the caller asked for, and `absent` versus `partial` is the difference between "the provider reported nothing" and "we saw some of it and could not rate it".
- `plain := settlementKey(`: And it is NOT counted as an ordinary release, or the downgrade ratio an alert reads would be diluted by every legitimate refusal.
- `if got := delta(before, after, chargeSeries); got != 0 {`: Nothing was captured, so the charge total must not move. A downgrade that still incremented the revenue series would hide itself in the one number meant to catch it.
- `line := logged.String()`: The log line, at Warn, under a stable event name, naming where to look.

### `TestALawfulDowngradeIsCountedButNotWarned`

TestALawfulDowngradeIsCountedButNotWarned.

A0 now settles on client disconnect, and `client_disconnect` carries `Chargeable: true` — so a dropped stream whose final usage frame never arrived downgrades exactly like the shipped bug did. It is NOT the same thing: AT-21 settles independently of client delivery, so a downgrade here is the policy working, and it is routine production traffic.

Two consequences this test pins. The counter still counts it, because the `outcome` label is what lets an alert scope itself to the suspicious case. And the line drops to Info, because warning on every cancelled stream is how the provider_success downgrades that DO matter get buried — this codebase's own rule, stated for the deposit grace window: an alert that fires on the normal case is an alert that gets muted.

- `key := settlementKey(`: COUNTED, and separated by the outcome label. Without the label the downgrade ratio would be dominated by cancelled streams.
- `line := logged.String()`: LOGGED, under the same event name, at Info.

### `TestOnlyAnUnevidencedSuccessIsTreatedAsSuspicious`

TestOnlyAnUnevidencedSuccessIsTreatedAsSuspicious pins the other half of the classification: the outcome where there is no benign story must NOT be exempted along with its neighbours, or the anomaly alert has nothing left to fire on.

- `for _, o := range []Outcome{`: The outcomes that cannot downgrade at all (their policy row is not chargeable) must not be silently classified as expected either — a future row change would then arrive pre-exempted.

### `TestAnEvidencedCaptureCountsTheChargeAndDoesNotWarn`

TestAnEvidencedCaptureCountsTheChargeAndDoesNotWarn is the control.

If the downgrade series moved on a healthy capture the alert would be noise, and if the charge series did NOT move a revenue collapse would be undetectable.

- `key := settlementKey(`: A CAPTURE states no evidence (AT-19c), so the recorded kind is the unspecified zero value — rendered as a word rather than as an empty label, which every query language shows as a blank.

### `TestARolledBackSettlementEmitsNothing`

TestARolledBackSettlementEmitsNothing is the reason the hook is after the commit and not inside it.

A counter lives in process memory and a transaction does not, so an increment written inside the settle transaction SURVIVES the rollback — leaving a series claiming money moved that no row anywhere supports. Reconciling the metric against the database then finds a discrepancy that is entirely an artefact of the metric, which is worse than having no metric at all: it spends the credibility of the one number an operator has.

- `for _, failAt := range []string{`: Every write inside the transaction, one per run. The outbox append is the LAST one before the commit, so it is the case where the most work had already succeeded — and the one an "increment as we go" implementation would get wrong.

### `TestAnAlreadySettledAttemptEmitsNothing`

TestAnAlreadySettledAttemptEmitsNothing.

The idempotent-success path answers with the STORED resolution: nothing was settled by this call. Counting it would inflate every series by however many times a handler retried, which is precisely the shape of a metric that cannot be reconciled against the table.

### `TestASettlementRefusedBeforeTheTransactionEmitsNothing`

TestASettlementRefusedBeforeTheTransactionEmitsNothing: `plan()` runs outside the transaction and can refuse. Reporting from there would announce a settlement that never opened a transaction, let alone committed.

- `zero := decimal.Zero`: A zero ceiling with nothing rated is the AT-28h refusal: there is nothing to bound the platform's exposure with.

### `TestTheOutcomeLabelsAreABoundedClosedSet`

TestTheOutcomeLabelsAreABoundedClosedSet.

Every label on settlementsTotal is a build-time enum, and the bound is arithmetic over the enumerations themselves so that adding an outcome moves it rather than leaving a stale number in a comment. The assertion exists because an unbounded label on a money metric is how a metrics backend falls over on a bad deploy — and the tempting labels here (subject, route, provider, model, release reason) are all per-request.

- `if maxSettlementSeries != 3*7*4*2 {`: 3 resolutions × 7 outcomes × 4 evidence kinds (3 named + unspecified) × 2.
- `if evidenceLabel(billingcontract.EvidenceUnspecified) == "" {`: The zero value has to render as something an operator can select on.

### `TestAChargeOverNoObservedUsageIsCountedAndLogged`

TestAChargeOverNoObservedUsageIsCountedAndLogged: a positive charge over four zero token figures and no images is a debit the evidence cannot explain; before Observed carried an image count this detector could not be built without paging on every picture.

- `obs.PromptTokens, obs.CompletionTokens = 0, 0`: rated, charged, and nothing observed

### `TestAnImageChargeIsNotAChargeWithoutUsage`

TestAnImageChargeIsNotAChargeWithoutUsage — the false positive the detector was abandoned over the first time: image generation is priced per image and legitimately reports no tokens. The image count on Observed is what tells it apart.

### `TestAnOrdinaryTokenChargeIsNotAChargeWithoutUsage`

TestAnOrdinaryTokenChargeIsNotAChargeWithoutUsage — and neither is the common case, or the series would be noise.

## money_shadow_test.go

### `TestShadowNeverTripsTheBreakerOnTheConversionFallback`

TestShadowNeverTripsTheBreakerOnTheConversionFallback closes the second route to the same failure.

`Money.Validate` falls back to `overageObligation` whenever `toContract` refuses — which is whenever `RatedActual` is finer than 12 decimals or overflows int64. `planShadow` leaves `AuthorizedAmount` at zero and feeds a provider-derived rated figure that can legitimately be either, so a shadow observation reached this path with `rated > 0` and set TripOverageBreaker, closing the AZ-29 breaker for the whole route/provider/pricing-version.

The contract-layer predicate had already been fixed. This one is its second copy, and it still mirrored the old rule — which is the hazard of writing a rule twice.

- `unrepresentable := decimal.RequireFromString("0.0000000000005")`: Finer than the 1e-12 storage scale, so toContract refuses and Validate takes the fallback.
- `AuthorizedAmount: decimal.Zero,`: a shadow attempt authorises nothing
- `capture := Money{`: A non-shadow resolution on the same unrepresentable figure STILL trips it — the exclusion is about the resolution having no ceiling, not about tolerating an unrepresentable overage.

## money_test.go

The conformance test the package note promises

billingcontract owns the AT-28 equations over int64 micro-USD; this package applies them over decimal.Decimal at the 1e-12 storage scale, by re-scaling and delegating. The claim that makes that sound is that every AT-28 rule is a HOMOGENEOUS relation — comparisons between the fields, sign tests against zero, and exclusivity rules over which field is populated — so it holds under a change of units.

A claim about arithmetic deserves an executable check rather than a paragraph. This drives BOTH implementations over one case table, building the contract's SettlementMoney and this package's Money from the same micro-USD figures, and asserts they agree on the verdict AND on every obligation. A divergence is a failing test rather than a silent difference between the rule and the code.

### `caseRow`

caseRow is one settlement record, written in MICRO-USD so both implementations can be built from the same numbers.

### `caseRow.production`

production converts the same micro-USD figures to this package's type.

The scale shift is the whole point: micro-USD is 1e-6 and Money is 1e-12, so every figure is multiplied by 1e6. If the equations were NOT scale-invariant the two implementations would disagree here, which is what the test detects.

### `conformanceCases`

- `ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,`: AT-19c/AZ-6b: a CAPTURE makes no evidence statement.
- `ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,`: AT-28d is an equality: charge = min(rated, ceiling). Equal is not over.
- `ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,`: This is the row AZ-29 and AT-28f are about, and the one whose obligations must survive both the success and the failure path.
- `ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,`: AT-28d forbids loss NONE with a positive rated cost: that was the evasion path where the record looked well-formed and the platform's cost vanished.
- `ratedKnown: true, evidence: billingcontract.EvidenceAuthoritative,`: The provider told us it cost nothing, which is a positive claim and the one case where NONE is available on a release.
- `ratedKnown: false, evidence: billingcontract.EvidenceAbsent,`: AT-28l: on a release, "no loss" is a positive claim, and not knowing the cost is not the same as there being none. AT-28h makes the ceiling the bound.
- `{`: The interesting half: records that must be REFUSED
- `ratedKnown: true, evidence: billingcontract.EvidenceUnspecified,`: The excess is real; the record claims none of it. This is the malformed capped capture AT-28f is about: refused AND still owing the trip.
- `ratedKnown: false, evidence: billingcontract.EvidenceAbsent,`: AT-28l: with no figure the column is zero, never a stale value somebody could aggregate.

### `TestMoneyAgreesWithTheContractProjection`

TestMoneyAgreesWithTheContractProjection is the conformance check.

- `wantLoss := decimal.New(int64(wantObl.RecordRealizedLoss), -6)`: The realized-loss figure is compared as an AMOUNT rather than as a string: the two carry different scales by design, and the point is that they describe the same money.

### `TestTheBreakerObligationSurvivesARefusal`

TestTheBreakerObligationSurvivesARefusal is AT-28f, stated as a test because it is the one obligation a validator is tempted to drop.

"A capped capture that fails validation still owes the trip — the mispricing is real whether or not the record was well-formed." Dropping it would leave a mispriced route serving forever on the strength of a formatting error.

- `LossKind: billingcontract.LossNone,`: The excess is real and the record claims no loss at all.

### `TestAnUnderCeilingErrorTripsNothing`

TestAnUnderCeilingErrorTripsNothing is the other half of AT-28f, and it is the half that prevents a self-inflicted outage.

Taking a route offline over a formatting error is an outage with no pricing defect behind it.

- `CustomerCharge:   decimal.RequireFromString("1.000000000000"),`: A release that charges the customer: malformed, and nowhere near the ceiling.

### `TestAmountsFinerThanStorageAreRefusedRatherThanRounded`

TestAmountsFinerThanStorageAreRefusedRatherThanRounded.

A value with a 13th fraction digit is one numeric(24,12) rounds on the way in, so the figure validated and the figure stored would differ — and every later comparison against the stored one (billing's AT-20 check, AT-28d's cap) would be against a number this side never checked.

- `if obl.TripOverageBreaker || !obl.RecordRealizedLoss.IsZero() {`: It is UNDER its ceiling, so it trips nothing: the breaker exists to stop a mispriced route, not to punish a rounding error.

### `TestAnUnrepresentableOverageStillTripsTheBreaker`

TestAnUnrepresentableOverageStillTripsTheBreaker closes the gap the earlier version of Validate left.

It dropped EVERY obligation when the conversion failed, on the argument that a failed conversion establishes nothing about the record. That is right about the equations and wrong about this one field: AZ-28j's predicate is a COMPARISON, so decimal answers it exactly whether or not either amount fits in an int64 — and the case the drop covered was the worst one to be silent about. A rated cost large enough to overflow the money type is an enormous ceiling overage, and the mispriced route would have kept serving with nothing tripped.

### `TestAmountsBeyondTheRepresentableRangeAreRefusedRatherThanWrapped`

TestAmountsBeyondTheRepresentableRangeAreRefusedRatherThanWrapped.

A wrapped total is the one arithmetic failure that makes an invariant checker report "balanced" on a corrupt record.

### `TestCanonicalRendersAtTheProtocolScale`

TestCanonicalRendersAtTheProtocolScale.

ADR-0001 §6 compares operations as STRINGS. decimal.String trims trailing zeros, so a value of 5 would render "5" while billing, reading the same amount out of numeric(24,12), produces "5.000000000000" — and a legitimate redelivery would then be classified DIVERGENT and answered 409 with a page (AZ-13). A paged incident manufactured by formatting.

### `TestTheAdmissionBoundMatchesTheSettlementBound`

TestTheAdmissionBoundMatchesTheSettlementBound is the anti-drift check for the one constant this package shares with billingceiling.

AZ-27 now refuses a ceiling above MaxRepresentable at ADMISSION, because a hold this package cannot settle is a hold no finalizer can clear either — the refusal is deterministic, so it repeats forever. billingceiling restates the constant rather than importing it (the ceiling is computed long before a settlement exists, and the import would be a cycle), so the conformance is pinned here instead.

If this fails, the two are out of step and the gap between them is a range of authorizations that can be created and never resolved.

## ops_test.go

Fakes for the operator surface

### `opsOutbox.refuseFence`

refuseFence makes the fenced write match zero rows, which is what a dispatcher holding a newer claim looks like from here.

### `plainUOW`

plainUOW runs the closure and rolls the audit log back on failure, so the test can assert the atomicity Ops.Repair promises.

### `TestARepairMustNameItsActorAndReason`

TestARepairMustNameItsActorAndReason.

The audit row is the whole reason these verbs exist as verbs rather than as SQL somebody runs: an unattributed money movement is one nobody owns, and "redriven" tells the next person nothing.

### `TestARedriveRequeuesAndAuditsTogether`

TestARedriveRequeuesAndAuditsTogether.

The audit is written FIRST, inside the transaction: if the change fails there is no audit row for a repair that did not happen, and if the audit fails the change does not happen either.

- `if len(audit.BeforeState) == 0 {`: BeforeState answers "what did this change" without a second source.

### `TestADeliveredResolutionIsNotRepairable`

TestADeliveredResolutionIsNotRepairable.

Re-sending one presents a second CAPTURE for one settlement. Billing answers a redelivery with the stored result, so it is usually harmless — but "usually harmless" is not a licence, and an operator who wants that has an unstated reason worth finding out about.

### `TestRepairingAnAttemptWithNoEnvelopeIsRefused`

TestRepairingAnAttemptWithNoEnvelopeIsRefusedWithTheRightDiagnosis.

An attempt with no envelope is a SETTLEMENT problem rather than a delivery one, and the reconciler reports it as AT-I11. Answering "requeued" here would tell an operator the money was on its way when nothing exists to send.

### `TestRedrivingALiveRowIsRefused`

TestRedrivingALiveRowIsRefused.

A live row is already in the queue; redriving it would only reset its backoff, which looks like progress and is not.

- `if len(repairs.audits) != 0 {`: AND THE AUDIT IS ROLLED BACK WITH IT. The audit is written first, so this is the case that proves it is in the transaction rather than merely before it.

### `TestAManualDeadLetterParksWithoutResolvingAnything`

TestAManualDeadLetterParksWithoutResolvingAnything.

It exists for the case the dispatcher cannot recognise: an operator who KNOWS the message is wrong and wants it out of the queue while they work out what to do. It does not resolve anything — the hold is still standing, and the reconciler still counts the row as unresolved.

- `if !strings.Contains(outbox.deadLetter, "ops@example.com") ||`: The reason names the ACTOR, so the DLQ listing itself says this was a decision rather than a failure.
- `if outbox.deadLetterG != 4 {`: The fenced write used the generation the row carried, so a repair that raced a dispatcher mid-send matches zero rows rather than silently winning.

### `TestARepairThatLosesTheFenceIsReportedRatherThanSilent`

TestARepairThatLosesTheFenceIsReportedRatherThanSilent.

A dispatcher holding a newer claim means the repair's fenced write matches zero rows. Reporting it is the difference between "your park did not happen" and a operator believing a message is out of the queue when it is mid-flight.

### `TestRequeueFromDLQIsADistinctAuditAction`

TestRequeueFromDLQIsADistinctAuditAction.

It and RepairRedrive answer different questions in an audit — "this failed and we fixed the cause" versus "we parked this and have changed our minds" — and collapsing them would lose which one happened.

## policy_test.go

### `TestPolicyV1MatchesTheADRTable`

TestPolicyV1MatchesTheADRTable walks the closed outcome set and asserts each cell, so the matrix cannot drift from ADR-0002 §9 without this test failing.

It is table-driven over AllOutcomes() rather than over a list written here on purpose: a new outcome added to the enum but not to the policy shows up as a missing row rather than as an outcome nobody noticed, and AT-39's default rule makes an unclassified outcome unmetered spend.

### `TestAnUnknownOutcomeIsRefusedRatherThanDefaulted`

TestAnUnknownOutcomeIsRefusedRatherThanDefaulted.

Both plausible defaults cost money in opposite directions: RELEASE gives away every outcome a future version adds, CAPTURE charges for one. So the matrix has no default at all.

### `TestAnUnknownPolicyVersionIsRefused`

TestAnUnknownPolicyVersionIsRefused is AT-40's whole point.

An attempt keeps the version it was admitted under forever. A build that no longer carries that version cannot settle it correctly, and settling it under today's rules would silently re-rate money against a matrix that never applied to it — so refusing, and leaving the attempt visible and unsettled, is the honest answer.

### `TestThePerProducerLayerExistsAndIsEmptyInV1`

TestThePerProducerLayerExistsAndIsEmptyInV1.

The plan calls the matrix "versioned per route/provider". v1 shares one row set across producers, and the override mechanism is present rather than absent because a mechanism added later would be added at the same time as the first rule that uses it, which is when it gets the least scrutiny.

## progress_test.go

### `TestTheFinalizerChargesWhatWasReportedBeforeCoreDied`

TestTheFinalizerChargesWhatWasReportedBeforeCoreDied: a request whose handler never came back is charged for the usage the provider had reported, instead of being released with nothing.

### `TestProgressNeverBeatsTheProvidersOwnAnswer`

TestProgressNeverBeatsTheProvidersOwnAnswer: AT-26 prefers authoritative evidence, so a provider that can be asked is asked first.

### `TestProgressWaitsUntilTheRequestCannotBeRunning`

TestProgressWaitsUntilTheRequestCannotBeRunning: a stranded attempt is claimable at once, but its handler may still arrive with the final report.

## reconcile_history_test.go

### `TestHistoricalSweepPagesMixedEvidenceAndRetries`

- `second := NewReconciler(repo, &fixedClock{at: testNow}, 2, zerolog.Nop())`: A different replica (or restart) resumes the shared repository cursor.

## reconcile_test.go

The reconciler

checkRow is a PURE FUNCTION of the row, and that is what makes these tests possible: the interesting cases are hand-broken rows, and a checker that needed a database to be wrong in order to be tested is a checker nobody tests against the interesting cases.

Each case below is one invariant, broken one way, and the assertion is on the RULE the finding names rather than on the wording — an alert should name the contract clause, so a test that only checked "something was found" would let the rule label rot.

The pass, and the watermark

### `consistentRow`

consistentRow is a settled billable attempt with everything in agreement — including the three copies of its IDENTITY, which is what the cross-row checks compare. A helper that left them zero would make every cross-check vacuous.

### `consistentShadowRow`

consistentShadowRow is the AT-I10 shape: no charge event, no envelope, one observation.

- `UsageCost: "0.000000000000",`: A shadow settlement charges nothing, and its usage row is analytics rather than a bill — the AT-30 comparison and the seal are skipped for it precisely because the two are not the same claim.

### `TestAConsistentRowProducesNoFindings`

TestAConsistentRowProducesNoFindings, both shapes. A checker that flagged the healthy case would be turned off within a week.

### `TestEachBrokenInvariantIsCaughtAndNamed`

TestEachBrokenInvariantIsCaughtAndNamed is the red half.

### `TestADeliveredEnvelopeAtAnOlderVersionIsNotAFinding`

TestADeliveredEnvelopeAtAnOlderVersionIsNotAFinding.

A delivered envelope is HISTORY: it was valid when it was sent, and it is retained for the replay window precisely so it can be re-sent as it was. Flagging it would turn every version bump into a wave of findings about settlements that already completed correctly — and a checker that cries wolf on its own upgrades is one nobody reads. The check is for what still has to be SENT.

- `row := consistentRow()`: There is one version today, so "an older one" is simulated by widening the supported set the way the first bump will: the test asserts the RULE (a delivered envelope at a version the system has spoken is not a finding) rather than a number that does not exist yet.
- `row.EnvelopeDelivered = false`: And an UNDELIVERED one at a version this build cannot send IS a finding, because nothing running can deliver it.

### `TestAMissingResolutionStopsFurtherChecks`

TestAMissingResolutionStopsFurtherChecks.

Everything after AT-I3 is ABOUT the resolution, so reporting ten findings for one missing row would bury the one that says what happened.

### `memReconcileRepo.AdvanceWatermark`

- `if at.Before(r.at) {`: FORWARD ONLY, mirroring the repository: a cursor that went back would re-alarm on rows already repaired and could then skip forward past the repair.

### `TestTheWatermarkStopsAtTheFirstInconsistency`

TestTheWatermarkStopsAtTheFirstInconsistency.

This is the difference between a reconciler and a report. A report tells you once; leaving the watermark where it was makes the next pass re-examine the same row, so the alarm keeps firing until the repair lands.

- `if !report.AdvancedTo.Equal(good1.StateChangedAt) {`: The watermark advanced only past the row PROVED consistent, and stopped there — not past good2, which came after the break.
- `report2, err := rec.Check(context.Background())`: A SECOND pass re-examines the broken row, which is the point.

### `TestACleanPassAdvancesPastEverythingItSaw`

- `if report.UndeliveredEnvelopes != 4 || report.DeadLettered != 2 {`: The two outstanding-money figures are reported SEPARATELY because the remedies differ: the first drains on its own, the second needs a human.

### `TestAnEnvelopeTheDispatcherHasNotReachedYetIsPending`

TestAnEnvelopeTheDispatcherHasNotReachedYetIsPending: the reconciler runs more often than it can assume a dispatch has happened, so a settlement seconds old holds the watermark without paging. Any other fault on such a row still pages, and so does the same envelope once the grace period is over.

### `TestTheFindingsListIsCappedAndTheCountIsNot`

TestTheFindingsListIsCappedAndTheCountIsNot.

A systemic break would otherwise produce one alert per settled row and bury the first — which is the one that says what happened. The metric must not be truncated along with the list, or the alert threshold reads a smaller number than the truth.

### `TestANilRepositoryMakesTheReconcilerInert`

TestANilRepositoryMakesTheReconcilerInert, which is what a deployment with the flag off gets. The job registers unconditionally on purpose: a job whose registration is conditional is one whose wiring is only exercised where it is already trusted.

## recovery_test.go

### `TestTheSettledRowKeepsTheJoinLabelsLiveAndReplayed`

TestTheSettledRowKeepsTheJoinLabelsLiveAndReplayed: the settler overwrites the money fields of the usage row and nothing else, so the Insights join labels reach the insert on a live CREDIT_AUTHORIZED settlement, on a SHADOW observation, and on a finalizer replay of durable evidence, which stores the whole SettleRequest as JSON (billingsettlerepo.Remember) and decodes it back.

- `live.Attempt = nil`: Remember archives the request without its attempt
- `replayed.Attempt, replayed.Now = a, testNow`: as the finalizer does

## route_baseline_test.go

### `baselinePrices`

baselinePrices is a catalog that prices the strongest tier's model and nothing else.

### `settledBaseline`

settledBaseline settles one auto-routed request and returns the settled row's baseline_cost_usd, if it carries one.

### `TestASettledCapturePricesTheRoutedRequestAtItsBaseline`

A billed request's row is written by the settlement, not the analytics recorder, and it used to carry no baseline: the routing report then showed no saving at all on any environment where billing gates requests.

### `TestNoBaselineWhenTheChargeIsNotTheTokensPrice`

Only a charge that IS the tokens' price can stand beside the baseline, or the report shows a saving nobody made.

## settler_test.go

### `TestSettleWritesEveryHalfOfTheOneTransaction`

TestSettleWritesEveryHalfOfTheOneTransaction is AT-17's list, asserted item by item.

Each piece is a different failure if it lands alone: a SETTLED attempt with no resolution is a charge nobody can reconstruct; a resolution with no envelope is a hold that never resolves; an envelope with no usage row is a charge the customer cannot see; a usage row with no finalize leaves a quota reserved until the window rolls.

- `if got := s.attempts[a.ExecutionID].SettlementFenceToken; got != 1 {`: AT-19: the envelope carries a POSITIVE fence token, and it is the RAISED one. A finalizer that later claims held+1 must present a DIFFERENT token, or AZ-22 could not tell the two writers apart.
- `if !stored.OperationEpoch.Equal(testNow) {`: AZ-17's epoch is when core CREATED the operation, which is NOW and not the attempt's birth: billing evaluates its replay horizon against this field, so a legitimately-late finalizer settlement stamped with the attempt's creation would arrive as 410 outside_replay_horizon and strand forever.
- `if !usage.Cost.Equal(stored.Money.CustomerCharge) {`: AT-30: usage.cost IS the customer charge, set by the settler and never taken from the caller — whose figure is the analytics estimate.
- `if usage.ExecutionID != a.ExecutionID {`: A0 EX-3: the row is keyed on THIS attempt's execution id.

### `TestTheKillMatrix`

TestTheKillMatrix is the AT-17 guarantee: no partial settlement is observable.

It injects a failure at every write inside the transaction and asserts that NOTHING survives — not the state change, not the resolution, not the envelope, not the usage row, not the finalize. Then it retries with no injected failure and asserts the settlement completes exactly once, which is the redelivery property: the attempt was left resolvable rather than half-settled.

The crash points are named after the ports because that is the granularity that matters. `attempts.Apply` is the fenced write; the four after it are the writes AT-17 says commit with it; `breaker.Trip` is last and INSIDE, which is AZ-29a's strict reading — a trip issued after the commit is a trip a crash can drop.

- `res, err := settler.Settle(context.Background(), SettleRequest{`: THE RETRY COMPLETES, EXACTLY ONCE. This is what "the attempt stays resolvable" means in practice: whatever crashed, a later worker settles it with no compensation and no duplicate.

### `TestASecondSettlementIsTheStoredAnswer`

TestASecondSettlementIsTheStoredAnswer is AT-38.

The handler and the finalizer can both reach a settled attempt — the handler finished while the finalizer was mid-claim, or a retry re-entered — and the stored resolution is the answer. A caller that treated this as a failure would strand a settled attempt.

- `req.Observed = observedCost("1.900000000000")`: A second call with a DIFFERENT observation, to prove the stored record wins rather than being revised.

### `TestAFencedOutWriterProducesNoEnvelope`

TestAFencedOutWriterProducesNoEnvelope is the structural half of AT-19a.

The fenced transition is the FIRST write, so a worker whose lease was stolen aborts before it has written anything. That is what makes ADR-0001 §11 row 32 — a lower-fenced capture arriving first and winning — unreachable rather than merely detected: there is nothing in flight for the loser to win with.

- `claimed, err := memAttempts{s: s}.ClaimFence(context.Background(), billingattempt.FenceClaim{`: A finalizer claims the fence while the handler still holds its stale copy.
- `_, err = settler.Settle(context.Background(), SettleRequest{`: The handler settles with the token it read at admission.

### `TestAnUnevidencedSuccessIsDowngradedToAConservativeRelease`

TestAnUnevidencedSuccessIsDowngradedToAConservativeRelease is AT-39's default rule doing its work: a customer charge requires durable evidence attributable to the serving provider.

The policy row for a provider success says CAPTURE. With no rated figure there is nothing to capture, and the honest record is EXPOSURE_ONLY at the ceiling — the customer is not charged, the platform records the exposure rather than a loss it cannot evidence (AT-29 forbids aggregating an evidence-free ceiling as realized loss), and the route is flagged by the release reason.

### `TestACappedCaptureTripsTheBreakerInsideTheTransaction`

TestACappedCaptureTripsTheBreakerInsideTheTransaction is the caller C1 stubbed.

AZ-29a makes the trip an OBLIGATION rather than a predicate somebody may consult, and it commits with the settlement that owed it: a trip issued after the commit is a trip a crash can drop, and a mispriced route then keeps serving with the evidence of the mispricing already banked.

- `ServingProvider:       "minimax",`: The FALLBACK's identity, not the primary's: a mispriced fallback must trip its own triple rather than a healthy route's (AT-13).
- `if !res.Resolution.Money.CustomerCharge.Equal(*a.AuthorizedAmount) {`: AT-28d: the charge is capped at the ceiling EXACTLY, and the excess is REALIZED loss — it is evidenced, the provider charged us for it.
- `if res.Resolution.PricingVersion != "pv-fallback" {`: And the resolution carries the serving version too, so the audit trail and the breaker key cannot disagree about which prices were applied.

### `TestAFailedBreakerTripFailsTheSettlement`

TestAFailedBreakerTripFailsTheSettlement is the strict reading of AZ-29a, and it is the right one.

The alternative is a committed capped capture whose breaker never tripped: a mispriced route serving on forever with the evidence already banked. The attempt stays resolvable and the next pass tries again.

### `TestAMalformedCappedCaptureStillTripsTheBreaker`

TestAMalformedCappedCaptureStillTripsTheBreaker is AT-28f.

The mispricing is real whether or not the record was well-formed, and there is no settlement transaction to put the trip in — so it is discharged on its own, before the refusal is returned. The obligation is about the ROUTE rather than about this attempt's money, which is what makes that coherent.

- `_, err := settler.Settle(context.Background(), SettleRequest{`: An amount finer than storage holds: the conversion refuses it, so the record never validates — but it is still 3.25 against a ceiling of 2.

### `TestAShadowSettlementWritesAnObservationAndNeverAnEnvelope`

TestAShadowSettlementWritesAnObservationAndNeverAnEnvelope is AT-4 / AT-I10 / AT-22, together.

A shadow attempt never held an authorization, so it has nothing to resolve and no path to the authorization surface at all. The counterfactual — what a paid attempt with this evidence would have been debited — goes to the observation table, which nothing can dispatch.

- `Outcome:         OutcomeProviderSuccess,`: The outcome says CAPTURE in the matrix. AT-18 overrides it, because whether the attempt was billable at all is a property of its ADMISSION.
- `if !obs.WouldHaveCharged.Equal(decimal.RequireFromString("1")) {`: The counterfactual is UNCAPPED: there is no ceiling on a shadow attempt, and capping it against one that was never computed would understate what enforcement is going to cost — the exact question the soak exists to answer.

### `TestARejectionBeforeWorkReleasesWithoutLoss`

TestARejectionBeforeWorkReleasesWithoutLoss is AT-39 row 2.

Nothing was consumed, so there is nothing to charge for and nothing was lost. The known-zero rated figure is what makes loss NONE available on a release.

- `if res.Resolution.ReleaseReason != "provider_400_bad_request" {`: AZ-6b/AT-19c: release_reason is REQUIRED on a release, and the caller's hint wins because the caller sometimes knows something the outcome does not.

### `TestAnUnknownPolicyVersionOnTheAttemptRefusesTheSettlement`

TestAnUnknownPolicyVersionOnTheAttemptRefusesTheSettlement is AT-40 at the settlement boundary.

The attempt names the version it was admitted under. A build that does not carry it must refuse rather than re-rate the money against today's matrix.

### `TestAnUnclassifiedOutcomeIsRefused`

TestAnUnclassifiedOutcomeIsRefused is AT-41's argument at the settlement seam: a settlement whose outcome nobody classified is unmetered spend.

### `TestADispatchingAttemptHasNoSettlementEdge`

TestADispatchingAttemptHasNoSettlementEdge is AT-8, enforced by the From set.

A failure at DISPATCHING cannot distinguish "no byte left" from "served then reset", so it strands and the finalizer decides. A settler that accepted it would let a handler that never heard back book a release for a generation the provider served.

### `TestAShadowSettlementNeverTripsTheBreakerOnAFailedSibling`

TestAShadowSettlementNeverTripsTheBreakerOnAFailedSibling is the THIRD place this rule has had to be written, and the reason it needed a test at the Settle level rather than on a predicate.

Two earlier fixes excluded shadow observations from the overage trip — in `billingcontract.SettlementMoney` and in `Money`'s conversion fallback. Neither covered `commit.go`'s `pendingFailedTrips`, which reaches the same breaker table by a different route: a FAILED SIBLING interaction rather than the settled one. `planShadow` leaves `Money.AuthorizedAmount` at zero, so any failed interaction carrying a positive rated cost read as exceeding a zero ceiling and enqueued breaker work — which `refuseTrippedBreaker` then uses to refuse real ENFORCED admissions on that route.

Observational traffic must not be able to close the breaker by ANY path.

- `FailedInteractions: []FailedInteraction{{`: A failed sibling with a real rated cost — the shape that used to trip.

### `TestARefusedReportKeepsTheProvidersFiguresOnTheUsageRow`

TestARefusedReportKeepsTheProvidersFiguresOnTheUsageRow. The chat, responses and passthrough producers refuse to RATE an inconsistent report (more cached than prompt, a negative count) and settle with no rated figure, while deliberately keeping the raw figures on the analytics event as the evidence of the anomaly. The settler then overwrote the usage row's token columns from Observed — zeros, meaning "nothing rated" — so the row landed as if the provider had said nothing, and the usage-limit reservation was finalized at ZERO for a generation that consumed real tokens. The row keeps the provider's figures; the limit is finalized at the headline pair (cache-read is what the contradiction is about, so it is neither doubled nor trusted); the money is still a release.

- `Usage: UsageRow{Model: "gpt-5", Provider: "openai",`: What the provider SAID: an OpenAI-shaped, cache-inclusive prompt of 700 with 900 "cached" — the contradiction the producer refused.

### `TestARefusedAnthropicReportCountsTheCacheReadAgainstTheLimit`

TestARefusedAnthropicReportCountsTheCacheReadAgainstTheLimit is the other dialect. Under Anthropic's schema cache-read is DISJOINT from input_tokens, so the headline-pair rule that keeps an OpenAI-shaped refusal from doubling the cached tokens undercounted an Anthropic-shaped one by the whole cache: a cached Claude Code request reporting 4 input, 120000 cache-read and 8000 cache-creation was finalized at 4 + output, and the cache walked past every limit. The messages producer's refusal is a negative or backwards-running count, never a cache/prompt overlap, so its four raw figures are the four classes consumed and all four count. The money is still a release.

- `Usage: UsageRow{Model: "claude-sonnet-4-5", Provider: "anthropic",`: What the provider SAID, in Anthropic's disjoint classes. The producer refused to rate it (a negative or backwards count elsewhere in the stream) and kept the raw figures on the event.

### `TestLimitTotalForBranchesOnTheReportsShape`

TestLimitTotalForBranchesOnTheReportsShape pins the unrated rule per producer: only the producers that speak Anthropic's schema and nothing else get the cache-read class; the OpenAI-shaped ones and passthrough (which does not say which upstream it spoke to) stay on the headline pair plus cache-write.

- `if got := limitTotalFor(true, producer, usage); got != 1115 {`: A RATED report is disjoint by construction whatever the producer.

### `TestARatedReportPutsTheRatedFiguresOnTheUsageRow`

TestARatedReportPutsTheRatedFiguresOnTheUsageRow pins the other half: with a rated figure the row carries the figures the money was computed from, and the reservation is finalized at their (disjoint) sum.
