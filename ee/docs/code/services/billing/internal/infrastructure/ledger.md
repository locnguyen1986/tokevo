# ee/services/billing/internal/infrastructure/ledger

## activation.go

The activation ops verb: one audited write of the per-wallet activation state.

### `Store.SetActivation`

SetActivation moves a wallet's activation state under the wallet lock, bumps the epoch so every cached copy is invalidated, and writes the audit row in the SAME transaction — the reasoning of the dispute sweep's audit applies: a state change with no record of who decided it is a state change nobody can explain.

The two-phase rule (billing.ActivationTransitionAllowed) is applied to the row read UNDER the lock, so two operators racing to ENFORCED cannot both pass it against a stale ENFORCING view.

- `effectiveAt := cmd.EffectiveAt`: AN OMITTED effective_at MEANS NOW. The column used to be written from the request verbatim, so an ENFORCING posted without a date stored NULL — and ActivationTransitionAllowed requires a non-nil, past effective_at before it lets ENFORCED through, so that wallet was stuck short of `force` with nothing in the runbook explaining why. A state change has a moment it took effect whether or not the operator typed one.

### `Store.SubjectIsPersonal`

SubjectIsPersonal answers the fee tier's question from the lifecycle projection. An unknown subject is `false` rather than an error: the tier is a pricing preference, and a subject billing has not been told about is priced against the `any` schedule exactly as it was before tiers existed.

## authorizations.go

### `advisoryLockNamespace`

advisoryLockNamespace scopes the per-charge advisory lock.

### `Store.withCharge`

withCharge is the transactional primitive for the authorization protocol.

Ordering is deliberate and uniform, because the two locks it takes are taken by every authorization operation and by nothing else:

1. `pg_advisory_xact_lock` on the charge_event_id. This is what serialises operations on a charge that has NO ROW YET — a row lock cannot, and without it two concurrent Cancels both find nothing and both try to insert the tombstone, so one of them gets a primary-key violation instead of the stored terminal result AZ-12 requires.
2. the wallet row `FOR UPDATE`, for the money. Skipped when there is no wallet in scope, which is exactly the tombstone case (AZ-I4: a tombstone never held allocations).

Taking them in this order in every path is what keeps the pair deadlock-free.

- `lockSubject := fallbackSubject`: The wallet to lock: the one the row already names, or — for a first Authorize — the one the command names. A refusal path may end up with no wallet at all, which is fine: it writes no money.
- `case lerr != nil:`: No wallet. Only lawful on a path that writes no money — a tombstone, or a refusal. fn decides; it is handed a nil wallet and appendEffect refuses outright if it is reached.

### `readAuthorization`

readAuthorization returns nil, nil when there is no row — the RowAbsent case the guards must be able to tell from an error.

It takes the ROW LOCK, and every caller of it is a money mutation that needs one: the §6a guards decide the transition from this row and then write the terminal state in the same transaction, so a concurrent resolution reading it unlocked would let two writers both observe ACTIVE and both settle. Callers that only want to LOOK at the row must use readAuthorizationUnlocked instead — the two paths are separate functions rather than a boolean parameter, so adding a caller cannot accidentally weaken the locking one.

### `readAuthorizationUnlocked`

readAuthorizationUnlocked is the read-only projection: the same row, the same allocations, no `FOR UPDATE`.

A status poll is a READ. Taking a row lock for one serialises every poll behind whatever money mutation currently holds the charge, so a client watching an in-flight settlement adds latency to the settlement it is watching — and a hot charge turns its own status endpoint into a queue. Nothing here decides anything: the value is rendered to JSON and returned, so the worst a concurrent commit can do is make the answer one transition stale, which is what "read-only truthful-state view" means. There is no TOCTOU to exploit because there is no second step; every operation that acts on an authorization re-reads it under `FOR UPDATE` inside its own transaction.

### `scanAuthorization`

- `return 0`: Never reachable for a numeric(24,12) column, and if it is, the row is corrupt. Zero would be a silent lie, so this is surfaced by the caller's own invariant checks instead.

### `txn.advanceFence`

advanceFence persists AZ-22d's rule: the highest-seen fence advances on EVERY fenced operation against an existing row, WHATEVER the outcome — including one refused by terminal-state precedence.

This is the difference between fencing that works and fencing that looks like it works. Fence 5 captures, fence 9 releases and is refused (already captured), fence 7 captures: without the advance, 7 still exceeds the recorded 5, passes fence precedence, and is answered on STATE grounds — so the split-brain that produced generations 7 and 9 is reported as an ordinary duplicate and the alert lands in the wrong place.

- `` if _, err := t.tx.Exec(ctx, ` ``: The predicate matters as much as the value. AZ-6b says a refusal leaves the row EXACTLY as it was, and AZ-22d carves out only the counter — so a refusal that advanced nothing must not touch `updated_at` either. The invalid-epoch carve-out relies on this: the projection leaves HighestFenceAfter unchanged there, and with the predicate that becomes a genuinely untouched row rather than one with a fresh timestamp.

### `resultFrom`

resultFrom builds the truthful-state answer for a verdict. Every response reports the ACTUAL stored state, which is not always the one the operation asked for: AZ-14 requires a money-equivalent terminal mismatch to answer 200 with the real state so the sender stops retrying.

- `res.Currency = existing.Currency`: The STORED currency, so every answer about an existing row is denominated. Core fails closed on a grant with no currency, and a stored result is a grant: AZ-12's whole point is that replaying an operation returns the same answer, so an answer missing the field the caller validates against would make the first Authorize succeed and its retry 503.
- `if state.HoldsReservation() {`: RESERVED IS RE-DERIVED FROM THE LIVE HOLD, and only where a hold survives the operation.

  `Reserved` used to be assigned only by insertAuthorization, so every answer about an EXISTING row reported a reservation of zero — including the `200 stored_result` that AZ-12 makes the correct answer to a replayed Authorize. Core validates that figure against the ceiling it asked for and refuses a non-positive one as a grant that bounds nothing (AZ-27), so the first Authorize granted a hold and its retry — the ordinary outcome of a lost response, which is the case idempotency exists for — was refused 503 with a paged protocol mismatch.

  THE GUARD IS ON THE RESULTING STATE, not on the existence of allocations, and the difference is the whole correctness of this field. `existing` is the PRE-operation row, read before the transaction releases anything, so an accepted Resolve or Cancel still shows its allocations here. Reporting them would answer `state: CAPTURED` alongside a live reservation that the same transaction has just released — a response contradicting the wallet it is returned with. HoldsReservation is true for exactly ACTIVE and STRANDED, which are exactly the states where the hold is still standing after this operation.

  An overflow is reported rather than swallowed: zero is the exact wrong answer, because it is the value core reads as "this grant bounds nothing" and it would be indistinguishable from an honest released hold.

### `Store.Authorize`

Authorize implements ADR-0001's Authorize.

AZ-3 requires the row and its grant allocations to be written in ONE transaction: a row in ACTIVE with no allocations, or allocations with no row, must not be observable. Both are written inside withCharge, so neither is.

A protocol REFUSAL is returned in the result (with its 4xx/410 status and code), not as an error, and the transaction still commits. That is what AZ-22d needs — a refused fenced operation must durably advance the highest-seen fence — and it is what makes AZ-6b's "a refusal MUST NOT mutate state" checkable: the only thing a refusal may write is that counter.

- `return billing.OperationResult{}, &billing.ProtocolError{`: AZ-27: Authorize MUST be given a BOUNDED max_amount. An unbounded or zero ceiling is not a small authorization, it is no risk bound at all.
- `if verdict.Refused() || existing != nil {`: A row that already exists has exactly two lawful Authorize outcomes — the stored result for an equal core, or a 409 for a divergent one — and neither writes anything. Authorize is unfenced (AZ-22c), so there is no counter to advance either.

### `Store.insertAuthorization`

insertAuthorization writes the ACTIVE row and its grant-allocated hold.

- `return billing.ErrUnavailable("no wallet is provisioned for this billing subject yet")`: No wallet for a subject billing has never provisioned. Fail closed with 503, never 402: AZ-31 forbids telling a caller to buy credits when the truth is that billing does not know the subject yet.
- `state, err := t.subjectState(ctx, t.wallet.OrgPublicID)`: A0 §1.3: a subject that is ARCHIVED, PENDING_DELETE, DELETED or MERGED_AWAY refuses NEW admissions while its balances stay readable.

  This is checked before the freeze and the debt because it is the strongest refusal: a merged-away subject's balance has already moved to the surviving one, so admitting against it would let the same money be spent twice, and a deleted subject's residual is being routed through an audited write-off. A wallet that is merely frozen or in debt is still a live payer.
- `return billing.ErrInsufficient("wallet has outstanding debt of " + t.wallet.OutstandingDebt.String())`: AZ-30: debt > 0 refuses BOTH paid and free admission, and it is a CONFIRMED insufficiency, so 402 is the accurate answer.
- `if t.dResAuth, err = money.Add(t.dResAuth, held); err != nil {`: A hold is not a debit (LG-3): it moves `reserved`, never `ledger_balance`.
- `out.Currency = cmd.Currency`: The grant is denominated. Core refuses a ceiling whose currency it cannot check against the one it asked for, because an amount without its currency bounds nothing this request can be compared against (AT-20, AT-28d).

### `txn.subjectState`

subjectState reads billing's own lifecycle projection for the subject.

A MISSING row fails CLOSED with a 503, it is not assumed ACTIVE. Treating an absent projection as admissible would authorize spending against a subject whose state billing does not know — and if that state was DELETED or MERGED_AWAY, the value has already been transferred or routed to a write-off, so the same money would be spent twice. BS-11/PP-2 both say unknown state is a refusal, and PP-2 fixes the status at 503 because it is a platform-side gap rather than a credit problem.

This is reachable only through direct SQL: every wallet is created either by ProvisionWallet or by the org.created handler, and both write the subject row in the same transaction (the FK on wallets.org_public_id now makes that structural).

### `txn.releaseHolds`

releaseHolds discharges every live hold of an authorization, optionally consuming part of it as settled spend first.

`spend` walks the STORED hold order (LG-18a's sibling rule for the spend side): the capture consumes the lots the hold named, in the order it named them, capped per lot at what was actually held. Recomputing the order from the wallet's current lots would let a capture debit a lot the hold never touched.

- `return nil, billing.ErrInvariant("AZ-I5",`: The charge exceeded the hold. AZ-I5 forbids it, and the DB CHECK would catch it, but naming the rule here makes the alert legible.

## autotopup.go

Auto top-up (plan P2): the policy reads and writes, the job's candidate scan and the per-attempt outcome. None of it moves money — the money moves through the ordinary deposit path — so none of it goes through the aggregate flush; but every write takes the wallet lock, because the job reads the policy under it and a policy changed between the read and the charge is a charge the customer did not ask for.

### `Store.ReadAutoTopup`

ReadAutoTopup is the GET.

### `Store.SetAutoTopup`

SetAutoTopup is the PUT. Enabling requires a default card (422) and resets the failure count and the disabled reason: the customer has acted, and the machine's earlier verdict is superseded by that action.

The policy write does NOT bump `version`: that token describes the wallet's money, and nothing about the money changed.

- `` w, err := scanWallet(t.tx.QueryRow(ctx, ` ``: A disable that carries no figures (nil above) KEEPS the stored ones, the way failures and the disabled reason are kept: a customer who switches the feature off and on again gets their rule back, not two empty fields and a GET that says 0.
- `err = s.withCardLockedWallet(ctx, cmd.SubjectID, set)`: ENABLING reads "is there a default card" and must not interleave with a card detach whose provider call is in flight, or it could arm a policy on the card being removed. The detach holds the card lock (not the wallet lock) across that call, so the enable takes it too.

### `Store.ListAutoTopupCandidates`

ListAutoTopupCandidates selects the wallets the job should top up NOW.

Every conjunct is a money-safety rule, and they are in the SQL so the job cannot skip one:

- enabled, with a default card to charge;
- available (LG-4) below the threshold. Lapsed credit does not count: a wallet holding only expired lots is refused at admission, which is exactly when the customer asked for a top-up;
- NOT FROZEN (freeze.go's "phase 2" note: the card most likely to be disputed is the one that just was);
- no outstanding debt — a deposit under debt repays the debt (LG-11), and a customer whose card is charged to settle a chargeback they did not ask us to settle files a complaint, not a thank-you;
- no nonterminal auto top-up deposit already in flight, so a slow provider is not a second charge;
- an ACTIVE subject (deposits admissible).

### `Store.RecordAutoTopupOutcome`

RecordAutoTopupOutcome records one attempt. A DECLINE increments the failure count and switches the policy off at MaxFailures with the decline code as the reason; a PERMANENT failure (the purchase path refused the stored amount before the provider was asked) switches it off on the spot; a success resets the count. A transport failure is not recorded here at all — it says nothing about the card.

- `if cmd.MaxFailures <= 0 {`: Belt-and-braces for a command built without the figure; the configured value arrives validated (at least 1), so this never overrides an operator.

### `Store.CountAutoTopupDisabled`

CountAutoTopupDisabled is the gauge's source: wallets the MACHINE switched off.

## compensation.go

### `restitutionLifetime`

restitutionLifetime is LG-13d's knob: "how long should money we are handing back live?" when the repaying deposit's own term has already elapsed.

It is deliberately a DIFFERENT constant from standardCreditLifetime (LG-14c's "how long should a substitute lot live?"), because the two answer different questions and sharing one value means a policy change to either silently moves both. LG-13d requires it to be POSITIVE: a zero or omitted lifetime yields a grant expiring at `now + 0` — money handed back ALREADY WORTHLESS — and the ledger identity would hold perfectly while the customer received credit they cannot spend. A guard of the shape `if lifetime <= 0 { lifetime = 0 }` looks like a default and sets nothing, which is how this reaches production.

### `CompensateReversalCommand`

CompensateReversalCommand compensates a WON dispute.

### `CompensateReversalResult`

CompensateReversalResult reports the three quantities LG-13 moves.

### `CompensateReversalResult.RestoredInPlace`

RestoredInPlace is the value put back on the reversed deposit's own lots.

### `CompensateReversalResult.RedirectedToReplacement`

RedirectedToReplacement is the part that could not land in place because the lot is no longer available (LG-14).

### `CompensateReversalResult.DebtReduced`

DebtReduced is `Δ − Σρ`: the STILL-OUTSTANDING portion only.

### `CompensateReversalResult.Restitutions`

Restitutions is one grant per repayment record (LG-13 step 4).

### `Store.CompensateReversal`

CompensateReversal is LG-20 op 6 / LG-13.

The five steps, in order, and why the order matters:

1. VALIDATE the provenance first (`A = ΣR + Δ` and `Σρ ≤ Δ`), and ABORT on failure rather than clamping (LG-13b). Clamping — treating `Σρ > Δ` as `Σρ = Δ` — hides the corruption and then hands the customer a restitution LARGER than the debt that ever existed, producing a wrong balance that satisfies LG-1 and is therefore invisible to every downstream check.
2. restore the EXACT per-lot revocation amounts, subject to LG-14.
3. reduce the debt by `Δ − Σρ` — the still-outstanding portion ONLY. Naively "reversing the debt increase" would drive `outstanding_debt` negative, violate LG-5, and make the money the customer actually paid vanish.
4. one restitution grant PER repayment record, never an aggregate: several deposits with different lifetimes can have repaid one obligation, and a single aggregate grant would have to invent one lifetime for all of them.
5. one `reversal_compensation` effect of `+A`.

### `txn.compensateReversal`

compensateReversal is the in-transaction half, shared with B4a's dispute settlement so a won dispute's compensation, its row stamp and its freeze release commit together. See [txn.applyReversal] for why the split exists.

- `if err := t.assertCompensable(ctx, cmd.DisputeID); err != nil {`: WHAT is being compensated, before any of it moves.

  The provenance check below proves the reversal's arithmetic is internally consistent (LG-13b). It says nothing about whether this reversal is one a compensation is OWED for, and that is a different question with a worse failure mode: compensating an open or LOST dispute restores the lots, cancels the debt and hands the customer credit for money the provider is still holding, and compensating an EXTERNAL REFUND gives them the card refund and the wallet credit for one payment.

  Both would satisfy LG-1 perfectly, which is exactly why the gate has to be here rather than left to the callers.
- `if verr := prov.contract.Validate(); verr != nil {`: Step 1. Delegated to the projection so the two cannot disagree about what a consistent provenance is.
- `return t.releaseCompensatedFreeze(ctx, cmd.DisputeID)`: The freeze release is still asserted, and it is a no-op when the first application already did it.

  It matters for the one caller that is not B4a's settlement: a direct replay of this operation on a wallet that has been re-frozen by hand would otherwise return "duplicate, nothing to do" while leaving a hold in place that this dispute owns. B4a's own path syncs the freeze from the dispute's state immediately afterwards, so there it is redundant — which is the right kind of redundancy for money code.
- `for _, alloc := range prov.perLot {`: Step 2 — restore the exact revocation per lot, redirecting the lots that are no longer available (LG-14a's explicit availability input).
- `if lerr != nil && !errors.Is(lerr, pgx.ErrNoRows) {`: Only a MISSING lot counts as unavailable. Treating EVERY read error that way would redirect a restoration to a fresh lot because of a transient failure or a corrupt row — a money decision taken on the strength of an error nobody ever saw.
- `stillOutstanding, err := money.Sub(prov.debtCreated, prov.repaidTotal)`: Step 3 — reduce the debt by the still-outstanding portion only.
- `for _, rec := range prov.repayments {`: Step 4 — one restitution grant per repayment record.
- `return t.releaseCompensatedFreeze(ctx, cmd.DisputeID)`: Step 5's other half: a won dispute releases the hold IT took, and nothing else. See releaseCompensatedFreeze for why that is a hold rather than a reason comparison, and why debt is no longer part of the condition.

### `txn.assertCompensable`

assertCompensable refuses to compensate a reversal that is not owed one.

Two refusals, and each closes a way to hand a customer money the provider still has:

- an EXTERNAL REFUND is never compensated. Its source key is `refund:<provider_refund_id>`, and a "won" verdict has no meaning for it: the customer asked for the money, got it on their card, and restoring the wallet credit would pay for one purchase twice. B4b's own refunds are the same shape.
- a DISPUTE is compensated only in a state that says the provider gave the money back (WON or PREVENTED). Compensating an open or LOST dispute credits a customer whose funds are still with the cardholder's bank — or gone.

A reversal with NO dispute row is permitted: B2 predates the row and its `ApplyReversal` is still the operation the ledger tests drive, and the provenance check plus the effect's own existence already bound what can be compensated there. What is closed is the case where a row EXISTS and says no.

### `txn.releaseCompensatedFreeze`

releaseCompensatedFreeze releases the hold THIS dispute took, and nothing else.

B4a replaces B2's reason-string comparison with it. The comparison was the strongest thing a single string could do and it still could not express a SET: with two disputes open, only one of them owns the reason, so the other's win cleared nothing and the owner's win cleared a freeze somebody else was still holding. The hold is keyed on the dispute id, so releasing it is unambiguous and the wallet thaws exactly when the last hold goes.

The `outstanding_debt = 0` conjunct B2 had is deliberately GONE. Debt has its own gate (debt > 0 refuses paid AND free with a 402) and its own remedy (a deposit repays it, LG-11), while the conjunct made every LOST dispute a permanent freeze — nothing would ever run again to lift it once the customer had paid. See billing.FreezeHoldKind for the full argument.

### `reversalProvenance`

reversalProvenance is the stored history LG-13 reads.

### `repaymentRecord`

repaymentRecord is LG-11b's triple plus LG-13a's snapshotted terms.

### `txn.loadReversalProvenance`

loadReversalProvenance rebuilds `{A, R per lot, Δ, ρ₁…ρₙ}` from the stored rows. LG-6 makes this provenance MUST-level rather than an optimisation, because LG-13 is uncomputable without it.

- `` if err := t.tx.QueryRow(ctx, ` ``: EVERY query below is bound to the LOCKED WALLET, not just to the dispute id. Without that predicate a caller naming subject B with dispute A's id reconstructs A's provenance and then restores A's value into B — and the resulting transaction can still satisfy LG-1 on B (a compensation whose debt was fully repaid is purely a positive effect plus a restitution grant), so no invariant check anywhere would catch it. A dispute id is an idempotency key; it is never an authorization.
- `}`: not part of this projection

### `txn.compensateDebt`

compensateDebt records the compensation movement and lowers the obligation.

LG-I7: a compensation REDUCES debt, so it sits on the same side as a repayment. The obligation is bounded by its own outstanding amount, which is what keeps the debt account from going negative (LG-5).

- `` tag, err := t.tx.Exec(ctx, ` ``: Guarded, not assumed. The projection proves `Σ repayments <= debt created` from the HISTORY; it says nothing about what the obligation's declared balance is RIGHT NOW, and nothing about which wallet owns it. Without the wallet predicate this could lower another subject's obligation; without the `outstanding >= amount` predicate it could drive one negative, which LG-5 forbids outright. The affected-row assertion is what turns a silently-skipped update into a refusal.

### `txn.createRestitution`

createRestitution is LG-13 step 4 with LG-13a/LG-13c/LG-13d's terms rules.

- `now := t.now`: LG-13a: the term comes from the REPAYING DEPOSIT's snapshot, not from the lot that deposit created — by the time a dispute is won that lot may have been spent, refunded, expired or revoked away.

  `now` is the TRANSACTION's clock, not the command's. A caller-supplied instant decides whether money handed back is spendable, and a zero or stale one produces a grant that is already expired while LG-1 holds perfectly — the customer simply receives credit they cannot use.
- `case rec.ExpiresAt == nil:`: A never-expiring term is preserved as never-expiring.
- `return "", billing.ErrInvariant("LG-13a",`: No snapshot AT ALL, which is different from a snapshotted NULL — repayDebt records a never-expiring term by setting the flag above, so reaching here means the repayment row is missing data LG-13a requires. LG-13b's principle applies: abort rather than invent. Inventing a one-year term would hand back money that silently expires, and inventing a perpetual one would convert expiring credit into permanent credit — there is no safe guess, so there is no guess.
- `at := *rec.ExpiresAt`: A future term is preserved EXACTLY.
- `at, aerr := addLifetime(now, restitutionLifetime)`: An already-elapsed term is replaced, and the grant records that the term was extended. Handing back money that is already expired is not restitution.
- `grantID := uuid.NewString()`: RETURNING, not ON CONFLICT DO NOTHING. A conflict here means the lot was NOT created while the code below still accounts for its amount — the wallet's grant total moves without a lot behind it, which LG-20a forbids and which the in-transaction identity check cannot see (the effect and the total move together, so LG-1 still holds). A conflict is an invariant failure, not a no-op.
- `mustJSON(map[string]any{`: LG-13c: the provenance TRIPLE is mandatory. A grant carrying only the deposit cannot be reconciled against either the dispute or the obligation — which is exactly the join a finance query needs — and one carrying only the dispute cannot say whose money it is.

### `addLifetime`

addLifetime is LG-13d's overflow-checked term arithmetic.

`time.Time.Add` returns no error, so an unchecked addition on a corrupt or extreme instant can produce a term in the PAST — which reads as "expired in 1969" and hands back credit that is already worthless, with the ledger identity intact throughout. The check is one comparison and it is the whole point of the rule.

### `replacementLot`

replacementLot is LG-14b's FULL specification. A bare amount keyed by lot id cannot say what kind of lot it is, when it expires, or whether it is refundable — and a lot missing any of those is one no reconciliation can trace and no expiry job can process correctly.

### `txn.createReplacementLot`

- `var inserted string`: RETURNING rather than ON CONFLICT DO NOTHING, for the same reason as createRestitution: a conflict that created no lot while the amount is still accounted for leaves the wallet's grant total ahead of its lots, and the in-transaction identity check cannot see it.

## corrections.go

### `Store.ApplyLateEvidence`

ApplyLateEvidence is ADR-0002 §8's correction path.

The whole operation is ONE transaction under the charge advisory lock and the wallet lock, and it does four things that must not come apart:

1. loads the billing-OWNED baseline (AT-37f) — the caller supplies only the assertion, because a caller that could supply `booked_loss` would get the loss booked twice by under-reporting it;
2. derives and commits under one read, with the compare-and-set on `version` (AT-37j rule 3) enforced by the UPDATE's own predicate;
3. stores the result and its obligations together (AT-37g), so a crash cannot leave an obligation emitted with no result recorded;
4. discharges `IssueCustomerCredit` as an LG-18 downward correction against the ORIGINAL lots in the same transaction — a credit obligation that was merely returned to the caller would be a promise nobody kept.

- `return billing.LateEvidenceCommandResult{}, billing.ErrInvalidRequest(`: AT-37g: both halves of the key must be NAMED, not merely equal. An empty evidence id is not a key — every unkeyed result occupies the same slot, so the first books itself and each later one is silently dismissed as its replay.
- `_, res, outcome := billing.ApplyLateEvidence(state, ev)`: The committed state the projection returns is discarded on purpose: the durable version of it is the UPDATE below, whose CAS predicate is the enforcement point (AT-37j rule 3). Keeping an in-memory copy as well would give two answers to "what is the current baseline", and the wrong one would be the one that never touched Postgres.
- `return nil`: Invalid (422), conflicting (409) or an exact resubmission (200 stored). AT-37j rule 1: a replay changes NOTHING AT ALL — not even a re-assignment of the totals from the stored result, which would rewind a later correction's booked loss and un-book real platform loss with no ReduceBookedLoss effect to account for it.
- `` tag, uerr := t.tx.Exec(ctx, ` ``: AT-37j rule 3, as the UPDATE's own predicate: the commit only lands if the version the result was derived from is still current.
- `` if _, err := t.tx.Exec(ctx, ` ``: AT-37i: the loss classification of a cumulative figure is recorded on the authorization so the platform-loss reports read the CURRENT figure, while the ledger effects stay append-only.

### `loadCorrectionState`

loadCorrectionState reads the baseline and every already-applied result.

A charge with no baseline row has no settlement to correct — the row is written by the CAPTURE that settled it (see upsertCorrectionBaseline) — so a correction against a released, cancelled or still-active authorization is refused rather than invented. That matches AT-37's scope: late evidence revises a SETTLED figure, and after an audited RELEASE the difference is platform loss recorded on the attempt, not a customer-facing correction.

### `Store.dischargeCustomerCredit`

dischargeCustomerCredit applies LG-18: restore the ORIGINAL lots, in REVERSE of the stored allocation order, capped per lot at that lot's uncorrected allocation for this charge.

The credit is the DELTA the correction owes (`IssueCustomerCredit`), not the cumulative figure, so two successive downward corrections restore what each one newly owes rather than the total twice. The cap is cumulative per lot (LG-19), which is why `grant_allocations.corrected_amount` is carried on the spend rows.

- `if cerr := t.createReplacementLot(ctx, replacementLot{`: LG-14: the original lot is expired, refunded or revoked, so the restoration cannot land on it. A replacement lot is created instead — the customer must not lose money because our correction was late — with its own lifetime and no refund window (LG-14b, LG-14c).
- `billing.Allocation{GrantID: alloc.GrantID, Ordinal: i, Amount: alloc.Amount}); rerr != nil {`: The ordinal is the plan's own position. LG-18 walks the ORIGINAL spend order in reverse, so this records the order the restoration actually happened in — and it keeps the allocation ordinals unique within the correction, which is what makes any stored order unambiguous.
- `` if _, uerr := t.tx.Exec(ctx, ` ``: LG-19's cumulative per-lot cap: record what this lot has now had restored for this charge, so a second correction cannot restore it again.

### `standardCreditLifetime`

standardCreditLifetime is LG-14c's separately-named knob for a REPLACEMENT lot: "how long should a substitute lot live?".

It is deliberately distinct from a restitution lifetime (LG-13d's "how long should money we are handing back live?") because the two answer different questions, and sharing one value means a policy change to either silently moves both. LG-14c also requires it to be POSITIVE — a zero lifetime yields a lot expiring at `now + 0`, i.e. money handed back already worthless, and the ledger identity would hold perfectly while the customer received credit they cannot spend.

### `loadStoredSpendOrder`

loadStoredSpendOrder reads the ordered (grant_id, amount, already_corrected) list the charge actually consumed (LG-18a).

### `loadUnavailableLots`

loadUnavailableLots is LG-14a's EXPLICIT availability input.

Which lots are still available is a fact about CURRENT wallet state, so the compensation planner cannot resolve "restore the exact revocation" against "never restore into an unavailable lot" by inference — it has to be told.

## customers.go

The deterministic wallet -> provider customer binding (MP-2, MP-10).

One customer PER PROVIDER, in `wallet_provider_customers`. `wallets.stripe_customer_id` is the Stripe mirror column an old replica still reads and writes during the expand release; the store writes BOTH for a Stripe customer and reads both before creating one, so a customer either replica bound is adopted, never duplicated. The sync trigger on `wallets` covers the other direction.

### `Store.EnsureProviderCustomer`

EnsureProviderCustomer binds a provider customer to a wallet, exactly once per provider.

This is the "serialized per-wallet customer creation". The serialization is a per-(wallet, provider) ADVISORY lock, not the wallet row lock, and the distinction is deliberate: this call makes an outbound HTTP request while it holds the lock, and holding a `FOR UPDATE` row lock across a network round trip would block every money operation on that wallet — including a settlement — for as long as the provider takes to answer.

The recovery rule is explicit because a second provider's idempotency retention is undocumented:

1. the row is written `creating` WITH the request body and the key BEFORE the call, so an ambiguous result (the create worked, the response was lost) leaves something to recover from;
2. a retry first asks the provider (Lookup) and ADOPTS a customer carrying our binding; finding none, it re-presents the persisted body under the same key, counting the attempt;
3. after [billing.CustomerBindAttempts] attempts OUTSIDE the provider's documented idempotency window the row is PARKED, the provider's purchase surface answers 503, and an operator supplies the id. Inside a documented window (Stripe, 24h) a retry is a replay and never parks — Stripe keeps behaving as it did.

Neither a customer create nor its retry moves money: the worst outcome is an orphan customer at the provider with no card and no charge, while `UNIQUE (wallet_id, provider)` keeps exactly one bound locally.

- `var walletID, existing string`: Fast path with no lock and no provider call: the overwhelmingly common case is a wallet that already has a customer at this provider.
- `if _, err := tx.Exec(ctx,`: Transaction-scoped, so it is released by the commit or the rollback below and cannot leak on a panic. Keyed per (wallet, provider) so two providers' binds for one wallet do not serialise on each other — EXCEPT that Stripe keeps the bare wallet key the previous release locks on: during a rolling deploy an old replica (EnsureStripeCustomer) and a new one binding the same wallet's Stripe customer must take the SAME lock, or the serialisation the schema's sync trigger relies on holds only within one release.
- `var (`: Re-read under the lock, from BOTH representations. The loser of a race arrives here after the winner committed, sees the bound id, and returns it without calling the provider.
- `return "", false, billing.ErrProviderCustomerParked(provider, walletID)`: A park is cleared by an operator and nothing else (BindParkedProviderCustomer, audited) — including when an old replica has since bound a Stripe customer into the mirror column: adopting it here would flip the parked row to bound with no actor, no reason and no audit row. The refusal names the wallet; the operator binds the mirrored id by hand, on the record.
- `if err := upsertBoundCustomer(ctx, tx, walletID, provider, mirrored, bind); err != nil {`: An OLD replica bound a Stripe customer into the mirror column while this row was absent or unbound (not parked). Adopt it: the trigger direction handles the mirror's writes, this handles the read.
- `` if _, err := tx.Exec(ctx, ` ``: Step 1: the operation row, BEFORE the provider is contacted.
- `id, ok, lerr := bind.Lookup(ctx)`: Step 2: a previous attempt ended ambiguously. Ask the provider before presenting anything.
- `var createdAtAge = s.Now()`: Step 3: the bound. Inside a documented window a re-present is a replay and never parks; outside one the attempt count is the safety.
- `` if _, err := tx.Exec(ctx, ` ``: The attempt is counted BEFORE the call, so a crash mid-call counts.
- `if err := tx.Commit(ctx); err != nil {`: The count has to survive a create that fails, so it is committed on its own and the create runs in a fresh transaction under a fresh lock.
- `request := []byte(storedRequest)`: The PERSISTED bytes are what the provider sees — the first attempt's on a retry, this attempt's (persisted above) on the first.
- `var already string`: Bind-once. A row another binder completed meanwhile is compared, never overwritten: two customers for one wallet at one provider is the duplicate the UNIQUE exists to prevent.

### `bindCustomerRow`

bindCustomerRow moves a `creating`/`parked` row to `bound` and, for Stripe, mirrors the id into `wallets.stripe_customer_id` (the dual write of the expand release; the sync trigger sees equal ids and no-ops).

### `upsertBoundCustomer`

upsertBoundCustomer records a customer an old replica bound into the mirror column, so the new table agrees with it.

### `nullIfEmptyJSON`

nullIfEmptyJSON renders an optional JSON body for a `$n::jsonb` parameter.

### `Store.ReadProviderCustomers`

ReadProviderCustomers lists the wallet's bound customers, one per provider, without creating any. The Stripe mirror column is consulted too during the expand release.

### `customerLockKey`

customerLockKey is the second half of the customer advisory lock: the bare wallet id for Stripe (the key every deployed replica takes, see EnsureProviderCustomer), wallet-qualified-by-provider for any other provider.

### `Store.BindParkedProviderCustomer`

BindParkedProviderCustomer is the operator's answer to a parked binding (plan §5.5): the row moves to `bound` with the supplied id and the audit row is written in the same transaction. The service has already verified the id through the adapter's own lookup; this method enforces the STATE rule — only a `parked` row is bindable by hand. A `creating` row recovers on its own on the next purchase, and a `bound` row is write-once (the id column, the guard trigger and the mirror column all refuse a second value).

## depositgauges.go

### `Store.DepositGauges`

DepositGauges answers the deposit alert signals as AGGREGATES. See billing.DepositGaugeReader for why they cannot come from the sweep's page.

Four subqueries in ONE round trip, and the two predicates are the ones the sweep and the ops listing already use:

- the NONTERMINAL set matches `idx_deposits_nonterminal` exactly (the same three conjuncts, in the same order), so the count and the `min` are index scans rather than heap scans.
- the PARKED set has no partial index of its own. It is a bounded queue — every row in it is waiting for a person, so if it is ever large enough for the scan to matter then the scan is not the problem — and this runs once per full sweep (15 minutes by default), not per request. A `WHERE parked_at IS NOT NULL` partial index is the fix if that ever stops being true; it is not worth a migration today.

A manually closed deposit is excluded from both, including from the parked count even though its `parked_at` is still set: the close is the operator's verdict, and a queue that still counted the rows somebody has already dealt with would only ever grow.

## deposits.go

### `CreditDepositCommand`

CreditDepositCommand credits one deposit's principal.

The Stripe side of a deposit — the checkout session, the inbox claim, the `deposits` aggregate and its `debt_repaid_amount` column — is B3. What lives here is the LEDGER half, because it is the only path by which debt is ever repaid (LG-11) and therefore the only way B2 can test the debt account at all.

### `CreditDepositCommand.DepositID`

DepositID is the idempotency key: both effects are keyed on it (LG-9).

### `CreditDepositCommand.ExpiresAt`

ExpiresAt and RefundableUntil are the lot's terms. RefundableUntil is the 24h unused-refund window of LG-22 R1.

### `CreditDepositResult`

CreditDepositResult reports the LG-11 split.

### `CreditDepositResult.DebtRepaid`

DebtRepaid is `r = min(P, D)`. It is the trigger for LG-23's refund-after-debt rule and is snapshotted so a later won dispute cannot make the deposit refundable again.

### `Store.CreditDeposit`

CreditDeposit applies LG-9 and LG-11.

A deposit produces TWO effects when it repays debt — `debt_repayment` for the repaid portion and `deposit_credit` for the spendable remainder — so the provenance survives in the LEDGER itself and not only in a side table. Either may be zero and is then omitted.

Debt is always repaid FIRST, across obligations in LG-11a's total order (incurred_at, debt_source_id) — oldest first, because the oldest is closest to a write-off deadline and is the one a dispute timeline is measured from. The repayment is recorded PER OBLIGATION (LG-11b), never as one aggregate: LG-13 must later know how much of a specific obligation was repaid and by which deposit, and an aggregate cannot answer either question.

### `CreditDepositCommand.validate`

validate is shared by CreditDeposit and by B3's SettleDeposit, which derives its command from the deposit row rather than from a caller.

### `txn.applyDepositCredit`

applyDepositCredit is THE deposit-crediting path — the LG-9/LG-11 split, the two effects and the grant lot — and it is the only one.

It is a method on txn rather than the body of [Store.CreditDeposit] so B3's settlement command can run it INSIDE its own transaction, alongside the `deposits` row stamp, without a second implementation of the split. Plan §5 B3 is explicit that deposits credit through the existing `deposit_credit` effect path; two crediting paths that "should" agree is how a wallet ends up with two answers for one deposit.

- `applied, err := t.loadDepositLegs(ctx, cmd.DepositID)`: Idempotency is decided on the DEPOSIT AS A WHOLE, before the split is recomputed. Per-effect idempotency is not enough, and the hole it left was a free-money bug rather than a tidiness issue:

  take principal P into a wallet owing exactly D = P. The first delivery splits to (repaid P, spendable 0), writes only the `debt_repayment` effect (LG-9 omits a zero leg) and clears the debt. The identical retry then re-reads the debt as ZERO, splits to (repaid 0, spendable P), and finds no `deposit_credit` effect for the deposit — because the first delivery never wrote one. So it inserts one, mints a grant lot for P, and the customer gets P for free. LG-1 holds throughout, so no invariant check anywhere would ever notice.

  Checking the deposit first closes it: any effect keyed on the deposit means the deposit was already applied, whatever the split happened to be, and the stored legs are the answer.
- `"origin":     "deposit",`: `origin` is what makes LG-12's "only the reversed deposit's own lots" checkable. A reversal matches on it, so a lot that merely MENTIONS a deposit — a restitution grant naming the deposit whose money it hands back, for instance — can never be mistaken for a lot the deposit created.
- `"debt_repaid_amount": split.DebtRepaid.String(),`: LG-23: the refund-after-debt trigger, snapshotted at LG-11 time and NEVER recomputed. If a later won dispute reverses the debt, the deposit stays ineligible — the restitution path is LG-13's restoration grant, not a refund. The authoritative column is deposits.debt_repaid_amount in B3; this is the copy the eligibility check can read today.
- `if t.dPurchased, err = money.Add(t.dPurchased, cmd.Principal); err != nil {`: purchased_principal is what the customer PAID IN, so the whole principal counts — including the portion that discharged an obligation. Counting only the spendable remainder would understate lifetime purchases by exactly the amount a customer had to pay to get out of debt.

### `depositLegs`

depositLegs is what a deposit has already written, if anything.

### `txn.loadDepositLegs`

loadDepositLegs reads the deposit's stored effects and lot.

It answers "has this deposit been applied?" from the LEDGER rather than from the current debt, which is the whole point: the debt has moved on since, so re-deriving the split from it produces a DIFFERENT answer for the same deposit. Either leg being present is conclusive, because LG-9 writes both in one transaction and omits only a genuinely zero one.

- `}`: other effect types do not belong to a deposit's legs
- `if err := t.tx.QueryRow(ctx,`: The lot is looked up too, so a replay answers with the same grant id the first application returned rather than an empty one.

### `txn.loadDebtSources`

loadDebtSources reads the wallet's outstanding obligations, locked, in LG-11a's order.

### `txn.repayDebt`

repayDebt applies one obligation's share of a deposit.

- `` tag, err := t.tx.Exec(ctx, ` ``: Bounded and wallet-scoped, even though the plan was built from locked, currently-positive balances on THIS wallet. The plan being correct is not the same as the write being safe: an unqualified subtraction on a primary-key match would repay another subject's obligation, and an unbounded one would drive this obligation negative, which LG-5 forbids. Both guards are one predicate each.

## depositstore.go

Deposit reads, monotone transitions, the settlement effect, the reconcile sweep's queries and the manual close.

billing.DepositStore is implemented across four files in this package — feeschedules.go, customers.go, purchases.go and this one — and it lives in the `ledger` package rather than beside it for one reason: [Store.SettleDeposit] has to credit the ledger and stamp the deposit row in ONE transaction, so it needs `withWallet` and `txn`. A second package would have meant either exporting the wallet-lock primitive — inviting exactly the ad-hoc SQL path LG-20 forbids — or accepting two transactions and a window where the money is credited and the deposit denies it.

Deposit reads and transitions

The reconcile sweep's queries

### `depositColumns`

depositColumns is the projection every deposit read uses, in one place so a new column cannot be added to one scan and forgotten in another.

### `scanDeposit`

- `pname, ok := billing.ParseProviderName(provider)`: The provider is READ, never guessed (MP-4). A name this binary does not know is a schema newer than the code, and routing it anywhere would ask the wrong company about the object.
- `return billing.Deposit{}, billing.ErrInternal(`: Same reasoning as an unknown status: a kind this binary does not know is a schema newer than the code, and guessing which provider object anchors the deposit is how the wrong one gets re-read.
- `return billing.Deposit{}, billing.ErrInternal(`: A status this binary does not know is a schema newer than the code, and there is no safe reading of it: treating it as nonterminal sweeps it forever, treating it as terminal abandons a payment. Refuse.
- `for _, f := range []struct {`: Money columns are cast to text in SQL and parsed exactly, never scanned into a float. `principal_amount` is the ledger's view of the quote and is what the settlement command credits, so a lossy scan here would be a wrong credit.

### `Store.ReadDeposit`

ReadDeposit returns one deposit, or CodeDepositNotFound.

- `return billing.Deposit{}, billing.ErrDepositNotFound(depositID)`: A malformed id is a client error, not a 500. Answering 404 also avoids telling a caller that its id was syntactically wrong versus merely unknown.

### `Store.ReadDepositByCheckoutSession`

ReadDepositByCheckoutSession resolves a deposit through the UNIQUE session id.

This is the AUTHORITATIVE resolution the settlement command uses. The metadata on a Stripe object is only ever a cross-check: metadata is caller-writable and, in the donor's case, was the identity index — which forced query escaping and a case-sensitivity re-check to defend. Resolving through our own unique column has neither problem.

- `d, err := scanDeposit(s.pool.QueryRow(ctx,`: (provider, id), never id alone (MP-2).

### `Store.ReadDepositByPaymentIntent`

ReadDepositByPaymentIntent resolves a deposit through the UNIQUE payment intent id. Needed because a `payment_intent.*` event carries no session.

### `Store.AdvanceDeposit`

AdvanceDeposit applies a monotone transition and stamps provider ids.

The monotone predicate lives in the WHERE clause as well as in the trigger, and the duplication is the design. The trigger RAISEs, which aborts the transaction — correct for a bug, wrong for the ordinary case of a stale webhook arriving after a newer one, which is not an error and happens constantly. The predicate makes that case a zero-row update the caller reads as "already past this", while the trigger stays as the guarantee no code path can bypass.

- `return billing.Deposit{}, billing.ErrInternal(`: SUCCEEDED is reachable ONLY through the settlement command, because the schema's `deposits_succeeded_iff_credited` makes "the provider paid and no wallet was credited" unrepresentable — that pair is money Stripe holds that nobody has.

  Refused HERE rather than left to the CHECK, because a CHECK violation aborts the whole transaction and surfaces as a driver error a caller has to interpret. This names the rule and the alternative.
- `current, rerr := s.ReadDeposit(ctx, cmd.DepositID)`: Zero rows means either "no such deposit" or "the transition was refused". They are distinguished by reading the row, so the caller gets the truthful state rather than a bare conflict — the same choice the authorization protocol makes for a terminal mismatch (AZ-14).
- `return current, &billing.ProtocolError{`: Bound elsewhere: nothing was written. Two verified intents for one deposit may be two payments, and the one this row does not carry has to be found and refunded by hand, never silently forgotten (B3-provenance, the same rule the session path applies).

### `Store.SettleDeposit`

SettleDeposit is the settlement command's effect: credit the ledger and stamp the deposit, in ONE transaction.

Everything it credits comes from the deposit ROW, read under the wallet lock — the principal from the immutable quote, the lot terms from the snapshot taken at CREATED. Nothing comes from the caller's evidence, which is recorded and compared but never used as an amount. That is AT-37f's reasoning applied here: a caller that can supply the credited figure can supply a different one, and verifying against the quote is pointless if the credit then uses the caller's number.

The lot terms specifically must come from the snapshot rather than from `now`: a webhook redelivered three days later must mint a lot with the 24h refund window the customer was quoted, not one measured from the redelivery.

- `head, err := s.ReadDeposit(ctx, cmd.DepositID)`: Read outside the lock only to learn WHICH wallet to lock. Everything the arithmetic depends on is re-read inside it.
- `return billing.ErrInvariant("BS-8",`: Unreachable through the composite FK, asserted because the consequence would be crediting one subject for another's payment.
- `if perr := dep.ProvenanceConflict(cmd.Verified); perr != nil {`: PROVENANCE, re-checked against the row we just locked.

  Every caller compares the same thing before getting here, and every one of those comparisons is against a view of the deposit read BEFORE the lock. That is exactly one race wide, and the race is reachable by two operators recovering the same parked deposit at once: both read it unbound, both verify their own paid session's product binding, the first settles and binds its session, and the second arrives here holding a view in which nothing was bound. Its credit is then a duplicate, and the duplicate branch used to validate the quote and the debt split — neither of which mentions provider objects — and report success.

  The result was the worst possible answer to the second operator: a "recovered" verdict for a session that was never bound and whose money was never accounted for. Two real payments existed and the system claimed one of them twice. This is the whole class of defect the PR exists to close, so the last comparison has to happen where nothing can pass it: under the lock, before the credit, before the stamp, and before the late-id fill that would otherwise write the loser's charge onto the winner's deposit.
- `split, serr := money.Add(credit.DebtRepaid, credit.Spendable)`: LG-11's split must ACCOUNT FOR THE WHOLE PRINCIPAL, asserted before anything is stamped.

  The two halves are what the customer's money became: debt repaid plus spendable credit. If they do not add up to the quoted principal, some part of a payment went nowhere — and every downstream check would still pass, because each half is individually bounded and the deposit row is about to record a figure that agrees with the quote regardless. That is the shape of a discrepancy nobody finds: the wallet balances, the deposit balances, and the customer is short.

  Checked here rather than trusted from `applyDepositCredit` because this is the transaction that commits both, and an assertion inside the operation it is checking is an assertion about itself.
- `var grantArg any`: The row stamp. Conditional on `credited_principal = 0` so a replay writes nothing here either — the trigger would RAISE on a second stamp, and a RAISE would abort a transaction that is otherwise a correct no-op.

  This is the crash-between-claim-and-effect story in one statement: the credit and the stamp share this transaction, so there is no window in which the ledger holds money the deposit denies.
- `return billing.ErrInvariant("LG-9",`: The ledger says this deposit was NOT credited before, and the row says it was. That is the one combination the shared transaction makes impossible, so it means the invariant is already broken.
- `if tag.RowsAffected() == 0 {`: A replay still needs to stamp any provider id that arrived late (the balance-transaction id typically does — it exists only once the charge settles). The columns are write-once in the trigger, so this fills gaps and never overwrites.
- `if tag.RowsAffected() == 0 {`: A DUPLICATE is a success only if the stored figures are the ones this call would have written.

  The zero-row branch above is the exactly-once guarantee surfacing, and until now it was taken on trust: the row said "already credited" and the call returned success without ever looking at WHAT was credited. So a row carrying a principal that disagreed with its own quote, or a debt split that disagreed with the ledger's, would be reported as a clean replay forever — which is precisely how a discrepancy survives every subsequent retry, every dashboard and every invariant checker that looks at one side only.

  Both comparisons matter and they catch different things. Against the QUOTE: the row's credited principal must be the amount the customer was quoted (the schema now pins this too, but a CHECK cannot say which direction was wrong when it fires). Against the LEDGER's split: the stored `debt_repaid_amount` is LG-23's authoritative snapshot that B4b's refund eligibility reads, so a stored value that disagrees with what the ledger actually repaid would silently change whether a refund is allowed.

  It fails the transaction rather than logging. A settlement that cannot confirm its own prior effect must not report success: the caller's next move is either a retry (harmless, the effect is unique) or an operator looking at a paged alert, and both are better than a false 200.

### `Store.ListNonterminalDeposits`

ListNonterminalDeposits is both sweeps in one query.

`DueBefore` zero is the FULL sweep — every nonterminal deposit regardless of its backoff — and a non-zero value is the short, responsive scan. Plan §5 B3 asks for both, and the reason to keep them one query is that a bug in the eligibility predicate would otherwise have to be found twice.

The name is now half a lie: with `NegativeTerminalSince` set it also returns deposits that ARE terminal, inside the late-settlement grace window. It keeps the name because it keeps the job — "what does the sweep still have to ask the provider about" — and splitting it into two queries would put the eligibility rule in two places, which is the thing the paragraph above refuses.

- `` order := `ORDER BY next_reconcile_at ASC, created_at ASC` ``: The ordering is chosen by the caller because the two callers want opposite things, and a per-deposit exponential backoff makes them opposed rather than merely different: the oldest deposit has failed the most times, so it has the LARGEST next_reconcile_at and sorts LAST in sweep order.

  Both branches are constant strings selected by a boolean — no caller- supplied SQL reaches the ORDER BY.

### `Store.ListDepositsBySubject`

ListDepositsBySubject is the caller-facing purchase history.

Every predicate here is the subject's. There is no state filter, no age filter and no ordering choice: a customer's history is all of it, newest first, and the one thing a caller may vary is how much of it arrives at a time. That is not a smaller version of the ops query — the ops query selects on what the SWEEP still owes the provider, which is the complement of a completed purchase.

The subject goes in as a bound parameter and is the FIRST predicate, so idx_deposits_org (org_public_id, created_at DESC) serves the scan and no plan exists in which a page is assembled from rows another org owns and then filtered. `deposit_id` breaks ties inside a timestamp because created_at is not unique, and a keyset whose tail is ambiguous repeats or skips a row.

- `return nil, billing.ErrInvalidRequest("a subject is required to list deposits")`: Not a 500 and not an empty list: an unscoped history query is a caller bug that must never be answered, because the answer would be every org's purchases.
- `return nil, billing.ErrInvalidRequest("the deposit history cursor is not a deposit id")`: A malformed cursor is the caller's, and rejecting it beats silently restarting the page from the newest row — which reads as "your history repeated itself".

### `Store.RecordReconcileOutcome`

RecordReconcileOutcome advances the per-deposit backoff.

It writes `last_error` even on success (as NULL), so a deposit that recovered does not keep displaying the failure that is no longer happening.

### `Store.CloseDepositManually`

CloseDepositManually is the audited operator verdict.

It refuses a CREDITED deposit. A credited deposit is already resolved, and letting an operator "close" one would put a human note on a settled payment and stop a sweep that had nothing left to do — the confusing outcome, not the dangerous one, but there is no reason to permit it.

It does NOT touch `payment_status`: the status keeps recording the provider's last word.

### `Store.ParkDeposit`

ParkDeposit takes a deposit out of every automatic path.

The `parked_at IS NULL` predicate makes the write happen ONCE: the caller learns whether THIS call parked it, so the page fires when the state is entered rather than on every sweep that rediscovers it. That distinction is the whole point of parking being a state — the previous behaviour (refuse, log, leave it in the queue) alerted every fifteen minutes about a condition only a human could change, which is how an alert stops being read.

- `return current, false, nil`: Already parked, or credited in the meantime. Neither is an error: the first is the ordinary second visit, the second is the happy ending.

### `Store.RecordOperatorReconcile`

RecordOperatorReconcile audits the operator's re-read REQUEST.

It writes the audit row and nothing else. It deliberately does NOT un-park, because every automatic park happens to a deposit with no recorded checkout session, so un-parking to attempt a read would refuse for exactly the reason the deposit was parked and then hand the row back to a sweep that re-parks and re-pages it — an operator action that changes nothing except the alert count.

The park is left in place until the EVIDENCE changes. The only thing that can change it is a verified provider session, and the settlement binds that session, clears the park and credits the ledger in one transaction — so the deposit either leaves the parked state with its money accounted for, or does not leave it at all.

The audit is written BEFORE the provider is asked, so a failed attempt — a mistyped session id, somebody else's payment offered by mistake — is on record too. On this verb the failures are the interesting half.

### `isInvalidUUID`

isInvalidUUID reports whether a pgx error is Postgres's malformed-uuid complaint (SQLSTATE 22P02, invalid_text_representation).

## discovery.go

The dispute discovery watermark. One row per provider; the pass reads it at the start and writes it at the end, in its own transaction after the last item's settlement committed.

### `Store.ReadDisputeDiscoveryWatermark`

ReadDisputeDiscoveryWatermark returns the provider's row, or found=false.

### `Store.PutDisputeDiscoveryWatermark`

PutDisputeDiscoveryWatermark upserts the row. `window_seconds` has a CHECK > 0, so a zero window is refused here with a message rather than as a driver error.

## disputes.go

Dispute and external-refund settlement (B4a).

This file is the only writer of `deposit_disputes` and of the deposit's two reversal aggregates, and it does its money through B2's existing typed operations — [txn.applyReversal] and [txn.compensateReversal] — rather than through anything new. Plan §5 B4a is explicit about that: the reversal effects and the won-dispute compensation already exist, and a second debiting path that "should" agree with the first is how a wallet ends up with two answers for one chargeback.

Everything happens inside ONE `withWallet` transaction per settlement, in a fixed lock order — wallet, then deposit, then dispute — so two events for the same chargeback cannot interleave their read-decide-write.

### `disputeColumns`

disputeColumns is the projection every dispute read uses, in one place so a new column cannot be added to one scan and forgotten in another.

### `scanDispute`

- `return billing.Dispute{}, billing.ErrInternal(`: A state this binary does not know is a schema newer than the code. There is no safe reading of it: treating it as open holds a freeze forever, treating it as closed releases one that should hold.

### `Store.ReadDispute`

ReadDispute returns one dispute, or CodeDisputeNotFound.

### `Store.ReadDepositByCharge`

ReadDepositByCharge resolves a deposit through our OWN unique charge column.

This is the attribution a dispute event should almost always use: `deposits.stripe_charge_id` holds an id STRIPE created and WE bound at settlement, and it is UNIQUE, so an object that resolves through it is definitionally the payment we credited. Metadata resolution has none of that (see [deposits.Service.metadataAttributionAllowed]).

### `stampDisputeProvider`

stampDisputeProvider reads the row's provider and splits the bare id out of the QUALIFIED primary key (MP-3): Stripe's key IS the bare id, every other provider's is `<provider>:<id>`.

### `txn.writtenOffResidue`

writtenOffResidue is how much of a reversal would become customer debt only because the deposit's credit was written off at the end of its term. Credit the customer spent is not part of it.

### `Store.SettleDispute`

SettleDispute is the dispute settlement command. See billing.DisputeStore.

- `cmd.Facts.Provider = billing.ProviderStripe`: Facts built before the provider field existed are Stripe's; a caller that names one names it explicitly.
- `return billing.SettleDisputeResult{}, &billing.ProtocolError{`: The bridge returns an empty state for a provider status this binary does not know, and there is no safe guess: an inquiry state would skip a debit for money that left, and a live-dispute state would debit an inquiry.
- `frozenBefore := t.wallet.Frozen()`: The freeze state BEFORE anything in this settlement runs, so the two transition flags can describe the settlement as a whole.

  They cannot be taken from the final freeze step alone, which is what the first version did: a dispute's debit takes the hold from INSIDE the reversal and its compensation releases it from inside LG-13, so the step at the end finds the work already done and reports "nothing changed" for the settlement that froze the wallet. A log line saying `froze_wallet=false` beside a wallet that just froze is worse than no flag at all.
- `if perr := dep.ProvenanceConflict(billing.ProviderPaymentFacts{`: PROVENANCE, under the lock. The caller compared these ids too, against a view read BEFORE the lock, which is one race wide — and the store's copy is the authoritative one for exactly the reason SettleDeposit gives.

  It is PRESENT-AND-DISAGREEING, so a deposit with no charge bound yet — one disputed before we finished crediting it — passes. That is not a hole, because every attribution path has already corroborated the charge: it resolved BY our unique charge column, or by our unique intent column (and the provider guarantees the dispute's charge belongs to that intent), or by metadata whose gate re-read our own session and required its charge to be this one. The currency and the band are checked below with no tolerance.
- `stored, found, lerr := t.lockDispute(ctx, cmd.Facts.Key())`: Keyed on the QUALIFIED dispute key (MP-3): the row, the ledger source and the freeze hold all name the same string, and two providers cannot collide on it.
- `return billing.ErrConflict("dispute_deposit_conflict",`: The same dispute id attributed to two deposits. One of them is wrong and nothing here can pick which, so both are refused until a human looks.
- `out.Dispute, out.TransitionRefused = stored, true`: A redelivery re-asserting an earlier state is ordinary, and it must not take the money decisions below on stale information. The refusal is recorded by the caller and the row is left exactly as it was.
- `if cmd.Facts.State.FundsWithdrawn() && !current.DebitApplied() {`: The debit

  Applied once, on the first state that says the provider has withdrawn. `debit_settled_at` is the gate rather than the reversal effect's existence, because a ZERO-amount decision writes no effect and must still not be re-decided: the exposure it found gone could come back (a won dispute's compensation restores it), and re-deciding would then debit a customer twice for one withdrawal.
- `if withdrawn > dep.ReversibleExposure {`: DEFERRED when ANOTHER open dispute holds exposure this one needs.

  A review found the symmetric half of the refund rule, and the assumption behind the first version — "Stripe opens a second dispute on a charge only after the first resolves" — is simply false: Stripe supports several disputes against one payment, including several open at once. So:

  ```text
  refund 40 settles                → exposure 60
  D1 (60) debits                   → exposure 0
  D2 (40) truncates to 0, all loss → nothing left to claim
  D1 is WON, restoring 60          → the customer keeps 60 for money
                                     D2 also took off their card
  ```

  The classification cannot be made while another verdict is outstanding, so the DEBIT waits. The dispute row, its state and its FREEZE are written anyway, which is what makes waiting safe: a frozen wallet cannot spend the credit this debit has not yet revoked, and the sweep re-reads open disputes on a rotation, so the debit lands as soon as the other dispute closes — as revoked credit if it was won, as platform loss if it was lost.

  Refusing the whole settlement instead would be the dangerous shape: no dispute row and no freeze, so the wallet would keep trading on credit the provider has already taken back.
- `if order, held, oerr := t.refundReservationHeld(ctx, dep.DepositID); oerr != nil {`: A REFUND ORDER in flight defers the debit too, and it defers it whatever the amounts are.

  The exposure test above asks "is some of this withdrawal's classification waiting on another verdict"; this one is stronger, because a refund order has RESERVED the deposit's whole remaining lot. Revoking it would drive `reserved > Σ grant_remaining` (LG-I3) and abort the settlement outright — which is the shape B4a rules out, since it would leave no dispute row and no freeze while the provider has already taken the money.

  Deferring keeps both: the row and the FREEZE are written, `debit_settled_at` stays NULL, and the sweep brings the dispute back once the refund order settles or fails. A frozen wallet cannot spend the credit the debit has not yet revoked, which is what makes waiting safe.
- `if !out.DebitDeferred && !cmd.Facts.State.CompensationDue() {`: WRITTEN-OFF CREDIT waits for a person. The revocation would find its lot empty and book it as customer debt, although the customer never spent it. A won dispute needs no answer: its debit is compensated below.
- `case cmd.WriteOff == billing.WriteOffPlatformLoss:`: nothing to review, or the ordinary split is the answer
- `DisputeID:  cmd.Facts.Key(),`: The ledger's `reversal` source key IS the dispute id (LG-12), so a second delivery of the same chargeback is a duplicate effect rather than a second debit.
- `if !out.DebitDeferred {`: The stamp is what makes the decision final, so a deferred debit must not take it: `debit_settled_at IS NULL` is exactly what brings the next pass back here.
- `if cmd.Facts.State.CompensationDue() && current.DebitApplied() &&`: The compensation (LG-13)

  Only for a terminal verdict that means the money came back, only when a POSITIVE debit was applied, and only once. A zero-amount debit has no reversal effect to compensate, and CompensateReversal would refuse it as an unknown reversal — correctly, but as an error rather than as the no-op it is.
- `fr, ferr := t.syncDisputeFreeze(ctx, dep.SubjectID, current)`: The freeze

  Reached on EVERY path, including a deferred debit — which is what makes deferring safe: a dispute whose debit is waiting on another verdict still holds the wallet, so the credit it has not yet revoked cannot be spent.

  LAST, so the dispute's state has the final word regardless of what the money steps did to the hold. A dispute that arrives already WON debits (which takes a hold) and compensates (which releases it); running this after both means the row and the hold agree on one answer.
- `if out.StateChanged && current.State.Terminal() {`: A TERMINAL verdict is what a deferred withdrawal is waiting for, so it is woken here rather than left to a timer.

  The alternative was polling: a refund refused with `refund_awaits_dispute` retries on its own backoff for the whole life of a chargeback — weeks — and no interval short enough to settle promptly is also cheap enough to run for months. A verdict is the ONLY thing that can change the answer, and this is the transaction that produces one, so it is the right place to say so. The backoff floor stays as the safety net for a wakeup that is somehow missed.
- `if cmd.Audit != nil && (out.StateChanged || out.Debited || out.Compensated ||`: The audit row, in THIS transaction, and only for a settlement that moved something. `out` is complete by now — the state, the debit, the compensation and the freeze have all reported — so the row can say what actually happened rather than what the caller intended. A DEFERRAL is deliberately not on this list. It is a non-event repeated on every pass until the other dispute closes, so auditing it would insert a row per sweep for a row that has not changed — burying the transitions the audit trail exists to make findable. The deferral is logged, and the unstamped `debit_settled_at` on the row is its durable evidence.

### `txn.disputeAmount`

disputeAmount bridges the provider's minor units into ledger units, exactly once, using the DEPOSIT's own quote scale.

The currency and the band are checked first and with no tolerance, for the same reason the deposit settlement checks them: a dispute in a currency we never quoted, or from the wrong band, is not a dispute about this payment, and converting it with our scale would produce a plausible number for the wrong money.

### `txn.lockDeposit`

lockDeposit takes the deposit's row lock inside an open wallet transaction.

- `return billing.Deposit{}, billing.ErrInvariant("BS-8",`: Unreachable through the composite FK, asserted because the consequence would be debiting one subject for another's chargeback.

### `txn.insertDispute`

- `opened = t.now`: The provider always sends `created`, but a zero here would order this obligation first in LG-11a's repayment queue for every future deposit — so it is filled from the transaction's clock rather than left at the epoch.

### `txn.updateDispute`

updateDispute advances the state and refreshes the provider's own fields.

A REVISED AMOUNT after a debit is REFUSED here rather than absorbed. The earlier version wrote `amount = CASE WHEN debit_settled_at IS NULL THEN ... ELSE amount END`, which is defensive in the wrong direction: it silently kept our figure while the provider asserted another, so the state the trigger exists to page about could never reach the trigger. What the provider took and what we debited the customer are supposed to be reconcilable, and a divergence is exactly the thing a human has to look at.

Before the debit the amount is simply refreshed — Stripe can revise a dispute it has not yet withdrawn against, and nothing of ours depends on the old value yet.

### `txn.stampDisputeDebit`

stampDisputeDebit records the debit decision, conditionally on it not having been recorded already.

The `debit_settled_at IS NULL` predicate is what makes a concurrent second settlement a no-op rather than a trigger RAISE: the trigger would abort a transaction that is otherwise a correct replay, and the affected-row assertion below turns "somebody else got there first" into a refusal we can name.

### `txn.addDepositReversed`

addDepositReversed and addDepositCompensated move the deposit's own reversal aggregates, in the SAME transaction as the ledger effect they describe.

They are additive rather than absolute for the reason LG-2's columns are: two disputes can hit one deposit, and an absolute write would make the second one overwrite the first's history while the ledger kept both.

### `txn.syncDisputeFreeze`

syncDisputeFreeze makes the wallet's hold set agree with the dispute's state.

One rule, both directions: a dispute that is OPEN holds the wallet, and one that is not does not. Everything the "unfreeze only when the last open dispute closes" property needs follows from that plus the hold set — there is no counting of disputes here, because the holds ARE the count.

- `return t.acquireFreezeHold(ctx,`: The dispute's OWN withdrawal instant bounds any override: this is the call that decides the wallet's final freeze state for the settlement, so it is the one that has to know whether money moved after a human said "let them trade".

## effects.go

### `effect`

effect is one ledger row to append.

### `effect.LinkedChargeEventID`

LinkedChargeEventID is mandatory for spend_capture and charge_correction_credit (a table CHECK enforces it): a spend nobody can attribute to a charge cannot be reconciled.

### `txn.appendEffect`

appendEffect is the conditional-insert half of the effect primitive (LG-7).

A duplicate `(effect_type, source_id)` is compared for SEMANTIC equality: equal returns the stored effect and writes nothing further, unequal is a 409 plus an alert. It is never an overwrite and never a silent second row — `(effect_type, source_id)` is UNIQUE precisely so an economic event maps to exactly one effect, which is the basis of the reconciliation.

The comparison is on the fields that make the effect a financial statement: the wallet, the amount and the currency, plus the charge it is linked to. It is deliberately NOT on the payload JSON, which carries diagnostic context that a legitimate retry may well render differently (a re-serialised map, a new trace id) without asserting anything different about the money.

- `return billing.EffectResult{}, billing.ErrInvalidRequest(`: An empty source id is not an idempotency key: every effect of this type would collapse onto one row, so the second economic event of the day would be silently dismissed as a replay of the first.
- `return billing.EffectResult{}, billing.ErrInvariant("LG-7a",`: LG-7a: a zero-amount effect breaks the one-effect-per-economic-event basis of reconciliation, so it is refused rather than skipped.
- `var (`: Conflict: read the stored effect and compare.

### `semanticPayloadFields`

semanticPayloadFields is the per-effect-type projection of the payload that carries ECONOMIC meaning, and therefore participates in LG-7's equality.

Comparing the whole payload would make a re-serialised map or a new trace id look divergent; comparing NONE of it let genuinely different financial statements through — a spend at a different `pricing_version`, a reversal against a different deposit, a manual adjustment with a different approver. So the set is explicit and closed, and a type absent from the map contributes no payload comparison at all.

- `billingcontract.EffectRefundDebit: {"provider_refund_id"},`: B4b: a refund order gets ONE effect (LG-7), and the provider refund object it names is what B4a's external-refund path reads to decide the refund was ours. A duplicate asserting a DIFFERENT refund object is therefore not a replay — it is a second movement of money trying to reuse the first one's key, and accepting it would leave one of the two provider refunds accounted for by nothing.

### `semanticPayloadEqual`

semanticPayloadEqual compares only the fields semanticPayloadFields declares.

### `grantColumns`

grantColumns is the projection every lot read uses.

`provenance` is part of it because LG-13c makes the restitution triple MANDATORY and LG-14b makes a replacement lot's provenance part of its specification. A projection that wrote provenance but never read it back would satisfy the write side of both rules while making neither checkable — and the join a finance query needs is exactly the one it would break.

### `txn.loadSpendableLots`

loadSpendableLots reads the wallet's lots that still hold value, in LG-10 order, under the wallet lock.

The ORDER BY mirrors LG-10's tuple exactly and the planner re-sorts in Go on the same rule. Two implementations of one order sounds redundant; it is not. The SQL order is what makes the index useful, the Go order is what LG-I13's determinism test can actually assert, and a conformance test compares them — so a collation surprise in Postgres or a comparator bug in Go shows up as a test failure rather than as two wallets allocating differently.

### `txn.activeHolds`

activeHolds is the amount held against each lot by ACTIVE or STRANDED authorizations.

It does NOT include refund reservations. Those are the lot's own `refund_reservation_state`, which `loadSpendableLots` excludes outright, with the wallet-level total in `reserved_refunds`. Anyone reading this for LG-3's full `reserved` figure must add that column.

STRANDED is included, and that is the whole point of AZ-1: STRANDED is ACTIVE with an alarm attached, the hold DELIBERATELY stays, and an allocation planner that ignored it would hand the same money to a second authorization while the first was still outstanding.

### `allocationSQL`

allocationSQL maps an allocation kind onto the LG-2 column it moves and the full `remaining` expression for that move.

The `remaining` expression is spelled out per kind, with the delta placed in the one term that changes, because a single Postgres UPDATE evaluates every SET expression against the OLD row: a recomputation that read `spend_allocations` after "updating" it would read the pre-update value and silently leave `remaining` one delta stale. Writing the six expressions out makes that placement visible in review instead of hidden in a helper, and the schema's `credit_grants_remaining_equation` CHECK fails the transaction if any of them is wrong.

A map rather than a switch so the set is enumerable: a new allocation kind with no entry is a missing key a test can find, whereas a switch's default case would move nothing and leave the identity intact but the lot wrong.

`restoration` is LG-2's only additive term. Every other kind accumulates into a column that `remaining` SUBTRACTS, so its column always grows too.

### `txn.applyAllocation`

applyAllocation records one allocation row and moves the lot's corresponding LG-2 column, recomputing `remaining` in the same statement.

`restoration` is the one ADDITIVE direction (LG-2's only `+` term), which is why `remaining` may exceed `original` — a downward correction adds to `restorations` rather than decrementing `spend_allocations`, so `spend_allocations` stays the record of what was actually charged.

The allocation row's UNIQUE (kind, source_id, grant_id) is the idempotency primitive: a replayed operation conflicts here rather than double-moving the column.

- `var storedAmount string`: Already applied — but only a MATCHING allocation is a replay. The stored amount and ordinal are compared, because a retry claiming a different share of the same lot for the same event is a divergent assertion, and returning nil for it would classify two different intents as one (LG-7's rule, applied to the allocation rather than to the effect).
- `` tag, err = t.tx.Exec(ctx, fmt.Sprintf(` ``: The UPDATE is WALLET-SCOPED and its affected row asserted. Without the predicate a lot belonging to another wallet could be mutated while THIS wallet's aggregates moved — both wallets end up wrong and this one's equations still balance. The composite FK on grant_allocations makes that unrepresentable; this is the second lock on the same door.

### `txn.trackLotDelta`

trackLotDelta accumulates the wallet-level `grant_remaining_total` movement a lot allocation causes. `restoration` raises it; every other kind lowers it.

## externalrefunds.go

External refunds, and the dispute queries the ops surface reads (B4a).

The seam with disputes.go is the ECONOMIC EVENT: a chargeback is money the provider took while we argue about it, and a refund is money we agreed to give back. They share the reversal shape (txn.applyReversal) and almost nothing else — their own keys, their own aggregate on the deposit, and only one of them freezes.

### `Store.InternalRefundExists`

InternalRefundExists reports whether one of OUR refund orders already accounts for a provider refund object.

The answer is in the ledger: a refund order's `refund_debit` effect names the provider refund id in its payload. An effect written without that id would look external here and be reversed a second time.

### `Store.ApplyExternalRefund`

ApplyExternalRefund reverses one provider refund object we did not issue.

Same reversal SHAPE as a dispute — revoke the reversed deposit's own lots first, residue to per-source debt — keyed to its own economic effect ([billing.ExternalRefundSource]) so a dispute on the same charge cannot double count it, and with NO freeze: a refund is a decision, not an adjudication (see billing.ReversalOrigin).

- `if owner, ok, oerr := t.refundOrderClaiming(ctx, cmd.Refund.Key()); oerr != nil {`: OUR OWN refund order may be the thing that produced this refund object, and this is the authoritative place that question is answered.

  The application layer asks it first, against a view read BEFORE the lock, which is one race wide: a refund created by our own saga microseconds ago is exactly the object a `charge.refunded` announces, and until the order binds its id "ours" and "external" are both still possible. Two failure modes follow, and they need different answers:

  - a refund an order ALREADY CLAIMS is not external at all. Reversing it would double-count it against the `refund_debit` that order wrote (or is writing), so it is a paging conflict rather than a wait: the caller had the registry available and asked anyway.
  - an order still IN FLIGHT on this deposit makes the classification undecidable, and revoking a lot whose remaining value is counted in `reserved_refunds` breaks LG-I3 into the bargain. Refused RETRYABLY and woken by the order's own resolution rather than by a timer.
- `source := billing.ExternalRefundSource(cmd.Refund.Key())`: The ledger key is the QUALIFIED refund key (MP-3).
- `settled, found, serr := t.externalRefundSettlement(ctx, cmd.Refund.Key())`: ALREADY SETTLED, and therefore not re-planned. This is a real replay path and it was a wedge.

  Everything below plans the reversal from the deposit's exposure AS IT IS NOW, and that input moves: this refund's own effect consumed some of it, and so did anything that landed after. So a second pass over a refund that is already settled computes a SMALLER amount and presents it under the same `(reversal, refund:<id>)` key — which LG-7 refuses, correctly, as a divergent financial statement. The refusal is not terminal, so the inbox retries it forever and the event never finishes:

  ```text
  a dispute holds exposure; a refund of 50 is deferred
  the dispute is WON; the compensation restores it and the refund applies 50
  the deferred event is woken and re-plans the same refund against what is
    left ... 40 ... and pages on the conflict, on every attempt, forever
  ```

  The idempotency is therefore asserted HERE rather than being left to `appendEffect`'s duplicate branch, because that branch can only compare what it is handed and by then the amount is already wrong. A refund object is ONE economic act with no second stage: once it is settled there is nothing further to decide about it, whatever the exposure has done since.

  It is asserted against `external_refund_settlements` and NOT against the ledger effect. The effect stores `min(refund, exposure)`, so it cannot say what the provider actually reported — and for a refund that found no exposure at all there is no effect to read (LG-7a forbids a zero-amount row), which left the fully-lost refunds with no replay protection whatever. The settlement row exists for every settled external refund and carries the provider's own figure, which is what LG-7's equality is actually about.

LG-7's EQUALITY, not merely its uniqueness, restated in full — because a bypass keeps only the comparisons it restates, and every one of these is a comparison `appendEffect` would have made.

- `if settled.DepositID != dep.DepositID {`: ATTRIBUTION. One provider refund object belongs to one deposit in one wallet, so the same refund id arriving against a different one is a bridge or provenance fault, not a replay; answering it from the stored row would report one deposit's reversal as another's. There is deliberately no "unless the stored attribution is blank" escape here: `appendEffect` compares a missing payload field as "" against a non-empty incoming id and refuses, so an escape would make the fast path strictly weaker than the path it replaces and would let a refund event for deposit B be marked handled by a reversal nobody can attribute.
- `if settled.Reconstructed {`: THE AMOUNT, compared EXACTLY against what the provider reported when we settled it — not against the reversal we applied.

  The two are different questions and only the first one is LG-7's. The applied reversal is capped by the exposure that happened to be left, so `refunded >= applied` proves only that the new figure is large enough to explain the old row; it does not prove the provider is replaying the same financial statement. On a refund of 100 that found 50 of exposure, a revision down to 60 still cleared that test and was absorbed silently, and a revision up to 120 was absorbed while the extra 20 of platform loss went unrecorded. A refund object is immutable at the provider, so ANY change to its amount is a conflict. A RECONSTRUCTED row is never replay authority, and it is refused BEFORE the comparison rather than inside it.

  The backfill could not know the refund's amount — that figure was never written down — so it recorded the applied reversal, which is a LOWER BOUND. Comparing equality against a lower bound proves nothing: a historical refund of 100 that reversed 50 is reconstructed as 50, and a provider reporting 50 then matches exactly while the original 100 is still unaccounted for. That is the same hole this whole change exists to close, so an equal-looking reconstructed row is MORE dangerous than an unequal one, not less.

  It therefore fails closed unconditionally and asks for a human. There is no automatic recovery: the authoritative figure is at the provider, and only an operator re-reading it can turn this row into one the ledger may trust.
- `if derr := t.assertObligationIncurredAt(`: `incurred_at` is what LG-11a orders repayment by, so a replay asserting a different one is a divergent intent about which obligation the next deposit pays off first.
- `if verr := t.assertReversalMatchesSettlement(ctx, source, settled); verr != nil {`: The settlement row and the ledger must agree, and this is the only place that can notice they do not. It is an invariant check rather than a refusal of the caller: the caller has done nothing wrong, and a disagreement here means one of two writes in a single transaction did not land, which is a fact about us.
- `if stray, found, sperr := t.settledReversal(ctx, source); sperr != nil {`: AN EFFECT WITHOUT A SETTLEMENT is not a new refund, and must not be treated as one.

  Reaching here means no settlement row exists, and the code below is about to plan this refund from current exposure as though it had never been seen. A `refund:`-keyed reversal effect already in the ledger contradicts that outright: the money moved once already. Anchoring a fresh settlement over it would mint replay authority from the amount the caller happens to be reporting now — and on the zero-exposure branch it would record `reversal = 0` while a positive reversal effect sits in the ledger.

  the schema's backfill closes this for every effect that exists when it runs. The window it cannot close is a CUTOVER: an older writer creating a reversal after the backfill's snapshot and before the new binary is everywhere. That window should not exist for this rollout, which is exactly why it is checked rather than assumed.
- `if refunded > dep.ReversibleExposure {`: UNDECIDABLE while an open dispute is holding the exposure this refund needs. This is the review finding that made the ordering fix insufficient.

  The cap below turns everything a refund cannot take into PLATFORM LOSS, and that classification is only true when the missing exposure is permanently gone — our fee, or an earlier refund. Exposure held by an OPEN dispute is not gone: winning it puts the credit back. Applying a truncated reversal anyway fixes the refund's ledger effect at the smaller amount, and LG-7's one-effect-per-refund-object rule then makes the remainder unclaimable forever:

  ```text
  exposure 100; a partial dispute debits 60          → exposure 40
  a refund of 80 applies 40 and calls 40 loss        → exposure 0
  the dispute is WON and compensates 60              → exposure 60
  ...and the customer keeps 60 of credit for a payment 80 of which is
     back on their card.
  ```

  So it is refused, RETRYABLY, and the inbox brings it back: `failed` events are retried on a capped backoff forever, so the refund settles for its full amount once the dispute resolves — as credit revoked if it was won, as genuine platform loss if it was lost. Nothing is decided while both answers are still possible.

  A DISPUTE truncated by a refund correctly books loss, because a refund is a decision and is never given back. A dispute truncated by another open dispute waits for the same reason as this refund; see SettleDispute.
- `plan, perr := billing.PlanDisputeReversal(refunded, dep.ReversibleExposure)`: Same cap as a dispute, for the same two reasons: the refund includes our fee (which is revenue we lose, not credit the customer held), and an earlier reversal may already have taken the exposure back.
- `if serr := t.recordExternalRefundSettlement(`: Nothing left to take back, and — because of the refusal above — nothing an open dispute might give back either. What remains is our fee: the customer is being refunded the gross in more than one step, and the last step covers money that was never credit. Recorded by the caller as a handled event; writing a zero-amount effect is forbidden outright (LG-7a).

  The deposit is still returned: a store method that answers with a zero aggregate on a legitimate no-op invites a caller to read it as one.

  The SETTLEMENT is still written, and this is the case that most needs it. A refund that reversed nothing is entirely platform loss and leaves no ledger row at all, so before this anchor existed it was the one outcome with no durable record anywhere: the same refund id could be presented again against a different deposit and the replay check could not see it, and the loss counter had nothing exactly-once to count against.
- `if serr := t.recordExternalRefundSettlement(`: The anchor, in the SAME transaction as the effect it describes. Written before either return below, so there is no path that applies a reversal and leaves the provider's own figure unrecorded — which is the state that made LG-7's equality uncheckable for this effect type.
- `final, ferr := t.lockDeposit(ctx, cmd.DepositID)`: The effect already existed, so the deposit's aggregate already moved with it in that transaction. Adding again would double-count the row while the ledger held one effect.

### `refundIncurredAt`

refundIncurredAt is the obligation's position in LG-11a's repayment queue.

The provider's own `created` is preferred over our clock, because that ordering decides which obligation the customer's next deposit repays first and the provider's timeline is the one a dispute or a refund is measured from. A zero falls back to the transaction clock rather than to the epoch, which would sort this obligation ahead of every other one forever.

### `txn.exposureHeldByOpenDisputes`

exposureHeldByOpenDisputes is how much of a deposit's exposure a dispute has taken and might still give back.

NON-TERMINAL and UNCOMPENSATED is the definition of "might still give it back". A LOST dispute's withdrawal is permanent, so its share of the exposure is gone and a reversal truncated by it is booking real loss; a WON one is compensated in the same transaction as its state change, so it never sits here uncompensated.

`exclude` is the dispute doing the asking, because a dispute must not defer to itself. It is empty for a refund, which is never one of these rows.

### `externalRefundSettlementRow`

externalRefundSettlementRow is one settled external refund: what the provider said it was worth, how that split, and where it was applied.

### `txn.externalRefundSettlement`

externalRefundSettlement reads the settlement anchor for a provider refund id.

GLOBAL, with no wallet predicate, because the row's key is global and so is `uq_ledger_effects_source`. A wallet-scoped lookup answered "never seen" for a refund id already settled in ANOTHER wallet, which skipped every check in the fast path and left the outcome to whatever `appendEffect` did with the eventual unique-constraint collision. The unique index means no second ledger row could be written either way, so the bug was never a double debit — it was that the same input produced a semantic conflict, an internal error or a duplicate classification depending on planning that should not have run at all.

### `txn.recordExternalRefundSettlement`

recordExternalRefundSettlement writes the anchor, in the same transaction as the reversal it describes.

It is written for EVERY settled external refund, including the one that reversed nothing because no exposure was left. That refund is entirely platform loss and has no ledger effect to key anything on — which is why the loss counter could only ever be a lower bound, and why a fully-lost refund used to be invisible to the replay check.

### `txn.assertReversalMatchesSettlement`

assertReversalMatchesSettlement checks the ledger against the anchor.

The two are written in one transaction, so a disagreement is not a caller error and is not retryable — it is a fact about our own writes, and LG-I5 says the effect is immutable, so nothing here can repair it. It is raised as an invariant so it pages as one.

The sign is part of the check. A reversal is stored NEGATED (see [txn.applyReversal]), and reading it through `abs()` — as this path used to — turns a malformed positive row into a plausible magnitude and accepts it. A reversal effect that is zero or positive is not a reversal.

- `return nil`: A refund that reversed nothing correctly has no effect (LG-7a).
- `if stored.WalletID != settled.WalletID {`: The WALLET, which the caller-facing check above cannot stand in for. That one compares the settlement against the wallet this transaction holds; this one compares the settlement against the wallet the MONEY AUTHORITY says the reversal belongs to. A row where the settlement and the request agree on W1 while the effect sits in W2 passes every other check here and is still a reversal reported against the wrong wallet.

### `storedReversal`

storedReversal is a `reversal` effect as the ledger holds it: the MAGNITUDE of the movement, the wallet it belongs to, and the deposit its payload asserts.

### `txn.settledReversal`

settledReversal reads the `reversal` effect under a source key, if there is one.

GLOBAL by `(effect_type, source_id)`, which is the scope of the unique constraint that makes the row exist at most once — the wallet is returned for comparison rather than used as a predicate, so a key already used in another wallet is SEEN instead of silently missed.

The stored amount is required to be NEGATIVE. Reversals are written negated, so a zero or positive row is a corrupt effect rather than a small one, and the `abs()` this query used to apply would have laundered it into a valid-looking magnitude.

### `disputeListingProjection`

disputeListingProjection is the SELECT both listings share.

Shared because the two differ only in their WHERE and ORDER BY, and the scan below has thirty columns in a fixed order (disputeColumns' 25 plus the listing projection's five): a second copy is a second place for that order to drift, and the failure mode of a drifted scan is a money figure landing in the wrong field.

The wallet's state arrives through SCALAR SUBQUERIES rather than a JOIN, which is not a style choice: `disputeColumns` is unqualified so every other read can share it, and `wallets` also has `wallet_id`, `org_public_id`, `created_at` and `updated_at` — a join would make four of the projection's columns ambiguous and the query would not run at all.

### `Store.ListDisputes`

- `before = q.Now.Add(-q.MinAge)`: The age cutoff goes into the QUERY, not into a loop after it. Filtering in Go would filter rows the LIMIT had already discarded, so an age filter over a backlog of young disputes would answer with an empty list — indistinguishable from "nothing is open".

### `Store.ListDisputesForReread`

ListDisputesForReread is the sweep's candidate query. See billing.DisputeStore.ListDisputesForReread for why its candidate set and its ordering both differ from the ops listing's.

- `attemptedBefore := q.Now.Add(-q.RetryAfter)`: A NULL `last_reread_at` sorts first and is never suppressed: a dispute the sweep has never looked at is the one it most needs to look at.

### `Store.StampDisputeReread`

StampDisputeReread records an ATTEMPT, which is why it runs whether the attempt succeeded or not.

A stamp only on success would leave a dispute the provider cannot answer for at the head of the queue forever, and a handful of those would starve every other candidate — the same starvation the stamp exists to prevent, reached from the other side.

### `Store.DisputeGauges`

DisputeGauges answers the alert signals as AGGREGATES. See billing.DisputeStore.DisputeGauges.

### `scanDisputeListings`

scanDisputeListings reads the shared projection.

### `Store.RecordDisputeOpsAction`

RecordDisputeOpsAction audits an operator verb against a dispute.

### `txn.wakeDeferredWithdrawals`

wakeDeferredWithdrawals makes the inbox events waiting on THIS deposit due immediately.

It runs in the transaction that produces a verdict, because a verdict is the only thing that can change a deferred withdrawal's answer. Without it the only path back is a timer, and no interval is both prompt enough to settle a refund quickly and cheap enough to run for the months a chargeback can last.

It is DEPOSIT-SCOPED and index-backed, which the first version was not: it matched the refusal code across the whole table, so every unrelated verdict woke every blocked withdrawal in the deployment — one verdict became a scan plus a provider call per blocked row, and the total work grew as blocked × verdicts rather than as blocked. `payment_events.blocked_on_deposit_id` is written by the inbox when it records the wait, so the wakeup can name its rows instead of searching for them, and this runs inside a money settlement's transaction where a table scan is the last thing that belongs.

### `txn.recordOpsAudit`

recordOpsAudit writes an audit row INSIDE a settlement's transaction, with the settlement's own outcome filled in.

The caller supplies the action, the actor and the reason — who is doing this and why — and this fills in WHAT HAPPENED, because the caller does not know it until the transaction is nearly over and an audit row describing an intention is worth much less than one describing an effect.

## feeschedules.go

Fee schedules (plan D4, LG-27): the versioned, effective-dated pricing policy a deposit quotes against, plus the exact-rational parse that keeps the rate out of a float64.

### `Store.ActiveFeeSchedule`

ActiveFeeSchedule returns the schedule covering `at`.

`percentage_rate` is read as TEXT and parsed into an exact rational, never scanned into a float64. numeric(9,6) renders as a fixed six-digit decimal, so "0.055000" becomes 55000/1000000 exactly — whereas a float64 scan would make 0.055 an approximation and every fee derived from it off by a fraction of a cent that rounding sometimes turns into a whole one.

The TIER (P2): a `personal` or `organization` schedule covering the instant is preferred over the `any` one, and `any` is the fallback rather than a second candidate — `launch-usd-v1` keeps pricing every subject until finance inserts a tier row. Two tiers never compete: the query admits exactly the caller's tier and `any`, and orders the tier first.

### `parseDecimalRational`

parseDecimalRational turns a plain decimal string into an exact rational.

"0.055000" → (55000, 1000000). No float ever appears. The denominator is 10^(fraction digits), which for numeric(9,6) is at most 1e6 — comfortably inside int64 and inside the mulDiv headroom the fee computation needs.

- `den = 1`: The numerator is every digit with the point removed; the denominator is 10^(fraction digits). "0.055000" therefore becomes 55000 / 1000000.
- `if acc > 1e17 {`: 1e17 bounds the accumulator well inside int64 while covering every rate a numeric(9,6) column can hold, and the check runs BEFORE the multiply so it cannot overflow on the way to detecting overflow.
- `if acc > 1e17 {`: AND AFTER THE LAST DIGIT, which the pre-multiply check cannot see: a value that crossed the bound on its final digit left the loop with an accumulator the check never examined.

## freezeholds.go

The freeze, as a set of named holds (B4a; see billing.FreezeHoldKind for why a reason string could not do the job).

`wallets.frozen_at` / `frozen_reason` stay as the MATERIALIZED view of that set, for the reason every other aggregate on that row is materialized: the admission path reads the wallet under one lock and must not need a join to answer "is this org frozen". The holds table is the history; the columns are the current answer; and the two are written in the same transaction, so they cannot drift.

### `Store.AcquireFreezeHold`

AcquireFreezeHold is the typed freeze operation (LG-20 op 12, B4a shape).

It writes no ledger effect — a freeze moves no money — and it bumps `freeze_epoch` only on the transition into frozen (AZ-34): the epoch invalidates every outstanding status lease with a lower epoch, and doing that twice for one freeze would invalidate a second round of leases for no reason.

- `return billing.FreezeResult{}, billing.ErrInvalidRequest(`: A DISPUTE hold is internal. It is taken by the reversal path, keyed on the reversal's own id, inside the transaction that applies the debit and with the wallet already locked — so the key and the wallet cannot disagree.

  Exposing it here would let any caller attach a dispute id to any wallet, and the active-hold key is global (a dispute id is global at the provider), so the FIRST caller would win: the real chargeback would then find the hold owned by a foreign wallet and refuse forever. The generic verb therefore refuses the one kind whose key is not the caller's to choose.

### `Store.ReleaseFreezeHold`

ReleaseFreezeHold releases one hold, or every hold under an audited override.

The wallet is thawed exactly when the LAST hold goes: "unfreeze only if no other open dispute holds the wallet" is not a check this code performs, it is the shape of the data.

### `Store.ListFreezeHolds`

ListFreezeHolds returns a wallet's holds, active first and oldest first inside each group. It backs the ops surface's "why is this wallet frozen".

### `txn.acquireFreezeHold`

acquireFreezeHold is the in-transaction half, so a dispute settlement can take the hold in the SAME transaction as the reversal it belongs to.

That atomicity is the point: a debit committed without its freeze would leave a wallet that has been charged back and is still admitting traffic, and a freeze committed without its debit would refuse a customer for a reversal that has not happened. Neither is recoverable by a retry, because the retry has no way to know which half landed.

- `if cmd.Kind == billing.FreezeHoldDispute {`: THE OVERRIDE, HONOURED.

  A dispute stays open at the provider for weeks after an operator decides this customer should keep trading. Every redelivery of `charge.dispute.created`, and every reconcile sweep that re-reads the dispute, arrives at the same true conclusion — "this dispute is open" — and the first version of this function acted on it and re-froze the wallet. The operator's audited decision was undone by a retry, with nothing in the logs that looked like a decision.

  Only DISPUTE holds are suppressed. The other kinds are placed by an explicit caller — an org.deleted lifecycle freeze, an operator's own manual freeze — and an explicit request to freeze must be honoured even after an earlier override; a deleted org that keeps trading because somebody once thawed it is a worse outcome than a re-freeze. It is also bounded IN TIME by the withdrawal it covers — see billing.AcquireFreezeHoldCommand.OverrideFloor for the inquiry-that-escalates sequence that makes an unbounded suppression wrong.
- `if overridden && overrideVersion >= cmd.OverrideFloorVersion {`: `>=` rather than `>`: equality would mean the override and the withdrawal were decided at the same wallet version, which the lock makes unreachable — every transaction on this path mutates the row and therefore advances it. It is written this way so that IF it ever happened, the operator's decision wins rather than being silently discarded.
- `` tag, err := t.tx.Exec(ctx, ` ``: ON CONFLICT against the PARTIAL unique index — the predicate is repeated so Postgres can infer it. A conflict means an ACTIVE hold already exists for this (kind, key), which for a redelivered dispute event is the ordinary case.
- `var owner string`: The hold exists. Whose? A dispute id is global at the provider, so an active hold under this key on ANOTHER wallet means the same chargeback is being attributed to two subjects — one of which is wrong, and neither of which we can pick. The refusal is what stops a foreign dispute from silently sharing another org's freeze.

### `txn.releaseFreezeHold`

releaseFreezeHold is the in-transaction half of the release.

- `` tag, err := t.tx.Exec(ctx, ` ``: WALLET-SCOPED, so a release cannot clear a hold on another subject even if the caller names the right key. `released_at IS NULL` makes the second release of one hold a no-op rather than a rewrite of history — the trigger would RAISE on a second stamp, and a RAISE would abort a transaction that is otherwise a correct replay. `t.now`, not `cmd.Now`: the release stamp comes from the TRANSACTION's clock, sampled after the lock, exactly as the acquire's does. A caller-supplied instant decides whether `released_at >= placed_at` holds — a zero or stale one makes the constraint fail on every retry, and a future one records a release that has not happened yet while clearing the freeze now.
- `out.RemainingHolds, err = t.countActiveFreezeHolds(ctx)`: Nothing to release: either the hold was released already (a redelivered close, which is the ordinary case) or it never existed. Either way the frozen columns are LEFT ALONE. Deriving "no holds, so thaw" from a release that released nothing is how a wallet frozen by a hand-written UPDATE — or by a bug — would be thawed by an unrelated dispute closing.

### `txn.forceReleaseFreezeHolds`

forceReleaseFreezeHolds is the audited operator override.

It releases EVERY active hold and clears the frozen columns unconditionally, which is the one path that can resolve a `legacy` hold or a wallet frozen before this table existed. It is deliberately not reachable without an actor and a reason (billing.ReleaseFreezeHoldCommand.Validate).

- `` rows, err := t.tx.Query(ctx, ` ``: `force_released` is stamped here, and it is what stops the next redelivery from undoing this decision: the dispute is still open at the provider, so the settlement would otherwise re-derive the freeze and place a fresh hold. The marker is per hold, so the override covers the disputes it was granted for and not a future one.
- `t.freezeReasonMoved = true`: The wallet row must be TOUCHED whenever holds move, so that `version` advances. It is the causal token the override comparison rests on, and a release that left the version alone could share a version with the debit that came after it — which is exactly the ambiguity moving off timestamps was for.
- `t.bumpFreeze = true`: AZ-34: an UNFREEZE bumps the epoch too. A lease issued while the wallet was frozen carried status FROZEN, and leaving it valid would keep refusing traffic for an org that is no longer frozen.

### `txn.syncFreezeColumns`

syncFreezeColumns makes `wallets.frozen_at` / `frozen_reason` agree with the hold set, and reports the transition.

The reason always names the OLDEST ACTIVE hold, so it never names a hold that has been released: a frozen wallet whose reason says "dispute A" after A was won and B is still open would send an operator to the wrong dispute.

- `` if _, err := t.tx.Exec(ctx, ` ``: Still frozen, different owner. Not a transition — no epoch bump, because no lease's answer changes — but the reason is re-pointed at whoever holds it now.
- `t.freezeReasonMoved = true`: The wallet row was touched, so the flush must run: without a dirty marker the UPDATE above would be the only write and `version` would not move, leaving a caller's cached copy claiming a reason that is no longer true.

### `txn.freezeHoldOverride`

freezeHoldOverride reports the wallet VERSION at which an operator's audited override last released this exact hold.

The version is what the caller needs, not a boolean: an override only covers what had already happened when it was granted (see OverrideFloorVersion). The LATEST one wins, because a second override is a second, better-informed decision.

Wallet-scoped on purpose: an override granted on one subject's wallet says nothing about another's, and a global read would let one org's override suppress a freeze that belongs to somebody else's chargeback.

### `disputeFreezeReason`

disputeFreezeReason is the single place a dispute's hold reason is spelled, so the writer and every reader agree.

### `freezeHoldForDispute`

freezeHoldForDispute is the hold a dispute takes: kind `dispute`, keyed on the provider's dispute id, so the release can only ever clear its own.

`debitVersion` is the wallet version this dispute's withdrawal was decided at, and it bounds any audited override (see OverrideFloorVersion). Zero means nothing has been withdrawn under this id yet — an inquiry — and an override there covers everything the operator could have known about.

## grants.go

### `Store.CreateGrant`

CreateGrant creates one lot and its balancing ledger effect.

LG-20a: every effect-writing operation states its BALANCING lot mutation. A signed effect with no stated mutation cannot satisfy LG-1 — the amount alone tells the ledger nothing about which lot moved — so the lot and the effect are written in the same transaction and the wallet's aggregates move by exactly the same figure.

Idempotency is on `source_key` (UNIQUE). A duplicate with an equal specification returns the stored lot; a duplicate with a different amount or kind is a 409, because two different lots under one natural key is two different financial facts.

- `return billing.Grant{}, billing.ErrInvalidRequest(`: LG-13/LG-14/LG-28d: a restitution, a correction credit and a transferred lot are not unused purchases, so the 24h unused-refund window cannot attach to them. Refused rather than silently dropped: silently dropping it would make the caller believe it had set a window that does not exist.
- `existing, lerr := scanGrant(t.tx.QueryRow(ctx,`: A replay answers from the stored lot without attempting a write. The comparison is the whole LG-7 core, not a subset — see replayGrant.
- `` created, ierr := scanGrant(t.tx.QueryRow(ctx, ` ``: ON CONFLICT DO NOTHING + re-read, the same shape as appendEffect, applyAllocation and the debt movements — not the bare INSERT this used to be.

  `credit_grants.source_key` is GLOBALLY unique, but `withWallet` serialises on the WALLET, so two CreateGrant calls sharing a source_key across DIFFERENT subjects hold different locks and race freely. The loser's unique violation was not in translateCommitError's rule table, so it surfaced as an opaque ErrInternal — a 500 on what is either an idempotent replay (same wallet: return the stored lot) or a genuine LG-7 conflict (different wallet: 409 + page). Neither of those is an internal error, and a 500 is the one answer a caller retries forever.
- `raced, rerr := scanGrant(t.tx.QueryRow(ctx,`: Lost the race. The winner committed between our SELECT and our INSERT (ON CONFLICT waited on its speculative-insertion lock), so under READ COMMITTED this re-read sees it. Same answer as the replay branch above: equal terms return the stored lot, unequal terms are the conflict.
- `return billing.ErrInternal("re-read grant after source_key conflict", rerr)`: Not reachable through the unique index: DO NOTHING returned no row, so a row exists. Fail closed rather than inventing one.
- `effectType := billingcontract.EffectDepositCredit`: The balancing mutation, stated (LG-20a): the lot's `original` IS the effect amount, so grant_remaining_total moves by the same figure.
- `return billing.ErrInvariant("LG-20a",`: The lot did not exist (checked above) but its effect does. That is not a replay — a replay returns the stored lot and never reaches here — it is an effect with no lot to balance it, which means LG-1 held only because the effect's amount happened to match something else. Fail closed rather than creating a SECOND lot for an amount the ledger has already counted.

### `replayGrant`

replayGrant answers a CreateGrant that found an existing lot under its `source_key`: equal terms return the stored lot, unequal terms are LG-7's 409 + page.

The comparison is the lot's WHOLE immutable specification, not just its kind, amount and wallet. LG-7's "equal ⇒ stored, unequal ⇒ conflict" only means anything if the compared core covers everything the operation commits to, and the terms it used to skip are money: a different `expires_at` is a different amount of USABLE credit (LG-13a and LG-14's whole point is that handing back already-expired money is not restitution), a different `spend_priority` changes which lot LG-10 spends first, and a different `original_lot_id` or provenance breaks the join LG-I9 and every finance query rely on. A retry that changed any of them was answered "already applied", and the caller had no way to learn that materially different credit exists under its key.

Absent timestamps render as "none" rather than as a zero, so "never expires" and "expired at the epoch" stay distinguishable — collapsing them would make the strongest possible difference in a lot's terms invisible to the check.

Every comparison is made at the STORED representation's fidelity, which is the difference between a check and a source of false conflicts:

- timestamps round to microseconds (renderTerm), because that is `timestamptz`'s resolution. Comparing at nanosecond precision would refuse a perfectly ordinary replay whose ExpiresAt carried sub-microsecond digits, since the database rounded what it stored and the request did not.
- provenance is compared by POSTGRES, as `jsonb = jsonb`. Round-tripping it through Go's `any` would decode every JSON number to float64 and silently equate values that differ past 2^53 — turning an LG-7 conflict into a false replay, which is the worse direction of the two.

- `if existing.CountsAsPurchasedPrincipal != cmd.CountsAsPurchasedPrincipal {`: The aggregate movement is part of the assertion too. It is not a lot term in the LG-2 sense, but it decides whether this lot's `original` counted toward the wallet's `purchased_principal` — so a retry that flips it is asking for a different financial outcome, and answering it with the stored lot tells the caller an aggregate moved when it did not.
- `var expiresEqual, refundableEqual, provenanceEqual bool`: The three terms whose STORED form differs from their in-memory form are compared BY POSTGRES, against the stored row, in one round trip.

  Doing this in Go was wrong in both directions and in a way that is easy to get subtly wrong twice:

  - `timestamptz` keeps MICROSECONDS. A Go-side comparison at nanosecond precision refuses an identical retry whose term carried sub-microsecond digits, because the database dropped them and the request still has them. Rounding in Go is not the fix either — the driver TRUNCATES, so a `Round` disagrees with storage in exactly the cases it was added for. Letting Postgres coerce the parameter makes the comparison happen at storage fidelity by construction, so it cannot drift from whatever the driver and the column actually do.
  - `jsonb` holds numbers as `numeric`. Round-tripping provenance through Go's `any` decodes every JSON number to float64, so two integers that differ past 2^53 compare EQUAL — turning an LG-7 conflict into a false replay, which is the worse direction of the two.

  `IS NOT DISTINCT FROM` rather than `=` on the timestamps: both sides are nullable, and NULL means "never expires", which must compare equal to itself rather than to nothing.

### `renderProvenance`

renderProvenance is for the ERROR MESSAGE only. It is deliberately not the comparison — that is done in Postgres — because a lossy rendering is fine for a human reading an alert and is not fine for deciding whether money moved.

### `renderTerm`

renderTerm prints an optional term for the ERROR MESSAGE. Like renderProvenance, it is deliberately not the comparison — that is done in Postgres, at storage fidelity — because a rendering good enough for a human reading an alert is not good enough for deciding whether money moved.

An ABSENT term prints "none", never a zero time: "never expires" and "expired in 1970" are opposite facts about a lot's money, and printing both as a zero would make the strongest possible difference in a lot's terms unreadable in the very message that reports it.

### `Store.ExpireGrant`

ExpireGrant is LG-20 op 10. Idempotent on grant_id via the effect key ('expiry_debit', grant_id).

LG-15: expiry MUST NOT reduce outstanding_debt. Expiring credit does not forgive debt — a later deposit still repays the debt first — and the opposite rule would turn "let the credit lapse" into a debt-avoidance strategy.

A lot that has not lapsed is refused.

- `res = billing.EffectResult{Duplicate: true}`: Nothing to expire. Not an error: an expiry sweeper legitimately revisits a lot that a spend has already emptied.
- `holds, herr := t.activeHolds(ctx)`: A lot with live holds cannot expire out from under them: releasing a hold against an expired lot would drive the lot negative, and LG-2 forbids that outright.
- `if lot.RefundReservation == billing.RefundReservationPending {`: A refund reservation is the other claim on this lot's remaining value, and LG-3 counts it in `reserved` exactly as a hold is counted. LG-25 marks the lot REFUND_PENDING under the wallet lock BEFORE Stripe is called, so the value is spoken for while the saga is in flight; expiring it would mean the settling refund had nothing left to debit.

  It defers on the SAME terms as the holds check above — refused WITHOUT writing anything — and that is the load-bearing half. Expiry is idempotent on ('expiry_debit', grant_id), a key that admits exactly one record per lot. A partial expiry recorded against a reserved lot would burn that key permanently, so the remainder could never expire once the reservation cleared: the lot would sit spendable-but-lapsed forever, with LG-1 holding throughout and nothing downstream to notice. Leaving the operation unrecorded is what lets the next sweep simply retry it.
- `if !lot.Expired(t.now) {`: The write is irreversible, so the term is checked here rather than trusted from the caller, against the clock read under the wallet lock.

### `Store.ListGrants`

ListGrants returns every lot on the wallet in LG-10 order, including exhausted ones, for the reconciliation and support surfaces.

- `` rows, err := s.pool.Query(ctx, ` ``: A subquery rather than a JOIN: `grantColumns` names its columns unqualified, and `wallets` also has a `wallet_id`, so a join would make the reference ambiguous. Qualifying the projection instead would mean keeping two copies of the column list in step.

## inboxstore.go

The Postgres implementation of the payment-event inbox.

Two properties are worth stating up front because everything below serves them:

- the CLAIM is a renewable lease, taken with `SKIP LOCKED` so N workers never queue behind each other. A worker that dies mid-effect leaves a `processing` row whose lease expires and which the next drain re-claims.
- the claim is NOT the exactly-once guarantee. That comes from the ledger's `(effect_type, source_id)` uniqueness (LG-7), which is why re-claiming an event whose effect already landed is harmless rather than a double credit. A claim that tried to be the guarantee would have to be released before the effect (double credit) or after it (lost credit); there is no third option, and the donor's claim table chose "before" and papered over it with a scanner.

### `Store.InsertInboxEvent`

InsertInboxEvent stores a verified event.

`ON CONFLICT DO NOTHING` rather than the donor's bare INSERT-and-read-the- unique-violation. The donor's shape works, but it forces every caller to classify a driver error as "duplicate" or "real", and a `pgconn.PgError` code comparison is a fragile place for the difference between "200 OK, already have it" and "500, retry" to live. `RowsAffected` says the same thing without interpreting an error.

A duplicate is emphatically NOT an error. Stripe redelivers on any non-2xx and on its own schedule; a redelivery is the normal case, and the whole exactly- once story assumes it happens.

### `Store.ClaimInboxEvents`

ClaimInboxEvents takes a renewable lease on up to `limit` due events.

The eligibility predicate is the interesting part:

```text
state IN ('received','failed')                     -- never claimed, or retryable
  OR (state = 'processing' AND claim_expires_at <= now)  -- lease expired
```

The third disjunct is what makes the crash-between-claim-and-effect kill point recoverable. Without it a worker that died after claiming would strand the event forever, which is exactly the donor's failure mode: its claim was permanent, so a crashed handler meant the credit never landed and only a separate 30-minute scanner over PENDING transactions eventually noticed.

`FOR UPDATE SKIP LOCKED` so N drains take disjoint batches without queueing.

### `Store.FinishInboxEvent`

FinishInboxEvent marks a claimed event processed.

The claim fields are CLEARED, so a `processing` row always means "someone is working on this" and never "someone once was". A processed row that still carried a lease would show up in every stuck-event query as a false positive.

The write is FENCED on the caller's claim — owner and generation both. The gap that leaves otherwise is ordinary rather than exotic: a worker whose lease expires mid-effect has its event re-claimed by the next drain, and its own Finish then lands afterwards. Keyed on the event id alone that late write would mark PROCESSED an event the current worker is still processing (whose effect may yet fail) or, worse, clear a claim an operator's replay had just taken. Both are silent: the row looks handled and the money has not moved.

Zero rows is not an error condition in the database sense but it IS one the caller must hear about, because "I finished this" and "somebody else owns it now" lead to different logs and different metrics.

- `return billing.ErrInvalidRequest("an inbox event cannot be finished without an outcome")`: Unreachable from this repository — every call site names one — and asserted because an event finished with no outcome is the state the column exists to eliminate.

### `Store.FailInboxEvent`

FailInboxEvent records a retryable failure and schedules the next attempt.

The reason is MANDATORY (a table CHECK enforces it too). A failed event with no reason is one an operator can only guess about, and the ops surface exists precisely so nobody has to.

Fenced on the same claim as Finish, and the case it protects is the sharper of the two: an operator replays a stuck event, and a stale worker's failure then lands on top — resetting the state to `failed` with a backoff and making the replay look like it did nothing.

- `` tag, err := s.pool.Exec(ctx, ` ``: `blocked_on_deposit_id` is written on every failure, including as NULL: a failure that is not a wait must CLEAR a previous wait, or an event that was once deferred and now fails verification would still be woken by a verdict it no longer has anything to do with.

### `truncateError`

truncateError bounds what goes into `last_error`.

A provider error message can be long, and this column is read by an ops endpoint that lists many rows. Bounded at insert rather than at read, because the unbounded version is what makes a listing response arbitrarily large.

- `return strings.ToValidUTF8(s[:max], "") + "…(truncated)"`: Cut on a character boundary: PostgreSQL refuses invalid UTF-8, and the write that records the failure would then fail too.

### `Store.InboxBacklog`

InboxBacklog counts the events received at or before `cutoff` that are not processed, and names the oldest. Counted in SQL so a backlog longer than any listing page is reported at its real size.

### `Store.ListInboxEvents`

ListInboxEvents backs the ops surface.

An empty `States` means "everything not processed", because that is the question an operator actually asks. An event stuck in `processing` because its worker keeps dying and one stuck in `failed` because the command keeps refusing are the same operational problem, and making the caller enumerate both would let one be forgotten.

### `Store.ReplayInboxEvent`

ReplayInboxEvent re-opens a non-processed event and audits the action.

It is idempotent BY CONSTRUCTION, not by checking: the command it re-triggers is keyed on the deposit, so the ledger refuses a second effect (LG-7) regardless of how many times an operator presses the button. That is the only property that makes a replay button safe to expose at all.

A `processed` event is refused. Replaying one would not double-credit — the ledger stops that — but it would say something false in the audit log ("this needed replaying") and hide the real problem, which is that a processed event did not have the effect the operator expected. The right tool for that is a repair command, and it is not this.

## lapsed.go

### `lapsedCreditSQL`

lapsedCreditSQL is LG-4's `lapsed` term for one wallet: value still on the books in lots whose term has elapsed, minus what live holds name on them.

It is the exact complement of what [txn.loadSpendableLots] offers admission, so `ledger_balance - reserved - lapsed` is what an Authorize can plan against. The two exclusions keep a unit from being subtracted twice: a held unit is already in `reserved_authorizations`, and a REFUND_PENDING lot is already in `reserved_refunds`.

Every surface that computes `available` uses this one fragment. `walletID` and `now` are SQL expressions (a column reference and a bind parameter), never values.

### `availableSQL`

availableSQL is LG-4 over a wallet alias, for the queries that compare or render `available` without loading a [billing.Wallet].

### `scanWalletWithLapsed`

scanWalletWithLapsed scans the wallet projection, then a `lapsedCreditSQL(...)::text` column, then `extra`.

### `txn.loadLapsed`

loadLapsed fills the locked wallet's LapsedCredit.

It is a statement of its own rather than part of the `FOR UPDATE` read. A locking read that waited re-reads only the wallet row it waited for; a subquery beside it still sees the lots as they were BEFORE the wait, so the two halves of `available` would describe different moments.

### `Store.ListLapsedGrants`

ListLapsedGrants returns lots an expiry can be written for now, oldest term first.

The lots ExpireGrant would defer (live holds, a refund reservation, a frozen wallet) are left out by the query, so a page of deferred lots can never keep the lots behind them from being reached.

### `Store.LapsedCreditTotals`

LapsedCreditTotals is the whole deployment's lapsed credit that is still on the ledger, with no page bound. It includes the lots an expiry has to wait for.

## lifecycle.go

### `mustJSON`

mustJSON marshals a provenance map. It cannot fail for a map[string]any of scalars, and a panic here would be a programming error in a literal rather than a runtime condition.

### `Store.ApplyLifecycleEvent`

ApplyLifecycleEvent consumes one BS-16 fact.

Three things happen in one transaction, and all three matter:

1. the event is recorded under its (kind, subject, event_id) key, so a redelivery is a duplicate rather than a second application;
2. the BS-11 decision is taken with the RECORDED subject_version in hand, so a delayed org.created or org.unarchived cannot resurrect a deleted or merged-away projection — at-least-once delivery makes that redelivery a certainty rather than a risk;
3. a REFUSAL is written down. BS-11 requires it: a silently-dropped lifecycle event is indistinguishable from one that never arrived, and the two need different operator responses.

- `` if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1), hashtext($2))`, ``: Serialise per subject so two events for one org cannot interleave their read-decide-write.

### `Store.applySubjectState`

applySubjectState writes the projection and the wallet-side consequences.

- `` if _, err := tx.Exec(ctx, ` ``: BS-16: provision the wallet in activation state DISABLED. PP-7: a wallet MAY exist for a failed provisioning intent provided the core org row exists — it sits DISABLED with a zero balance, which is the same state every unenrolled org's wallet is in, so it is neither an orphan nor a liability.
- `` if _, err := tx.Exec(ctx, ` ``: BS-8: the wallet is FROZEN and TOMBSTONED, never deleted and never cascade-deleted. Deleting an org resolves to freeze + block new admissions + route any residual balance through an audited manual transfer or write-off — which is why the residual is left in place here rather than zeroed.

  The wallet may legitimately not exist (BS-11b's delete-before-create tombstone), so this is an UPDATE with no row count assertion.
- `` if _, err := tx.Exec(ctx, ` ``: The LIFECYCLE HOLD, in the same transaction as the freeze it explains.

  Without it this freeze would be one no hold accounts for, and the first dispute to close on that wallet would find an empty hold set and thaw a DELETED org. A won chargeback does not un-delete an organisation, and the only thing that stops it is the hold being there to be counted.

  INSERT ... SELECT from `wallets` rather than a bare INSERT, because the wallet may legitimately not exist (BS-11b) and the composite FK would refuse. The key is the subject id, so a delete followed by a merge does not accumulate two holds for one lifecycle.
- `if err := s.recordAliasTx(ctx, tx, billing.RecordAliasCommand{`: BS-9/BS-12: the merge records an ALIAS, it never rewrites a financial row's billing_subject_id. The residual value and debt move as explicit audited effects under one merge_id (LG-28), which is B4a/D-phase work; the alias is what makes the losing subject resolvable afterwards.
- `}`: recorded in the event log above; no wallet change

### `Store.SetFreeze`

SetFreeze is LG-20 op 12: the MANUAL freeze verb. It writes no ledger effect and bumps freeze_epoch (AZ-34).

It operates on one hold — `manual:operator` — rather than on `frozen_at` directly, and that is the B4a change with a consequence worth stating: an unfreeze here releases the OPERATOR's hold and leaves a wallet frozen if a dispute is still holding it. That is the intended answer. The alternative — letting a manual unfreeze clear a chargeback's freeze as a side effect — is the over-clearing this PR exists to close, and it would be reachable by an operator who only meant to undo their own action.

An operator who genuinely needs to clear somebody else's hold uses `Force`, which is audited and names every hold it released.

### `Store.ResolveAlias`

ResolveAlias implements BS-12c's three-valued resolver.

- `return "", billing.AliasUnknown, nil`: Never expected under BS-12b (the supersede and the insert share a transaction, so there is always exactly one active row). Reported as UNKNOWN, which the caller must treat as a P1 rather than as "provision a new subject".
- `return subject, billing.AliasGone, nil`: Deliberately NOT UNKNOWN. An unknown reference is what triggers a provisioning or new-subject path, so falling through would let a deprecated external id acquire a second wallet.

### `Store.RecordAlias`

RecordAlias inserts a new alias version.

### `Store.recordAliasTx`

recordAliasTx is BS-12b: the supersede and the insert occur in ONE transaction, and the transaction re-asserts EXACTLY one active row before commit.

The partial unique index gives AT MOST one active row, which is not the same guarantee — it permits ZERO. Superseding the old row and inserting the new one as two statements leaves a window in which the alias resolves to nothing, and a crash between them makes that window permanent: a silently unresolvable alias, which for an inbound Stripe or external reference means a payment that cannot be attributed to any subject.

- `var shadowed bool`: BS-15: an alias MUST NOT be created from a value that is already the canonical id of a DIFFERENT live subject — otherwise a merge alias could shadow a live wallet.
- `return billing.ErrInvalidRequest("superseding an alias requires an actor and a reason (BS-12a)")`: BS-12a: re-pointing an alias changes which customer a future inbound reference resolves to, so it is permitted but never silent.
- `` if _, err := tx.Exec(ctx, ` ``: The only in-place write BS-14 permits on an alias row, and only once.

## opsreport.go

The operator read surface (billing.OpsReportStore). Read-only, plain SQL, numerics scanned as text so no float ever stands in for money.

### `opsWalletColumns`

opsWalletColumns takes the instant that decides what has lapsed as $1.

### `likeEscaper`

likeEscaper makes a search term literal inside an ILIKE pattern.

### `Store.ListWalletsForOps`

ListWalletsForOps lists live wallets, most recently touched first.

- `limit := q.Limit`: One bound shared with the HTTP layer (billing.MaxWalletListLimit): an oversized limit is clamped to the ceiling, never silently to the default.
- `args = append(args, "%"+likeEscaper.Replace(needle)+"%")`: A literal search: %, _ and \ in the term are escaped so "org_" does not match every subject id (ILIKE's default escape is the backslash).

### `Store.ReadWalletForOps`

ReadWalletForOps returns one wallet, or (nil, nil) when none exists for the subject. Tombstoned wallets are returned: an operator asking about a specific subject wants the truth, not an absence.

### `Store.ListFeeSchedules`

ListFeeSchedules returns every schedule, the currently effective ones first and then by recency.

### `Store.OpsReport`

OpsReport aggregates the book. Each block is its own statement; the report is a snapshot for a human, not a ledger invariant, so it does not need to be one transaction.

- `` rows, err := s.pool.Query(ctx, ` ``: Wallets by activation state.
- `` rows, err = s.pool.Query(ctx, ` ``: Deposits by payment status.
- `` rows, err = s.pool.Query(ctx, ` ``: Credited deposits per day since the bound.
- `` rep.InboxByState, qerr = s.stateCounts(ctx, `SELECT state, count(*), '' FROM payment_events GROUP BY state ... ``: The inbox carries no money, so its amount is EMPTY rather than a zero that would read as "nothing owed"; the DTO passes amounts through unchanged.

## paymentmethods.go

Saved cards (plan P2): the projection of a wallet's Stripe payment methods.

Stripe is the authority for whether a card exists; this file adds the two facts the provider does not hold for us — which wallet the card belongs to (resolved through `wallets.stripe_customer_id`, never through metadata) and which card the auto top-up job may charge (`is_default`, at most one per wallet by partial unique index).

### `requireProvider`

requireProvider refuses an empty or unknown provider on a (provider, id) lookup or write (MP-2): the store never guesses which provider an id belongs to.

### `Store.ReadSubjectByProviderCustomer`

ReadSubjectByProviderCustomer resolves a provider customer id to OUR subject.

Through the UNIQUE `wallets.stripe_customer_id` column, so the attribution is unforgeable in the same way a deposit's is: the id is one we bound, not one the payload asserted about itself.

- `var subject string`: Through the (provider, customer) binding we wrote (MP-2). The Stripe mirror column is consulted too during the expand release, for a customer an old replica bound before that schema change's backfill ran on its row.

### `Store.UpsertPaymentMethod`

UpsertPaymentMethod records a card the provider reports. Idempotent on the provider id; a repeat refreshes the display facts and reports created=false.

The default promotion is decided under the WALLET LOCK, because two events for two cards arriving at once must not both find "no default" and both promote — the partial unique index would refuse the second and abort a settlement that was otherwise correct.

- `if err := requireProvider(cmd.Card.Provider, "a payment method"); err != nil {`: An adapter names its provider on every card it returns; the app checks it against the adapter that answered (MP-4). Empty is refused, never inferred.

### `txn.upsertPaymentMethod`

- `var inserted bool`: `xmax = 0` is PostgreSQL's own answer to "did this upsert insert": a freshly inserted row has no deleting transaction, an updated one carries the updater's. Read it from the statement rather than inferred afterwards from attached_at equalling this command's clock — two commands in one instant, or a provider that reports the same created time twice, made that inference lie.
- `if err != nil && !errors.Is(err, pgx.ErrNoRows) {`: No row comes back only when the WHERE refused the update.
- `return billing.PaymentMethod{}, false, billing.ErrSelfServeConflict(`: The provider id exists on ANOTHER wallet. One Stripe payment method belongs to one customer and one customer to one wallet, so this is a provenance conflict of the deposit kind and is refused rather than silently re-pointed.

### `Store.ListPaymentMethods`

ListPaymentMethods returns the wallet's ATTACHED cards, oldest first.

### `Store.ReadPaymentMethod`

ReadPaymentMethod reads one card the subject owns. A foreign card is the SAME 404 as a missing one.

### `Store.SetDefaultPaymentMethod`

SetDefaultPaymentMethod makes one attached card the default, under the wallet lock so the partial unique index is never asked to arbitrate a race.

### `cardLockNamespace`

cardLockNamespace serializes the card-configuration writes that must not interleave with a provider detach: every [Store.DetachPaymentMethod] of a subject, and the [Store.SetAutoTopup] that ENABLES its policy. It is an advisory lock, keyed by subject, and deliberately NOT the wallet row lock: the detach holds it across the provider's HTTP round trip, and no money operation (authorization, settlement, purchase claim, auto top-up claim) ever takes it. Lock order is always this lock first, then the wallet row.

### `Store.withCardLockedWallet`

withCardLockedWallet is [Store.withWallet] preceded, in the same transaction, by the subject's card lock — the fixed lock order.

### `Store.DetachPaymentMethod`

DetachPaymentMethod marks a card detached, promotes the oldest remaining card when the detached one was the default, and REFUSES to detach the only card of a wallet whose auto top-up is enabled — a policy that would charge nothing is a policy the customer believes is protecting them and is not.

\# Three steps, one transaction, and no money lock across the provider call

1. Under the subject's card lock (cardLockNamespace) the rule is checked against committed state, with NO row lock. Every other writer that could break the rule between here and step 3 is serialized behind the same lock: a second detach of this wallet waits, re-reads, and is refused before the provider hears of it; an auto top-up ENABLE waits and then sees the card gone.
2. The provider is asked, still holding only the card lock. The wallet row is NOT locked, so authorizations, settlements and purchase claims for the wallet proceed while the provider answers. Before this split the call ran under `FOR UPDATE` on the wallet and a slow provider stalled the organisation's inference admission for up to the detach timeout.
3. The projection is written under the wallet lock, briefly. A provider failure in step 2 returns before anything was written, so the card stays attached (detached_at is write-once and nothing else could undo it).

Recovery is unchanged from the single-lock version: a crash or a failed local write AFTER the provider detached leaves the row attached for a card the provider no longer holds, and the provider's `payment_method.detached` webhook and the next list read's reconcile both mark it detached. Nothing here holds state between calls, so a retry simply starts again at step 1.

- `var out billing.DetachResult`: Step 1: the rule, against committed state, under the card lock only.
- `out.Detached = pm`: Already detached: idempotent, nothing promoted.
- `if detach != nil {`: Step 2: the provider, with no wallet lock held.
- `if _, err := s.walletIn(ctx, tx, subjectID, func(ctx context.Context, t *txn) error {`: Step 3: the projection, under the wallet lock. The provider has let the card go, so it is recorded whatever happened meanwhile — the same stance as the webhook's MarkPaymentMethodDetached.
- `out.Detached = cur`: The webhook or a list reconcile recorded the detach while the provider call was in flight. The webhook promotes; a reconcile does too now, but make sure: a live auto top-up policy must not be left naming no card.
- `if !cur.IsDefault {`: The default is judged on the row as it is NOW: a set-default that ran while the provider answered may have moved it onto (or off) this card.
- `` next, err := scanPaymentMethod(t.tx.QueryRow(ctx, ` ``: The default moved off the wallet; promote the oldest remaining card so a live auto top-up policy still names something to charge.

### `promoteDefaultIfNone`

promoteDefaultIfNone makes the oldest attached card the wallet's default when no attached card is. It never demotes or reorders an existing choice, so it is safe to run after any write that may have detached the default.

### `Store.MarkPaymentMethodDetached`

MarkPaymentMethodDetached is the webhook's write, by provider id. Idempotent; a card this service never recorded is reported as not found without error.

- `var out billing.PaymentMethod`: The auto top-up last-card rule is NOT applied here: the provider has already detached the card, so refusing to record it would leave the job trying to charge a card that no longer exists. The policy simply has no default until the customer adds one, and the job skips wallets with none.
- `_, err = promoteDefaultIfNone(ctx, t)`: On every delivery, a repeated one included: it does nothing while an attached default exists.

### `Store.ReconcilePaymentMethods`

ReconcilePaymentMethods makes the table agree with the provider's list.

Cards the provider holds are upserted; cards the provider no longer holds are marked detached — but ONLY among `knownBefore`, the attached provider ids the caller read from this table before asking the provider. The attached set afterwards is returned, so the read that triggered the reconcile answers from it.

The snapshot is what makes the detach safe against the webhook. The provider's list is read outside the wallet lock (holding a row lock across an HTTP call is not something a read path should do), so this sequence is ordinary: the list is taken with card A absent, `setup_intent.succeeded` drains and upserts A attached, then this transaction runs. Detaching "every row not in the list" would detach A — finally, because the guard trigger makes detached_at write-once and the upsert's ON CONFLICT never clears it — and the card the provider still holds would be invisible here forever, with auto top-up silently declining to charge it. A row that was not attached when the snapshot was taken is newer than the list and is not this call's to judge; the next read reconciles it against a list that has seen it.

- `return billing.ErrInvalidRequest("card " + c.ID + " belongs to provider " + string(c.Provider) +`: One provider's list reconciles ONE provider's cards.
- `if _, _, err := t.upsertPaymentMethod(ctx, billing.UpsertPaymentMethodCommand{`: PROMOTE HERE TOO, and the reason is a race the webhook cannot win. A reconcile runs on every read of the card list, so a client that polls after confirming a setup intent — which is exactly what the web app does, because the row must never be trusted from the browser — usually creates the row BEFORE `setup_intent.succeeded` drains. The insert above is ON CONFLICT DO UPDATE over the display columns only, so the later webhook (which does pass this flag) cannot repair the flag it did not set. The wallet was then left holding cards with no default, and auto top-up refuses to enable without one — a dead end reachable by simply looking at the page.

  The store's own test is "does a non-detached default exist", so this is idempotent: it promotes only when there is genuinely no default, and never demotes or reorders an existing choice.
- `_, err := promoteDefaultIfNone(ctx, t)`: A card the provider dropped may have been the default (removed in the provider's dashboard, or a detach whose provider call this reconcile overtook); hand the default on, as the webhook does.

### `Store.ClaimSetupIntent`

ClaimSetupIntent claims (subject, client key). `replayed` is true when the key was already claimed, in which case the stored claim is returned.

### `Store.PersistSetupRequest`

PersistSetupRequest records the request body and the key as sent, once (MP-10). The guard trigger makes both write-once; the same bytes again are a no-op.

- `` tag, err := s.pool.Exec(ctx, ` ``: WRITE-ONCE, enforced by the predicate rather than by a coalesce: the update applies only when the columns are empty or already hold these bytes, so a different body for a persisted claim is REFUSED (a retry must present the first attempt's bytes) and a claim that does not exist is not "persisted".

### `Store.RecordSetupAttempt`

RecordSetupAttempt counts one provider create presented for the claim.

### `Store.StampSetupIntent`

StampSetupIntent records the provider's answer, once.

## purchases.go

Purchase operations: the client-idempotency claim and the deposit row it creates, in ONE transaction, before any provider call.

Purchase operations + deposit creation

### `Store.CreatePurchase`

CreatePurchase claims the client key and writes the deposit in ONE transaction, before any provider call.

The order inside the transaction is deposit-then-operation, and the conflict handling is what makes it correct: the operation insert is `ON CONFLICT DO NOTHING`, so a duplicate key affects zero rows, and the whole transaction — INCLUDING the deposit row — is then rolled back before the stored operation is read on a fresh one. The alternative order (claim the key first) would need the deposit id to be nullable on the operation row, and a purchase operation with no deposit is a claim nobody can act on.

- `provider := cmd.Provider`: The provider is NAMED by the caller, which resolved the deployment's default or the saved card's provider before building the command (MP-5). An empty one is refused here rather than inferred: with Airwallex as the default, a silent Stripe would route the deposit's every later read to the wrong adapter. Rows written by an older binary keep the column's own default.
- `return s.replayPurchase(ctx, cmd)`: The key is taken. Read the stored operation and decide replay vs conflict.

### `Store.tryCreatePurchase`

- `kind := cmd.Kind`: The kind defaults to Checkout so a B3 caller that never heard of kinds writes exactly the row it wrote before; an unknown kind is refused rather than defaulted, because the kind decides which provider object a re-drive creates.
- `lock := ""`: AN AUTO TOP-UP RE-CHECKS ITS ELIGIBILITY HERE, UNDER THE WALLET LOCK. The job's candidate query reads auto_topup_enabled, frozen_at, the debt and the available balance with no lock, and the charge that follows is a provider call — so a customer who switched the feature off, or a wallet a chargeback froze, between the scan and the charge was still billed for that cycle. The claim is the last write before the provider is asked, and it is the one place every attempt to charge a card unattended passes through, so the rules the candidate query encodes are re-asserted against the row as it is NOW. A customer's own purchase carries none of these conditions and takes no lock here.

  The THRESHOLD is re-checked with the other three for a reason that is easy to miss: the job works its candidate list serially, with a provider round-trip per wallet, so a wallet late in a batch of a hundred was selected minutes before its turn — long enough for its owner to top up by hand, or for a refund to land. Charging that wallet is not a policy the customer set; it is a second top-up they did not ask for. The available figure is LG-4's, computed exactly as the candidate query computes it, and a NULL threshold (only possible on a disabled policy, by the CHECK) reads as "not below", so the enabled check above it is what reports that case.
- `` if err := tx.QueryRow(ctx, ` ``: The threshold is read AFTER the lock is held, in its own statement: a locking read that waited sees the current wallet row beside the credit lots as they were before the wait, and `available` needs both.
- `var inFlight bool`: ONE AUTO TOP-UP IN FLIGHT PER WALLET, decided here under the wallet row lock. The candidate scan's "no auto deposit in flight" conjunct is read with no lock, and the client key only dedupes ONE bucket: a pass that outlived its shedlock lease overlaps the next replica's pass in a different bucket, and the stale pass then claims a second deposit while the first is still at the provider (balance not yet credited, so the threshold re-check below passes too). Every auto top-up claim takes this same row lock first, so the check and the insert below are serialized per wallet and the loser sees the winner's committed deposit.

  A deposit claimed under THIS client key is excluded: that is the same- bucket retry, and it must fall through to the replay below rather than be refused.
- `return billing.PurchaseResult{}, billing.ErrInternal(`: The request body is not optional. Without it a re-drive has to recompute the body, and a provider idempotency key is bound to the body — so the retry the persisted key exists to enable would be rejected exactly in the ambiguous-success case.
- `return billing.PurchaseResult{}, errPurchaseKeyTaken`: Rolls back the deposit insert too, which is the point of doing both in one transaction: a claim that lost must leave no deposit behind.

### `Store.replayPurchase`

replayPurchase answers a retry from the stored operation.

Same key + equal hash is a REPLAY: the stored operation and its deposit are returned so the handler can answer with the stored session. Same key + different hash is a 409, because both other readings are wrong — honouring the new amount charges something the first request never asked for, and replaying the old one returns a session for an amount the caller no longer wants.

- `return billing.PurchaseResult{}, &billing.ProtocolError{`: The claim was taken and is now gone. Only a concurrent rollback explains it, and it is transient by definition.

### `Store.ReadPurchaseOperationByDeposit`

ReadPurchaseOperationByDeposit recovers the operation behind a deposit.

Its one caller is the sweep's checkout re-drive, which needs the PERSISTED Stripe idempotency key rather than a recomputed one: recomputing would mean a future change to the derivation silently orphans every in-flight deposit's idempotency space at the provider.

- `return billing.PurchaseOperation{}, billing.ErrInvariant("B3-purchase",`: Every deposit is created with its operation in one transaction, so this is unreachable through the normal path. It is a refusal rather than a fabricated key because a deposit with no operation has no persisted idempotency key, and inventing one is how a re-drive creates a second charge.

### `Store.StampPurchaseResponse`

StampPurchaseResponse records the first caller's answer, once.

The `response IS NULL` predicate means a concurrent second stamp writes nothing and is not an error — both callers produced the same session (they share a Stripe idempotency key), so the first one stored wins and the second has nothing to add.

### `purchaseOperationColumns`

purchaseOperationColumns is the projection every operation read uses, in one place so a new column cannot be added to one scan and forgotten in another.

### `Store.PersistConfirmRequest`

PersistConfirmRequest records MP-15's confirm body and the key the adapter presents, once. The guard trigger makes both write-once; a second call with the SAME bytes is the ordinary replay and is a no-op, a second call with different bytes is refused by the trigger — the body is bound to the key.

- `` tag, err := s.pool.Exec(ctx, ` ``: WRITE-ONCE by predicate (see PersistSetupRequest): a different confirm body for an operation that persisted one is refused, and a missing operation is not "persisted".

## reconcile.go

### `Store.CheckWalletInvariants`

CheckWalletInvariants re-derives every LG invariant from the underlying rows rather than from the wallet's materialized columns.

This is a DIFFERENT check from the one flushWallet runs, and both are needed. The in-transaction assertion catches a wrong delta — it compares the materialized columns against each other. This one catches the bug that assertion structurally cannot see: a set of materialized columns that are self-consistent (so LG-1 holds) but no longer agree with the rows they summarise. That is what a repair script, a manual UPDATE or a bug in one operation's row writes would produce, and it is invisible to a check that only reads the summary.

Verified here:

```text
LG-I1   Σ signed ledger_effects = Σ grant_remaining − outstanding_debt
LG-1    the materialized ledger_balance agrees with that sum
LG-2    every lot's additive columns agree with their allocation history,
        for EVERY kind — including the kinds with no allocation rows
LG-I3   reserved ≤ Σ grant_remaining, and BOTH reserved components agree
        with the rows behind them
LG-I7a  the debt account agrees with its own history, PER SOURCE
LG-I12  no deposit that repaid debt has a refund_debit effect
```

- `tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})`: One repeatable-read snapshot for every statement below. Under the default isolation each statement sees a newer database, so a settlement that commits between two of them would be reported as a divergence no committed state ever had. Read-only: the check must not be able to repair what it finds.
- `var effectSum, grantSum, holdSum, refundReserveSum, strayHoldSum string`: LG-I1: the ledger identity against the EFFECT ROWS, not against the summary columns.
- `switch {`: B4a: the freeze is DERIVED from the hold set, so the materialized column and the set must agree. Both come from the single snapshot above.

  Both directions are violations and they fail differently. FROZEN WITH NO HOLDS is the dangerous one: the next release on that wallet would find an empty set and thaw it, and nothing would record which hold had been lost — so the release path refuses to derive a thaw from a release that released nothing, and this check is what makes the underlying state visible instead of merely survivable. HOLDS WITH NO FREEZE is the reverse: a wallet that something is holding and that admission is letting through.

### `checkRefundedAfterDebt`

checkRefundedAfterDebt is LG-I12. A deposit that repaid debt is permanently ineligible for a refund (LG-23), so a `refund_debit` for one is cash that left for money already used to settle what the customer owed.

### `Store.ListWalletSubjects`

ListWalletSubjects pages through every wallet's subject in a stable order, starting after `after` (empty for the first page).

### `checkLotColumns`

checkLotColumns verifies that each lot's additive columns equal the sum of its own allocation rows, for EVERY kind. The table CHECK already ties `remaining` to the columns; this ties the COLUMNS to their history, which nothing else does.

The cross join against the closed kind list is the point. An INNER JOIN to `grant_allocations` produces no row for a kind with no allocations, so a lot carrying `refunds = 10` with no refund allocation was never compared for the refund kind — and a lot with no allocation rows at all was skipped entirely. If `remaining`, the wallet aggregates and the ledger effect were all moved consistently, both invariant layers passed while the allocation provenance the whole design rests on was simply missing.

- `want, werr := money.Parse(column)`: Compared as NUMBERS, not as strings. The column is numeric(24,12) and renders "0.000000000000" while an empty SUM renders "0", so a textual comparison called every untouched column a mismatch — which would have buried the real drift this check exists to find in noise.

### `checkDebtHistory`

checkDebtHistory is LG-I7a: PER SOURCE, not only in aggregate.

The per-kind CASE sums only the five kinds LG-I7 declares. A movement with any other kind would contribute to none of them and could hide inside an otherwise balanced source, so the total row count is compared against the sum of the five: a discrepancy means a movement exists that no direction accounts for.

## refundqueries.go

The refund order's read side and its audit verb (B4b).

Split from refunds.go at the same seam disputes.go and externalrefunds.go use: the WRITES take the wallet lock and assert the invariants, the READS take no lock at all and are what the ops surface, the deposit DTO and the resume sweep are built on. Keeping them apart also keeps both files inside the 800-line rule without splitting a single transaction across two of them.

### `Store.ReadRefundOrder`

ReadRefundOrder returns one order, or CodeRefundOrderNotFound.

- `return billing.RefundOrder{}, billing.ErrRefundOrderNotFound(refundOrderID)`: An id that is not a uuid arrives as a Postgres cast failure. It is a 404 rather than a 500: the caller named something that cannot be an order, which is the same answer as naming an order that does not exist — and a 500 on a path-parameter typo would page for a mistyped URL.

### `Store.RefundOrdersForDeposit`

RefundOrdersForDeposit returns every order against a deposit, newest first.

### `Store.LatestRefundOrders`

LatestRefundOrders is the ops listing's bulk lookup: the newest order per deposit for a page of deposits.

ONE query with `= ANY($1)` rather than one per row. The listing is capped in the hundreds, and an N+1 against a money table under an operator's page load is a self-inflicted incident at exactly the moment the operator is investigating one.

`DISTINCT ON` picks the newest per deposit inside the database, which is the same choice the caller would otherwise make in Go over a result set it did not bound.

### `Store.ListRefundOrders`

ListRefundOrders backs the ops surface.

- `before = q.Now.Add(-q.MinAge)`: The age cutoff goes into the QUERY, not into a loop after it. Filtering in Go would filter rows the LIMIT had already discarded, so an age filter over a backlog of young orders answers with an empty list — indistinguishable from "nothing is stuck".

### `Store.ListRefundOrdersForResume`

ListRefundOrdersForResume returns the sweep's candidates.

Two properties, both borrowed from the dispute sweep because both were review findings there:

- ordering is by LAST ATTEMPT, not by age. Oldest-first over a capped batch re-reads the same first page forever and never reaches the page behind it, so the ordering that looks fair starves exactly the backlog it was meant to drain. A NULL sorts first and is never suppressed: an order nothing has tried is the one most in need of trying.
- `MinAge` keeps the sweep off an order whose own HTTP request is still in flight. Resuming that one doubles the provider calls and repairs nothing.

### `Store.StampRefundOrderAttempt`

StampRefundOrderAttempt records an ATTEMPT, which is why it runs whether the attempt succeeded or not.

A stamp only on success would leave an order the provider cannot answer for at the head of the queue forever, and a handful of those would starve every other candidate — the same starvation the stamp exists to prevent, reached from the other side.

### `Store.RefundGauges`

RefundGauges answers the alert signals as AGGREGATES.

`Reserved` is the number a support question is actually about: how much customer credit is currently unspendable because a refund is mid-flight. A count of orders cannot answer it — one order for $5,000 and fifty for a dollar are the same count and very different problems — so both travel.

### `Store.RecordRefundOpsAction`

RecordRefundOpsAction audits an operator verb against a deposit's refund, on its own connection.

It is the BEFORE-the-work audit: the operator verb records the attempt before anything is read or written, so a refused attempt is attributable too — and on this verb the refused attempts are the interesting ones (an admin trying to refund a purchase whose credit was spent). The AFTER-the-work row, which knows what actually moved, is written inside the settlement's own transaction by `txn.recordRefundAudit`.

## refunds.go

Our own refunds, the RESERVATION and the two step verbs: LG-20 operation 7 plus the row's provider stamps (B4b). Operations 8 and 9 — the two verbs that resolve the saga — are in refundsettle.go, split on the provider call itself:

```text
here                     ReserveRefund, MarkRefundRequested, BindProviderRefund
                         → everything BEFORE the money can have moved
  … the provider is contacted, outside any transaction …
refundsettle.go          SettleRefund, CancelRefundReservation
                         → the `refund_debit` lands, or the lot comes back
```

Everything in both files runs inside [Store.withWallet], like every other money operation in this package. A provider call inside a wallet transaction would hold the lock across a network round trip to Stripe, which on a hot wallet is the difference between a serialised operation and a stalled one — so the saga exists rather than a single method, and the states in between are durable precisely because the process can die there.

The two step verbs (MarkRefundRequested, BindProviderRefund) move no wallet aggregate at all. They still go through `withWallet`, because LG-20's "no ad-hoc SQL path into a financial table" is about the PATH and not about whether a particular write happens to touch money: a second way into `refund_orders` is a second place the reservation and the order can disagree.

The two step verbs

### `refundOrderColumns`

refundOrderColumns is the projection every order read uses, in one place so a new column cannot be added to one scan and forgotten in another.

### `scanRefundOrder`

- `o.ProviderRefundState = billing.RefundState(refundState)`: The MAPPED state is the column (MP-7); the schema trigger derives it for a Stripe row an old replica wrote with only the raw word.
- `return billing.RefundOrder{}, billing.ErrInternal(`: A state this binary does not know is a schema newer than the code. There is no safe reading of it: treating it as in-flight holds a customer's credit out of circulation forever, treating it as terminal releases a reservation whose refund may still land.

### `Store.ReserveRefund`

ReserveRefund is the eligibility test and the reservation, in ONE wallet-locked transaction. See billing.RefundStore.ReserveRefund.

The single transaction is LG-25's requirement and it is the reason the whole operation is here rather than split between an application-layer check and a store write: "a Stripe refund issued before the local reservation exists is a refund the ledger cannot account for", and a check that commits before the reservation is a check that was true once.

- `head, err := s.ReadDeposit(ctx, cmd.DepositID)`: Read the deposit OUTSIDE the lock, for its subject only. The wallet cannot be locked without knowing which one it is, and every figure the decision rests on is re-read inside — the same shape SettleDeposit and SettleDispute use.
- `existing, found, lerr := t.lockActiveRefundOrder(ctx, cmd.DepositID)`: An order that is not FAILED already owns this deposit's refund. Returning it is what makes the operator verb safe to press twice — and safe for two admins to press at once, because the wallet lock serialises them and the second one reads the first one's row. The UNIQUE index behind it is the backstop for a writer that never took this lock.
- `conditions := billing.CheckRefundWalletConditions(`: No lot the deposit created means there is nothing to reserve. It is reported as the deposit-level condition rather than as a 404, because from the caller's side it is one of the reasons a purchase is not refundable and belongs in the same list as the other twelve.

  EVERY evaluable condition still travels. The earlier version answered this path with two hand-written codes, which meant a deposit that was uncredited AND had no charge bound was told only about the lot — and the charge is the actionable one (that deposit needs reconciling, not refunding). The lot conditions are the only ones genuinely unevaluable here. R-conditions first, then B4b's — the contract's documented order, which CheckRefundAdmission also produces on the lot-bearing path.
- `var reserved money.Amount`: R4's input. It is taken from the LOT's own reservation state rather than from the absence of an order row, because the lot is B2's representation of a refund reservation and it is the thing `reserved_refunds` is reconciled against — so a REFUND_PENDING lot with no order behind it (a hand-written repair, a half-rolled-back deploy) still refuses rather than being reserved twice.
- `in, verr := billing.DecodeRefundRequest(cmd.ProviderRequest, billing.RefundRequestBinding{`: THE BODY, VERIFIED AGAINST THE LOCKED ROWS, before it is stored.

  Until now the only things checked about `provider_request` were that it was present and that it was JSON. That leaves the one failure that matters undetected: a caller regression that assembles the body around a different amount, a different deposit or a different charge than the row this transaction is about to write. Nothing downstream would notice — the provider would move the amount the BODY names, the `refund_debit` would move the amount the ROW names, and each would look correct on its own until a reconciliation ran over both.

  So every immutable field is compared against a fact read under this lock: the row's identity and key from `want`, and the provider objects from the locked deposit itself. Exact agreement or refusal — there is no field here whose disagreement has a safe reading.
- `AmountMinor:    dep.Quote.PrincipalMinor,`: The QUOTE, not the caller's figure. The admission above already compared the two, so using the quote makes the body agree with the deposit's own immutable arithmetic rather than with the request that quoted it.
- `if !strings.EqualFold(cmd.Currency, dep.Quote.Currency) {`: The CALLER's currency, against the locked quote. The body's was compared above; this is the other half, and without it the two could disagree in a way nothing downstream survives — the row would be written in the caller's currency while the persisted body carried the quote's, and every later re-drive would refuse the mismatch and hold the reservation forever. No money moves in that state, which is exactly why it would sit unnoticed until a human went looking for the customer's missing credit.
- `if rerr := t.reserveLot(ctx, lot); rerr != nil {`: LG-25: the lot is marked BEFORE anything leaves this process.

### `validateReserveRefund`

- `return billing.ErrInvalidRequest(`: The body is what makes a re-drive safe. An order created without it could only be resumed by rebuilding the request, which is the defect B3's `provider_request` column exists to prevent — so it is refused at the door rather than discovered during recovery.

### `txn.reserveLot`

reserveLot marks the lot REFUND_PENDING and moves `reserved_refunds` by its whole remaining value.

The two have to move together, because `CheckWalletInvariants` reconciles `reserved_refunds` against the summed remaining value of the lots in that state — a mark with no delta understates reserved and overstates `available`, which lets a new authorization be issued against money already promised to a card.

The UPDATE is conditional on the lot still being NONE, so a concurrent writer that got there first leaves this transaction with an affected-row count of zero rather than a silently double-counted reservation.

### `txn.releaseLot`

releaseLot is reserveLot's inverse: the lot leaves REFUND_PENDING for `to` and `reserved_refunds` gives back exactly what the lot still holds.

It releases the LOT's current remaining value rather than the order's amount, and the two are equal by construction (nothing may spend or revoke a reserved lot — `loadSpendableLots` excludes it and a reversal against it defers). Reading it from the lot is what makes the release self-correcting anyway: the figure `reserved_refunds` has to end up agreeing with is the lot's, so the lot is what the delta comes from.

### `txn.insertRefundOrder`

insertRefundOrder writes the order.

Every money-bearing column comes from a row read under the lock rather than from the command: the amount from the LOT (R5 makes them equal, and the lot is what the reservation is against), the minor units from the command only after the admission has compared them to the quote, and the currency from the QUOTE. A caller cannot make this row disagree with the deposit it names.

- `string(dep.Provider), cmd.ProviderIdempotencyKeySent))`: MP-4: the order asks the provider the deposit's charge lives at.

### `Store.MarkRefundRequested`

MarkRefundRequested moves PENDING → PROVIDER_REQUESTED before the provider is contacted. See billing.RefundStore.MarkRefundRequested.

- `return t.stampRefundAttempt(ctx, o)`: Already asked. The attempt counter still moves, because this IS another attempt at the provider and the resume ordering reads it.

### `Store.BindProviderRefund`

BindProviderRefund records the provider's answer. See billing.RefundStore.BindProviderRefund.

`provider_refund_id` is bound through a `coalesce`, so a replay of the same id is a no-op rather than a trigger RAISE — the guard makes the column write-once and a RAISE would abort a transaction that is otherwise a correct replay. A DIFFERENT id is refused here, before the guard sees it, so the refusal names the cause instead of a constraint.

- `return o, nil`: A terminal order does not learn new provider facts. On SUCCEEDED the id is already the one asserted (checked above); on FAILED the reservation is gone and binding an id would claim an accounted refund that has no effect behind it.

### `Store.stepRefundOrder`

stepRefundOrder is the shared shell of the two step verbs: take the wallet lock, take the order's row lock, run `fn`.

The wallet lock is taken even though neither verb moves a wallet aggregate, because it is the lock every OTHER writer of this order takes — a settlement, a cancellation, a reversal deferring to it. Stepping outside it would make the order's state readable in the middle of somebody else's transaction.

### `txn.lockRefundOrder`

- `return billing.RefundOrder{}, false, billing.ErrInvariant("BS-8",`: Unreachable through the composite FK, asserted because the consequence would be refunding one subject's credit against another's order.

### `txn.lockActiveRefundOrder`

lockActiveRefundOrder returns the deposit's non-FAILED order, if any.

`state <> 'FAILED'` is exactly the partial UNIQUE index's predicate, so this query and that index answer the same question — which is what makes "one active order per deposit" a fact rather than a hope.

### `txn.lockDepositPurchasedLot`

lockDepositPurchasedLot reads the lot the deposit CREATED, locked.

`source_key = <deposit id>` is LG-9's key for a purchased lot, and it is the scoping that keeps a refund off a lot the deposit merely mentions — a restitution grant records the repaying deposit in its provenance, and refunding that through a purchase's window would hand back a dispute's compensation.

### `txn.refundReservationHeld`

refundReservationHeld reports whether any order on this deposit still holds its lot out of circulation.

It is the predicate every REVERSAL consults before revoking the deposit's lots, and it is not a courtesy: revoking a lot whose remaining value is counted in `reserved_refunds` breaks LG-I3 (`reserved <= Σ grant_remaining`) at the flush, so without it a chargeback arriving mid-refund aborts with a constraint name that says "wallet" and explains nothing.

- `if uuid.Validate(depositID) != nil {`: A reversal's deposit attribution is a caller string, not always one of OUR deposit ids — the ledger's other identifiers are free text. refund_orders keys deposits by uuid, so a non-uuid id cannot have an order by construction; asking postgres to cast it would answer 22P02 instead of "no reservation" and turn every legacy-id reversal into an internal error.

### `stripeRefundState`

stripeRefundState maps Stripe's four refund words onto the domain state for a row that predates the `refund_state` column. Anything else is the empty state (in flight). It is the store's copy of the schema backfill rule, not a second adapter: it exists only to read old rows.

### `txn.refundOrderClaiming`

refundOrderClaiming returns the order that owns a provider refund object, if any.

It answers earlier than `InternalRefundExists`: the id is bound as soon as the provider answers, while the ledger effect appears only once the refund has settled. This closes the window between the two.

### `txn.recordRefundAudit`

recordRefundAudit writes an audit row INSIDE the operation's own transaction, with the outcome filled in.

The caller supplies who and why; this fills in what happened, because a row describing an intention is worth much less than one describing an effect — and writing it on a second connection after the commit is lossy in exactly the case that matters (the process dies, the next pass sees a no-op, and the gap never heals).

## refundsettle.go

Our own refunds, the two verbs that RESOLVE the saga: LG-20 operations 8 and 9 (B4b).

Split from refunds.go on the seam the saga itself draws, which is the provider call:

```text
refunds.go       ReserveRefund, MarkRefundRequested, BindProviderRefund
                 — everything BEFORE the money can have moved. A crash in
                   any of it costs a reservation and nothing else.
  … the provider is contacted, outside any transaction …
this file        SettleRefund, CancelRefundReservation
                 — the two ways an order stops owing an outcome, one of which
                   writes a ledger effect and one of which must not.
```

The two live together because they are each other's only alternative and share one precondition: the order is PROVIDER_REQUESTED (or PENDING, for a cancel that never reached the provider), the lot still holds the reservation, and exactly one of the two may ever run against a given order. Reading them side by side is how "no path settles and releases" stays checkable by eye.

### `Store.SettleRefund`

SettleRefund writes the `refund_debit`. See billing.RefundStore.SettleRefund.

LG-26 requires eligibility to be RE-EVALUATED here, and the re-evaluation is narrower than the reservation's on purpose. By this point the provider has moved the money, so "abort and cancel the reservation" is no longer available for most divergences — what is available, and what LG-26 actually protects, is refusing to write a TRUNCATED effect. So the checks are the ones whose failure would make the effect wrong rather than merely surprising: the reservation still exists, the lot still holds exactly what the order reserved, and nothing has been spent from it. A divergence pages and leaves the order in flight for a human, because the alternative is a `refund_debit` that does not describe the money that left.

- `state := cmd.ProviderState`: ONLY `succeeded` SETTLES, and the check is here rather than only at the caller that maps statuses.

  A refund can be created `pending` — an ACH return, a bank that takes days — and only a `succeeded` one has moved money. Settling anything else writes a `refund_debit` for money still in flight, and if that refund then fails the customer keeps the credit AND the money. The application's status switch already only reaches this verb on `succeeded`; this is the copy that holds when a second caller appears, and the schema's CHECK is the copy that holds when neither does.

  It reads the MAPPED state (MP-7). A caller that maps nothing (an old binary's raw Stripe word) is admitted through the Stripe words, so the check is never weaker than it was.
- `if head.Provider != billing.ProviderStripe {`: Only a STRIPE order may be settled from a raw Stripe word (an old binary's command); another provider's vocabulary is not Stripe's, and a raw `succeeded` from it is not a verdict (MP-6, MP-7).
- `out.Order, out.Reserved = order, 0`: The exactly-once guarantee surfacing: the effect exists, so the stored figures are the answer and nothing is written. This is the branch a redelivered `charge.refunded`, a retried HTTP request and the resume pass all take.
- `return billing.ErrConflict(billing.CodeRefundOrderConflict,`: A FAILED order released its reservation, so a `refund_debit` written now would have nothing to balance it and could drive the lot negative. The money that left is real and it is accounted for through B4a's external-refund reversal instead — which is exact rather than truncated, because a spend reduces the LOT and not the deposit's exposure.
- `"provider_refund_id": cmd.ProviderRefundID,`: THE field B4a asked for, in as many words: its external-refund path decides a provider refund was ours by looking for it here, and a saga that omitted it would have its own refunds reversed a second time.
- `return billing.ErrInvariant("LG-20a",`: The effect and the order's stamp are written in ONE transaction, so an effect without a SUCCEEDED order is not a crash outcome — it is state nothing in this service can produce. Fail closed rather than stamping an order over an effect whose balancing lot mutation we cannot verify.
- `if aerr := t.applyAllocation(ctx, "refund", order.RefundOrderID,`: The lot is consumed: `refunds` grows by the whole remaining principal, so `remaining` reaches zero (LG-2). The allocation row is keyed on the order, which is the same idempotency primitive the effect uses.
- `if rerr := t.releaseLot(ctx, lot, billing.RefundReservationDone); rerr != nil {`: REFUNDED rather than NONE: the lot is finished, and `Grant.Available` consults this to keep a later correction from restoring value into a lot the customer has been paid out for.
- `if werr := t.wakeDeferredWithdrawals(ctx, order.DepositID); werr != nil {`: A resolved order is what a deferred provider-refund event is waiting for, so it is woken here rather than left to a timer — the same argument a dispute's verdict makes for `wakeDeferredWithdrawals`, and the same mechanism.

### `verifyRefundStillSettleable`

verifyRefundStillSettleable is LG-26's re-evaluation, narrowed to the conditions whose failure would make the EFFECT wrong.

Everything the reservation checked about the window, the debt and the freeze is deliberately not re-checked: the customer's money has already left our Stripe balance, and refusing to record a movement that happened does not un-happen it. What is re-checked is whether the lot can still absorb the debit exactly — if it cannot, writing the effect anyway would fix a wrong figure forever (LG-7 gives a refund order one effect), which is the truncation B4a's deferral rule is about.

- `return billing.ErrConflict(billing.CodeRefundOrderConflict,`: Unreachable while the reservation stands — `loadSpendableLots` excludes a reserved lot, so no authorization can allocate against it — and asserted because the consequence is refunding money that was already spent.

### `Store.CancelRefundReservation`

CancelRefundReservation releases the reservation and fails the order. See billing.RefundStore.CancelRefundReservation.

It writes NO ledger effect, because nothing moved: a reservation is not a debit (LG-3), so undoing one is a lot state change and a wallet aggregate, and an effect here would appear in the ledger as a refund that never happened.

- `if werr := t.wakeDeferredWithdrawals(ctx, order.DepositID); werr != nil {`: Same wakeup as a settlement: an event deferred because this order held a reservation can now be classified.

## resolutions.go

### `Store.Resolve`

Resolve implements Capture and Release. One method, because AT-19c gives the two ONE envelope shape and AZ-20g makes the resolution KIND part of the compared semantic core — two methods would be two places to keep the guard order, the fence handling and the terminal write in step.

AZ-4 requires Capture to be one transaction that writes the terminal state, the charge effect, the grant spend allocations AND the release of the residual hold. Partial capture is not observable, so all four happen inside withCharge.

A protocol refusal comes back in the result rather than as an error, and the transaction still commits — see Authorize's doc. For a resolution that matters twice over: AZ-22d requires a REFUSED fenced operation to durably advance the highest-seen fence, so a rollback would lose exactly the evidence that a later finalizer generation existed.

- `if existing != nil {`: AZ-22d: advance the counter on every fenced operation against an existing row, whatever the outcome. The two carve-outs are an absent row (there is no authorization for a generation counter to belong to) and an invalid operation_epoch (rejected before any state is read) — the projection encodes both in HighestFenceAfter, so this is an unconditional write of whatever it decided.
- `return nil`: An equal retry against a terminal row. AZ-12: return the stored result and move no money a second time.
- `if !existing.State.HoldsReservation() {`: The 200 cells of ADR-0001 §2a that are NOT applications: `Release` over `CANCELLED` and `Cancel` over `RELEASED` answer 200 with the ACTUAL stored state (AZ-14) precisely so the sender stops retrying, and they must move nothing. Only ACTIVE and STRANDED are resolvable — and both are, without special-casing either, because AT-32a requires a recovery to produce the identical settlement against either.
- `refuse := func(code, problem string) error {`: Cross-checks against the STORED authorization. The projection validates the envelope against ITSELF — its money guard compares `customer_charge` to the ASSERTED `authorized_amount` — so nothing upstream has compared the envelope to the authorization it claims to settle.

  `refuse` clears the obligations. That matters: the projection may legitimately have returned a breaker trip and a realized loss computed against the ASSERTED ceiling, and returning those for a settlement that is being refused would book a loss and trip a pricing breaker for money that never moved (AT-28e's obligations are things the caller MUST discharge).
- `if res.CustomerCharge > existing.MaxAmount {`: AZ-28/AZ-I5 against the STORED ceiling, checked FIRST so its specific code is not masked by the ceiling-mismatch check below — an envelope that both overstates the ceiling and overcharges is primarily an overcharge, and that is the code the breaker keys on.
- `if res.AuthorizedAmount != existing.MaxAmount {`: AT-12 freezes the ceiling on the attempt at admission, so an envelope asserting a different one is describing a different authorization.
- `if res.Currency != existing.Currency {`: The UNIT and the PRICE BOOK. An authorization for 10 USD at pricing-v1 must not be settled by an envelope asserting 10 EUR at pricing-v2: the amounts would compare fine and the customer would be debited in the wrong currency at a price nobody authorized. Both are part of the authorization's own semantic core (§6), so a mismatch is a different authorization, not a different retry.
- `if t.wallet == nil {`: A hold can only be settled with the wallet locked: releaseHolds moves `reserved`, and without the lock that movement is lost. withCharge tolerates a nil wallet for the tombstone path, so the money paths assert it rather than assume it.

### `Store.applyCapture`

applyCapture writes the CAPTURED terminal state, the charge effect, the spend allocations and the residual-hold release.

- `if !res.CustomerCharge.IsPositive() {`: A zero-charge CAPTURE is REFUSED, and the caller is told to use RELEASE.

  Two rules meet here. AZ-I2 makes CAPTURED and "exactly one primary charge effect" equivalent; LG-7a forbids a zero-amount effect, because one breaks the one-effect-per-economic-event basis of reconciliation. A genuinely free interaction IS lawful under AT-28d — a provider can authoritatively report zero cost — so it needs a representation, and an earlier version of this code chose CAPTURED-with-no-effect, reading AZ-I2 as "one effect iff charge > 0".

  That was the wrong call: code cannot narrow a normative invariant, and effect-based reconciliation would then see a settled charge with no economic event. The canonical representation already exists — a RELEASE with rated_actual_known, rated_actual 0 and loss_kind NONE is exactly "the provider told us this cost nothing", is lawful under AT-28d, and keeps AZ-I3's "zero charge effects" literally true. So this refuses and names the alternative rather than inventing a third state.
- `return billing.ErrInvariant("AZ-I2",`: The row was ACTIVE or STRANDED (the caller checked) yet a charge effect for this charge_event_id already exists. AZ-I2 makes CAPTURED and "exactly one charge effect" equivalent, so this is a state that should be unreachable: it means a previous capture wrote its effect without reaching its terminal state. Continuing would allocate the spend a second time against lots the first capture had already consumed, so it fails closed and names the invariant.
- `for _, alloc := range spent {`: LG-18a: the charge persists the ORDERED list of (grant_id, amount) it actually consumed, and the correction walks that stored list in reverse. Recomputing the order later is wrong — expiry, refunds, revocations and later deposits all change what LG-10 would return today.
- `if err := s.upsertCorrectionBaseline(ctx, t, cmd.ChargeEventID, existing.MaxAmount, res); err != nil {`: AT-37f: the correction baseline is billing-OWNED state, written here from the settlement's own immutable figures. A caller that could supply it later would get its loss booked twice by under-reporting the prior.

### `Store.applyRelease`

applyRelease writes the RELEASED terminal state and frees the hold. It writes NO charge effect (AZ-I3).

### `Store.writeTerminal`

writeTerminal persists the terminal state, the whole stored resolution and the obligations, under a state guard.

The `state IN ('ACTIVE','STRANDED')` predicate is the last line of defence for AZ-I9 (first terminal wins, and the terminal is then immutable): even if a guard were bypassed, a second resolution matches zero rows rather than overwriting a settled one. AT-32a is why both states are accepted and neither is special-cased — STRANDED is ACTIVE with an alarm attached, so every recovery MUST produce the identical settlement against either, and a recovery correct only against ACTIVE fails intermittently under exactly the load that makes the reaper fire.

- `lossAmount := activeLossColumn(res.LossKind, billingcontract.LossRealized, res.LossAmount)`: AT-28: EXACTLY ONE loss amount is stored, and the other two are NULL.

  Writing all three unconditionally made `loss_amount` and `loss_estimate` non-NULL zeros on every resolution — so a reader could not tell "no estimate" from "an estimate of zero", which is precisely the collapse of tagged meanings AT-27 forbids. The schema now REQUIRES the inactive ones to be NULL, so this projects them.

### `Store.upsertCorrectionBaseline`

upsertCorrectionBaseline records the settlement figures every later correction derives from (AT-37f), and re-asserts that the baseline itself obeyed AT-28d — a wrong baseline makes every direction computed from it meaningless, and the check costs one comparison.

ON CONFLICT DO NOTHING rather than an update: the baseline is the SETTLEMENT's figures and the settlement is immutable (AT-38), so a second write would only ever be a replay.

- `bookedLoss, err := money.Sub(res.RatedActual, res.CustomerCharge)`: AT-37f: `booked_loss` is part of the baseline — it is the cumulative loss "by the settlement PLUS every earlier correction", so it starts at what the settlement itself booked, not at zero.

  Starting it at zero was a real defect and a quiet one: the first downward revision of a CAPPED capture would compute a positive loss delta and RE-BOOK the loss the settlement had already recorded, instead of emitting the ReduceBookedLoss that AT-37e requires. The figure is DERIVED here rather than copied from `loss_amount`, because AT-28d already pins `customer_charge = min(rated, ceiling)` on a capture, which makes `rated - charge` exactly the realized excess — and a derived figure cannot disagree with the equation the same transaction just validated.
- `` if _, err := t.tx.Exec(ctx, ` ``: No ON CONFLICT. There is no legitimate replay here: an equal terminal retry returns at the stored-result step long before applyCapture runs, and the charge advisory lock serialises everything else. So a conflict means a baseline for this charge already exists from a DIFFERENT settlement — exactly the state that would make every later correction derive its customer credit and its booked-loss delta from the wrong figures. Silently keeping the older one is the worst of the three options.

### `activeLossColumn`

activeLossColumn returns the amount when `kind` is the one that owns this column, and NULL otherwise — so AT-28's "exactly one non-NULL" is produced rather than merely hoped for.

### `Store.Cancel`

Cancel implements ADR-0001's Cancel, including the TOMBSTONE of AZ-7.

AZ-7: Cancel on a charge_event_id with NO existing row MUST atomically insert a row in terminal state CANCELLED with is_tombstone = true, and MUST NOT return 404. That is what makes cancel a COMPLETE compensation for "I sent an Authorize and never learned its outcome" — without it, a Cancel that races ahead of its Authorize leaves nothing behind and the delayed Authorize creates a live hold for an attempt core has already abandoned.

- `return billing.OperationResult{}, &billing.ProtocolError{`: AZ-10: Cancel MUST carry non_contact_proof. Billing records the assertion verbatim for audit; it does not and cannot verify it, which is exactly why its ABSENCE has to be refused — an unattributed cancel is a free request nobody can account for.
- `return nil`: A money-equivalent terminal mismatch (AZ-14): the row is already RELEASED or already CANCELLED. Answer 200 with the ACTUAL state so the sender stops retrying, and change nothing.
- `if _, err := t.releaseHolds(ctx, cmd.ChargeEventID, existing.Allocations, money.Zero); err != nil {`: ACTIVE -> CANCELLED. The hold is freed and no effect is written (AZ-5, AZ-I4).

### `Store.insertTombstone`

insertTombstone creates the AZ-7 terminal CANCELLED row. It carries no wallet, no ceiling and no allocations, which is AZ-I4's "is_tombstone implies no allocations were ever held" made structural rather than checked.

### `Store.Strand`

Strand marks an ACTIVE hold as STRANDED. The hold is deliberately RETAINED.

AZ-1: STRANDED MUST NOT be treated as terminal by any reconciliation, sweep or report — it is ACTIVE with an alarm attached. AZ-9 is the other half: a stranded hold may only be resolved by Capture or by an audited, evidence-policy-backed Release, never by Cancel, which is the enforcement point for "deadline expiry is operational, never financial".

- `return nil`: Already STRANDED (200 stored) or terminal (refused above).

### `Store.ReadAuthorization`

ReadAuthorization is the read-only accessor behind the plain GET status handler.

It takes NO row lock. It used to call readAuthorization, whose `FOR UPDATE` exists for the money mutations, so every status poll queued behind whatever resolution currently held that charge — the endpoint an operator or a core coordinator hits precisely BECAUSE a settlement is in flight was the one that blocked on it.

REPEATABLE READ replaces what the lock was incidentally providing. The read is two statements (the row, then its allocations), and under READ COMMITTED they would see two different instants — so a settlement committing between them could return a CAPTURED row still showing its holds unreleased, a state that never existed. A repeatable-read snapshot makes both statements observe one instant without claiming the row from anybody. It is also declared READ ONLY, so this path cannot acquire a write lock even by mistake.

## reversals.go

### `Store.ApplyReversal`

ApplyReversal is LG-20 op 5: a chargeback or dispute against one deposit.

LG-12 scopes the revocation to the REVERSED DEPOSIT's own lots, in reverse creation order within that deposit, and the residue becomes debt. A reversal that reached another deposit's lots would destroy the provenance a won dispute needs (LG-13 could not compute its compensation) and would let one chargeback consume an unrelated, healthy purchase.

The whole reversal is one effect of −A plus a per-lot revocation plus a per-source debt increase, which is LG-20a's "state the balancing mutation": `−A` on the ledger equals `Σ revoked` off the lots plus the debt increase, so LG-1 holds after the transaction.

### `txn.applyReversal`

applyReversal is THE reversal path — the effect, the LG-12 revocation, the per-source debt residue and the freeze — and it is the only one.

It is a method on txn rather than the body of [Store.ApplyReversal] so B4a's dispute and external-refund settlements can run it INSIDE their own transaction, alongside the dispute row and the deposit's reversal aggregates, without a second implementation of the split. The design says to use B2's existing typed operations rather than building new crediting paths, and two debiting paths that "should" agree is how a wallet ends up with two answers for one chargeback.

- `if derr := t.assertObligationIncurredAt(ctx, cmd.DisputeID, cmd.IncurredAt); derr != nil {`: LG-7: an equal duplicate returns the stored effect and writes nothing further. The lot and debt mutations are keyed on the same dispute id, so they are already applied.

  `incurred_at` is compared EXPLICITLY, because appendEffect's equality check covers the amount, the wallet and the linked charge but not this — and it is what LG-11a orders repayment by. A retry carrying a different one asserts a different position in the repayment queue for the same obligation, which decides which obligation the next deposit pays off first. That is a divergent intent, not a replay.
- `compensated, cerr := t.reversalCompensated(ctx, cmd.DisputeID)`: The freeze is STILL asserted on a duplicate — UNLESS this reversal has already been compensated.

  Re-asserting it is what makes a redelivered chargeback for an OPEN dispute find the wallet frozen even if something thawed it in between, and acquiring an existing hold is a no-op, so the ordinary redelivery costs one insert that does nothing.

  The exception is the sequence that would otherwise freeze a wallet forever: debit, win, compensate (hold released, wallet thawed), then a redelivery of the ORIGINAL created event. Taking a fresh hold there re-freezes a customer over money that has already been given back, and nothing would release it — the dispute is terminal, so no future transition runs. A compensated reversal is finished, and a replay of it must not resurrect its freeze.
- `if err := t.freezeForReversal(ctx, cmd, 0); err != nil {`: SUPPRESSIBLE, because no money moved in this call. A re-assert on a duplicate is a REPAIR, and a repair must not overrule the operator who deliberately thawed this wallet while the dispute is still open — that is the loop the `force_released` marker exists to break.
- `if held, ok, herr := t.refundReservationHeld(ctx, cmd.DepositID); herr != nil {`: A REFUND ORDER holding this deposit's lot out of circulation makes the revocation undecidable, and this is the authoritative check — B4a's callers each perform their own, earlier and against a view read before the lock.

  Two reasons, and the second is the one that would otherwise fail obscurely. The classification reason is B4a's own: a refund order in flight is about to take the principal back to the customer's card, so how much of this withdrawal is revocable credit and how much is platform loss depends on an outcome nobody has yet. The mechanical reason is LG-I3: the lot's remaining value is counted in `reserved_refunds`, so revoking it drives `reserved > Σ grant_remaining` and the transaction aborts at the flush with a constraint name that says "wallet" and explains nothing.

  So it is refused RETRYABLY, and the order's own settlement or cancellation wakes the blocked rows for this deposit immediately (the same mechanism a dispute's verdict uses). Nothing is decided while both answers are possible.
- `if err := t.freezeForReversal(ctx, cmd, t.wallet.Version); err != nil {`: NOT suppressible: money moved in THIS call, so the floor is this transaction's wallet version. An override granted before this withdrawal was decided on facts that no longer hold, and honouring it here would leave a wallet trading against money that has just left — the inquiry-that-escalates sequence.

### `txn.freezeForReversal`

freezeForReversal applies the freeze, for the reversals that call for one.

A DISPUTE freezes: paid AND free traffic are blocked while money is actively in dispute, and AZ-34's epoch bump invalidates every outstanding status lease without having to reach its holders. An EXTERNAL REFUND does not — see billing.ReversalOrigin for why the two differ, and note that the zero value is the freezing one.

The hold is keyed on the reversal's own id, so a won dispute can only ever release the freeze IT took. That is the whole B4a change: B2 compared a reason string, which can name exactly one holder and therefore cleared the freeze of a wallet two disputes were holding. `overrideFloorVersion` is the wallet version an audited override has to have been granted at or after in order to suppress this hold. Its two values are the two meanings a call here can have: zero for a re-assert that moved no money (a repair, which an override outranks), and this transaction's own wallet version for a withdrawal happening now (which outranks an override granted before it).

The second value is `t.wallet.Version` — the same number the debit stamp records in this transaction — so the intermediate acquire and the settlement's final freeze step reach the same conclusion instead of disagreeing halfway through.

### `txn.reversalCompensated`

reversalCompensated reports whether this reversal has already been given back.

It reads the LEDGER, because the compensation effect is the thing that cannot happen twice (LG-7) and is therefore the only authoritative answer to "is this reversal finished".

### `txn.loadDepositLots`

loadDepositLots reads the lots a deposit created, and ONLY those.

The scoping is the whole point of LG-12, so it is expressed as a query predicate rather than as a filter the caller is trusted to apply: a lot belongs to the deposit iff its `source_key` names that deposit, which is the same key `deposit_credit`'s effect uses.

- `` rows, err := t.tx.Query(ctx, ` ``: The provenance match requires `origin = 'deposit'` AND the deposit id, not the deposit id alone. That was a real over-match: a restitution grant records the REPAYING DEPOSIT in its provenance (LG-13c makes the triple mandatory), so a later reversal of that deposit would have revoked the restitution lot — money handed back for a DIFFERENT dispute — violating LG-12's scoping and LG-I8, and producing the wrong revocation/debt split. Only a lot the deposit CREATED carries origin = 'deposit'.

### `debtRaise`

debtRaise describes one debt increase.

### `txn.raiseDebt`

raiseDebt creates or increases one obligation and records its movement.

The obligation row carries the DECLARED balance and the movement rows carry the history; LG-I7a requires the two to agree PER SOURCE, not merely in aggregate, because an aggregate-only check lets errors cancel — two obligations recorded as 40 and 10 when the history says 30 and 20 still total 50, and LG-13 then computes the wrong compensation for both disputes with the ledger identity intact throughout.

- `` tag, err := t.tx.Exec(ctx, ` ``: The DO UPDATE carries a WALLET predicate. `debt_source_id` is the primary key, so without it a dispute id that already exists on ANOTHER subject's wallet would have its obligation incremented there, while `t.dDebt` moved this wallet's aggregate — a cross-wallet corruption that leaves both wallets' identities looking plausible. The affected-row assertion is what turns the mismatch into a refusal instead of a silent no-op.

### `txn.assertObligationIncurredAt`

assertObligationIncurredAt refuses a redelivered reversal that would move the obligation's position in LG-11a's repayment order.

The order is (incurred_at ASC, debt_source_id ASC), so `incurred_at` decides which obligation the NEXT deposit repays first. Two deliveries of "the same" reversal that disagree on it are asserting different things about a customer's money, and LG-7 makes an unequal duplicate a conflict rather than a no-op.

- `return nil`: The reversal fully revoked the deposit's own lots, so no obligation was ever created and there is nothing to compare.

## status.go

### `Store.ReadSubjectStatus`

ReadSubjectStatus reads the wallet and its lifecycle state in ONE statement.

\# Why one statement rather than two reads

Two reads would be two MVCC snapshots. A freeze commits between them and the answer carries the pre-freeze `frozen_at` with the post-freeze `freeze_epoch` — or the reverse — which is a status lease that says OK while carrying the epoch bump that was supposed to invalidate it. AZ-34's whole mechanism is that the epoch and the state it describes travel together, so they are read together. A single statement sees one snapshot by construction, with no explicit transaction and no lock: this is a hot read on the admission path and it must not queue behind a wallet writer.

\# Why the join is INNER

`wallets.org_public_id` has an FK to `billing_subjects`, so a wallet without a lifecycle row is not constructible today — but reading it as an OUTER join and defaulting the state would make the day that constraint is relaxed a silent admission of a subject whose state nobody knows. An inner join makes the impossible case answer "no wallet" (503) rather than "ACTIVE".

- `return billing.SubjectStatusSnapshot{}, &billing.ProtocolError{`: The same refusal ReadWallet gives, for the same reason: a zero-valued wallet reads as "funded with nothing", which is a different and answerable fact from "billing has never provisioned this subject".

### `walletStatusColumns`

walletStatusColumns is walletRowColumns qualified to the wallet alias, plus the lapsed credit at $2 and the subject's lifecycle state.

It is derived from the shared projection rather than re-listed, so a column added to the wallet scan cannot be forgotten here — the two would stop lining up and the scan would fail loudly at the first test rather than quietly return a wrong field.

## store.go

Package ledger is the Postgres implementation of billing.Store.

Everything here is built on ONE primitive, [Store.withWallet]: a single transaction that takes the wallet row `FOR UPDATE`, hands a [txn] to the operation, re-derives the wallet's materialized aggregates from the rows the operation touched, and asserts LG-1 through LG-4 before commit.

LG-20 requires exactly this shape — "all mutations go through a closed set of typed operations over ONE wallet-lock + idempotency primitive; there is no ad-hoc SQL path into a financial table" — and LG-21 requires the assertion to run INSIDE the transaction: the identity is a runtime precondition, not a nightly report, so a violation aborts the transaction that would have caused it. The alternative the ADR explicitly rules out is one giant SQL function: that would put the money algebra in a place no unit test can reach and no reviewer can diff against the ADR.

The cost is deliberate and is written down in ADR-0003's Consequences: a hot wallet serialises on its lock. That is the trade for never having to reconcile a race.

### `Store`

Store implements billing.Store.

### `Store.retention`

retention is AZ-11's policy, validated at construction so an inverted pair cannot reach a request (AZ-I10 requires the rejection at boot).

### `Store.now`

now is injected so tests can pin the clock without sleeping. Money code that reads time.Now() directly cannot be tested for a replay horizon at all.

### `Config`

Config configures the store.

### `Config.MaxConns`

MaxConns bounds the pool. Billing answers admission decisions on the inference hot path, so the pool is sized for concurrency rather than for a background job.

### `Open`

Open builds a Store. It fails closed on an invalid retention policy: AZ-I10 requires lowering tombstone_retention below replay_horizon to be rejected at boot, because past that point a reaped tombstone lets a delayed Authorize create a new authorization over an operation that was already compensated.

- `bound, berr := dbutil.WithSearchPath(cfg.DSN, cfg.Schema)`: A pool that could not be bound to the configured schema is REFUSED, never opened unbound. Every statement in this package names its tables unqualified, so an unbound pool would resolve them against `public` — and the money tables that were not there would be created there by the next migration run rather than found.

### `Store.Close`

Close releases the pool.

### `Store.Retention`

Retention exposes the validated policy so the HTTP layer can answer with the same horizon the guards used.

### `Store.Now`

Now exposes the store's injected clock, so a background worker built on this store cannot end up sampling a different one. A sweep that read time.Now() while the store read a pinned test clock would be untestable for exactly the backoff behaviour it exists to implement.

### `Store.CoordinationPool`

CoordinationPool exposes the pool for NON-FINANCIAL coordination state.

It exists for exactly one caller — the `shedlock` lease table, which holds no money and is not covered by LG-20's closed set of typed operations. Anything that touches `wallets`, `credit_grants`, `ledger_effects`, `debt_*`, `credit_authorizations`, `deposits`, `purchase_operations` or `payment_events` goes through a typed method on this type instead; LG-20 forbids an ad-hoc SQL path into a financial table, and an exported pool is the most convenient possible version of one.

### `Store.LiveDelegationRevocations`

LiveDelegationRevocations returns the jtis of delegation tokens that have been revoked and could still verify.

NON-FINANCIAL, like CoordinationPool above: `delegation_revocations` holds no money and is not part of LG-20's closed set of typed financial operations. It is a typed method rather than another pool export because the caller needs one answer, not a connection.

The `expires_at > now()` filter is load-bearing, not tidiness. A jti stops mattering once no token carrying it could still verify, and the mint TTL is capped at 300 seconds, so this bounds the result to a set small enough for the caller to hold in memory and refresh on a timer — which it must, because the gateway mints a new jti per request and a per-jti cache would never hit.

### `txn`

txn is the handle an operation gets inside the wallet lock. It carries the transaction and the locked wallet, and it accumulates the aggregate deltas the operation caused so [Store.withWallet] can write them once.

Accumulating deltas rather than letting each step UPDATE the wallet is what makes the invariant assertion meaningful: the check runs against ONE post-image, so a sequence of individually-plausible updates cannot pass by being checked between each other's effects.

### `txn.freezeReasonMoved`

freezeReasonMoved marks a wallet-row write that changed only which hold owns the freeze (B4a). It is dirty WITHOUT being an epoch bump: no lease's answer changes when a still-frozen wallet re-points its reason, but the row was written, so `version` and `updated_at` must move or a cached copy would keep claiming a reason that is no longer true.

### `txn.dirty`

dirty reports whether this transaction moved any wallet aggregate. It is enumerated field by field rather than tracked by a flag each mutation has to remember to set: a forgotten flag would silently skip the flush and lose a real movement, whereas a forgotten FIELD here is a compile-time-visible omission next to the struct it belongs to.

### `walletColumnTemplate`

walletColumnTemplate is the projection every wallet read uses, kept in one place so a new column cannot be added to the scan in one query and forgotten in another.

`%[1]s` is the table QUALIFIER, and it exists because the status read joins `wallets` to `billing_subjects` — two tables that both carry `updated_at` and `created_at`, so an unqualified projection is an ambiguous-column error the moment a second table enters the FROM clause. Keeping one template rather than a second hand-written list is what stops the two drifting: a column added below appears in both forms or in neither.

### `walletRowColumns`

walletRowColumns is the unqualified projection, for the single-table reads.

### `qualifyWalletColumns`

qualifyWalletColumns renders the projection against a table alias.

### `scanWallet`

scanWallet reads a wallet row.

Every money column is cast to `text` in SQL and parsed by money.Parse rather than scanned into a float or a big.Rat. numeric(24,12) renders as a fixed 12-digit decimal string, money.Parse accepts exactly that, and the round trip is therefore exact by construction — whereas a float64 scan would lose precision silently on the very values this service exists to be exact about.

### `scanWalletWithExtra`

scanWalletWithExtra scans the wallet projection followed by `extra` destinations, for a query that selects additional columns after it.

The extras come AFTER the wallet columns because that is the only order in which one shared scan can serve both shapes: the wallet projection is a fixed prefix, so a caller appending a column to its SELECT appends a destination here and nothing about the shared part moves.

- `w.PurchasedPrincipal = purch`: The two LIFETIME accumulators stay decimal STRINGS and are never parsed.

  They are display-only — nothing computes with them and no invariant mentions them — but they grow without bound, so funnelling them through an int64 capped at ~$9.2M would eventually make every wallet operation fail: the UPDATE ... RETURNING would succeed, the scan would not, and the transaction would roll back, leaving that wallet unable to settle anything. numeric(24,12) holds them exactly; Go simply passes them through.
- `{&w.AutoTopupThreshold, topupThreshold, "auto_topup_threshold"},`: The two policy figures are not aggregates, but they are compared against one (`available`) by the job's SQL and rendered as decimal strings by the API, so they take the same exact parse.
- `return billing.Wallet{}, fmt.Errorf("ledger: wallet %s.%s = %q: %w", w.OrgPublicID, f.col, f.src, perr)`: A stored aggregate that no longer fits the in-memory money type is reported, never truncated. See the money package doc: a wrapped total is the one arithmetic failure that makes an invariant checker report "balanced" on a corrupt wallet.

### `Store.ProvisionWallet`

ProvisionWallet is get-or-create, concurrency-safe under the org_public_id UNIQUE constraint.

`INSERT … ON CONFLICT DO NOTHING` then SELECT, rather than SELECT-then-INSERT: the latter has a window in which two callers both miss and both insert, and only one of them gets an error. ON CONFLICT makes the loser's insert a no-op and the following SELECT returns the winner's row, so both callers observe ONE wallet and neither has to interpret a constraint violation.

A billing subject row is provisioned alongside it, because a wallet with no subject projection has no lifecycle state and every admission decision would have to guess. Its state starts ACTIVE with subject_version 0, so the first real lifecycle event (version >= 1) always wins under BS-11a.

### `readWalletSQL`

readWalletSQL reads one wallet and its lapsed credit from ONE snapshot, so a concurrent expiry can never be counted in neither figure or in both.

### `Store.ReadWallet`

ReadWallet returns the wallet, or CodeWalletNotFound.

### `Store.withWallet`

withWallet is THE primitive. It opens one transaction, locks the wallet row, runs `fn`, applies the accumulated aggregate deltas, asserts LG-1..LG-4, and commits.

`subjectID` may be empty for the operations that legitimately have no wallet in scope — a cancellation tombstone (AZ-7) is created before billing knows which subject the lost Authorize was for. In that case no row is locked and no aggregate moves, which is correct: a tombstone asserts that no allocations were ever held (AZ-I4).

### `Store.walletIn`

walletIn is [Store.withWallet] inside a transaction the CALLER owns: it locks the wallet row, runs `fn`, applies the aggregate deltas and asserts LG-1..LG-4, but neither begins nor commits. It exists for the few writes that must take a different lock BEFORE the wallet lock in the same transaction (the card-detach serialization lock, see cardLockNamespace), so the lock order is fixed by the caller rather than nested inside `fn`.

- `t.now = s.now()`: The decision clock is sampled AFTER the lock, not before it. A transaction can wait an arbitrary time on a hot wallet, and a `now` captured before the wait would then treat an expired lot as spendable, a closed refund window as open, or a stale operation as inside the replay horizon.

### `txn.crossesDebtBoundary`

crossesDebtBoundary reports whether this transaction moves the wallet ACROSS the AZ-32 debt boundary, in either direction.

\# Why the epoch has to move here and not only on a freeze

AZ-34 requires `freeze_epoch` to be bumped on every freeze, unfreeze AND debt-crossing transition, and only the first two were implemented. The epoch is what invalidates every outstanding status lease WITHOUT billing having to reach the replicas holding them — so with the debt half missing, an org that falls into debt keeps being served free traffic for a whole lease lifetime, and the core replica holding the OK lease never learns that anything changed. The wall-clock `not_after` alone cannot close that: it is the slow half of the mechanism, and the epoch is the fast one.

The post-image is DERIVED from the deltas rather than read back after the UPDATE, so the bump travels in the same statement. Reading it back would need a second write to apply the bump, which is a second `version` advance for one logical change.

- `after := billing.Wallet{LedgerBalance: postLedger, OutstandingDebt: postDebt}`: The DOMAIN's predicate on both sides, not a local re-spelling of it: the status a lease publishes and the transition that invalidates it have to be the same test, and the direction two spellings would disagree in is a lease that still says OK for a subject that owes money.

### `Store.flushWallet`

flushWallet applies the accumulated deltas and asserts the invariants.

The aggregates are moved by DELTA rather than recomputed from a full aggregate query, for one specific reason: a recompute-and-overwrite would mask a bug in an operation's own arithmetic — the wallet would always look consistent with the rows, even when the operation had written the wrong rows. Moving by delta and then CHECKing the identity means a wrong delta is a constraint violation, which is what we want to hear about.

The table CHECKs of the schema are the second, independent line of defence; the Go assertion below names the rule, which a constraint violation does not.

- `if !t.dirty() {`: A transaction that moved nothing writes nothing.

  This is AZ-6b: a refusal leaves the row exactly as it was. Every protocol refusal reaches here (the transaction commits deliberately, so AZ-22d's fence advance is durable), and an unconditional UPDATE would bump the wallet's `version` and `updated_at` on each one. `version` is the optimistic-concurrency token this service publishes on GET /v1/billing/credits, so a version that advances when nothing changed is a token that lies — a caller holding it would re-read and re-decide for no reason, and a drift check comparing versions across replicas would report differences that are not differences.

  The invariants are still asserted below, against the values already read under the lock, so a wallet that was ALREADY broken is caught even on a read-only path.
- `freezeBump = 1`: ONE increment even when both fire. AZ-34 needs the counter to be MONOTONE and to change on every transition; it does not need to count transitions, and a wallet that both froze and crossed into debt in one transaction has made one observable change to what a lease may say.
- `if failures := w.CheckInvariants(); len(failures) > 0 {`: LG-21: assert inside the transaction, before commit.

### `translateCommitError`

translateCommitError turns the constraint names the baseline schema declare into ProtocolErrors that name the ADR rule, so an operator reading an alert sees "LG-1" rather than a Postgres constraint string.

### `constraintRules`

- `"uq_refund_orders_active_per_deposit": {"B4b-one-order", "this deposit already has a refund order that has ...`: B4b. All three are backstops rather than the primary defence — the wallet lock serialises the writers that take it — so a violation means a writer that did NOT take the lock, which is exactly the case a constraint name has to explain.
- `"billing_ops_audit_on_behalf_of_check": {"OPS-on-behalf-of", "on_behalf_of must be between 1 and 255 charac...`: the schema. The HTTP layer bounds `on_behalf_of` before any verb runs (requireOnBehalfOfFits), so these fire only for a writer that bypassed it — and then they name the rule instead of leaving a bare 500 on a recovery verb. Postgres names an inline column CHECK `<table>_<column>_check`.
