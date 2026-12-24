# ee/services/billing/internal/infrastructure/ledger: tests

## currency_test.go

### `TestAuthorizeCarriesItsCurrencyOnIssueAndOnReplay`

TestAuthorizeCarriesItsCurrencyOnIssueAndOnReplay is the second billing-side blocker C1 recorded.

Core validates the granted ceiling against the currency it asked for and FAILS CLOSED without one, so an answer that omits it refuses the admission. The REPLAY half matters as much as the issue: AZ-12 makes a replayed Authorize answer with the stored result, and core's grant predicate — a 2xx whose resulting state still holds a reservation — matches that answer too. So a lost response, which is the exact case idempotency exists for, must not produce a 503 on the retry.

- `replay, err := h.store.Authorize(ctx, cmd)`: The same operation again — a transport retry after a lost response.
- `requireCode(t, replay, 200, billingcontract.CodeStoredResult)`: AZ-12: the retry is answered from the row that already exists and writes nothing new. What this pins is that the ANSWER is the same grant, in the same currency, for the same live hold — and that its state still HOLDS a reservation, which is precisely the predicate core uses to decide an answer is a grant it may dispatch against.

### `TestResolvedAuthorizationReportsNoLiveHold`

TestResolvedAuthorizationReportsNoLiveHold pins the other direction of the same field: `reserved` is the LIVE hold, so a captured authorization reports zero.

It matters because the replay fix re-derives the figure from the allocations: a version that summed every allocation, released or not, would report a resolved row as still holding money.

### `TestResolveAnswersNoLiveHold`

TestResolveAnswersNoLiveHold pins the SAME field on the operation that RELEASES the hold, which is where re-deriving it naively went wrong.

The truthful-state answer is built from the PRE-operation row — the row as it was when the transaction opened — so an accepted Resolve still sees its allocations at that point. Reporting them would answer `state: CAPTURED` alongside a live reservation the same transaction has just released, a response contradicting the wallet returned with it. The guard is on the RESULTING state: only ACTIVE and STRANDED still hold anything.

- `h.authorize(t, subject, "ce-live-strand", "9")`: A STRANDED hold, by contrast, IS still standing (AZ-1: stranded is ACTIVE with an alarm attached), so the answer must keep reporting it.
- `refused := h.cancel(t, "ce-live-strand")`: And a REFUSED operation leaves the row exactly as it was (AZ-6b), so the live hold it still carries must still be reported.

## discovery_test.go

### `TestDisputeDiscoveryWatermarkRoundTrips`

TestDisputeDiscoveryWatermarkRoundTrips pins the store half of dispute discovery: one row per provider, absent until the first pass writes it, and the window's CHECK refused with a message.

- `stale := wm`: A STALE write — an overlapping pass or a retry carrying an earlier watermark — never moves it backwards.

### `TestBindParkedProviderCustomerOnlyMovesAParkedRow`

TestBindParkedProviderCustomerOnlyMovesAParkedRow pins the operator verb: a parked row binds and audits in one transaction; anything else refuses.

- `if err := h.store.BindParkedProviderCustomer(ctx, cmd); billing.AsProtocolError(err) == nil ||`: No row at all: refused, nothing written.
- `` if _, err := pool.Exec(ctx, fmt.Sprintf(`INSERT INTO %q.wallet_provider_customers ``: A creating row: refused (it recovers on the next purchase).
- `cmd.CustomerID = "cus_other"`: Bound is write-once: a second bind is refused.
- `if got := h.wallet(t, subject); got.StripeCustomerID != "" {`: The Stripe mirror column is untouched by an Airwallex bind.

## examples_test.go

The ADR-0003 §8 worked examples, as integration fixtures.

The ADR works all five out with numbers because "an equation that has never been evaluated is a hypothesis". These tests evaluate them against the real schema, transition by transition, asserting the SAME table the ADR prints — including its LG-1 column, which assertBalances re-derives from the rows.

### `TestExample1PartialSpendChargeback`

TestExample1PartialSpendChargeback: dep-1 principal 100, of which 30 was spent, then the whole 100 is charged back.

The point is LG-12's scoping: the chargeback first revokes the deposit's OWN unspent 70, and only the already-spent 30 becomes debt. A reversal that swept any available lot would destroy the provenance a won dispute needs.

- `w := h.wallet(t, subject)`: Plan §4.7: a dispute freezes the wallet — paid AND free traffic blocked.

### `TestExample2DepositAfterDebt`

TestExample2DepositAfterDebt continues example 1: dep-2 principal 50 arrives against 30 of debt, so r = 30 and g = 20.

The ADR is explicit that this writes TWO effects, not one, so the ledger itself records that 30 of this deposit went to debt (LG-9) — and that the deposit is PERMANENTLY refund-ineligible afterwards (LG-23).

- `if n := h.countEffects(t, "debt_repayment", "dep-2"); n != 1 {`: LG-9: two effects, both keyed on the deposit id.
- `lots := h.grantByKind(t, subject, billing.GrantPurchased)`: LG-22 R8 / LG-23: the deposit is refund-ineligible even though the lot it created is entirely unspent and inside its window. Part of that money was consumed the instant it landed — it discharged an obligation.
- `if w := h.wallet(t, subject); w.PurchasedPrincipal != money.MustParse("150").String() {`: purchased_principal counts the WHOLE principal, including the part that discharged the obligation: 100 + 50.

### `TestDebtOnlyDepositReplayDoesNotMintCredit`

TestDebtOnlyDepositReplayDoesNotMintCredit is the regression test for a free-money bug that per-effect idempotency could not see.

Take principal P into a wallet owing exactly D = P. The first delivery splits to (repaid P, spendable 0) and — because LG-9 omits a zero leg — writes ONLY the `debt_repayment` effect, clearing the debt. The identical retry then re-reads the debt as ZERO, splits to (repaid 0, spendable P), finds no `deposit_credit` effect for the deposit (the first delivery never wrote one), inserts one, and mints a grant lot for P. The customer gets P for free, and LG-1 holds at every step so nothing downstream notices.

The fix is to decide idempotency on the DEPOSIT, from the ledger, before the split is recomputed from a debt figure that has since moved.

- `h.deposit(t, subject, "dep-1", "100", nil)`: Manufacture debt of exactly 100: a 100 deposit, all of it spent, then charged back in full.
- `h.assertBalances(t, subject, "0", "0", "0", "0")`: The whole point: no lot, no second credit, nothing moved.

### `TestCompensationIsBoundToItsOwnWallet`

TestCompensationIsBoundToItsOwnWallet is the regression test for the other critical: a dispute id is an idempotency key, never an authorization.

Before the fix, every query in the compensation path filtered on the dispute id alone, so a command naming subject B with subject A's dispute id reconstructed A's provenance and restored A's value into B — and the resulting transaction could still satisfy LG-1 on B, so no invariant check would have caught it.

- `h.deposit(t, victim, "dep-1", "100", nil)`: The dispute belongs to `victim`.
- `_, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{`: Compensating it against a DIFFERENT subject must be refused outright.
- `if _, err := h.store.CompensateReversal(context.Background(), CompensateReversalCommand{`: And the rightful owner can still compensate it.

### `TestReversalDoesNotRevokeARestitutionLot`

TestReversalDoesNotRevokeARestitutionLot is the regression test for the LG-12 over-match.

A restitution grant records the REPAYING DEPOSIT in its provenance, because LG-13c makes that triple mandatory. Matching a reversal's scope on the deposit id ALONE therefore swept the restitution lot into a later reversal of that deposit — revoking money handed back for a different dispute, violating LG-I8, and producing the wrong revocation/debt split.

- `h.deposit(t, subject, "dep-1", "100", nil)`: dsp-1 on dep-1 creates debt; dep-2 repays it; winning dsp-1 hands the repaid money back as a restitution lot that NAMES dep-2.
- `if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{`: Now charge dep-2 back. LG-12 scopes the revocation to dep-2's OWN lot; the restitution lot merely mentions dep-2 and must be untouched.

### `TestReversalReplayWithADifferentIncurredAtIsRefused`

TestReversalReplayWithADifferentIncurredAtIsRefused pins that `incurred_at` is part of what makes two reversals "the same".

It is what LG-11a orders repayment by, so it decides which obligation the next deposit pays off first. A retry that changes it is asserting a different position in the repayment queue for the same obligation — a divergent intent, which LG-7 refuses rather than absorbing as a replay.

- `if err := apply(fixedNow); err != nil {`: The identical retry is a replay.
- `err := apply(fixedNow.Add(48 * time.Hour))`: A different incurred_at is not.

### `TestExample3aDisputeWonBeforeRepayment`

TestExample3aDisputeWonBeforeRepayment: from example 1's end state, the dispute is won with nothing yet repaid.

The net position must land exactly where T2 of example 1 left it — 100 purchased, 30 spent, 70 spendable — so the reversal round trip leaves no residue.

### `TestExample3bDisputeWonAfterRepayment`

TestExample3bDisputeWonAfterRepayment is the case the ADR calls out as the one a naive implementation gets wrong.

Naively "reversing the debt increase" would set outstanding_debt = -30, violating LG-5, and the 30 the customer actually paid would VANISH. LG-13 instead reduces the debt only by the still-outstanding portion (here zero) and hands the repaid 30 back as a spendable restitution grant.

Independent check from the ADR: the customer paid in 100 (dep-1, restored to us by the won dispute) + 50 (dep-2) = 150, and spent 30. They should hold 120.

- `restitutions := h.grantByKind(t, subject, billing.GrantDebtRepaymentRestoration)`: LG-13a: the restitution inherits the REPAYING DEPOSIT's snapshotted term, exactly, because it is in the future. LG-13c: the provenance triple is mandatory. LG-13/LG-28d: it is never refundable.

### `TestRestitutionWithAnElapsedTermIsExtended`

TestRestitutionWithAnElapsedTermIsExtended is LG-13a's third case and LG-13d.

Handing back money that is already expired is not restitution. The replacement lifetime must be POSITIVE and the extension must be recorded: a zero lifetime yields a grant expiring at `now + 0`, i.e. credit the customer cannot spend, while the ledger identity holds perfectly and nothing downstream notices.

### `TestCompensationIsIdempotent`

TestCompensationIsIdempotent pins the effect key ('reversal_compensation', dispute_id).

### `TestExample5DownwardCorrectionRestoresTheOriginalLots`

TestExample5DownwardCorrectionRestoresTheOriginalLots is the ADR's example 5, end to end through the late-evidence path.

Independent check from the ADR: 140 paid in, true cost 35, so 105 remains — and g6 is restored to exactly its original 100, because the correction put the money back where it came from rather than into a fresh lot.

- `earlier := fixedNow.Add(24 * time.Hour)`: g5 has the EARLIER expiry, so LG-10 allocates it first.
- `res := h.authorize(t, subject, "ce-9", "60")`: T1 — authorize 60: hold 40 from g5 + 20 from g6. `available` drops from 140 to 80 while `ledger_balance` stays 140: a hold is not a debit.
- `h.resolve(t, "ce-9", captureEnvelope("ex-9", "55", "60", 1))`: T2 — capture 55: allocate 40 from g5 and 15 from g6, release the residual 5.
- `out, err := h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{`: T3 — late downward evidence: the true rated cost was 35, so the customer is owed 20.
- `for _, lot := range h.grantByKind(t, subject, billing.GrantPurchased) {`: LG-18: the money went back where it came from. g6 is restored to exactly its original 100.
- `if lots := h.grantByKind(t, subject, billing.GrantCorrectionCredit); len(lots) != 0 {`: No lot was created: the correction restored the originals rather than silently extending expiry and changing spend priority.

### `TestLateEvidenceOnACappedSettlement`

TestLateEvidenceOnACappedSettlement walks AT-37h's own worked cases, which are the ones AT-37a exists for: direction is measured against the settled RATED amount, not the settled charge.

Baseline: rated 80 against a ceiling of 60, so the charge is 60 and 20 is booked as loss. A revision to 70 is genuinely DOWNWARD — the platform's loss shrank from 20 to 10 — but a charge comparison reads 70 > 60 as upward and books a fictional new loss.

- `if !res.Obligations.TripOverageBreaker {`: AZ-29/AT-28f: a rated cost above the ceiling is a real mispricing, so the breaker trip is owed even though the capture itself is well-formed.
- `out, err := h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{`: Revision to 70: ReduceBookedLoss 10, no customer credit. AT-37e discharges the reduction as an append-only linked fact, never by revising the original loss record — that figure was correct for the evidence available then.
- `h.assertBalances(t, subject, "140", "140", "0", "0")`: No money moved: this revision only shrank the platform's recorded loss.
- `out, err = h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{`: Revision to 45: ReduceBookedLoss 20 AND IssueCustomerCredit 15 together — AT-37k's exclusivity is between the two LOSS obligations, not between an obligation and the rest of the record.
- `if out.Result.Obligations.ReduceBookedLoss != money.MustParse("10") {`: The cumulative loss is now zero, so the reduction is measured against the 10 that stood after the previous revision, not against the original 20.
- `out, err = h.store.ApplyLateEvidence(context.Background(), billing.LateEvidenceCommand{`: A later UPWARD revision must not claw the credit back (AT-37c).
- `if out.Result.Obligations.RecordRealizedLoss != money.MustParse("25") {`: The platform absorbs the whole difference from the reduced net payment.

### `TestLateEvidenceReplayChangesNothing`

TestLateEvidenceReplayChangesNothing is AT-37j rule 1, and the failure it closes is specific: re-assigning the cumulative totals from a stored result makes the sequence ev1 -> ev2 -> replay(ev1) REWIND the booked loss from ev2's figure back to ev1's, un-booking real platform loss with no ReduceBookedLoss effect to account for it and no error raised.

### `TestLateEvidenceDivergentUnderAReusedKeyIsRefused`

TestLateEvidenceDivergentUnderAReusedKeyIsRefused is AT-37g: a reused idempotency key carrying a new intent is never a retry, and silently overwriting would replace one financial correction with another.

### `TestLateEvidenceIsRefusedWithoutASettledCapture`

TestLateEvidenceIsRefusedWithoutASettledCapture pins the scope of AT-37: late evidence revises a SETTLED figure. After an audited RELEASE the difference is platform loss recorded on the attempt, not a customer-facing correction, so there is no baseline to correct against and the submission is refused rather than invented.

### `TestEquationsHoldUnderConcurrentOperations`

TestEquationsHoldUnderConcurrentOperations is the §5 B2 gate's property test.

Many goroutines drive a randomised mix of the typed operations against one wallet — deposits, authorizations, captures, releases, cancels, strands and expiries — and the invariants are re-derived FROM THE ROWS afterwards. The point is not that any individual operation succeeds (many legitimately refuse with 402 or a protocol conflict) but that no interleaving can leave the wallet in a state its own history does not support.

- `_, _ = h.store.CreditDeposit(ctx, CreditDepositCommand{`: A deposit. Each is uniquely keyed, so none is a replay.
- `res, err := h.store.Authorize(ctx, billing.AuthorizeCommand{`: Authorize then capture part of it.
- `if rng.Intn(2) == 0 {`: Authorize then cancel — and sometimes cancel FIRST, which exercises the tombstone path under contention.
- `res, err := h.store.Authorize(ctx, billing.AuthorizeCommand{`: Authorize then strand, leaving the hold outstanding — the state a naive `reserved` computation forgets about.
- `h.assertInvariants(t, subject)`: The whole point: every equation holds, re-derived from the rows.
- `w := h.wallet(t, subject)`: And the wallet must have actually done something, or the property test is asserting invariants over an untouched wallet.

## freezeepoch_test.go

### `TestFreezeEpochBumpsOnEveryTransitionAZ34`

TestFreezeEpochBumpsOnEveryTransitionAZ34 is the AZ-34 obligation the status lease rests on.

The epoch is what invalidates every outstanding lease WITHOUT billing having to reach the replicas holding them, so it has to move on all three transitions the rule names. The DEBT crossings are the half that was missing: with only the freeze bumps, an org that fell into debt kept being served free traffic for a whole lease lifetime and the core replica holding the OK lease never learned that anything had changed.

- `if _, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{`: INTO DEBT. The reversal is an EXTERNAL REFUND rather than a dispute, so it does not freeze — which is what isolates the debt crossing from the freeze bump that would otherwise explain the movement.
- `h.deposit(t, subject, "dep-az34-repay", "40", nil)`: OUT OF DEBT. The crossing back is a transition too: a lease issued while the subject owed money says IN_DEBT, and leaving it valid keeps refusing free traffic for an org that has paid.
- `if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{`: FREEZE and UNFREEZE, the two that were already implemented — asserted here so the three transitions are pinned by one test and cannot drift apart.

### `TestFreezeEpochDoesNotMoveWithoutACrossing`

TestFreezeEpochDoesNotMoveWithoutACrossing pins the other half of AZ-34: the counter is bumped by TRANSITIONS, not by activity.

A monotone counter that moves on every write is not a lease invalidator, it is a version column — every outstanding lease would be stale the moment any unrelated money moved, and core would refuse free traffic continuously for a busy org.

- `h.deposit(t, subject, "dep-nocross-2", "25", nil)`: Two ordinary movements, neither of which crosses the boundary: a second deposit and a hold.

## harness_test.go

### `testDBEnv`

testDBEnv is the DSN a DB-backed test needs. Unset skips, so `go test ./...` needs no infrastructure — the same contract auth's migration tests use.

### `fixedNow`

fixedNow pins the clock. Money code that reads time.Now() directly cannot be tested for a replay horizon at all, so the store takes an injected clock and every test uses this instant.

### `harness`

harness is one throwaway schema plus a store pointed at it.

### `harness.subject`

subject provisions a wallet and returns its billing subject id. Each harness gets a distinct id per call so one test can hold several wallets.

### `harness.deposit`

deposit credits a principal, which is how every test gets spendable money.

### `harness.assertInvariants`

assertInvariants runs the re-derived-from-rows check. It is called after every interesting transition in these tests, because LG-1 holding at the END of a sequence is much weaker than it holding after each step.

### `harness.assertBalances`

assertBalances asserts the four figures the credits surface exposes, so a worked example can be transcribed straight from the ADR's table.

### `captureEnvelope`

capture builds a well-formed CAPTURE envelope for `charge` against `ceiling`, with the rated cost equal to the charge — i.e. the ordinary under-ceiling settlement, where AT-28d requires customer_charge == min(rated, ceiling).

- `OccurredAt: fixedNow,`: AT-19c: the envelope carries its own timestamp, and AT-19a makes it immutable, so billing cannot substitute a receipt-time one.

### `releaseEnvelope`

releaseEnvelope builds the audited evidence-free RELEASE of AZ-25: loss_kind EXPOSURE_ONLY with exposure_bound equal to the ceiling, and the bound explicitly NOT recorded as realized loss.

### `harness.rawPool`

rawPool opens a second pool for the assertions that have to read rows the store deliberately does not expose (effect counts, allocation rows).

## inboxbacklog_test.go

### `TestInboxBacklogCountsPastAPage`

- `for limit, want := range map[int]int{0: 100, 505: 505, 5000: rows + 1} {`: The listing serves the page it was asked for, up to its bound.

## lapsed_test.go

### `harness.storeAt`

storeAt is a second store over the same schema whose clock reads `now`.

### `TestLapsedCreditIsNotAvailable`

Every surface reports what admission would actually spend: a lapsed lot stays in the ledger balance, out of `available`, and is never subtracted twice while a hold names part of it.

- `later := h.storeAt(t, soon)`: At the exact instant of expiry admission already refuses the lot.
- `issued, err := authorize("ce-fits", "3")`: The wallet an operation returns carries the same figure, whether or not the operation wrote anything.

### `TestExpireGrantRefusesALotThatHasNotLapsed`

- `_, err := h.store.ExpireGrant(context.Background(), billing.ExpireGrantCommand{`: The command claims a time at which the lot would have lapsed; the store's own clock decides.

### `TestListLapsedGrantsLeavesOutWhatAnExpiryWouldDefer`

- `totals, err := h.store.LapsedCreditTotals(ctx, at)`: The gauge still counts the deferred ones: they are lapsed and on the books.
- `_, err = h.store.ExpireGrant(ctx, billing.ExpireGrantCommand{`: A freeze that lands after the list was read still defers the write.

## opsreport_test.go

### `TestOpsReport_AgainstTheRealSchema`

TestOpsReport_AgainstTheRealSchema runs every operator read against a freshly migrated schema, so the SQL is checked against the columns as they are rather than as remembered. Skips without TOKEVO_BILLING_TEST_DB_DSN, like every DB-backed ledger test.

- `rep, err := h.store.OpsReport(ctx, fixedNow.Add(-30*24*time.Hour))`: An empty book still answers, with the seeded launch schedule active.
- `subject := h.subject(t, 1)`: One credited deposit gives one wallet in one state, one status row and one day in the series. CreditDeposit is the LEDGER half (a grant); the deposits table is the PURCHASE record the Stripe flow writes, so the purchase row is seeded here the way purchases.go writes it, against the wallet and the grant the credit produced.
- `if wild, err := h.store.ListWalletsForOps(ctx, billing.WalletListQuery{Search: "%"}); err != nil || len(wil...`: A literal search: "%" matches nothing rather than everything, and an oversized limit is clamped to the ceiling rather than the default.

## paymentmethods_test.go

### `TestUpsertPaymentMethodReportsInsertedFromTheStatementItself`

TestUpsertPaymentMethodReportsInsertedFromTheStatementItself pins the `RETURNING (xmax = 0)` answer directly. It was previously exercised only through the deposits package's list-before-webhook test, which proves the default-card rule and not the boolean. The boolean is what the service uses to tell "a new card was attached" from "a known card was refreshed", so it gets a test of its own: true on the first insert, false on a conflicting upsert of the same provider id, and the refresh actually lands — including in the same clock instant, which is exactly the case an attached_at-based inference got wrong.

- `card.Last4, card.ExpYear = "4243", 2031`: The same provider id, same instant, fresher details: an UPDATE, and the statement says so.
- `third, inserted, err := h.store.UpsertPaymentMethod(ctx, billing.UpsertPaymentMethodCommand{`: A DIFFERENT provider id on the same wallet is an insert again, and with a default already present it is not promoted.
- `other := h.subject(t, 2)`: The same provider id from ANOTHER wallet is refused, not re-pointed.

## protocol_test.go

### `TestConcurrentProvisioningYieldsOneWallet`

TestConcurrentProvisioningYieldsOneWallet is the §5 B2 gate item "1 wallet under race".

The get-or-create is INSERT … ON CONFLICT DO NOTHING then SELECT, rather than SELECT-then-INSERT: the latter has a window in which two callers both miss and both insert, and only one of them gets an error to interpret. Here every caller must observe the same wallet id and exactly one must report having created it.

### `TestAuthorizeThenCapture`

TestAuthorizeThenCapture is the happy path, asserted at every step.

The step that matters most is T1: authorizing moves `reserved` but writes NO ledger effect and leaves `ledger_balance` untouched. A hold is not a debit (LG-3), and an implementation that debited on authorize would look correct on the final balance while over-charging every released request.

- `h.assertBalances(t, subject, "45", "45", "0", "0")`: The residual 5 of the hold is released in the SAME transaction (AZ-4).

### `TestCaptureExceedingTheCeilingIsRefused`

TestCaptureExceedingTheCeilingIsRefused is the §5 gate item "capture > authorized → 409", asserted end to end: the refusal must leave the row ACTIVE and move nothing.

- `if !res.Obligations.TripOverageBreaker {`: AZ-29a: the breaker trip comes back as data. A rated cost above the ceiling is a real mispricing whether or not the record was well-formed.

### `TestARefusalDoesNotBumpTheWalletVersion`

TestARefusalDoesNotBumpTheWalletVersion is AZ-6b at the level the rule is easiest to violate by accident.

Every protocol refusal reaches the wallet flush, because the transaction commits deliberately (AZ-22d needs the fence advance to be durable). An unconditional UPDATE there would bump `version` on each one — and `version` is the optimistic-concurrency token published on GET /v1/billing/credits, so one that advances when nothing changed is a token that lies.

- `res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{`: A divergent authorize retry: refused, and must move nothing at all.
- `if _, err := h.store.Resolve(context.Background(), billing.ResolveCommand{`: A capture over the ceiling: also refused, also inert — and this one goes through the fenced path, so the fence MUST still advance while the wallet does not.

### `TestReplayIsANoOp`

TestReplayIsANoOp is the §5 gate item "replay no-op", for every operation that has a stored terminal result.

- `h.authorize(t, subject, "ce-1", "60")`: A duplicate Authorize with an equal core returns the stored result and holds ONCE.
- `env := captureEnvelope("ex-1", "55", "60", 1)`: A duplicate Capture charges ONCE.
- `h.cancel(t, "ce-tomb")`: A duplicate Cancel over a tombstone likewise.

### `TestSemanticMismatchIsRefused`

TestSemanticMismatchIsRefused is the §5 gate item "semantic-mismatch 409".

- `res, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{`: A different ceiling under the same key is a different authorization.
- `h.resolve(t, "ce-1", captureEnvelope("ex-1", "55", "60", 1))`: And a capture asserting a different amount under a settled key.

### `TestAuthorizeCancelReordering`

TestAuthorizeCancelReordering is the §5 gate item "authorize/cancel reordering incl. tombstones", walking ADR-0001 §11 rows 4, 5, 6 and 7.

- `h.authorize(t, subject, "ce-a", "10")`: Row 4: A then X. The hold is freed and no effect is written.
- `requireCode(t, h.cancel(t, "ce-b"), 200, billingcontract.CodeCancelledTombstone)`: Row 5: X then A (REORDERED). The cancel creates a tombstone, and the delayed authorize is refused rather than resurrecting the row — this is what makes cancel a COMPLETE compensation.
- `auth, err := h.store.ReadAuthorization(context.Background(), "ce-b")`: The tombstone must be exactly ONE row, in terminal CANCELLED, with no wallet and no allocations (AZ-I4).
- `h.authorize(t, subject, "ce-c", "10")`: Row 7: A, X, A'. The second authorize is still refused.

### `TestStrandResolution`

TestStrandResolution walks ADR-0001 §11 rows 18-21: a stranded hold RETAINS its reservation, refuses a Cancel (AZ-9), and resolves identically to an ACTIVE one (AT-32a).

- `h.authorize(t, subject, "ce-1", "60")`: Row 18: A, S. The hold stays.
- `res, err := h.store.Cancel(context.Background(), billing.CancelCommand{`: Row 19: A, S, X. Cancel is refused; the hold is STILL held.
- `requireCode(t, h.resolve(t, "ce-1", captureEnvelope("ex-1", "30", "60", 1)), 200, billingcontract.CodeCaptu...`: Row 20: A, S, C. The evidenced amount is captured.
- `h.authorize(t, subject, "ce-2", "20")`: Row 21: A, S, R — the audited evidence-free release of AZ-25. No charge, and the exposure bound is recorded WITHOUT being booked as realized loss.

### `TestFencedOutResolutionIsRefusedAndTheFenceAdvances`

TestFencedOutResolutionIsRefusedAndTheFenceAdvances is AZ-22/AZ-22d against the database, including the durability of the counter across the terminal transition (AZ-22b).

- `rel := releaseEnvelope("ex-1", "60", 9)`: Fence 9 releases and is REFUSED on state grounds — but the counter must still advance, because a higher fence is proof a later finalizer generation existed.
- `mid := captureEnvelope("ex-1", "10", "60", 7)`: Fence 7 now arrives: it must be refused ON FENCE GROUNDS so the alert names the split-brain rather than an ordinary duplicate.

### `TestOutsideReplayHorizonRefusesCreationOnly`

TestOutsideReplayHorizonRefusesCreationOnly is AZ-18/AZ-19 against the database, including the disaster-replay exemption that would otherwise 410 on operations that already settled.

- `h.authorize(t, subject, "ce-1", "60")`: A settled row answers with its stored result whatever the epoch.

### `TestAuthorizeRefusesOnDebtAndOnFreeze`

TestAuthorizeRefusesOnDebtAndOnFreeze pins the two AZ-30 refusals that are easy to conflate. Debt is a CONFIRMED insufficiency and answers 402; a freeze is a 403-class response; neither is a 503.

- `if _, err := h.store.ApplyReversal(context.Background(), billing.ReversalCommand{`: A chargeback for more than the deposit's remaining value creates debt and freezes the wallet.
- `if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{`: Unfreeze and the debt refusal takes over — 402, because funding fixes it.

  It takes a FORCE, and that is B4a's freeze-hold model showing through: the wallet is held by the dispute's own hold, so a plain manual unfreeze releases the operator's hold (there is none) and correctly leaves the dispute's in place. Clearing somebody else's hold is an audited override and needs an actor — which is the whole point of the change, since B2's version let any unfreeze clear a chargeback's freeze as a side effect.

### `TestAuthorizeRefusesANonActiveSubject`

TestAuthorizeRefusesANonActiveSubject pins A0 §1.3's admission column, which is a STRONGER refusal than a freeze or a debt: a merged-away subject's balance has already moved to the surviving one, so admitting against it would let the same money be spent twice, and a deleted subject's residual is being routed through an audited write-off. A frozen or indebted wallet is still a live payer.

- `mergedInto := "NULL"`: BS-9: a MERGED_AWAY subject MUST name where its value went, and only a merged-away one may name a target — so the fixture has to supply one.

### `TestInsufficientCreditIs402NotAPartialHold`

TestInsufficientCreditIs402NotAPartialHold pins that a ceiling the wallet cannot cover is REFUSED rather than partially held. A hold for less than the requested ceiling is an authorization for an amount nobody asked for.

### `TestConcurrentAuthorizationsCannotOverCommit`

TestConcurrentAuthorizationsCannotOverCommit is the concurrency half of the §5 gate: two racing authorizations against one wallet must not both be issued against the same money, and LG-I3 (reserved \<= Σ grant_remaining) must hold throughout.

- `granted := make([]bool, racers)`: Each racer wants 10; only ten can be satisfied.
- `pe := billing.AsProtocolError(err)`: The only legitimate refusal is confirmed insufficiency.

### `TestExpiryDoesNotForgiveDebt`

TestExpiryDoesNotForgiveDebt is LG-15, which is what stops "let the credit lapse" from becoming a debt-avoidance strategy.

- `h.deposit(t, subject, "dep-0", "100", nil)`: ADR-0003 example 4's shape: dep-0 principal 100 with 30 spent, plus an untouched dep-3 of 25 that will expire. Charging dep-0 back for its full 100 revokes its remaining 70 and turns the already-spent 30 into debt.

### `TestExpiryIsIdempotent`

TestExpiryIsIdempotent pins the effect key ('expiry_debit', grant_id).

### `TestExpiryRefusesALotWithLiveHolds`

TestExpiryRefusesALotWithLiveHolds pins the interaction the ADR leaves to implementation: releasing a hold against an expired lot would drive the lot negative, which LG-2 forbids outright.

### `TestAllocationOrderIsDeterministicAgainstTheDatabase`

TestAllocationOrderIsDeterministicAgainstTheDatabase is the §5 gate item "allocation-order determinism", against real rows rather than in-memory ones.

Two lots are created with an identical spend_priority and an identical expires_at, so only created_at and grant_id can break the tie. Every authorization against that wallet must produce the same plan, whatever order Postgres happens to return the rows in.

- `res := h.authorize(t, subject, "ce-"+itoa(round), "3")`: Authorize, record the plan, then CANCEL — so every round starts from the identical wallet state and any difference in the plan can only come from the ordering itself (LG-I13). Leaving the hold in place between rounds would legitimately change the plan and prove nothing.

### `TestGrantCreationIsIdempotentOnSourceKey`

TestGrantCreationIsIdempotentOnSourceKey pins that two different lots under one natural key is two different financial facts, and is refused.

### `TestGrantReplayComparesTheWholeSpecification`

TestGrantReplayComparesTheWholeSpecification pins LG-7 over the lot's FULL immutable core, not a subset of it.

The replay branch compared kind, original and wallet, then returned the stored lot. Everything else it committed to was invisible: a retry under the same source_key with a DIFFERENT expiry was answered "already applied", and the caller had no way to learn that materially different credit exists under its key. A different `expires_at` is a different amount of USABLE money — LG-13a and LG-14 exist entirely because handing back already-expired credit is not restitution — and a different `spend_priority` changes which lot LG-10 spends first. "Equal returns the stored result, unequal is a conflict" only means something if the compared core covers what the operation commits to.

- `lots, err := h.store.ListGrants(context.Background(), subject)`: The load-bearing half: every refusal left the STORED lot exactly as it was. A conflict that mutated the terms it refused would be worse than the bug it replaces.

### `TestGrantReplayComparesAtStoredFidelity`

TestGrantReplayComparesAtStoredFidelity is the other half of the widened replay comparison: it must not manufacture conflicts on a legitimate retry.

A comparison that is stricter than the storage is not a stricter check, it is a false-409 generator — and a false 409 on a real replay is a worse production outcome than the silent acceptance it replaced, because the caller has no way to make progress. Two shapes are pinned:

- TIMESTAMP PRECISION. `timestamptz` keeps microseconds. A caller whose ExpiresAt carries sub-microsecond digits has them rounded away on the way in, so a byte-identical retry would compare the rounded stored value against its own unrounded assertion and be refused.
- PROVENANCE NUMERICS. Round-tripping jsonb through Go's `any` decodes every JSON number to float64, so integers past 2^53 collapse onto their neighbours — turning an LG-7 conflict into a false REPLAY, the worse direction. The comparison is therefore made by Postgres, as `jsonb = jsonb`.

- `subMicro := time.Date(2026, 9, 1, 12, 0, 0, 123456500, time.UTC)`: 500 nanoseconds past a microsecond boundary: not representable in timestamptz, so the database rounds it.
- `shifted := subMicro.Add(time.Millisecond)`: A real difference at microsecond resolution is still a conflict, so the rounding has not simply blinded the check.
- `provCmd := billing.CreateGrantCommand{`: Provenance numerics: two integers that are adjacent past 2^53 and collapse onto the same float64. They are DIFFERENT financial provenance and must conflict.
- `ordered := billing.CreateGrantCommand{`: Key ORDER is not a difference — jsonb normalises it — so an equal replay with a differently-ordered map must still be a replay.

### `TestGrantReplayComparesTheAggregateMovement`

TestGrantReplayComparesTheAggregateMovement pins CountsAsPurchasedPrincipal as part of the compared core.

It is not an LG-2 lot term — it moves the wallet's `purchased_principal` aggregate — but it is unambiguously part of what the operation asserts, and a flag that lives only on the REQUEST cannot be compared against anything. So a retry that flipped it was answered with the stored lot, and the caller was told an aggregate had moved when it had not. It is persisted on the lot now, which is what makes the comparison possible at all.

### `TestConcurrentGrantCreationUnderOneSourceKey`

TestConcurrentGrantCreationUnderOneSourceKey exercises the ON CONFLICT branch itself, which no SELECT-hit replay test can reach.

`credit_grants.source_key` is GLOBALLY unique but `withWallet` serialises on the WALLET, so two CreateGrant calls sharing a source_key across DIFFERENT subjects hold different locks and race freely. The old bare INSERT gave the loser a raw unique violation, and that constraint was absent from translateCommitError's rule table — so it surfaced as an opaque ErrInternal. A 500 is the one answer a caller retries forever, and the truth is either an idempotent replay or an LG-7 conflict, neither of which is an internal error.

Both arms are asserted:

- SAME wallet, N racers, one command: exactly one lot and one effect exist, every racer sees the same grant id, and nobody gets a 500.
- DIFFERENT wallets, one source_key: one wins, the other is refused 409 grant_semantics_conflict rather than 500.

- `other := h.subject(t, 65)`: The cross-wallet race, which is the one withWallet does NOT serialise. Whichever side commits first, the other must be told 409 — never 500 and never a silent second lot.

### `TestExpiryDefersToARefundReservation`

TestExpiryDefersToARefundReservation pins that reserved value is neither revocable nor expirable, and — the load-bearing half — that the deferral is NOT RECORDED.

ExpireGrant checked activeHolds and stopped there, so it never saw `refund_reservation_state`. LG-25 marks a lot REFUND_PENDING under the wallet lock BEFORE Stripe is called, so its value is spoken for while the saga is in flight. Expiring it would leave the settling refund with nothing to debit — and because expiry is idempotent on the single key ('expiry_debit', grant_id), a partial expiry recorded against a reserved lot would BURN that key: the remainder could never expire once the reservation cleared, and the lot would sit lapsed-but-unexpired forever with LG-1 holding throughout.

- `setReservation := func(state, reservedRefunds string) {`: LG-25's lot-level lock. B4b drives this through the refund saga; here the state is set directly, because the point under test is ExpireGrant's reaction to it, not how it got there. `reserved_refunds` moves with it: LG-3 counts a refund reservation in `reserved`, and a lot marked REFUND_PENDING without the wallet total to match is a state the invariant checker rejects on its own — which would make this test pass or fail for the wrong reason.
- `if n := h.countEffects(t, "expiry_debit", grant.GrantID); n != 0 {`: THE ASSERTION THAT MATTERS: nothing was written under the idempotency key, so the next sweep simply retries. A deferral that recorded itself would make the lot permanently unexpirable.
- `setReservation("NONE", "0")`: Once the reservation clears, the FULL remainder expires in one shot.

### `TestStatusReadTakesNoRowLock`

TestStatusReadTakesNoRowLock pins that the plain GET status path does not serialise behind an in-flight money mutation on the same charge.

ReadAuthorization used to call the LOCKING readAuthorization, so every status poll queued on `FOR UPDATE` — the endpoint an operator or a coordinator hits precisely BECAUSE a settlement is in flight was the one that blocked on it.

- `pool := h.rawPool(t)`: Hold the row under FOR UPDATE, exactly as a resolution in flight would.
- `ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)`: The read must complete WHILE that lock is held. A short deadline is the whole test: with FOR UPDATE it blocks until the writer commits, so this would fail with a context deadline rather than a wrong value.

### `TestResolutionMustMatchTheAuthorizationsUnitAndPriceBook`

TestResolutionMustMatchTheAuthorizationsUnitAndPriceBook is the regression test for a capture in the wrong currency.

The projection validates the envelope against ITSELF — its money guard compares `customer_charge` to the ASSERTED `authorized_amount` — so nothing upstream compares the envelope to the authorization it claims to settle. An authorization for 60 USD at pricing-v1 was therefore settleable by an envelope asserting 60 EUR at pricing-v2: the amounts matched, and the customer would have been debited in the wrong unit at a price nobody authorized.

### `TestARefusedResolutionReturnsNoObligations`

TestARefusedResolutionReturnsNoObligations is the regression test for obligations leaking off a settlement that never committed.

The projection legitimately computes a breaker trip and a realized loss against the ASSERTED ceiling. If the stored-ceiling cross-check then refuses the envelope, returning those obligations would have booked a platform loss and invalidated a pricing version for money that never moved — and AT-28e makes an obligation something the caller MUST discharge, so it would have been acted on.

- `env := billing.Resolution{`: Asserts a ceiling of 20 with rated 25: internally coherent under AT-28d (charge = min(25,20) = 20, realized loss 5, breaker tripped), but the authorization's real ceiling is 10.

### `TestZeroChargeCaptureIsRefusedAndReleaseIsTheAnswer`

TestZeroChargeCaptureIsRefusedAndReleaseIsTheAnswer pins the resolution of a genuine specification conflict.

AZ-I2 makes CAPTURED and "exactly one primary charge effect" equivalent; LG-7a forbids a zero-amount effect. A free interaction IS lawful under AT-28d, so it needs a representation — and an earlier version chose CAPTURED-with-no-effect, narrowing AZ-I2 by comment. Code cannot do that. The canonical representation already exists: a RELEASE with a KNOWN rated cost of zero says exactly "the provider told us this cost nothing" and keeps AZ-I3's "zero charge effects" literally true.

- `free := billing.Resolution{`: The canonical form settles cleanly, charges nothing, and writes no effect.

### `TestOneChargeEffectPerChargeEvent`

TestOneChargeEffectPerChargeEvent pins AZ-I2 as a database guarantee.

UNIQUE (effect_type, source_id) does not deliver it: nothing forces a `spend_capture`'s source_id to equal the charge it links to, so two effects with different source ids could both point at one charge_event_id — each with its own lot allocation — and every wallet-level equation would still hold. That is a double charge the schema permitted.

### `TestAnEffectWithNoLotFailsClosed`

TestAnEffectWithNoLotFailsClosed pins the defence-in-depth guard on LG-20a.

The state it manufactures should be unreachable — a lot and its effect are written in one transaction — but if it ever occurs, the wrong recovery is to create a SECOND lot for an amount the ledger has already counted. LG-20a is what makes that wrong: a signed effect with no balancing lot mutation cannot satisfy LG-1, so the operation refuses and names the rule instead.

- `` if _, err := h.rawPool(t).Exec(context.Background(), ` ``: Plant a deposit_credit effect with no lot behind it. This is the only place in the suite that writes a financial row outside the typed operations, and it exists precisely to prove the guard.
- `lots, lerr := h.store.ListGrants(context.Background(), subject)`: And no second lot was created.

### `TestNonRefundableKindsRefuseARefundWindow`

TestNonRefundableKindsRefuseARefundWindow pins LG-13/LG-14/LG-28d at the write boundary: refusing it beats silently dropping it, which would leave the caller believing it had set a window that does not exist.

## revocation_test.go

### `TestLiveDelegationRevocationsReadsThroughPgx`

LiveDelegationRevocations is on the authentication path and its failure mode is a boot-time refusal: SnapshotRevocation's first load is synchronous and fatal, so a column name or type this query gets wrong takes the service down on deploy rather than failing a request.

SnapshotRevocation's own tests use a fake loader, and the migration test runs the same SQL text through database/sql. Neither exercises THIS function through pgx against the real schema — which is the only thing that catches a scan-target mismatch. Hence a DB-backed test.

- `got, err := h.store.LiveDelegationRevocations(ctx)`: Empty set on a fresh schema: no rows, and crucially no error. An error here is what refuses the boot.
- `if seen["expired-1"] {`: The filter is the reason the whole design works: an unbounded set could not be held in memory and refreshed every two seconds.

## status_test.go

The core-facing status read, against the real store

These tests exist against Postgres rather than a fake because every property under test is a property of the ROW: that the wallet and its lifecycle state come out of ONE snapshot, and that the projection over that snapshot passes the checks the peer will make on it. A fake store would assert only that this package's own structs are copied correctly.

The AZ-34 epoch transitions the lease rests on are pinned next door in freezeepoch_test.go, because they are a property of the wallet primitive rather than of this read.

### `TestReadSubjectStatusReadsWalletAndLifecycleTogether`

TestReadSubjectStatusReadsWalletAndLifecycleTogether pins the shape of the one-round-trip read: the wallet AND the A0 §1.3 lifecycle state, from one statement.

### `TestReadSubjectStatusRefusesAnUnprovisionedSubject`

TestReadSubjectStatusRefusesAnUnprovisionedSubject pins that a status read never provisions. Provisioning on read would turn a misrouted request into a payer, and the answer for a subject billing has never seen is "I cannot tell you", not "here is an empty wallet".

### `TestStatusSnapshotSeesTheFreezeAndItsEpochTogether`

TestStatusSnapshotSeesTheFreezeAndItsEpochTogether is the reason the read is one statement.

Two reads are two MVCC snapshots, and a freeze committing between them yields a lease that says OK while carrying the epoch bump that was supposed to invalidate it — AZ-34 defeated by a race rather than by a bug in the rule. One statement makes the pairing structural.

### `TestProjectedStatusIsAdmissibleByTheCoreSideChecks`

TestProjectedStatusIsAdmissibleByTheCoreSideChecks runs the projection over a real wallet and applies, verbatim, the checks core makes on the answer.

It is the contract test proper: every one of these is a refusal on the core side, so a projection that fails any of them is a deployment where the paid path 503s or the free path never admits — and neither failure is visible from this side without asserting the peer's rules here.

- `if !answer.Activation.ValidUntil.After(fixedNow) {`: r4-1: the expiry is authority-issued and must be usable when it arrives.
- `if answer.Activation.ValidUntil.Sub(fixedNow) <= time.Minute {`: The floor core's clock-skew allowance puts under the TTL. Core refuses an entry whose valid_until is inside its skew window, and its default is 1m.
- `if answer.LeaseNotAfter.After(answer.Activation.ValidUntil) {`: AZ-35, as core evaluates it: an ABSOLUTE comparison against the entry, and a span inside the configured ceiling.
- `if !answer.Lease.LeaseAdmits(fixedNow.Unix(), 0) {`: AZ-33: the lease must actually admit for a subject that is fine.
