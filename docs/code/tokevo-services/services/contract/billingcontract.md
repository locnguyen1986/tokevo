# tokevo-services/services/contract/billingcontract

## amount.go

### `Amount`

Amount is a fixed-point money value in micro-USD (1e-6 USD). It exists so this package can assert the ADR-0003 ledger identity with exact integer arithmetic and no third-party decimal dependency.

Production storage is numeric(24,12) (ADR-0003 preamble); the wire contract bridges Stripe's integer minor units exactly once at the provider boundary. Amount is deliberately NOT the production type — it is the type the contract tests reason in. Because it is int64, every aggregation in this package is overflow-checked: a wrapped money total is the one arithmetic failure that would make an invariant checker report "balanced" on a corrupt wallet.

### `MaxAmount`

MaxAmount and MinAmount bound the representable range.

### `ErrAmountOverflow`

Arithmetic errors. They are values, not panics, because the invariant checkers must be able to report overflow as a violation rather than abort.

### `USD`

USD builds an Amount from whole dollars. It panics on a value that cannot be represented — it is a fixture constructor, and a silently wrapped constant would poison every assertion built on it. Use NewUSD at a boundary where the input is not a literal.

### `NewUSD`

NewUSD is the checked form of USD. The bound is exact: anything whose micro-USD product fits in an int64 is accepted.

### `Cents`

Cents builds an Amount from whole cents. Panics on an unrepresentable value.

### `NewCents`

NewCents is the checked form of Cents.

### `AddAmount`

AddAmount adds with an overflow check. The test is the standard signed-add rule: overflow happened iff both operands share a sign and the result does not.

### `SubAmount`

SubAmount subtracts with an overflow check.

- `if a >= 0 {`: \-MinInt64 is not representable, so the negate-then-add form would itself overflow. a - MinInt64 == a + 2^63, which fits iff a \< 0.

### `SumAmounts`

SumAmounts adds a slice with an overflow check at every step.

### `Amount.String`

String renders the amount as a signed decimal USD string with six fraction digits, so a failing assertion is readable.

MinAmount is special-cased: negating math.MinInt64 is undefined in the usual abs-then-format shape and would render a positive number for the most negative value — precisely the kind of silent sign flip a money type must never do.

## attempt.go

ADR-0002: attempt / admission / settlement state machine

This file projects ee/docs/adr/0002-attempt-admission-settlement.md. Rule ids (AT-n) name the normative statement each declaration encodes.

Late evidence (ADR-0002 §8, AT-37)

Coordinator saga and the compensation lattice (ADR-0002 §7)

### `AdmissionKind`

AdmissionKind is orthogonal to the lifecycle state (AT-1): any admission kind may occupy any lifecycle state. It is immutable after admission (AT-2) — dispatch-time or settlement-time state never reclassifies an attempt.

### `AdmissionShadow`

AdmissionShadow observes without charging. Never debited, not even later (AT-4).

### `AdmissionFreeStatusApproved`

AdmissionFreeStatusApproved requires a fresh status lease or a direct status check; unknown or expired status means 503, never an optimistic free admission (AT-5).

### `AdmissionCreditAuthorized`

AdmissionCreditAuthorized requires a durable ACTIVE credit authorization before the provider is contacted.

### `AllAdmissionKinds`

AllAdmissionKinds enumerates the closed set.

### `AdmissionKind.RequiresChargeEventID`

RequiresChargeEventID encodes AT-3, which is enforced as a table CHECK: charge_event_id IS NULL if and only if the kind is not CREDIT_AUTHORIZED.

### `AttemptState`

AttemptState is the lifecycle of one billing attempt (ADR-0002 §2).

### `AttemptAbsent`

AttemptAbsent is the zero value: no attempt row exists. It is the state a recovering process observes after a crash before the opening transaction committed (K0), so it is a real state of the recovery problem rather than an error.

### `AttemptCreated`

AttemptCreated: the row exists with execution_id, subject, credential and route class. No usage-limit reservation was required (AT-6).

### `AttemptLimitReserved`

AttemptLimitReserved: as CREATED, plus a usage-limit reservation. Committed by the same opening transaction (AT-6).

### `AttemptAdmitted`

AttemptAdmitted: admission succeeded; authorized_amount, billing_mode and activation_epoch are frozen on the row.

### `AttemptDispatching`

AttemptDispatching is committed BEFORE the outbound provider call is issued (AT-7). From here on, non-contact is not provable — which is the entire reason this state costs a transaction, and why v1 gives it no edge to CANCELLED at all (AT-8).

### `AttemptProviderAccepted`

AttemptProviderAccepted: the provider accepted; its request id or first-byte evidence is persisted.

### `AttemptSettling`

AttemptSettling: a fenced finalizer is doing out-of-process work.

### `AttemptUncertain`

AttemptUncertain: the outcome is unknown and the hold is deliberately retained (STRANDED on the billing side). Not terminal (AT-11).

### `AttemptSettled`

AttemptSettled is terminal with exactly one settlement resolution.

### `AttemptCancelled`

AttemptCancelled is terminal; compensated, no provider work attributed.

### `AllAttemptStates`

AllAttemptStates enumerates every lifecycle state.

### `AttemptState.IsTerminal`

IsTerminal reports whether the attempt may never change again (AT-11). UNCERTAIN is not terminal and carries an open alert until resolved.

### `AttemptState.ProviderContactPossible`

ProviderContactPossible reports whether the provider may already have been contacted. It is the pivot of the whole machine: false means a release is safe, true means only evidence may resolve the hold (AT-7, AT-8).

### `AttemptTransition`

AttemptTransition is one legal edge, with the condition that gates it.

### `AttemptTransition.Requires`

Requires names the precondition that MUST hold. An empty string means the transition needs nothing beyond being in From.

### `AttemptTransitions`

AttemptTransitions is the complete edge set of ADR-0002 §2. Anything not listed is forbidden; TestAttemptTransitionsAreClosed asserts the properties that must hold over this set.

- `{AttemptDispatching, AttemptUncertain, "stale, or any failure at or beyond DISPATCHING", "AT-8"},`: v1 has NO DISPATCHING -> CANCELLED edge. See AT-8: once the outbound call is issued, every attempt strands and resolves through evidence.

### `AllowAttemptTransition`

AllowAttemptTransition reports whether an edge is legal, and the rule that permits it.

### `SettlementResolution`

SettlementResolution is the single financial statement a SETTLED attempt carries (AT-18). Exactly one per attempt, enforced structurally (AT-35).

### `ResolutionCapture`

ResolutionCapture debits the customer customer_charge, which MUST be \<= authorized_amount.

### `ResolutionRelease`

ResolutionRelease resolves with zero charge effects plus one terminal release record.

### `ResolutionShadowObservation`

ResolutionShadowObservation records an observation that is never debited, at any point, ever (AT-4, AT-I10).

### `AllSettlementResolutions`

AllSettlementResolutions enumerates the closed set.

### `ResolutionAllowedFor`

ResolutionAllowedFor encodes the AT-18 consistency matrix between admission kind and resolution.

### `LossKind`

LossKind discriminates the three mutually exclusive loss/exposure meanings (AT-28). It exists so that no aggregation can mix an evidence-backed loss with an evidence-free ceiling (AT-29) — one outage would otherwise report a fabricated nine-figure loss.

### `LossRealized`

LossRealized is evidence-backed: rated_actual - customer_charge, where rated_actual came from durable provider evidence. Financial-statement eligible.

### `LossEstimated`

LossEstimated bounds an unknown by evidence heuristics (partial stream, malformed usage block). Operational dashboards only.

### `LossExposureOnly`

LossExposureOnly has NO evidence at all; the value is the ceiling of possible loss (= authorized_amount). MUST NOT be reported as realized.

### `LossKind.FinancialStatementEligible`

FinancialStatementEligible reports whether a loss of this kind may appear as realized loss (AT-28, AT-29).

### `EvidenceKind`

SettlementMoney is the four-amount money record that persists end-to-end (AT-27). The fields are distinct tagged meanings and MUST NOT be collapsed. EvidenceKind classifies what the platform actually observed about the provider interaction. It is the input the loss classification is checked against (AT-28l), so a settlement cannot claim a classification its evidence does not support.

### `EvidenceUnspecified`

EvidenceUnspecified is the zero value. Legal only where no evidence statement is required (a CAPTURE, a SHADOW observation).

### `EvidenceAbsent`

EvidenceAbsent: nothing was observed. No rated figure can exist.

### `EvidencePartial`

EvidencePartial: heuristic or truncated observation. A rated figure may or may not have been derivable from it.

### `EvidenceAuthoritative`

EvidenceAuthoritative: the provider reported usage. A rated figure necessarily exists — possibly a legitimate ZERO.

### `AllEvidenceKinds`

AllEvidenceKinds enumerates the closed set, excluding the zero value.

### `SettlementMoney.RatedActualKnown`

RatedActualKnown says whether a rated figure EXISTS at all (AT-28l).

It is a separate field because "the provider reported zero cost" and "we never obtained a rated figure" are different facts that both leave RatedActual at zero. Conflating them let a KNOWN-ZERO result be dressed as a positive ESTIMATED loss — claiming the platform lost money on an interaction the provider had told us was free — and left the validator unable to enforce AT-28b's heuristic-evidence versus no-evidence distinction at all.

### `SettlementMoney.EvidenceKind`

EvidenceKind is what was observed. Cross-checked against RatedActualKnown and LossKind (AT-28l).

### `SettlementMoney.RatedActual`

RatedActual: what the observed usage costs at PricingVersion. Meaningful only when RatedActualKnown; MUST be zero otherwise.

### `SettlementMoney.CustomerCharge`

CustomerCharge: what the customer is debited. The ONLY value that usage.cost exposes (AT-30).

### `SettlementMoney.AuthorizedAmount`

AuthorizedAmount: the risk ceiling. Never an invoice, never a default charge.

### `SettlementMoney.LossKind`

LossKind discriminates which of the three loss amounts is meaningful.

### `SettlementMoney.LossAmount`

LossAmount is set only when LossKind == LossRealized.

### `SettlementMoney.LossEstimate`

LossEstimate is set only when LossKind == LossEstimated.

### `SettlementMoney.ExposureBound`

ExposureBound is set only when LossKind == LossExposureOnly and equals AuthorizedAmount.

### `LossKindAllowedFor`

LossKindAllowedFor encodes which loss classifications are coherent with each resolution (AT-28a).

- EXPOSURE_ONLY is impossible on a CAPTURE: capturing requires durable evidence, and EXPOSURE_ONLY means there is none. An evidence-free ceiling attached to a charge would be a contradiction in terms.
- SHADOW_OBSERVATION admits only NONE: an attempt that was never chargeable cannot have produced a loss against a hold that never existed.
- RELEASE admits all four. NONE for a clean no-charge, REALIZED when the provider's cost is evidenced but unbillable, ESTIMATED for partial or heuristic evidence, EXPOSURE_ONLY for the evidence-free window expiry.

### `SettlementObligations`

SettlementObligations are the side effects a caller MUST discharge when a settlement validates. They are RETURNED as data rather than exposed as a predicate the caller may or may not consult (AT-28e): a boolean method is an invitation to forget, and the thing being forgotten here is the circuit breaker that stops a mispriced route from bleeding indefinitely.

### `SettlementObligations.TripOverageBreaker`

TripOverageBreaker requires invalidating the pricing version for this (route, provider, pricing_version) triple and failing subsequent ENFORCED admissions closed until reviewed (ADR-0001 AZ-29).

It is set ONLY for a genuine ceiling overage. A malformed or misclassified record that stayed under the ceiling must NOT trip it: the breaker exists to stop a mispriced route, and firing it on a formatting error would fail every subsequent ENFORCED admission on that route for a reason that has nothing to do with pricing (AT-28f).

### `SettlementObligations.RecordRealizedLoss`

RecordRealizedLoss is the INCREMENTAL evidence-backed amount to book as platform loss — a delta to add, never a running total to overwrite (AT-28g). Zero means none.

### `SettlementObligations.ReduceBookedLoss`

ReduceBookedLoss is the incremental amount by which a previously booked platform loss was OVERSTATED, discharged as an immutable linked correction effect (AT-37e).

It never revises or deletes the original loss record: the earlier figure was correct for the evidence available then, and financial history is append-only (LG-I5). RecordRealizedLoss and ReduceBookedLoss are mutually exclusive on one record — a single revision moves the cumulative loss in exactly one direction.

### `SettlementObligations.IssueCustomerCredit`

IssueCustomerCredit is the amount owed back to the customer, handled by ADR-0003 LG-18 as a downward correction against the original charge. Zero means none.

### `SettlementObligations.AlertPlatformLoss`

AlertPlatformLoss requires a human-visible alert, not just a counter.

### `SettlementObligations.Any`

Any reports whether the caller has anything to do.

### `SettlementMoney.CappedRated`

CappedRated is the amount a CAPTURE is permitted to charge: the rated cost, clamped to the authorization ceiling (AT-28d).

### `SettlementMoney.tripsOverageBreaker`

tripsOverageBreaker reports whether the rated cost exceeded the ceiling. Unexported: callers learn this from SettlementObligations, which they cannot silently drop.

It is only meaningful once the record's SIGNS are known good — see negativeMoneyField and its use in ValidateWithObligations.

A SHADOW OBSERVATION can never trip it, and the resolution has to be passed in for that to be expressible. `planShadow` never sets `AuthorizedAmount`, and Validate's own shadow case REQUIRES it to be zero — so `rated > 0` was true for every shadow attempt carrying a rated figure, which is the normal case and the entire point of shadow mode. That set `TripOverageBreaker`, and `commit.go` then closed the AZ-29 breaker for the route/provider/pricing-version, refusing real ENFORCED admissions on the strength of observational traffic that was never charged for.

A resolution that structurally has no ceiling cannot be over one. This is a statement about the RESOLUTION, not a threshold tweak, which is why it is a branch rather than a tolerance.

### `SettlementMoney.overageOperandsCorrupt`

overageOperandsCorrupt reports whether the overage comparison's own inputs are unusable, which makes its answer meaningless.

It names exactly what `tripsOverageBreaker` depends on, and NOT the record's other money fields. That scope is the rule, not a convenience: AZ-28j says a genuine overage trips the breaker "even when the record is otherwise malformed", so a settlement with `rated 3 > ceiling 2` and, say, a negative `loss_amount` is a REAL mispricing that must still trip. Gating on "no field anywhere is negative" would suppress it and leave a mispriced route serving — the opposite of what the breaker is for.

Three inputs, not two. The signs of both operands, and — less obviously — RatedActualKnown, which is a fact ABOUT the left operand rather than a separate quantity. `¬known ⇒ rated_actual = 0` (AT-28l), so a record carrying `known = false` with a non-zero `rated_actual` is asserting a figure it simultaneously says does not exist. Comparing that number against the ceiling is not evidence of a mispriced route; it is evidence of a corrupt record, and invalidating a pricing version on the strength of it would fail every subsequent ENFORCED admission on the triple for no pricing reason at all.

For a WELL-FORMED record this changes nothing, which is the point: AT-28l makes `known` true on every CAPTURE, and a RELEASE with `¬known` must carry `rated_actual = 0`, which cannot exceed a non-negative ceiling.

### `SettlementMoney.negativeMoneyField`

negativeMoneyField names the first money field carrying a negative amount, or "" when every field is non-negative (AT-28c).

### `SettlementMoney.validateEvidenceCoherence`

validateEvidenceCoherence enforces AT-28l: the rated-figure presence, the evidence kind and the loss classification must all agree.

Each rule below closes a statement the system could otherwise make and not mean: claiming a rated figure without having observed anything, claiming an evidence-free exposure while holding an authoritative figure, or booking a realized loss with no figure to realize.

- `if res == ResolutionCapture && !m.RatedActualKnown {`: A CAPTURE always has a rated figure — you rated the usage in order to charge for it — regardless of what the evidence kind claims. Enforced before the evidence switch so no kind can smuggle an unknown figure past the capture rule.
- `if res == ResolutionRelease {`: Only the shapes that make no evidence statement may omit it.
- `return "evidence_kind AUTHORITATIVE means the provider reported usage, so a rated figure must exist (AT-28l...`: The whole point of authoritative evidence is that it yields a figure — possibly a legitimate zero.
- `default:`: Either: partial observation may or may not have yielded a figure.
- `if m.EvidenceKind != EvidenceUnspecified && m.EvidenceKind != EvidencePartial {`: AT-28l's rules "apply only once a kind is STATED" — an omitted kind is not a fourth value: it asserts nothing, so it constrains nothing.

  Requiring PARTIAL even when the field was ABSENT made AT-28a's CAPTURE x ESTIMATED cell unconstructible, because AZ-6b requires a CAPTURE to leave evidence_kind empty. Two rules that are individually defensible therefore combined to refuse a settlement AT-28a admits and AT-28b explains at length: a truncated stream prices the part that arrived, and that figure is a FLOOR under a cost we cannot pin down. Honouring AT-28l's own "only once stated" clause resolves it without weakening canonicality — which matters, because relaxing AZ-6b instead would let a CAPTURE make an evidence statement the envelope has no field for.

  A RELEASE cannot reach this relaxation: ValidateShape requires it to state a kind, and the EvidenceUnspecified arm above refuses it outright.
- `}`: an omitted kind asserts nothing here; the RELEASE rule follows
- `if res == ResolutionRelease && m.LossKind == LossNone && !m.RatedActualKnown {`: On a RELEASE, "no loss" is a positive claim: it asserts the interaction cost nothing. That requires a rated figure to stand on.

### `SettlementMoney.Validate`

Validate enforces AT-I6, AT-I7, AT-28a and AT-28l: no negative money anywhere, the charge never exceeds the ceiling, exactly one loss amount populated consistently with LossKind, the LossKind coherent with the resolution, and the evidence coherent with all of it.

- `if bad := m.negativeMoneyField(); bad != "" {`: No money field may be negative. A negative rated cost or loss is not a credit — it is a sign error, and admitting one lets a "loss" reduce a realized-loss total.
- `switch res {`: The money equations (AT-28d)

  Validating only `charge <= ceiling` leaves every under-charge unchecked, so a settlement could quietly bill less than the evidenced cost and book no loss for the difference. The equations below pin the charge exactly and require the shortfall to be accounted for.
- `if m.RatedActual != 0 && m.LossKind == LossNone {`: A RELEASE charges nothing, so any evidenced provider cost is ABSORBED — and therefore must be classified. Leaving LossKind NONE with a non-zero rated_actual was the evasion path: the record looked well-formed while the platform's whole cost vanished from every report (AT-28d).
- `if m.AuthorizedAmount <= 0 {`: The bound IS the authorization ceiling — that is the entire meaning of the classification. A zero ceiling cannot bound anything, so it cannot be an exposure-only outcome either.
- `if m.LossKind == LossEstimated {`: AT-28k — the estimate's bound. It is a rule about the LOSS CLASSIFICATION, not about the resolution, so it lives outside the switch and applies to every resolution AT-28a admits ESTIMATED on: CAPTURE and RELEASE both.

  Living inside the RELEASE arm left AT-28a's CAPTURE x ESTIMATED cell with no floor under it. AT-28a admits ESTIMATED on a CAPTURE and AT-28b says exactly why — `evidence_kind = partial` may still yield a rated figure, because a truncated stream prices the part that did arrive, and that figure is a FLOOR under a cost the platform cannot pin down. So a CAPTURE that stayed under its ceiling (loss_kind therefore != REALIZED, and the overage arm never runs) validated with an ARBITRARILY LARGE `loss_estimate`: nothing else bounded it, because the shape check only requires the estimate to be the single populated column and non-negative.

  On the CURRENT wire that combination is additionally unreachable through ResolveOperation — ValidateShape refuses a CAPTURE carrying an `evidence_kind` at all (AZ-6b), and validateEvidenceCoherence refuses ESTIMATED without `partial`, so the two guards close it from both sides. That does NOT make the bound optional. This function is the EXPORTED projection of AT-28d, LossKindAllowedFor declares the pairing legal, and every direct caller of the validator — core's settlement builder, the late-evidence path — gets whatever answer it gives. A validator that accepts a shape the wire refuses is the second incomplete source of truth AZ-20e exists to eliminate; see TestCaptureEstimatedLossIsBounded, which pins both layers.

  The bound itself depends on whether a rated figure EXISTS — not on whether it happens to be zero. When usage is unobservable there is no rated figure and `loss_estimate` is the only quantity there is, so bounding it by a zero `rated_actual` would forbid the exact outcome ESTIMATED exists to express; the ceiling bounds it instead. A KNOWN zero is the opposite situation — the provider told us the interaction was free — so there is nothing to estimate and an estimate would invent a loss (AT-28l). On a CAPTURE the first branch is the operative one, because AT-28l makes `rated_actual_known` true for every capture (asserted above in validateEvidenceCoherence).

### `SettlementMoney.ValidateWithObligations`

ValidateWithObligations validates the money record and returns the side effects the caller MUST discharge (AT-28e). This is the form callers use; Validate is the shape-only check it builds on.

- `if !m.overageOperandsCorrupt() && m.tripsOverageBreaker(res) {`: AT-28f / AZ-28j: the breaker is keyed on a genuine ceiling overage and nothing else. It is computed the same way on the success and the failure path, so a malformed record that stayed under the ceiling never trips it.

  The OPERAND sign check runs first, and that order is load-bearing. The breaker test is `rated_actual > authorized_amount`, which is trivially true against a NEGATIVE ceiling — so a record whose ceiling is already known to be corrupt would "overage" by construction and trip the breaker, invalidating the pricing version and failing every subsequent ENFORCED admission on that (route, provider, pricing_version) triple. Taking a route out of service on the strength of a value the very next line refuses as invalid is exactly the disproportionate blast radius AZ-28j exists to prevent.

  It gates on the comparison's OWN inputs only — the two operands' signs and the rated figure's existence; see overageOperandsCorrupt. Gating on "no money field is negative" would suppress the trip for a record with a genuine `rated > ceiling` and an unrelated malformed loss field, and AZ-28j's second half is explicit that a genuine overage trips even when the record is otherwise malformed, because the mispricing is real either way.
- `return problem, obligations, false`: A capped capture that fails validation still owes the trip — the mispricing is real whether or not the record was well-formed. But an under-ceiling formatting or classification error owes NOTHING, and unconditionally installing the trip here would fail every subsequent ENFORCED admission on the route for a reason unrelated to pricing.
- `obligations.AlertPlatformLoss = true`: Not a realized loss (AT-29), but an evidence-free release is exactly the outcome that must be looked at rather than counted.

### `LateEvidenceRecord`

LateEvidenceRecord is the ASSERTION a correction makes: which charge, and what the rated cost really was. It deliberately carries no baselines and no prior state (AT-37f).

Baselines and prior obligations are loaded from [ChargeCorrectionState] under the processing transaction, because they are facts billing OWNS. Accepting them from the caller makes every derived figure a function of what the caller claims: a caller that under-reports prior_booked_loss gets the loss booked twice, and a "replay" test that varies the prior fields is not exercising a replay at all — it is describing two different corrections.

### `LateEvidenceRecord.EvidenceID`

EvidenceID is the immutable idempotency key for this correction. Evidence arrives more than once (AT-37b): without a key, a redelivered record books its loss or credit a second time.

### `LateEvidenceRecord.RevisedRated`

RevisedRated is the rated cost this evidence establishes.

### `LateEvidenceRecord.LossKind`

LossKind and LossAmount classify the CUMULATIVE loss this record asserts. They are checked against the figure derived from owned state, so a caller cannot assert a classification the arithmetic does not support.

### `ChargeCorrectionState`

ChargeCorrectionState is the durable, billing-owned state for one charge's correction history. Every baseline the direction and the deltas depend on lives here, and it is read inside the transaction that applies the evidence.

### `ChargeCorrectionState.Version`

Version is the optimistic-concurrency token. A fresh result may only be committed against the exact version it was derived from (AT-37j). It is monotonic: Apply refuses to advance past maxCorrectionVersion rather than wrap it back to a value an old result could match.

Without it, two workers deriving from the same state both compute deltas against the same baseline and the second commit silently overwrites the first — booking one of the two losses and discarding the other, while both obligations were emitted.

### `ChargeCorrectionState.SettledRated`

The settlement's own immutable figures.

### `ChargeCorrectionState.BookedLoss`

BookedLoss and IssuedCredit are the cumulative amounts already discharged, by the settlement plus every earlier correction.

### `ChargeCorrectionState.Applied`

Applied is the stored result per evidence_id, WITHIN this charge (AT-37g).

The normative idempotency key is the PAIR (charge_event_id, evidence_id), which is why this map is per-charge rather than global. That matches how B2 persists it — a corrections table whose primary key is that pair, co-located with the charge it corrects, so the uniqueness is enforced by the same index the read is served from and no cross-charge coordination is needed. Demanding global evidence_id uniqueness instead would push a constraint onto every producer of evidence for no gain: two providers numbering their evidence independently would collide across unrelated charges, and the collision would be a spurious conflict.

### `LateEvidenceResult`

LateEvidenceResult is the stored, immutable outcome of applying one piece of evidence. It is written atomically with its obligations (AT-37g).

### `LateEvidenceResult.ChargeEventID`

ChargeEventID is the other half of the idempotency key (AT-37g). The key is the PAIR, so the result carries the charge it was derived against and the commit refuses to book it onto any other one.

Without it the split derive-then-commit path can only check the evidence id: two charges with identical fresh baselines pass both the version check and the AT-37k delta check, so one charge's correction commits onto the other and the loss or credit lands on the wrong charge.

### `LateEvidenceResult.RevisedRated`

RevisedRated is the assertion this result was computed from. A retry carrying a different value for the same evidence id is a conflict, not a retry.

### `LateEvidenceResult.StateVersion`

StateVersion is the ChargeCorrectionState.Version this result was derived FROM. Committing it requires that version to still be current (AT-37j) — the deltas inside it are only meaningful against that exact baseline.

### `LateEvidenceResult.CumulativeCredit`

The four derived quantities AT-37h requires every revision to produce.

### `LateEvidenceOutcome`

LateEvidenceOutcome is the protocol answer for one submission.

### `LateEvidenceOutcome.Stored`

Stored is true when the result came from the applied-evidence store rather than from a fresh computation.

### `CodeEvidenceApplied`

Stable late-evidence codes.

### `DeriveCorrection`

DeriveCorrection computes the four cumulative quantities of AT-37h from owned state plus one assertion, with no caller-supplied baselines.

```text
revised_capped     = min(revised_rated, authorized_amount)
cumulative_credit  = max(prior_issued_credit, max(0, settled_charge − revised_capped))
effective_net      = settled_charge − cumulative_credit
cumulative_loss    = max(0, revised_rated − effective_net)
```

The `max(prior_issued_credit, …)` is what makes a credit non-clawable (AT-37c): once issued, it stays in the cumulative figure even when later upward evidence would otherwise reduce it, so the customer keeps it and the platform absorbs the difference as loss.

- `if revisedRated < 0 {`: Refused here, at the source, rather than left to the two callers to remember: a negative rated figure derives a credit LARGER than the charge that was collected, and an exported function that returns a meaningless result for an unlawful input is a trap for the next caller (AT-28c).
- `neg, err := SubAmount(0, lossDelta)`: An overstated loss is corrected by an append-only linked effect, never by revising the original record (AT-37e).
- `obligations.TripOverageBreaker = revisedRated > st.AuthorizedAmount`: A revision above the ceiling means the pricing version was wrong for this route, which is the breaker's whole purpose.
- `ChargeEventID: st.ChargeEventID,`: Stamped from the state it was derived against, so the commit can enforce both halves of the (charge_event_id, evidence_id) key.
- `StateVersion:        st.Version,`: Stamped so Apply can refuse to commit deltas computed against a baseline that has since moved (AT-37j).

### `LateEvidenceRecord.ValidateShape`

ValidateShape checks the assertion's identity fields and the baseline state, without reference to any caller-supplied prior figures.

- `capped := st.SettledRated`: The baseline settlement must itself have obeyed AT-28d, or every figure derived from it is meaningless.

### `maxCorrectionVersion`

maxCorrectionVersion is the last version the CAS token can hold. Declared rather than inlined so the exhaustion check and the field doc name the same bound.

### `lossKindForCumulative`

lossKindForCumulative is the only lawful classification of a cumulative loss figure (AT-37i): a remaining loss is REALIZED however much it shrank, and NONE is correct only at exactly zero.

One function serves the fresh path and the replay path, so the two cannot drift into disagreeing about what a stored result asserted.

### `ProcessLateEvidence`

ProcessLateEvidence applies one piece of evidence against owned state, idempotently (AT-37g).

The stored-result lookup is keyed on evidence_id and compares the WHOLE assertion, so an identical resubmission returns the stored result and re-books nothing, while any different assertion under a reused id is a conflict rather than a silent overwrite.

- `if prior, seen := st.Applied[r.EvidenceID]; seen {`: Idempotency, before anything is derived or booked.

  The comparison covers the WHOLE assertion, not just revised_rated. The record also asserts a classification and a cumulative amount, and a resubmission that keeps the rated figure while changing either of those is a different claim about the same charge — exactly the reused-key-with-new- intent case AT-37g refuses. Answering it 200 with the stored result would suppress the page and let the sender believe its new claim was accepted.

  The stored result's own figures are what the original assertion had to equal to be accepted at all, so it needs no extra persisted fields to compare against.
- `wantKind := lossKindForCumulative(derived.CumulativeLoss)`: The asserted classification must match the derived cumulative loss. A downward revision that still leaves cumulative loss is REALIZED, not NONE (AT-37i) — the loss is smaller, not absent.

### `ErrCorrectionStale`

Commit errors. They are values because the caller's response differs per case: a stale version is retryable after a re-read, a divergent overwrite never is.

ErrCorrectionStale means the state moved on after the result was derived. The caller MUST re-read and re-derive; it MUST NOT retry the same result.

### `ErrCorrectionDivergent`

ErrCorrectionDivergent means a stored evidence id is being overwritten with a different assertion.

### `ErrCorrectionObligationMismatch`

ErrCorrectionObligationMismatch means the totals the result carries do not match the obligations it emitted.

### `ErrCorrectionNotDerived`

ErrCorrectionNotDerived means the result's cumulative figures are not the ones this state and this assertion produce (AT-37h). The commit re-derives rather than trusting the figures it is handed: LateEvidenceResult is an exported struct, so totals can reach Apply without ever having passed through DeriveCorrection, and a fabricated total paired with a matching fabricated obligation satisfies every delta check while booking a loss the evidence does not support.

### `ErrCorrectionUnkeyed`

ErrCorrectionUnkeyed means the result does not name both halves of its idempotency key. An empty evidence id is not a key: every unkeyed result would collide on the same map entry, so the second one silently replays the first.

### `ErrCorrectionMalformed`

ErrCorrectionMalformed means the assertion itself is not a lawful rated figure, so nothing derived from it is meaningful.

### `ErrCorrectionVersionExhausted`

ErrCorrectionVersionExhausted means the concurrency token cannot advance without wrapping. Wrapping would send the version backwards and make an ancient result current again, which is the exact failure the CAS exists to prevent.

### `ErrCorrectionForeignCharge`

ErrCorrectionForeignCharge means the charge half of the key is not established for this write: the result was derived against a different charge than the state being committed, or one of the two does not name a charge at all. The key is the pair, so the evidence id alone never authorizes a write, and a correction nobody can attribute to a charge cannot be keyed by the pair either.

### `ChargeCorrectionState.Apply`

Apply commits a result — the atomic write of AT-37g: the stored evidence result and the cumulative totals move together, so a crash cannot leave an obligation emitted without its result recorded.

It commits only against the charge the result was derived for: the key is the pair (charge_event_id, evidence_id), so the evidence id alone never authorizes a write (AT-37g).

It is a SAFE commit boundary (AT-37j), which the earlier version was not:

- \*\*An already-applied result is an unconditional NO-OP.\*\* Previously it re-assigned the cumulative totals from the stored result, so the sequence ev1 → ev2 → replay(ev1) REWOUND BookedLoss from ev2's figure back to ev1's — silently un-booking a real loss with no ReduceBookedLoss effect to account for it. A replay must change nothing at all.
- \*\*A divergent overwrite is refused\*\*, rather than replacing one financial correction with another under a reused key.
- \*\*A fresh result requires the version it was derived from to still be current.\*\* Two workers deriving from the same state both compute deltas against the same baseline; without the check the second commit overwrites the first, booking one loss and discarding the other while both obligations were already emitted.
- \*\*The totals are RE-DERIVED, not trusted\*\* (AT-37h). LateEvidenceResult is an exported struct, so figures can reach here without having passed through DeriveCorrection, and a fabricated total paired with a matching fabricated obligation satisfies every delta check on its own terms.
- \*\*The change in totals must match the emitted obligations exactly\*\* (AT-37k), including the non-monetary ones. A result whose stored totals and stored obligations disagree is internally inconsistent, and committing it would put the ledger and the obligation outbox permanently out of step — or, for a dropped breaker trip, leave a mispriced route bleeding.

- `if st.ChargeEventID == "" || res.ChargeEventID != st.ChargeEventID {`: Both halves of the key, before anything else. Checked first because a foreign result whose evidence id happens to be stored here would otherwise be dismissed as a replay, silently swallowing another charge's correction.

  Both sides must NAME the charge, not merely agree: if the loaded state left it blank, every result derived from it is blank too, and the comparison passes for any pair of unattributed states — which is the same cross-charge write with the check nominally in place.
- `if res.EvidenceID == "" {`: The evidence half must be named too, and before the map is consulted: the empty string is a single shared entry, so the first unkeyed result would book itself and every later one would silently replay it.
- `return st, nil`: Unconditional no-op: the totals already reflect this evidence, and anything newer that landed since must not be rewound.
- `want, err := DeriveCorrection(st, res.RevisedRated)`: AT-37h: re-derive from owned state and the assertion, and refuse figures that are not the ones this charge actually produces. Without this the commit only checks that the result is consistent WITH ITSELF, which a fabricated total and a matching fabricated obligation both are.
- `lossDelta, err := SubAmount(res.CumulativeLoss, st.BookedLoss)`: AT-37k: the deltas implied by the totals must equal the obligations.
- `if res.Obligations != want.Obligations {`: The signals count too. A result that drops TripOverageBreaker leaves a route priced wrongly and still serving; one that drops AlertPlatformLoss books a loss no human is told about. Both are obligations under AT-28e, and the monetary comparison above cannot see either.
- `if st.Version == maxCorrectionVersion {`: The token must stay monotonic: wrapping would send the version backwards and make an ancient result current again, which is precisely what the compare-and-set exists to stop.

### `ApplyLateEvidence`

ApplyLateEvidence is the single atomic operation callers should prefer: derive and commit under one read of the state, so no version can move in between. ProcessLateEvidence plus Apply remain available for the case where the two halves genuinely must be separated, and Apply's CAS is what makes that safe.

### `DeliveryPhase`

DeliveryPhase is how far the resolution's delivery to billing had got when the process died. Before S10 it is always DeliveryNotStarted.

### `DeliveryNotStarted`

DeliveryNotStarted: the envelope is committed but the dispatcher has not sent it. The authorization therefore CANNOT be terminal yet.

### `DeliveryInFlight`

DeliveryInFlight: sent, outcome unknown. The authorization may be live or may already hold the matching terminal.

### `DeliveryAcked`

DeliveryAcked: billing committed and answered, but the ack was lost. The authorization MUST hold the matching terminal — a live hold here would mean billing acked without committing.

### `RecoveryAction`

RecoveryAction pairs the billing operation a recovery path issues with the authorization states it must be correct against.

The pairing is load-bearing at the settled crash points: a SETTLED attempt carries exactly one resolution (AT-18), so recovery redelivers \*that\* one — a CAPTURE resolution redelivers Capture against ACTIVE or CAPTURED, and a RELEASE resolution redelivers Release against ACTIVE or RELEASED. The combinations never cross, and modelling them as one op over both terminals would claim that redelivering a capture over a released authorization is a legitimate recovery step. It is not — it is the AZ-26 platform-loss alert.

### `RecoveryAction.Op`

Op is the billing operation to issue. Empty means none is needed.

### `RecoveryAction.AuthorizationStates`

AuthorizationStates lists the authorization states possible when this action runs. Op MUST be safe (idempotent, non-double-charging) against every one of them.

### `CrashPoint`

CrashPoint is one enumerated failure position in the coordinator saga.

### `CrashPoint.ID`

ID is the K-number from ADR-0002 §7.

### `CrashPoint.SagaStep`

SagaStep is the §7 step (S1..S10) the process was executing when it died. It is recorded separately from Recovered because the two are independent facts: the attempt state says what is durable, the step says how far the distributed operation got. Deriving the reachable authorization states from the step and cross-checking them against each action's declared set is what makes the lattice checkable rather than self-asserting.

### `CrashPoint.Delivery`

Delivery is how far resolution delivery had progressed. It matters only at S10 and is what distinguishes K8 from K9 from K10 — the attempt state is SETTLED in all three, but which authorization states are reachable differs completely.

### `CrashPoint.Recovered`

Recovered is the attempt state a recovering process observes.

### `CrashPoint.Actions`

Actions is the recovery path. More than one entry means the path branches on durable state (typically the recorded resolution), and each branch MUST be correct on its own.

### `CrashPoint.Resolves`

Resolves is the attempt state recovery drives towards.

### `CrashPoint.Note`

Note is the reason, kept short enough to read in a test failure.

### `CrashPoint.Compensations`

Compensations flattens the recovery path's operations, skipping the no-op branches.

### `CompensationLattice`

CompensationLattice is the ADR-0002 §7 table as data. Every crash point has exactly one recovery action, derivable from the attempt row alone (AT-33) — if it were not, the state machine would be wrong, not the reaper.

- `liveHold := []AuthorizationState{AuthorizationActive, AuthorizationStranded}`: liveHold: the authorization is durably ACTIVE and the reaper may already have stranded it. STRANDED is ACTIVE with an alarm attached (AZ-1), so every pre-settlement recovery must be correct against both.
- `freshResolution := []RecoveryAction{`: freshResolution is a FIRST resolution: the attempt has not settled, so the authorization cannot yet be terminal.
- `committedNotDelivered := []RecoveryAction{`: committedNotDelivered: the envelope exists but was never sent, so the authorization is necessarily still live. Declaring a terminal here would claim billing had acted on a message it never received.
- `deliveredAckLost := []RecoveryAction{`: deliveredAckLost: billing committed and answered; the ack was lost. Each branch therefore meets ONLY its own matching terminal. A live hold here would mean billing acked without committing.
- `deliveryInFlight := []RecoveryAction{`: deliveryInFlight: sent, outcome unknown — live OR the matching terminal.

### `ReachableAuthorizationStates`

ReachableAuthorizationStates derives, from the saga step and delivery phase alone, which authorization states a crash point can actually observe.

It deliberately does NOT read the crash point's declared action sets: the point of having both is that they are computed independently and compared, so a declaration that drifts from the saga's own ordering is caught.

- `out = append(out, AuthorizationStranded)`: Only attempts at or beyond DISPATCHING are ever stranded.
- `switch delivery {`: S10: the answer turns entirely on how far delivery got.

### `FenceClaim`

FenceClaim models the monotone settlement fence. Fencing MUST extend across the process boundary: the token travels in the outbox payload and billing refuses a lower-token resolution (AT-25, AZ-22). Core-only fencing does not stop two finalizers from both reaching billing.

### `FenceClaimableStates`

FenceClaimableStates are the attempt states from which an expired lease may be taken over (AT-23).

SETTLING is INCLUDED, and its absence was a real defect: AT-23's predicate listed only DISPATCHING/PROVIDER_ACCEPTED/UNCERTAIN while the crash lattice's K11 says a finalizer that died holding the fence during SETTLING is replaced after its lease expires. With SETTLING excluded, K11 was unrecoverable — the attempt would sit in SETTLING forever with a dead owner, holding the customer's credit, and no worker able to claim it. SETTLING is precisely the state a worker occupies while doing out-of-process work, so it is the state most likely to be interrupted.

### `IsFenceClaimable`

IsFenceClaimable reports whether an attempt in this state may be taken over.

### `MayClaimFence`

MayClaimFence reports whether a worker may take ownership: the attempt must be in a claimable state, the lease must have expired (or never existed), and the new token must strictly exceed the current one (AT-23).

### `FenceWriteAllowed`

FenceWriteAllowed reports whether a write carrying heldToken may proceed (AT-24). A finalizer whose lease was stolen writes zero rows and MUST abort rather than retry under its old token.

### `MayCommitResolution`

MayCommitResolution is the conditional guard the settle transaction MUST run (AT-19a). SETTLED, the exact resolution, and the outbox envelope commit atomically under a check that the committing worker still holds the current fence; a worker whose lease was stolen matches zero rows and therefore never produces an envelope at all.

This is what makes ADR-0001 §11 row 32 — a lower-fenced capture arriving first and winning — unreachable in practice rather than merely mitigated: the lower-fenced worker cannot emit an envelope, so nothing is in flight for it to win with.

### `ResolutionPayload`

ResolutionPayload is the single typed representation of a resolution on the wire. It is the ONE source from which both the semantic core (ADR-0001 §6) and the [SettlementMoney] are derived (AZ-20e).

Deriving both from one value is the point. Carrying a free-form field map for equality alongside a separate money struct for validation gives two independent inputs that can contradict each other: the map could say customer_charge is 0.40 while the struct says 3.00, and each check would pass on its own view. There is then no single answer to "what did this operation assert", which is the question the whole protocol is built on.

### `ResolutionPayload.ReleaseReason`

ReleaseReason is NULL-equivalent (empty) on a CAPTURE and required on a RELEASE. It is part of the shared envelope either way (AT-19c).

The envelope's evidence_kind is NOT a field here: it lives on Money, which is the one place the loss classification it constrains also lives. A second copy on the payload would be the same two-independent-inputs defect AZ-20e closed for the money amounts — the two could disagree, and each validator would pass on its own view.

### `ResolutionPayload.EvidenceKind`

EvidenceKind is the envelope field, read from the single place it is stored.

### `ResolutionPayload.SemanticCore`

SemanticCore renders the payload as the field map ADR-0001 §6 compares. Every value comes from this struct, so the comparison and the money validation can never see different numbers.

- `"resolution":                string(p.Resolution),`: The resolution KIND is part of the core (AZ-20g). Without it, a Release carrying a Capture payload whose other fields happen to match compares EQUAL, and the stored-result short-circuit answers 200 for a message that asserts the opposite outcome.
- `"evidence_kind":      string(p.Money.EvidenceKind),`: Both derived from Money, so the compared core and the validated money record can never disagree about the evidence (AZ-20e).

### `boolField`

boolField renders a bool for the semantic core. "known"/"unknown" rather than true/false so a core dump reads unambiguously.

### `ResolutionPayload.ValidateShape`

ValidateShape checks the payload's non-money fields, including that its declared resolution matches the operation carrying it (AZ-20f). A Capture bearing a RELEASE payload is not a divergent retry, it is a noncanonical message, and answering it with a payload-comparison verdict would describe the wrong fault.

- `}`: no release/evidence rule applies to a shadow observation

### `ResolutionEnvelope`

ResolutionEnvelope is the outbox/wire payload. It carries the \*resolution\*, not merely a charge amount (AT-19) — reconciliation is over resolutions.

The envelope is IMMUTABLE once committed (AT-19a). Every redelivery, redrive and disaster replay resends the byte-identical stored envelope, including its fence token — nothing downstream re-derives a resolution at delivery time. That is what makes a lower fence reaching billing proof of a genuinely fenced-out writer rather than an artefact of re-derivation, which in turn is what lets ADR-0001 §7 evaluate fence precedence before payload equality.

### `ResolutionEnvelope.Validate`

Validate checks the envelope's internal consistency before it is appended to the outbox. TODO(C0): the coordinator calls this in the settle transaction, and the dispatcher refuses to deliver an envelope that fails it.

### `BillabilityOutcome`

BillabilityOutcome is one row of the versioned billability matrix. The default rule (AT-39): a customer charge requires durable evidence attributable to the serving provider; evidence-free ambiguity and failed-fallback costs are platform loss in v1.

### `BillabilityMatrix`

BillabilityMatrix is the ADR-0002 §9 table as data. It is versioned per route/provider on the attempt via settlement_policy_version; changing it MUST NOT retroactively re-rate an attempt admitted under an earlier version (AT-40).

TODO(C1): the CreditGate consumes this table, and route-conformance CI fails on an inference route with no classification (AT-41).

## authorization.go

ADR-0001: credit-authorization protocol

This file projects ee/docs/adr/0001-credit-authorization-protocol.md. Rule ids (AZ-n) name the normative statement each declaration encodes.

The amount guard used to have a second, weaker home here: a `ValidateCapture` helper that checked only `0 <= customer_charge <= authorized_amount`. It is deleted rather than kept, because it was exactly the second incomplete source of truth AZ-20e exists to eliminate.

It ignored `rated_actual` entirely, so it could not see an UNDER-charge, a loss misclassification, or an unbounded estimate — every equation AT-28d adds on top of `charge <= ceiling`. It had no production caller; the money guard is SettlementMoney.ValidateWithObligations, reached at step 7 of ResolveOperation below, and its coverage is asserted by TestCaptureCeilingIsTheOnlyMoneyGuard. Keeping a laxer copy alive next to the real one is how a caller ends up validating money against the weaker of two answers.

Status leases for FREE_STATUS_APPROVED (ADR-0001 §10)

Admission refusal vocabulary (ADR-0001 §9)

### `AuthorizationState`

AuthorizationState is the lifecycle of one credit authorization, keyed by charge_event_id. ADR-0001 §1.

### `AuthorizationAbsent`

AuthorizationAbsent is the zero value: no row exists for this charge_event_id. It is a real, reachable state of the protocol, not an error — Cancel over it creates a tombstone (AZ-7).

### `AuthorizationActive`

AuthorizationActive holds a grant-allocated reservation. AZ-3.

### `AuthorizationStranded`

AuthorizationStranded is ACTIVE with an alarm attached: the outcome is unknown and the hold deliberately stays. NOT terminal (AZ-1).

### `AuthorizationCaptured`

AuthorizationCaptured is terminal; exactly one charge effect exists and customer_charge \<= authorized_amount (AZ-I2, AZ-I5).

### `AuthorizationReleased`

AuthorizationReleased is terminal; zero charge effects plus one terminal release record carrying a reason and an evidence kind (AZ-I3).

### `AuthorizationCancelled`

AuthorizationCancelled is terminal; compensated before any provider contact. May exist as a tombstone with no preceding ACTIVE (AZ-7, AZ-I4).

### `AllAuthorizationStates`

AllAuthorizationStates enumerates every state, including the absent one.

### `AuthorizationState.IsTerminal`

IsTerminal reports whether the state may never change again. STRANDED is deliberately not terminal — AZ-1 forbids any sweep or report from treating it as one.

### `AuthorizationState.HoldsReservation`

HoldsReservation reports whether the state keeps grant value reserved (AZ-I6). Both ACTIVE and STRANDED do.

### `AuthorizationOp`

AuthorizationOp is one protocol operation. Every operation is keyed on charge_event_id, is idempotent, and carries an operation_epoch and an op_id. ADR-0001 §2.

### `AllAuthorizationOps`

AllAuthorizationOps enumerates the closed operation set. A new operation is an ADR change, not an implementation detail.

### `PayloadRelation`

PayloadRelation describes how a retry's semantic core compares to the stored one. Comparison is on the semantic core only — never on bytes, and never including op_id, transport headers, or timestamps (AZ-12).

### `PayloadNA`

PayloadNA means the outcome does not depend on payload comparison, either because nothing is stored yet or because the rule is payload-insensitive (e.g. Authorize over a tombstone, AZ-8).

### `PayloadEqual`

PayloadEqual means the semantic cores match (AZ-12).

### `PayloadDivergent`

PayloadDivergent means they differ (AZ-13).

### `ComparePayloads`

ComparePayloads derives the PayloadRelation from two semantic cores rather than taking the caller's word for it.

`fields` is the operation's semantic core from AuthorizationIdempotency. Only those fields are compared: everything else (op_id, transport headers, timestamps) is excluded by AZ-12. A field present in the core but MISSING from either map is treated as divergent — an absent field is not a matching field, and quietly treating it as one is how a narrow comparison lets a different financial statement through.

### `SemanticCoreFor`

SemanticCoreFor returns the fields compared for an operation.

### `AlertLevel`

AlertLevel is the observability obligation attached to an outcome. It is part of the contract because AZ-14/AZ-15 distinguish "return 200 and count it" from "return 409 and page".

### `AuthorizationOutcome`

AuthorizationOutcome is what an operation MUST do, not what an implementation happens to do.

### `AuthorizationOutcome.Next`

Next is the state after the operation. For refusals it equals the state the operation arrived at — refusals never mutate state.

### `AuthorizationOutcome.HTTPStatus`

HTTPStatus is the status the billing surface MUST answer with.

### `AuthorizationOutcome.Code`

Code is the stable machine-readable result/error code. Core's client treats these as a typed vocabulary, not as opaque error text.

### `AuthorizationOutcome.Alert`

Alert is the observability obligation.

### `AuthorizationOutcome.MovesMoney`

MovesMoney is true only when the operation writes a charge effect.

### `AuthorizationOutcome.Rule`

Rule names the ADR-0001 statement this outcome encodes.

### `transitionKey`

transitionKey indexes the authorization transition table.

### `CodeAuthorized`

Stable result/error codes. Core's authorization client switches on these.

### `CodeContinueProcessing`

CodeContinueProcessing means "admitted, keep going" — the operation is neither refused nor already applied. Distinct from CodeStoredResult, which asserts a terminal result exists.

### `CodeNoncanonicalPayload`

CodeNoncanonicalPayload marks a message whose typed payload is malformed or disagrees with the operation carrying it. Distinct from a payload CONFLICT: the message is not a competing intent, it is not a valid message at all, so answering it with a comparison verdict would name the wrong fault.

### `authorizationTransitions`

authorizationTransitions is the complete ADR-0001 transition table. Every (state, op) pair is present: an omission would be an undefined protocol behaviour, and TestAuthorizationTableIsTotal fails on one.

Entries registered under PayloadNA apply to every payload relation unless a more specific entry exists — see TransitionAuthorization.

- `{AuthorizationAbsent, OpAuthorize, PayloadNA}: {`: From absent (no row)
- `Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeCancelledTombstone,`: Cancel with no row atomically creates a terminal tombstone. This is what makes cancel a \*complete\* compensation for a lost Authorize.
- `Next: AuthorizationAbsent, HTTPStatus: 409, Code: CodeUnknownAuthorization,`: Deliberately NOT a tombstone: only Cancel creates one (AZ-16 note).
- `Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeCancelled,`: Legal only with durable proof of non-contact; core asserts it, billing records it verbatim and cannot verify it (AZ-10).
- `{AuthorizationStranded, OpAuthorize, PayloadEqual}: {`: From STRANDED (resolvable, hold retained)
- `Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeReleased,`: Audited, evidence-policy-backed. At evidence-window expiry this is the audited RELEASE with loss_kind = EXPOSURE_ONLY (AZ-25).
- `Next: AuthorizationStranded, HTTPStatus: 409, Code: CodeStrandedNeedsResolution,`: The enforcement point for "deadline expiry is operational, never financial": a stranded hold cannot be cancelled away.
- `{AuthorizationCaptured, OpAuthorize, PayloadEqual}: {`: From CAPTURED (terminal, money moved)
- `Next: AuthorizationCaptured, HTTPStatus: 409, Code: CodeCaptureConflict,`: First terminal result stands; the divergent retry never wins.
- `{AuthorizationReleased, OpAuthorize, PayloadEqual}: {`: From RELEASED (terminal, no money moved)
- `Next: AuthorizationReleased, HTTPStatus: 409, Code: CodeAlreadyReleased,`: Money-divergent: one writer resolved to no charge, another to a charge. Late upward evidence is platform loss, never a new debit (AZ-26) — and the divergence itself is a settlement bug, so page (AZ-15).
- `Next: AuthorizationReleased, HTTPStatus: 200, Code: CodeStoredResult,`: Money-equivalent terminal mismatch: truthful state, 200, counter.
- `{AuthorizationCancelled, OpAuthorize, PayloadNA}: {`: From CANCELLED (terminal, possibly a tombstone)
- `Next: AuthorizationCancelled, HTTPStatus: 409, Code: CodeAuthorizationCancelled,`: Payload-insensitive: authorize NEVER resurrects a cancelled row. Core must not dispatch and must answer the client 503 (AZ-8, AZ-30).
- `Next: AuthorizationCancelled, HTTPStatus: 409, Code: CodeAuthorizationCancelled,`: Core dispatched after compensating: a coordinator bug, page.
- `Next: AuthorizationCancelled, HTTPStatus: 200, Code: CodeStoredResult,`: Money-equivalent, so 200 with the truthful state stops the retry loop. But a Release means core settled an attempt whose authorization it had already compensated as provably-not-contacted, which contradicts the non_contact_proof recorded on the tombstone: one of the two assertions is false. Page (AZ-14a).

### `TransitionAuthorization`

TransitionAuthorization resolves one protocol step.

Lookup order, and why it is this order:

1. the exact (state, op, payload) entry;
2. the payload-insensitive (PayloadNA) entry — the rule does not depend on comparison, e.g. Authorize over a tombstone (AZ-8);
3. the PayloadDivergent entry.

Step 3 is the fail-closed rule: when a state \*does\* carry a stored payload but the caller could not establish equality, "unknown" MUST resolve to the conservative outcome. Treating an unestablished comparison as equality would let a divergent retry return the stored result and silently pick a winner between two different intents, which AZ-13 forbids.

The second return value is false only if the table is incomplete, which TestAuthorizationTableIsTotal makes impossible to ship.

### `RowPresence`

RowPresence is what billing durably holds for a charge_event_id when an operation arrives. It is a distinct input from the state itself because the replay horizon guards \*row creation\* only (AZ-18/AZ-19), so "would this operation create new state?" cannot be answered from the state alone.

### `RowAbsent`

RowAbsent: no row. Authorize and Cancel would CREATE state here.

### `RowLive`

RowLive: a row exists in ACTIVE or STRANDED. No creation occurs.

### `RowTerminal`

RowTerminal: a row exists in a terminal state. No creation occurs, and the stored result is returned regardless of epoch (AZ-19).

### `PresenceOf`

PresenceOf projects a state onto its row presence.

### `OperationRequest`

OperationRequest is everything the guards read, so precedence can be evaluated as one pure function rather than as scattered early returns whose order is an accident of the code.

### `OperationRequest.StoredResolution`

StoredResolution and IncomingResolution are the typed payloads for the two resolution operations. Both the semantic core AND the money record are derived from them (AZ-20e), so equality and money validation can never see contradictory inputs.

StoredResolution nil means nothing is stored yet.

### `OperationRequest.StoredCore`

StoredCore and IncomingCore carry the semantic core for the NON-resolution operations (Authorize; Cancel and Strand have empty cores). The relation between them is DERIVED by the resolver via ComparePayloads — callers cannot assert PayloadEqual themselves (AZ-20c). A caller able to declare its own retry "equal" could bypass AZ-13 entirely, which is the whole point of comparing.

### `OperationRequest.AgeSeconds`

AgeSeconds is now - operation_epoch. Negative means a future epoch.

### `OperationRequest.FenceToken`

FenceToken is the token the resolution carries; HighestFenceSeen is the highest billing has ever recorded for this charge_event_id. Zero on both means fencing does not apply (Authorize, Cancel, Strand).

### `OperationRequest.cores`

cores returns the stored and incoming semantic cores, derived from the typed resolution payload for the resolution operations and read from the generic maps otherwise.

### `OperationRequest.PayloadRelationOf`

PayloadRelationOf derives the request's payload relation. Exposed so a caller can observe what the resolver concluded, never so it can override it.

### `OperationRequest.Money`

Money is the money record the operation asserts, derived from the same typed payload the semantic core comes from (AZ-20e).

### `ResolvedOperation`

ResolvedOperation is the outcome plus the guard that decided it.

### `ResolvedOperation.DecidedBy`

DecidedBy names the precedence step that produced the outcome.

### `ResolvedOperation.Payload`

Payload is the relation the resolver derived, recorded so an audit can see what was compared.

### `ResolvedOperation.CacheControlNoStore`

CacheControlNoStore is true whenever the response must not be cached — mandatory on the replay-horizon refusal, because a cached 410 would poison a later legitimate operation reusing an intermediary.

### `ResolvedOperation.Obligations`

Obligations the caller MUST discharge. They are returned as data rather than left to a predicate the caller may forget to call (AZ-29a).

### `ResolvedOperation.HighestFenceAfter`

HighestFenceAfter is the value billing MUST durably record as the new highest-seen fence for this charge_event_id.

It advances on EVERY fenced operation against an existing row — including one refused by terminal-state precedence (AZ-22d). A higher fence that arrives and is rejected because the row already settled still proves that a later finalizer generation existed, so forgetting to record it would let an INTERMEDIATE fence arrive afterwards and be wrongly accepted as current.

### `StepEpochSanity`

Precedence step names, in evaluation order.

### `ResolveOperation`

ResolveOperation applies every guard in the one normative order (ADR-0001 §7). Encoding the order as data rather than as control flow is the point: two of these guards can both fire on the same request, and which one answers changes what the caller does next.

Order, and why each step sits where it does:

1. epoch sanity — a far-future epoch is an indefinite replay licence, so it is rejected before anything reads state.
2. stored terminal result — AZ-19. A terminal row answers with its stored result regardless of epoch, or disaster replay would 410 on operations that already settled. Only an EQUAL payload short-circuits here; divergence falls through to the transition table so it can 409.
3. unknown_authorization — AZ-16. Capture/Release/Strand never create a row, so when none exists they are refused here. This step precedes the replay horizon deliberately: the horizon guards creation, and these operations attempt none, so a stale Capture must read `unknown_authorization` (a settlement bug) rather than `outside_replay_horizon` (a retention artefact).
4. replay horizon — AZ-18. Reached only by Authorize and Cancel against an absent row, i.e. exactly the operations that would create state.
5. fence precedence — AZ-22, and it precedes payload comparison (AZ-12). A lower-fenced writer has no authority to assert anything, so its "equal" payload is coincidental. Because every redelivery carries the stored envelope's own fence (ADR-0002 AT-19), a lower fence can only come from a genuinely fenced-out writer, which is worth surfacing rather than absorbing as a no-op.
6. the state × operation × payload transition table.
7. the amount guard, last, because it is meaningful only once the transition is known to be legal.

- `highestAfter := r.HighestFenceSeen`: The new highest-seen fence. It advances on every fenced operation against an existing row, whatever the outcome (AZ-22d).
- `out.HighestFenceAfter = r.HighestFenceSeen`: A rejected-as-invalid epoch is not evidence of a finalizer generation, so it must not advance the fence.
- `if isFencedOp(r.Op) {`: 1b. payload canonicality, BEFORE the stored-result short-circuit and before the transition table (AZ-20h).

  This ordering is load-bearing. With canonicality after the stored-result step, a Release carrying a CAPTURE payload whose other fields happened to match a stored capture compared EQUAL and was answered `200 stored` — a message asserting the opposite financial outcome, acknowledged as an already-applied duplicate. Epoch sanity still precedes it (a far-future epoch is rejected before anything is parsed) and fence precedence still precedes the transition table, so neither of those relative orders moves.
- `if presence == RowTerminal && rel == PayloadEqual && !fencedOut(r) {`: 2. stored terminal result, epoch-exempt (AZ-19).
- `if presence == RowAbsent && r.Op != OpAuthorize && r.Op != OpCancel {`: 3. unknown_authorization for the operations that never create a row.
- `if presence == RowAbsent && r.AgeSeconds > r.HorizonSeconds {`: 4. replay horizon — creation only.
- `if fencedOut(r) {`: 5. fence precedence, before payload comparison.
- `res := wrap(out, StepTransition)`: 7. the money guard. BOTH resolutions go through it: a Release asserts a

  money record too (rated cost, loss classification, exposure bound), and skipping it let a release declare an unclassified provider cost or a non-zero customer charge and be accepted (AZ-28i).
- `problem, obligations, valid := r.Money().ValidateWithObligations(resolution)`: Canonicality was already established at step 1b.
- `res.Obligations = obligations`: The obligations are preserved on BOTH paths. A capped capture still owes its breaker trip even when the record is malformed, and — the defect this replaces — an under-ceiling formatting error owes nothing, where unconditionally installing the trip would have failed every subsequent ENFORCED admission on the route for a non-pricing reason (AT-28f).
- `code := CodeCaptureConflict`: The refusal code is a TYPED VOCABULARY the core-side client branches on, so it has to name the operation that actually failed. AZ-28's ceiling code is keyed on the fault rather than the operation — a charge above the ceiling is `capture_exceeds_authorization` whichever resolution asserted it — but everything else is a conflict, and an unconditional `capture_conflict` answered a malformed RELEASE with the name of an operation it never performed. `release_conflict` exists for exactly this and is already what the RELEASED × divergent cell uses.

### `isFencedOp`

isFencedOp reports whether the operation carries a fence token at all. Only the two resolutions do; Authorize, Cancel and Strand are unfenced because AT-19 puts the token on the resolution.

### `fencedOut`

fencedOut reports whether the request carries a lower fence than billing has already recorded (AZ-22a).

### `IdempotencyKind`

IdempotencyKind names the storage that enforces an operation's idempotency.

### `IdempotencyRowPK`

IdempotencyRowPK: the charge_event_id primary key itself.

### `IdempotencyTerminalState`

IdempotencyTerminalState: terminal state plus the stored payload.

### `IdempotencyStateFlag`

IdempotencyStateFlag: the presence of a non-terminal marker state.

### `IdempotencyEffectUnique`

IdempotencyEffectUnique: UNIQUE(effect_type, source_id) on ledger_effects (AZ-6 table row, LG-7).

### `IdempotencySpec`

IdempotencySpec records, per operation, what enforces idempotency and which fields form the semantic core compared on retry (AZ-12, AZ-13).

### `AuthorizationIdempotency`

AuthorizationIdempotency is the ADR-0001 §6 table as data.

The semantic cores are deliberately WIDE. A narrow core silently accepts a retry that differs in a field the core omits, and every omitted field here would change what is recorded against a customer's money: a different currency, a different pricing or settlement-policy version, or a different loss classification is a different financial statement even when the charged amount happens to match. Anything excluded from a core is a field the protocol promises not to notice.

- `resolutionCore := []string{`: The four money fields plus every version and attribution field appear in BOTH resolution cores. The two resolutions carry the SAME envelope shape (ADR-0002 AT-19), so anything present for one and absent for the other would be a field the protocol notices on a CAPTURE and ignores on a RELEASE — an asymmetry with no justification.
- `"resolution",`: The resolution KIND is compared (AZ-20g): otherwise a Release bearing a Capture payload with otherwise-matching fields is "equal".
- `"evidence_kind", "rated_actual_known",`: The evidence facts are compared too (AT-28l): two resolutions that agree on every amount but disagree about whether a rated figure EXISTS are asserting different things about the same interaction, and the loss classification each supports is different.

### `NonSemanticField`

NonSemanticField names a field that travels on the wire but is deliberately EXCLUDED from every semantic core, with the reason. AZ-20d requires the exclusion list to be explicit: an unlisted field that is also absent from every core is indistinguishable from an oversight.

### `NonSemanticFields`

NonSemanticFields is the closed exclusion list.

### `IsDeclaredNonSemantic`

IsDeclaredNonSemantic reports whether a field is on the exclusion list.

### `ReplayDecision`

ReplayDecision is the horizon check's verdict.

### `ReplayDecision.CacheControlNoStore`

CacheControlNoStore is mandatory on a refusal: a cached 410 keyed on the request would poison a later legitimate operation that reaches billing through the same intermediary.

### `CheckReplayHorizon`

CheckReplayHorizon decides whether an operation may create new state.

The horizon guards ROW CREATION only, so it takes the row's presence rather than a "has a stored result" boolean:

- RowTerminal — return the stored result regardless of epoch (AZ-19). Inverting this breaks disaster replay: a re-driven month-old outbox would 410 on operations that already settled, and reconciliation would report drift that does not exist.
- RowLive — an ACTIVE or STRANDED row already exists, so no creation is attempted and the horizon does not apply. A stale Capture against a live hold must be allowed to settle it; refusing would leave the hold stranded forever for a retention reason.
- RowAbsent — this is the only case the horizon guards.

ageSeconds is now - operation_epoch; it is negative for a future epoch.

- `return ReplayDecision{Admit: true, HTTPStatus: 200, Code: CodeStoredResult, Rule: "AZ-19"}`: A terminal row HAS a stored result, so the horizon is bypassed by returning it (AZ-19).
- `return ReplayDecision{Admit: true, HTTPStatus: 200, Code: CodeContinueProcessing, Rule: "AZ-18a"}`: A live row has NO stored result — it is ACTIVE or STRANDED and still awaiting resolution — so the operation must be admitted to CONTINUE PROCESSING, not answered with a result that does not exist. Returning CodeStoredResult here would tell the caller its operation had already been applied, so a stale-but-valid Capture would be acknowledged without ever settling the hold, stranding it forever while every party believed it was resolved (AZ-18a).
- `}`: no stored row: fall through to the horizon check

### `RetentionPolicy`

RetentionPolicy holds the retention windows whose ordering is a protocol invariant rather than a tuning choice (AZ-11, AZ-I10).

### `RetentionPolicy.Validate`

Validate enforces AZ-11/AZ-I10. A configuration that violates it MUST be rejected at boot: reaping a tombstone while its charge_event_id is still inside the replay horizon lets a delayed Authorize create a NEW authorization over an already-compensated operation.

- `if c.v <= 0 {`: A negative or zero window is not a lenient setting, it is an inverted one: a non-positive replay horizon rejects every operation and a non-positive retention reaps every tombstone immediately.

### `SubjectStatus`

SubjectStatus is the admission-relevant projection billing leases out.

### `StatusLease`

StatusLease is an advisory read with a hard expiry and a freeze epoch. It is never a hold: it reserves nothing, appears in no `reserved` total, and is not capturable (AZ-36).

### `StatusLease.LeaseAdmits`

LeaseAdmits reports whether core may admit a FREE_STATUS_APPROVED attempt on this lease (AZ-33). Unknown status is never "probably fine": a false return means 503, not a free admission.

### `StatusLease.ValidateLeaseBound`

ValidateLeaseBound enforces AZ-35: a lease may not outlive the freeze-propagation bound, nor the activation-cache valid_until bound of the plan's §4.8. A longer-lived lease reintroduces the stale-SHADOW hazard that two-phase activation exists to close.

### `AdmissionRefusal`

AdmissionRefusal is one row of the differentiated-failure table. The four dialects share one envelope shape; only the code and status differ (AZ-30).

### `AdmissionRefusals`

AdmissionRefusals is the ADR-0001 §9 table as data. The distinction that matters most: 503 for unavailability, never 402 (AZ-31) — telling a funded customer to buy credits because billing was unreachable is an accuracy failure, not a UX nit.

## doc.go

Package billingcontract is the machine-checkable projection of the three billing protocol ADRs. It holds the state enums, the transition tables, the idempotency-key vocabulary and the invariant checkers that ee/docs/adr/0001..0003 state normatively, so that a divergence between a document and an implementation is a test failure rather than a review miss.

Sources of truth, in order:

```text
ee/docs/billing-subject-contract.md  (A0: subject, principals, ids)
ee/docs/adr/0001-credit-authorization-protocol.md (AZ-*)
ee/docs/adr/0002-attempt-admission-settlement.md  (AT-*)
ee/docs/adr/0003-ledger-grants-debt.md            (LG-*)
```

Every exported identifier here carries the rule id it encodes. When an ADR changes, this package changes in the same commit.

\# Scope

This package is a \*contract projection\*, not an implementation:

- It contains no I/O, no SQL and no HTTP, and it adds no runtime or third-party dependency to any service that imports it (its only imports are stdlib: errors, math, regexp, sort, strconv). It therefore cannot break a service build or change a deployed binary's dependency set.
- It models the money-relevant \*shape\* of each protocol: which transitions exist, what each one must answer, which invariants must hold. It does not decide table layout, retry intervals, index choices, or SQL-vs-service placement — those are implementation judgment.
- Amounts use the fixed-point [Amount] type (micro-USD). Production storage is numeric(24,12) per ADR-0003; this projection needs exact integer arithmetic for invariant checks, not the production precision.

\# Who fills in the TODOs

The transition tables, the crash/ordering fixtures and the ledger-identity checker are complete and asserted today. The behavioural gaps are marked `TODO(B2)` and `TODO(C0)` and name what they wait for:

```text
B2 — wallets/grants/effects/authorizations: the real allocation planner,
     the typed transactional operations, the debt-provenance tables.
C0 — core foundation: billing_attempts, the coordinator, the reaper, the
     fenced finalizer, execution_id, route-classification CI.
```

A TODO here is a promise that a property test will replace an assertion on the table with an assertion on the implementation, driven by the same fixture.

## ledger.go

ADR-0003: ledger, grants, debt and refund equations

This file projects ee/docs/adr/0003-ledger-grants-debt.md. Rule ids (LG-n) name the normative statement each declaration encodes.

Reversal and compensation provenance (LG-6, LG-12, LG-13)

Merge and manual adjustment (LG-27, LG-28)

Typed transactional operations (LG-20)

Refund eligibility (LG-22, LG-23)

Downward corrections (LG-18, LG-19)

### `EffectType`

EffectType is the closed set of signed ledger effects (ADR-0003 §3). ledger_effects is append-only: no UPDATE, no DELETE, ever (LG-I5).

### `EffectMergeValueOut`

A merge moves TWO independent quantities and therefore needs four effects, not a debit/credit pair (LG-28). Grant value and debt travel in opposite directions on the ledger: the losing subject's debt leaving is a CREDIT to its balance, while the gaining subject receiving that debt is a DEBIT to its own. Modelling a merge as one symmetric pair silently mis-signs every merge of a subject that owes money.

### `EffectType.EffectSign`

EffectSign is the sign an effect type MUST carry. Zero means either sign is legal (manual adjustments only).

### `AllEffectTypes`

AllEffectTypes enumerates the closed set.

### `IsKnownEffectType`

IsKnownEffectType reports whether t is in the closed set. An unknown type in a wallet is not a harmless extra row: the invariant checker cannot know whether it should have moved a lot or the debt account, so it cannot verify LG-1 at all.

### `Effect`

Effect is one append-only ledger row. (Type, SourceID) is UNIQUE (LG-7): a duplicate insert with an equal payload returns the stored effect, and an unequal one is a 409 plus an alert.

### `Effect.Amount`

Amount is signed. Its sign MUST agree with Type.EffectSign() unless the type permits either.

### `Effect.ValidateSign`

ValidateSign enforces the LG-7-adjacent shape rule: a deposit credit is never negative, a spend capture is never positive, and no effect is ever a zero-amount row (a zero effect is either a bug or a placeholder, and both break the one-effect-per-economic-event reconciliation).

### `GrantLot`

GrantLot projects one credit_grants row's allocation columns. Every column is additive, which is why grant_remaining can exceed original once restorations land — every reader must expect that (ADR-0003 Consequences).

### `GrantLot.SpendAllocations`

SpendAllocations is the immutable historical record of what was charged against this lot. A downward correction does NOT decrement it; it appends to Restorations instead (LG-18).

### `GrantLot.RevocationAllocations`

RevocationAllocations may only be allocated against lots created by the reversed deposit (LG-12).

### `GrantLot.MergeTransfersOut`

MergeTransfersOut is value that left this lot because its subject was merged away (LG-28c). It is its OWN column, not folded into Expiries: expiry means the customer's money lapsed and nobody has it, whereas a merge transfer means the money still exists on another subject. Recording a transfer as an expiry would make a healthy consolidation look like customer money quietly evaporating, and would put it in the expiry reports finance uses to measure exactly that.

### `GrantLot.SpendPriority`

SpendPriority, ExpiresAtUnix and CreatedAtUnix form the allocation order tuple with ID (LG-10).

### `GrantLot.ExpiresAtUnix`

ExpiresAtUnix of 0 means "never expires" and sorts last (NULLS LAST).

### `GrantLot.RefundableUntilUnix`

RefundableUntilUnix of 0 means the lot is not refundable at all — which is the case for restoration and correction grants (LG-13, LG-14).

### `GrantLot.ProvenanceKind`

ProvenanceKind and ProvenanceRef record why a derived lot exists (LG-13a): which dispute, deposit or correction produced it. Empty on an ordinary purchased lot.

### `GrantLot.allocationColumns`

AllocationColumns lists the additive columns for the non-negativity check.

### `GrantLot.Remaining`

Remaining implements LG-2 with checked arithmetic. A wrapped lot total would let the invariant checker report "balanced" on a corrupt wallet, which is the one arithmetic failure this package exists to catch.

### `GrantLot.RemainingOrZero`

RemainingOrZero is the ergonomic accessor for call sites that have already validated the lot. It returns 0 on overflow; use Remaining where the error matters.

### `AllocationOrder`

AllocationOrder sorts lots by the LG-10 tuple:

```text
(spend_priority ASC, expires_at ASC NULLS LAST, created_at ASC, grant_id ASC)
```

The tuple is total, so two concurrent allocations under the wallet lock produce identical plans (LG-I13). expires_at ASC spends soonest-expiring money first, which is the customer-favourable choice.

### `lessInAllocationOrder`

- `aNull, bNull := a.ExpiresAtUnix == 0, b.ExpiresAtUnix == 0`: NULLS LAST: 0 means "never expires" and sorts after every date.

### `WalletSnapshot`

WalletSnapshot is a wallet's money state at one instant. It is the unit the ledger identity is asserted over.

### `WalletSnapshot.OutstandingDebt`

OutstandingDebt is an EXPLICIT account, never derived from a negative ledger balance (LG-5). Deriving it loses the provenance a won dispute needs (LG-6, LG-13).

### `WalletSnapshot.DebtBySource`

DebtBySource is the per-obligation breakdown of OutstandingDebt. LG-I7 is checked PER SOURCE against it, not only in aggregate: two obligations whose errors cancel out would satisfy an aggregate check while making LG-13 compute the wrong compensation for each of them.

### `WalletSnapshot.DebtHistory`

DebtHistory is the append-only record LG-I7 is checked against. Without it, "outstanding_debt is 30" is an assertion nobody can audit.

### `WalletSnapshot.Effects`

Effects is the append-only ledger.

### `WalletSnapshot.ReservedAuthorizations`

ReservedAuthorizations is the sum of ACTIVE + STRANDED holds (LG-3).

### `WalletSnapshot.ReservedRefunds`

ReservedRefunds is the sum of active refund reservations (LG-3).

### `WalletSnapshot.LapsedCredit`

LapsedCredit is the un-held value in lots whose term has elapsed and whose expiry_debit is not written yet (LG-4). It is still part of the balance and admission does not spend it.

### `WalletSnapshot.FrozenAtUnix`

FrozenAtUnix of 0 means not frozen.

### `WalletSnapshot.FreezeEpoch`

FreezeEpoch is bumped by every freeze, unfreeze and debt-crossing transition (AZ-34).

### `DebtMovementKind`

DebtMovementKind classifies one entry in the debt history.

### `DebtIncrease`

DebtIncrease is the residue of a reversal that exceeded the reversed deposit's unspent lots (LG-5).

### `DebtRepayment`

DebtRepayment is a deposit discharging debt (LG-11).

### `DebtCompensation`

DebtCompensation is a won dispute reversing the still-outstanding portion of the debt it created (LG-13 step 2).

### `DebtMergeOut`

DebtMergeOut and DebtMergeIn move debt between subjects (LG-28).

### `DebtMovement`

DebtMovement is one append-only debt-history row. Amount is always positive; the kind carries the direction.

### `DebtMovement.SourceID`

SourceID is the dispute, deposit or merge that caused the movement.

### `DebtMovement.DebtSourceID`

DebtSourceID names WHICH debt this movement applies to, so a repayment can be attributed to the dispute that created the obligation (LG-6).

### `AllDebtMovementKinds`

AllDebtMovementKinds enumerates the closed set.

### `DebtMovement.increasesDebt`

increasesDebt reports whether the movement adds to outstanding_debt.

### `DebtMovement.Validate`

Validate enforces LG-6a. A malformed movement is not a cosmetic problem: the per-source reconciliation of LG-I7 is keyed on DebtSourceID, so a row missing it cannot be attributed to any obligation and silently disappears from the only check that would have caught it.

- `return "debt movement " + string(m.Kind) + " must have a positive amount, got " + m.Amount.String(), false`: Zero is rejected as well as negative: the kind carries the direction, so a zero-amount movement asserts nothing and can only be a placeholder or a bug.

### `WalletSnapshot.LedgerBalance`

LedgerBalance is Σ signed ledger_effects, overflow-checked.

### `WalletSnapshot.GrantRemainingTotal`

GrantRemainingTotal is Σ grant_remaining, overflow-checked.

### `WalletSnapshot.Reserved`

Reserved implements LG-3, overflow-checked.

### `WalletSnapshot.Available`

Available implements LG-4. It is computed on read and MUST NOT exist as a stored, independently-mutated column. A cached copy may serve display with an as_of and a version, and is never what admission decides on.

### `InvariantViolation`

InvariantViolation names a broken rule and shows the arithmetic.

### `WalletSnapshot.CheckInvariants`

CheckInvariants asserts LG-I1 through LG-I7 over a snapshot. B2 calls the equivalent assertion INSIDE every transaction, before commit (LG-21): the identity is a runtime precondition, not a nightly report.

Structural corruption is checked BEFORE the identity, because an identity that "holds" over duplicate lots, unknown effect types or wrapped totals is not evidence of anything.

- `seenEffect := map[Effect]bool{}`: LG-I5 (structure): known effect types, valid signs, no duplicate (effect_type, source_id).
- `seenLot := map[string]bool{}`: LG-I2 (structure): unique lot ids, no negative allocation column.
- `lhs, errL := w.LedgerBalance()`: LG-I1: the ledger identity.
- `if reserved, err := w.Reserved(); err != nil {`: LG-I3: reserved may not exceed the grant value backing it.
- `if len(w.DebtHistory) > 0 || w.OutstandingDebt != 0 || len(w.DebtBySource) > 0 {`: LG-I7: the debt account agrees with its own history, PER SOURCE.

  ```text
  outstanding_debt = Σ increases − Σ repayments − Σ compensations
  ```

  equivalently  P + C = I − D, which is the form the ADR states. The earlier P − C = I − D was sign-wrong: a compensation REDUCES debt, so it belongs on the same side as a repayment.
- `default:`: Already reported; a per-source comparison against a history with unattributable rows would produce misleading follow-on errors.
- `for src, got := range w.DebtBySource {`: Anything declared but absent from the history is equally wrong.

### `DebtSource`

DebtSource is one outstanding obligation a deposit may repay. A wallet can carry debt from several disputes at once, so "repay debt first" is not a single subtraction — it needs a total order (LG-11a).

### `DebtSource.SourceID`

SourceID is the dispute or reversal that created the obligation.

### `DebtSource.Outstanding`

Outstanding is the amount still owed against this source.

### `DebtSource.IncurredAtUnix`

IncurredAtUnix orders repayment: oldest obligation first.

### `DebtRepaymentOrder`

DebtRepaymentOrder is the total order in which a deposit discharges multiple obligations (LG-11a):

```text
(incurred_at ASC, source_id ASC)
```

Oldest first, because the oldest obligation is the one closest to a write-off deadline and the one a dispute timeline is measured from. The source_id tiebreak makes the order total, so two concurrent deposits under the wallet lock produce identical repayment plans.

### `RepaymentAllocation`

RepaymentAllocation is one obligation's share of a deposit.

### `DepositSplit`

DepositSplit is the result of applying LG-11: debt is always repaid before credit is created.

### `DepositSplit.DebtRepaid`

DebtRepaid is the total applied to debt. It is snapshotted on the deposit as debt_repaid_amount and is the trigger for the refund-after-debt rule (LG-22 R8, LG-23).

### `DepositSplit.Repayments`

Repayments attributes DebtRepaid across obligations in DebtRepaymentOrder. Provenance per obligation is what makes LG-13 computable when only some obligations are later disputed successfully.

### `DepositSplit.Spendable`

Spendable is the remainder, which becomes a new grant lot.

### `ErrNegativeInput`

ErrNegativeInput rejects a negative principal or obligation. Clamping such a value to zero would turn a caller's sign error into a silently smaller deposit.

### `SplitDeposit`

SplitDeposit implements LG-11 against a single aggregate debt total. It is the two-argument convenience form; SplitDepositAcrossSources is the general one.

### `SplitDepositAcrossSources`

SplitDepositAcrossSources implements LG-11 plus LG-11a: it discharges obligations in DebtRepaymentOrder and records which obligation each portion paid.

### `DepositSplit.Effects`

Effects renders the split as the one or two ledger effects LG-9 requires, so that provenance survives in the ledger itself and not only in a side table. A zero-amount half is omitted.

### `DebtRepaymentRecord`

DebtRepaymentRecord is one deposit's contribution toward one debt. LG-13 needs these individually, not as a sum: each repaying deposit carries its own expiry terms, so restituting an aggregate would have to invent terms for money that came from several purchases with different lifetimes.

### `DebtRepaymentRecord.DepositID`

DepositID is the repaying deposit.

### `DebtRepaymentRecord.ExpiresAtUnix`

ExpiresAtUnix and RefundableUntilUnix are the IMMUTABLE terms snapshotted from the repaying deposit at repayment time. They are read from the deposit, not from a grant lot: by the time a dispute is won, the lot that deposit created may have been spent, refunded or expired away, and a restitution grant must not depend on a row that no longer exists.

### `ReversalProvenance`

ReversalProvenance is the record a won dispute needs. Without it LG-13 is uncomputable — which is precisely why LG-6 makes it MUST-level rather than an optimisation.

### `ReversalProvenance.Amount`

Amount is the full reversed amount A.

### `ReversalProvenance.Revoked`

Revoked is R: the per-lot revocation allocations, keyed by grant id. Scoped to the reversed deposit's own lots only (LG-12).

### `ReversalProvenance.Repayments`

Repayments are the individual repayments made against DebtCreated.

### `ReversalProvenance.ObligationID`

ObligationID names the debt this reversal created. It is the dispute id: one reversal creates at most one obligation, and keying the obligation on the dispute is what lets a repayment be attributed back to it (LG-11b).

### `ErrProvenanceInconsistent`

ErrProvenanceInconsistent marks a corrupt provenance record. It is an error rather than a clamp: a provenance that does not add up means the compensation cannot be computed correctly, and guessing produces a wrong customer balance that balances.

### `ReversalProvenance.TotalRepaid`

TotalRepaid sums the individual repayment records.

### `ReversalProvenance.TotalRevoked`

TotalRevoked sums the per-lot revocations.

### `ReversalProvenance.Validate`

Validate enforces the provenance identity A = Σrevoked + debt_created and repaid ≤ debt_created (LG-13a).

### `ReversalProvenance.StillOutstanding`

StillOutstanding is Δ − ρ, the portion of the created debt a compensation may reverse on the debt account (LG-13 step 2).

It ERRORS rather than clamping when repaid exceeds the debt created. A clamp would hide the corruption and then hand the customer a restitution grant larger than the debt that ever existed — a wrong balance that balances.

### `RestitutionGrant`

RestitutionGrant is one restoration lot created for one repayment record (LG-13 step 3).

### `RestitutionGrant.Kind`

Kind is the grant kind written on the lot.

### `RestitutionGrant.DisputeID`

DisputeID, ObligationID and SourceDepositID are the full provenance triple (LG-13c). All three are required: the dispute says why the restitution exists, the obligation says which debt was wrongly repaid, and the deposit says whose money is being handed back. A grant carrying only the deposit cannot be reconciled against either the dispute or the obligation, which is exactly what a finance query needs to do.

### `RestitutionGrant.ExpiresAtUnix`

ExpiresAtUnix carries the repaying deposit's own terms forward. A future or absent (0 = never) expiry is preserved exactly; an already-elapsed one is replaced by an explicit restitution lifetime, because handing back money that is already expired is not restitution.

### `RestitutionGrant.RefundableUntilUnix`

RefundableUntilUnix is always 0: a restitution is not an unused purchase, so the 24h unused-refund window does not apply (LG-13).

### `RestitutionGrant.ExpiryExtended`

ExpiryExtended records that the original terms had already elapsed and the restitution lifetime was applied instead.

### `RestitutionGrant.Validate`

Validate enforces LG-13c: a restitution grant with incomplete provenance is not reconcilable and MUST NOT be created.

### `ReplacementGrant`

ReplacementGrant is a restoration that could not be applied to its original lot (LG-14). It is a full grant specification rather than a bare amount: a map of amounts cannot say what kind the lot is, when it expires, whether it is refundable, or which lot it stands in for — and a replacement lot missing any of those is a lot no reconciliation can trace.

### `ReplacementGrant.OriginalLotID`

OriginalLotID is the lot this replaces, so LG-I9's per-lot exactness stays checkable across the redirect.

### `ReplacementGrant.ProvenanceKind`

ProvenanceKind and ProvenanceRef say why the replacement exists (a won dispute, or a downward charge correction).

### `ReplacementGrant.ExpiresAtUnix`

ExpiresAtUnix is now + lifetime; the original lot's own expiry is by definition unusable, since unavailability is why we are here.

### `CompensationPlan`

CompensationPlan is what CompensateReversal must do (LG-13).

### `CompensationPlan.Restorations`

Restorations are the exact per-lot revocation amounts, restored in place.

### `CompensationPlan.ReplacementGrants`

ReplacementGrants hold restorations whose original lot is no longer available (LG-14). Each carries its own kind, lifetime, non-refundable status and original-lot link, so LG-I9's per-lot exactness stays checkable: restored-in-place plus redirected equals the revocation, per lot.

### `CompensationPlan.DebtReduction`

DebtReduction is bounded by the still-outstanding portion, so the debt account is never driven negative.

### `CompensationPlan.RestitutionGrants`

RestitutionGrants is one grant per repayment record, not one aggregate.

### `CompensationPlan.Effect`

Effect is the single +A reversal_compensation.

### `CompensationPlan.TotalRestored`

TotalRestored sums restored-in-place and redirected amounts for a lot, which LG-I9 requires to equal that lot's revocation exactly.

### `CompensationPlan.Validate`

Validate checks every derived grant in the plan.

- `lots := make([]string, 0, len(p.Restorations))`: The in-place restorations are validated too, and on the same terms as ReplacementGrant.Validate applies to the redirected ones. LG-I9 asserts per-LOT exactness — restored-in-place plus redirected equals that lot's revocation — and an entry keyed on "" names no lot, so it can be reconciled against nothing: `ReversalProvenance{Revoked: {"": amount}}` produced an untraceable `Restorations[""]` that satisfied every total while belonging to no lot. Refusing an unkeyed restoration here is the same rule ReplacementGrant already enforces via its OriginalLotID check; leaving one half unguarded made the pair inconsistent.

  Iterated over SORTED keys so a plan with several bad lots always names the same one: a message that varies run to run is a message nobody can write a test against.

### `CompensationInput`

CompensationInput carries the availability facts PlanCompensation needs. LG-13 says "restore the exact revocation" and LG-14 says "never restore to an unavailable lot"; reconciling them requires knowing which lots are available, which is why this is an explicit input rather than an assumption.

### `CompensationInput.UnavailableLots`

UnavailableLots marks lots that can no longer hold value (expired, fully refunded, or themselves revoked by a different reversal).

### `CompensationInput.RestitutionLifetimeSeconds`

RestitutionLifetimeSeconds is the lifetime given to a LG-13 restitution grant whose original term has ALREADY ELAPSED. It MUST be positive whenever such a term exists (LG-13d).

### `CompensationInput.StandardCreditLifetimeSeconds`

StandardCreditLifetimeSeconds is the lifetime given to a LG-14 REPLACEMENT grant, whose original lot is unavailable and therefore has no usable term to inherit. It is a separately named knob because the two answer different questions — "how long should money we are handing back live?" versus "how long should a substitute lot live?" — and collapsing them means one policy change silently moves both.

### `CompensationInput.requireLifetimes`

requireLifetimes enforces LG-13d: a grant that needs a lifetime must be given a POSITIVE one.

The defect this replaces was a no-op guard that read `if lifetime <= 0 { lifetime = 0 }` — it looked like a default and set nothing, so an omitted or zero lifetime produced grants expiring at `now + 0`: immediately-expired restitution and replacement lots. The customer would be handed money that was already worthless, and the ledger identity would hold throughout, so nothing downstream would notice.

### `expiryAt`

expiryAt adds a lifetime to now with an overflow check. An unchecked addition on int64 seconds wraps to a NEGATIVE timestamp, which reads as "expired in 1969" — the same immediately-worthless grant by a different route.

### `GrantKindDebtRepaymentRestoration`

Grant kinds for the derived lots.

### `PlanCompensation`

PlanCompensation implements LG-13 and LG-14 together.

The naive alternative — reversing the debt increase unconditionally — would drive outstanding_debt negative and silently keep money the customer paid. The second-order trap is restituting an aggregate: a wallet can have had its debt repaid by several deposits with different expiry terms, and one aggregate grant would have to invent a single lifetime for all of them.

- `needsReplacement := false`: Work out up front which lifetimes this plan actually needs, then demand them. Validating only when a value happens to be used would let an omission pass on the inputs that do not exercise it.
- `if r.ExpiresAtUnix != 0 && r.ExpiresAtUnix <= in.NowUnix {`: A future or never-expiring term is preserved exactly. An already elapsed one is replaced: restituting expired money is not restitution.

### `ManualAdjustmentPlan`

ManualAdjustmentPlan is the balancing mutation a manual adjustment MUST carry (LG-27). A signed effect with no stated lot/debt movement cannot satisfy LG-1, so the amount alone is not a complete operation.

### `ManualAdjustmentPlan.SignedAmount`

SignedAmount is the ledger effect's amount: positive credits, negative debits.

### `ManualAdjustmentPlan.GrantCreated`

GrantCreated is the lot a positive adjustment creates.

### `ManualAdjustmentPlan.LotAllocations`

LotAllocations are the per-lot debits a negative adjustment makes, in LG-10 order.

### `ManualAdjustmentPlan.DebtIncrease`

DebtIncrease is the residue of a negative adjustment that exceeded the available lots — the same shape as a reversal (LG-12).

### `ManualAdjustmentPlan.Reason`

Reason, Actor and Approver are preconditions, not metadata: a manual movement of customer money with no named approver is not auditable.

### `ManualAdjustmentPlan.Validate`

Validate enforces LG-27's preconditions AND its arithmetic (LG-27a).

Checking only "credit xor debit" was insufficient: it let the signed effect and the balancing mutation disagree on the AMOUNT, so an adjustment could write a +100 effect while creating a 10 lot and still pass. That breaks LG-1 directly, and a manual adjustment is the one operation with no upstream provider event to reconcile against, so nothing downstream would catch it.

- `if !debit {`: Negative: |effect| must equal Σ lot allocations + debt increase.

### `MergePlan`

MergePlan decomposes a merge into its two independent quantities (LG-28).

Grant value and debt travel in OPPOSITE ledger directions. On the losing subject, value leaving is a debit while debt leaving is a credit; on the gaining subject the signs invert. A merge modelled as one debit/credit pair therefore mis-signs every merge of a subject that owes money — which is exactly the merge most likely to happen, since consolidating a delinquent org into a healthy one is a common reason to merge at all.

### `MergePlan.ValueTransfers`

ValueTransfers are the per-lot debits that empty the losing subject's lots, in LG-10 order, each carrying the SOURCE LOT'S OWN TERMS forward. The total is derived, not declared, so the two can never disagree.

### `MergePlan.DebtShares`

DebtShares are the obligations carried across, PER SOURCE.

### `MergeValueTransfer`

MergeValueTransfer is one source lot's value crossing to the gaining subject, with the terms that must survive the crossing (LG-28c).

Terms are per-lot because they DIFFER per lot. Collapsing several source lots into one destination lot has to pick a single expiry and a single spend priority, and any choice is wrong for the others: taking the latest expiry silently extends money that was about to lapse, taking the earliest destroys value the customer still had, and taking "never" — the shape a naive aggregate produces — converts expiring promotional credit into permanent credit. So each source lot produces its own destination lot.

### `MergeValueTransfer.ExpiresAtUnix`

ExpiresAtUnix and SpendPriority are copied from the source lot, unchanged. 0 expiry means never-expiring and is preserved as such.

### `MergeValueTransfer.SourceProvenanceKind`

RefundableUntilUnix is deliberately NOT carried: a transferred lot is not an unused purchase on the receiving subject, and its deposit's refund window belongs to the subject that bought it (LG-28d).

### `MergeValueTransfer.DestinationLot`

DestinationLot renders the lot the gaining subject receives, preserving the source terms and recording where the value came from.

- `RefundableUntilUnix: 0,`: Never refundable on the receiving subject (LG-28d).
- `ProvenanceRef: mergeID + ":" + t.SourceLotID,`: The provenance names the merge AND the source lot, so a transferred balance can be traced back across the subject boundary.

### `MergePlan.DestinationLots`

DestinationLots renders every lot the gaining subject receives.

### `MergePlan.SourceLotDebits`

SourceLotDebits renders the MergeTransfersOut amount each losing lot takes. It is a transfer column, never Expiries (LG-28c).

### `MergeDebtShare`

MergeDebtShare is one obligation carried across a merge. Debt transfers per source (LG-28a), never as an aggregate: LG-11b requires every obligation to keep its own identity so a later won dispute can compute its compensation, and collapsing several obligations into one number at the subject boundary destroys exactly that. An aggregate would also break the per-source LG-I7 reconciliation on the receiving wallet.

### `MergeDebtShare.DebtSourceID`

DebtSourceID is the obligation, preserved unchanged across the merge.

### `MergePlan.Value`

Value is the total grant value transferred, overflow-checked.

### `MergePlan.Debt`

Debt is the total obligation transferred, overflow-checked.

### `MergePlan.Validate`

Validate enforces LG-28's preconditions.

Note what is NOT here any more: an earlier draft REFUSED a merge carrying both value and debt, on the theory that the debt should have been repaid from the value first. That forbade a REACHABLE state. Revocation is scoped to the reversed deposit's own lots (LG-12), so a chargeback on one deposit creates debt while an entirely unrelated healthy deposit still holds spendable value — precisely the situation in worked example 4. Refusing it would leave those subjects unmergeable, and the four-effect decomposition exists exactly so both quantities can travel at once.

### `MergePlan.EffectsForFrom`

EffectsForFrom renders the losing subject's effects.

It RETURNS the arithmetic error rather than swallowing it. The earlier shape gated each effect on `err == nil && amount > 0`, which meant an overflowed or malformed share silently produced a SHORTER effect list instead of a failure: a merge that overflowed its value total would emit only the debt pair, LG-1 would be asserted against a wallet whose value never moved, and the identity would hold on both sides of a transfer that lost the customer's money. Every other aggregation in this file fails loudly; these two were the exception.

- `out = append(out, Effect{EffectMergeDebtOut, p.MergeID, d})`: Debt leaving the losing subject RAISES its balance: it owed money and no longer does.

### `MergePlan.EffectsForInto`

EffectsForInto renders the gaining subject's effects, on the same terms.

- `out = append(out, Effect{EffectMergeDebtIn, p.MergeID, -d})`: Debt arriving LOWERS the gaining subject's balance.

### `MergePlan.totals`

totals evaluates both transferred quantities, failing on the first that does not reduce. One helper so the two sides of a merge can never disagree about whether the plan was computable.

### `MergePlan.DebtMovementsForFrom`

DebtMovementsForFrom renders the per-source debt history rows the merge writes on the losing wallet, preserving every obligation's identity (LG-28a).

### `MergePlan.DebtMovementsForInto`

DebtMovementsForInto is the receiving wallet's counterpart.

### `LedgerOp`

LedgerOp is one of the closed set of typed operations over the single wallet-lock + idempotency primitive. There is no ad-hoc SQL path into a financial table.

### `LedgerOp.BalancingMutation`

BalancingMutation names the lot/debt movement that keeps LG-1 true. An operation that writes a signed effect and states no balancing mutation cannot satisfy the identity, so this field is mandatory for every effect-writing verb.

### `LedgerOps`

LedgerOps is the ADR-0003 §6 table as data.

TODO(B2): each entry gains an implementation plus a property test that runs it under concurrency and asserts CheckInvariants after every commit.

### `RefundRequest`

RefundRequest is everything the eligibility check reads.

### `RefundRequest.Lot`

Lot is the grant being refunded. Its own SpendAllocations column is authoritative for R2 — the check reads the lot, never a caller-supplied figure, because a caller that could pass its own "settled spend" could pass zero.

### `RefundRequest.ActiveAuthorizationHolds`

ActiveAuthorizationHolds and ActiveRefundReservations are genuinely external to the lot (they live on credit_authorizations and refund_orders), so they remain inputs.

### `RefundRequest.RequestedAmount`

RequestedAmount must equal the lot's entire remaining principal: the launch scope is full-only, partial refunds are phase 2 (LG-22 R5).

### `RefundRequest.DepositDebtRepaidAmount`

DepositDebtRepaidAmount is the LG-11 snapshot. Non-zero makes the deposit PERMANENTLY refund-ineligible (LG-23) — it is not recomputed if a later won dispute reverses the debt.

### `RefundR1WithinWindow`

RefundCondition ids from the LG-22 table.

### `RefundArithmetic`

RefundArithmetic is reported when the lot's own totals do not compute, which must refuse the refund rather than fall through to "eligible".

### `CheckRefundEligibility`

CheckRefundEligibility returns the ids of every failed condition. An empty result means admissible. All eight conditions are evaluated so a support answer can name every reason at once rather than the first one.

- `return []string{RefundArithmetic}`: Fail closed: an un-computable lot is not a refundable one.
- `failed = append(failed, RefundR8NoDebtRepayment)`: LG-23: part of that money was consumed the instant it landed — it discharged an obligation, it was never parked as unused credit.

### `ChargeAllocation`

ChargeAllocation is one lot's share of an original charge, in the order the charge actually consumed the lots. The order is STORED with the charge rather than recomputed from the current lots (LG-18a): expiry, refunds and later deposits all change what AllocationOrder would return today, so recomputing it would refill lots the charge never touched.

### `ChargeAllocation.AlreadyCorrected`

AlreadyCorrected is the amount previously restored to this lot for this charge. Cumulative caps are per lot as well as per charge (LG-19).

### `CorrectionAllocation`

CorrectionAllocation is one lot's share of a downward correction.

### `CorrectionAllocation.ToReplacementGrant`

ToReplacementGrant is true when the original lot is unavailable (expired, refunded, or revoked) and LG-14 routes the restoration to a correction_credit grant instead. The customer must not lose money because our correction was late.

### `ErrCorrectionExceedsCharge`

ErrCorrectionExceedsCharge marks a correction larger than what remains correctable on the charge (LG-19).

### `PlanDownwardCorrection`

PlanDownwardCorrection allocates correctionAmount back across the lots the original charge consumed, in REVERSE of the stored original allocation order, capped per lot at that lot's uncorrected allocation for this charge (LG-18, LG-19).

The cap is cumulative: prior corrections against the same charge are subtracted before this one allocates. Without that, two successive downward corrections of a single charge could together restore more than was ever charged — evidence genuinely does arrive twice, so this is a reachable bug, not a theoretical one.

- `for i := len(originalOrder) - 1; i >= 0 && remaining > 0; i-- {`: Reverse of the stored original order: the last lot consumed is the first refilled, mirroring the spend exactly.

## provisioning.go

This file is the machine-checkable projection of ee/docs/billing-subject-contract.md §2 (personal-org provisioning, PP-\*) and §3 (principal → org binding, PB-\*).

It is data, not behaviour: the states, the legal transitions, the refusal shapes and the derived binding classification. Auth (which owns the api_keys row and the intent row) and, later, core (which owns the org creation) both import it, so a divergence between the document and either implementation is a test failure rather than a review miss.

### `ProvisioningState`

ProvisioningState is the state of one personal-org provisioning intent (contract §2.2). The zero value is deliberately invalid: an unset state must never be mistaken for a usable one.

### `ProvisioningUnset`

ProvisioningUnset is the zero value. Not a state — a missing one.

### `ProvisioningRequested`

ProvisioningRequested — the key row exists marked pending_org and an intent row exists. NEITHER org row is confirmed. Key unusable.

### `ProvisioningCore`

ProvisioningCore — core's organizations row exists with its minted public_id. The auth mirror/membership/RBAC are NOT confirmed.

PP-1a: the plan's "PROVISIONED_AUTH" name is deliberately NOT used. A state meaning "auth has the row but core does not" is unreachable by construction (core mints the public_id, the outbox runs core → auth), and naming the reachable state after the store that is not yet confirmed is what produced the PP-5 mislabelling defect.

### `ProvisioningBoth`

ProvisioningBoth — core row AND auth mirror + membership + RBAC owner assignment all confirmed, and the two rows AGREE on public_id.

### `ProvisioningActive`

ProvisioningActive — PROVISIONED_BOTH plus the billing subject exists with state ACTIVE and a wallet row. The key's billing_subject_id is written and immutable. The ONLY state in which the key may serve inference (PP-2).

### `ProvisioningBlocked`

ProvisioningBlocked — provisioning completed but the subject is not admissible (archived / pending-delete / deleted before activation). PP-7a: the key MUST be revoked.

### `ProvisioningFailed`

ProvisioningFailed — a step exhausted its retry budget, or the deadline passed. Operator-retryable back to REQUESTED (PP-6), reusing the SAME org row if one was created.

### `ProvisioningAbandoned`

ProvisioningAbandoned — FAILED past the retention window. The intent is closed and the key is revoked (PP-7a).

### `AllProvisioningStates`

AllProvisioningStates lists every state, in state-machine order. Used by tests to prove the transition table is total.

### `ProvisioningFailureReason`

ProvisioningFailureReason is the closed set of reasons PP-5 enumerates. A FAILED/BLOCKED intent MUST carry one: "failed" without a reason is indistinguishable from a bug, and the reasons have different operator responses (retry vs page vs P1).

### `ReasonCoreInsert`

ReasonCoreInsert — core's org insert failed synchronously. No auth row was written (core is first), so no wallet exists either (PP-7).

### `ReasonAuthPermanent`

ReasonAuthPermanent — auth rejected the org permanently (e.g. an owner_floor 409). PAGE: a fresh personal org cannot legitimately violate the owner floor, so this is a bug.

### `ReasonPublicIDDivergence`

ReasonPublicIDDivergence — the auth mirror's public_id disagrees with core's. P1: this is the exact corruption BS-3 exists to prevent.

### `ReasonTimeout`

ReasonTimeout — the overall provisioning deadline elapsed. The key MUST be revoked, not silently left pending (PP-5).

### `ReasonSubjectNotAdmissible`

ReasonSubjectNotAdmissible — the subject reached a non-ACTIVE state before activation. Terminal for this intent; the key MUST be revoked.

### `AllProvisioningFailureReasons`

AllProvisioningFailureReasons lists the closed reason set.

### `ValidProvisioningFailureReason`

ValidProvisioningFailureReason reports whether reason is in the closed set.

### `provisioningTransitions`

provisioningTransitions is the complete legal-transition table of §2.2. Anything absent MUST be refused — a silently-dropped transition is indistinguishable from one that never happened.

```text
REQUESTED        → PROVISIONED_CORE | FAILED
PROVISIONED_CORE → PROVISIONED_BOTH | FAILED
PROVISIONED_BOTH → ACTIVE | BLOCKED | FAILED
ACTIVE           → BLOCKED            (subject stopped being admissible)
BLOCKED          → (terminal)
FAILED           → REQUESTED (operator retry, PP-6) | ABANDONED
ABANDONED        → (terminal)
```

Two entries need justification because an earlier reading omitted them:

- PROVISIONED_BOTH → FAILED exists because the deadline reaper must be able to fail an intent from ANY non-terminal state. §2.2's failure table lists "billing unreachable ⇒ stays PROVISIONED_BOTH, alert on age" for the transient case and, separately, "deadline exceeded ⇒ FAILED(timeout)" with no state qualifier. Without this edge a permanently-stuck PROVISIONED_BOTH intent could never reach a terminal state and its key would answer 503 forever — exactly what PP-5's "revoke, not silently left pending" forbids.
- ACTIVE → BLOCKED exists because §2.2 defines BLOCKED as "provisioning completed but the subject is not admissible", and a subject can be archived or deleted after activation. It is the only transition out of ACTIVE: an active intent never fails or is abandoned, because its key is already bound and PB-2 makes that binding immutable.

### `ErrProvisioningUnknownState`

Sentinel errors for the transition checker.

### `ValidProvisioningState`

ValidProvisioningState reports whether state is one of the seven.

### `ProvisioningTransitionsFrom`

ProvisioningTransitionsFrom returns the states reachable from state, sorted for deterministic test output. An unknown state yields nil.

### `ProvisioningTerminal`

ProvisioningTerminal reports whether state admits no further transition. BLOCKED and ABANDONED are terminal. FAILED is NOT: PP-6 allows an operator retry back to REQUESTED, and that difference is the whole point of keeping ABANDONED as a separate state.

### `CheckProvisioningTransition`

CheckProvisioningTransition validates one transition. It is the single predicate every implementation must consult, so no code path can invent an edge the document does not have.

A transition INTO FAILED or BLOCKED must name a reason from the closed set (PP-5). A transition into any other state must not: a reason attached to a forward step would be recorded as if something had gone wrong.

### `ProvisioningUsableForInference`

ProvisioningUsableForInference reports whether a principal whose intent is in this state may invoke an inference route. PP-2: ONLY ACTIVE — including free models, including passthrough, including image generation, including OTLP ingest.

### `ProvisioningRevokesKey`

ProvisioningRevokesKey reports whether reaching this state MUST revoke the key (PP-5, PP-7a). Leaving a permanently-unusable key in a user's list, answering 403 forever, is worse than removing it: the user cannot tell it from a working key.

The REASON is part of the rule, not decoration, and this is the only place that should encode it. §2.2's failure table names key revocation for three closings:

- BLOCKED (subject not admissible) — the org it would have billed will never be admissible, so the key can never work;
- ABANDONED — the intent is closed past its retention window;
- FAILED \*\*with reason `timeout`\*\* — PP-5's deadline row says the key "MUST be revoked, not silently left pending".

FAILED for any OTHER reason does not revoke, because PP-6 lets an operator retry such an intent back to REQUESTED and the key must survive that. That asymmetry is why this takes the reason: a caller that only looked at the state would either strand timed-out keys (answering 403 forever, the exact thing PP-7a forbids) or destroy keys that a retry was about to revive.

### `ProvisioningRefusal`

ProvisioningRefusal is the HTTP shape PP-2 mandates for a key whose intent has not reached ACTIVE. The distinction is load-bearing: 503 says "this will probably work shortly", 403 says "it never will".

### `ProvisioningRefusal.Status`

Status is 503 while provisioning is in progress, 403 once it cannot succeed, and 0 for ACTIVE (no refusal).

### `ProvisioningRefusal.Code`

Code is the stable machine-readable code clients match on.

### `ProvisioningRefusal.Retryable`

Retryable mirrors Status == 503 and is what drives Retry-After.

### `CodeOrgProvisioningPending`

Stable refusal codes. They are part of the response contract for every inference route — do not reword them.

CodeOrgProvisioningPending — the credential's personal org is still being provisioned. 503 + Retry-After (PP-2). Deliberately NOT 402: the "buy more credits" answer is reserved for confirmed insufficiency, and this is a platform-side provisioning delay.

### `CodeOrgProvisioningFailed`

CodeOrgProvisioningFailed — provisioning cannot succeed (BLOCKED / FAILED / ABANDONED). 403.

### `ProvisioningRefusalFor`

ProvisioningRefusalFor maps a state onto its refusal. ACTIVE returns the zero value, whose Status of 0 means "admit".

An unknown/unset state is refused as PENDING rather than admitted: fail closed, and treat "we do not know" as "not yet" so a rolling deploy or a half-written row can never produce an admitted-but-unbound principal.

### `DefaultProvisioningDeadlineSeconds`

DefaultProvisioningDeadlineSeconds is PP-5's `provisioning_deadline` default of 15 minutes, expressed in seconds so this package keeps its stdlib-only import set meaningful to non-Go consumers of the contract. Q10 of the contract's open questions may change the value; it may not change the state machine.

### `subjectShape`

subjectShape is BS-1's literal form: `org_` plus exactly 16 lowercase hex characters. Anchored at both ends so a longer string cannot pass on a prefix match.

### `ValidBillingSubjectID`

ValidBillingSubjectID reports whether s has the canonical billing-subject shape (BS-1/BS-2).

This is the only part of the subject's validity auth can check locally — core owns the value, so auth cannot confirm that a well-shaped id names a real organization. That makes it a weak check for a strong reason: without it, the internal transition endpoint accepts ANY non-empty string as the payer (whitespace, a numeric id, another tenant's identifier) and the activation path then writes it onto a key as an immutable binding.

Callers must trim before calling; a value with surrounding whitespace is rejected rather than silently accepted, so that Go and the database's CHECK constraint agree on exactly which strings are subjects.

### `BindingState`

BindingState classifies an inference-capable principal's relationship to a billing subject. PB-12: `pending_org` and `legacy_unbound` are DISTINCT and MUST NOT be conflated — one is "not yet", the other is "never, by grandfather" — and they have opposite handling: a new unbound principal is a bug to reject, an old one is a migration item to drain.

### `BindingBound`

BindingBound — the principal carries an immutable billing_subject_id. The only state in which a credit authorization may be requested.

### `BindingPendingOrg`

BindingPendingOrg — created by a zero-org user; a provisioning intent is in flight. UNUSABLE (PP-2), not free-only.

### `BindingLegacyUnbound`

BindingLegacyUnbound — a pre-A2b principal. Free-models-only and excluded from billing enrollment (PB-3). The population is closed and monotonically non-increasing (PB-1a, PB-4).

### `DeriveBindingState`

DeriveBindingState classifies a principal from the two facts a credential store actually holds. Deriving rather than storing a discriminator column is deliberate: a stored copy would need a full-table backfill to introduce (forbidden on the hot credential table) and could then disagree with the columns it summarises.

- hasSubject: the principal carries a non-empty billing_subject_id.
- hasPendingIntent: the principal references a provisioning intent that has not yet reached ACTIVE.

A PENDING INTENT WINS over a present subject. That ordering is the whole safety property of this function, and the reverse — which an earlier version had, on the reasoning that "the binding is the stronger fact" — is a PP-2 bypass:

a key carrying a subject while its intent is still REQUESTED or PROVISIONED_CORE would classify as `bound` and be admitted for PAID inference against an organization whose existence has not been confirmed in both views (PP-3). Any path that populated the subject early — a repair script, a half-applied activation, a future optimisation that "already knows the org" — silently becomes a billing hole.

Nothing legitimate needs the other order: activation advances the intent and writes the key's binding in ONE transaction, so a live intent and a usable binding never coexist in committed state.

### `BindingAdmitsPaidInference`

BindingAdmitsPaidInference reports whether a principal in this state may produce a CREDIT_AUTHORIZED attempt (PB-3). Only a bound principal may.

### `BindingAdmitsFreeInference`

BindingAdmitsFreeInference reports whether a principal in this state may reach an inference route at all, on free models.

legacy_unbound: yes — free-models-only (PB-3, "Legacy unbound key"). pending_org: NO — PP-2 makes it unusable on every route including free models, which is precisely why the two states cannot be merged.

### `BindingEnrollable`

BindingEnrollable reports whether a principal in this state may be counted in a billing enrollment or activation cohort (PB-3).

### `ClaimBillingSubjectID`

Delegation-claim names PB-7 requires. They live here, next to the rules that give them meaning, and the delegation package's struct tags are pinned against them by test so a rename cannot land in one place only.

ClaimBillingSubjectID carries the canonical billing_subject_id (`org_…`). Empty/absent ⇒ unbound principal ⇒ free-models-only.

### `ClaimCredentialClass`

ClaimCredentialClass carries A2a's key class (`inference` | `management`). Only `inference` may reach an inference route.

### `ClaimCredentialID`

ClaimCredentialID carries the canonical id of the credential that authorized the call.

DEVIATION from PB-7's literal name, recorded here rather than argued in a review: A2a already shipped this claim as `tokevo.principal.api_key_id`, minted and verified end to end. PB-7 names it `tokevo.principal.credential_id` in anticipation of credential classes beyond api_keys. Renaming a live claim would require a dual-read window across gateway and core for no behavioural gain, so the wire name stays `api_key_id` and this constant records the mapping. When a second inference-capable credential class lands (PB-1), that PR renames the claim with a dual-read window and updates this constant.
