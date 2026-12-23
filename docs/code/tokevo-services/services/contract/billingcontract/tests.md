# tokevo-services/services/contract/billingcontract: tests

## amount_test.go

TODO(B2): the production money type is numeric(24,12) (ADR-0003 preamble). Its twelve-decimal behaviour — rounding mode, half-way cases, and drift over millions of accumulated rows — cannot be exercised through [Amount], which is six-decimal micro-USD. B2 MUST add an equivalent suite against the real decimal type, reusing the worked-example numbers in ledger_test.go as the oracle and adding half-way cases at the twelfth decimal place.

### `TestAmountRangeIsExact`

TestAmountRangeIsExact pins the constructor bounds. The bound must be exact, not conservative: a needlessly strict limit rejects legitimate ledger totals, and a loose one wraps a money constant silently.

### `TestAmountStringHandlesMinInt64`

TestAmountStringHandlesMinInt64 pins the sign-flip bug an abs-then-format implementation has: negating math.MinInt64 wraps back to itself, so a naive String() renders the most negative amount as a positive number.

### `TestCheckedArithmeticRejectsOverflow`

TestCheckedArithmeticRejectsOverflow is the property behind every aggregation in this package: a wrapped total is the one failure that would make the invariant checker report "balanced" on a corrupt wallet.

- `if got, err := SubAmount(-1, MinAmount); err != nil || got != MaxAmount {`: a - MinInt64 fits exactly when a \< 0.

### `TestSubCentFixtures`

TestSubCentFixtures exercises sub-cent precision alongside the whole-dollar amounts the worked examples use. Per-token pricing produces amounts far below a cent, so an implementation only ever tested on round dollars has never exercised its aggregation at the scale it will actually run at.

SCOPE, stated honestly: [Amount] is SIX-decimal micro-USD, so this exercises six-decimal precision — not the numeric(24,12) of ADR-0003. An earlier version of this test claimed 12-decimal coverage, which the type cannot represent; the claim was wrong, not the test. Twelve-decimal behaviour (rounding mode, half-way cases, accumulation over millions of rows) belongs to B2's decimal type and MUST be tested there — see the TODO below. Asserting it here against a six-decimal type would be theatre.

- `if Micro := Amount(1); Micro.String() != "0.000001" {`: One micro-USD is the smallest unit this projection represents.
- `charge := Amount(1_234)`: A realistic per-token charge: 1,234 micro-USD = $0.001234.
- `many := make([]Amount, 1000)`: Sub-cent amounts must aggregate exactly, with no drift: a thousand identical fractional charges sum to precisely a thousand times one.
- `w := WalletSnapshot{`: The ledger identity must hold on a wallet built entirely from sub-cent movements — the realistic shape for inference spend.

## attempt_test.go

TODO(C0): once billing_attempts exists, replace the table assertions above with a property test that drives the real coordinator through every crash point in CompensationLattice(), kills it at that point, runs the reaper, and asserts the attempt and the authorization both reach the documented terminal pair. The lattice stays as the fixture.

TODO(C1): drive AdmissionRefusals() through the four dialects and assert one envelope shape per refusal, including the unknown-activation-state 503.

TODO(C2): drive the fenced finalizer with two concurrent workers over UNCERTAIN attempts and assert exactly one resolution reaches billing.

### `TestAdmissionKindIsOrthogonalToLifecycle`

TestAdmissionKindIsOrthogonalToLifecycle pins AT-1. Any admission kind may occupy any lifecycle state; nothing in the type system or the tables may couple them. Coupling them is what made "a shadow attempt that reached PROVIDER_ACCEPTED" inexpressible in the earlier draft.

- `for _, k := range AllAdmissionKinds() {`: AT-3, enforced as a table CHECK in C0.

### `TestProviderContactPivot`

TestProviderContactPivot pins AT-7/AT-8: DISPATCHING is the boundary past which non-contact is not provable. If a state on the wrong side of this pivot ever flips, a hold can be released for a request the provider served.

### `TestNoCancellationAfterContactIsPossible`

TestNoCancellationAfterContactIsPossible pins AT-8 for v1: there is NO edge into CANCELLED from any state where the provider may already have been contacted. Not a guarded edge, not an edge with a prose precondition — no edge at all.

The earlier form of this test only checked that such an edge carried a non-empty `Requires` string, which is exactly the assertion a documentation-shaped test can pass while the hole stays open: prose is not a precondition. The v1 answer is structural, so the test is structural.

- `for _, from := range []AttemptState{`: Spelled out for the specific states, so a future edge cannot slip in by changing ProviderContactPossible instead.
- `for _, from := range []AttemptState{AttemptCreated, AttemptLimitReserved, AttemptAdmitted} {`: The pre-contact states DO reach CANCELLED — otherwise a refused admission would have nowhere to go.

### `TestUncertainResolvesOnlyToSettled`

TestUncertainResolvesOnlyToSettled pins the single-final-resolution rule (AT-34): once uncertain, the only exit is SETTLED with one resolution.

### `TestTerminalStatesHaveNoOutEdges`

TestTerminalStatesHaveNoOutEdges pins AT-11 and AT-38.

### `TestEveryStateIsReachableAndSettles`

TestEveryStateIsReachableAndSettles asserts the graph has no orphan state and no dead end other than the two terminals. A state nothing can reach is a documentation error; a non-terminal state with no exit is an attempt that hangs forever holding a customer's credit.

- `if inbound[s] == 0 && s != AttemptCreated && s != AttemptLimitReserved {`: CREATED and LIMIT_RESERVED are both written by the opening transaction (AT-6), so they legitimately have no inbound edge.

### `TestResolutionMatchesAdmissionKind`

TestResolutionMatchesAdmissionKind pins AT-18 and AT-I10: a shadow or free attempt can never carry a CAPTURE, at any point in its life.

### `TestLossKindsDoNotAggregate`

TestLossKindsDoNotAggregate pins AT-28/AT-29. Only REALIZED loss is financial-statement eligible; an evidence-free ceiling reported as realized loss would make one outage look like a nine-figure event.

### `TestSettlementMoneyValidate`

- `{`: A CAPTURE carrying an ESTIMATED loss. The review that asked for these found the CAPTURE branch bounding `loss_amount` on an overage and saying nothing about `loss_estimate` — so a capture under the ceiling could persist an arbitrary estimate and return it through the internal API. The bound is resolution-agnostic rather than a CAPTURE branch, and AT-28l makes `rated_actual_known` true for every capture, so the evidenced rated cost is always the ceiling that applies here.

### `TestCompensationLatticeIsComplete`

TestCompensationLatticeIsComplete pins AT-32/AT-33: every crash point names one recovery action derivable from the attempt row alone, and the compensation is legal for every authorization state possible at that point.

- `if cp.Recovered != cp.Resolves {`: The recovery action must reach the attempt state it claims.
- `for _, op := range cp.Compensations() {`: AT-8: a compensation that cancels must only be issued from a state where non-contact is provable.
- `for _, a := range cp.Actions {`: Each action must be defined and safe against every authorization state it claims to cover. A compensation retry is by definition the same operation, so the payload relation is PayloadEqual.
- `if as.IsTerminal() && out.HTTPStatus >= 400 {`: Redelivering against an already-terminal authorization must return the stored result, not a conflict — otherwise the dispatcher's redrive path pages on every lost ack (AZ-12).
- `if out.MovesMoney && as.IsTerminal() {`: AZ-I2: no recovery path may move money twice.

### `TestFencingIsMonotoneAndExclusive`

TestFencingIsMonotoneAndExclusive pins AT-23/AT-24.

### `TestSettlingLeaseIsTakeoverable`

TestSettlingLeaseIsTakeoverable pins the K11 recoverability fix (AT-23a).

The claim predicate previously listed only DISPATCHING, PROVIDER_ACCEPTED and UNCERTAIN, while the crash lattice's K11 says a finalizer that died holding the fence during SETTLING is replaced once its lease expires. Those two statements were incompatible: with SETTLING unclaimable, K11 was UNRECOVERABLE — the attempt would sit in SETTLING forever with a dead owner, holding the customer's credit, and no worker able to take it. SETTLING is the state a worker occupies precisely while doing out-of-process provider work, so it is the state most likely to be interrupted.

- `for _, cp := range CompensationLattice() {`: Every state the lattice recovers from by claiming a fence must be claimable — derived from the lattice rather than hardcoded.
- `f1 := FenceClaim{HeldToken: 0}`: The full K11 sequence: f1 claims from PROVIDER_ACCEPTED, moves to SETTLING, dies; f2 takes over after the lease expires.
- `if MayClaimFence(AttemptSettling, f1, 2, now+5) {`: f1 is now in SETTLING and dies. Before its lease expires, nobody may take over.
- `if !MayClaimFence(AttemptSettling, f1, 2, now+31) {`: After expiry, f2 takes over with a higher token.
- `if FenceWriteAllowed(f2, 1) {`: f1, if it wakes up, writes nothing and cannot commit a resolution.
- `for _, s := range []AttemptState{`: Terminal and pre-dispatch states are NOT claimable: a settled attempt must never be re-opened, and a pre-dispatch one has no provider work to finalize.

### `TestBillabilityMatrixShape`

TestBillabilityMatrixShape asserts the AT-39 default rule holds across the table: every zero-charge outcome resolves to RELEASE, and the only EXPOSURE_ONLY row is the evidence-free one.

### `TestCompensationStatesAreDerivedNotDeclared`

TestCompensationStatesAreDerivedNotDeclared is the anti-tautology check on the lattice. Rather than trusting each crash point's declared authorization states, it REPLAYS the coordinator saga up to that crash point and derives which authorization states are actually reachable there — then asserts the declared set covers them.

A lattice that merely declares its own inputs proves nothing; this catches a crash point that forgot a state the saga can genuinely produce.

- `states := ReachableAuthorizationStates(cp.SagaStep, cp.Delivery, cp.Recovered)`: ReachableAuthorizationStates reads only the saga step, the delivery phase and the attempt state — never the declared action sets. The two are computed independently and then compared.
- `if cp.ID == "K13" || cp.ID == "K13-CREATED" {`: The tombstone crash points are the ones whose authorization state is NOT derived from the saga's normal progression: a cancel raced ahead of the authorize.
- `for s := range declared {`: Nothing may be declared that the saga cannot produce.

### `TestSettledCrashPointReachabilityIsPrecise`

TestSettledCrashPointReachabilityIsPrecise pins the K8/K9/K10 distinction. All three sit at SETTLED with saga step S10, so a lattice keyed on the attempt state alone would give them identical oracles — and that coarse oracle is wrong for two of the three.

```text
K8  envelope committed, never sent  -> live holds ONLY. A terminal here
                                       would claim billing acted on a
                                       message it never received.
K9  delivered, ack lost             -> the MATCHING terminal ONLY. A live
                                       hold here would mean billing acked
                                       without committing.
K10 delivery in flight              -> live OR the matching terminal.
```

- `for _, a := range byID["K8"].Actions {`: K8 must declare no terminal at all.
- `for _, a := range byID["K9"].Actions {`: K9 must declare no live hold, and each branch only its own terminal.
- `for _, cp := range CompensationLattice() {`: No branch anywhere may pair an operation with the OTHER kind's terminal.

### `TestLatticeCoversEveryVariant`

TestLatticeCoversEveryVariant asserts the crash-point set is complete: both the CREATED and the LIMIT_RESERVED shape of every pre-admission point (AT-6 makes both resting states legitimate, so a lattice covering only one leaves unlimited routes unrecovered), K0, and the PROVIDER_ACCEPTED shape of K15.

- `k0 := seen["K0"]`: K0 is the pre-commit case: no attempt row, no authorization, nothing to compensate.
- `for _, base := range []string{"K1", "K2", "K12", "K13"} {`: Every CREATED variant must mirror its LIMIT_RESERVED sibling's recovery.
- `if got := seen["K15-PROVIDER_ACCEPTED"].Recovered; got != AttemptProviderAccepted {`: K15's two shapes differ only in how much evidence the finalizer has.

### `TestStrandRaceBeforeResolution`

TestStrandRaceBeforeResolution covers K7 and K14 with a preceding Strand: the reaper marks the hold stranded while the finalizer is mid-flight, and the finalizer's resolution then lands on a STRANDED rather than an ACTIVE row. Both must settle exactly as they would have, because STRANDED is ACTIVE with an alarm attached (AZ-1) and not a different financial state.

- `direct, ok := TransitionAuthorization(AuthorizationActive, tc.resolution, PayloadNA)`: Without the race: ACTIVE -> resolution.
- `stranded, ok := TransitionAuthorization(AuthorizationActive, OpStrand, PayloadNA)`: With the race: ACTIVE -> STRANDED -> resolution.
- `if stranded.MovesMoney || stranded.Next.IsTerminal() {`: The strand itself must never move money or reach a terminal state.

### `TestResolutionIsImmutableAndFenced`

TestResolutionIsImmutableAndFenced pins AT-19a: SETTLED, the resolution and the outbox envelope commit atomically under a current-fence check, so a fenced-out worker never produces an envelope at all.

### `TestShadowObservationNeverTripsTheOverageBreaker`

TestShadowObservationNeverTripsTheOverageBreaker pins the resolution-kind branch in tripsOverageBreaker.

Shadow mode's whole purpose is to carry a COUNTERFACTUAL rated figure for traffic that is never charged, and planShadow leaves AuthorizedAmount at zero (Validate's shadow case requires that). So the unconditional `rated > authorized` predicate read `rated > 0` as an overage on every normal shadow attempt, set TripOverageBreaker, and closed the AZ-29 breaker for the whole route/provider/pricing-version — refusing real ENFORCED admissions on the strength of observational traffic nobody paid for.

A resolution with no ceiling cannot exceed one.

- `RatedActual:      USD(7),`: the counterfactual figure shadow mode exists to record
- `AuthorizedAmount: 0,`: never authorized: nothing was billed
- `capture := SettlementMoney{`: The same figures under a CAPTURE still trip it — the fix is about the resolution having no ceiling, not about tolerating an overage.

## authorization_test.go

The ADR-0001 §11 crash and message-ordering table

Validation precedence and billing-side fencing

### `TestAuthorizationTableIsTotal`

TestAuthorizationTableIsTotal asserts every (state, op) pair has a defined outcome. An omission would be an undefined protocol behaviour — the class of gap that turns into a production incident under reordering, so it is a compile-adjacent failure here instead.

### `TestAuthorizationOutcomeShape`

TestAuthorizationOutcomeShape asserts the structural rules every outcome must obey, independent of which transition it belongs to.

- `if out.HTTPStatus >= 400 && out.Next != from {`: A refusal never mutates state.
- `if out.MovesMoney && (op != OpCapture || out.Next != AuthorizationCaptured) {`: Only capture moves money, and only into CAPTURED.
- `if from.IsTerminal() && out.Next != from {`: AZ-I7: a terminal state is never re-entered as a different terminal state.
- `if out.Rule == "" {`: Every outcome cites a rule.

### `TestCancelNeverClearsStranded`

TestCancelNeverClearsStranded pins AZ-9, the enforcement point for "deadline expiry is operational, never financial". If this test ever goes green on a 200, a stranded hold can be cancelled away and the platform has silently given a request away for free.

### `TestAuthorizeRefusedOverTombstone`

TestAuthorizeRefusedOverTombstone pins AZ-8: authorize never resurrects a cancelled row, whatever the payload says.

### `TestOnlyCancelCreatesTombstones`

TestOnlyCancelCreatesTombstones pins the AZ-16 note. Capture and Release over an absent row are 409s, not silent successes and not tombstones: one tombstone-creating operation is one invariant to verify.

### `orderingCase`

orderingCase is one row of the crash/reordering outcome table. Replaying the sequence through TransitionAuthorization must land on WantTerminal and the last message must get WantStatus/WantCode.

### `orderingCase.Seq`

Seq is the arrival order. Payload relations default to PayloadNA unless the row is specifically about a divergent retry.

### `TestCrashAndOrderingMatrix`

TestCrashAndOrderingMatrix replays the state-machine rows of ADR-0001 §11 and asserts the documented terminal state, the response to the last message, and how many times money moved. This is the executable form of the kill matrix.

Rows 1-28 and 36 are pure interleavings and are replayed here. The remaining rows turn on a guard rather than on ordering, and each has its own test:

```text
29, 30  replay horizon        -> TestReplayHorizonGuardsCreationOnly,
                                 TestValidationPrecedence
31, 32  fencing               -> TestFencePrecedesPayloadEquality,
                                 TestCrossKindFencedRaces
33      capture over ceiling  -> TestValidateCapture, TestValidationPrecedence
34      evidence-window close -> same transition as row 21, plus
                                 TestSettlementMoneyValidate's EXPOSURE_ONLY case
35      crash before commit   -> TestCommitBeforeResponseCrash
```

### `TestNoSequenceMovesMoneyTwice`

TestNoSequenceMovesMoneyTwice is the property behind AZ-I2: exhaustively over every operation sequence up to length four, money moves at most once.

TODO(B2): re-point this at the real authorization service so the property is asserted against the implementation, not only against the table. The generator below stays as the fixture.

### `TestNoTerminalStateIsEverReEntered`

TestNoTerminalStateIsEverReEntered is the immutability property (AZ-I7): once terminal, a charge_event_id's state is fixed for every subsequent operation.

### `TestCaptureCeilingIsTheOnlyMoneyGuard`

TestCaptureCeilingIsTheOnlyMoneyGuard replaces the deleted ValidateCapture and its test.

That helper checked only `0 <= customer_charge <= authorized_amount`, ignored `rated_actual` entirely, and had no production caller — exactly the second, weaker source of truth AZ-20e exists to eliminate. Its cases are folded here, against the guard that actually runs, so the same shapes are still pinned and the ones ValidateCapture could not see (the under-charge, the misclassified loss) are pinned too.

- `capture := func(rated, charge, ceiling Amount, kind LossKind, loss Amount) SettlementMoney {`: EvidenceUnspecified, because that is what a CAPTURE carries on the wire: AZ-6b/AT-19c leave release_reason and evidence_kind empty on a capture, so a fixture that sets one would be refused as noncanonical before it ever reached the money guard, and the test would be asserting the wrong thing.
- `{"over the ceiling, capped and booked", capture(Cents(201), USD(2), USD(2), LossRealized, Cents(1)), true, ...`: Over the ceiling: capped, booked as REALIZED, and the breaker trips.
- `{"charge above the ceiling", capture(Cents(201), Cents(201), USD(2), LossRealized, 0), false, true},`: The shape ValidateCapture answered `capture_exceeds_authorization`. Here it fails the equation instead: the charge is not min(rated, ceiling), and the ceiling is what it exceeded.
- `{"negative charge", capture(USD(2), -1, USD(2), LossNone, 0), false, false},`: Negative money. ValidateCapture only ever looked at the charge.
- `{"under-charge absorbed silently", capture(USD(2), Cents(150), USD(2), LossNone, 0), false, false},`: Neither of the next two was expressible in ValidateCapture at all.
- `over := withMoney(baseRequest(AuthorizationActive, OpCapture),`: And the code the guard hands back for the ceiling case is still AZ-28's, which is the one thing ValidateCapture's callers would have used it for.

### `TestCorruptCeilingDoesNotTripTheBreaker`

TestCorruptCeilingDoesNotTripTheBreaker pins AZ-28j's ordering. The breaker test is `rated_actual > authorized_amount`, which is trivially true against a NEGATIVE ceiling — so a record already known to be malformed would "overage" by construction, invalidate the pricing version, and fail every subsequent ENFORCED admission on that (route, provider, pricing_version) triple. Taking a route offline on the strength of a value the validator refuses in the very next statement is the disproportionate blast radius AZ-28j exists to prevent.

- `genuine := SettlementMoney{`: A GENUINE overage still trips it, malformed record or not: the mispricing is real either way (AZ-28j's second half).
- `for _, tc := range []struct {`: The gate is on the two OPERANDS, not on "no field anywhere is negative". A record with a real `rated > ceiling` and an unrelated malformed money field is still a real mispricing, and AZ-28j says so in as many words. An over-broad gate would suppress the trip here and leave the route serving.
- `phantom := SettlementMoney{`: The third operand input is not a money field at all: RatedActualKnown is a fact ABOUT the left operand. AT-28l says `¬known ⇒ rated_actual = 0`, so a record carrying `known = false` and a non-zero rated figure is asserting a number it simultaneously says does not exist. Comparing THAT against the ceiling is evidence of a corrupt record, not of a mispriced route, and invalidating a pricing version on the strength of it would fail every subsequent ENFORCED admission on the triple for no pricing reason.

### `TestReplayHorizonGuardsCreationOnly`

TestReplayHorizonGuardsCreationOnly pins AZ-18/AZ-19. The horizon guards row CREATION; inverting it would 410 on operations that already settled and make reconciliation report drift that does not exist. A live (ACTIVE/STRANDED) row is equally exempt: refusing a stale Capture against a live hold would leave that hold stranded forever for a retention reason.

- `if d := CheckReplayHorizon(staleAge, horizon, skew, RowTerminal); !d.Admit || d.Code != CodeStoredResult {`: A TERMINAL row has a stored result, so the horizon is bypassed by returning it.
- `if d := CheckReplayHorizon(staleAge, horizon, skew, RowLive); !d.Admit || d.Code != CodeContinueProcessing {`: A LIVE row has NO stored result — it is ACTIVE or STRANDED and still awaiting resolution — so it must be admitted to CONTINUE PROCESSING. Answering CodeStoredResult here would tell the caller its operation had already been applied, so a stale-but-valid Capture would be acked without ever settling the hold, stranding it forever while everyone believed it was resolved.
- `if CheckReplayHorizon(-(skew + 1), horizon, skew, RowTerminal).Admit {`: The epoch check precedes the presence exemption: a future epoch is an indefinite replay licence whatever the row says.

### `TestRetentionPolicyOrdering`

TestRetentionPolicyOrdering pins AZ-11/AZ-I10. A tombstone reaped inside the replay horizon lets a delayed authorize create a NEW authorization over an already-compensated operation.

- `for _, f := range []func(*RetentionPolicy){`: A non-positive window is inverted, not lenient: a zero replay horizon rejects every operation and a zero retention reaps every tombstone.

### `TestAdmissionRefusalsAreDistinguishable`

TestAdmissionRefusalsAreDistinguishable pins AZ-31: 503 for unavailability is never collapsed into 402. Telling a funded customer to buy credits because billing was unreachable is an accuracy failure, not a UX nit.

### `coreFor`

coreFor builds a well-formed semantic core for op. Tests mutate a field to produce divergence rather than declaring a relation, so the resolver always DERIVES what it acts on (AZ-20c).

### `baseCaptureMoney`

baseCaptureMoney is a valid capture: charge equals the rated cost, which is under the ceiling, so no loss and no breaker obligation. A capture always has a rated figure — you rated it in order to charge it.

### `baseReleaseMoney`

baseReleaseMoney is a valid release: the provider reported the interaction cost nothing, so the rated figure is a KNOWN zero and no loss was absorbed.

### `releaseMoney`

releaseMoney builds a release money record with the evidence coherence the caller asks for, so tests state the evidence they mean rather than inheriting a default that may not match.

- `}`: no loss amount to record

### `resolutionFor`

resolutionFor builds a canonical typed payload for a resolution op. Because the semantic core AND the money record are both derived from it, a test cannot accidentally assert one thing for equality and another for money.

### `baseRequest`

baseRequest builds an equal-payload request: stored and incoming payloads match because they are the same content, not because a flag says so.

### `withMoney`

withMoney replaces the incoming (and stored, to keep them equal) money record.

### `withDivergentPayload`

withDivergentPayload makes the incoming payload differ in one money field.

- `in.Money.RatedActual = Cents(41)`: A different charge is a different financial statement — the clearest possible divergence, and one the money validator still accepts so the test exercises the payload rule rather than the amount guard.
- `return r`: Cancel and Strand have empty cores, so nothing can diverge; leave as is and let the caller's expectation reflect that.
- `r.IncomingCore = diverge(r.IncomingCore, core[0])`: Diverge a field this operation actually compares. Picking a fixed name silently produced NO divergence for Authorize, whose core does not include customer_charge — so the divergent-retry assertions passed vacuously.

### `withNoStoredPayload`

withNoStoredPayload models "nothing stored yet" (PayloadNA).

### `TestValidationPrecedence`

TestValidationPrecedence pins the one normative guard order (ADR-0001 §7). Two guards can fire on the same request, and which one answers changes what the caller does next — so the order is contract, not implementation detail.

- `r := baseRequest(AuthorizationCaptured, OpCapture)`: A far-future epoch beats everything, including a stored terminal result.
- `r = baseRequest(AuthorizationCaptured, OpCapture)`: A stored terminal result beats the replay horizon (AZ-19).
- `for _, op := range []AuthorizationOp{OpCapture, OpRelease, OpStrand} {`: unknown_authorization beats the replay horizon for the operations that never create a row: a stale Capture must read as a settlement bug, not a retention artefact.
- `for _, op := range []AuthorizationOp{OpAuthorize, OpCancel} {`: The horizon does apply to the two operations that DO create a row.
- `r = withMoney(baseRequest(AuthorizationActive, OpCapture), SettlementMoney{`: The amount guard runs last, and only once the transition is legal. RatedActualKnown is set because AT-28l makes it true on EVERY capture: a capture rated the usage in order to charge for it. Without it the record asserts a figure it also says does not exist, which is a corrupt record rather than the ceiling overage this case is about.
- `r = withMoney(baseRequest(AuthorizationCancelled, OpCapture), SettlementMoney{`: A refused capture over a tombstone is decided by the transition table, not the amount guard — the state conflict is the more specific answer.

### `TestReleaseMoneyIsValidated`

TestReleaseMoneyIsValidated pins AZ-28i. ResolveOperation used to return immediately for every non-Capture operation, so a Release NEVER reached money validation — and the test suite's own fixture proved it, because it reused a capture money record carrying a non-zero customer charge for Release and the Release succeeded.

- `r := withMoney(baseRequest(AuthorizationActive, OpRelease), SettlementMoney{`: A release that charges the customer is impossible.
- `r = withMoney(baseRequest(AuthorizationActive, OpRelease),`: The AT-28d evasion path: a release absorbing an evidenced provider cost while classifying it as NONE.
- `r = withMoney(baseRequest(AuthorizationActive, OpRelease),`: Correctly classified, it is accepted and the loss becomes an obligation.
- `bare := baseRequest(AuthorizationActive, OpRelease)`: A release with no payload at all asserts nothing verifiable.
- `crossed := baseRequest(AuthorizationActive, OpRelease)`: A Release carrying a CAPTURE payload is noncanonical, not divergent.
- `incomplete := baseRequest(AuthorizationActive, OpRelease)`: A release missing its reason/evidence is refused (AZ-I3).

### `TestCanonicalityGatesStoredResult`

TestCanonicalityGatesStoredResult pins AZ-20h and AZ-20g together — the two halves of the same hole.

A Release carrying a CAPTURE payload whose other fields matched a stored capture used to be answered `200 stored`: canonicality ran at step 7, AFTER the stored-result short-circuit at step 2, and `resolution` was absent from the semantic core so the two payloads compared EQUAL. The result was that a message asserting the opposite financial outcome was acknowledged as an already-applied duplicate.

Both fixes are asserted: the check now runs before the short-circuit, and the resolution kind is part of the core so the comparison would diverge anyway.

- `crossed := baseRequest(AuthorizationCaptured, OpRelease)`: A stored CAPTURED authorization, and a Release arriving with a payload whose every other field matches it.
- `mismatched := *stored`: a CAPTURE payload, carried by a Release
- `if !contains(SemanticCoreFor(OpRelease), "resolution") {`: AZ-20g is the second, independent half: the resolution kind is part of the semantic core, so two payloads differing ONLY in kind diverge.

  This needs its own scenario. Above, the stored payload is itself a capture (the row is CAPTURED), so stored and incoming genuinely match — which is exactly why precedence has to do the work there. Here the stored payload is a release and the incoming one a capture, and the comparison must say so.
- `futureAndCrossed := crossed`: Epoch sanity still precedes canonicality: a far-future epoch is rejected before anything is parsed.
- `fenced := baseRequest(AuthorizationActive, OpCapture)`: Fence precedence still precedes the transition table for canonical messages, so that relative order is unchanged too.
- `replay := baseRequest(AuthorizationCaptured, OpCapture)`: A canonical, genuinely equal replay still short-circuits to the stored result — the fix must not break legitimate idempotency.

### `TestEstimatedLossBound`

TestEstimatedLossBound pins AT-28k, the zero-rated heuristic case.

`rated_actual` is what the catalog computed from OBSERVED usage. When usage is unobservable — a stream truncated before any usage block arrived — there is no rated figure, and `loss_estimate` is the only quantity there is. Bounding it by a zero `rated_actual` would forbid the exact outcome ESTIMATED exists for, so the zero case is bounded by the authorization ceiling instead.

- `withRated := releaseMoney(true, USD(1), EvidencePartial, LossEstimated, Cents(50))`: Rated figure present: the estimate may not exceed it.
- `noRated := releaseMoney(false, 0, EvidencePartial, LossEstimated, USD(1))`: No rated figure: the estimate is bounded by the ceiling, not by zero.
- `empty := noRated`: A zero estimate asserts nothing.

### `TestCaptureEstimatedLossIsBounded`

TestCaptureEstimatedLossIsBounded is the regression for an UNBOUNDED loss_estimate on a CAPTURE.

AT-28k's bound lived inside Validate's ResolutionRelease arm, so nothing applied it to a capture. The reachable shape was ordinary: a settlement that stayed under its ceiling (`rated <= authorized`, so the overage arm never runs and loss_kind is legitimately not REALIZED), classified ESTIMATED on partial evidence — which AT-28a expressly admits on a CAPTURE and AT-28b explains, because a truncated stream still prices the part that arrived and that figure is a FLOOR under a cost we cannot pin down. Nothing bounded the estimate: the shape check only requires it to be the single populated column and non-negative. So an arbitrarily large figure validated, persisted, and came back out of GET /internal/v1/authorizations/{id} as a settled money record — a platform-loss number with no evidence behind it, on an operational dashboard AT-28's whole discrimination exists to keep honest.

The bound is AT-28k's, not an invention: CAPTURE implies a rated figure exists (AT-28l), so the `rated_actual_known` branch is the operative one and the estimate is bounded by `rated_actual`.

- `base := SettlementMoney{`: A capture under its ceiling, classified ESTIMATED, in the shape the WIRE carries: evidence_kind omitted, because AZ-6b leaves it empty on a capture and AT-28l says an omitted kind constrains nothing. This is a legitimate settlement and must stay legitimate.
- `atBound := base`: The estimate may equal the rated figure it bounds, and no more.
- `for _, estimate := range []Amount{Cents(101), USD(2), USD(1000), USD(1_000_000)} {`: THE BUG. Without the bound every one of these validates.
- `withKind := base`: A CAPTURE carrying an explicit evidence_kind is noncanonical whatever its loss classification (AZ-6b/AT-19c: empty on a capture), so it never gets as far as the money guard.
- `canonical := base // EvidenceUnspecified, as a capture carries on the wire`: THE CANONICAL SHAPE, end to end. This is the one that matters: the wire form of an ESTIMATED capture omits evidence_kind, so it IS constructible and the numeric bound is the only thing standing between an unbounded platform-loss figure and the database.

  AT-28l's rules "apply only once a kind is stated", so an omitted kind does not fall foul of `ESTIMATED => partial`. That is what makes AT-28a's CAPTURE x ESTIMATED cell reachable at all; requiring PARTIAL even when the field is absent would have made a combination two ADR rules expressly admit impossible to express.
- `canonical := base`: EvidenceUnspecified, as a capture carries on the wire
- `knownZero := SettlementMoney{`: The two AT-28l coherence rules that come with the bound hold on a capture too: a KNOWN-ZERO cost has nothing to estimate, and a zero estimate asserts nothing.
- `releaseNoKind := SettlementMoney{`: The relaxation that makes the canonical shape reachable accepts an OMITTED evidence_kind for ESTIMATED. AT-28l scopes omission to the records that "make no evidence statement at all — a CAPTURE ... and a SHADOW_OBSERVATION", so the other two resolutions must not have gained anything. They have not, and it is asserted rather than assumed, because the relaxed branch itself does not test `res`.

  A RELEASE is refused twice over, by rules that already existed: AT-19c requires it to STATE an evidence kind, so an omitted one is refused before the loss classification is even reached.
- `bare := baseRequest(AuthorizationActive, OpRelease)`: End to end too: ValidateShape refuses it at canonicality, before the guard.
- `shadow := SettlementMoney{`: A SHADOW_OBSERVATION never had an authorization to lose anything against, so AT-28a admits only NONE. The relaxation does not reach it.

### `TestReleaseAmountGuardNamesTheRelease`

TestReleaseAmountGuardNamesTheRelease pins the refusal CODE, not just the status. Step 7's fallback set `capture_conflict` unconditionally, so a malformed RELEASE was answered with the name of an operation it never performed — while `release_conflict` already existed and was already what the RELEASED x divergent cell used. The code is a typed vocabulary the core-side client branches on, and naming the wrong half of the settlement path sends whoever reads the page to the wrong place.

- `bad := withMoney(baseRequest(AuthorizationActive, OpRelease),`: A release absorbing an evidenced cost while classifying it NONE: refused by the money guard, on a release.
- `badCapture := withMoney(baseRequest(AuthorizationActive, OpCapture), SettlementMoney{`: A malformed CAPTURE keeps naming the capture. (EvidenceUnspecified: a capture leaves the kind empty on the wire, AZ-6b.)
- `overCeiling := withMoney(baseRequest(AuthorizationActive, OpRelease), SettlementMoney{`: AZ-28's ceiling code is keyed on the FAULT rather than the operation, so a charge above the ceiling keeps it whichever resolution asserted it.

### `TestNonOverageCaptureErrorDoesNotTripBreaker`

TestNonOverageCaptureErrorDoesNotTripBreaker pins AT-28f. The failure branch used to discard validation's obligations and unconditionally install TripOverageBreaker, so any under-ceiling formatting or loss-classification mistake tripped the PRICING breaker — failing every subsequent ENFORCED admission on that route for a reason unrelated to pricing.

- `overAndMalformed := SettlementMoney{`: A genuine overage DOES trip it, even when the record is otherwise malformed — the mispricing is real either way. Malformed in its LOSS record, but its rated figure is real — AT-28l makes `known` true on every capture. That distinction is the whole point: the breaker keys on a genuine `rated > ceiling`, and a rated figure the record itself repudiates (`known = false`) is not one.

### `TestExposureBoundEqualsCeiling`

TestExposureBoundEqualsCeiling pins AT-28h: the bound IS the ceiling, and a zero ceiling cannot bound anything.

### `TestFencePrecedesPayloadEquality`

TestFencePrecedesPayloadEquality pins the AZ-22-over-AZ-12 ruling. Because every redelivery carries the stored envelope's own fence (AT-19), a lower fence can only come from a genuinely fenced-out writer — so absorbing it as an idempotent no-op would hide a split-brain finalizer.

- `r := baseRequest(AuthorizationActive, OpCapture)`: Equal fences are fine, and a HIGHER fence is the legitimate successor.
- `for _, op := range []AuthorizationOp{OpAuthorize, OpCancel, OpStrand} {`: Fencing does not apply to the unfenced operations.

### `TestHighestFenceAdvancesOnRefusedOperations`

TestHighestFenceAdvancesOnRefusedOperations pins AZ-22d, and the third arrival is the whole point.

Fencing has to be STATEFUL: a higher-fenced operation that is refused by terminal-state precedence still proves a later finalizer generation existed. If billing only records the fence of operations it ACCEPTS, that proof is discarded, and an INTERMEDIATE fence arriving afterwards is wrongly treated as current — so the stale writer that fencing exists to stop gets through.

- `first := baseRequest(AuthorizationActive, OpCapture)`: Arrival 1: fence 5 captures. Highest becomes 5.
- `second := baseRequest(state, OpRelease)`: Arrival 2: fence 9 releases. It is REFUSED (already captured) — but the fence must still advance to 9.
- `third := baseRequest(state, OpCapture)`: Arrival 3: fence 7 — the intermediate generation. It MUST now be fenced out. Had arrival 2 not advanced the fence, 7 > 5 would have passed the precedence check and been answered on state grounds instead, hiding the split-brain.
- `absent := baseRequest(AuthorizationAbsent, OpCapture)`: The fence never advances on an ABSENT row: there is no authorization for a generation counter to belong to.
- `for _, op := range []AuthorizationOp{OpAuthorize, OpCancel, OpStrand} {`: Nor on the unfenced operations, which carry no token at all.
- `bad := baseRequest(AuthorizationActive, OpCapture)`: An invalid epoch is not evidence of a generation either.

### `TestCrossKindFencedRaces`

TestCrossKindFencedRaces covers the two races the reviewer called out: Capture/Capture and Capture/Release between finalizers holding different fences. The invariant in both directions is that the FIRST terminal result stands and the loser is refused — money never moves twice and never reverses.

### `TestDelayedOperationsAfterTerminalSettlement`

TestDelayedOperationsAfterTerminalSettlement covers the arrivals the doc table previously left to the Go table alone: a delayed Authorize and a delayed Strand landing after the attempt already settled.

- `r := baseRequest(terminal, OpStrand)`: A delayed Strand must never re-open a settled authorization.
- `r = baseRequest(terminal, OpAuthorize)`: A delayed Authorize over a terminal row: equal payload returns the stored result, except over a tombstone, which always refuses.
- `r = withDivergentPayload(r)`: A divergent delayed Authorize never wins.

### `TestCommitBeforeResponseCrash`

TestCommitBeforeResponseCrash models the crash that the whole idempotency design exists for: billing committed a terminal result, the response never reached core, and core retried. The retry must observe the committed state and return it — money must not move a second time.

- `retry := baseRequest(committed.Next, op)`: The response is lost; core retries the identical operation.

### `payloadEqualFor`

payloadEqualFor returns the payload relation a faithful retry carries.

### `TestAuthorizationIdempotencySpecs`

- `for _, s := range specs {`: Cancel has no money semantics to diverge on, so its semantic core is empty by design (AZ-13 cannot fire for it).
- `required := map[AuthorizationOp][]string{`: Anything excluded from a core is a field the protocol promises not to notice, so the money-bearing and version-bearing fields must be in it. A retry differing only in currency, pricing version or loss classification is a different financial statement even when the charged amount matches.
- `"execution_id", "release_reason", "evidence_kind",`: EX-3 requires execution_id on every resolution, so a Release that omits it cannot be matched to its attempt.

### `TestExclusionListAndSemanticCoresAreDisjoint`

TestComparePayloadsIsDerived pins that the payload relation is COMPUTED from the semantic cores rather than supplied. A test that hands the transition table its own answer proves nothing about equality detection. TestExclusionListAndSemanticCoresAreDisjoint pins AZ-20d, which had no test at all: "every wire field is either in a semantic core or on the declared exclusion list. A field that is in neither is indistinguishable from an oversight."

Two properties, both cheap and both exact. A field may not be on BOTH lists — that is a contradiction, not a redundancy, because one says "this changes the financial statement" and the other says "the protocol promises not to notice it". And `deadline_at` in particular must be on the exclusion list rather than simply absent: AZ-23 gives its expiry no financial meaning and billing has no timer that releases a hold, so two authorizations differing only in deadline assert the same money — but "we thought about it and it does not matter" and "we forgot" look identical from outside unless it is written down.

### `TestComparePayloadsIsDerived`

- `stored := map[string]string{}`: Built FROM the core so the fixture cannot drift behind it: a hardcoded map silently became divergent-by-omission when the core widened, which made the equality assertions fail for the wrong reason.
- `for _, field := range []string{`: Each money-bearing or version-bearing difference must be detected.
- `missing := map[string]string{}`: A missing field is divergent, not equal: an absent field is not a matching field.
- `if got := ComparePayloads(core, nil, stored); got != PayloadNA {`: No stored payload at all is PayloadNA, not equality.
- `extra := map[string]string{}`: A field outside the core is ignored (op_id, timestamps, headers).
- `if got := ComparePayloads(SemanticCoreFor(OpCancel), map[string]string{}, map[string]string{"x": "y"}); got...`: Cancel's empty core makes every cancel retry equal by construction.

## ledger_test.go

The ADR-0003 §8 worked examples

Each example encodes the document's own before/after tables. The assertion is the ledger identity (LG-I1) plus the stated per-account values. If a document table and this fixture disagree, one of them is wrong and the test says which number does not add up.

TODO(B2): replace the snapshot fixtures above with the real typed operations. Each worked example becomes: build the wallet, run the operation sequence through the service, and assert CheckInvariants() after every commit plus the documented per-account values. The numbers in this file are the oracle.

TODO(B2): add a concurrency property test — N goroutines issuing ReserveAuthorization/Capture/Release against one wallet, asserting LG-I1 through LG-I7 after every commit and that reserved never exceeds Σ grant_remaining.

TODO(B4a): drive dispute ingestion end to end and assert the LG-13 provenance for both the pre- and post-repayment win, including a wallet with debt from two disputes repaid by three deposits.

TODO(B4b): drive the refund saga and assert that a grant which becomes ineligible between reservation and settlement aborts the saga rather than producing a partial refund (LG-26).

### `assertBalanced`

assertBalanced runs every ADR-0003 invariant over a snapshot and reports each violation with its rule id and the arithmetic that failed.

### `assertViolates`

assertViolates asserts the checker CATCHES a specific broken rule. Without these, every invariant test is vacuous: a checker that returns nil unconditionally would pass all the assertBalanced calls in this file.

### `TestGrantRemainingEquation`

- `g := lot("g", USD(100), USD(30), USD(5), USD(2), USD(10), USD(20))`: LG-2. Restorations are additive, so remaining may exceed original — every reader must expect that.
- `huge := GrantLot{ID: "huge", Original: MaxAmount, Restorations: MaxAmount}`: Overflow is reported, not wrapped.

### `TestEffectSignsAreConstrained`

- `if (Effect{EffectDepositCredit, "z", 0}).ValidateSign() {`: A zero-amount effect breaks one-effect-per-economic-event.

### `TestInvariantCheckerCatchesStructuralCorruption`

TestInvariantCheckerCatchesStructuralCorruption is the anti-vacuity test: an identity that "holds" over duplicate lots, unknown effect types or wrapped totals is not evidence of anything.

### `TestDebtHistoryInvariantSign`

TestDebtHistoryInvariantSign pins the LG-I7 correction. The invariant is

```text
P + C = I − D
```

A compensation REDUCES debt, so it sits on the same side as a repayment. The earlier P − C = I − D form let a compensated dispute leave the account looking short by twice the compensation.

- `w := WalletSnapshot{`: Increase 30, repay 10, compensate the outstanding 20 -> debt 0. I = 30, P = 10, C = 20, D = 0.  P + C = 30 = I − D.

  Note g3: LG-13 step 3 restitutes the 10 the customer actually paid as a grant. Building this fixture without it is what surfaced the omission — the identity came out 10 short, which is exactly the customer-visible loss the restitution rule exists to prevent.
- `assertBalanced(t, "compensated debt history", w)`: Verify the sign convention explicitly: under the WRONG P − C form the expected debt would be 30 − 10 + 20 = 40, not 0.
- `bad := w`: A history that does not sum to the stored account is caught.
- `negMove := w`: A negative movement amount is caught: the kind carries the direction.
- `orphan := WalletSnapshot{OutstandingDebt: USD(5)}`: Debt with no history at all is caught.

### `TestAllocationOrderIsTotal`

TestAllocationOrderIsTotal pins LG-10 and LG-I13: the tuple must be a total order, so two concurrent allocations under the wallet lock produce identical plans.

- `{ID: "b", SpendPriority: 0, ExpiresAtUnix: 0, CreatedAtUnix: 1},`: never expires -> last within its priority
- `{ID: "e", SpendPriority: 0, ExpiresAtUnix: 50, CreatedAtUnix: 0},`: tie broken by id
- `if lots[0].ID != "d" {`: The input must not be mutated — the planner reads a snapshot.
- `for i := range lots {`: Totality: the comparator must be antisymmetric for every pair, or two concurrent planners can disagree.

### `TestSplitDepositRepaysDebtFirst`

- `if _, err := SplitDeposit(-USD(1), 0); !errors.Is(err, ErrNegativeInput) {`: Negative input errors rather than clamping: clamping turns a caller's sign error into a silently smaller deposit.
- `split, _ := SplitDeposit(USD(50), USD(30))`: LG-9: a split that repays debt renders two effects so provenance lives in the ledger itself.

### `TestSplitDepositAcrossMultipleDebtSources`

TestSplitDepositAcrossMultipleDebtSources pins LG-11a. A wallet can owe against several disputes at once, so "repay debt first" needs a total order — and the attribution matters, because only some obligations may later be disputed successfully.

- `ordered := DebtRepaymentOrder(sources)`: Order is oldest-first, then source_id.
- `if sources[0].SourceID != "dis-b" {`: The input is not mutated.
- `split, err := SplitDepositAcrossSources(USD(45), sources)`: A 45 deposit clears dis-a (30) then partially dis-b (15).
- `shuffled := []DebtSource{sources[2], sources[0], sources[1]}`: Determinism: the plan is a pure function of (amount, sources), whatever order the caller happened to hold them in.
- `big, _ := SplitDepositAcrossSources(USD(100), sources)`: Over-payment leaves the remainder spendable.

### `TestCompensationNeverDrivesDebtNegative`

TestCompensationNeverDrivesDebtNegative pins LG-13. The naive alternative — reversing the debt increase unconditionally — sets outstanding_debt to -30 in the post-repayment case and silently keeps money the customer paid.

- `for id, revoked := range tc.in.Provenance.Revoked {`: LG-I9: restorations equal the exact per-lot revocations.
- `if plan.DebtReduction+restituted != tc.in.Provenance.DebtCreated {`: LG-13: reduction plus restitution equal the debt created — nothing is invented and nothing is lost.

### `TestCompensationRejectsCorruptProvenance`

TestCompensationRejectsCorruptProvenance pins LG-13a. StillOutstanding must ERROR rather than clamp: a clamp hides the corruption and then hands the customer a restitution larger than the debt that ever existed — a wrong balance that balances.

- `mismatched := ReversalProvenance{`: A = Σrevoked + debt_created must hold.
- `neg := ReversalProvenance{DisputeID: "d", Amount: -USD(1)}`: Negative components are rejected.

### `TestRestitutionExpiryTerms`

TestRestitutionExpiryTerms pins LG-13's terms handling: a future or absent expiry is preserved exactly, and an already-elapsed one gets an explicit restitution lifetime, because restituting expired money is not restitution.

### `TestCompensationRedirectsUnavailableLots`

TestCompensationRedirectsUnavailableLots resolves the LG-13/LG-14 conflict: restore the exact revocation, but never into a lot that can no longer hold value. Per-lot exactness (LG-I9) is preserved across the redirect.

- `if problem, ok := rg.Validate(); !ok {`: LG-14b: a replacement grant is a full specification, not a bare amount — a lot with no kind, no lifetime and no link to what it replaces is a lot no reconciliation can trace.
- `for id, revoked := range in.Provenance.Revoked {`: LG-I9 still holds per lot across the redirect.

### `TestRefundEligibility`

TestRefundEligibility exercises LG-22 and, in particular, LG-23 — the refund-after-debt rule, which is the condition most likely to be dropped because it looks like an edge case.

- `spent := base`: R2 reads the LOT's own SpendAllocations column. A caller that could supply its own "settled spend" figure could supply zero.
- `held := base`: LG-24: a reservation is caught by R3, not R2 — a reservation may still be released, whereas a settled allocation never un-settles.
- `broken := base`: An un-computable lot fails closed rather than falling through.
- `all := RefundRequest{`: All eight reasons are reported at once so support can name every one.

### `TestPlanDownwardCorrection`

TestPlanDownwardCorrection pins LG-18/LG-19: restore the original lots in reverse of the STORED original allocation order, capped per lot, cumulatively across prior corrections.

- `order := []ChargeAllocation{`: The stored order the charge actually consumed: g5 then g6.
- `plan, err := PlanDownwardCorrection(order, nil, USD(20))`: Example 5: correction of 20 refills g6 (15) then g5 (5).
- `if _, err := PlanDownwardCorrection(order, nil, USD(56)); !errors.Is(err, ErrCorrectionExceedsCharge) {`: LG-19: a correction may not exceed the original charge.
- `plan, err = PlanDownwardCorrection(order, nil, USD(55))`: A full correction returns everything, in reverse order.
- `corrected := []ChargeAllocation{`: LG-19 cumulative cap: evidence genuinely arrives twice, so a second correction must be capped against what the first already restored.
- `if len(plan) != 1 || plan[0].GrantID != "g5" || plan[0].Amount != USD(35) {`: g6 is exhausted, so everything must land on g5.
- `plan, err = PlanDownwardCorrection(order, map[string]bool{"g5": true}, USD(20))`: LG-14: an unavailable lot routes to a replacement grant rather than silently losing the customer's money.
- `if _, err := PlanDownwardCorrection(order, nil, -USD(1)); !errors.Is(err, ErrNegativeInput) {`: Corrupt input is rejected, not clamped.
- `if p, err := PlanDownwardCorrection(order, nil, 0); err != nil || len(p) != 0 {`: A zero correction is a no-op, not an error.

### `TestPlanDownwardCorrectionUsesStoredOrder`

TestPlanDownwardCorrectionUsesStoredOrder pins LG-18a. Recomputing the order from the current lots would refill lots the charge never touched, because expiry, refunds and later deposits all change what AllocationOrder returns today.

- `stored := []ChargeAllocation{`: The charge consumed g_old then g_new. Since then a lot with an even earlier expiry arrived, so today's AllocationOrder would put it first.
- `for _, p := range plan {`: A lot that was never part of the charge can never receive a restoration.

### `TestLedgerOpsAreClosedAndKeyed`

- `if op.BalancingMutation == "" {`: LG-27/LG-28: an operation that writes a signed effect and states no balancing lot/debt movement cannot satisfy LG-1.
- `reachable := map[EffectType]bool{}`: Every effect type must be reachable through some typed operation — otherwise it is a row nothing can legitimately write.

### `TestMergeMovesValueAndDebtIndependently`

TestMergeMovesValueAndDebtIndependently pins LG-28, and asserts LG-1 on BOTH wallets. A merge modelled as one symmetric debit/credit pair mis-signs every merge of a subject that owes money — which is exactly the merge most likely to happen, since consolidating a delinquent org into a healthy one is a common reason to merge at all.

- `plan := MergePlan{`: A pure debtor merge: the losing subject holds no spendable value and owes 30 against one dispute.
- `from.Effects = append(from.Effects, mustEffectsFrom(t, plan)...)`: Apply the plan to both wallets.
- `if got := into.DebtBySource["dis-1"]; got != USD(30) {`: LG-28a: the obligation keeps its identity across the subject boundary, so a later won dispute on dis-1 can still compute its compensation.
- `fromEffects := mustEffectsFrom(t, plan)`: The signs are the point: debt leaving RAISES the loser's balance and debt arriving LOWERS the gainer's. A symmetric pair would move both the same way.
- `valuePlan := MergePlan{`: A pure value merge moves in the opposite directions.
- `for _, tc := range []struct {`: Preconditions. Note that "value AND debt together" is NOT here — see TestMergeCarriesValueAndDebtTogether.

### `TestMergeCarriesValueAndDebtTogether`

TestMergeCarriesValueAndDebtTogether pins the removal of the V>0 && D>0 refusal, and is the reason the four-effect decomposition exists.

The refused state is REACHABLE: revocation is scoped to the reversed deposit's own lots (LG-12), so a chargeback on one deposit creates debt while an entirely unrelated healthy deposit still holds spendable value — exactly the wallet in worked example 4. Refusing that combination left those subjects permanently unmergeable, and the "settle the debt from the value first" rationale does not hold either, because LG-11 repays debt from DEPOSITS, not by liquidating existing grants.

- `if got := mustEffectsFrom(t, plan); len(got) != 2 {`: All FOUR effects appear, two per wallet, with opposite signs per quantity.
- `from := WalletSnapshot{`: The losing wallet: a healthy 25 lot plus 35 of debt from two disputes.
- `fromAfter := from`: Apply. The losing subject's lot is zeroed by the value allocation; the gaining subject receives one transfer lot.
- `{ID: "g_healthy", Original: USD(25), MergeTransfersOut: USD(25),`: The transferred value leaves via merge_transfers_out, NOT expiries: the money still exists on the gaining subject (LG-28c).
- `assertBalanced(t, "mixed merge: from after", fromAfter)`: LG-I15: the identity holds independently on BOTH wallets.
- `if len(intoAfter.DebtBySource) != 2 {`: LG-28a: BOTH obligations arrive with their own identities intact, not as one 35 aggregate. This is what lets dis-a be won independently of dis-b.
- `prov := ReversalProvenance{`: And a later won dispute on dis-a alone computes against 30, not 35.

### `TestMalformedDebtMovementsAreRejected`

TestMalformedDebtMovementsAreRejected pins LG-6a: a movement missing its kind, amount or either provenance id cannot be attributed to an obligation, so it vanishes from the per-source LG-I7 reconciliation that would have caught it.

- `w := WalletSnapshot{`: A malformed movement inside a wallet is an LG-I7 violation.

### `TestDebtIsReconciledPerSource`

TestDebtIsReconciledPerSource pins the LG-I7 per-source rule. Two obligations whose errors cancel out satisfy an aggregate check while making LG-13 compute the wrong compensation for each of them — so the aggregate check alone is not enough.

- `cancelling := base`: Errors that CANCEL in aggregate: dis-a over-declared by 10, dis-b under-declared by 10. Total is still 50, so an aggregate-only check passes and every per-source compensation is wrong.
- `missing := base`: An obligation in the history but absent from the declared breakdown.
- `invented := base`: An obligation declared with no history at all.
- `over := base`: Over-repaying one obligation is caught even when the total still matches.

### `TestManualAdjustmentArithmetic`

TestManualAdjustmentArithmetic pins LG-27a. Checking only "credit xor debit" let the signed effect and the balancing mutation disagree on the AMOUNT, so an adjustment could write a +100 effect while creating a 10 lot — breaking LG-1 directly, on the one operation with no upstream event to reconcile against.

- `{"credit amount mismatch", ManualAdjustmentPlan{AdjustmentID: "a", SignedAmount: USD(100),`: The arithmetic cases LG-27a adds.

### `baseCorrectionState`

baseCorrectionState is the ADR-0002 §8 worked baseline: a CAPPED settlement. Rated 80 against a ceiling of 60, so the charge was 60 and 20 of platform loss was booked at settlement time.

### `TestLateEvidenceWorkedReductions`

TestLateEvidenceWorkedReductions pins the two cases the ruling requires, both on the capped baseline above (charge 60, rated 80, booked loss 20).

```text
revised 70 -> reduce booked loss 20 -> 10
revised 45 -> reduce booked loss to zero AND issue a 15 customer credit
```

Both are DOWNWARD against the settled RATED amount (AT-37a). Measured against the settled CHARGE instead, 70 > 60 reads as upward and books a fictional new loss on a revision that actually shrank it.

- `res, outcome := ProcessLateEvidence(st, LateEvidenceRecord{`: Case 1: revised to 70. Loss shrinks 20 -> 10, no credit owed.
- `LossKind: LossRealized, LossAmount: USD(10),`: Cumulative loss is still positive, so the classification is REALIZED, not NONE (AT-37i): the loss is smaller, not absent.
- `if !res.Obligations.TripOverageBreaker {`: 70 still exceeds the 60 ceiling, so the pricing version is still wrong for this route and the breaker still owes a trip. The mispricing shrank; it did not go away. (The trip is idempotent in effect — re-invalidating an already-invalid pricing version is a no-op.)
- `res2, outcome2 := ProcessLateEvidence(st, LateEvidenceRecord{`: Case 2: revised to 45. Loss to zero AND a 15 credit.
- `for _, r := range []LateEvidenceResult{res, res2} {`: A reduction and a new booking are mutually exclusive on one record: a single revision moves the cumulative loss in exactly one direction.
- `res3, outcome3 := ProcessLateEvidence(st, LateEvidenceRecord{`: Upward still works on the same baseline: revised 90 -> cumulative loss 30, already booked 20, so a +10 increment.

### `TestLateEvidenceIsStateOwnedAndIdempotent`

TestLateEvidenceIsStateOwnedAndIdempotent pins AT-37f/AT-37g.

The previous version of this test varied PriorBookedLoss between the first submission and the "replay", so it never tested a replay at all — it described two different corrections. Baselines and prior totals now come from billing-owned state, and the replay resubmits the IDENTICAL record.

- `res, outcome := ProcessLateEvidence(st, ev)`: First application: cumulative loss 10, nothing booked yet, increment 10.
- `st2, err := st.Apply(res)`: Commit it — the atomic write of AT-37g.
- `replayRes, replayOutcome := ProcessLateEvidence(st2, ev)`: TRUE replay: the byte-identical record against the committed state.
- `st3, err := st2.Apply(replayRes)`: Re-applying the stored result is a no-op on the totals.
- `divergent := ev`: DIVERGENT retry: the same evidence id asserting a different rated cost.
- `second := ev`: A genuinely NEW evidence id with the same assertion is applied, and the increment is computed from committed state — not re-booked in full.

### `TestLateEvidenceUpwardAfterCreditIsPlatformLoss`

TestLateEvidenceUpwardAfterCreditIsPlatformLoss pins AT-37c. Once a credit is issued it is never clawed back, so later upward evidence is absorbed entirely by the platform.

- `res, outcome := ProcessLateEvidence(st, LateEvidenceRecord{`: First: revised 45 issues a 15 credit and clears the loss.
- `res2, outcome2 := ProcessLateEvidence(st, LateEvidenceRecord{`: Then: later evidence says the rated cost was really 70.

  The customer's effective net payment stays 45 — the 15 credit is NOT clawed back — so the whole 70 − 45 = 25 is platform loss.
- `st2, err := st.Apply(res2)`: Committing it never lowers the issued credit.
- `clawback := res2`: A hand-built result that would claw the credit back is refused by Apply.

### `TestLateEvidenceRequiredFields`

TestLateEvidenceRequiredFields pins the identity fields and the baseline sanity checks, all read from owned state.

- `for _, tc := range []struct {`: Corrupt owned state is refused too — a wrong baseline makes every derived figure meaningless.
- `wrongKind := good`: The asserted classification must match the derived cumulative loss.
- `capped := baseCorrectionState()`: AT-37i: a downward revision that still leaves cumulative loss is REALIZED, not NONE.

### `TestMergePreservesSourceLotTerms`

TestMergePreservesSourceLotTerms pins LG-28c/LG-28d. Transferred value leaves via merge_transfers_out — never expiries — and each source lot produces its own destination lot so its terms survive.

- `dest := plan.DestinationLots()`: One destination lot per source lot — never one aggregate.
- `if l.RefundableUntilUnix != 0 {`: LG-28d: a transferred lot is not an unused purchase on the receiving subject, so its refund window does not travel.
- `perpetualLots := 0`: Never one never-expiring aggregate: that would convert the expiring promo credit into permanent credit.
- `debits := plan.SourceLotDebits()`: The losing side debits merge_transfers_out, and LG-1 holds on both.
- `for _, l := range from.Lots {`: The transfer is NOT an expiry: nothing landed in the expiry column, which is what finance measures lapsed customer money with.
- `dup := plan`: A duplicated source lot is refused.
- `untraceable := plan`: A transfer with no source lot id cannot be traced.

### `TestCompensationRequiresPositiveLifetimes`

TestCompensationRequiresPositiveLifetimes pins LG-13d/LG-14c. The guard this replaces read `if lifetime <= 0 { lifetime = 0 }` — a no-op that looked like a default, so an omitted lifetime produced grants expiring at now+0: money handed back already worthless, with the ledger identity intact throughout.

- `elapsed := CompensationInput{`: A restitution whose original term has ALREADY ELAPSED needs a positive restitution lifetime.
- `future := CompensationInput{`: A FUTURE term needs no lifetime, because nothing is being replaced.
- `replacement := CompensationInput{`: A REPLACEMENT grant needs the separately named standard-credit lifetime; the restitution knob does not satisfy it.
- `overflowing := replacement`: Timestamp addition is overflow-checked: an absurd lifetime must error rather than wrap to a negative "expired in 1969" timestamp.

### `TestApplyIsASafeCommitBoundary`

TestApplyIsASafeCommitBoundary pins AT-37j and AT-37k — the four properties that make Apply usable as a commit boundary rather than a last-writer-wins assignment.

- `st1, res1, out1 := ApplyLateEvidence(base, ev1)`: ev1 → ev2 → replay(ev1): the rewind bug.

  The old Apply re-assigned the cumulative totals from whatever result it was handed. Replaying ev1 after ev2 had committed therefore rewound BookedLoss from 25 back to 10 — silently UN-BOOKING 15 of real platform loss, with no ReduceBookedLoss effect to account for it and no error to notice. A replay must change nothing at all.
- `st3, replayRes, out3 := ApplyLateEvidence(st2, ev1)`: Replay ev1 through the combined operation.
- `st4, err := st2.Apply(replayRes)`: The same through the two-step path: Apply of a stored result is an unconditional no-op, whatever totals that stored result carries.
- `assertEq(t, "the stored result still carries its own old total", replayRes.CumulativeLoss, USD(10))`: Explicitly: the stored result's own cumulative figure is the OLD one, and applying it must not write that figure back.
- `first, outA := ProcessLateEvidence(st1, ev2)`: Two results derived from the SAME version: one must lose.

  Both workers read st1 (version 1) and derive against BookedLoss = 10, so both emit a +15 delta. Committing both would book 30 in total while the cumulative figure only ever reached 25.
- `divergent := res1`: Divergent overwrite of an applied evidence id.
- `reclassified := ev1`: Divergence covers the WHOLE assertion, not just the rated figure. A resubmission that keeps revised_rated while changing the classification is a different claim about the same charge; answering it 200 with the stored result suppresses the page AT-37g requires and lets the sender believe its new claim was accepted.
- `if _, out := ProcessLateEvidence(st2, ev1); out.Code != CodeEvidenceStored {`: The genuinely identical assertion is still a clean stored replay.
- `tampered, _ := ProcessLateEvidence(st1, ev2)`: Totals must match the emitted obligations exactly (AT-37k).
- `reduction := LateEvidenceRecord{`: A reduction commits when its obligations DO match: derive a downward revision from the ev2 state (booked 25) and check the delta lands.

### `TestApplyRederivesRatherThanTrusting`

TestApplyRederivesRatherThanTrusting pins the second half of AT-37j: the commit must reject figures this charge does not actually produce, not merely figures that disagree with themselves. LateEvidenceResult is exported, so totals can reach Apply without ever having passed through DeriveCorrection.

- `fabricated := LateEvidenceResult{`: A fabricated loss paired with a MATCHING fabricated obligation is self-consistent: the delta check sees a rise of 40 and an obligation of 40 and is satisfied. Only re-derivation knows that revised_rated 50 against this baseline produces no loss at all.
- `overage, err := DeriveCorrection(st, USD(120))`: The non-monetary obligations are obligations too. Dropping the breaker trip leaves a mispriced route serving; dropping the alert books a loss nobody is told about. Neither is visible to the delta comparison.
- `unkeyed, err := DeriveCorrection(st, USD(60))`: Both halves of the key must be NAMED. DeriveCorrection stamps the charge but cannot know the evidence id, so a raw derived result is unkeyed — and every unkeyed result would collide on the same empty map entry, the second silently replaying the first.
- `if _, err := DeriveCorrection(st, -USD(10)); !errors.Is(err, ErrCorrectionMalformed) {`: A negative rated figure is not an assertion anything can be derived from: it manufactures a credit larger than the charge that was collected. The derivation refuses it at the source, and the commit refuses a hand-built result carrying it.
- `exhausted := st`: The CAS token must stay monotonic: wrapping would send the version backwards and make an ancient result current again.

### `TestRatedFigurePresenceIsExplicit`

TestRatedFigurePresenceIsExplicit pins AT-28l. The three cases the reviewer named are genuinely different facts, and before RatedActualKnown existed the first two were indistinguishable — both leave RatedActual at zero.

- `knownZero := releaseMoney(true, 0, EvidenceAuthoritative, LossNone)`: 1. KNOWN ZERO: the provider reported the interaction was free.
- `inventedLoss := releaseMoney(true, 0, EvidencePartial, LossEstimated, Cents(50))`: Claiming an estimated loss over a known-zero cost invents a loss on an interaction we were told was free. This is the case that used to pass.
- `fakeExposure := releaseMoney(true, 0, EvidenceAuthoritative, LossExposureOnly, USD(2))`: Nor can a known-zero be dressed as evidence-free exposure.
- `estimated := releaseMoney(false, 0, EvidencePartial, LossEstimated, USD(1))`: 2. ABSENT but heuristically estimated: partial evidence, no figure.
- `overCeiling := releaseMoney(false, 0, EvidencePartial, LossEstimated, USD(3))`: Bounded by the ceiling, since there is no rated figure to bound it.
- `if _, _, ok := releaseMoney(false, 0, EvidenceAbsent, LossEstimated, USD(1)).`: ESTIMATED is the heuristic-evidence outcome, so it requires PARTIAL.
- `exposure := releaseMoney(false, 0, EvidenceAbsent, LossExposureOnly, USD(2))`: 3. Genuinely evidence-free: nothing observed at all.
- `unknownButNone := releaseMoney(false, 0, EvidenceAbsent, LossNone)`: "We do not know the cost" is not "there was no cost".
- `for _, tc := range []struct {`: Coherence rules that hold regardless of the three cases.
- `capture := SettlementMoney{`: A capture always has a rated figure and makes no evidence statement.
- `for _, kind := range []EvidenceKind{EvidencePartial, EvidenceAbsent} {`: The capture rule holds for every evidence kind, not only an unspecified one — no kind may smuggle an unknown figure past it (AT-28l).
- `core := SemanticCoreFor(OpRelease)`: The evidence facts are part of the compared semantic core, so a retry differing only in them diverges (AZ-20e).

### `TestEvidenceIDIsScopedPerCharge`

TestEvidenceIDIsScopedPerCharge pins the AT-37g key definition: the idempotency key is the PAIR (charge_event_id, evidence_id), not a global evidence_id.

- `stA := mk("ce-A", "exec-A")`: The SAME evidence id against two DIFFERENT charges is two independent corrections, not a replay. Two providers numbering their evidence independently would otherwise collide across unrelated charges.
- `sameChargeDivergent := evA`: Within ONE charge the id is still unique: a divergent reuse conflicts.
- `crossed := evA`: And a record whose charge id does not match the loaded state is refused outright — the pair is the key, so both halves must agree.
- `freshA, freshB := mk("ce-A", "exec-A"), mk("ce-B", "exec-B")`: The COMMIT half must check the charge too. On the split path the result is derived against one state and committed against another, so if the result does not carry its charge, charge A's correction can be booked onto charge B: same evidence id, identical fresh baselines, so the version check and the AT-37k delta check both pass and the money lands on the wrong charge.
- `if _, err := freshA.Apply(derivedForA); err != nil {`: The same result still commits onto the charge it was derived from.
- `blank := mk("", "exec-A")`: Both sides must NAME the charge. A state loaded without its charge id stamps every result it derives with a blank one, so a bare equality check would pass for any two unattributed states — the cross-charge write again, with the guard nominally in place.

### `TestExample1PartialSpendChargeback`

TestExample1PartialSpendChargeback: deposit 100, spend 30, chargeback 100. The chargeback revokes the deposit's own unspent 70; only the spent 30 becomes debt.

- `assertEq(t, "ex1 T3 revocation", t3.Lots[0].RevocationAllocations, USD(70))`: The revocation was scoped to the reversed deposit's own lot (LG-12).

### `TestExample2DepositAfterDebt`

TestExample2DepositAfterDebt: a 50 deposit against a 30 debt splits 30/20 and is permanently refund-ineligible.

- `failed := CheckRefundEligibility(RefundRequest{`: LG-23: dep-2 repaid debt, so it can never take the 24h unused refund — even though g2 is entirely untouched and inside its window.

### `TestExample3aDisputeWonBeforeRepayment`

TestExample3aDisputeWonBeforeRepayment: restores the exact revocation and clears the debt it created.

- `assertEq(t, "ex3a net position", mustGrantTotal(t, after), USD(100)-USD(30))`: The round trip left no residue: the customer is exactly where the spend of 30 out of 100 left them.

### `TestExample3bDisputeWonAfterRepayment`

TestExample3bDisputeWonAfterRepayment is the case the explicit-debt-account design exists for: the repaid 30 comes back as a restitution grant instead of driving the debt account negative.

- `assertEq(t, "ex3b independent check", mustGrantTotal(t, after), (USD(100)+USD(50))-USD(30))`: Independent check: 150 paid in, 30 spent, so 120 must be held.
- `failed := CheckRefundEligibility(RefundRequest{`: The restitution grant is not refundable (LG-13 step 3).

### `TestExample4RefundAndExpiryWhileDebtExists`

TestExample4RefundAndExpiryWhileDebtExists: the refund is refused on wallet-level conditions even though the lot itself is spotless; the expiry applies and does not forgive the debt.

- `failed := CheckRefundEligibility(RefundRequest{`: 4a — the refund is refused, and nothing changes.
- `for _, lotLevel := range []string{RefundR1WithinWindow, RefundR2NoSettledSpend, RefundR5FullOnly} {`: The lot itself is spotless — the refusal is purely wallet-level.
- `expired := g4`: 4b — the expiry applies. Debt survives it (LG-15).
- `next, err := SplitDeposit(USD(40), after.OutstandingDebt)`: A later deposit still repays the debt first.

### `TestExample5DownwardCorrectionRestoresOriginalLots`

TestExample5DownwardCorrectionRestoresOriginalLots: 140 in, authorize 60, capture 55, correct down to 35. g6 returns to exactly its original 100.

- `if ordered := AllocationOrder(t0.Lots); ordered[0].ID != "g5" {`: Allocation order puts g5 (sooner expiry) first.
- `t1 := t0`: T1 — a hold of 60 moves `available` but writes NO ledger effect.
- `storedOrder := []ChargeAllocation{`: T2 — capture 55: 40 from g5, 15 from g6; the residual 5 is released. This is the order the charge actually consumed, stored with the charge.
- `plan, err := PlanDownwardCorrection(storedOrder, nil, USD(20))`: T3 — the true cost was 35, so correct down by 20 in reverse order.
- `assertEq(t, "ex5 T3 g6 restored to original", mustRemaining(t, t3.Lots[1]), g6.Original)`: The whole point of restoring the original lots: g6 is back to 100.
- `assertEq(t, "ex5 independent check", mustGrantTotal(t, t3), USD(140)-USD(35))`: Independent check: 140 in, true cost 35 => 105 remains.

### `TestExample6LateUpwardEvidenceMovesNoMoney`

TestExample6LateUpwardEvidenceMovesNoMoney: v1 records platform loss on the attempt and touches the ledger not at all (LG-17).

- `settled := SettlementMoney{`: The settlement itself: rated 55, charged 55, ceiling 60. Under AT-28d the charge must equal min(rated, ceiling) exactly, and it does.
- `state := ChargeCorrectionState{`: Late evidence: the true cost was 62. This is a LateEvidenceRecord, NOT a revised settlement — the resolution is immutable (AT-38), and forcing the revision into a SettlementMoney would break AT-28d, since the charge was correct for the rated amount known at the time. The baselines are billing-owned state, not fields on the assertion (AT-37f).
- `wrong := late`: The loss amount is pinned to the arithmetic, not free-form.
- `misclassified := late`: Upward evidence recorded as anything but a realized loss is refused.
- `after := before`: no effect appended, no lot touched, no debt created

### `TestCompensationPlanValidatesRestorationKeys`

TestCompensationPlanValidatesRestorationKeys pins the half of CompensationPlan.Validate that was missing.

It validated RestitutionGrants and ReplacementGrants and skipped the in-place Restorations entirely, so `ReversalProvenance{Revoked: {"": amount}}` produced an untraceable `Restorations[""]`: an entry that names no lot, satisfies every total, and can be reconciled against no revocation. That was inconsistent on its face — ReplacementGrant.Validate refuses an empty OriginalLotID for exactly the same reason — and LG-I9's per-lot exactness is asserted over `restored_in_place + redirected` PER LOT, which an unkeyed entry has no lot to belong to.

- `multi := CompensationPlan{Restorations: map[string]Amount{"g9": -USD(1), "g2": 0}}`: The message is stable across runs even when several lots are bad, because the keys are walked in sorted order. A message that varies run to run is one nobody can write a test against.

### `TestMergeEffectsPropagateArithmeticErrors`

TestMergeEffectsPropagateArithmeticErrors pins that the two merge effect renderers FAIL rather than truncate.

They used to gate each effect on `err == nil && amount > 0`, discarding the error: an overflowed or malformed share produced a SHORTER effect list instead of a failure. A merge whose value total overflowed would have emitted only its debt pair, LG-1 would have been asserted against a wallet whose value never moved, and the identity would have held on both sides of a transfer that lost the customer's money. Every other aggregation in this file fails loudly.

- `unattributed := MergePlan{`: A share that names no source lot is equally uncomputable, and equally must not silently disappear from the effect list.
- `badDebt := MergePlan{`: A DEBT share that does not reduce must fail BOTH renderers too — not just the one whose quantity it belongs to. A merge is one operation; the two sides cannot disagree about whether the plan was computable.

## provisioning_test.go

### `TestProvisioningTransitionTableIsTotal`

TestProvisioningTransitionTableIsTotal proves the table covers every state exactly once, so no state can be reached whose outgoing edges are undefined (which CheckProvisioningTransition would report as "unknown state" — an error the caller cannot act on).

### `TestProvisioningTerminality`

TestProvisioningTerminality pins which states are terminal. FAILED is deliberately NOT terminal (PP-6 operator retry); ABANDONED is the terminal twin. Collapsing them would either forbid the retry or make "terminal" untrue.

### `TestCheckProvisioningTransition`

TestCheckProvisioningTransition walks the whole matrix: every ordered pair of states is either in the table (and accepted) or absent (and refused). Writing it as an exhaustive sweep rather than a list of happy paths is what makes an accidentally-added edge a test failure.

### `TestCheckProvisioningTransitionRejectsUnknownStates`

TestCheckProvisioningTransitionRejectsUnknownStates keeps the checker from silently accepting a typo'd or newly-invented state name.

### `TestProvisioningFailureReasonDiscipline`

TestProvisioningFailureReasonDiscipline: a failure transition must name a reason from the closed set, and a forward transition must not carry one.

The second half matters as much as the first. A reason stamped on REQUESTED -> PROVISIONED_CORE would be recorded as if the step had failed, which is exactly the PP-5a mislabelling class of bug.

### `TestDeadlineReachesTerminalFromEveryNonTerminalState`

TestDeadlineReachesTerminalFromEveryNonTerminalState is the invariant PP-5's "revoke, not silently left pending" depends on: the reaper must be able to drive ANY stuck intent to a terminal state. Without the PROVISIONED_BOTH -> FAILED edge this fails, and a stuck intent's key answers 503 forever.

- `continue`: ACTIVE is excluded below; FAILED is already a failure and the reaper closes it via ABANDONED, asserted separately.
- `if err := CheckProvisioningTransition(state, ProvisioningFailed, ReasonTimeout); err != nil {`: One reaper hop must reach FAILED (from which ABANDONED closes it).
- `if err := CheckProvisioningTransition(ProvisioningActive, ProvisioningFailed, ReasonTimeout); !errors.Is(er...`: ACTIVE is the exception and must stay one: its key is already bound and PB-2 makes that binding immutable, so a deadline cannot un-provision it.

### `TestProvisioningUsability`

TestProvisioningUsability pins PP-2: ACTIVE and only ACTIVE serves inference, and the refusal SHAPE differs between "not yet" and "never".

- `for _, unknown := range []ProvisioningState{ProvisioningUnset, "WAT"} {`: Fail closed on an unknown/unset state: "we do not know" must read as "not yet", never as "admit".

### `TestProvisioningRevokesKey`

TestProvisioningRevokesKey pins PP-5/PP-7a, including the asymmetry that makes the REASON part of the rule: a FAILED intent revokes when it timed out and does NOT when it failed for a reason an operator can retry (PP-6).

Both halves are hazards. Missing the timeout case strands a key that answers 403 forever while reporting `status: active` — indistinguishable from a working credential, which is exactly what PP-7a forbids. Revoking on every FAILED destroys keys that a retry was about to revive.

- `{ProvisioningFailed, ReasonCoreInsert, false},`: Retryable failures keep the key.
- `{ProvisioningRequested, ReasonNone, false},`: Live states never revoke.
- `if !ProvisioningRevokesKey(ProvisioningFailed, ReasonTimeout) {`: Every state the reaper can drive an intent to must revoke, or the sweep leaves a stranded key behind. This is the invariant the crash-window bug violated: the reaper's target is FAILED(timeout), and if that did not revoke inside the transition, nothing ever would.

### `TestDeriveBindingState`

TestDeriveBindingState pins PB-12's three-way classification, including the case that made the distinction necessary: a pending_org principal is UNUSABLE, not free-only.

- `{"subject present but intent still pending", true, true, BindingPendingOrg, false, false},`: A PENDING INTENT WINS over a present subject, and this row is the reason the precedence is that way round. The reverse (which an earlier version had, reasoning that "the binding is the stronger fact") is a PP-2 bypass: a key carrying a subject while its intent is still REQUESTED would classify as `bound` and be admitted for PAID inference against an org not yet confirmed in both views. Nothing legitimate needs it — activation advances the intent and writes the binding in one transaction, so the two never coexist in committed state.

### `TestValidBillingSubjectID`

TestValidBillingSubjectID pins BS-1's shape. It is the only part of a subject's validity auth can check locally (core owns the value), and without it the internal transition endpoint accepts any non-empty string as a payer — which activation then writes onto a key as an IMMUTABLE binding.

The whitespace rows matter most: Go trims and would call " " unbound, while a naive database check would see a non-empty string and lock it forever, producing a key that reports unbound, refuses every mutation, and cannot be bound because it is already "bound".

### `TestClaimNamesArePinned`

TestClaimNamesArePinned freezes the claim names PB-7 governs. The credential-id name is the recorded deviation from PB-7's literal text (A2a shipped api_key_id); pinning it here is what makes the deviation visible rather than accidental.
