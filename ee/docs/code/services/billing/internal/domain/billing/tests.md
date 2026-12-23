# ee/services/billing/internal/domain/billing: tests

## allocation_test.go

### `TestAllocationOrderIsLG10`

TestAllocationOrderIsLG10 pins the tuple:

```text
(spend_priority ASC, expires_at ASC NULLS LAST, created_at ASC, grant_id ASC)
```

Every component is exercised, and NULLS LAST is exercised in BOTH directions, because the natural Go comparison of two \*time.Time puts nil FIRST and that is the opposite of what the rule (and the SQL index) says.

- `"g-promo-soon",`: priority 10, expires day 5, created day 3, id sorts before tie-b
- `"g-promo-tie-b",`: identical priority/expiry/created; grant_id breaks the tie
- `"g-promo-never",`: priority 10, NULL expiry sorts LAST within its priority
- `"g-purchased-old",`: priority 100 sorts after every priority-10 lot

### `TestAllocationOrderIsTotalAndInputIndependent`

TestAllocationOrderIsTotalAndInputIndependent is LG-I13: every allocation plan is a deterministic function of (wallet state, amount) and does NOT depend on the caller's iteration order. The lots are shuffled repeatedly; the plan must be byte-identical every time.

- `lot("b", 10, ptr(at(5)), at(1), "3"),`: total tie except grant_id

### `TestPlanAllocationRespectsHolds`

TestPlanAllocationRespectsHolds pins the reason holds are an INPUT: a hold is not a debit, so it does not reduce `remaining` (LG-3), but it must reduce what a new allocation may take — otherwise two concurrent authorizations are each issued against the same money and LG-I3 breaks.

### `TestPlanAllocationRefusesPartial`

TestPlanAllocationRefusesPartial pins that a short plan is never returned. A hold for less than the requested ceiling is not a smaller authorization, it is an authorization for an amount nobody asked for — and it would let admission proceed against a ceiling the provider can exceed.

### `TestPlanAllocationSpansLotsInOrder`

- `lots := []Grant{`: ADR-0003 example 5's T1: authorize 60 against a 40 lot (earlier expiry) and a 100 lot. The hold must be 40 from the first and 20 from the second.

### `TestComputeRemainingIsLG2`

TestComputeRemainingIsLG2 walks the equation, including the one additive term.

### `TestRemainingMayExceedOriginal`

TestRemainingMayExceedOriginal pins the consequence ADR-0003 warns every reader to expect: `restorations` is ADDITIVE rather than a decrement of `spend_allocations`, so a fully-corrected charge can leave remaining above original. Keeping every column additive is what makes `spend_allocations` stay the record of what was actually charged.

### `TestAvailabilityIsAFactAboutCurrentState`

TestAvailabilityIsAFactAboutCurrentState pins LG-14a's input: the planner cannot infer which lots are still available, so Grant.Available answers it and every unavailable shape is covered.

- `{"fully transferred away", Grant{Original: money.MustParse("10"), MergeTransfersOut: money.MustParse("10")}...`: LG-28c: value that left on a merge is debited through its OWN column, never `expiries`, because the money still exists on another subject. ComputeRemaining subtracts merge_transfers_out symmetrically with every other disposal column, and Available skipped it — so a lot whose value had wholly left read as a valid restoration target while a lot wholly refunded or wholly revoked did not. corrections.go and compensation.go use this as the SOLE oracle for restoring value in place.
- `{"partly transferred", Grant{Original: money.MustParse("10"), MergeTransfersOut: money.MustParse("4")}, true},`: Partly transferred stays available, on the same terms as partly revoked: the lot still holds value of its own to restore into.
- `{"revoked and transferred to exactly zero", Grant{`: The disposal columns are summed, not compared one at a time. A lot disposed of by TWO mechanisms has an LG-2 remaining of zero while no single column reaches `original` — so a per-column check called it available on the strength of a lot that holds nothing.
- `{"fully spent is still a restoration target", Grant{`: spend_allocations is NOT a disposal: LG-18 restores INTO a spent lot (ADR-0003 example 5 refills g5 after it was fully consumed). Counting spend here would break downward corrections outright.
- `{"overflowing disposal columns fail closed", Grant{`: LG-24b: a lot whose disposal total does not reduce fails CLOSED. The restoration is redirected to a replacement grant, so the customer keeps the money either way.

### `TestSpendPriorityOrdersPromoBeforePurchased`

TestSpendPriorityOrdersPromoBeforePurchased pins the policy LG-10 delegates: promotional credit is spent before purchased credit, because purchased credit is the only kind the customer paid cash for and the only kind a refund can reach. An unknown kind must NOT sort first.

### `TestRefundEligibleKinds`

TestRefundEligibleKinds pins LG-13/LG-14/LG-28d: a restitution, a correction credit and a transferred lot are not unused purchases, so no refund window may attach to them.

## binding_test.go

### `TestBindingTagIsDeterministic`

TestBindingTagIsDeterministic is the property the Stripe idempotency key depends on, not merely a convenience.

The tag travels in the session-create request BODY, and a Stripe idempotency key is bound to the body — so a re-drive of a crashed create must produce a byte-identical tag or Stripe rejects the call outright, which is the exact recovery path the persisted key exists to enable.

- `other, err := NewDepositBinder([]string{secretA})`: A second binder built from the same secret agrees, so the tag survives a process restart and a rolling deploy.

### `TestBindingCoversEveryFieldOfTheTuple`

TestBindingCoversEveryFieldOfTheTuple is the guard against a tag that authenticates less than it appears to.

A tag over the deposit id alone would authenticate any amount charged against that deposit, and a tag that ignored the schedule would authenticate a re-quote. Each field is changed one at a time, so a field dropped from [DepositBinding.Message] fails here rather than in production.

### `TestBindingMessageIsUnambiguous`

TestBindingMessageIsUnambiguous pins the length-prefixed encoding.

A delimiter-joined message lets two different field splits produce one string, which for a MAC means one tag authenticating two different tuples. The pair below is exactly that collision: moving a character across a boundary.

- `if !strings.Contains(left.Message(), DepositBindingVersion) {`: And the version is part of the message, so a future change to the tuple cannot silently reinterpret old tags.

### `TestBindingRotationVerifiesUnderEverySecret`

TestBindingRotationVerifiesUnderEverySecret pins the two-step rotation.

A fleet cannot swap a secret atomically. The first entry mints and every entry verifies, so the sequence is: append the new secret, deploy; promote it to first, deploy; drop the old one, deploy. Tags minted at any point in that sequence verify throughout.

### `TestBindingFailsClosed`

TestBindingFailsClosed pins every refusal.

The empty-tag case is the one that matters most: an object carrying no tag is exactly what a foreign product's object looks like, and "absent" must not read as "not required" the way an absent provider id legitimately does elsewhere in the verification.

- `strings.Repeat("a", 64),`: right length, wrong value
- `if _, err := NewDepositBinder([]string{"short"}); err == nil {`: A secret too short to rely on is a construction error, not a warning: a deployment configured with one looks protected and is not.
- `dropped, err := NewDepositBinder([]string{"", "   "})`: Blank entries are dropped rather than treated as secrets — a trailing comma is what a half-finished templating rotation leaves behind.

### `TestBindingOfReadsTheDepositRow`

TestBindingOfReadsTheDepositRow pins that the mint site and the verify site derive the tuple from the same place — the immutable columns of the deposit, never from a payload.

## deposit_test.go

### `TestPaymentStatusTransitionTable`

TestPaymentStatusTransitionTable pins every legal and illegal transition explicitly, so the property test below has a specification to have been checked against.

Two rows carry the whole design:

- SUCCEEDED → FAILED / CANCELLED is REFUSED. That is the "no status regression": a late `payment_intent.payment_failed` arriving after a settled payment must not undo it.
- FAILED / CANCELLED → SUCCEEDED is ALLOWED. This is not a lapse. A session Stripe reported as expired, which then settles through an async payment method, has to be able to reach SUCCEEDED — the money is real whatever the row said a minute ago, and `deposits_credited_implies_succeeded` makes reaching it a precondition of recording the credit at all.

- `PaymentProcessing: {`: The interchangeable pair, in both directions.
- `PaymentFailed:    {PaymentSucceeded},`: Negative terminals may still be overtaken by a real settlement.
- `allowed := map[PaymentStatus]bool{from: true}`: the no-op is always legal

### `TestTransitionsAreMonotoneUnderAnyEventOrder`

TestTransitionsAreMonotoneUnderAnyEventOrder is the property test.

It applies a random sequence of provider events — which is exactly what an out-of-order webhook world produces — and asserts three invariants after every accepted step:

1. the rank never decreases;
2. once SUCCEEDED, the status never changes again;
3. a rejected transition leaves the status untouched.

The random walk matters because the table test above enumerates PAIRS, and the property that actually protects a settled payment is over SEQUENCES: no ordering of events, however adversarial, can walk a deposit out of SUCCEEDED.

- `if current != before {`: (3) A refusal changes nothing. Asserted rather than assumed, because the SQL side implements the refusal as a zero-row UPDATE and the Go side as a boolean — and a "refusal" that mutated would be the worse of the two.

### `TestUnknownStatusIsNeverTransitionable`

TestUnknownStatusIsNeverTransitionable pins the fail-closed reading of a status this binary does not know.

A row carrying one is a schema newer than the code, and there is no safe guess: treating it as nonterminal sweeps it forever, treating it as terminal abandons a payment.

### `TestTerminalIsExactlyTheThreeEndStates`

TestTerminalIsExactlyTheThreeEndStates pins what stops the sweep.

### `TestNonterminalRespectsAManualClose`

TestNonterminalRespectsAManualClose pins that a manual close stops the sweep WITHOUT overwriting the provider's last word.

The two facts stay separate on purpose: `payment_status` records what the provider said, the close records that a human stopped asking. Collapsing them would erase one, and which one you lose depends on which you overwrite.

### `TestDisplayStatusDistinguishesPaidFromCredited`

TestDisplayStatusDistinguishesPaidFromCredited pins the one derived value that an operator most needs and that a naive mapping would hide.

"Paid but not credited" is a REAL state — the settlement command has not run or is mid-flight — and folding it into "credited" is how a stuck settlement goes unnoticed. It is reachable precisely because payment status and credited principal are orthogonal aggregates.

- `{"charged back", Deposit{`: B4a: a chargeback is not a refund. The customer did not ask for this money back, the wallet may be in debt because of it, and support needs the difference at a glance.
- `{"charged back then won", Deposit{`: A WON dispute reads as credited again: the compensation restored the lots, so the money is ours after all and the deposit carries no permanent mark.
- `{"refunded then charged back", Deposit{`: A refund takes precedence over a later chargeback on the same deposit: the customer got the money back through the path they asked for, and the chargeback took nothing (the exposure was already gone).

### `TestPurchaseRequestHashSeparatesTerms`

TestPurchaseRequestHashSeparatesTerms pins the 409 condition.

The hash covers exactly the fields that change what the customer is charged. A retry differing only in a field with no monetary meaning is still a retry, and hashing it would turn a harmless client difference into a conflict.

- `if HashPurchaseRequest("USD", 25002) == HashPurchaseRequest("USD2", 5002) {`: The length-prefixed encoding is what stops two different field splits producing one string. Without it, ("USD", 25002) and ("USD2", 5002) could collide under a naive delimiter join.

### `TestPurchaseRequestTermsHashCoversTheSelfServeFields`

TestPurchaseRequestTermsHashCoversTheSelfServeFields: an intent-anchored purchase is also defined by which card, whether it is kept, and whether the customer is present. A retry under one key that changes any of those is a different request (409), not a replay — and never the app-layer 404 the old two-field hash let through.

- `plain := PurchaseRequestTerms{Currency: "USD", PrincipalMinor: 2500}`: The two families never collide: same currency and principal, different version tags.

### `TestStripeIdempotencyKeysAreNamespacedAndDeterministic`

TestStripeIdempotencyKeysAreNamespacedAndDeterministic pins both properties the donor's key derivation depends on.

- `if first, second := CustomerIdempotencyKey("w-1"), CustomerIdempotencyKey("w-1"); first != second {`: Determinism is the whole mechanism: two concurrent creates must present the same key so Stripe returns the same customer.
- `if CheckoutIdempotencyKey("d-1") == CustomerIdempotencyKey("d-1") {`: Namespaced per operation, because Stripe replays by key ALONE — one string shared across two calls returns one call's result for the other.

### `TestDepositCreditCommandConverges`

TestDepositCreditCommandConverges pins the settlement-command key.

Three Stripe event types mean one economic fact, so they must produce ONE command. If they did not, each would credit once and the ledger would reject two of them — which works, and hides the real invariant behind a constraint violation.

### `TestInboxBackoffIsCapped`

TestInboxBackoffIsCapped pins that the retry schedule stays finite.

An unbounded exponential eventually means "never" while still looking like progress on a dashboard, which is the failure mode of a retry schedule nobody plotted.

### `TestStuckIgnoresState`

TestStuckIgnoresState pins that the alert predicate treats every non-processed state alike.

An event stuck in `processing` because its worker keeps dying and one stuck in `failed` because the command keeps refusing are the same operational problem, and a predicate that only saw one of them would let the other rot.

### `TestCapabilityTokenFailsClosed`

TestCapabilityTokenFailsClosed pins every refusal path of the redirect capability.

Each of these is a way the donor's version could have been asked to authorise something: an empty stored hash (a row whose token was never minted), an empty presented token, and — the case this version adds — an expired one.

- `other, otherHash, err := NewCapabilityToken()`: Two mints must differ, or the capability is not a capability.
- `if VerifyCapabilityToken(hash, &future, other, now).Error() !=`: One refusal shape for every failure mode, so there is no existence oracle.

## dispute_test.go

The dispute state machine, tested DIRECTLY (ADR-0003 LG-12/13).

It had coverage only through the application layer, which exercises it via real webhooks and therefore only ever walks the sequences Stripe actually produces. That is the wrong shape for a monotone guard: the transitions that matter are the ones the provider is NOT supposed to send — a redelivered `charge.dispute.created` after a WON verdict, a WON that later reports LOST — and an indirect suite cannot enumerate what it never generates. This file is the sibling of deposit_test.go's table plus property test, for the same reason that one exists.

### `TestDisputeTransitionTable`

TestDisputeTransitionTable pins every legal and illegal pair explicitly, so the property test below has a specification to have been checked against.

Three rows carry the design:

- WARNING_CLOSED → NEEDS_RESPONSE is ALLOWED. An inquiry that closes can escalate into a real chargeback months later; ranking a closed inquiry as an end state would refuse the transition that actually takes the money.
- NEEDS_RESPONSE ⇄ UNDER_REVIEW is allowed in BOTH directions. Stripe moves a live dispute between them as evidence is submitted and re-requested, so these are alternatives at one rank rather than a sequence.
- WON → LOST is REFUSED, as is every other move between terminal verdicts. Money leaving again under an id that already reported it reinstated is a page, not a state change.

- `DisputeWarningClosed: {`: Backwards to WARNING is the one thing a closed inquiry may not do.
- `DisputeWon:       {},`: The three verdicts are absorbing, individually and as a set.
- `allowed := map[DisputeState]bool{from: true}`: a redelivery is always legal

### `TestDisputeRanksAreMonotoneUnderAnyEventOrder`

TestDisputeRanksAreMonotoneUnderAnyEventOrder is the property test.

Provider events arrive out of order and are redelivered for days, so the property that protects a settled chargeback is over SEQUENCES rather than over the pairs the table above enumerates: no ordering of notifications, however adversarial, may walk a dispute back down the ranks or out of a verdict.

Four invariants after every accepted step:

1. the rank never decreases;
2. once terminal, the state never changes again;
3. a rank-preserving move is only ever inside the live-dispute pair;
4. a refused transition leaves the state untouched.

- `if current != before {`: (4) A refusal changes nothing. Asserted rather than assumed, because the SQL half implements the refusal as a raised exception and the Go half as a boolean — and a "refusal" that mutated would be the worse of the two.

### `TestUnknownDisputeStateIsNeverTransitionable`

TestUnknownDisputeStateIsNeverTransitionable pins the fail-closed reading of a state this binary does not know.

A row carrying one is a schema newer than the code, and there is no safe guess: treating it as open holds a freeze forever, treating it as closed releases one that should hold. So it is neither valid, nor a source, nor a destination.

- `if CanTransitionDispute(unknown, unknown) {`: Not even to itself: a no-op on a state we cannot rank is still a decision made from a value nothing here understands.

### `TestDisputePredicatesAgreeOnEveryState`

TestDisputePredicatesAgreeOnEveryState pins the four booleans a settlement branches on, per state, in one table.

They are separate predicates because they answer different questions and the answers genuinely disagree — PREVENTED is terminal but never withdrew, WON withdrew but is compensated, WARNING_CLOSED is neither open nor terminal — and each disagreement is load-bearing. A table is the only honest way to say so.

- `DisputeWarning: {open: true},`: An inquiry withdraws nothing, so debiting one would take credit from a customer whose money is still ours.
- `DisputeWarningClosed: {},`: Neither open nor terminal, and that is not a contradiction: the inquiry is over so the freeze must not persist, and it may still escalate so the row is not final.
- `DisputeWon:  {terminal: true, withdrawn: true, compensationDue: true},`: WON withdrew FIRST and was reinstated afterwards; the compensation is what accounts for the reinstatement.
- `DisputePrevented: {terminal: true, compensationDue: true},`: PREVENTED never withdrew — Stripe stopped the chargeback, typically because the charge was refunded first — but any debit we did apply is still owed back, so it is economically a win.
- `if s.CompensationDue() && !s.Terminal() {`: A compensation is only ever due on a terminal verdict: compensating an open dispute would hand back money still with the cardholder's bank.
- `if s.Open() && s.Terminal() {`: Open and terminal are mutually exclusive, though NEITHER is not.

### `TestHoldsWalletCoversTheUnaccountedWithdrawal`

TestHoldsWalletCoversTheUnaccountedWithdrawal pins the second half of the freeze rule, which is the one a convergence hole taught the settlement.

State alone is not enough. A dispute whose WITHDRAWAL HAS NOT BEEN ACCOUNTED FOR holds the wallet even after the provider closed it, because that is exactly what a deferred debit leaves behind:

```text
B's debit is deferred while A holds the exposure
B closes LOST before A does
on state alone B releases its hold, A's closure releases the last one
→ the wallet trades while B's withdrawal is still unrevoked
```

So the table is over (state × debit applied), and the WON/LOST rows are the two that differ between the halves.

- `DisputeWarning:       {undecided: true, decided: true},`: Open: holds either way, because money is actively in question.
- `DisputeWarningClosed: {},`: A closed inquiry withdrew nothing, so it has nothing to account for.
- `DisputeWon:  {undecided: true},`: Terminal AND withdrawn: holds until the debit decision exists, then stops.
- `DisputePrevented: {},`: PREVENTED never withdrew, so it holds nothing extra even undecided.
- `if s.FundsWithdrawn() && !undecided.HoldsWallet() {`: The invariant behind the table: nothing that withdrew money may release its hold before the withdrawal is accounted for.
- `if (Dispute{State: DisputeState("SOMETHING_NEW")}).HoldsWallet() {`: An unknown state fails CLOSED here too: it is not open and it did not withdraw, so it holds nothing — which is only safe because `Valid()` refuses it before any settlement reaches this predicate.

### `TestPlanDisputeReversalSplitsTheWithdrawal`

TestPlanDisputeReversalSplitsTheWithdrawal pins the arithmetic that decides how much of a provider withdrawal a customer can be charged for.

Two entirely separate reasons the withdrawal exceeds what the wallet owes, and conflating either with customer debt is a real money bug: OUR FEE (a chargeback reclaims the gross, and the ledger only ever credited the principal), and AN EARLIER REVERSAL (a dashboard refund or a previous dispute already took the exposure back).

- `{"fully covered", "100", "100", "100", "0"},`: The whole withdrawal is covered: no loss.
- `{"the fee is platform loss", "105.50", "100", "100", "5.50"},`: The gross exceeded the principal by our fee, which is revenue we lose and never credit the customer held.
- `{"exposure already taken", "100", "0", "0", "100"},`: An earlier reversal already took the exposure: debiting past it would charge the customer twice for one withdrawal.
- `{"partial dispute", "60", "100", "60", "0"},`: A withdrawal smaller than the exposure takes only itself.
- `for _, tc := range []struct{ withdrawn, exposure string }{`: Negative inputs are refused rather than clamped. A negative exposure would otherwise make `min` return it and the loss exceed the withdrawal.

### `TestPlanDisputeReversalConservesTheWithdrawal`

TestPlanDisputeReversalConservesTheWithdrawal is the property the table cannot state: over every non-negative pair, the split ACCOUNTS FOR THE WHOLE withdrawal and never reverses more than the exposure.

It is the same equation the schema enforces as `deposit_disputes_debit_accounts_for_amount` (`debited + loss = amount`), so a planner that drifted from it would produce a row the database refuses — a failure discovered inside a money transaction rather than here.

### `TestDisputeCommandKeysNameTheEconomicEffect`

TestDisputeCommandKeysNameTheEconomicEffect pins the two keys a dispute's life produces and the prefix that keeps a refund out of both.

A dispute has TWO separately idempotent economic effects days apart — the debit when the provider withdraws, and the reversal of that debit when it gives it back — so one key for both would make the compensation look like a replay of the debit. The refund prefix is what lets a compensation refuse a refund: a refund is never given back by a verdict, and restoring its credit would pay for one purchase twice.

- `if ExternalRefundSource("re_1") == ExternalRefundSource("re_2") {`: The ledger source key is per REFUND OBJECT, not per charge: several partial refunds on one charge are several movements of money, and a per-charge key would present the same effect with a different amount on the second one.
- `if ExternalRefundCommand("ch_1") == ExternalRefundSource("ch_1") {`: The charge-level inbox command is a different namespace again, so the audit trail cannot mistake "this charge was refunded outside our flow" for the ledger effect of one refund object.

### `TestDisputeRefusalsCarryDistinctCodes`

TestDisputeRefusalsCarryDistinctCodes pins that the four dispute-side refusals are distinguishable by the field a caller actually branches on.

The transition refusal used to reuse `dispute_not_found`, which says the opposite of what happened: the row exists, is known, and declined to move backwards. A caller — or a dashboard grouping by code — would read a redelivered `charge.dispute.created` as a MISSING dispute and send an operator looking for a chargeback that is sitting right there.

- `if transition.Status != 409 {`: 409 for the refusal, 404 for the absence — the statuses were already right and only the code disagreed with them.

## fee_test.go

### `launchSchedule`

launchSchedule is the schema's seeded row, transcribed.

It is transcribed rather than read from the database on purpose: these are GOLDEN tests of the arithmetic, and a test that read the schedule would pass if both the schedule and the arithmetic changed together. The DB-backed test in the ledger package asserts that the seeded row matches this.

### `TestLaunchFeeQuoteGoldens`

TestLaunchFeeQuoteGoldens pins D4's schedule at every case where the rule could plausibly be got wrong.

The interesting rows are not the round numbers. They are:

- the two bounds, because an off-by-one there refuses a legal purchase or accepts an illegal one;
- C = $14.63 and C = $14.64, which straddle the point at which 5.5% overtakes the $0.80 floor. Every C below it produces exactly 80, so a test that only used small amounts would pass with the percentage arithmetic completely broken;
- C = $15.00, where 5.5% is exactly 82.5 cents. That is the only case that distinguishes the three rounding modes, and it exists: 0.055·C lands on a half-cent whenever C ≡ 100 (mod 200).

- `if q.GrossMinor != q.PrincipalMinor+q.FeeMinor+q.TaxMinor {`: D4's arithmetic, re-asserted from the stored fields rather than from the inputs: the constraint in the schema says the same thing, and a quote that satisfies one and not the other would be a row the database refuses after the customer saw the price.
- `want, err := money.FromMinor(tc.principalMinor, 2)`: The ONE conversion out of minor units has to be exact.

### `TestRoundingModeIsTheOnlyDifference`

TestRoundingModeIsTheOnlyDifference pins that the rounding mode is DATA and that it actually changes the answer.

$15.00 is the case that separates the three modes (82.5 cents exactly). If a future refactor hard-coded a mode, two of these three rows would fail — which is the point, because D4 makes rounding a finance-ratified line item and a mode compiled into Go could not be ratified without a release.

- `s := launchSchedule()`: And a case where ceil and half_up genuinely diverge, so `ceil` is not passing above merely because it agrees with half_up at the half.

### `TestQuoteRefusesOutOfRange`

TestQuoteRefusesOutOfRange pins D4's $5–$25,000 bounds at the exact boundaries. One cent either side, because that is where an inclusive/exclusive mistake lives.

### `TestQuoteFailsClosedOnAnUnknownSchedule`

TestQuoteFailsClosedOnAnUnknownSchedule pins that a schedule row this binary cannot price against is REFUSED rather than defaulted.

A default would charge every customer something finance did not ratify, and the failure would be silent — which is why each of these is a separate assertion rather than one "validate" call.

### `TestQuoteArithmeticDoesNotOverflow`

TestQuoteArithmeticDoesNotOverflow pins the mulDiv split at the largest principal the type allows, not merely at D4's cap.

`principal * numerator` for a $25,000 purchase is already 1.4e21 — past int64 — so a naive multiplication would have wrapped inside the plan's own bounds. This walks a schedule with the widest bounds the money type can express, to prove the split rather than the cap is doing the work.

- `s.MaxPrincipalMinor = 900_000_000`: money.Amount spans ~±$9.2M, so 9,000,000_00 cents is near the ceiling of what the type can hold at all.
- `if q.FeeMinor != 49_500_000 {`: 5\.5% of $9,000,000 is $495,000 = 49,500,000 cents, exactly.

## guard_test.go

### `captureResolution`

captureResolution builds a well-formed CAPTURE envelope: rated 40 against a ceiling of 60, charging exactly min(rated, ceiling) as AT-28d requires.

### `releaseResolution`

releaseResolution builds a well-formed RELEASE envelope: the evidence window closed empty, so the record is EXPOSURE_ONLY bounded by the ceiling (AZ-25).

### `TestSemanticCoreCoversEveryProjectionField`

TestSemanticCoreCoversEveryProjectionField pins AZ-20d from this side: every field the projection compares must be produced by this package's rendering. A field the projection expects and we never emit compares as ABSENT, which AZ-20a treats as divergent — so every legitimate retry would 409.

### `TestAuthorizeOverTombstoneIsRefused`

TestAuthorizeOverTombstoneIsRefused is AZ-8, and it is the single rule that makes cancel a COMPLETE compensation. A reordered Authorize must not resurrect the row and must not create a second one; core reads the 409 as "my attempt is already compensated" and answers the client 503.

### `TestAuthorizeSemanticMismatchIs409`

TestAuthorizeSemanticMismatchIs409 is AZ-13: the protocol never silently picks a winner between two different intents.

- `if v := evaluate(billingcontract.OpAuthorize, stored, nil, authorizeCore(), 0, guardNow); v.HTTPStatus != 2...`: Equal core: the stored result.
- `divergent := []map[string]string{`: Each core field on its own must be enough to make it divergent, because each one changes what is recorded against a customer's money.

### `TestSubMicroDivergenceIsDetected`

TestSubMicroDivergenceIsDetected is why this service's money type is scaled to 1e-12 rather than to micro-USD. Two authorizations differing by one unit of 1e-12 USD are DIFFERENT authorizations, and a micro-USD core would render both as "0.000000" and compare them EQUAL — silently picking a winner between two intents, which is exactly what AZ-13 forbids.

### `TestCaptureExceedingCeilingIsRefusedAndTripsTheBreaker`

TestCaptureExceedingCeilingIsRefusedAndTripsTheBreaker is AZ-28 + AZ-29 + AZ-29a: the refusal is a 409, and the breaker trip comes back as an OBLIGATION the caller must discharge rather than as a predicate it may forget to consult.

### `TestUnderCeilingErrorDoesNotTripTheBreaker`

TestUnderCeilingErrorDoesNotTripTheBreaker is AT-28f, and it is the reason the trip is keyed on a real overage and nothing else. The breaker invalidates the pricing version and fails subsequent ENFORCED admissions on the triple until a human reviews it — driving that from a formatting mistake takes a route offline for a reason that has nothing to do with pricing.

- `res.CustomerCharge = money.MustParse("39")`: under-charge: violates AT-28d's equality

### `TestReleaseMustClassifyAnAbsorbedCost`

TestReleaseMustClassifyAnAbsorbedCost is AT-28d's evasion path: a RELEASE with a non-zero rated cost and loss_kind NONE looked well-formed while the platform's whole cost vanished from every report.

### `TestNoncanonicalPayloadIs422NotAConflict`

TestNoncanonicalPayloadIs422NotAConflict is AZ-20f/AZ-20h. A Capture bearing a RELEASE payload is not a competing intent, it is not a valid message at all, so answering it with a comparison verdict would name the wrong fault — and, with canonicality checked LAST, one whose other fields matched a stored capture compared EQUAL and was answered "200 already applied".

### `TestFencePrecedencePrecedesPayloadEquality`

TestFencePrecedencePrecedesPayloadEquality is AZ-22a: a lower-fenced writer has no authority to assert anything, so an "equal" payload from it is coincidental and MUST NOT short-circuit to the stored result.

### `TestFenceAdvancesOnARefusedOperation`

TestFenceAdvancesOnARefusedOperation is AZ-22d — the difference between fencing that works and fencing that looks like it works.

Sequence: fence 5 captures (accepted, highest = 5); fence 9 releases and is REFUSED because the row is terminal; fence 7 captures. Without the advance, 7 exceeds the recorded 5, passes fence precedence, and is answered on STATE grounds — so the split-brain that produced generations 7 and 9 is reported as an ordinary duplicate and the alert lands in the wrong place.

- `auth.HighestFenceSeen = 9`: Now the intermediate fence must be refused ON FENCE GROUNDS.

### `TestFenceDoesNotAdvanceOnAnAbsentRowOrInvalidEpoch`

TestFenceDoesNotAdvanceOnAnAbsentRowOrInvalidEpoch pins AZ-22d's two carve-outs: neither is evidence of a finalizer generation.

### `TestReplayHorizonGuardsCreationOnly`

TestReplayHorizonGuardsCreationOnly is AZ-18/AZ-18a, all three exemptions.

- `v := evaluate(billingcontract.OpAuthorize, nil, nil, authorizeCore(), 0, stale)`: Creation on a missing row: 410, no-store.
- `stored := captureResolution()`: A TERMINAL row answers with its stored result regardless of epoch (AZ-19). Getting this backwards breaks disaster replay: re-driving a month-old outbox would 410 on operations that already settled.
- `for _, op := range []billingcontract.AuthorizationOp{`: Capture/Release/Strand against a MISSING row are unknown_authorization, NOT 410: they create nothing, and the two codes mean different things to an operator.

### `TestCancelOverStrandedIsRefused`

TestCancelOverStrandedIsRefused is AZ-9 — the enforcement point for "deadline expiry is operational, never financial". A stranded hold may only be resolved by Capture or by an audited, evidence-policy-backed Release.

### `TestMoneyEquivalentMismatchesAnswer200WithTheRealState`

TestMoneyEquivalentMismatchesAnswer200WithTheRealState is AZ-14/AZ-14a, and the two are NOT equally benign: a Cancel over RELEASED is a plausible race and counts, while a Release over CANCELLED is a CONTRADICTION about whether the provider was contacted and pages.

### `TestMoneyDivergentMismatchesPage`

TestMoneyDivergentMismatchesPage is AZ-15, exhaustively: anything over CAPTURED that is not an equal Capture, a Capture over RELEASED, and a Capture over CANCELLED. Each is a state where two writers reached different conclusions about whether money should move, and none is absorbable.

- `other := captureResolution()`: Capture over CAPTURED with a different amount.
- `assertPage(t, "capture with no row",`: Capture with no row at all.

### `TestStrandedResolvesIdenticallyToActive`

TestStrandedResolvesIdenticallyToActive is AT-32a: STRANDED is ACTIVE with an alarm attached, NOT a different financial state, so every recovery action must produce the identical settlement against either. A recovery correct only against ACTIVE fails intermittently, under exactly the load that makes the reaper fire.

### `TestFirstTerminalWinsAndIsThenImmutable`

TestFirstTerminalWinsAndIsThenImmutable is AZ-I9, the property the ADR says to test instead of enumerating the order-dependent rows.

The protocol is deliberately NOT order-independent: {A, C, R} reaches CAPTURED when C arrives first and RELEASED when R does. What holds is that the FIRST terminal-producing operation fixes the state, and every later operation either returns that stored result or is refused — none changes it, and none moves money twice.

### `TestEveryStateOpPairIsDefined`

TestEveryStateOpPairIsDefined is the totality property of ADR-0001 §2a: an undefined pair is not a gap in a document, it is an implementation choosing its own behaviour under reordering.

- `}`: no resolution accompanies these operations

### `TestRetentionPolicyRejectsAnInvertedPair`

TestRetentionPolicyRejectsAnInvertedPair is AZ-I10 at the domain level.

## ledger_test.go

### `TestAvailableIsComputed`

TestAvailableIsComputedNotStored is LG-4: available = max(0, ledger_balance - reserved), clamped at zero, and never a column.

- `{"in debt", "-30", "0", "30", "0", "0", "0"},`: A negative balance clamps to zero rather than reporting a negative available, which admission would have to special-case anyway.

### `TestCheckInvariantsCatchesEachViolation`

TestCheckInvariantsCatchesEachViolation walks LG-1, LG-I2 and LG-I3 individually, because a checker that only ever fires on one of them is a checker that would pass a wallet broken in the other two ways.

- `if f := wallet("-30", "0", "30", "0", "0").CheckInvariants(); len(f) != 0 {`: A wallet in debt is consistent: -30 = 0 - 30.

### `TestAdmissionStatusOrdersFrozenAboveDebt`

TestAdmissionStatusOrdersFrozenAboveDebt pins AZ-32's projection. A frozen wallet refuses free traffic too, whereas the debt answer is what tells a caller that funding will fix it — so a wallet that is both must report FROZEN.

### `TestSplitDepositRepaysDebtFirst`

TestSplitDepositRepaysDebtFirst is LG-11 and LG-11a together.

- `split, err := SplitDeposit(money.MustParse("50"), sources)`: ADR-0003 example 2's shape: principal 50 against 30 of debt gives r=30, g=20 — here the debt is 35, so r=35 and g=15.
- `if len(split.PerSource) != 2 {`: LG-11a: OLDEST obligation first, and the order is total.

### `TestSplitDepositPartialRepaymentStopsAtThePrincipal`

TestSplitDepositPartialRepaymentStopsAtThePrincipal pins that a deposit smaller than the debt repays what it can and creates NO grant.

### `TestSplitDepositIsInputOrderIndependent`

TestSplitDepositIsInputOrderIndependent is LG-I13's second half: the repayment plan is a deterministic function of (sources, amount).

- `{DebtSourceID: "b", Outstanding: money.MustParse("10"), IncurredAt: at(1)},`: tie on incurred_at

### `TestDebtHistoryNetSigns`

TestDebtHistoryNetSigns is LG-I7, and specifically the sign the earlier ADR draft got wrong. `D = I - P - C`: a compensation REDUCES debt, so it sits on the same side as a repayment. Writing `P - C = I - D` makes a compensated dispute look short by twice the compensation, and the natural "fix" for that failure is to stop reversing the debt — which is the actual money bug.

- `h = DebtHistory{Increases: money.MustParse("10"), MergeOut: money.MustParse("10")}`: A merge moves an obligation across the subject boundary in both directions, and the two must net opposite ways.

### `TestDebtReconciliationIsPerSource`

TestDebtReconciliationIsPerSource is LG-I7a, and the fixture is the ADR's own counter-example: two obligations declared as 40 and 10 whose histories say 30 and 20. The AGGREGATE passes (both total 50) — and LG-13 would then compute the wrong compensation for BOTH disputes with the ledger identity intact throughout.

- `histories = []DebtHistory{`: And the consistent case must be silent.

### `TestDebtReconciliationCatchesRepaymentPastZero`

TestDebtReconciliationCatchesRepaymentPastZero is the other thing a total cannot see.

### `TestDebtMovementValidationIsLG6a`

TestDebtMovementValidationIsLG6a pins that a malformed movement is REFUSED. The per-source reconciliation is keyed on debt_source_id, so a row missing it cannot be attributed to any obligation and disappears from the only check that would have caught it — the malformed row makes itself invisible.

### `TestPlanRevocationIsScopedAndReversed`

TestPlanRevocationIsScopedAndReversed is LG-12: the revocation touches ONLY the reversed deposit's lots, in REVERSE creation order within that deposit, and the residue becomes debt.

- `lots := []Grant{lot("g1", 100, nil, at(1), "70")}`: ADR-0003 example 1: a 100 deposit with 30 spent, charged back for 100. The deposit's own lot holds 70; that is revoked and the remaining 30 becomes debt.
- `multi := []Grant{`: Reverse creation order WITHIN the deposit: the newest lot goes first.

### `TestRefundAfterDebtIsRefused`

TestRefundAfterDebtIsRefused is LG-22 R8 / LG-23, the plan's r4-4 rule and an r5 implementer note.

A deposit that repaid ANY debt is PERMANENTLY ineligible for the 24h unused refund, even when the resulting grant is entirely unspent and inside its window: part of that money was consumed the instant it landed — it discharged an obligation, it was never parked as unused credit. Refunding the full principal would return money the customer no longer had a claim on AND resurrect a debt that had been settled, in the same motion.

- `base := RefundRequest{`: Every other condition passes on its own merits.
- `withDebtRepayment := base`: R8: the originating deposit repaid debt.

### `TestRefundEligibilityIsAWalletQuestionToo`

TestRefundEligibilityIsAWalletQuestionToo is ADR-0003 example 4a: `g4` passes R1-R5 and R8 on its own merits — untouched, unreserved, unspent, and its deposit repaid no debt — and is still refused on the WALLET-level conditions. Refund eligibility is not a per-grant question alone.

### `TestRefundEligibilityDistinguishesSettledFromReserved`

TestRefundEligibilityDistinguishesSettledFromReserved is LG-24: R2 is about SETTLED allocations and R3 about live holds, and they are separate conditions because a reservation may still be released whereas a settled allocation never un-settles.

### `TestRefundEligibilityFailsClosedOnACorruptLot`

TestRefundEligibilityFailsClosedOnACorruptLot is LG-24b: if the lot's own totals cannot be computed, the refund is REFUSED rather than falling through to "eligible". Fail-closed is the only safe default for an operation that moves money out.

### `TestPlanDownwardCorrectionIsCumulative`

TestPlanDownwardCorrectionIsCumulative is LG-19: prior corrections against the same charge are subtracted per lot AND in total before a new one allocates. Without it, two successive downward corrections of one charge can together restore more than was ever charged — a reachable bug, since evidence genuinely does arrive twice.

- `stored := []ChargeAllocation{`: ADR-0003 example 5's T3: the charge consumed 40 from g5 then 15 from g6; a correction of 20 refills g6 first (its 15) then g5 (the remaining 5).
- `stored[1].AlreadyCorrected = money.MustParse("15")`: A second correction may only reach what is left uncorrected.

### `TestPlanDownwardCorrectionRedirectsUnavailableLots`

TestPlanDownwardCorrectionRedirectsUnavailableLots is LG-14/LG-14a.

### `TestProtocolErrorCarriesItsVocabulary`

TestProtocolErrorCarriesItsVocabulary pins that a refusal is never a bare error. ADR-0001 makes the codes a typed vocabulary the core-side client switches on, so the code, the status and the alert level travel together.

- `if ErrUnavailable("x").Code == ErrInsufficient("y").Code {`: AZ-31: a 503 is NEVER a 402. Telling a funded customer to buy credits because billing was unreachable is a support incident.

### `TestErrInvariantWrapsTheSentinel`

TestErrInvariantWrapsTheSentinel pins that a failed LG assertion is findable by errors.Is, which is the one check a reconciliation job runs.

## lifecycle_test.go

### `stubStore`

stubStore implements just enough of Store for the lifecycle handler. The rest of the interface panics on purpose: a lifecycle test that silently exercised a money path would be testing the wrong thing.

### `TestLifecycleHandlerValidatesTheSubjectAtTheBoundary`

TestLifecycleHandlerValidatesTheSubjectAtTheBoundary pins BS-2: a subject id billing does not recognise is a payer it cannot attribute money to, so the event is refused before it reaches the store.

### `TestLifecycleHandlerRefusesASelfMerge`

TestLifecycleHandlerRefusesASelfMerge pins LG-28b's one remaining refusal. A merge carrying BOTH value and debt is legal — an earlier ADR draft wrongly forbade it, which left exactly the wallets most likely to need merging permanently unmergeable — but a subject cannot be merged into itself.

- `if _, err := h.HandleEvent(context.Background(), LifecycleEvent{`: A merge into a DIFFERENT subject passes the boundary check.

### `TestLifecycleHandlerRefusesAMergeWithNoTarget`

TestLifecycleHandlerRefusesAMergeWithNoTarget pins that org.merged without a well-formed destination is refused rather than applied with a blank target — BS-9 needs the surviving subject to record where the residual value went.

### `TestDrainLifecycleDoesNotSwallowAHandlerError`

TestDrainLifecycleDoesNotSwallowAHandlerError is BS-17: the facts are at-least-once, so a fact billing failed to apply has to be RETRIED, not acknowledged. A drain that swallowed the error would silently lose it.

## provider_test.go

The provider vocabulary of ee/docs/adr/0006-multi-provider-billing.md §3.1.

### `TestProviderKeyLeavesStripeHistoryUntouched`

TestProviderKeyLeavesStripeHistoryUntouched pins MP-3: a Stripe id IS its key (so every existing row, ledger source, hold key and audit line stays byte-identical) and every other provider's key is qualified, so two providers cannot collide on one namespace.

- `if ProviderKey(ProviderStripe, "x") == ProviderKey(ProviderAirwallex, "x") {`: And the same id at two providers is two keys.

### `TestSplitProviderKeyIsTheInverse`

TestSplitProviderKeyIsTheInverse pins the ops surface's parse: a qualified key splits into its halves, a bare id is Stripe's, and a Stripe id containing no colon cannot be mistaken for a qualified one.

### `fakeProvider`

fakeProvider is the smallest PaymentProvider the registry tests need.

### `listingWithoutDiscoverer`

listingWithoutDiscoverer declares the discovery capability but cannot discover.

### `TestRegistryRefusesAnUnnamedOrUnconfiguredDefault`

TestRegistryRefusesAnUnnamedOrUnconfiguredDefault pins MP-5's boot rule: with any provider configured the default MUST name one of them.

- `empty, err := NewProviderRegistry("")`: No provider and no default is the deployment that sells no credit.

### `TestRegistryNeverFallsBackToTheDefault`

TestRegistryNeverFallsBackToTheDefault pins MP-4: a row whose provider is not configured is a RECORDED REFUSAL, never routed to the default.

### `TestRegistryReportsAnUnavailableAdapterAs503`

TestRegistryReportsAnUnavailableAdapterAs503 pins MP-12: an adapter that was unreachable at boot stays registered and answers a retryable 503, while the other providers keep serving.

### `TestMappedEnumsAnswerTheDomainsQuestions`

TestMappedEnumsAnswerTheDomainsQuestions pins MP-7's three enums.

### `TestIdempotencyPolicyParksOnAnUnknownWindow`

TestIdempotencyPolicyParksOnAnUnknownWindow pins MP-10: zero retention means unknown, and unknown means no automatic re-drive.

### `TestReceiptModeAcceptsTheStripeAliasAndKeepsTheWire`

TestReceiptModeAcceptsTheStripeAliasAndKeepsTheWire: `provider` is spelled `stripe` on the wire until the contract release, and `stripe` is accepted on input as an alias; MP-14 publishes the Tokevo receipt whenever the provider has none.

### `TestDepositAnchorReadsTheRow`

TestDepositAnchorReadsTheRow pins that the read side consults the bound ids, not the kind: a hosted-page deposit on a provider with no session object is anchored on its intent.

### `TestProvenanceConflictComparesTheProviderFirst`

TestProvenanceConflictComparesTheProviderFirst pins MP-4's reading of facts from one provider about another provider's deposit.

### `TestWebhookEnvelopeHeaderIsCaseInsensitive`

TestWebhookEnvelopeHeaderIsCaseInsensitive pins the transport-neutral header read the adapters rely on.

- `_ = context.Background()`: Context is unused by the registry itself; asserted so the import stays honest.

## refundadmission_test.go

B4b's admission decision and the persisted request that has to agree with it.

Both are pure functions over facts read under the wallet lock, which is why they are testable here rather than only against a database — and both were the subject of a pre-merge finding, so each test below names the shape it exists to refuse.

the persisted provider request

the provider refund's own vocabulary

### `refundableFixture`

refundableFixture is a purchase in the state a refund is admissible from: $25 credited, untouched, with a charge bound.

### `TestTheRefundableFixtureIsAdmissible`

TestTheRefundableFixtureIsAdmissible is the control. Without it, every assertion below could be passing because the fixture is broken rather than because the condition under test fired.

### `TestRefundAdmissionAccumulatesEveryCondition`

TestRefundAdmissionAccumulatesEveryCondition is the regression test for the no-charge SHORT-CIRCUIT.

`B4b_deposit_has_charge` used to be checked in the application layer, before the reservation, and returned on its own. That made it the one refund condition which could never be reported beside another — so an admin whose deposit was unreconciled AND whose wallet was frozen AND which had outstanding debt was told about the charge, fixed nothing (only an operator can), and asked again. LG-22's "name every failed condition" exists precisely so a support exchange is one round trip; a condition evaluated somewhere else is a condition outside that guarantee.

- `a.Deposit.ProviderChargeID = ""`: the one that used to short-circuit

### `TestRefundAdmissionDepositConditions`

TestRefundAdmissionDepositConditions walks the deposit-level narrowings one at a time, because each of them is the whole reason a differently-shaped purchase is refused.

### `TestCheckRefundDepositConditionsStandsAlone`

TestCheckRefundDepositConditionsStandsAlone pins the no-lot path's answer.

A deposit that never credited created no purchased lot, so the reservation cannot evaluate R0–R8 at all — but it can still evaluate everything about the DEPOSIT, and the earlier version answered that path with two hand-written codes instead. The charge condition is the actionable one there (that deposit needs reconciling, not refunding), and it was the one dropped.

### `bindingFor`

- `Reason:         RefundReasonRequestedByCustomer,`: The reason is a CONSTANT rather than a field taken from the request: there is exactly one this service ever sends, and the point of binding it is that a caller cannot choose another.

### `TestDecodeRefundRequestAcceptsTheHonestBody`

TestDecodeRefundRequestAcceptsTheHonestBody is the control for the refusals below.

### `TestDecodeRefundRequestRefusesEveryDrift`

TestDecodeRefundRequestRefusesEveryDrift is the pre-merge finding in test form.

The stored `provider_request` used to be checked for exactly two things: that it was valid JSON, and (on re-drive only) that its idempotency key matched the row's. Neither notices the failure that costs money — a body that would ask the provider to move a different amount, or to move it against a different charge, than the row the ledger reconciles against. Both movements are then individually well-formed and mutually inconsistent, and the discrepancy surfaces after the money has left.

`gross instead of principal` is the case worth naming twice: it is one field of the same quote, it is the number Stripe charged, and refunding it hands back the platform fee (plan D4 / LG-27) on top of the credit.

- `name:   "the provider reason that blocks a card",`: The one field whose damage is not financial. `fraudulent` makes the provider add the card to its block lists — a decision about a PERSON — so a body carrying it would refund the right amount to the right charge and quietly stop the customer paying with that card again.

### `TestDecodeRefundRequestRefusesAnAbsentBody`

TestDecodeRefundRequestRefusesAnAbsentBody: an order with no persisted request cannot be re-driven at all, and rebuilding one would present the provider a key it remembers with a body it never saw.

### `TestAgreesWithDepositRefusesTheWrongProviderObjects`

TestAgreesWithDepositRefusesTheWrongProviderObjects is the cross-deposit shape: deposit A's order carrying deposit B's charge. Every other check passes — the amount is A's quote, the key is A's order — the provider moves money on B's payment, and the `refund_debit` lands on A's lot.

- `chargeless := dep`: And a deposit with no charge cannot carry a request even when the body agrees with it, because crash recovery would have nothing to re-read.

### `TestProviderRefundStatusPredicates`

TestProviderRefundStatusPredicates pins the DEFAULT that BLOCKER-1's fix rests on: an unmapped state is treated as still in flight, because "I do not know what this means" must never license creating a second refund.

The predicates read the MAPPED state (MP-7); the raw provider word beside it is never compared, so a refund whose adapter mapped nothing is in flight whatever word it carries — including one that SPELLS "succeeded".

- `if r := (ProviderRefund{Status: "succeeded"}); r.SucceededStatus() || r.TerminalStatus() {`: The raw word alone decides nothing: an unmapped "succeeded" is in flight.

### `TestNamesRefundOrder`

TestNamesRefundOrder pins the tag lookup, including the two ways it must answer no: an untagged refund and a tag for a different order.

## status_test.go

### `maxWholeSecondsForTest`

maxWholeSecondsForTest is the largest second count a time.Duration can hold. It is restated here rather than exported from the transport, because the overflow case below is about the DOMAIN's arithmetic and must fail even if the reader that produces those seconds is changed.

### `withTTLs`

withTTLs is the default policy with the two published bounds replaced, so a case names only the numbers it is about.

### `TestStatusPolicyRefusesAnUnusablePair`

TestStatusPolicyRefusesAnUnusablePair pins the boot check.

Every case below is a total outage of one admission path with a healthy billing service on both sides of it, produced by one environment variable. The three peer-relative ones are the reason the policy mirrors core's knobs at all: without them Validate can only check the single inequality billing owns, and the three that actually bite are invisible until traffic hits.

- `why string`: why names the failure the operator would otherwise have had to diagnose from production symptoms.
- `ActivationTTL:         time.Duration(maxWholeSecondsForTest) * time.Second,`: Each field passes its own range check; `skew + allowance` wraps NEGATIVE, and an activation TTL compared against a negative floor passes every time. The check subtracts instead of adding, so this is refused.

### `TestDefaultPolicyFitsCoreDefaults`

TestDefaultPolicyFitsCoreDefaults pins the arithmetic the two defaults were chosen for, because the relation is the whole reason those two numbers and not two rounder ones.

Core refuses an entry whose valid_until is inside its clock-skew allowance (1m), which floors the activation TTL; core refuses a lease longer than its activation cache bound (30s), which caps the lease; and core serves the lease out of the SAME cache entry, so a lease that expires before the entry leaves free traffic refused until the entry does.

- `const coreClockSkew = time.Minute`: Core's own defaults, restated as literals rather than read from the policy's mirrored fields: the point of this test is that the mirror is CORRECT, and comparing the mirror to itself would prove nothing.

### `TestProjectionIssuesTheThreeFacts`

TestProjectionIssuesTheThreeFacts pins the happy path field by field.

### `TestProjectionRefusesWhatItCannotEstablish`

TestProjectionRefusesWhatItCannotEstablish pins the fail-closed branches. Each one is a case where answering would mean asserting a fact billing does not have.

### `TestLeaseIsWithheldWhereItCannotBeHonest`

TestLeaseIsWithheldWhereItCannotBeHonest pins the two cases where the answer is activation-without-a-lease. Core reads that as "refuse free admission 503", which is the correct direction: AT-5 forbids resting a free admission on a status nobody established.

### `TestFrozenAndInDebtStillGetALease`

TestFrozenAndInDebtStillGetALease pins the opposite: those two states are exactly what makes core's refusal a specific 403/402 rather than an opaque 503, and the design requires the debt row to answer 402 for free models too.

### `TestScheduledCutoverClampsTheEntry`

TestScheduledCutoverClampsTheEntry pins the r4-1 read-side guard.

The obligation is on the WRITE side — a cutover must be scheduled beyond the maximum cache lifetime plus skew — but an entry that outlives a cutover is exactly the failure two-phase activation exists to prevent, so the read side does not simply trust that the obligation was met.

- `snap := activeSnapshot()`: An entry that would arrive inside core's clock-skew allowance is one core throws away, so serving it is a 503 whose stated reason is core's generic "past its valid_until" rather than the cutover that caused it. Refusing here names the cause and the r4-1 obligation the write side missed.
- `for _, ahead := range []time.Duration{`: THE BOUNDARY CASE, and the one a skew-only check got wrong. The anchor is sampled before the read and truncated down, so core evaluates this answer LATER than `statusNow` — by the dropped second plus the read and the hop. An entry at skew + 1s clears a skew-only comparison here and is discarded there, which turns a refusal that could have named the cutover into core's generic one.
- `anchor := statusNow.Add(900 * time.Millisecond)`: Fractional, because the anchor really is: the projection truncates it down and the lost fraction is part of what the allowance covers.
- `at := statusNow.Add(75*time.Second + 400*time.Millisecond)`: Deliberately sub-second: the column is a timestamptz somebody wrote, the wire carries whole seconds, and the clamp must truncate DOWN so the entry expires no later than the cutover rather than being rounded past it.
- `for _, tc := range []struct {`: THE REGRESSION. Truncating the cutover before asking whether it is still ahead collapsed it onto the anchor: sampled at .100, a cutover at .400 became the same whole second, failed "is it after now", clamped nothing, and the PRE-cutover mode was published with a full 90-second expiry. On a SHADOW→ENFORCED cutover that is unbilled traffic for the life of the cached entry — the stale-activation window two-phase activation exists to close.

  The correct answer is a refusal: a cutover that close is inside any clock-skew allowance, so the entry has no usable life and the margin check says so with the cutover named.
- `snap := activeSnapshot()`: `activation_effective_at` at or before `now` means the cutover has LANDED, so `activation_state` is already the post-cutover mode and there is nothing left for the entry to outlive. The write side's obligation is the other direction: schedule a FUTURE cutover beyond one cache lifetime plus skew (r4-1).

### `TestProjectionRefusesAnUnusableEntryEvenOffTheBootPath`

TestProjectionRefusesAnUnusableEntryEvenOffTheBootPath pins the guard that stands behind StatusPolicy.Validate.

The boot check is the primary defence, but the projection is an exported function and the branch it protects is the one that would hand core an entry that arrives already expired — a refusal core reports one hop later with a vaguer reason. Refusing here names the cause.

### `TestFractionalAnchorLeavesNoGapInTheFreePath`

TestFractionalAnchorLeavesNoGapInTheFreePath is the sub-second regression this projection had and the reason both expiries come from ONE normalized anchor.

Core derives its cache-refresh point from `valid_until − clock_skew` and its free-admission cutoff from `not_after`. When only the lease was truncated to the second, an anchor at .900 produced an entry core kept until X+30.900 and a lease that expired at X+30.000 — 900ms of free-model 503s, on every refresh cycle, with a healthy billing service. The hole is invisible at whole-second anchors, which is exactly why this test walks fractional ones.

- `refreshAt := got.Activation.ValidUntil.Add(-p.PeerClockSkew)`: The instant core stops serving the cached entry, which is the instant the lease has to survive to.
- `for name, at := range map[string]time.Time{`: Every published instant is on a whole second, because the wire carries whole seconds and a value that is not already there would be rounded by the encoder into a different deadline from the one that was decided.
- `if got.LeaseIssuedAt.After(anchor) {`: And the lease is never stamped later than the anchor the caller sampled before reading the snapshot.

### `TestLeaseIDIsDerivedFromTheFactsItCertifies`

TestLeaseIDIsDerivedFromTheFactsItCertifies pins the derivation. Two replicas answering the same subject from the same wallet version at the same second produce the same id, so a log line correlating leases across replicas means something; a change to any certified fact changes it.

## subject_test.go

### `TestValidateSubjectID`

- `"ORG_0123456789abcdef",`: BS-2: case-sensitive, lowercase hex only
- `"org_0123456789ABCDEF",`: uppercase hex is a different string
- `"1", "42", "organization_1",`: BS-3: a numeric org id is never a subject

### `TestLifecycleTableIsBS11`

TestLifecycleTableIsBS11 walks the whole (from, to) matrix and asserts every cell against the ADR text. The table is transcribed here independently of the implementation's map, so a typo in either shows up as a disagreement rather than as two copies of the same mistake.

- `want := map[SubjectState]map[LifecycleEventKind]bool{`: want[from][eventKind] = should the transition be APPLIED?
- `EventOrgDeleted:         false,`: must pass through PENDING_DELETE
- `EventOrgArchived:        false,`: the "(same state)" column is the rename only
- `EventOrgUnarchived:      true,`: the ONE event that restores ACTIVE from here
- `EventOrgDeleteCancelled: false,`: A delete-cancellation for an ARCHIVED subject is out of order: the cancel belongs to a PENDING_DELETE, and honouring it here would silently UNARCHIVE the subject as a side effect of cancelling a deletion nobody requested from this state.
- `EventOrgCreated:         false,`: An org.created for a subject already requested for deletion is an out-of-order create, not a re-assertion: refused, so the grace window cannot be cancelled by a redelivered creation.
- `SubjectDeleted: {`: BS-11c: terminal. Only the state-preserving rename is legal.
- `d := DecideLifecycle(from, 1, kind, 5, false)`: Version 5 against a recorded 1 always advances, so the version guard never masks a table decision here.

### `TestLifecycleVersionOrderingStopsResurrection`

TestLifecycleVersionOrderingStopsResurrection is BS-11a, and it is the rule that makes the terminal states genuinely terminal under retry.

At-least-once delivery makes a redelivered old org.created a CERTAINTY, not a risk, and the transition table alone cannot stop it: to a consumer that pruned its row the event looks like a legitimate `absent -> ACTIVE`, and to one processing out of order it looks like a legitimate `ARCHIVED -> ACTIVE`. Only the monotone version can refuse it.

- `d := DecideLifecycle(SubjectDeleted, 9, EventOrgCreated, 3, false)`: A stale org.created arriving after the subject was deleted at version 9.
- `d = DecideLifecycle(SubjectActive, 9, EventOrgArchived, 9, false)`: Equal versions are also stale: BS-11a says the version must EXCEED the recorded one, not merely match it.
- `d = DecideLifecycle(SubjectDeleted, 9, EventOrgCreated, 10, false)`: A fresh version against a terminal state is REFUSED (by the table), which is a different outcome from stale and needs a different operator response.

### `TestLifecycleDuplicateIsNotStale`

TestLifecycleDuplicateIsNotStale pins that the three non-applied outcomes are distinguishable. BS-16/BS-17 make the events at-least-once, so a duplicate is expected and benign; BS-11 makes a refusal something an operator must see. A single "ignored" outcome would bury one in the other.

### `TestBS11bTombstones`

TestBS11bTombstones pins delete-before-create AND merge-before-create.

Both need it, not just delete. org.merged reorders ahead of org.created by exactly the same mechanism, and a merged-away subject silently created as ACTIVE is worse than a deleted one: it would accept deposits and admissions for an org whose balance has already moved to the surviving subject, so the same money would be spendable twice.

### `TestRenameIsStatePreservingAndAdvancesVersion`

TestRenameIsStatePreservingAndAdvancesVersion is BS-11d. Without it the table's "anything unlisted is refused" rule would reject org.renamed, which BS-16 requires billing to consume — the two rules would contradict each other.

Version advancement matters as much as the permission: a rename that did not advance the version would be indistinguishable from a replay under BS-11a and would be dropped, leaving billing's display metadata permanently stale.

- `if d := DecideLifecycle(SubjectAbsent, 0, EventOrgRenamed, 1, false); d.Outcome != LifecycleRefused {`: A rename for a subject billing has never seen has nothing to preserve.
- `if d := DecideLifecycle(SubjectActive, 5, EventOrgRenamed, 5, false); d.Outcome != LifecycleStale {`: A stale rename is still dropped.

### `TestSubjectAdmissionProjection`

TestSubjectAdmissionProjection pins A0 §1.3's columns, including Q11's ratified answer that ARCHIVED refuses BOTH paid and free admission while still allowing deposits so the balance can be settled.

### `TestAllLifecycleKindsHaveATarget`

TestAllLifecycleKindsHaveATarget pins that the event set and the target map cannot drift: a new BS-16 event with no target state would be refused by DecideLifecycle for the wrong reason ("unknown kind") and the omission would look like a policy decision.
