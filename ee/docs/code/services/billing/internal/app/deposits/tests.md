# ee/services/billing/internal/app/deposits: tests

## autotopupguard_test.go

### `TestAnAutoTopupWhoseWalletClimbedBackAboveThresholdIsRefusedAtTheClaim`

TestAnAutoTopupWhoseWalletClimbedBackAboveThresholdIsRefusedAtTheClaim pins the fourth predicate of the claim-time re-check.

The job scans its candidates with no lock and then works through them serially, a provider round-trip each, so a wallet late in a batch was selected minutes before its turn — long enough for its owner to top up by hand. The claim re-asserts enabled / not frozen / no debt under the wallet lock; it must re-assert BELOW THRESHOLD too, or the customer who just bought credit is charged a second time for a balance that is no longer low.

- `h.creditedDeposit(t, subject, "own-topup", "20")`: Selected at zero balance — then the customer's own purchase lands.
- `policy, _ := h.svc.ReadAutoTopup(ctx, subject)`: The policy itself is untouched: nothing was declined, nothing is disabled.
- `res, err := h.svc.RunAutoTopup(ctx, 30*time.Second)`: And the job agrees: the wallet is simply not a candidate any more.

### `TestAnAutoTopupWhoseAmountTheScheduleNowRefusesIsSwitchedOff`

TestAnAutoTopupWhoseAmountTheScheduleNowRefusesIsSwitchedOff pins the permanent-refusal path in the job.

SetAutoTopup validates the amount against the fee schedule once, at set-time. When finance tightens the schedule afterwards the stored amount is refused by the purchase path's quote on every pass, before any provider call. That used to be logged as a plain "error" — which by design never counts towards MaxFailures, because it is not a card verdict — so the policy stayed armed and the job refused it every interval forever with nothing telling the customer. A deterministic refusal switches the policy off on the spot with its own reason, so the GET says what to change (the amount, not the card).

- `pool := h.pool(t)`: Finance tightens the schedule: the launch row is retired at this instant and a successor with a $50 minimum takes over. $20 is now unsellable.
- `h.advance(time.Minute)`: The next pass has nothing to do: a disabled policy is not a candidate, so the refusal does not repeat every interval.
- `if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{`: The remedy is a new amount, and re-enabling with one clears the reason.

## autotopupoverlap_test.go

### `listGateStore`

listGateStore is the ledger store with one seam: a hook that runs after the auto top-up candidate scan has answered. Every other method is the real store's, promoted through the embedding, so the service discovers the same optional ports it would in production.

### `TestOverlappingAutoTopupPassesChargeAWalletOnce`

TestOverlappingAutoTopupPassesChargeAWalletOnce reproduces the shedlock overrun.

The job's lease has no renewal. A pass that outlives `atMostFor` (it works its candidates serially, one provider round trip each) loses the lease, another replica takes it, and the two passes overlap. They sit in DIFFERENT idempotency buckets, so the `(subject, client key)` uniqueness that makes a same-bucket race a replay does not apply. What stood between them and a second charge was the candidate scan's "no auto top-up in flight" conjunct — read with no lock, by the old pass, before the new pass's deposit existed.

The interleaving is forced, not hoped for:

1. the OLD pass scans and is parked right after its scan (wallet selected);
2. the NEW pass, one bucket later, scans, claims and reaches the provider, where the fake parks its charge — the deposit is durable and in flight, the balance not yet credited;
3. the old pass resumes and works the wallet it selected in (1).

At most one card charge may result.

- `base := h.now`: Two replicas over the same store and provider. Each has its OWN fixed clock, so the passes land in different 30-second buckets without anyone writing the shared harness clock while a pass is running.
- `<-oldListed`: (1) the old pass has selected the wallet
- `select {`: (2) the new pass's charge is parked at the provider
- `close(oldGo)`: (3) the old pass works its stale candidate while the new charge is in flight. It must finish on its own: nothing it needs is held across the parked provider call.

## binding_test.go

Metadata-only attribution.

A settlement resolves its deposit through our own UNIQUE provider-id columns whenever it can, and those are unforgeable: the row holds an id we created. The fallback is not. A `payment_intent.succeeded` whose intent we never recorded can only be attributed through `tokevo_deposit_id` METADATA — and then every remaining check compares the payload against the row the payload selected, leaving amount, currency and livemode, all three of which the payer chooses.

So another product on the same Stripe account, or a webhook secret paired with an API key from a DIFFERENT account (the boot band check proves a band, not an account identity), could have credited a deposit for money we never received. These tests pin both halves of the fix: the product binding, and the re-read through our own credential.

### `mintedFor`

mintedFor is the tag a legitimate object created by us would carry.

### `TestMetadataOnlyRecoveryRefusesAnUnboundObject`

TestMetadataOnlyRecoveryRefusesAnUnboundObject is the attack, verbatim.

Everything the pre-fix verification checked agrees: the deposit id is ours, the amount is exactly what we quoted, the currency matches, the livemode matches the band. The ONLY thing missing is a product binding — which is the only thing a foreign caller cannot produce.

- `if state := h.inboxState(t, "evt_unbound"); state != "failed" {`: FAILED rather than processed: a refusal on this path is either an attack or a misconfiguration, and both need to stay visible on the ops surface.

### `TestMetadataOnlyRecoveryRefusesATagForDifferentTerms`

TestMetadataOnlyRecoveryRefusesATagForDifferentTerms pins what the tag COVERS.

A binding over the deposit id alone would authenticate any amount charged against that deposit. The tuple includes the gross and the quote version precisely so a tag minted for one purchase cannot authenticate another.

### `TestMetadataOnlyRecoveryNeedsTheAccountToConfirm`

TestMetadataOnlyRecoveryNeedsTheAccountToConfirm pins the SECOND half.

A valid tag says "we created this object for this deposit". It does not say "the money is in our account" — and it cannot, because a tag is a value that travels with a payload. The re-read through the configured Stripe credential is what answers that, and it is the check that catches the accident the band check cannot: a webhook secret paired with an API key from another account.

- `h.deliver(t, unboundIntentSucceededEvent("evt_noconfirm", "pi_foreign_002", sess, false,`: A perfectly valid binding, and the session is NOT paid in our account.

### `TestMetadataOnlyRecoveryCreditsALegitimateUnboundIntent`

TestMetadataOnlyRecoveryCreditsALegitimateUnboundIntent is the other direction, and it matters as much: the fix must not break the case the fallback exists for.

The faithful shape of that case is narrow. The deposit HAS a session — that is required, because the claim has to converge on a provider object we recorded — but it never recorded the payment INTENT, so a `payment_intent.succeeded` for it carries no id we know and only its metadata can attribute it. (A create response that omits `payment_intent` is a real Stripe shape: what it includes depends on expansion.)

With a valid binding, a stored session to converge on, and the money visible in our own account, it credits — once.

- `h.deliver(t, unboundIntentSucceededEvent("evt_legit_again", sess.PaymentIntentID, sess, false,`: A redelivery of the same fact is still a no-op, because exactly-once comes from the ledger and not from any of this.

### `TestMetadataOnlyRecoveryIsRefusedWithoutASecret`

TestMetadataOnlyRecoveryIsRefusedWithoutASecret pins the presence rule.

No binding secret means metadata-only recovery cannot be proved, so it is REFUSED rather than performed unverified. The rest of the deposit surface is untouched — every other attribution goes through our own unique columns — and the assertion below is what makes "the surface still works" a fact rather than a claim.

- `facts := billing.ProviderPaymentFacts{`: Metadata-only: refused, even though the payment is real and the tag would have verified under a configured secret.
- `facts.CheckoutSessionID = sess.ID`: And the ordinary path — resolution through our own unique session id — is completely unaffected.

### `TestOperatorReplayChecksCurrentProviderState`

TestOperatorReplayChecksCurrentProviderState is the third leg of the review's finding: "operator replay must check CURRENT provider state, not historical Paid facts".

The stored payload is what the provider said once. A Checkout session's `payment_status` stays `paid` after a refund and after a dispute, so replaying a stored "paid" payload would credit money Stripe has already taken back — and the credit is write-once, so nothing downstream could undo it.

- `h.ingest(t, checkoutCompletedEvent("evt_replay_"+tc.name, paid, false))`: The event arrives and is stored but not yet drained — the ordinary shape of a backlog, and the state an operator replays from.
- `tc.spoil(h, res.SessionID)`: Then the money goes away, and the operator presses replay.

### `TestOperatorReplayStillCreditsAGoodPayment`

TestOperatorReplayStillCreditsAGoodPayment is the control for the test above.

A recheck that refused everything would look identical to a recheck that works, and the whole reason the replay button exists is to recover a payment whose first delivery failed.

### `TestAReadThatSeesARefundRefusesTheCredit`

TestAReadThatSeesARefundRefusesTheCredit pins the gate one level down, on the sweep rather than on a replay.

The reconcile read is the other path that sees current state, and it must refuse for the same reason. Without this, a deposit whose payment was refunded before it was ever credited would be credited by the next sweep.

## candidate_test.go

Recovering a PARKED, session-less deposit.

Every automatic park happens to a deposit with no recorded checkout session — that is the condition that makes a re-drive unsafe. So an operator verb that could only ever re-read the deposit's own recorded object refused every parked deposit for exactly the reason it was parked, un-parked it on the way, and left it to be re-parked and re-paged by the next sweep. The operator learned nothing, and "no session recorded" is a fact about our row rather than about Stripe: the whole premise of an ambiguous success is that a session may exist there with its response lost.

What an operator can do that no automatic path can is FIND it. These tests pin what happens when they do, and what happens when the thing they found is not ours.

### `parkedSessionlessDeposit`

parkedSessionlessDeposit produces the exact state: the provider created a session, the response was lost, and the deposit aged past the idempotency retention so the sweep parked it.

- `lost := h.stripe.sessionForIdempotencyKey(t, billing.CheckoutIdempotencyKey(dep.DepositID))`: The session that exists at the provider and that we never recorded. An operator finds this in the dashboard; the test knows it because the fake keeps it.

### `TestAParkedDepositIsRecoveredFromASuppliedSession`

TestAParkedDepositIsRecoveredFromASuppliedSession is the whole point of the verb: the money is recoverable, and this is the only path to it.

- `h.stripe.pay(lost)`: The customer did pay the session we lost track of.
- `if _, err := h.store.RecordOperatorReconcile(context.Background(),`: The operator files the request (audited, and it does NOT un-park) and supplies what they found.
- `if out.ProviderSessionID != lost {`: One transaction did all three: bound the session, cleared the park, credited.
- `if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {`: It is out of the ops queue and out of the sweep, because it is finished.

### `TestASuppliedSessionMustProveItself`

TestASuppliedSessionMustProveItself is the other half, and it is the half that decides whether the verb is safe to expose.

The candidate is a bare id typed by a human — the weakest provenance in the system, weaker than a signed webhook. Each case below is a plausible mistake or a deliberate attempt, and every one of them must leave the deposit exactly as it was: parked, unbound, uncredited.

- `other := h.create(t, subject, "op-candidate-other", "25.00")`: A REAL, PAID session in the same account belonging to a DIFFERENT deposit. This is the dangerous one: the money is real, the amount matches, and only the product binding says it is not this deposit's.
- `if d := h.deposit(t, other.DepositID); d.ProviderSessionID != other.SessionID {`: The other deposit is untouched too — its payment was not stolen into this one, which is what the UNIQUE session column and the binding both defend.

### `TestACandidateCannotOverrideABoundSession`

TestACandidateCannotOverrideABoundSession pins the non-parked case.

A deposit that already owns a provider object does not need a candidate, and an operator typing a different one is the same hazard as a payload naming a different one. An operator's keystroke is not more authoritative than a signed webhook.

- `if _, err := h.svc.ReconcileNow(context.Background(), res.DepositID, billing.ReconcileCandidate{}); err != ...`: The same call with no candidate — or with the right one — re-reads normally.

### `TestACandidateNeedsABindingSecret`

TestACandidateNeedsABindingSecret pins the presence rule on this path too.

With no binding secret there is nothing that can distinguish a session we created for this deposit from any other paid session in the account — and this is the one path where the deposit has no recorded object to converge on, so the tag is the only evidence available. It refuses.

- `if _, err := h.svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{SessionID: ...`: And with the secret configured, the same candidate recovers it — so the refusal above is about the missing secret and nothing else.

### `TestMixedIdentifiersAreRefused`

TestMixedIdentifiersAreRefused is the exported settlement command's own provenance gate.

`resolveDeposit` stops at the FIRST identifier that matches, so facts carrying a foreign checkout session AND this deposit's real payment intent resolve through the intent — and the conflicting session used to be dropped on the floor while the stored session was confirmed and credited. The drain checked for this; the exported command did not.

- `PaymentIntentID: dep.ProviderPaymentID,`: The deposit's REAL intent, so resolution succeeds through it...
- `CheckoutSessionID: "cs_a_foreign_products_session",`: ...while the session names somebody else's object entirely.
- `facts.CheckoutSessionID = sess.ID`: Every other combination of the same identifiers still works, so the gate is about the CONTRADICTION rather than about the extra field.

### `TestMixedIdentifiersCoverEveryProviderObject`

TestMixedIdentifiersCoverEveryProviderObject widens the same rule to the two objects a finance reconciliation joins on.

The balance transaction and the customer were never compared on the caller's facts, and they are the ones whose disagreement is most likely to be found by an accountant rather than by us.

- `h.advance(time.Hour)`: Settled through the sweep, so the charge, the balance transaction and the customer are all bound.
- `h.assertCreditedOnce(t, subject, res.DepositID, "25.00")`: Still exactly once after every refusal.

## compensationgate_test.go

The gates that stop a compensation, or a replayed reversal, from handing a customer money the provider is still holding.

Every one of them is reachable only through the EXPORTED B2 operations rather than through B4a's settlement, which is exactly why they are worth pinning: the settlement's own state machine already refuses these, so a regression there would be invisible without a test that goes around it.

### `TestAnExternalRefundIsNeverCompensated`

TestAnExternalRefundIsNeverCompensated closes the sharpest of them.

A refund and a chargeback share the reversal shape, so the compensation primitive would happily accept a refund's source key — and the customer would then hold the money on their card AND the credit in their wallet, for one payment. There is no "won verdict" for a refund: the customer asked for it.

### `TestALostDisputeIsNeverCompensated`

TestALostDisputeIsNeverCompensated is the same gate on the dispute side.

LOST means the money is gone for good. Compensating it restores the lots and cancels the debt — handing the customer credit for a chargeback they won.

### `TestAReplayedReversalDoesNotRefreezeACompensatedDispute`

TestAReplayedReversalDoesNotRefreezeACompensatedDispute is the sequence that would otherwise leave a wallet frozen forever.

```text
debit (hold taken) → WON → compensate (hold released, wallet thawed)
→ a redelivery of the ORIGINAL created event
```

The duplicate reversal deliberately re-asserts the freeze, because a redelivery for an OPEN dispute must find the wallet frozen even if something thawed it. For a COMPENSATED one that is wrong twice over: the customer has their money back, and no future transition will ever run to release the new hold — the dispute is already terminal.

- `res, err := h.store.ApplyReversal(ctx, billing.ReversalCommand{`: A direct replay of the reversal — what a re-drive of the original event, or an operator re-running the B2 operation, looks like.

### `TestAManualFreezeIsScopedToItsWallet`

TestAManualFreezeIsScopedToItsWallet pins the hold key that was global by accident.

Active-hold uniqueness is on (kind, key), so a manual key of the bare string `operator` made the SECOND manually-frozen wallet anywhere in the deployment collide with the first — refused as a foreign owner, and left unfrozen. A freeze an operator asked for and did not get is the worst possible outcome for this verb.

- `if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{`: And each releases independently.

### `TestTheGenericFreezeVerbRefusesADisputeKind`

TestTheGenericFreezeVerbRefusesADisputeKind closes the surface that let any caller attach a dispute id to any wallet.

A dispute id is global at the provider, and the active-hold key is global here, so the FIRST caller to claim one wins: the real chargeback would then find its own hold owned by a foreign wallet and refuse forever. The dispute kind is taken by the settlement, under the wallet lock, keyed on the reversal it belongs to — never by a caller that chose both.

### `TestAnUnknownReversalOriginIsRefused`

TestAnUnknownReversalOriginIsRefused pins the validation on the field whose default freezes.

`ReversalOriginDispute` is the zero value on purpose — a reversal whose origin nobody stated must be treated as a chargeback rather than kept quiet — but that makes a MISSPELLED origin a wallet frozen by a typo, with a dispute hold no dispute transition will ever release.

## config_test.go

### `stubStore`

stubStore satisfies billing.DepositStore without a database.

Its existence is the point of the port being a separate interface from billing.Store: the deposit flow's collaborator can be faked without standing up the whole authorization protocol. Every method panics, because these tests are about the CONSTRUCTOR — a panic here would say "this test reached the store", which is the information wanted.

### `stubProvider`

stubProvider is the same idea for the provider port.

### `stubRegistry`

stubRegistry wraps a stub in the one-member registry the constructor takes.

### `TestNewRefusesAnUnsafeCheckoutConfiguration`

TestNewRefusesAnUnsafeCheckoutConfiguration pins the configuration checks that protect the redirect leg.

Each refusal has a distinct consequence, which is why they are separate checks rather than one "is this sane" pass:

- no return base URL: billing would have to take one from the client, and a client-supplied return URL on a route that mints a capability is an open redirect that leaks the capability through the Referer of whatever page the attacker names.
- a relative URL: Stripe requires an absolute one, so this would be a 400 per purchase instead of a boot failure.
- a callback TTL that does not outlive the session: a customer pays and then hits a dead link. The money is fine (the webhook credits it) but the experience is indistinguishable from a lost payment.

- `withSlash := base`: A trailing slash is normalised rather than refused, so an operator's URL with or without one produces the same callback path.

### `TestNewRefusesMissingCollaborators`

TestNewRefusesMissingCollaborators pins that neither port may be nil. A deposit flow with no provider cannot sell credit and a flow with no store cannot record it; either one mounted would be a 500 where a 404 is the truth.

## confirm_test.go

Confirmation before settlement, and the two things a stored payload may never do: authorise a mutation on its own, or cause something to be CREATED.

### `TestABackloggedPaidEventIsConfirmedBeforeCrediting`

TestABackloggedPaidEventIsConfirmedBeforeCrediting is the general case of what used to be a special one.

The re-read against current provider state was gated on "was this an operator replay", and that is far too narrow. A backlogged event, an event retried after a transient failure, and a plain redelivery are all exactly as stale as a replay — and much more common. Nothing here replays anything: the event is ingested, the payment is refunded at the provider, and the ORDINARY drain runs.

- `h.ingest(t, checkoutCompletedEvent("evt_backlog", paid, false))`: The event lands in the inbox and waits — a backlog, a lease that expired, a worker that was restarted. No replay is involved.

### `TestAPaidEventNeverCreatesAPayableSession`

TestAPaidEventNeverCreatesAPayableSession is the sharpest of the never-create rules.

The paid-claim path used to call the SWEEP's reconcile, and that one re-drives a checkout for a deposit with no session. So an event asserting "this deposit was paid" could mint a fresh payable session for a purchase nobody had paid for: an assertion of payment producing a way to pay.

- `tag := h.binder(t).Sign(billing.BindingOf(dep))`: A paid claim carrying a VALID product binding for this very deposit — the strongest evidence a payload can carry — and it still must not create.

### `TestMetadataCannotPoisonAStatus`

TestMetadataCannotPoisonAStatus closes the other half of the metadata rule.

The binding gate only ever guarded CREDITING. A non-paying event — a failure, a cancellation, an expiry — attributed purely by caller-writable metadata could still advance a live deposit's status and bind provider ids to it write-once. So a foreign product on the same Stripe account could mark somebody's paid-and-pending purchase FAILED by naming its deposit id.

- `h.deliver(t, paymentIntentFailedEventWithIntent("evt_poison", "pi_foreign_poison",`: (a) A failure event whose payment intent we have never seen, naming our deposit in metadata, with no product binding.
- `tag := h.binder(t).Sign(billing.BindingOf(before))`: (b) The same event WITH a valid product binding is still refused, and this is the case that shows the tag alone is not enough: it covers the deposit, the subject, the gross and the quote version, but NOT the provider object id — so a same-account product can copy a valid one onto its own object. The deposit's own intent is what the event has to agree with.
- `h.deliver(t, paymentIntentFailedEvent("evt_poison_real",`: (c) The LEGITIMATE path still works: the same failure carrying the intent this deposit actually owns resolves through our own unique column, so the payload's status and its decline code are recorded.

### `TestMetadataOnlyClaimNeedsAStoredProviderObject`

TestMetadataOnlyClaimNeedsAStoredProviderObject is the convergence rule, and it is not redundant with the binding.

The HMAC tag lives in the provider's METADATA and covers (deposit, subject, gross, quote version). It does NOT cover the provider object id — so a product on the same Stripe account can copy a valid tag onto its own session. With a fallback to the payload's session id, the re-read would then confirm THAT object, in our own account, and every check would pass: the tag verifies, the money is real, the amount matches. Requiring the object to be one WE recorded is what makes the re-read mean anything.

- `_, _, readsBefore := h.stripe.counts()`: The claim names a session that is NOT one of ours — another product's object on the same Stripe account, carrying a copied but perfectly valid tag.
- `CheckoutSessionID: "cs_someone_elses_product",`: the object the payload names
- `if _, _, readsAfter := h.stripe.counts(); readsAfter != readsBefore {`: And it is refused BEFORE any provider read: the convergence rule is what makes the re-read meaningful, so it cannot be the re-read that discovers the problem. With the old fallback, this is the call that would have confirmed a foreign object in our own account.

### `TestTheSettlementCommandIsRecordedOnlyWhenCredited`

TestTheSettlementCommandIsRecordedOnlyWhenCredited pins the audit half.

`deposit:<id>:credit` names an ECONOMIC EFFECT. Stamping it on an event that credited nothing claims an effect that did not happen — and the inbox's settlement column is exactly what someone reads during an incident to ask "which events moved money".

- `h.deliver(t, paymentIntentSucceededEvent("evt_unconfirmed",`: A paid claim the provider does not confirm: the session is still unpaid. No command is recorded, and the event stays VISIBLE rather than being filed away as handled — "the payload says paid and the account does not" is either a foreign claim or a provider lag, and the two have to be told apart by a human.
- `paid := h.stripe.pay(res.SessionID)`: Now the payment is real, and the same shape of event records the command.

### `TestGraceExpiredPaymentIsRecoverableByAnOperator`

TestGraceExpiredPaymentIsRecoverableByAnOperator is HIGH-1's survivor.

The grace window is bounded on purpose, and past it the sweep stops looking. That leaves a real hole if the only operator verb is a manual close: closing records that a human stopped asking and credits nothing, so a payment that settled on day four would be abandoned with an audit trail saying it was handled. The re-read verb is the recovery path.

- `h.stripe.pay(res.SessionID)`: The payment settles, no webhook arrives, and the window closes.
- `if _, err := h.store.RecordOperatorReconcile(context.Background(),`: The operator asks. This is the whole point: the money is recoverable.
- `if n := h.countAudit(t, "deposit_reconcile", res.DepositID); n != 1 {`: And it is audited, because it moved money.

### `TestAnOperatorReconcileCannotCreate`

TestAnOperatorReconcileCannotCreate pins the one thing the verb must not do.

An operator asking about a payment is not authorising a new way to pay — with or without a candidate session. A deposit whose session was never recorded has nothing to re-read, and the honest answer is to say so and ask for the id, not to mint a fresh checkout for a purchase the customer may have abandoned days ago.

- `if pe := billing.AsProtocolError(err); pe == nil || pe.Code != billing.CodeOperatorReview {`: The refusal has to be actionable: it names the missing input rather than just failing, because the operator is the only party who can supply it.

### `TestVerificationRefusesAMismatchedPayment`

TestVerificationRefusesAMismatchedPayment pins the exact-match verification.

Every one of these is a payment that is NOT for this deposit, and each is refused with a named field. There is no tolerance anywhere, including on the amount: a payment for a different amount than we quoted is not a payment for this deposit, whatever the difference.

The mutations are applied to the PROVIDER's own view of the session, not to the caller's facts, and that is the whole shape of the fix this test was rewritten for. The settlement no longer rests on what a caller (or a stored webhook payload) asserts — it re-reads the provider and verifies THAT — so tampering with the caller's numbers would prove nothing about the gate. Making the provider wrong is now the only way to exercise it, which also makes this a stronger test than the version that fed structs to a function.

- `if _, err := h.svc.Credit(context.Background(), facts()); err != nil {`: The control: an honest provider credits.
- `mutations := map[string]func(*fakeSession){`: Each mutation must be refused. They run against an ALREADY-credited deposit, so a bug that let one through would be visible as a second effect — a stronger assertion than merely getting an error.
- `next := map[string]string{}`: A REPLACED map, not a mutated one, so the snapshot can restore it.
- `contradictions := map[string]func(*fakeSession){`: The two REVERSAL flags used to belong to the map above, as terminal paging refusals. B4a relaxes that gate and this is where the change is recorded:

  - for a CREDITED deposit, "the money came back" is no longer an unmodelable disagreement. It is a reversal, and B4a's settlement either finds one already applied (quiet success) or applies it. See TestTheB3ReversalGateIsNowIdempotent for that path with real refund and dispute objects behind the flags.
  - what is refused HERE is a provider view that CONTRADICTS ITSELF: a charge claiming refunded money with no refund object, or claiming to be disputed with no dispute. Neither has a modelled resolution, so both still refuse — but RETRYABLE rather than terminal, because a just-created refund or dispute can lag its charge by a moment and a terminal verdict would abandon a real reversal.
- `t.Run("another session", func(t *testing.T) {`: And a claim naming a session that is not this deposit's is refused too — that one is an ATTRIBUTION failure rather than a verification one, so it resolves nowhere and never reaches the money checks.
- `h.assertCreditedOnce(t, subject, res.DepositID, "25.00")`: Still exactly once, after every refusal.

## createinflight_test.go

### `undocumentedRetention`

undocumentedRetention is a provider that never says how long it remembers an idempotency key, so no create may ever be re-driven.

### `TestACreateStillRunningIsNotParked`

The deposit row is durable before the provider is called. A duplicate request or a sweep that finds it while that call is still running must not hand it to an operator; once the call cannot still be running, it must.

## customers_test.go

EnsureProviderCustomer's error paths.

The review asked whether this call can discard a database error: a Scan whose error is dropped, an advisory-lock Exec that silently did nothing, a commit whose failure is ignored. It cannot — every Scan, the lock Exec, the re-read and BOTH commits are checked, and the only discarded error in the function is the deferred `tx.Rollback`, which is correct (a rollback after a successful commit is a no-op that returns an error nobody can act on).

Reading the code proves that today. These tests are what keep it true, because the failure modes are exactly the ones a refactor reintroduces silently:

- calling Stripe with an unusable transaction. The provider call happens INSIDE the advisory lock, so a lock that was never taken means concurrent first deposits both create a customer — the donor's duplicate-customer race. A test cannot make Postgres fail the lock, but it CAN prove the provider is not reached on any path that failed before it.
- returning success after a failed binding commit. The caller then hands a customer id to Checkout that no wallet claims, and the next deposit for that wallet creates a second customer.

### `TestEnsureStripeCustomerNeverCallsTheProviderWithoutAWallet`

TestEnsureStripeCustomerNeverCallsTheProviderWithoutAWallet pins the first one. An unknown billing subject must refuse BEFORE the provider is contacted: a customer created for a wallet that does not exist is an orphan at Stripe that nothing will ever bind or clean up.

### `TestEnsureStripeCustomerSurfacesAProviderFailure`

TestEnsureStripeCustomerSurfacesAProviderFailure pins that a failed create is neither swallowed nor half-committed.

"Half-committed" is the dangerous half: if the transaction committed anyway, the wallet would be bound to nothing while the advisory lock was released, and the next call would see no customer and create a second one.

- `if _, _, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe,`: An empty id from a "successful" create is also a refusal, and it must not bind: an empty customer id would pass the NOT NULL column and then be sent to Checkout as a blank customer.
- `id, created, err := h.store.EnsureProviderCustomer(context.Background(), subject, billing.ProviderStripe,`: And a real create afterwards still works, so the failures above did not leave the wallet or the lock in a state that blocks recovery.

### `TestEnsureStripeCustomerDoesNotRecreateABoundCustomer`

TestEnsureStripeCustomerDoesNotRecreateABoundCustomer pins the fast path and the bind-once rule together.

The second call must not reach the provider at all — that is what makes the deterministic idempotency key a second line of defence rather than the only one — and a caller that tries to bind a DIFFERENT customer must be refused rather than quietly ignored.

- `if _, derr := h.pool(t).Exec(ctx,`: The database refuses a rebind independently, so the Go path is not the only thing protecting a customer that may already hold a payment method.

### `TestEnsureStripeCustomerRefusesAMissingCreateFunction`

TestEnsureStripeCustomerRefusesAMissingCreateFunction pins the last guard. A nil closure would otherwise panic inside the advisory lock, which is the one place a panic is expensive: the transaction unwinds and every other customer-creation attempt for that wallet waits for it.

### `bindWith`

bindWith is a Stripe-shaped customer binding around a create closure: a documented 24h window (so a retry is a replay and never parks) and a persisted request body the tests do not inspect.

## depositgauges_test.go

### `TestTheDepositAggregateSeesWhatThePageCannot`

TestTheDepositAggregateSeesWhatThePageCannot is the SQL half of the age gauge.

The unit test next door proves the scanner publishes from the aggregate; this one proves the aggregate answers the question. It is DB-backed because the defect is a property of the two queries' RELATIONSHIP — a page taken in sweep order cannot contain the oldest rows once there is a backlog — and a fake that modelled that relationship would be a fake asserting itself.

- `old := h.create(t, subject, "e5-ancient", "25.00")`: The deposit that matters: created first, then left for eleven days. In production it got there by failing to reconcile over and over, which is why its backoff deadline is the furthest out of anything in the table — and why the page, ordered by that deadline, puts it LAST.
- `const young = 4`: A crowd of young deposits, every one of them due sooner.
- `page, err := h.store.ListNonterminalDeposits(context.Background(),`: The premise, asserted rather than assumed: the sweep's own page — LIMITed below the size of the crowd — does not contain the oldest deposit.
- `snap, err := h.store.DepositGauges(context.Background())`: The aggregate: every nonterminal deposit, no limit, and the real oldest.

### `TestAParkedDepositIsCountedByItsOwnGauges`

TestAParkedDepositIsCountedByItsOwnGauges is the second half of E5.

Parking takes a deposit out of every automatic sweep — correctly, because an alert that re-fires every fifteen minutes about a condition only a person can change is an alert that gets filtered — and it therefore took the deposit out of every gauge built on the sweep. The row guaranteed to need a human was the one nothing counted.

It also pins the queue property: a MANUAL CLOSE takes a parked deposit off the gauge, because a close is the operator's verdict that it is finished. Without that, the parked gauge would only ever rise and would stop being actionable the first time somebody dealt with a row.

- `if snap.Nonterminal != 1 {`: The two sets PARTITION the unfinished deposits: the parked row is no longer nonterminal work, because nothing automatic will visit it again.
- `if _, err := h.store.CloseDepositManually(ctx, billing.CloseDepositCommand{`: An operator closes it. It leaves both sets — the sweep never had it, and the queue of things needing a person is now empty.

## detachlock_test.go

### `TestASlowProviderDetachDoesNotBlockTheWallet`

TestASlowProviderDetachDoesNotBlockTheWallet reproduces the second risk of the overlapping auto-top-up pass.

A card detach used to call the provider INSIDE the wallet transaction, after `SELECT … FOR UPDATE` on the wallet row. That row lock is the money lock: every authorization, settlement, purchase claim and auto top-up for the wallet takes it. So a slow provider detach (bounded only by a 10 s timeout) stalled the organisation's inference admission for as long as the provider took.

The fake parks the detach at the provider; while it is parked, a credit authorization on the same wallet must complete promptly. Then the parked detach is released and must still land with its usual effects.

- `actx, cancel := context.WithTimeout(ctx, 3*time.Second)`: A money operation on the same wallet while the provider is still answering.

### `TestConcurrentDetachesStillRespectTheLastCardRule`

TestConcurrentDetachesStillRespectTheLastCardRule pins what the old wallet lock was protecting, now that the provider call no longer runs under it: two detaches of a two-card wallet with auto top-up on must not both reach the provider. The second waits for the card lock while the first is parked at the provider, re-reads, and is refused before the provider hears of it.

### `TestAReconcileThatOvertakesADetachStillPromotesTheDefault`

TestAReconcileThatOvertakesADetachStillPromotesTheDefault pins the race the unlocked provider call opens: while a detach of the default card is at the provider, a card-list read reconciles, sees the card gone and records the detach first. The detach then finds the row already detached and must still leave the wallet with a default, or a live auto top-up policy is silently skipped (its candidate query requires an attached default card).

- `if _, err := h.store.ReconcilePaymentMethods(ctx, subject, billing.ProviderStripe,`: The list read: the provider no longer lists the first card.

### `TestAReconcileThatDropsTheDefaultPromotesAnother`

TestAReconcileThatDropsTheDefaultPromotesAnother covers the same gap without a detach in flight: the default card was removed at the provider (its dashboard), and the next list read must hand the default on.

## discovery_test.go

### `discoveringStripe`

discoveringStripe is the harness's Stripe adapter with the listing capability bolted on, so the discovery pass can be driven against real deposits without an Airwallex stand-in. What it lists is whatever the test hands it; the pass must treat that as an untrusted listing and settle every item through the ordinary path.

### `TestDisputeDiscoveryPassFollowsTheWindowRule`

TestDisputeDiscoveryPassFollowsTheWindowRule pins the window rule end to end: the first pass only plants the watermark; a complete window settles its items (a dispute we never had a row for is opened through the ordinary settlement) and advances the watermark once; an unattributable item is recorded as a failed, replayable inbox event and does not stop the pass; a pass that could not finish its window advances nothing and halves the window; a settlement error or a listing error leaves the watermark where it was.

- `rep, err := svc.DiscoverDisputes(ctx, 0)`: Pass 1: no watermark yet. It is planted at "now" and nothing is listed — the window [watermark, now] is empty.
- `h.advance(2 * time.Hour)`: Pass 2, two hours later: the window [planted − 24h, now] lists the dispute we never had a row for; it is opened through the ordinary settlement and the watermark advances to the window's end.
- `h.stripe.plantForeignDispute("du_foreign", "ch_foreign", 1000, nil)`: Pass 3: an item that resolves to no deposit is RECORDED and the pass goes on to advance; a second listing of the settled dispute is a free no-op.
- `h.drain(t)`: The drain processes it like any event: re-read, attribute, FAIL with the unattributable code — so it sits in the ops stuck list, replayable.
- `h.advance(time.Hour)`: Idempotent re-run: the same item on the next pass inserts no second event.
- `disc.set(nil, false, nil)`: Pass 4: budget spent before the window ended. Nothing advances; the window halves; the pass is not an error.
- `disc.set(nil, true, nil)`: Pass 5: a complete window grows the window back (doubling, capped).
- `wrong := facts`: Pass 6: an item from ANOTHER provider in this provider's listing is a settlement error — the watermark stands.
- `disc.set(nil, true, errors.New("airwallex is down"))`: Pass 7: the listing itself failing is an error and advances nothing.

### `TestDisputeDiscoveryIsSkippedWithoutTheCapability`

TestDisputeDiscoveryIsSkippedWithoutTheCapability: the harness's plain Stripe adapter declares no listing, so the pass has no provider to run for.

### `TestDisputeDiscoveryContinuesAfterBadItemsWithoutAdvancing`

- `disc.set([]billing.DiscoveredDispute{{Facts: bad}, {Facts: bad}, {Facts: good}}, false, nil)`: Item failures and an exhausted listing budget are independent.

### `TestReconcileRefusesACandidateOfTheWrongShape`

TestReconcileRefusesACandidateOfTheWrongShape: a hosted-session deposit takes no payment intent, and offering both candidates is refused.

## dispute_test.go

The B4a gate suite: disputes, dashboard refunds, freeze holds and debt.

DB-backed for the reason the B3 suite is: the properties under test are exactly-once effects and an arithmetic that has to balance against real rows, and a fake store would have to reimplement the constraints that provide both. The provider is faked, because what these tests control is WHEN a dispute changes status and WHAT the payload said at the time — which is the whole staleness question.

Every amount below is derived from the launch fee schedule, and that is load-bearing rather than incidental: a $100 purchase is charged $105.50 (5.5% fee, plan D4) and a full chargeback withdraws the GROSS. The ledger only ever credited the principal, so every chargeback in this suite has a $5.50 platform loss in it, and a test that used the principal as the dispute amount would never exercise the split that keeps that loss off the customer's account.

### `principal100`

principal100 is what a `$100` purchase credits.

### `gross100Minor`

gross100Minor is what the provider charges for it: $100 + $5.50 fee.

### `TestADisputeOnAPartiallySpentGrantRevokesThenCreatesDebt`

TestADisputeOnAPartiallySpentGrantRevokesThenCreatesDebt is ADR-0003's worked example 1, driven through the whole webhook path.

It is the shape everything else in B4a is built on: the chargeback revokes the deposit's OWN remaining value first (LG-12) and only the already-spent difference becomes debt (LG-5), the wallet freezes, and the fee the provider also took back is platform loss rather than customer debt.

- `h.spend(t, subject, "b4a1", "30")`: $30 of the $100 is spent, which is what makes the revocation partial.
- `assertAmount(t, "realized platform loss", dis.PlatformLossAmount, "5.50")`: The fee. It is REALIZED platform loss and it must never be customer debt: the customer paid us that $5.50 and the provider has now returned it to them, so billing them for it would charge them for money they never held.
- `_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{`: Admission: paid AND free are refused, and the reason is the FREEZE

  The truth table (§4.7) puts a frozen wallet's refusal above its debt refusal, and the two are different answers: "your wallet is frozen" is not fixable by funding and "you owe us money" is.
- `if got := h.wallet(t, subject).AdmissionStatus(); got != billingcontract.SubjectStatusFrozen {`: The FREE-model answer is the same fact read from the status projection, which is what a status lease carries to core (AZ-32).
- `failed := h.refundEligibility(t, subject, depositID)`: Refunds are blocked, on two independent conditions
- `topUp, topUpSess := h.creditedDeposit(t, subject, "topup", "50")`: Deposits are still allowed, and they repay the debt FIRST

  This is the truth table's one exception for a frozen wallet, and the reason it exists: a deposit is how the customer gets OUT of debt, so refusing it would make the debt unpayable.
- `if got := h.refundEligibility(t, subject, topUp); !hasCode(got, billingcontract.RefundR8NoDebtRepayment) {`: LG-23: the deposit that repaid debt is permanently refund-ineligible.

### `TestAWonDisputeRestoresTheExactLots`

TestAWonDisputeRestoresTheExactLots is ADR-0003 worked example 3a: the dispute is won before any deposit repaid the debt, so the compensation restores the revocation in place and takes the debt back to zero.

The independent check at the end is the one that matters: the customer paid 100, spent 30, and must hold exactly 70 — which is where example 1's T2 left them. A reversal round trip leaves no residue.

- `won := h.stripe.setDisputeStatus("du_b4a2", "won")`: The provider decides in our favour.
- `assertAmount(t, "lot spend_allocations", lot.SpendAllocations, "30")`: `spend_allocations` is untouched: the correction is additive (LG-2), so the record of what was actually charged survives the round trip.
- `dep := h.deposit(t, depositID)`: The deposit's exposure comes BACK: the money is ours again, so a later refund or a second dispute can take it.

### `TestAWonDisputeAfterTheDebtWasRepaidHandsTheMoneyBack`

TestAWonDisputeAfterTheDebtWasRepaidHandsTheMoneyBack is worked example 3b, the case LG-13 exists for.

The debt was repaid by a LATER deposit, so "reverse the debt increase" would drive the debt account negative and quietly keep money the customer paid. Instead the outstanding portion (zero here) is reversed and every repayment record becomes its own restitution grant.

- `secondDeposit, _ := h.creditedDeposit(t, subject, "second", "50")`: $50 arrives and repays the $30 obligation first (LG-11).
- `first := h.lotFor(t, subject, firstDeposit)`: Example 3b's table, line by line.
- `var restitution *billing.Grant`: The restitution grant: one per repayment record (LG-13 step 4), carrying the provenance triple and non-refundable by construction (LG-13c).
- `assertAmount(t, "ledger balance", w.LedgerBalance, "120")`: The independent check: 100 + 50 paid in, 30 spent, so 120 is held.

### `TestTwoConcurrentDisputesHoldOneFreezeUntilTheLastOneCloses`

TestTwoConcurrentDisputesHoldOneFreezeUntilTheLastOneCloses is the case B2's reason-string freeze could not express, and the reason the hold table exists.

With two chargebacks open, winning one must NOT release the wallet: the other is still live at the provider. B2's version compared `frozen_reason` against its own dispute id, so whichever dispute wrote the reason cleared the freeze for both.

- `wonA := h.stripe.setDisputeStatus("du_b4a4_a", "won")`: Dispute A is won. The wallet stays frozen, because B still holds it.
- `if w.FrozenReason != "dispute du_b4a4_b" {`: The reason is re-pointed at whoever holds it now: a frozen wallet whose reason names a closed dispute sends an operator to the wrong place.
- `lostB := h.stripe.setDisputeStatus("du_b4a4_b", "lost")`: Dispute B is LOST. The freeze goes, and B's debit STANDS: a lost dispute is money we do not get back.

  Thawing on a loss is deliberate. B2's unfreeze additionally required `outstanding_debt = 0`, which made every lost dispute a PERMANENT freeze — deposits are allowed while frozen precisely so they can repay the debt, but nothing in the unfreeze path would ever run again for a dispute that is already closed. Debt has its own gate (402 for paid AND free) and its own remedy; a freeze answers a different question, and that question is now settled.
- `assertAmount(t, "ledger balance", w.LedgerBalance, principal100)`: A's compensation restored its lot; B's reversal stands. So the wallet holds exactly one deposit's worth.

### `TestAnInquiryFreezesWithoutDebiting`

TestAnInquiryFreezesWithoutDebiting pins the distinction between an inquiry and a chargeback.

Stripe sends `charge.dispute.created` for both. An inquiry (`warning_*`) withdraws no money, so debiting one would take credit from a customer whose payment is still ours — and an inquiry that closes must release the freeze, because the questions were answered.

- `closed := h.stripe.setDisputeStatus("du_b4a5", "warning_closed")`: The inquiry closes without escalating.
- `escalated := h.stripe.setDisputeStatus("du_b4a5", "needs_response")`: And it can still ESCALATE afterwards, which is why WARNING_CLOSED is not a terminal state. The escalation takes a FRESH hold.

### `TestEveryDisputeEventIsExactlyOnce`

TestEveryDisputeEventIsExactlyOnce redelivers all five dispute notifications, twice each, in an order that includes the one Stripe does not promise.

The claim being tested is that exactly-once comes from the LEDGER (LG-7's `(effect_type, source_id)` uniqueness on the dispute id) and not from the inbox: five event types, ten deliveries, one reversal.

- `{"evt_b4a6_4", "charge.dispute.created"},`: a redelivery of the first
- `h.ingest(t, disputeEvent(spec.id, spec.kind, d))`: Every delivery is also REDELIVERED, because Stripe redelivers on any non-2xx and on its own schedule.
- `won := h.stripe.setDisputeStatus("du_b4a6", "won")`: Now the compensation half, redelivered the same way.

### `TestAStalePayloadDoesNotDecide`

TestAStalePayloadDoesNotDecide is the authority discipline, applied to the field most likely to move.

The event says `needs_response`; by the time it is drained the provider has already decided in our favour. If the payload decided, the wallet would be debited and frozen for a dispute that no longer exists. The re-read means one pass applies the debit AND its compensation, and the wallet ends where it started.

- `h.stripe.setDisputeStatus("du_b4a7", "won")`: The provider moves on BEFORE the event is drained.
- `if got := h.countEffects(t, "reversal", "du_b4a7"); got != 1 {`: Both effects exist: the withdrawal HAPPENED and was reinstated, and the ledger records both rather than netting them into silence.

### `TestAForeignDisputeIsRecordedAndRefused`

TestAForeignDisputeIsRecordedAndRefused covers the event whose charge is not ours.

It must not be applied to a guess and it must not be dropped: an unattributable WITHDRAWAL is either another product on the same Stripe account or a hole in our own provenance, and the second one needs a human. So the event is recorded as failed with its reason, stays visible to the ops listing, and moves no money.

- `foreign := h.stripe.plantForeignDispute("du_foreign", "ch_not_ours", gross100Minor,`: A dispute on a charge we have never seen, whose metadata names OUR deposit — the attack shape, because amount, currency and metadata are all payer-chosen.
- `if state := h.inboxState(t, "evt_foreign"); state != "failed" {`: Recorded, durably, with its reason.
- `if got := h.countEffects(t, "reversal", "du_foreign"); got != 0 {`: No effect, no dispute row, no freeze.

### `TestTheOpsListingAnswersWhatAnOperatorAsks`

TestTheOpsListingAnswersWhatAnOperatorAsks exercises the two ops queries against real rows.

It exists because a listing is the one kind of SQL that fails ONLY in production: a mis-ordered scan or an ambiguous column reference compiles, and nothing else in the suite reads these projections. (The first version of `ListDisputes` joined `wallets` — which shares `wallet_id`, `org_public_id`, `created_at` and `updated_at` with `deposit_disputes` — and would have failed on every call.)

- `if open[0].Dispute.DisputeID != "du_ops_a" {`: Oldest first — the operator's ordering, because age is the symptom.
- `if row.ActiveFreezeHolds != 2 {`: The number that answers "will closing this one thaw the wallet?".
- `byID := map[string]billing.DisputeListing{}`: The debited chargeback and the inquiry are distinguishable in the listing, which is the point of keeping the three money columns apart.
- `aged, err := h.store.ListDisputes(ctx, billing.DisputeQuery{`: The age filter runs in SQL, so a cutoff in the future returns everything and one in the past returns nothing — rather than filtering rows the LIMIT had already discarded.
- `won := h.stripe.setDisputeStatus("du_ops_a", "won")`: A closed dispute leaves the open set and stays findable.
- `active := h.freezeHolds(t, subject)`: And the freeze-hold listing answers "why is this wallet frozen", with the released hold visible in history.

### `TestTheDisputeStateRankAgreesWithSQL`

TestTheDisputeStateRankAgreesWithSQL is the two-implementations conformance test the deposit status rank has, applied to B4a's state machine.

The Go copy names the rule when it refuses; the SQL copy is the one no code path can bypass. A divergence between them is caught here rather than by a customer whose dispute went backwards.

- `var nullRank *int16`: An unknown state has no rank in either implementation. In SQL that is NULL, which makes the trigger's comparison refuse rather than admit.

## disputeamount_test.go

### `TestARevisedDisputeAmountAfterADebitIsRefused`

TestARevisedDisputeAmountAfterADebitIsRefused pins the one shape B4a deliberately will not absorb.

The provider withdrew an amount, we debited the customer against it, and the provider now reports a different amount. What Stripe took and what the wallet was charged are supposed to be reconcilable, so a divergence is a human's problem — not something to keep quiet by preferring our own stored figure.

(The earlier implementation wrote `amount = CASE WHEN debit_settled_at IS NULL THEN $new ELSE amount END`, which is defensive in the wrong direction: the state the schema trigger exists to page about could never reach the trigger.)

- `d.AmountMinor = gross100Minor / 2`: The provider revises the withdrawal downwards and sends an update.
- `inq := h.stripe.openDispute(sess.ID, "du_b4c1_inq", "warning_needs_response", 1000)`: A refreshed amount BEFORE any debit is fine, though: Stripe can revise an inquiry it has not withdrawn against.

### `TestAPreventedDisputeTakesNothingAndHoldsNothing`

TestAPreventedDisputeTakesNothingAndHoldsNothing pins the status Stripe uses when a chargeback was stopped before it happened — typically because the charge was refunded first (Visa's rapid dispute resolution and friends).

Nothing was withdrawn, so nothing is debited and no freeze is held: it is terminal on arrival. The money movement, if there was one, arrives on the REFUND path with its own key, and the two compose without either double-counting — which is the whole reason the exposure cap exists.

- `h.stripe.refundCharge(sess.ID, "re_b4c4", gross100Minor, "succeeded")`: And the refund that prevented it reverses on its own key, once.

### `TestAFreezeOverrideIsTheOnlyWayPastSomebodyElsesHold`

TestAFreezeOverrideIsTheOnlyWayPastSomebodyElsesHold pins the operator escape hatch and the thing it deliberately does not do.

A manual unfreeze releases the OPERATOR's hold and leaves a dispute's in place — that separation is the whole point of the hold model. The override clears everything, names what it cleared, and does NOT touch the dispute rows: the dispute is still open at the provider.

- `if _, err := h.store.SetFreeze(ctx, billing.FreezeCommand{`: A plain manual unfreeze releases a hold this operator never placed — i.e. nothing — and leaves the wallet frozen.
- `res, err := h.store.ReleaseFreezeHold(ctx, billing.ReleaseFreezeHoldCommand{`: The override clears it, and says what it cleared.
- `if got := h.disputeRow(t, "du_b4c2").State; got != billing.DisputeNeedsResponse {`: The dispute is untouched: it is still open at the provider, and the override made a smaller claim than "this dispute is over".
- `if _, err := h.store.ReleaseFreezeHold(ctx, billing.ReleaseFreezeHoldCommand{`: An override with no actor is refused: it clears holds this process did not place.

### `TestTheFreezeInvariantCatchesADivergentColumn`

TestTheFreezeInvariantCatchesADivergentColumn pins the reconciliation check.

The dangerous half is FROZEN WITH NO HOLDS: the next release on that wallet would find an empty set, and the release path refuses to derive a thaw from a release that released nothing — so without this check the state would be survivable and invisible. The test writes the divergence the way a repair script would, which is the only way to reach it.

- `if _, err := h.pool(t).Exec(ctx,`: Frozen by hand, with no hold to account for it.
- `if _, err := h.pool(t).Exec(ctx,`: And an unreleased hold on a thawed wallet is the other direction: something is holding it and admission is letting traffic through.

## disputeharness_test.go

B4a's harness additions. They are deliberately thin: every one of them either reads a row the assertions are made against, or performs the ONE sequence that produces a state there is no operation to create directly.

### `harness.disputeRow`

disputeRow reads a dispute the way the ops surface does.

### `harness.freezeHolds`

freezeHolds is the SET the freeze is derived from. Every "unfreeze only when the last dispute closes" assertion is made against this rather than against `frozen_at`, because the column is the materialized answer and the set is the reason.

### `harness.lotFor`

lotFor returns the lot a deposit created, which is the lot LG-12 revokes and LG-13 restores.

### `harness.spend`

spend captures `amount` against the wallet through the authorization protocol.

It is the real sequence — authorize, then resolve with a CAPTURE — because `spend_allocations` is what a partial-spend chargeback is measured against, and a test that wrote that column directly would prove nothing about the revocation arithmetic.

### `harness.creditedDeposit`

creditedDeposit runs the whole purchase-and-pay sequence and returns the deposit id and the paid session, which is what a dispute or a refund needs to exist at all.

### `harness.refundEligibility`

refundEligibility runs LG-22's check the way B4b's saga will, from rows read here rather than from figures a caller made up (LG-24a).

### `recordedOutcome`

recordedOutcome is what the inbox row SAYS about an event, as opposed to what the ledger holds.

It is read in tests because it is read in production: the outcome and its detail are what an operator sees when they ask why an event moved no money, and a row that describes only the last of several refunds is a row that misleads them.

### `hasCode`

hasCode reports whether a refusal list contains one condition code.

### `assertAmount`

assertAmount compares a money value and says which one it was.

### `harness.effectAmount`

effectAmount is the SIGNED amount of the one ledger effect under a source key, and whether such an effect exists at all.

Counting effects proves a movement happened exactly once; it does not prove it happened for the right FIGURE. Where a reversal's split between revoked credit and platform loss is the thing under test, the amount is the assertion and the count is not.

It answers in `money.Amount` rather than the raw column text so it composes with [assertAmount]: `amount::text` on a numeric(24,12) renders "-50.000000000000", and a suite that states its figures as "50" would then be comparing strings that only ever agree by accident. The sign is KEPT because it is a real assertion — a reversal is stored negated (see `applyReversal`), and a magnitude-only helper would pass on an effect posted the wrong way round.

## disputerepair_test.go

The repair and precedence half of the B4a gate suite.

Everything here answers a question of the form "what happens when the thing that should have told us never did, or told us twice" — a lost closure event, a redelivery after a human intervened, a refund notification that names no charge. They are separated from dispute_test.go because they share no arrangement with the money-movement tests: each one builds a specific FAILURE of the provider's notification stream and asserts the system converges anyway.

### `TestAnAuditedOverrideSurvivesARedeliveredDisputeEvent`

TestAnAuditedOverrideSurvivesARedeliveredDisputeEvent is the freeze-override suppression.

The sequence is ordinary and the first implementation lost to it. A chargeback freezes a wallet; an operator judges the customer good, records a reason, and overrides the freeze; the dispute is STILL OPEN at Stripe, so the next redelivery — or the next reconcile sweep — re-reads it, correctly concludes "this dispute is open", and re-freezes. The human decision is undone by a retry, and nothing in the logs looks like a decision being reversed.

So the override is recorded ON THE HOLD (`force_released`) and the dispute acquire path consults it. What it must NOT become is a blanket exemption: a DIFFERENT chargeback on the same wallet takes its own key and freezes normally, which the second half of this test pins.

- `if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{`: The audited override. It clears every hold and thaws the wallet.
- `h.deliver(t, disputeEvent("evt_b4d1_redelivered", "charge.dispute.updated", d))`: Stripe redelivers the SAME notification, and then the sweep re-reads the same still-open dispute. Neither may re-freeze.
- `if got := h.countEffects(t, "reversal", "du_b4d1"); got != 1 {`: The MONEY is untouched by all of this. An override is a decision about admission, not about the ledger: the reversal stands until the dispute closes.
- `_, sessB := h.creditedDeposit(t, subject, "override2", principal100)`: A SECOND chargeback still freezes. The override covered one dispute, not the customer.

### `TestAnOverriddenInquiryThatEscalatesFreezesAgain`

TestAnOverriddenInquiryThatEscalatesFreezesAgain is the LIMIT of the override.

Stripe announces an inquiry and a chargeback under ONE dispute id, and an inquiry withdraws nothing — so overriding the freeze an inquiry took is a reasonable thing for an operator to do. If that same inquiry then escalates and the money actually leaves, a suppression keyed only on the dispute id would go on honouring a decision made when nothing had been withdrawn: the wallet trades against a chargeback that has taken funds, and the override's own audit line is the only trace of why.

So the override is bounded in time by the withdrawal it covers. Granted after the debit it suppresses forever; granted before, the debit supersedes it.

- `if _, err := h.store.SetFreeze(context.Background(), billing.FreezeCommand{`: The operator overrides the inquiry's freeze. Nothing has left the account.
- `h.deliver(t, disputeEvent("evt_b4d6_again", "charge.dispute.updated", inquiry))`: A redelivery of the inquiry stays suppressed: still nothing withdrawn.
- `h.advance(time.Hour)`: It escalates. The money leaves, which is news the operator did not have.
- `h.deliver(t, disputeEvent("evt_b4d6_escalated_again", "charge.dispute.updated", escalated))`: And a redelivery of the ESCALATED state does not thaw it again: the override is older than the withdrawal, so it no longer covers it.

### `TestTheSweepClosesADisputeWhoseClosureEventWasLost`

TestTheSweepClosesADisputeWhoseClosureEventWasLost is the freeze's way out when the provider's notification never arrives.

A freeze is the harshest thing this service does to a paying customer, and the first version of the sweep only COUNTED frozen wallets: a lost `charge.dispute.closed` left one frozen indefinitely, with a human noticing a gauge as the only route back. Stripe retries webhooks and then gives up, so this is a state the system reaches on its own.

The sweep therefore re-reads disputes that have been open past the alert threshold and runs them through the ordinary settlement. Here the provider has already recorded a WIN, so the repair compensates the reversal and releases the hold — the same outcome the missing event would have produced.

- `h.stripe.setDisputeStatus("du_b4d2", "won")`: The dispute is WON at the provider and the closure webhook is never delivered.
- `if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 100); err != nil {`: A sweep run BEFORE the threshold must leave it alone: re-reading every open chargeback on every pass is a provider call per dispute per sweep forever.
- `h.advance(48 * time.Hour)`: Past the threshold, the sweep repairs it.
- `assertAmount(t, "ledger balance", w.LedgerBalance, "60")`: The round trip left no residue: 100 credited, 40 spent, 60 held.

### `TestTheSweepFindsAnEscalationNobodyToldUsAbout`

TestTheSweepFindsAnEscalationNobodyToldUsAbout is the candidate set, and it is the expensive direction of a lost webhook.

Stripe carries an inquiry and a chargeback under ONE dispute id, and an inquiry that closes is closed LOCALLY while remaining reopenable at the provider. A sweep that re-read only locally-open disputes could never see the escalation: the money leaves, the wallet is not frozen, no reversal is applied, and nothing in the system is looking at that row again.

- `h.stripe.setDisputeStatus("du_b4d9", "needs_response")`: It escalates at the provider and THAT webhook is the one that never arrives.
- `if got := h.countAudit(t, "dispute_sweep_settled", "du_b4d9"); got != 1 {`: The repair is DURABLY recorded, not just logged: a machine moved money on its own initiative and that has to be answerable months later.

### `TestTheSweepRotatesThroughMoreDisputesThanItsCapAllows`

TestTheSweepRotatesThroughMoreDisputesThanItsCapAllows pins the ordering.

The batch is bounded, so ordering decides who is ever looked at. Oldest-first re-reads the same first page on every pass and never reaches the page after it — which starves exactly the disputes an operator is waiting on, and does so silently, because every sweep reports a healthy run. Ordering by LAST ATTEMPT turns the same bounded batch into a queue.

- `ids := []string{"du_b4da_a", "du_b4da_b", "du_b4da_c"}`: Two disputes that are genuinely still open — so they stay in the candidate set pass after pass — and one behind them whose WON verdict never arrived.
- `if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 2); err != nil {`: A batch of two. It spends itself on the two disputes that are not going to change, which is precisely the situation age-ordering never recovers from.
- `if _, err := h.svc.SweepDisputes(context.Background(), 24*time.Hour, 2); err != nil {`: The second pass must reach it rather than re-reading the same two. No clock advance: the rotation is driven by the attempt stamp, not by time.
- `if !h.wallet(t, subject).Frozen() {`: The two that are still open kept their freeze; the one that was won released its own, and the wallet stays frozen because the others hold it.

### `TestARefundEventWithNoChargeResolvesThroughItsPaymentIntent`

TestARefundEventWithNoChargeResolvesThroughItsPaymentIntent covers the refund object whose `charge` is absent.

It is nullable in Stripe's schema, and `charge.refund.updated` is the ONLY event that announces an asynchronous refund settling. The first version classified such an event as "nothing to do", which is the wrong disposition for a withdrawal notification in the most expensive way available: the credit stays spendable for money that has gone back to the customer, and no retry ever revisits it because the event was answered 200.

The refund's payment intent is our own unique column, so the deposit it belongs to names the charge to re-read.

### `TestAThinRefundPayloadIsPlacedByAskingTheProvider`

TestAThinRefundPayloadIsPlacedByAskingTheProvider is the authority rule applied to attribution rather than to amounts.

A refund notification whose payload carries no charge — and, in the second case, no payment intent either — is not a fact about the money; it is a serialization choice. The provider will answer the question directly, and refusing a WITHDRAWAL because the bytes were thin means credit stays spendable for money that has left. So the refund object is re-read, exactly as a dispute is.

- `hideCharge bool`: hideCharge makes the PROVIDER's refund object omit its charge too, so the only route left is the payment intent — one of our own unique columns.
- `h.deliver(t, refundUpdatedEventWithoutCharge("evt_b4d4", r, ""))`: The event names NEITHER id. Everything comes from the re-read.

### `TestARefundTheProviderCannotPlaceEitherIsRefused`

TestARefundTheProviderCannotPlaceEitherIsRefused is what keeps the re-read from becoming a guess.

When the provider itself reports a refund with no charge and no payment intent, there is nothing left to resolve through. There is no safe default: applying it to any deposit would take credit from a customer chosen arbitrarily, and filing it as handled would lose the withdrawal. So it is refused, recorded, and left visible.

- `orphan := h.stripe.plantOrphanRefund("re_b4db", "ch_nobody_owns", gross100Minor)`: A refund against a charge no session of ours owns: another product on the same Stripe account, or a hole in our own provenance.

### `TestARefundTheResolvedChargeDoesNotOwnIsRefused`

TestARefundTheResolvedChargeDoesNotOwnIsRefused closes the loop the indirect resolution opens.

`refundChargeID` answers "which charge does this deposit own" through the refund's payment intent, and an intent can in principle carry more than one charge. A refund against a sibling charge would then be answered by enumerating the WRONG charge's refunds, finding nothing settled, and filing the event as handled — a withdrawal lost silently, which is the exact failure this flow exists to prevent. So the refund the event named must appear among the refunds of the charge we resolved.

- `orphan := &fakeRefund{`: A refund object naming this deposit's payment intent, which the deposit's charge knows nothing about. The event carries the intent, so the charge resolves; the refund is not on it.

### `TestTheRecordedRefundOutcomeCoversEveryRefundOnTheCharge`

TestTheRecordedRefundOutcomeCoversEveryRefundOnTheCharge is the aggregation.

One charge can carry several settled refunds with different dispositions, and the inbox row is the only durable account of what the event did. The first version assigned the outcome and the detail on every iteration, so it recorded whichever refund the provider happened to list last: a charge whose second refund found no exposure reported "no exposure" and the reversal of the first became invisible.

The second half pins the command key on the one refund that legitimately writes NO effect: the step that covers our FEE. A customer refunded the gross in two steps has the second step land against exposure that was never credit, and the row must not claim a ledger effect an auditor would then go looking for.

- `h.stripe.refundCharge(sess.ID, "re_b4d5a", 9000, "succeeded")`: The customer is refunded the GROSS in two steps: 90.00, then 15.50. The first is reversed in full; the second finds only 10.00 of exposure left, takes it, and books the remaining 5.50 — our fee, which was never credit — as platform loss. Two settled refunds, two different shapes, and both must be reported.
- `_, sessB := h.creditedDeposit(t, subject, "pendingonly", principal100)`: The no-effect case

  A SECOND deposit whose only refund is still `pending`: an ACH refund that can yet fail. Nothing may be taken back for money the customer has not received, so no effect is written — and the row must not name one, because the command key is the pointer an auditor follows to the ledger.

### `TestASecondDisputeWaitsForTheFirstVerdict`

TestASecondDisputeWaitsForTheFirstVerdict is the symmetric half of the deferral, and it exists because the assumption that justified leaving it out was wrong.

The first version deferred only REFUNDS, reasoning that Stripe opens a second dispute on a charge only after the first resolves. It does not: several disputes can be open against one payment. Which reopens the same hole from the other side —

```text
a refund of 40 settles                      → exposure 60
dispute A (60) debits                       → exposure 0
dispute B (45) truncates to 0, all "loss"    → nothing left to claim
A is WON and restores 60                     → the customer keeps 60 of credit
                                              for money B also took
```

— so B's debit WAITS. The wallet is frozen either way, which is what makes waiting safe: the credit B has not yet revoked cannot be spent.

- `h.stripe.refundCharge(sess.ID, "re_b4dd", 4000, "succeeded")`: A partial refund first, so the exposure left is smaller than the disputes.
- `dA := h.stripe.openDispute(sess.ID, "du_b4dd_a", "needs_response", 6000)`: Dispute A takes what is left.
- `dB := h.stripe.openDispute(sess.ID, "du_b4dd_b", "needs_response", 4500)`: Dispute B arrives while A is open. Its debit cannot be classified yet.
- `if !h.wallet(t, subject).Frozen() {`: The FREEZE is what makes waiting safe, and both disputes hold it.
- `wonA := h.stripe.setDisputeStatus("du_b4dd_a", "won")`: A is WON. Its compensation restores 60, and the sweep then applies B's debit against exposure that genuinely exists.
- `assertAmount(t, "B's debited amount", rowB.DebitedAmount, "45")`: B withdrew 45 against 60 of restored exposure, so it is all customer credit and none of it is platform loss.
- `w := h.wallet(t, subject)`: The arithmetic that matters: 100 credited, 40 refunded, 45 charged back, so the customer's NET position is 15 — which is what the balance says.
- `assertAmount(t, "outstanding debt", w.OutstandingDebt, "45")`: It arrives as 60 of spendable credit and 45 of debt rather than as 15 of credit, and that is ADR-0003 working as designed rather than a rounding of convenience. Dispute A had revoked the deposit's original lot down to zero, so its compensation could not restore in place and issued a REPLACEMENT lot — and a later reversal may not revoke a restitution (LG-13/LG-14a: that credit is money we promised back, and clawing it into a second chargeback would take the same value twice). B's withdrawal therefore lands in the explicit debt account, where it gates admission until a deposit repays it.

### `TestADeferredDebitSurvivesItsOwnDisputeClosingFirst`

TestADeferredDebitSurvivesItsOwnDisputeClosingFirst is the convergence hole in the deferral, found by walking the interleavings rather than by a failure.

A deferred dispute is TERMINAL AND UNFINISHED at the same time when it closes before the dispute it is waiting on. Two things follow, and the first version got both wrong:

- its state says "not open", so a freeze derived from state alone releases its hold. When the holder closes too, the wallet thaws — with a withdrawal still unrevoked, so the customer can spend credit a chargeback already took.
- a candidate set defined by state alone stops selecting it, so the sweep never revisits it and the debit is never applied at all. For a LOST dispute that is a withdrawal the ledger has no record of.

So a dispute holds the wallet while its withdrawal is UNACCOUNTED FOR, whatever its state, and the sweep selects on the same condition.

- `dA := h.stripe.openDispute(sess.ID, "du_b4de_a", "needs_response", gross100Minor)`: A takes the whole exposure; B is deferred behind it.
- `lostB := h.stripe.setDisputeStatus("du_b4de_b", "lost")`: B LOSES first. Its withdrawal is permanent and still unaccounted for, so it must keep holding the wallet even though the provider is done with it.
- `wonA := h.stripe.setDisputeStatus("du_b4de_a", "won")`: A is WON, restoring the exposure. The wallet must NOT thaw: B's withdrawal is still unrevoked.
- `h.advance(48 * time.Hour)`: The sweep still selects B — terminal, but with an undecided debit — and applies it against the exposure A gave back.
- `if h.wallet(t, subject).Frozen() {`: Nothing is outstanding now, so the wallet trades again.
- `assertAmount(t, "ledger balance", h.wallet(t, subject).LedgerBalance, "70")`: 100 credited, 30 charged back and lost.

### `TestAPartialRefundEnumerationIsNotActedOn`

TestAPartialRefundEnumerationIsNotActedOn is the regression guard for the reason refunds are listed through their own endpoint at all.

A charge object carries ONE page of refunds. If the enumeration that replaced it can fail halfway and the caller acts on what it has, the outcome is worse than reading the embedded page: some refunds are reversed, the rest are not, and the event is filed as done with nothing recording that anything was missing.

It also proves the enumeration PAGES. The fake serves one refund per page on purpose — a fake that answered with the whole list would let a regression back to the charge's embedded page pass every test in this file.

- `for _, r := range []struct {`: Three refunds summing to the gross, so the enumeration needs four requests: three pages of one plus the page that reports the end.
- `h.stripe.failRefundEnumerationAfter(2)`: The enumeration dies after the second page.
- `h.stripe.failRefundEnumerationAfter(0)`: With the enumeration whole, the retry reverses all three — and it took more than one page to see them.

### `TestARefundIsHeldUntilTheDisputeHoldingItsExposureCloses`

TestARefundIsHeldUntilTheDisputeHoldingItsExposureCloses is the money blocker a review found in the first version of the ordering fix.

A refund's reversal is capped by the deposit's remaining exposure, and whatever it cannot take is booked as platform loss. That classification is only true when the missing exposure is permanently gone. Exposure an OPEN dispute is holding is not gone — winning it puts the credit back — and because a refund gets ONE ledger effect keyed on its provider refund id, applying a truncated reversal fixes the amount forever and leaves the remainder unclaimable:

```text
a dispute takes the exposure    → nothing left for the refund
the refund records "no effect"  → and nothing brings it back
the dispute is WON              → the credit returns to a customer who also
                                  has the refund on their card
```

So a truncated refund is REFUSED, retryably, and the inbox is the queue: a failed event retries on a capped backoff indefinitely, so the refund settles for its full amount as soon as the verdict exists. Both verdicts are exercised here.

- `{"won", "won", "0", 1},`: WON: the compensation puts the exposure back, so the held refund can take the credit it was always entitled to. The customer ends with nothing: they paid once and got the money back once.
- `{"lost", "lost", "0", 0},`: LOST: the withdrawal is permanent, so the exposure really is gone and the refund's whole amount is platform loss with no effect to write. The wallet keeps the debt the chargeback created; the refund adds none.
- `h.stripe.refundCharge(sess.ID, "re_b4d8", gross100Minor, "succeeded")`: The refund arrives while the dispute is open. It must NOT be recorded as handled: the split between credit and loss is not decidable yet.
- `h.advance(2 * time.Hour)`: The verdict arrives and settles the refund — and the clock advance below is SHORTER than the deferral's own retry floor (six hours), which is what pins the wakeup: the transaction that produced the verdict marked this event due, rather than a timer eventually getting round to it.

## externalrefundreplay_test.go

The idempotency FAST PATH in `ApplyExternalRefund` is what these two tests are about, and it needs its own because it is a BYPASS.

A refund whose `reversal` effect already exists is answered from the stored row rather than re-planned — re-planning against exposure that has since moved computes a smaller figure and presents it under the same key, which `appendEffect` then refuses on every redelivery forever. But `appendEffect` is also where every EQUALITY check on a duplicate lives, so a short-circuit past it skips those too unless it restates them. These pin the two it restates: the refund must still belong to the same deposit, and the provider must still report the same refund it did when we settled it.

They call the store directly. The service never constructs either state — that is the point of them — so driving them through a webhook would be asserting what the fake gateway is willing to say rather than what the ledger enforces.

### `harness.externalRefund`

externalRefund applies one provider refund object against a deposit, with the charge facts read from the deposit itself so the provenance, currency and livemode gates ahead of the fast path all pass. Those gates have their own tests; restating them in a fixture would only assert them twice.

### `TestAnExternalRefundReplayedAgainstADifferentDepositIsRefused`

TestAnExternalRefundReplayedAgainstADifferentDepositIsRefused pins LG-7's EQUALITY, not merely its uniqueness, on the path that bypasses it.

One provider refund object belongs to one deposit. The same refund id arriving against a DIFFERENT deposit of the same wallet is a bridge or a provenance fault, and answering it from the stored row would report one deposit's reversal as another's — a wrong figure returned with no error at all, which is worse than the conflict it replaced.

- `res, err := h.externalRefund(t, depA, sessA, "re_b4c9", 5000)`: Settled against A: 50 of A's 100 exposure.
- `replay, err := h.externalRefund(t, depA, sessA, "re_b4c9", 5000)`: The identical retry against the SAME deposit is a replay, and is absorbed — the behaviour the fast path exists for, asserted here so the refusals below cannot be satisfied by simply refusing everything.
- `_, err = h.externalRefund(t, depB, sessB, "re_b4c9", 5000)`: The same refund id against B is NOT a replay.
- `depBRow := h.deposit(t, depB)`: And it wrote nothing. B is untouched, and A still holds the one reversal.

### `TestAProviderRevisingASettledRefundIsRefused`

TestAProviderRevisingASettledRefundIsRefused pins EXACT amount equality on a settled refund, in both directions.

A provider refund object is immutable once it has succeeded, so any change to its amount is a revision rather than a replay. The comparison is against what the provider reported when we settled it — recorded in `external_refund_settlements` — and NOT against the reversal we applied, which is capped by whatever exposure happened to be left and therefore says nothing about the refund's own size.

That distinction is the whole finding. On a refund of 100 that met 50 of exposure, the stored reversal is 50, so a later report of 60 satisfies "refunded >= applied" and used to be absorbed silently — although the provider had just revised a settled refund from 100 down to 60. An upward revision was absorbed the same way, with the extra platform loss recorded nowhere.

- `d := h.stripe.openDispute(sess.ID, "du_b4ca", "lost", 6000)`: A dispute takes 60, leaving 40 of exposure. The refund of 100 therefore splits: 40 revoked credit, 60 platform loss — and only the 40 reaches the ledger, which is exactly the gap the settlement row closes.
- `replay, err := h.externalRefund(t, depositID, sess, "re_b4ca", 10000)`: The identical retry is a replay, and answers with the ORIGINAL split rather than re-deriving one from exposure that has since moved.
- `for _, revised := range []struct {`: THE FINDING. 60 is below the refund's 100 but ABOVE the 40 we reversed, so the old `refunded >= applied` test accepted it.
- `assertAmount(t, "refunded_total after the refusals",`: None of it moved money.

### `TestARefundThatReversedNothingIsStillARecordedSettlement`

TestARefundThatReversedNothingIsStillARecordedSettlement pins the anchor for the outcome that has no ledger effect at all.

When no exposure is left the whole refund is platform loss, and LG-7a forbids the zero-amount effect that would otherwise record it. So this refund used to leave NO durable trace: it could be presented again against another deposit without the replay check seeing it, and the loss counter had nothing exactly-once to count against.

- `d := h.stripe.openDispute(sess.ID, "du_b4cb", "lost", 10000)`: A lost dispute takes the whole 100, so nothing is reversible.
- `again, err := h.externalRefund(t, depositID, sess, "re_b4cb", 2500)`: It is nevertheless REMEMBERED: a redelivery is a replay, not a fresh loss.
- `_, err = h.externalRefund(t, otherID, otherSess, "re_b4cb", 2500)`: And it cannot be re-attributed to a different deposit, which is precisely what an effect-only check could not prevent for this outcome.
- `_, err = h.externalRefund(t, depositID, sess, "re_b4cb", 3000)`: A revision of it is refused on the same rule as any other settled refund.

### `TestAReconstructedSettlementIsNeverReplayAuthority`

TestAReconstructedSettlementIsNeverReplayAuthority pins the case described below.

the schema's backfill cannot know what a pre-table refund was worth: the effect records the applied reversal, and whatever became platform loss was never written down. So a reconstructed row's `refund_amount` is a LOWER BOUND, and comparing equality against a lower bound proves nothing — a historical refund of 100 that reversed 50 is reconstructed as 50, and a provider reporting 50 then matches exactly while the missing 50 stays unaccounted for.

An equal-looking reconstructed row is therefore MORE dangerous than an unequal one, and the first version of this fix accepted exactly that: `Reconstructed` only changed the wording of the refusal when the amounts already differed. It now fails closed whatever the amounts say.

- `if _, err := h.externalRefund(t, depositID, sess, "re_b4cc", 4000); err != nil {`: Settle a refund normally, then demote its row to the shape the backfill would have produced: the reversal as the refund, no platform loss, and the reconstructed flag set.
- `_, err := h.externalRefund(t, depositID, sess, "re_b4cc", 4000)`: THE FINDING: the amounts now agree exactly, and it is still refused.
- `_, err = h.externalRefund(t, depositID, sess, "re_b4cc", 9000)`: A differing amount is refused on the same rule, not a different one.

### `TestAReversalWithNoSettlementIsRefusedRatherThanReanchored`

TestAReversalWithNoSettlementIsRefusedRatherThanReanchored pins the cutover state: a `refund:` reversal effect exists, its settlement does not.

the schema's backfill closes this for everything present when it runs. The window it cannot close is an older writer creating a reversal after the backfill's snapshot. Reaching the planning path in that state would mint replay authority out of whatever the caller reports now — and on the zero-exposure branch would record `reversal = 0` over a positive reversal effect.

- `` h.mustExec(t, `DELETE FROM external_refund_settlements WHERE provider_refund_id = $1`, ``: Delete the anchor, leaving the ledger effect behind: the cutover shape.
- `if got := h.countEffects(t, "reversal", billing.ExternalRefundSource("re_b4cd")); got != 1 {`: Nothing was re-planned and nothing was written twice.

### `harness.mustExec`

mustExec runs a statement against the harness's schema. It exists for the two tests above and nothing else: both need a row shape no operation can produce — a backfilled settlement, and an effect whose settlement has been lost — because both describe states that arrive from a MIGRATION or a cutover rather than from this service running normally.

## fakedispute_test.go

The fake provider's dispute and refund half (B4a).

Same principle as fakestripe_test.go: it models the EXACT shapes this service reads and nothing else, and every behaviour it implements is a claim about the real API that a test depends on.

Four claims live here:

1. a dispute's `charge` is EXPANDABLE, and the charge object carries OUR metadata — inherited from `payment_intent_data.metadata` at session creation. That inheritance is the only reason a dispute can name its deposit at all, since a dispute object of ours carries no metadata.
2. a dispute's STATUS moves after the event that announced it. The fake can put a dispute in one status, hand out an event, and then move it — which is how the "the payload is stale, the re-read decides" property gets tested.
3. a charge carries `amount_refunded`, `refunded`, `disputed` and a `refunds` LIST with `has_more`. The list is what the ledger keys its reversals on, and `has_more` is what makes a truncated list refusable.
4. `GET /v1/disputes?charge=…` is the ONLY way from a charge to its disputes. Stripe puts no dispute list on a charge object, which is exactly why the B3 gate relaxation needs the query.

### `fakeDispute.Metadata`

Metadata overrides the charge's metadata for this dispute's expanded charge. It exists so a test can plant a FOREIGN charge — one carrying no deposit id of ours, or somebody else's — without inventing a whole session.

### `fakeRefund.Metadata`

Metadata is what a refund CREATED THROUGH THE API carries, and it is the fifth claim this file makes about the real provider: a refund object returns the metadata it was created with, on every read of it. B4b's crash recovery reads our own order tag back out of it, so a fake that dropped the field would make the recovery untestable — and a dashboard refund, which nothing of ours created, legitimately has none.

### `fakeStripe.openDispute`

openDispute opens a chargeback against a paid session.

`amountMinor` is what the provider withdraws, which in production is the GROSS charge — principal plus our fee — and the tests pass exactly that, because the difference between it and the credited principal is the platform-loss split the reversal planner exists to make.

### `fakeStripe.plantForeignDispute`

plantForeignDispute models a dispute on a charge this service has never seen: another product on the same Stripe account, or a webhook secret paired with an API key from a different account.

It is the shape B4a treats as a page rather than as routine, because a withdrawal we cannot attribute is either somebody else's product or a hole in our own provenance — and the second one does not fix itself.

### `fakeStripe.setDisputeStatus`

setDisputeStatus moves a dispute the way the provider would, WITHOUT emitting an event.

The separation is the point: it is how a test builds a payload that was true once and is not true now, which is the exact staleness the unconditional re-read exists to defend against.

- `if s := f.sessionsByCharge[d.ChargeID]; s != nil {`: A won dispute reinstates the funds at the provider. The charge stops being disputed, which is what a later re-read of the session sees.

### `fakeStripe.refundCharge`

refundCharge refunds a paid session's charge the way a dashboard refund does: the SESSION's `payment_status` stays `paid` and only the charge changes.

### `fakeStripe.dropRefundsOnCharge`

dropRefundsOnCharge forgets every refund object the fake holds against a charge.

It exists so a test can put the charge into a state the create path cannot produce — a single refund with the wrong shape — without the fake's own successful create sitting beside it and answering the question first.

### `fakeStripe.plantTaggedRefund`

plantTaggedRefund registers a refund carrying OUR order tag, at any amount and any status.

It is how a test reaches the two shapes the recovery has to treat as evidence rather than as arithmetic: a refund the provider made from our own request (so the tag is ours) whose AMOUNT disagrees with the order, and a second refund wearing one order's tag. Neither is producible through the create path, which is exactly why the fake has to be able to plant them.

### `fakeStripe.failRefundEnumeration`

failRefundEnumeration makes the refund list endpoint fail, which is the only way a charge's refunds can now be un-enumerable: the bridge pages through them, so a partial answer is an ERROR rather than a short list. The service must refuse rather than reverse what it managed to see.

### `fakeStripe.plantOrphanRefund`

plantOrphanRefund registers a refund against a charge no session of ours owns.

It is how a test reaches the shape the PROVIDER itself cannot place: the read answers with a refund carrying neither a charge of ours nor a payment intent, which is the only state where "we cannot attribute this" is the provider's answer rather than the payload's.

### `fakeStripe.failRefundEnumerationAfter`

failRefundEnumerationAfter makes the enumeration succeed for `pages` pages and then fail, which is how a test reaches a partial snapshot.

### `fakeStripe.refundPagesServed`

refundPagesServed is how many refund list pages the fake has answered. A test asserts on it to prove the enumeration actually PAGED rather than reading one page and stopping.

### `fakeStripe.hideRefundCharge`

hideRefundCharge makes the provider's own refund object omit its charge, which is the state that forces attribution through the payment intent.

### `fakeStripe.hideRefundMetadata`

hideRefundMetadata strips OUR order tag from every refund the fake reports.

It is how a test reaches the one genuinely undecidable shape: a refund on our charge, for our exact amount, still in flight, with nothing saying whose it is. The recovery must neither create beside it nor bind to it.

### `fakeStripe.refundMetadata`

refundMetadata renders a refund's metadata, honouring the hide control. Called with f.mu held.

### `fakeStripe.refundObjectsOnCharge`

refundObjectsOnCharge counts the refund OBJECTS the provider holds against a charge, at any status.

It is the assertion "exactly one refund was created", and it is deliberately stronger than counting ledger effects: a second provider refund that has not settled yet writes no effect at all, so an effect count of one is consistent with two refunds on their way to the customer's bank.

### `fakeStripe.failPendingRefund`

failPendingRefund moves a pending refund to `failed` the way a returned ACH does, WITHOUT booking any money — which is the whole point: a failed refund moved nothing, so the reservation must come back.

### `fakeStripe.listRefunds`

listRefunds is the endpoint the bridge enumerates through, and the reason the charge's own embedded refund list is ignored: a charge object carries one page, so a charge refunded many times reports a truncated list that no number of re-reads can complete.

It serves ONE REFUND PER PAGE, deliberately. A fake that answered every request with the whole list would let a regression back to reading the charge's embedded page pass any test with two refunds on it — the pagination would never be exercised, which is precisely the property the enumeration exists for. One per page means every multi-refund test walks the cursor.

`failRefundList` is how a test reaches the un-enumerable case. It replaces the old `has_more` flag, which could only ever describe a state the bridge no longer reads.

- `"metadata": f.refundMetadata(r),`: The METADATA travels on the enumeration, because this is the read B4b's crash recovery uses and our own order tag is the evidence it looks for.

### `fakeStripe.readRefund`

readRefund answers a single refund by id, which is the only way to place a notification whose refund carries no charge.

- `if s := f.sessionsByCharge[r.ChargeID]; s != nil && !f.refundHidesCharge {`: The charge is EXPANDED here, because that object carries `livemode` and the bridge reads the band from it.
- `out["payment_intent"] = s.PaymentIntentID`: The shape a test uses to model a refund the provider itself reports without a charge: only the intent is there to attribute through.

### `fakeStripe.disputeJSON`

disputeJSON renders a dispute with its charge EXPANDED, which is the shape the bridge asks for and the only one that carries our metadata.

- `if len(d.Metadata) == 0 {`: A charge we have no session for: a foreign object. It is rendered as a bare id when there is no metadata to carry, and as a minimal object when the test planted some — both are real Stripe shapes.

### `fakeStripe.chargeJSON`

chargeJSON renders a charge.

Its embedded `refunds` list is deliberately rendered TRUNCATED — one page, `has_more` true whenever any refund exists — because that is the shape the real API has and the bridge must not be reading it. A fake that served a complete embedded list would let a regression that went back to reading it pass.

### `disputeEvent`

disputeEvent builds one of the five dispute notifications.

The payload's `status` is whatever the dispute had WHEN THE EVENT WAS BUILT, which is how a test produces a stale payload: build the event, move the dispute, then deliver.

- `"charge": d.ChargeID,`: A BARE id, which is how a webhook payload usually carries it: the expansion of a webhook's objects is configured in the Stripe dashboard, not by us. So the payload cannot carry our metadata, and the re-read is the only path to it.

### `chargeRefundedEvent`

chargeRefundedEvent is `charge.refunded`, whose data object is the CHARGE.

### `chargeRefundUpdatedEvent`

chargeRefundUpdatedEvent is `charge.refund.updated`, whose data object is the REFUND. It is what announces an asynchronous refund settling later.

### `refundUpdatedEventWithoutCharge`

refundUpdatedEventWithoutCharge is the same event with the refund's `charge` ABSENT, which is a shape Stripe's schema permits (the field is nullable) and the one the classification used to file as "nothing to do".

`intentID` empty produces the object that names nothing at all — no charge, no payment intent — which must be refused rather than resolved by a guess.

## fakerefundcreate_test.go

The fake's refund CREATE half (B4b). Split from fakestripe_test.go for the 800-line rule, on the seam the real provider draws: everything here is the one endpoint that moves money OUT, and its idempotency story mirrors the session create's — same key + same body replays the stored answer, same key + different body is the provider's idempotency error, and the ambiguous success (created, response lost) is a control because it is the case the persisted-key mechanism exists for.

### `refundControls`

refundControls are the knobs and records, EMBEDDED into fakeStripe so every call site still reads them by promotion (`f.nextRefundCreateStatus`) while they live beside the handler that honours them.

Each one models a real provider behaviour a test depends on:

- nextRefundCreateStatus: "succeeded" (default) or "pending" — an ACH return is created pending and only later settles.
- failNextRefundCreate: one 500 before anything is stored.
- refundKeyInUse: one 409 idempotency_key_in_use, which is what a second create gets while the first is still running. It says nothing about the outcome.
- dropNextRefundCreateResponse: the refund IS created and keyed; the response is lost. The ambiguous success the persisted key exists for.
- forceAlreadyRefunded: the provider's charge_already_refunded error, which the gateway must surface as a RESULT, not an error.
- refundCreateOmitsCharge: the response expands no `charge`. A real shape — what a response expands is not ours to control — and the one the verifier's provenance and band comparisons used to skip themselves over.
- refundCreateLivemode: the created refund's charge in the LIVE band while this process runs in test. The cross-band answer no settlement may act on.
- nextRefundCreateAmountMinor / nextRefundCreateCurrency: the provider answering with money that is not what we asked for, which would bind a movement of one figure to a `refund_debit` of another.
- refundHidesMetadata: OUR order tag stripped from every refund the fake reports, which is how a test reaches the genuinely undecidable case.
- failRefundList / failRefundListAfter: the ENUMERATION failing outright or mid-way. The bridge pages through refunds rather than reading the charge's embedded list, so "I could not see all of them" is an error and not a short answer — and a MID-enumeration failure is the dangerous one, because the caller holds a partial list that looks like a list.
- failRefundRead: a single refund retrieve failing. The read a charge-less notification depends on must be retryable, never a verdict.
- refundHidesCharge: the refund object whose `charge` the PROVIDER itself does not fill in, which makes the payment intent the only route to the deposit.

### `refundControls.failNextChargeRead`

failNextChargeRead makes ONE charge read fail, so a caller that reads the provider outside its settlement transaction can be tested for what it does on the retry.

### `fakeStripe.createRefund`

- `writeJSON(w, f.refundJSON(prior.refund))`: The REPLAY. Same key, same bytes: the stored answer, verbatim — this is what makes the byte-stable re-drive resolvable.
- `intent := vals.Get("payment_intent")`: The gateway prefers the charge; the intent path scans the session index, because the fake keeps no intent index (nothing else needs one).
- `f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "charge_already_refunded",`: Stripe's answer when the charge has nothing left to refund. NOT stored under the key: Stripe does not record idempotent results for errors of this class, and the saga's convergence path depends on being able to ask again after adopting the existing refund.
- `booked := amount`: The provider answering with money that is not what we asked for. Applied to the STORED object, so a re-read reports the same disagreement the create did — which is what makes it a fact about the refund rather than a lie in one response.
- `Metadata: metadataFromForm(vals),`: OUR OWN TAG, read back out of the request body rather than invented, because the property under test is that the value we PUT in the create is the value crash recovery finds later.
- `f.dropNextRefundCreateResponse = false`: The AMBIGUOUS SUCCESS: the refund exists, the money (if succeeded) has moved, the key remembers it — and the caller learns nothing.

### `fakeStripe.settlePendingRefund`

settlePendingRefund moves a pending refund to succeeded and books its money, which is what `charge.refund.updated` reports in production.

### `fakeStripe.refundCreateCount`

refundCreateCount reports how many times the create endpoint was hit — the assertion behind "byte-stable re-drive means ONE create".

### `fakeStripe.evictRefundIdempotencyKey`

evictRefundIdempotencyKey forgets a stored create, which is the ONE control this fake needed and did not have.

Stripe keeps an idempotency record for about 24 hours. Every test in this suite runs inside that window, so every re-drive was answered by the provider's own replay — and a recovery path that would have created a SECOND refund outside the window passed anyway, because the key was still there to save it. Evicting the key is how a test reaches the state a slow incident reaches: the request is durable, the provider's memory of it is not, and re-presenting it is now an unconditional create.

### `fakeStripe.setRefundCreateShape`

setRefundCreateShape stages the next create's answer: whether it expands the charge, which band that charge claims, and what money it reports.

One setter rather than five, because these are all "what the provider says back" and a test reads better naming the shape it wants than flipping four fields.

### `metadataFromForm`

metadataFromForm lifts `metadata[k]=v` pairs out of the create's form body.

### `fakeStripe.refundJSON`

refundJSON renders a refund the way the CREATE response does: with the charge expanded, because the gateway reads the band from it.

`refundCreateOmitsCharge` renders it WITHOUT one, which is an equally real Stripe shape — what a response expands is a property of the API version and the request, not something we control — and it is the shape the verifier's provenance and band comparisons used to switch themselves off over.

## fakestripe_selfserve_test.go

The P2 half of the fake: PaymentIntents, SetupIntents and payment methods.

Same rules as the checkout half. Every endpoint models EXACTLY the shape this service sends and reads, idempotency keys are honoured (and a reused key with a different body is refused), and every state change a real customer or bank would cause is a test CONTROL rather than something the fake does on its own.

What it models that the checkout half does not:

- a CONFIRMED create can be DECLINED: Stripe answers 402 `card_error` with the intent it created inside the error object. That shape is the whole reason the bridge treats a decline as a result.
- a saved card can require authentication off-session (`authentication_required`), which is a decline for a charge with no customer present.

### `fakeCard.declineCode`

declineCode makes every confirmed charge against this card fail with the given code (`card_declined`, `authentication_required`, …).

### `selfServeState`

selfServeState is embedded in fakeStripe (see fakestripe_test.go) so the checkout half's mutex covers it.

### `selfServeState.failDetaches`

failDetaches makes the next N detach calls answer a 500, the way an outage would, without touching the card.

### `selfServeState.intentHold`

intentHold / detachHold park the NEXT payment-intent create / card detach at the fake until the test releases it: the deterministic stand-in for a slow provider round trip. One-shot; armed with [fakeStripe.holdNext].

### `fakeHold`

fakeHold is one parked provider request. `arrived` is closed when the request reaches the fake; the request proceeds once `release` is closed.

### `fakeStripe.holdNext`

holdNext arms a one-shot hold on the next request of one kind. The hold is taken BEFORE the fake's mutex, so other requests keep being served while this one is parked — a slow provider delays one caller, not the whole provider.

### `fakeStripe.park`

park waits on an armed hold, if any. It must be called WITHOUT f.mu held.

### `fakeStripe.handleSelfServe`

handleSelfServe dispatches the P2 endpoints. Returns false when the path is not one of them.

### `fakeStripe.createIntent`

- `f.cardError(w, existing)`: Stripe replays the ERROR for a declined confirm under the same key.
- `f.dropNextIntentResponse = false`: The intent EXISTS and is keyed; the caller never learns its id — the Elements twin of dropNextSessionResponse.

### `fakeStripe.cardError`

cardError is Stripe's decline envelope: 402, type card_error, the intent inside. `decline_code` travels beside `code` for a card_declined.

### `fakeStripe.settleIntent`

settleIntent is what the bank does: the charge exists, the receipt exists.

### `fakeStripe.setDropNextIntentResponse`

payIntent is the browser confirming an in-page purchase with a card the customer typed: the intent settles and a charge appears.

### `fakeStripe.intentForIdempotencyKey`

intentForIdempotencyKey is the intent that exists at the provider under a key, whether or not the caller ever saw the response (what an operator finds in the dashboard by merchant order id).

### `fakeStripe.plantUnpaidIntent`

plantUnpaidIntent is an intent that exists at the provider, unpaid, carrying the metadata and amount given — the object a second recovery attempt might find and offer.

### `fakeStripe.attachCard`

attachCard is the browser confirming a SetupIntent: the card is created and attached to the intent's customer, and the intent succeeds.

### `fakeStripe.setDecline`

setDecline makes every confirmed charge against the card fail.

## fakestripe_test.go

### `fakeStripe`

fakeStripe is an httptest server that models the EXACT Stripe API shapes this service uses, and nothing else.

\# Why httptest and not stripe-mock

stripe-mock is a separate binary driven by Stripe's OpenAPI spec. It would give broader coverage of shapes we do not use, at the cost of a network-fetched, version-pinned external process in CI. What these tests actually need to assert is narrower and sharper than "the SDK can talk to Stripe": they need to control WHEN a session becomes paid, force a specific failure at a specific call, and — most importantly — prove that our IDEMPOTENCY KEYS work, which means the fake has to implement idempotency semantics deliberately rather than incidentally.

So the fake implements exactly four behaviours and each one is a claim about the real API that these tests depend on:

1. `POST /v1/customers` honours `Idempotency-Key`: the same key returns the SAME customer object without creating a second one. This is the property the deterministic customer key rests on.
2. `POST /v1/checkout/sessions` honours `Idempotency-Key` the same way, and REJECTS a reused key whose request body differs — which is real Stripe behaviour and is why the return URL must be deterministic.
3. `GET /v1/checkout/sessions/{id}` returns the session in whatever paid/unpaid state the test has put it in, with `payment_intent`, `latest_charge` and `balance_transaction` expanded.
4. every call is counted, so a test can assert "exactly one customer was created" rather than inferring it.

### `fakeStripe.customersByKey`

customers and sessions are keyed by idempotency key, which is what makes the fake's replay behaviour match the property under test.

### `fakeStripe.sessionsByCharge`

sessionsByCharge is B4a's index. A dispute and a refund name a CHARGE, and the charge is the only handle either of them has on the payment — which is also why `deposits.stripe_charge_id` is the attribution the service prefers.

### `fakeStripe.bodyByKey`

bodyByKey is what makes the "same key, different body" rejection possible.

### `fakeStripe.customerCreates`

Counters. Public to the test through accessors so an assertion reads as a claim about behaviour rather than a peek at internals.

### `fakeStripe.failNextSessionCreate`

failNextSessionCreate makes the next create return a 500, for the crash-between-claim-and-provider-call case.

### `fakeStripe.dropNextSessionResponse`

dropNextSessionResponse is the AMBIGUOUS SUCCESS: the session is created and stored under its idempotency key, and then the response is lost. It is the case the whole persisted-key mechanism exists for and the only one that cannot be resolved by trying again — the caller does not know whether it charged the customer, so it must be able to ask the same question and get the same answer.

### `fakeStripe.dropNextIntentResponse`

dropNextIntentResponse is the same ambiguous success for an Elements create (fakestripe_selfserve_test.go).

### `fakeStripe.omitNextSessionPaymentIntent`

omitNextSessionPaymentIntent makes the next CREATE response leave `payment_intent` out, while the session still has one internally and returns it on retrieve.

That is a real Stripe shape — what a create response includes depends on expansion, and a webhook's expansion is configured in the dashboard rather than by us — and it is the ONLY way to reach the legitimate metadata-only recovery: a deposit that has a session but never recorded an intent, so a `payment_intent.succeeded` for it carries no id we know.

### `fakeStripe.failSessionReads`

failSessionReads makes every retrieve return a 500, for the provider-unavailable path.

### `fakeStripe.failDisputeRead`

failDisputeRead does the same for a dispute retrieve: a provider failure on the read a money effect rests on must be RETRYABLE, never a verdict.

### `fakeStripe.refundControls`

B4b's refund knobs and records, declared as their own struct in fakerefundcreate_test.go and EMBEDDED here. Promotion means every call site still reads `f.nextRefundCreateStatus`, and the twelve fields live next to the handler that honours them rather than in a struct that is mostly about checkout sessions.

### `fakeStripe.selfServeState`

P2's intents, setup intents and cards, declared in fakestripe_selfserve_test.go and embedded for the same reason.

### `fakeSession.AmountRefunded`

AmountRefunded and Disputed are the CURRENT state of the money. Stripe leaves `payment_status` at `paid` through both, which is exactly why they have to be modelled: a fake that could not represent "paid, then refunded" could not test that a replay refuses it.

### `fakeStripe.handle`

- `f.listDisputes(w, r.URL.Query().Get("charge"))`: The list query, which is the ONLY way from a charge to its disputes: Stripe puts no dispute list on a charge object.
- `f.listRefunds(w, r.URL.Query().Get("charge"), r.URL.Query().Get("starting_after"))`: The refunds of one charge, paged. The bridge enumerates here rather than reading the charge's embedded list, which carries only one page.

### `fakeStripe.createCustomer`

- `f.stripeError(w, http.StatusBadRequest, "invalid_request_error", "parameter_missing",`: Real Stripe would happily create a second customer. The fake refuses, because a keyless customer create is the donor defect being fixed and a test that made one should fail loudly rather than pass by luck.
- `writeJSON(w, map[string]any{"id": existing.ID, "object": "customer", "livemode": false})`: The replay. No counter increment: from Stripe's side no customer was created, and that is exactly what the deterministic-key test asserts.

### `fakeStripe.createSession`

- `f.stripeError(w, http.StatusBadRequest, "idempotency_error", "idempotency_key_in_use",`: REAL Stripe behaviour, and the reason the success URL must be deterministic: a reused key with a different body is rejected outright rather than replayed.
- `f.dropNextSessionResponse = false`: The session EXISTS and is keyed. The caller just never finds out — which is precisely why the retry has to present a byte-identical body: the provider will answer from the record above, and only if the body matches.

### `sessionJSON`

sessionJSON renders a session the way Stripe would.

`expand` controls whether `payment_intent` is an object or a bare id string, because BOTH shapes occur in production — a create response carries the id, a retrieve with `expand` carries the object — and the bridge's nil-guarded dereferences exist for exactly that reason. A fake that always expanded would never exercise them.

### `fakeStripe.pay`

pay moves a session to paid, the way a real customer completing checkout would, and mints the charge and balance-transaction ids that only exist once the payment settles.

- `f.sessionsByCharge[s.ChargeID] = s`: The charge index, so a later dispute or refund can find the payment by the only id it carries.

### `fakeStripe.completeUnpaid`

completeUnpaid is `checkout.session.completed` with `payment_status = unpaid` — the state the design requires must NOT credit. It is reachable in production whenever a session completes through a payment method that settles later.

### `fakeStripe.expireKeepingPayment`

expireKeepingPayment is the awkward combination Stripe can genuinely produce: the window closes but an asynchronous method has already settled. It exists so the `payment_status`-before-`status` ordering has something to be tested with.

### `fakeStripe.refund`

refund takes the money back, the way a real refund does: the session's `payment_status` STAYS `paid` and only the charge changes. That is the whole hazard — a stored payload, or a naive read, still says the payment settled.

### `fakeStripe.dispute`

dispute opens a chargeback. Same shape as refund: the session still reports paid.

### `fakeStripe.tamper`

tamper makes the PROVIDER's own view of a session disagree with the quote, and returns the pre-tamper snapshot so a subtest can put it back.

It exists because the credit no longer rests on the caller's facts at all: the settlement re-reads the provider, so the only way to test the exact-match verification is to make the PROVIDER wrong. A mutation must REPLACE the metadata map rather than mutate it in place, or the snapshot (a value copy, sharing the map) cannot restore it.

### `fakeStripe.restoreSession`

restoreSession puts a snapshot back, so each subtest starts from the same provider state.

### `fakeStripe.plantPaidSession`

plantPaidSession creates a PAID session at the provider out of band, with metadata the caller chooses.

It models the object no flow of ours produced: a second real payment in the same Stripe account carrying the same deposit metadata — including a copied product binding. That is not a hypothetical shape. Two operators recovering one parked deposit can each find a different paid session for the same customer and amount, and a customer who paid twice through two abandoned checkouts produces exactly this. The fake has to be able to represent it, or the concurrency test has nothing to race with.

### `fakeStripe.sessionForIdempotencyKey`

sessionForIdempotencyKey is the session that exists at the provider under a key, whether or not the caller ever saw the response.

It stands in for what an operator does in the Stripe dashboard when a deposit has no session recorded: search, find the object, and read its id. The fake can answer it directly because it keyed the session at creation — which is exactly the record the lost response left behind.

### `fakeStripe.sessionMetadata`

sessionMetadata is what the provider stored, so a test can assert that the binding tag actually travelled — and that a re-drive did not replace it.

### `checkoutCompletedEvent`

checkoutCompletedEvent builds the webhook payload Stripe would send.

The `api_version` is deliberately an OLD one. The bridge passes IgnoreAPIVersionMismatch, and this is what proves it: with the SDK's default the whole event would be rejected, which is the failure mode that makes Stripe retry for days while the money never lands.

### `unboundIntentSucceededEvent`

unboundIntentSucceededEvent is a `payment_intent.succeeded` whose intent id we have NEVER recorded, so the only thing that can attribute it to a deposit is its metadata.

It is both the legitimate recovery case — a session create whose response we lost, so the intent was never stamped — and the attack: another product on the same Stripe account (or an API key from a different account paired with our webhook secret) naming our deposit id, our amount, our currency and our band. The two are indistinguishable except by the product binding, which is the whole point of the parameter.

### `paymentIntentSucceededEventWithCharge`

paymentIntentSucceededEventWithCharge is the same event carrying a DIFFERENT charge id than the one already bound to the deposit.

Two charges for one deposit has no innocent reading: either two payments exist, of which we would be crediting one and ignoring the other, or the event came from somewhere else. Both need a human, and neither is visible if the disagreement is silently discarded by a `coalesce(stored, new)`.

### `paymentIntentFailedEventWithIntent`

paymentIntentFailedEventWithIntent is a failure event for an intent we have never recorded, naming a deposit through METADATA only.

It is the "poison the status" shape: a foreign product on the same Stripe account can write any deposit id it likes into its own object's metadata, and before the attribution gate covered non-paying events that was enough to mark somebody's live purchase FAILED.

### `paymentIntentSucceededEvent`

- `"amount":          s.AmountTotal,`: `amount_received`, not `amount`: the authoritative settled figure. Using `amount` would let a partial capture pass an exact-equality check.

### `sessionEventObject`

- `"payment_intent": s.PaymentIntentID,`: A bare id, which is how a webhook payload usually carries it: the expansion of a webhook's objects is configured in the Stripe dashboard, not by us.

### `eventEnvelope`

- `"api_version": "2024-06-20.acacia",`: An API version from a DIFFERENT release train than the SDK's, on purpose. See checkoutCompletedEvent.

### `fakeStripe.stripeError`

stripeError renders Stripe's error envelope, so the SDK's typed \*stripe.Error path — and therefore the bridge's retryable/terminal classification — is actually exercised.

## feewindow_test.go

The fee-window overlap rule under CONCURRENCY.

the schema enforced "no overlapping windows per currency" with a BEFORE trigger that read the other rows. That is correct single-threaded and unsound in parallel: in READ COMMITTED each statement's snapshot is taken before it waits for anything, so two transactions inserting overlapping windows for one currency each see a table without the other's row and both commit. The rule then holds in the code that checks it and not in the data — and the data is what prices a purchase.

the schema replaces it with an exclusion constraint, which is the same predicate enforced by the index that answers it. There is no window because there is no separate read.

### `TestConcurrentOverlappingFeeWindowsCannotBothCommit`

TestConcurrentOverlappingFeeWindowsCannotBothCommit is the two-connection proof. It cannot be written against a single connection, which is exactly why the trigger version passed every test it had.

- `if _, err := pool.Exec(ctx,`: Retire the seeded open-ended USD schedule so the two racers below are competing over an empty span rather than against it. (Two OPEN-ended rows were already impossible — the partial unique index covers that case — and this test is about the finite windows it does not.)
- `first, err := pool.Begin(ctx)`: Two SEPARATE connections, each in its own transaction, inserting windows that overlap each other: [2026-06, 2027-06) and [2027-01, 2028-01).
- `verdict := make(chan error, 1)`: The second insert overlaps the first's uncommitted range. With an exclusion constraint it BLOCKS on the index entry rather than reading a snapshot that does not contain it — so it is run in a goroutine and its verdict arrives after the first transaction resolves.
- `var n int`: Exactly one of the two exists, and pricing is therefore deterministic.

### `TestAbuttingFeeWindowsAreStillAllowed`

TestAbuttingFeeWindowsAreStillAllowed is the control: the constraint refuses OVERLAP, not succession. Half-open [from, to) means a successor starting exactly where its predecessor ended is the supported shape, and a rule that rejected it would make every schedule change require a gap in pricing.

- `` if _, err := pool.Exec(ctx, ` ``: A GAP is permitted too — ActiveFeeSchedule refuses rather than defaulting when nothing covers an instant, which is the fail-closed behaviour a gap needs. There is no fail-closed reading of two applicable prices.

## fence_test.go

The inbox claim is a LEASE, so a worker can lose it while still holding the Go value it was handed. Everything that then writes on the strength of that value has to be fenced, or a stale worker silently overwrites the state of whoever owns the event now — including an operator's replay.

### `claimOne`

claimOne claims exactly one event and returns the claim, without processing it. It is the state a worker is in for the duration of its work, which is the window every test below opens.

### `TestAStaleWorkerCannotFinishAReclaimedEvent`

TestAStaleWorkerCannotFinishAReclaimedEvent is the core of the fence.

`claimed_by` alone cannot express "I still hold this": it is a worker identity, and identities are reused — across a pod restart, and by a single replica overlapping itself when a run outlives its lease. The generation is what makes the claim a token.

- `stale := claimOne(t, h, "worker-a", time.Second)`: The doomed worker claims, then stalls.
- `h.advance(2 * time.Second)`: Its lease expires and the SAME name claims again — the pod-restart shape, where the owner string matches and the acquisition does not.
- `err := h.store.FinishInboxEvent(context.Background(), stale.Claim(), billing.InboxResult{`: The stale worker finally finishes. It must change nothing.
- `if err := h.store.FinishInboxEvent(context.Background(), current.Claim(), billing.InboxResult{`: The CURRENT holder can finish normally, so the fence has not made the event unfinishable.

### `TestAStaleWorkerCannotOverwriteAnOperatorReplay`

TestAStaleWorkerCannotOverwriteAnOperatorReplay is the sharpest case.

An operator replays a stuck event. A worker whose lease expired during the replay then records its failure, resetting the state to `failed` with a backoff — and the replay looks like it did nothing, which is the one thing an operator tool must never do.

- `ferr := h.store.FailInboxEvent(context.Background(), stale.Claim(),`: The stale worker's failure lands after the replay.
- `h.drain(t)`: And the drain then does the work the operator asked for.

### `TestAFencedOutDrainDoesNotRecordAFailure`

TestAFencedOutDrainDoesNotRecordAFailure pins the caller's half.

Losing a claim is ORDINARY on a multi-replica deployment — that is what makes the lease renewable — so it must not be recorded as a processing failure. A drain that logged an error and stamped a backoff every time it lost a race would make the normal operation of N replicas look like an incident, and the backoff would delay the holder's own retry.

- `h.ingest(t, unboundIntentSucceededEvent("evt_fence_drain", "pi_fence_001", sess, false,`: An event that will FAIL to process (an unbound intent with no product binding), so the drain reaches its failure path.
- `if err := h.store.FailInboxEvent(context.Background(), stale.Claim(),`: The stale worker's failure is fenced out and leaves the row alone.
- `if err := h.store.FailInboxEvent(context.Background(), current.Claim(),`: The current holder records the real failure.

## flow_test.go

### `TestCreditedExactlyOnceAcrossRedeliveryScannerAndCrash`

TestCreditedExactlyOnceAcrossRedeliveryScannerAndCrash is the headline gate: "credited exactly once across redelivery × scanner × crash-between-claim-and-effect".

It applies all three at once, in the order that is hardest to survive, and asserts after EVERY step rather than only at the end — a bug that credits twice and then compensates would pass an end-state check.

The kill point that matters is step 3. The inbox claim is taken and the process "dies" before the effect, which is simulated by claiming the event through a drain whose lease then expires. A design where the claim WAS the exactly-once guarantee cannot survive this: releasing the claim before the effect double-credits, releasing it after loses the credit. Here the claim only owes at-least-once delivery, and LG-7's `(effect_type, source_id)` uniqueness owes the rest.

- `h.deliver(t, checkoutCompletedEvent("evt_1", sess, false))`: 1. the first delivery credits
- `h.deliver(t, checkoutCompletedEvent("evt_1", sess, false))`: 2. Stripe redelivers the SAME event

  A redelivery is the normal case, not an anomaly: Stripe retries on any non-2xx and on its own schedule. The inbox absorbs it at the primary key, so no second claim even happens.
- `h.deliver(t, paymentIntentSucceededEvent("evt_2", sess, false, subject, res.DepositID))`: 3. a DIFFERENT event asserting the same economic fact

  `payment_intent.succeeded` is a distinct event id, so the inbox cannot dedupe it. It converges on the same settlement command, and the LEDGER refuses the second effect. This is the case that would double-credit under a per-event-type command design.
- `h.advance(time.Hour)`: 4. the scanner races the webhook

  The sweep reads the provider authoritatively and finds a paid session. It must reach the same conclusion and write nothing new.
- `h.ingest(t, checkoutCompletedEvent("evt_3", sess, false))`: 5. crash between the claim and the effect

  A third event is claimed, the "process" dies (the lease is left to expire), and a later drain re-claims and applies it.
- `h.advance(time.Minute)`: The lease expires and a healthy worker re-claims. Nothing is left behind and nothing is applied twice.
- `h.ingest(t, checkoutCompletedEvent("evt_4", sess, false))`: 6. an operator replays a stuck event by hand

  The replay is idempotent BY CONSTRUCTION, which is the property that makes the button safe to expose. Forcing a failure first, so there is a non-processed event to replay at all.
- `` if _, err := h.pool(t).Exec(context.Background(), ` ``: The failed state is PLANTED rather than produced through the store method, because that method is now fenced on a live claim — and the fixture wants a failed event that nobody holds, which is precisely the state a crashed worker leaves and the state an operator replays from.
- `if got := h.countEffects(t, "debt_repayment", res.DepositID); got != 0 {`: Exactly one debt-repayment leg too — zero, since there was no debt. The assertion exists because LG-9 writes TWO effects when debt is repaid, and a double-credit bug could hide in the leg the happy path does not use.

### `TestUnpaidSessionDoesNotCredit`

TestUnpaidSessionDoesNotCredit is the "unpaid session no credit" gate.

`checkout.session.completed` with `payment_status = unpaid` is a REAL state: the session completed, the payment did not. Reading `status` instead of `payment_status` would map it to SUCCEEDED and credit money that never arrived, which is why the bridge consults `payment_status` first.

It is also not an ERROR. The event is fully handled and produces no command, so it must end `processed` — a `failed` event here would retry forever and page somebody about a customer who simply has not paid yet.

- `if !d.Nonterminal() {`: And the deposit stays in the sweep, because the payment may still settle.

### `TestLateFailureCannotRegressSucceeded`

TestLateFailureCannotRegressSucceeded is the "no status regression" gate.

Provider events arrive out of order. A `payment_intent.payment_failed` for an earlier attempt can land AFTER the retry succeeded, and applying it would tell a customer their successful purchase failed while their credit sat in the ledger. The monotone rank refuses it, and — this is the part worth asserting — the refusal marks the event PROCESSED rather than failed, because refusing is the correct handling and retrying it would refuse forever.

- `h.deliver(t, paymentIntentFailedEvent("evt_late_fail", sess, false, res.DepositID))`: The late failure, and then a late expiry for good measure — both from the negative-terminal rank, both arriving after SUCCEEDED.
- `_, err := h.pool(t).Exec(context.Background(),`: The database refuses it too, independently of the Go predicate. Two implementations of one rule, and this is the half no code path can bypass.

### `TestPurchaseIdempotency`

TestPurchaseIdempotency is the "purchase idempotency (replay + amount-mismatch 409)" gate.

- `replay := h.create(t, subject, "op-idem", "25.00")`: the replay The SAME key and the SAME amount must return the SAME session, and must not contact the provider again. Two live sessions for one deposit is two chances to pay.
- `if replay.CallbackToken != "" {`: The capability token is NOT re-issued: only its hash was stored, which is the whole point of storing a hash.
- `_, err := h.svc.Create(context.Background(), deposits.CreateRequest{`: the amount mismatch Same key, different money. Both other readings are wrong: honouring the new amount charges something the first request never asked for, and replaying the old one returns a session for an amount the caller no longer wants. So: 409.
- `second := h.create(t, subject, "op-idem-2", "25.00")`: A DIFFERENT key with the same amount is a genuinely second purchase and must be allowed — otherwise a customer could never buy twice.
- `other := h.subject(t, 0xB305)`: Two orgs may use the SAME client key: the uniqueness is (org, key), so one tenant's key choice cannot collide with another's.

### `TestPurchaseIdempotencyRecoversACrashedProviderCall`

TestPurchaseIdempotencyRecoversACrashedProviderCall pins the recovery the donor could not do.

The provider call fails after the deposit is durable, leaving a CREATED deposit with no session — the row whose donor equivalent stayed PENDING forever, because its scanner skipped blank external ids and its webhook resolved by external id. Here the retry re-drives the checkout under the PERSISTED idempotency key, which is why that key is written before the provider is ever contacted.

- `pe := billing.AsProtocolError(err)`: A 5xx from the provider must be RETRYABLE, not terminal. The donor marked any error — including a timeout — as permanently FAILED.
- `deps, lerr := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{Limit: 10})`: The deposit is durable and reconcilable. That is PENDING-before-provider doing its job.
- `retry := h.create(t, subject, "op-crash", "25.00")`: The retry recovers it, on the same deposit and with no second charge path.
- `h2 := newHarness(t)`: And the SWEEP would have recovered it too, without a client retry. That is the property the donor's window scan lacked entirely.

### `TestConcurrentFirstDepositsCreateOneStripeCustomer`

TestConcurrentFirstDepositsCreateOneStripeCustomer is the "deterministic customer creation under concurrent first deposits (exactly one Stripe customer call succeeds logically)" gate.

This is the donor's dup-customer race, which its own comment records as unfixable with an eventually consistent metadata search. Two things are asserted, and the second is the one that matters:

1. the wallet ends up bound to exactly one customer;
2. the FAKE observed exactly one customer CREATION. The fake refuses a keyless create and replays a keyed one without incrementing its counter, so a count of one proves the deterministic key did the work — not that we got lucky with the lock.

- `_, err := h.pool(t).Exec(context.Background(),`: The binding is permanent. A rebind is refused by the database, so no later code path can point this wallet at a different customer.

### `TestDepositRepaysDebtFirst`

TestDepositRepaysDebtFirst pins that B3 credits through B2's path rather than beside it (LG-9, LG-11, LG-23).

The deposit lands on a wallet that owes money. If B3 had built a second crediting path, this is where the two would diverge: the split, the two effects, the reduced lot and the `debt_repaid_amount` snapshot all come from the operation B2 owns.

- `h.manufactureDebt(t, subject, "b30a", "20.00")`: Debt, manufactured the way a chargeback does it: credit, spend, reverse.
- `res := h.create(t, subject, "op-debt", "25.00")`: Now the deposit under test: $25 into a wallet owing $20.
- `if got := h.countEffects(t, "debt_repayment", res.DepositID); got != 1 {`: LG-9's two effects, both keyed on the deposit.
- `if w.GrantRemainingTotal != money.MustParse("5.00") {`: Only the spendable remainder became credit.
- `h.deliver(t, checkoutCompletedEvent("evt_debt_again", sess, false))`: LG-23: the snapshot survives a redelivery, and the second delivery still credits nothing.

### `TestSweepBacksOffAndAlerts`

TestSweepBacksOffAndAlerts pins the reconcile bookkeeping.

The two properties that matter operationally: a failing deposit is backed off EXPONENTIALLY rather than hammered, and a failure NEVER moves the deposit to a terminal payment status. The second is the donor defect — its scanner wrote FAILED on any error, including a Stripe timeout, and put the raw Go error into a customer-visible field.

- `if d.PaymentStatus.IsTerminal() {`: The donor defect, asserted as an invariant of the sweep.
- `h.stripe.setFailSessionReads(false)`: Recovery clears the error rather than leaving a stale one on display.

### `TestSweepReachesDepositsOlderThanTheShortWindow`

TestSweepReachesDepositsOlderThanTheShortWindow is the difference between the donor's window scan and reconcile-until-terminal.

The donor's scan bounded `createdAt > now-24h`, so a deposit unresolved for longer than a day fell out of it permanently and nothing else ever looked at it. There was no upper bound on how long a payment could sit unreconciled.

- `h.advance(30 * 24 * time.Hour)`: Age it well past any plausible short window.
- `short, err := h.svc.Scan(context.Background(), deposits.ScanOptions{`: The SHORT scan is windowed and must skip it — that is the optimisation working, not a bug.
- `full := h.sweep(t, deposits.ScanFull)`: The FULL sweep must reach it. This is the correctness half.

### `TestShortScanReachesARecentDueDeposit`

TestShortScanReachesARecentDueDeposit is the POSITIVE half of the test above, on its own wallet so the balance assertions stay unambiguous.

Without it, "the short scan skipped the aged deposit" is satisfied just as well by a short scan that skips EVERYTHING — and that is not hypothetical. It was the actual behaviour while `next_reconcile_at` came from the database clock instead of the store's injected one, which put it permanently in the future relative to the pinned test clock and made the short scan's eligibility predicate unreachable in tests.

- `h.advance(time.Minute)`: Past the deposit's initial backoff, still well inside the window.

### `TestManualCloseStopsTheSweepWithoutRewritingTheProvider`

TestManualCloseStopsTheSweepWithoutRewritingTheProvider pins the ops verb.

- `if closed.PaymentStatus != billing.PaymentCheckoutCreated {`: The provider's last word survives the close. Both facts, side by side.
- `if _, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{`: Closing twice is refused, and closing a CREDITED deposit is refused — there is nothing for a human to decide about a settled payment.

### `TestFeeQuoteSnapshotIsImmutable`

TestFeeQuoteSnapshotIsImmutable pins LG-27 at the database.

A schedule change must never alter what an already-quoted customer owes, and the snapshot is what makes that true. The trigger is asserted directly because the Go path has no way to attempt it — which is exactly why the guard belongs in the database.

- `if d.Quote.FeeMinor != 83 {`: The golden fee for $15.00 under the launch schedule: 82.5c → half_up → 83c.
- `if d.Quote.PrincipalAmount != money.MustParse("15.00") {`: The seeded schedule and the Go goldens agree. This is the link between the transcribed schedule in the unit tests and the row the schema seeds.
- `` if _, err := h.pool(t).Exec(context.Background(), ` ``: A second schedule to re-point at, so the fee_schedule_id case exercises the IMMUTABILITY trigger rather than the foreign key. Pointing at a nonexistent id would also be refused, but by the FK — which would leave the trigger's coverage of that column untested.

### `TestCentAlignmentAndBoundsAreRefusedAtTheBoundary`

TestCentAlignmentAndBoundsAreRefusedAtTheBoundary pins D4's request-level validation, including that the refusal names the RULE rather than surfacing from deep inside the minor-unit bridge.

- `for i, amount := range []string{"5.00", "25000.00"} {`: The exact boundaries are accepted, so the refusals above are a boundary and not a blanket.
- `_, err := h.svc.Create(context.Background(), deposits.CreateRequest{`: A client key is mandatory.

### `TestUnattributedEventIsRecordedNotFailed`

TestUnattributedEventIsRecordedNotFailed pins the "not ours" path.

One Stripe account can serve more than this service, so an event that names nothing we know is a normal outcome. Failing it would retry forever and page somebody about another product's traffic.

## harness_test.go

The B3 gate suite.

These are DB-backed on purpose. Plan §5 row B3's gate is "credited exactly once across redelivery × scanner × crash", and exactly-once is provided by a UNIQUE constraint on `ledger_effects` — a fake store would have to reimplement that constraint, at which point the test proves the fake works.

The provider side, by contrast, IS faked (see fakestripe_test.go), because the properties under test are about our idempotency keys and our verification, and those need a provider whose paid/unpaid state and failure timing the test controls.

Every test skips without a DSN, so `go test ./...` needs no infrastructure — and none of them is optional before a money change ships.

### `webhookSecret`

webhookSecret is the signing secret the fake events are signed with.

### `harness.gw`

gw is kept so a test can build a SECOND service over the same store and provider with one configuration value changed — which is how a knob's off-position gets tested without standing up a second database.

### `newHarness`

- `h := &harness{`: The clock is pinned and ADVANCED explicitly by tests. A backoff-driven sweep cannot be tested against a real clock without sleeping, and a sweep test that sleeps is a sweep test that is flaky on a loaded CI box.

  It is ANCHORED to the wall clock rather than to a fixed date, and that is load-bearing rather than tidy. A few columns are stamped by the DATABASE (`payment_status_at`, by the guard trigger, so that no writer can move it backwards under contention), and the sweep compares them against this clock — so a fixed anchor puts an arbitrary offset between the two, and every age-based assertion then measures the offset instead of the behaviour. Anchoring makes the two agree exactly as they do in production, while `advance` keeps the determinism the pinning is for.
- `h.registry, err = billing.NewProviderRegistry(billing.ProviderStripe, gw)`: The one-member registry (MP-1) with Stripe as the default (MP-5): the shape every deployment has until a second adapter is configured.

### `testBindingSecret`

testBindingSecret keys the product binding in the suite. It is a fixed string rather than a random one so a payload minted in one place and verified in another can be reasoned about, and it is over the 32-character floor because the binder refuses a shorter one at construction.

### `harness.depositConfig`

depositConfig is the harness's production-shaped service configuration.

- `CardEntry: billing.CardEntryCheckout,`: The B3 suite's `create` is a hosted checkout; the P2 tests name `elements` explicitly. Elements is ENABLED so they can.
- `ClientConfigured: func(billing.ProviderName) bool { return true },`: Every provider is browser-ready in the harness; the service fails CLOSED without this (MP-12).

### `harness.binder`

binder is the same binder the service holds, so a test can mint the tag a legitimate provider object would carry — and, by tampering with the tuple, the tag a foreign one would.

### `harness.serviceWith`

serviceWith builds a second service over the SAME store and provider with one configuration value changed, which is how a knob's off-position gets tested without a second database.

Its metrics are a fresh, unregistered set: two services sharing one registration would panic on the duplicate collector, and a test that asserts on a counter wants its own anyway.

### `harness.serviceWithProviderWindow`

serviceWithProviderWindow builds a service whose Stripe adapter declares a different idempotency retention (MP-10): the window is the PROVIDER's, so the knob lives on the adapter rather than on the service configuration.

### `harness.advance`

advance moves the pinned clock. Every backoff assertion goes through it, so no test sleeps.

### `harness.subject`

subject provisions a wallet and returns its billing subject id.

### `harness.create`

create runs a purchase and returns the response.

### `harness.deliver`

deliver signs an event payload and pushes it through the FULL webhook path: verify, band-check, ingest, then drain. That is deliberately the whole path rather than a direct call to the settlement command — the properties under test are about redelivery and crash recovery, and both live in the seam between ingest and drain.

### `harness.ingest`

ingest verifies and stores without draining, so a test can interleave a second delivery, a scanner pass, or a simulated crash between the two.

- `signed := signStripePayload(payload, webhookSecret, time.Now())`: Signed with WALL-CLOCK time, not the harness's pinned business clock.

  The two clocks measure different things and conflating them breaks the test rather than the code: Stripe's signature tolerance is a defence against replayed HTTP requests and is measured against real time, while `h.now` is the business clock that backoffs and refund windows are measured against — and tests advance it by days.
- `ev, err := h.gw.VerifyWebhook(billing.WebhookEnvelope{`: Through the ADAPTER's verifier (MP-6), exactly as the webhook route does.

### `harness.drain`

drain runs one inbox pass with a lease long enough that nothing expires mid-test.

### `harness.manufactureDebt`

manufactureDebt puts a wallet into debt the way a chargeback does: credit a deposit, spend the credit, then reverse the payment.

There is no "create debt" operation to call — debt is a CONSEQUENCE in this ledger (LG-6a), and the only way to reach it is the sequence that produces it in production. That is the point: a test that fabricated a debt row directly would prove nothing about the path a deposit then has to repay through.

`prefix` namespaces every id the sequence writes, so two tests can use it against the same schema without colliding on a charge event or a dispute id.

- `FenceToken: 1,`: AT-19 requires a positive fence token on any resolution; the constraint refuses a zero one outright.

### `harness.sessionlessDeposit`

sessionlessDeposit finds the deposit a crashed create left behind: durable, nonterminal, with no provider session recorded. It is the state every recovery path in B3 is measured against.

### `harness.countEffects`

countEffects is the exactly-once assertion's primitive: how many ledger effects exist for this deposit. It reads the ledger directly rather than trusting the deposit row, because the row is what a bug would also update.

### `harness.settlementCommand`

settlementCommand is what the inbox recorded as this event's economic effect. Empty means "handled, nothing moved", which is a claim the row makes and a reader relies on.

### `harness.countAudit`

countAudit counts operator audit rows for one action on one target.

### `harness.auditDetail`

auditDetail returns the newest audit row's detail JSON for one action on one target, so a test can assert on what the row RECORDED rather than only that it exists. On the refund verb the figure an admin typed lives nowhere else: the request is refused a moment later.

### `harness.assertInvariants`

assertInvariants re-derives every LG invariant from the rows. It runs after every interesting transition, because LG-1 holding at the END of a sequence is much weaker than it holding after each step.

### `harness.assertCreditedOnce`

assertCreditedOnce is the gate assertion, and it checks FOUR independent witnesses rather than one.

A bug that double-credited would have to fool all four: the ledger effect count, the grant lot count, the wallet aggregate and the deposit row. Checking only the wallet balance would miss a compensating pair of effects; checking only the effect count would miss a lot minted twice.

### `signStripePayload`

signStripePayload builds a `Stripe-Signature` header the way Stripe does — `t=<unix>,v1=<hex HMAC-SHA256(secret, "<unix>.<payload>")>` — without importing the SDK: the SDK is fenced to the adapter package (B3), tests included, and the signature scheme is three lines.

## history_test.go

### `TestHistoryIsEveryPurchaseAndNotTheSweepsBacklog`

TestHistoryIsEveryPurchaseAndNotTheSweepsBacKlog.

The ops query and the customer's history look superficially like the same listing, and they are complements. `ListNonterminalDeposits` selects on the SWEEP's eligibility — what the reconciler still has to ask the provider about — so a purchase that succeeded and was credited is exactly what it excludes. Building the customer surface on it would have produced a history that is emptiest when everything has worked, which is the worst possible failure mode for a screen a customer opens to check that their money arrived.

- `for _, d := range history {`: The credited row carries the figures support reads.

### `TestHistoryNeverCrossesSubjects`

TestHistoryNeverCrossesSubjects.

The scoping is the subject and there is no query option that widens it. This is the assertion that a future filter cannot be written past the scope, because the scope is the query's own required field.

- `if _, err := h.store.ListDepositsBySubject(context.Background(),`: An empty subject is refused rather than answered, because the answer would be every org's purchases.

### `TestHistoryPagesWithoutRepeatingOrSkipping`

TestHistoryPagesWithoutRepeatingOrSkipping.

Against the real index and the real ORDER BY. The tie-break on `deposit_id` matters here in a way a fake cannot show: these rows are created in a tight loop, so several genuinely share a `created_at`, and a cursor that carried only the timestamp would either loop on them forever or lose one.

### `TestHistoryClampsThePageSize`

TestHistoryClampsThePageSize keeps one org's history from being a way to ask the table for a full scan.

### `TestHistoryRefusesAMalformedCursor`

TestHistoryRefusesAMalformedCursor.

A cursor id that is not a deposit id would otherwise reach Postgres as a bad uuid cast. Silently restarting the page from the newest row instead reads to a customer as their history repeating itself — the exact thing this endpoint is opened to rule out.

## lapsedcredit_test.go

### `TestAutoTopupRunsWhenOnlyLapsedCreditIsLeft`

A wallet holding only lapsed credit is refused at admission, so auto top-up has to treat it as empty: the candidate scan selects it and the claim, which re-checks the threshold under the wallet lock, lets the charge through.

### `writtenOffDispute`

writtenOffDispute gives a customer 100, spends 30 of it, writes the lapsed 70 off and opens a chargeback for the whole payment.

### `TestAChargebackOnWrittenOffCreditWaitsForADecision`

A chargeback on written-off credit is not booked until a person has said who bears that part. Until then the wallet is frozen and owes nothing.

- `for name, tc := range map[string]struct {`: 5\.5 is the fee, which the platform always bears.
- `lost := h.stripe.setDisputeStatus("du_lapse", "lost")`: The provider's verdict does not answer the question.
- `if _, err := decide(h, "du_lapse", tc.decision); billing.AsProtocolError(err) == nil ||`: The answer is final.

### `TestAWonDisputeOnWrittenOffCreditNeedsNoDecision`

Winning the dispute returns the money, so nothing is left to decide.

### `TestWinningAfterThePlatformAbsorbedRestoresOnlyTheDebit`

A dispute the platform absorbed and then won gives back only what was debited.

### `TestAnOrdinaryDisputeTakesNoWriteOffDecision`

An ordinary dispute asks nobody and refuses a decision.

## lategrace_test.go

The late-settlement grace window.

The monotone rank permits FAILED/CANCELLED -> SUCCEEDED on purpose, and every reconcile query used to exclude the negative terminals outright — so the ONLY thing that could act on that permission was a webhook. These tests pin the sequence that made a lost webhook permanent, and the bound that keeps the fix from becoming an unbounded queue.

### `TestLostSuccessAfterAnOutOfOrderFailureIsStillCredited`

TestLostSuccessAfterAnOutOfOrderFailureIsStillCredited is the exact sequence the review named, step for step.

1. an out-of-order `payment_intent.payment_failed` arrives -> FAILED
2. the payment actually settles at Stripe
3. the success webhook is LOST — never delivered, never ingested
4. nothing else happens

Before the grace window: Stripe has the money, the row says FAILED, every scanner query skipped it, and the redirect callback reconciled only nonterminal deposits. The customer paid and no process would ever ask again. It is the one failure mode in B3 that did not self-heal.

- `h.deliver(t, paymentIntentFailedEvent("evt_ooo_failed", sess, false, res.DepositID))`: (1) The out-of-order failure.
- `h.stripe.pay(res.SessionID)`: (2) The payment settles for real. (3) No webhook is delivered — this is the whole point, so there is deliberately no h.deliver call here.
- `h.advance(2 * time.Hour)`: (4) Only the sweep runs. The deposit is terminal, so before the grace window it was invisible to every query the sweep could issue.
- `d := h.deposit(t, res.DepositID)`: The stale decline code is gone, for the same reason it is on the ordinary settlement path: a settled payment displaying "card_declined" to the customer who just paid is a support ticket, and the CHECK would have refused the credit outright.
- `if d.InTerminalGrace(h.now, billing.DefaultTerminalGrace) {`: And it leaves the grace set immediately once credited, so the revisit is not a permanent cost.

### `TestTheGraceWindowIsBounded`

TestTheGraceWindowIsBounded is the other half: the window has to END, or the sweep accumulates every declined card ever made.

Past the window a refused payment is a data-retention question rather than a live one, and the audit trail plus the ops surface are what answer it.

- `h.advance(6 * time.Hour)`: Inside the window: visited.
- `h.advance(billing.DefaultTerminalGrace)`: Past it: gone, and gone for good.
- `h.stripe.pay(res.SessionID)`: A payment that settles after the window is NOT credited by the sweep. That is the documented cost of a bounded window, and it is stated as an assertion rather than left implicit: the recovery path for it is an operator using the ops surface, not silence.

### `TestGraceRevisitsDoNotMoveTheAgeAlert`

TestGraceRevisitsDoNotMoveTheAgeAlert pins the accounting split.

The age alert means "unresolved provider state", and a declined card inside its grace window is resolved state being double-checked. Folding the two together would page an operator for every abandoned checkout, and an alert that fires on the normal case is an alert that gets muted.

- `failed := h.create(t, subject, "op-alert-failed", "25.00")`: One old FAILED deposit (in grace) and one young open one.
- `if out.Oldest > time.Minute {`: The oldest AGE reported is the young open deposit's, not the twelve-hour-old failed one's.

### `TestTheRedirectCallbackReconcilesAFailedDeposit`

TestTheRedirectCallbackReconcilesAFailedDeposit closes the second half of the same hole.

The success callback is reached by the browser Stripe redirects AFTER a successful payment, so it is the one code path that holds the deposit and a live provider connection at exactly the moment the customer is looking at the screen. It used to reconcile only nonterminal deposits, so a customer whose deposit an out-of-order failure had already marked FAILED was shown a failed purchase they had just paid for.

### `TestGraceRevisitsRespectTheirOwnBackoff`

TestGraceRevisitsRespectTheirOwnBackoff pins the cost control.

Nonterminal rows ignore the backoff in a full sweep, deliberately — that is what makes the sweep a correctness guarantee. Grace rows must NOT, because their number is bounded by the count of declined cards rather than by the count of live payments: at the 30-minute backoff cap a 72-hour window would be 144 provider reads per refused payment.

- `if out := h.sweep(t, deposits.ScanFull); out.Visited != 0 {`: Immediately again: not due.
- `h.advance(7 * time.Hour)`: After the derived recheck interval: due again.

### `TestTheGraceWindowIsDisableable`

TestTheGraceWindowIsDisableable pins that the window is configuration and that turning it off actually turns it off.

A deployment that would rather resolve late payments by hand — or one whose provider genuinely cannot settle a refused payment — must be able to say so, and a negative value is how it says so. Zero cannot mean "off", because zero is what an unset variable produces.

## launchreplay_test.go

In-package checks for two pure rules the DB-backed `deposits_test` suite can only reach through a provider: the launch-shape rule the service applies before a hosted payment is recorded and the replay rule for a persisted customer request (MP-10).

### `TestReplayCustomerRequestPresentsThePersistedBodyWhole`

- `retry := first`: The retrying request now carries an email the first body did not.
- `if got, err = replayCustomerRequest(retry, nil); err != nil || got != retry {`: No persisted body (a first attempt): the current request is the body.
- `` if got, err = replayCustomerRequest(retry, []byte(`{"WalletID":"w_1","SubjectID":"org_1"}`)); err != nil || ``: A persisted row without the key keeps the deterministic current one.

## onbehalfof_test.go

The human an operator acts FOR.

C3 made the audited actor the verified principal, and the body's `on_behalf_of` was then logged, echoed and stored nowhere — so an investigation that starts from the audit row found who pressed the button and had to grep logs for who asked. These tests read the COLUMN back after each verb: the name is on the row beside the actor, and it is never the actor.

## opsquery_test.go

### `TestOpsAgeFilterIsAppliedBeforeTheLimit`

TestOpsAgeFilterIsAppliedBeforeTheLimit is the query an operator runs when something is wrong, and it has to answer the question they actually asked.

The sweep and the ops listing want DIFFERENT orderings, and conflating them silently loses the old rows:

- the SWEEP asks "what is due?" and orders by `next_reconcile_at`, because that is the work queue.
- an OPERATOR asks "what is stuck?" and needs oldest-first by `created_at`, because age is the symptom.

A per-deposit exponential backoff makes those orderings actively opposed: the oldest deposit has failed the most times, so it has the LARGEST `next_reconcile_at` and sorts LAST. Take a `LIMIT` in sweep order over a backlog of young deposits and the old ones fall off the end — and then an age filter applied afterwards, in Go, returns an empty list. Which reads as "nothing is stuck".

So the age cutoff has to be in the SQL, before the limit.

- `old := h.create(t, subject, "op-ancient", "25.00")`: One genuinely old deposit, created first and then aged.
- `if err := h.store.RecordReconcileOutcome(context.Background(), old.DepositID,`: Push its backoff far out, exactly as repeated reconcile failures would, so it sorts LAST in sweep order.
- `const young = 12`: A crowd of young deposits, all due sooner than the old one.
- `got, err := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{`: The operator's query: everything older than a day, with a limit SMALLER than the young crowd. In sweep order the old deposit is beyond the limit.
- `all, err := h.store.ListNonterminalDeposits(context.Background(), billing.DepositSweepQuery{`: And with no age filter the same query still sees everything, so the filter is a filter and not a permanent narrowing.
- `if all[0].DepositID != old.DepositID {`: Oldest first, so the aged deposit leads.

### `TestSweepOrderingIsUnchanged`

TestSweepOrderingIsUnchanged pins the other half: the sweep still walks its own queue in backoff order, so the ops ordering has not been imposed on it.

It matters because the two share one query. A sweep that walked oldest-first would spend every pass re-reading the deposit whose backoff says not yet, while newly due ones waited behind it.

- `if err := h.store.RecordReconcileOutcome(context.Background(), first.DepositID,`: The older deposit is pushed far out; the newer one is due now.

## provenance_test.go

Provenance and the duplicate-settlement branch.

The settlement UPDATE writes every provider id with `coalesce(stored, new)`, which never overwrites — the safe half. What it did not do was NOTICE: a payload naming a different charge than the one already bound was silently discarded and the credit went through. Silence is the problem. Two charges for one deposit means either two payments (we would be crediting one and ignoring the other) or an event from somewhere else, and neither is visible if the disagreement is dropped.

### `TestSettlementRefusesADisagreeingChargeProvenance`

TestSettlementRefusesADisagreeingChargeProvenance pins the comparison.

- `h.advance(time.Hour)`: Settled through the sweep, because only the authoritative read expands the charge and the balance transaction — a session webhook payload carries neither, so nothing would be bound to disagree with.
- `h.assertCreditedOnce(t, subject, res.DepositID, "25.00")`: Still credited exactly once — the disagreement refuses, it does not double-credit — and the stored provenance is untouched.
- `if state := h.inboxState(t, "evt_other_charge"); state != "failed" {`: FAILED, not processed: a payment whose provenance disagrees is exactly what the ops surface exists for, and marking it processed would hide it.

### `TestANonSuccessEventNeverBindsChargeProvenance`

TestANonSuccessEventNeverBindsChargeProvenance pins the other half of MED-3.

The charge is the money movement and the balance transaction is its line in Stripe's payout ledger, so both belong to a VERIFIED settled payment. A status transition is by definition a path where nothing was verified, and the columns are write-once — so the first such write would also be the last, permanently binding a deposit to the provenance of a payment nobody checked.

The command struct no longer has the fields, which is a compile-time guarantee; this is the behavioural one.

### `TestDuplicateSettlementConfirmsTheStoredSplit`

TestDuplicateSettlementConfirmsTheStoredSplit pins the zero-row branch.

A duplicate settlement used to return success on the strength of the row saying "already credited", without ever looking at WHAT was credited. That is how a discrepancy survives every retry, every dashboard and every invariant check that looks at one side only. The branch now compares the stored figures against the quote and against the ledger's own split before reporting success.

The wallet here carries DEBT, so the split is a real two-part one rather than the trivial all-spendable case — otherwise the debt comparison would be satisfied by both halves being zero.

- `h.manufactureDebt(t, subject, "b903", "10.00")`: A debt of $10 against a $25 purchase: LG-11 repays the debt first and the remaining $15 becomes a spendable lot.
- `out, err := h.store.SettleDeposit(ctx, billing.SettleDepositCommand{`: The same economic fact arriving again, through a different event type — which is the shape the convergence on one settlement command exists for.
- `if out.DebtRepaid != money.MustParse("10.00") || out.Spendable != money.MustParse("15.00") {`: The STORED figures, and they must still add up to the quoted principal.

## provenancerace_test.go

The last place a provenance comparison can be made, and therefore the only place it counts.

Every caller compares the payload's provider ids against the deposit before settling, and every one of those comparisons reads the deposit BEFORE taking the wallet lock. That is exactly one race wide, and two operators recovering the same parked deposit reach it: both read it unbound, both verify their own paid session's product binding, the first settles and binds, and the second arrives at the settlement holding a view in which nothing was bound.

Its credit is then a duplicate — and the duplicate branch validated the quote and the LG-11 split, neither of which mentions provider objects. So the second operator was told "recovered" about a session that was never bound and whose money was never accounted for. Two real payments existed and the system claimed one of them twice: the exact class of defect this work exists to close, arrived at through the mechanism built to close it.

### `TestSettleDepositRefusesAStaleUnboundView`

TestSettleDepositRefusesAStaleUnboundView is the defect, deterministically.

It calls the settlement directly with facts naming a different session, which is precisely the state the losing operator is in: a pre-bind view of a deposit that has since been bound. Nothing above the store can catch it, because everything above the store already looked.

- `res := h.create(t, subject, "op-stale-view", "25.00")`: The winner settles normally. Its session is bound; its CHARGE is not, because the provider reports the payment without a `latest_charge` — a real shape (what a payload carries depends on expansion) and the one that leaves a provenance GAP for the loser's fill to land in. That gap is what makes the second half of this test possible at all.
- `_, err := h.store.SettleDeposit(ctx, billing.SettleDepositCommand{`: The loser arrives with a DIFFERENT session, and with a charge and balance transaction of its own. Before this fix the duplicate branch reported success — and the late-id fill would have written the loser's charge and balance transaction onto the winner's deposit, because those columns were still empty and the fill only coalesces.
- `after := h.deposit(t, res.DepositID)`: Nothing was written: not the session, and — the part the old code got wrong — not the loser's charge or balance transaction into the winner's gaps.

### `TestConcurrentCandidateIntentsBindExactlyOne`

TestConcurrentCandidateRecoveriesAcceptExactlyOne is the race itself, against a real database.

Two operators, two different PAID sessions, both carrying this deposit's product binding — which is what makes them both pass every check above the store. Exactly one may win, the other must get the provenance refusal, and the wallet must end up with one credit.

It cannot be written single-threaded: the losing view has to be taken before the winning write commits, and that is a property of the interleaving rather than of any argument a test can pass in. TestConcurrentCandidateIntentsBindExactlyOne is the intent path's twin of the session race below: two VERIFIED, unpaid candidate intents for one parked Elements deposit — a retried reconcile, two operators — and exactly one binds. The loser must be REFUSED and told it may be looking at a second payment; AdvanceDeposit keeps whichever intent bound first, so a silent "bound" for the loser would leave a real payment on the discarded intent credited to no one.

- `if _, err := h.svc.ReconcileNow(context.Background(), dep.DepositID, billing.ReconcileCandidate{PaymentInte...`: A retry of the LOSER keeps refusing — the row still names the winner.

### `parkedIntentlessDeposit`

parkedIntentlessDeposit is an Elements deposit whose intent create lost its response: the intent exists at the provider under the persisted key, the row records none, and the sweep parks it (the provider fake documents a window, so this stands in for the provider whose window does not; the operator path is the same).

### `TestConcurrentCandidateRecoveriesAcceptExactlyOne`

- `h.stripe.pay(lost)`: Both sessions are real, paid, for the right amount, and carry the deposit's binding — the first because we created it, the second because an operator can find any object in the account and a copied tag verifies.
- `<-start`: release both at once, so the pre-bind views overlap
- `loser := lostRace[0]`: The loser is REFUSED, and refused for the right reason. A silent success is the defect; so is any refusal that does not name the conflict, because an operator who is told "already credited" will close the second payment.
- `h.assertCreditedOnce(t, subject, dep.DepositID, "25.00")`: One credit, one lot, one balance — and the deposit is bound to the WINNER's session, never the loser's.

### `TestConcurrentDuplicateSettlementsOfOneSessionStillConverge`

TestConcurrentDuplicateSettlementsOfOneSessionStillConverge is the control.

The fix must refuse two DIFFERENT objects without breaking the ordinary case it resembles: the same payment arriving twice at once, which is what redelivery plus a sweep does constantly. Both callers here name the same session, so both must succeed and exactly one effect must exist.

## provider_detach_test.go

### `TestAirwallexMethodDetachPreservesPresentConsents`

Exercise the provider port against the real ledger. Adapter HTTP mapping is independently pinned by TestConsentPresenceIsDistinctFromUsability.

- `cards, err := svc.ListPaymentMethods(ctx, subject)`: The service's direct return must retain both providers, without duplicates.
- `cards, err = h.store.ListPaymentMethods(ctx, subject)`: Read the ledger directly before a list reconciliation could hide a bad event.
- `cards, err = svc.ListPaymentMethods(ctx, subject)`: A subsequent provider refresh keeps paused/pending cards present; their authoritative usability is checked again when a purchase names the card.

## provideranswers_test.go

### `TestARefundKeyInUseKeepsTheReservation`

"Another request with this key is in progress" is not a refusal: the first request may be about to refund the customer, so the credit reserved for it must not be handed back.

### `TestAnUnreadableDisputeDoesNotHideTheOthers`

One unreadable dispute in a window is reported and holds the watermark, while the readable one beside it is settled.

### `TestAProviderDetachPromotesTheNextCard`

TestAProviderDetachPromotesTheNextCard: a card removed at the provider is the default, another card is saved, and auto top-up charges the default. The next card has to take over without anybody loading the card list.

- `h.now = h.now.Add(123456789 * time.Nanosecond)`: A production clock carries nanoseconds and timestamptz keeps microseconds.

## quotereview_test.go

### `TestReviewedQuoteGuardsSavedCardAndPreservesReplay`

Real Postgres plus the local provider fake: a stale review must roll back the claim and deposit, and must never create/confirm a saved-card intent.

- `pool := h.pool(t)`: The immutable successor changes the total while leaving the principal valid.
- `recovery, err := h.svc.Quote(ctx, deposits.QuoteRequest{SubjectID: subject, Amount: "25.00", Currency: "USD...`: Lost-response recovery prices the EXISTING purchase from its original row.

## race_test.go

### `TestConcurrentSettlementCreditsOnce`

TestConcurrentSettlementCreditsOnce is the exactly-once property under real contention, rather than in the sequenced order the gate test uses.

Eight goroutines run the settlement command against ONE paid deposit simultaneously. Every one of them passes verification — they all see the same paid session — so nothing but the ledger's uniqueness stops eight credits. That is the point: the assertion is that the guarantee lives in the constraint, not in the ordering a test happened to produce.

Exactly one call must report Applied; the rest must succeed as replays. A failure here is either a double credit or a lost one, and the four witnesses in assertCreditedOnce distinguish them.

- `if got := h.deposit(t, res.DepositID); got.ProviderSettlementID != sess.BalanceTxnID {`: The balance-transaction id — which only exists once the charge settles — made it onto the row, so the late-arriving-id path in SettleDeposit is exercised rather than merely present.

### `TestConcurrentInboxDrainsCreditOnce`

TestConcurrentInboxDrainsCreditOnce is the same property one layer up: many WORKERS, not many calls.

Four drains race over a backlog of events that all mean "this deposit is paid". `SKIP LOCKED` means they take disjoint batches, so the interesting case is not two workers on one event — it is four workers on four DIFFERENT events that converge on one settlement command.

- `h.ingest(t, checkoutCompletedEvent("evt_r1", sess, false))`: Four distinct event ids, four distinct notifications of one economic fact.

### `TestSQLAndGoAgreeOnTheMonotoneRule`

TestSQLAndGoAgreeOnTheMonotoneRule pins the two implementations of one ordering against each other.

The Go predicate names the rule when it refuses; the SQL trigger is the one no code path can bypass. Keeping both is deliberate (ADR-0003 makes the same bet about the ledger identity), and the cost of two implementations is exactly this test: every ordered pair is attempted against a real row, and the database's verdict must match `billing.CanTransition`.

- `depositID := plantDeposit(t, pool, subject, from, i*len(statuses)+j)`: A fresh deposit per pair, so no pair inherits another's state. The row is planted directly rather than driven through the flow: the subject under test is the TRIGGER, and reaching every `from` state through the API would take a different provider scenario each time.

### `TestSQLRankMatchesGoRankUnderRandomWalks`

TestSQLRankMatchesGoRankUnderRandomWalks is the property half of the same agreement.

The pairwise test above cannot see an ordering bug that only appears after a SEQUENCE — a rank function that is correct pairwise but not transitive, for instance. This walks random event orders against a real row and asserts the database and the Go predicate stay in step at every step.

- `var stored string`: The stored value must match what we believe it is, or the two implementations have diverged without either refusing.

### `transitionSQL`

transitionSQL is the statement both agreement tests attempt.

It carries the CREDIT alongside a move to SUCCEEDED, and that is not the test bending to the schema — it is the schema's statement of what SUCCEEDED means. The schema makes "SUCCEEDED and uncredited" unrepresentable (`deposits_succeeded_iff_credited`), because that combination is money Stripe holds that no wallet has. So a bare status write to SUCCEEDED would now be refused by a CHECK rather than by the monotone trigger, and the two tests would be measuring the wrong refusal.

The credit planted here is the LG-9 debt-only one — credited principal equals the repaid amount, so no grant lot exists and `deposits_grant_iff_spendable` is satisfied with a NULL grant_id. That is what makes the fixture a single statement with no `credit_grants` row to create.

### `plantDeposit`

plantDeposit inserts a deposit directly in a given payment status.

It bypasses the flow deliberately: these tests are about the TRIGGER, and driving each `from` state through the real API would need a different provider scenario per state — which would test the flow, not the guard. The insert is a direct write rather than a store method precisely because no store method can create a deposit in an arbitrary status, which is itself the property under test everywhere else.

A planted SUCCEEDED row carries its credit, for the reason [transitionSQL] gives.

### `TestFeeSchedulesSeedMatchesTheGoldenSchedule`

TestFeeSchedulesSeedMatchesTheGoldenSchedule links the seeded row to the unit tests' transcription.

The golden tests in the domain package transcribe the schema's schedule rather than reading it, so that a change to both would not pass silently. This is the other half of that bargain: it proves the transcription is faithful, so the goldens are testing the schedule the service actually prices against.

- `if sc.RateNumerator != 55000 || sc.RateDenominator != 1000000 {`: 0\.055000 must arrive as an EXACT rational. A float64 scan would produce a value that is merely close, and every fee derived from it would be off by a fraction of a cent that rounding sometimes turns into a whole one.

### `TestNoFeeScheduleRefusesRatherThanDefaults`

TestNoFeeScheduleRefusesRatherThanDefaults pins the fail-closed pricing path.

A currency with no covering schedule must REFUSE. Pricing against an invented default is exactly the silent fallback the design forbids, and it would charge a customer a fee nobody ratified.

- `if pe.Status != 503 {`: 503, not 402: this is a platform-side gap, not a credit problem (AZ-31).

## redrive_test.go

The provider's idempotency key is CRASH RECOVERY WITH AN EXPIRY.

A deposit is written before Stripe is contacted, with the idempotency key it will present, so a crash between "we decided to charge" and "we charged" is recoverable: the retry presents the same key and Stripe replays its own answer. That guarantee is Stripe's, and Stripe keeps a key for 24 hours.

Past the window the key is just a string and the "retry" is an unconditional create. If the original create had actually SUCCEEDED before the crash, the re-drive makes a SECOND live session for one deposit — two chances to pay — and the deposit's session column is write-once, so a customer paying on whichever session was not recorded presents an id that disagrees with the bound one. Verification refuses and the money is taken with no credit. That is the worst outcome in the system, reached by a retry that looks like recovery.

### `crashedCreate`

crashedCreate produces the state the window governs: a durable deposit with no checkout session, because the provider call failed.

- `deps, lerr := h.store.ListNonterminalDeposits(context.Background(),`: The deposit is durable even though the provider call failed — that is the PENDING-before-provider ordering, and it is what makes any recovery possible at all.

### `TestACrashedCreateIsRedrivenInsideTheWindow`

TestACrashedCreateIsRedrivenInsideTheWindow is the recovery the persisted key exists for, and the control for the test below.

- `h.advance(time.Hour)`: well inside Stripe's 24h retention
- `h.stripe.pay(d.ProviderSessionID)`: And it settles normally afterwards, so the re-drive produced a usable session rather than merely a row update.

### `TestACrashedCreatePastTheWindowIsParked`

TestACrashedCreatePastTheWindowIsParked pins the gate.

The machine stops driving and says so, loudly, rather than making an unsafe create. The deposit stays nonterminal with its reason recorded and is listed by AGE on the ops surface, which is what "parked for operator review" means with no new state to model.

- `if !d.Nonterminal() {`: Nonterminal on purpose: the provider never said anything, so nothing may claim it did. Only an operator close ends it.
- `_, err := h.svc.Create(context.Background(), deposits.CreateRequest{`: A client retry with the same key gets the refusal too, rather than a second checkout URL — the interactive path shares the gate.
- `if _, err := h.store.CloseDepositManually(context.Background(), billing.CloseDepositCommand{`: And an operator can still resolve it, which is the whole point of parking rather than looping.

### `TestAutomaticRedriveCanBeDisabled`

TestAutomaticRedriveCanBeDisabled pins the off-position.

A deployment that would rather have a human look at every crashed create says so with a negative window. Zero cannot mean "off" for the usual reason: it is what an unset variable produces.

- `h.advance(time.Minute)`: well inside any window

## redrivebody_test.go

The persisted provider request, and the two cases it exists for.

A provider idempotency key is bound to the request BODY. Persisting the key before the first call — which this service always did — is therefore only half the mechanism: a retry that RECOMPUTES the body presents the same key with different parameters and is rejected outright. The body used to carry an `expires_at` derived from the retrying process's clock, so it always differed.

### `TestAmbiguousSuccessIsRecoveredByteIdentically`

TestAmbiguousSuccessIsRecoveredByteIdentically is the case that cannot be resolved any other way.

The provider created the session and the response was lost. The caller does not know whether it charged the customer, and both guesses are bad: give up and a paid session is abandoned; create again and there are two payable sessions for one deposit. The only correct move is to ask the same question and get the same answer, and that requires the same bytes.

- `h.stripe.setDropNextSessionResponse()`: The session IS created at the provider; the response is dropped.
- `dep := h.sessionlessDeposit(t, subject)`: The deposit is durable with no session recorded — the ambiguous state.
- `h.advance(time.Hour)`: The sweep re-drives. The body is the PERSISTED one, so the provider replays its own answer instead of rejecting the key or minting a second session.
- `h.stripe.pay(recovered.ProviderSessionID)`: And it is a usable session: the customer pays it and the deposit settles.

### `TestASecretRotationDoesNotStrandAnInFlightDeposit`

TestASecretRotationDoesNotStrandAnInFlightDeposit is the other half.

The product-binding tag is part of the request body, so rotating the minting secret changes the body for anything created afterwards. If the re-drive recomputed the tag, every deposit in flight across a rotation would present the same idempotency key with a different body and be rejected — a rotation would strand exactly the deposits that most need recovering. The persisted body makes the rotation a non-event for them.

- `const newSecret = "b3-test-deposit-binding-secret-0002"`: The operator rotates: a NEW minting secret, with the old one kept for verification. This is the supported two-step shape.
- `h.advance(time.Hour)`: The re-drive runs under the rotated service and must still succeed.
- `stored := h.stripe.sessionMetadata(recovered.ProviderSessionID)`: The tag stored at the provider is the one minted under the OLD secret, and the rotated binder still verifies it — so a later metadata-only recovery for this deposit works too.
- `oldOnly, oerr := billing.NewDepositBinder([]string{testBindingSecret})`: And the tag is the OLD one, not a re-minted one — which is what proves the body was replayed rather than rebuilt.

### `TestAParkedDepositLeavesTheSweepAndPagesOnce`

TestAParkedDepositLeavesTheSweepAndPagesOnce pins the park state.

The previous shape refused, logged and left the row in the queue, so every sweep re-made the same unsafe decision and re-fired the same page — every fifteen minutes, about a condition only a human could change. An alert that repeats forever is an alert that gets filtered, which is how the loudest failure in the system becomes invisible.

- `h.advance(48 * time.Hour)`: Past the provider's idempotency retention, so no safe automatic action remains.
- `if !parked.Nonterminal() {`: Still nonterminal: the provider said nothing, so nothing may claim it did.
- `for i := 0; i < 3; i++ {`: The sweeps do not visit it again — that is what makes the page an event.
- `listed, err := h.store.ListNonterminalDeposits(context.Background(),`: But an OPERATOR can still see it, which is the other half: parking must not mean hiding.
- `if _, err := h.store.RecordOperatorReconcile(context.Background(),`: And the operator's request is AUDITED without un-parking: un-parking to attempt a read was the defect. Every automatic park is a session-less deposit, so the read would refuse for the reason it was parked and the un-park would hand the row back to a sweep that re-parks and re-pages it — an operator action whose only effect is another alert.
- `if _, err := h.svc.ReconcileNow(context.Background(), depositID, billing.ReconcileCandidate{}); err == nil {`: With no candidate session there is nothing to look at, and the refusal says so rather than pretending to have tried.

## refundgate_test.go

The §5 B4b gate suite: eligibility, exactly-once settlement, the webhook race, convergence, claiming, and the sweep — every case against the real store and the fake provider, because what is under test is the money.

### `creditedDeposit`

creditedDeposit stands up the ordinary precondition: a deposit created, paid at the provider, and credited through the inbox — the state every refund starts from.

### `refusalConditions`

refusalConditions unwraps the LG-22 refusal's named conditions.

### `countRefundDebits`

countRefundDebits counts refund_debit effects for a DEPOSIT by joining through its orders, because the effect's source id is the ORDER (RefundDebitSource), not the deposit — the deposit can in principle have several orders over its lifetime and each effect must name the one that moved the money.

### `countReversals`

countReversals counts external-reversal effects touching a deposit, matched on the payload's deposit id because a reversal's source is the provider object.

### `TestRefundEligibilityMatrix`

TestRefundEligibilityMatrix walks every failing condition, one subtest each, asserting the refusal NAMES the condition — because the codes are the operator's vocabulary and a refusal that names the wrong rule is a support incident.

- `if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{`: Spend one dollar from the wallet: authorize then capture, which allocates against the deposit's lot — the grant is no longer whole.
- `h.stripe.nextRefundCreateStatus = "pending"`: Park the first order mid-flight: the provider answers `pending`, so the order stays PROVIDER_REQUESTED holding the reservation.
- `again, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: A second press is the FRIENDLY path: the same order returned, not a refusal and not a second reservation.
- `res := h.create(t, subject, "r8-pay", "25.00")`: This purchase repays the $10 debt first and mints a $15 lot — a deposit that repaid ANY debt is ineligible for the unused refund (plan D4). Credited inline rather than via creditedDeposit: assertCreditedOnce expects a whole grant, and this one is deliberately split.
- `_, err := h.svc.RefundDeposit(ctx, refundReq(res.DepositID))`: The charge gate fires before eligibility, and for an unpaid deposit that IS the right refusal: with no charge bound, crash recovery could never answer whether a refund happened. (B4b_deposit_credited guards the charge-bound-but-uncredited shape, which settlement makes unreachable — the same transaction binds the charge and credits.)

### `TestRefundHappyPathExactlyOnce`

TestRefundHappyPathExactlyOnce settles a refund and then replays every path that could settle it again: the operator verb, the webhook, and the sweep.

- `again, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: The operator presses again: the terminal order is returned, nothing moves.
- `h.deliver(t, chargeRefundedEvent("evt_refunded_happy", sess, false, nil))`: The provider notifies about the refund; the claim pass must recognise it as OURS — no external reversal, no second effect.
- `h.advance(time.Hour)`: And the sweep finds nothing to do.

### `TestRefundWebhookBeforeResponse`

TestRefundWebhookBeforeResponse is the race: the provider's notification lands while the order is still mid-flight (response lost), and the claim pass — not the external path — finishes it.

- `h.stripe.dropNextRefundCreateResponse = true`: The create succeeds at the provider and the response is lost: an order parked in PROVIDER_REQUESTED with no bound id.
- `h.deliver(t, chargeRefundedEvent("evt_refunded_race", sess, false, nil))`: The webhook arrives FIRST. The claim pass re-reads the charge, adopts the unclaimed refund of our amount, and settles OUR order.
- `out, err := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: The operator's retry then converges as a replay.

### `TestRefundSweepResumesLostResponse`

TestRefundSweepResumesLostResponse is the same crash resolved by the SWEEP: byte-stable re-drive, one provider create total.

- `h.stripe.dropNextRefundCreateResponse = true`: Case 1 — created, response lost: the sweep's recovery re-reads the CHARGE, finds the unclaimed succeeded refund of our amount, and ADOPTS it. No second create call at all — stronger than a byte-stable replay.

### `TestRefundSweepRetriesAFailedCreate`

TestRefundSweepRetriesAFailedCreate is the crash BEFORE the provider stored anything: the charge shows no refund, so creating again is safe, and the retry presents the SAME idempotency key with the SAME persisted bytes.

### `TestRefundAlreadyRefundedConverges`

TestRefundAlreadyRefundedConverges: the provider says charge_already_refunded (a dashboard human got there first under our amount — indistinguishable from our own lost create past retention), and the saga adopts the existing refund rather than failing or double-refunding.

- `h.stripe.refundCharge(sess.ID, "re_foreign_gross", 2500+138, "succeeded")`: A full refund already exists at the provider and nothing of ours claims it.
- `if out.Settled {`: The gross refund out there is NOT ours (wrong amount: ours is the principal only), so our order must FAIL and release its reservation — B4a's external path owns that money. What must never happen is a second provider create succeeding or a refund_debit double-booking.

### `TestRefundReservationReleasedOnFailure`

TestRefundReservationReleasedOnFailure: a terminal provider refusal fails the order and the credit is the customer's again.

- `h.stripe.forceAlreadyRefunded = true`: forceAlreadyRefunded with NO matching refund object is the terminal shape: the provider refuses to create and the charge shows nothing of ours.

### `TestExternalRefundStillReverses`

TestExternalRefundStillReverses: the claiming must not swallow a genuinely foreign refund — one issued in the dashboard while no order of ours exists.

### `TestRefundPendingThenSettles`

TestRefundPendingThenSettles: an ACH-style refund is created `pending` (no money moved yet, order in flight, credit reserved), and the sweep settles it once the provider reports success.

### `TestRefundPortMissingIs503`

TestRefundPortMissingIs503: a service over a store without the refund port answers retryable 503, never a panic and never a refusal of the refund itself.

### `depositStoreOnly`

depositStoreOnly narrows the concrete store to the B3 port, hiding the refund and dispute interfaces the same way an older deployment's store would.

### `TestNoLotRefusalCarriesTheWalletConditions`

TestNoLotRefusalCarriesTheWalletConditions pins the no-lot admission path's completeness: a deposit that never credited created no lot, and the earlier version answered from the deposit alone — a frozen, indebted wallet was told only about the missing credit. Every evaluable condition must travel, because the customer told one reason fixes it and asks again.

- `if debt := h.manufactureDebt(t, subject, "nolot", "10.00"); !debt.IsPositive() {`: Debt (R7) via a reversal, then a manual freeze hold (R6), then an UNPAID deposit: no lot, no charge bound.
- `want := []string{`: SEQUENCE, not membership: the contract orders R-conditions before B4b's.

## refundreversal_test.go

Dashboard refunds, the exposure cap, and the B3 gate relaxation (B4a).

A refund issued outside our refund flow is the other half of B4a: it takes money back like a chargeback and it means something completely different, so it shares the reversal SHAPE and almost nothing else — its own economic key, no freeze, and its own aggregate on the deposit.

### `TestADashboardRefundReversesWithoutFreezing`

TestADashboardRefundReversesWithoutFreezing is the ordinary support action: an operator refunds a customer in the Stripe dashboard.

It takes the credit back — the customer has the cash instead — and it does NOT freeze: there is nothing to adjudicate. Any debt it creates is still enforced by the debt gate, so the reversal is not consequence-free.

- `r := h.stripe.refundCharge(sess.ID, "re_b4b1", gross100Minor, "succeeded")`: A full refund of the GROSS: the customer gets back what they paid, fee included. Only the principal was ever credit, so only that is reversed.
- `if got := h.countEffects(t, "reversal", billing.ExternalRefundSource(r.ID)); got != 1 {`: The ledger effect is keyed on the REFUND OBJECT, not on the charge: several partial refunds on one charge are several movements of money.
- `if cmd := h.settlementCommand(t, "evt_b4b1"); cmd != billing.ExternalRefundCommand(sess.ChargeID) {`: And the inbox recorded the command, so an incident review can see what the event did rather than inferring it.
- `h.deliver(t, chargeRefundUpdatedEvent("evt_b4b1_updated", r))`: EXACTLY ONCE across the other notification of the same fact. Stripe sends `charge.refunded` when the refund is created and `charge.refund.updated` when it changes, and both mean "this charge was refunded outside our flow" — so both converge on the same effect rather than reversing twice.

  The redelivery of the SAME event id is absorbed by the inbox; this is the harder case, because these are two different events that both resolve to the same money.

### `TestARefundOnSpentCreditCreatesDebt`

TestARefundOnSpentCreditCreatesDebt is the same path against a wallet that has already used the money.

The revocation has nothing left to take from the deposit's own lot, so the residue becomes explicit per-source debt — the same arithmetic a chargeback uses, because the same thing is happening.

- `_, err := h.store.Authorize(context.Background(), billing.AuthorizeCommand{`: The debt gate is what refuses admission now, and it says 402 rather than the freeze's 403: funding fixes this one.

### `TestARefundThenADisputeOnOneChargeIsNotDoubleCounted`

TestARefundThenADisputeOnOneChargeIsNotDoubleCounted is the property the exposure cap exists for.

The customer is refunded and then charges back anyway — a real and not rare sequence, since a refund can arrive after the cardholder has already called their bank. The withdrawal is real both times at the provider, but only ONE of them can be taken from the customer's credit: the second has nothing left to take, and debiting it anyway would bill the customer twice for one payment.

- `d := h.stripe.openDispute(sess.ID, "du_b4b3", "needs_response", gross100Minor)`: Now the chargeback, for the same money.
- `assertAmount(t, "realized platform loss", dis.PlatformLossAmount, "105.50")`: The entire withdrawal is platform loss: we had already given the money back.

### `TestAPendingRefundIsNotReversedUntilItSettles`

TestAPendingRefundIsNotReversedUntilItSettles pins the status gate.

An ACH refund is created `pending` and can still fail. Taking the credit back at creation would take it back for money the customer has not received, and `charge.refund.updated` is the event that says it landed.

- `settled := h.stripe.refundCharge(sess.ID, "re_b4b4_settled", gross100Minor, "succeeded")`: It settles. The refund object's own event brings us back.

### `TestRefundsThatCannotBeEnumeratedAreRefused`

TestRefundsThatCannotBeEnumeratedAreRefused covers the page boundary.

A charge object carries ONE page of refunds, so the bridge pages through the refund endpoint instead — which means "I could not see all of them" is an ERROR rather than a short list. Reversing what we did see would leave the rest unaccounted for with nothing recording that anything was missing, and refusing is retryable because the next enumeration can succeed.

This is also the regression guard for reading the charge's embedded list: the fake renders that list truncated whenever more than one refund exists, so a path that went back to it would under-count here.

- `h.stripe.refundCharge(sess.ID, "re_b4b5a", 1000, "succeeded")`: Two partial refunds, so the charge's embedded list is truncated and only the enumeration can see both.
- `h.stripe.failRefundEnumeration(false)`: With the enumeration working, the same event settles on its own retry — and reverses BOTH refunds, one effect each. The clock is advanced past the inbox backoff, because a failed event is not due again immediately.

### `TestTheB3ReversalGateIsNowIdempotent`

B3's settlement refused an authoritative read reporting a refund or a dispute, terminally and with a page, and that was the honest answer while no reversal operation existed. Now one does, so re-settling a credited-then-reversed payment is a DECISION rather than an incident:

- the reversal already exists ⇒ quiet success, nothing written;
- it does not ⇒ create it through the same settlement command a webhook would have used.

The vehicle is a SECOND payment notification for the same deposit — a `payment_intent.succeeded` arriving after the `checkout.session.completed` that credited it — which is the ordinary way the gate is reached: three Stripe event types mean "this deposit was paid", they arrive minutes apart, and by the time the second one is drained the money may have gone back.

Both directions are asserted, and so is the thing that must NOT change: an amount that disagrees with the quote still pages.

- `h.stripe.refundCharge(sess.ID, "re_b4b6", gross100Minor, "succeeded")`: The refund happens at the provider and ITS webhook is lost, so the ledger knows nothing about it. The payment's second notification then arrives.
- `if state := h.inboxState(t, "evt_gate_pi"); state != "processed" {`: It SUCCEEDED — no page — and the reversal it discovered is applied.
- `if got := h.countEffects(t, "deposit_credit", depositID); got != 1 {`: The credit itself is untouched: exactly one deposit_credit, from the original settlement.
- `res, err := h.svc.Credit(context.Background(), billing.ProviderPaymentFacts{`: The exported settlement command answers the same way, and its answer NAMES the reversal — which is what makes the quiet success readable rather than merely silent. An operator who re-runs a settlement wants to know why it credited nothing.
- `before := h.wallet(t, subject)`: A SECOND pass finds the reversal already there and writes nothing. This one goes through the OPERATOR verb, which is the other caller of the same path.
- `snapshot := h.stripe.tamper(sess.ID, func(s *fakeSession) { s.AmountTotal += 100 })`: The relaxation is NARROW. A quote disagreement is still a terminal page, because nothing models "the provider charged a different amount than we quoted".

### `TestTheGateRelaxationSettlesADisputeItDiscovers`

TestTheGateRelaxationSettlesADisputeItDiscovers is the dispute half of the same relaxation.

The charge reports itself disputed and carries no dispute id — Stripe puts no dispute list on a charge — so the settlement queries the disputes and settles each one through the ordinary path. The point is that the wallet ends up in exactly the state the webhook would have produced.

- `h.stripe.openDispute(sess.ID, "du_b4b7", "needs_response", gross100Minor)`: The chargeback happens and its webhook never arrives. The payment's second notification is what brings us back to the charge.

### `TestAnOperatorCanCloseADisputeTheWebhookMissed`

TestAnOperatorCanCloseADisputeTheWebhookMissed covers the ops verb.

The provider's verdict is the only thing that can close a dispute, so the verb re-reads first: an operator closing an OPEN dispute would release the wallet's freeze and, on a "won" verdict, compensate a reversal whose money is still with the cardholder's bank.

- `if _, err := h.svc.CloseDisputeManually(context.Background(), "du_b4b8",`: While the dispute is still open, the verb refuses.
- `h.stripe.setDisputeStatus("du_b4b8", "won")`: The provider decides and the webhook is lost. Now the verb applies it.

### `TestAProviderFailureOnTheDisputeReadIsRetryable`

TestAProviderFailureOnTheDisputeReadIsRetryable pins the one refusal that must never be a verdict.

The donor's scanner marked any error — including a network timeout — permanently FAILED. A dispute whose read failed is a dispute we know nothing about, and abandoning it means a chargeback nobody accounts for.

- `h.stripe.failDisputeReads(false)`: The provider comes back and the retry settles it.

### `TestOneBlockedRefundDoesNotStarveTheRestOfTheCharge`

TestOneBlockedRefundDoesNotStarveTheRestOfTheCharge is the batch-completeness property, and it is a review finding.

A charge can carry several refunds and only some of them can be decided today. The deferral rule is per REFUND — "this refund's split between revoked credit and platform loss cannot be decided while a dispute holds the exposure it needs" — so a refund small enough to fit inside the UNDISPUTED exposure is decidable whatever is happening to a larger sibling. The first version returned on the first deferral, so whether the small refund was applied or starved for the months a chargeback can last depended on nothing but the order Stripe happened to page the two objects in.

The batch therefore runs to completion, and the event still FAILS afterwards: one refund is unfinished, so the inbox keeps the row and the verdict wakes it. Applying what can be applied and reporting the wait are not alternatives.

- `d := h.stripe.openDispute(sess.ID, "du_b4b7", "needs_response", 6000)`: A PARTIAL chargeback of 60 against the 100 credited. It leaves 40 of exposure and holds the other 60 — held, not gone, because winning it puts the credit back.
- `h.stripe.refundCharge(sess.ID, "re_b4b7_a_blocked", 5000, "succeeded") // 50, needs 50 of 40`: Two dashboard refunds on that same charge. The suffixes fix the order the service processes them in — `SucceededRefunds` sorts by (created, id) and the two are created in the same second — so the BLOCKED one is deliberately first. That is the arrangement the old code starved.
- `if state := h.inboxState(t, "evt_b4b7_refund"); state != "failed" {`: The event is unfinished, because one refund is.
- `if got := h.countEffects(t, "reversal",`: THE FINDING. The small refund is inside the undisputed exposure, so it is decidable now and is decided now.
- `if got := h.countEffects(t, "reversal",`: And the blocked one is still blocked: nothing was truncated to make progress.
- `h.advance(2 * time.Hour)`: The verdict is the only thing that can decide the rest, and it does. The advance is shorter than the deferral's six-hour retry floor, so what brings the event back is the wakeup the verdict's own transaction performed.
- `for _, want := range []struct{ id, amount string }{`: Exactly one effect each, AND for the right figure. The count alone would pass on a blocked refund that woke up and reversed for whatever exposure happened to be left rather than for the 50 it is actually worth — which is the failure this test exists to exclude, so the amount is the assertion.
- `w := h.wallet(t, subject)`: 100 credited, 60 charged back and won back, 60 refunded in two objects.

### `TestABlockedRefundStillAbortsOnAnUntrustworthySnapshot`

TestABlockedRefundStillAbortsOnAnUntrustworthySnapshot is the other half of the batch rule, and the one that keeps "continue past an error" from becoming "ignore errors".

Running the batch to completion is allowed for exactly one refusal — `refund_awaits_dispute`, a WAIT whose answer is a verdict away and which says nothing about the other refunds. Every other refusal is about the SNAPSHOT the whole batch is planned from, so continuing would apply money effects on facts we have just declined to trust. Here the provider's refund list disagrees with the charge's own `amount_refunded`, and the correct answer is that NOTHING is reversed — not "the two we could account for".

- `consistent := h.stripe.tamper(sess.ID, func(s *fakeSession) { s.AmountRefunded += 500 })`: The charge now claims more went back than its refund objects account for, which is a snapshot mid-flight or a bridge bug and is not decidable either way.
- `h.stripe.restoreSession(sess.ID, consistent)`: With the snapshot consistent again the same event settles both refunds on its own retry, which is what proves the refusal was about the snapshot and not about the refunds.

### `TestARetryAfterCompensationStillRepairsRestoredExposure`

TestARetryAfterCompensationStillRepairsRestoredExposure pins the durable gate on reconsiderRestoredExposure.

The repair runs OUTSIDE the settlement transaction, because it reads the provider and a provider read cannot happen inside one. So a transient failure there leaves the compensation durably committed and the repair undone — and the old gate (`res.Compensated`, true only on the transaction that first stamps `compensated_at`) meant the retry saw `Compensated: false` and no-opped permanently.

Nothing else picked it up either: by then the dispute is WON with `debit_settled_at` set, so it has dropped out of `ListDisputesForReread`'s candidate set and the sweep never revisits it. The customer would keep BOTH the restored wallet credit and the refunded card money, with no automatic path back.

- `d := h.stripe.openDispute(sess.ID, "du_b4e1", "needs_response", gross100Minor)`: A chargeback takes the exposure, then a dashboard refund of the whole charge lands while the dispute is open — so the refund finds nothing to reverse and waits on the verdict.
- `h.stripe.failNextChargeRead = true`: The dispute is WON. The compensation restores the exposure — and the charge read that would notice the refund fails once, exactly where a Stripe hiccup would put it.
- `if got := h.disputeRow(t, "du_b4e1"); !got.Compensated() {`: The compensation itself is durable regardless of the failed read.
- `h.advance(2 * time.Hour)`: THE REPAIR. A redelivery of the same verdict must still reverse the refund, even though this call is not the one that compensated.

## refundverdict_test.go

The B4b pre-merge verdict, in tests.

Every case here is a defect the §5 gate suite could not see, and most of them were invisible for one of two reasons worth naming, because they generalise:

1. THE PROVIDER'S IDEMPOTENCY WINDOW HID A DOUBLE CREATE. Stripe remembers a key for about 24 hours, so every test in a suite that runs in seconds gets its re-drives answered by the provider's own replay. A recovery path that would create a SECOND refund outside the window passes anyway. The fake now has an EVICT control, and the assertion is on the number of provider refund OBJECTS rather than on ledger effects — a second refund that has not settled yet writes no effect at all, so an effect count of one is consistent with two refunds on their way to a customer's bank.
2. THE HAPPY PATH BUILT ITS OWN INPUT. The persisted provider request was only ever assembled by the one caller that assembled it correctly, so no test could distinguish "the body is verified" from "the body happens to be right". Those cases call the STORE directly with a hand-built body, which is exactly what an internal caller regression would do.

BLOCKER-1 — a PENDING refund is a refund that exists

BLOCKER-2 — the persisted request is bound to the locked rows

### `refundOrderRow`

refundOrderRow reads an order back from the store, for the assertions about columns the outcome struct does not carry.

### `refundInputFor`

refundInputFor builds the provider request body the service would build, so a store-level test can present an HONEST body and then mutate exactly one field.

### `reserveCommandFor`

reserveCommandFor is the reservation the operator verb would issue.

### `TestRefundRecoveryDoesNotDuplicateAPendingCreateAfterKeyEviction`

TestRefundRecoveryDoesNotDuplicateAPendingCreateAfterKeyEviction is the blocker, reproduced.

The sequence, all of it ordinary:

```text
create a `pending` refund   → the object exists; amount_refunded is still 0
                              and the charge's SETTLED refund list is empty
lose the response           → our order is PROVIDER_REQUESTED, unbound
the key ages out            → the provider has forgotten the request
the sweep resumes           → and the old recovery saw "nothing refunded",
                              concluded the create never happened, and created
                              a second refund of the customer's money
```

The recovery now reads the COMPLETE refund list at every status, finds the refund carrying this order's own tag, and BINDS it. One provider refund object, whatever the clock has done to the idempotency record.

- `h.stripe.evictRefundIdempotencyKey(billing.RefundIdempotencyKey(orderID))`: PAST THE RETENTION WINDOW. The order is durable, the provider's memory of the request is not, and re-presenting the key is now an unconditional create.
- `if got := h.stripe.refundObjectsOnCharge(sess.ChargeID); got != 1 {`: THE assertion. Not the effect count — a second `pending` refund writes no effect at all, so an effect count of one would have passed over two refunds heading for the customer's bank.
- `h.stripe.settlePendingRefund(bound.ProviderRefundID)`: And once the provider settles it, the ordinary path finishes the order.

### `TestRefundRecoveryWithARetainedKeyStillCreatesOnce`

TestRefundRecoveryWithARetainedKeyStillCreatesOnce is the same crash INSIDE the retention window.

It is the case that used to pass for the wrong reason, kept as a test so the two are distinguishable: with the key retained a re-drive would have been answered by the provider's replay, so "one refund object" proves nothing on its own — but "one CREATE CALL" does. The recovery must resolve this from the charge without going back to the create endpoint at all.

### `TestRefundProviderReplayComparesTheStoredBody`

TestRefundProviderReplayComparesTheStoredBody exercises the fake's same-key/same-body machinery head-on, at the gateway.

The rest of the suite depends on that machinery being real: every claim about a byte-stable re-drive is a claim about what the PROVIDER does with a reused key, and a fake that replayed regardless of the body would make those claims unfalsifiable. So: the same key with the same bytes replays the same refund object, and the same key with different bytes is refused — which is exactly Stripe's behaviour and the reason the request body is persisted rather than recomputed.

- `drifted := in`: THE SAME KEY, DIFFERENT BYTES. This is the failure the persisted body exists to avoid: a recomputed request presents a key the provider remembers with parameters it never saw, and it is refused in exactly the ambiguous-success case the key exists for.

### `TestRefundRecoveryWaitsOnAnUntaggedInFlightRefund`

TestRefundRecoveryWaitsOnAnUntaggedInFlightRefund is the genuinely undecidable shape, and the one place the saga now WAITS.

A refund on our charge, for our exact amount, still in flight, carrying nothing that says whose it is. It may be this order's create with a lost response — in which case creating another refunds the customer twice — or a dashboard refund issued a second ago, in which case binding it claims money we did not move. Neither action is available, so the order keeps its reservation and the refusal is RETRYABLE: what resolves it is the provider finishing the refund, which does not depend on us.

- `h.stripe.hideRefundMetadata(true)`: No tag, no key, no settled refund: nothing left to decide with.
- `_, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: The operator presses again, which re-drives the existing order — that is how the refusal becomes observable (the sweep logs and moves on by design).
- `if avail := availableOf(t, h, subject); !avail.IsZero() {`: The reservation stands, which is the point: the credit must not be spendable while a refund of it may be on its way to the customer's bank.
- `h.stripe.settlePendingRefund("re_b4b_0001")`: The provider settles it. Now the amount and the settled status identify it without any tag at all, so the order adopts it and finishes.

### `TestReserveRefundRefusesADriftingProviderRequest`

TestReserveRefundRefusesADriftingProviderRequest calls the STORE directly with a hand-built body, which is exactly the shape an internal caller regression takes.

Until this check existed, `provider_request` was validated for two things: that it was present, and that it was JSON. So a body naming the GROSS instead of the principal, or another deposit's charge, was stored verbatim and replayed to the provider — the provider moved the amount the BODY named, the `refund_debit` moved the amount the ROW named, and each looked correct on its own until something reconciled the two, after the money had left.

The refusal has to leave NOTHING behind: no order row (the deposit must stay refundable once the caller is fixed) and no reservation (the credit is the customer's until a real refund is in flight).

- `name:   "the gross instead of the principal",`: The single most expensive field to get wrong: the gross is the number Stripe charged, so refunding it hands back the platform fee (plan D4 / LG-27) on top of the customer's credit.
- `t.Run("the command's currency drifts from the quote", func(t *testing.T) {`: THE COMMAND's own currency, not just the body's. The body is compared against the locked quote and the ROW used to be written from the caller's field, so a caller passing EUR with a USD body — the quote's currency, so the body passes — wrote a row that disagreed with its own deposit. No money moves in that state, which is why it would sit unnoticed: every later re-drive refuses the row-vs-body mismatch and the reservation is held until a human goes looking for the customer's missing credit.
- `orderID := uuid.NewString()`: The control: the same command with an HONEST body reserves. Without it every case above could be passing because the fixture cannot reserve at all.

### `TestRefundRecoveryStopsForARefundTaggedWithTheWrongAmount`

TestRefundRecoveryStopsForARefundTaggedWithTheWrongAmount is the second review's finding about the ORDER of two lines.

The classification used to filter by amount BEFORE reading the tag, so a refund carrying this order's own tag but a different figure was skipped as somebody else's — and with the charge otherwise quiet the recovery went on to create a second refund. It is the one shape where a disagreeing amount is not evidence that the refund is foreign: the tag says the provider made it from our request, so the disagreement is about OUR money and has to stop the machine rather than be looked past.

- `h.stripe.dropRefundsOnCharge(sess.ChargeID)`: Replace the fake's own tagged pending refund with one whose amount disagrees: the provider made it from our request and got the figure wrong.

### `TestRefundRecoveryPrefersASettledRefundOverAPendingOne`

TestRefundRecoveryPrefersASettledRefundOverAPendingOne pins the PRECEDENCE between the two rules that both apply when the charge carries more than one candidate.

A settled refund of our amount resolves the order now; a pending one only says "wait". Getting the order wrong the other way round would hold the reservation while a movement of exactly our money had demonstrably already happened — and because B4a defers while any order on the deposit holds a reservation, it would also stop that movement from ever being reconciled. Waiting is only safe when waiting can end.

(The sibling case — TWO settled candidates plus a pending one — is handled by the same ordering and is currently unreachable: refunds are full-only, so two refunds of the whole principal cannot fit on one charge and the snapshot check refuses the arithmetic before the classification sees it. The branch exists because that stops being true the moment partial refunds land.)

- `h.stripe.hideRefundMetadata(true)`: With the tag hidden, the charge carries an untagged PENDING refund of our amount (our own lost create) and — planted beside it — a SETTLED one. Blocking on the pending one would strand a movement that has already happened.

### `TestReserveRefundRefusesAForeignProviderReason`

TestReserveRefundRefusesAForeignProviderReason pins the field whose damage is not financial.

`fraudulent` makes the provider add the card to its block lists — a decision about a PERSON rather than about a payment — and this service never sends it. The reason rides in the request body and is therefore bound to the idempotency key, but nothing compared it: a caller could persist it with a correct amount, a correct charge and a correct key, the refund would be right to the cent, and a customer would quietly be unable to pay with that card again.

## refundverdictops_test.go

The B4b verdict's MAJOR findings and its minors, against a real database.

Split from refundverdict_test.go, which holds the two BLOCKERS and the shared helpers (refundOrderRow, refundInputFor, reserveCommandFor, availableOf). The seam is what the case is ABOUT: a blocker is a path that moves a customer's money twice, and everything here is a path that records, refuses or reports the wrong thing about money that moved exactly once. Both halves matter and they fail differently — the first as a balance, the second as a support answer nobody can act on.

MAJOR-4 — PENDING → FAILED, which the schema used to forbid

MAJOR-1 — the operator verb is audited before it reads

MAJOR-2 — the no-charge refusal joins the locked admission

MAJOR-3 — provenance, band, money and status

### `TestCancelARefundReservationStraightFromPending`

TestCancelARefundReservationStraightFromPending is the regression regression at the STORE level.

the schema's `refund_orders_requested_stamp` was a biconditional — `(state = 'PENDING') = (requested_at IS NULL)` — whose second half claims every non-PENDING order carries a `requested_at`. An order cancelled before the provider was ever contacted has none, so the UPDATE violated the CHECK, the whole transaction rolled back, and the reservation the cancel exists to RELEASE was the thing the constraint kept. The customer's credit stayed unspendable and the only evidence was a constraint name in a log.

- `out, rerr := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: And the deposit is refundable again, because only a FAILED order leaves the active set.

### `TestTheOperatorRefundVerbAuditsEveryAttempt`

TestTheOperatorRefundVerbAuditsEveryAttempt pins the audit as the FIRST thing the verb does.

On this verb the refused attempts are the interesting ones — an admin trying to refund a purchase whose credit was spent, or one whose deposit has no charge bound — and an audit written after the decision records only the attempts that got far enough to succeed. That leaves the ops-audit trail describing a clean history of a verb somebody had been pressing all afternoon.

- `if _, err := h.store.Authorize(ctx, billing.AuthorizeCommand{`: Spend a dollar, which fails R2 for good.
- `if detail := h.auditDetail(t, "deposit_refund", dep.DepositID); !strings.Contains(detail, "10.00") {`: The figure the admin TYPED is what the row has to carry: it is refused a moment later and this is the only place it survives.

### `TestNoChargeIsRefusedByTheLockedAdmission`

TestNoChargeIsRefusedByTheLockedAdmission pins where the refusal comes FROM.

It used to be an application-layer short-circuit in front of the reservation, so it was the one refund condition that could never be reported beside another. The domain test covers accumulation (there is no way to null a bound charge on a credited deposit — the guard makes `stripe_charge_id` write-once, which is correct); this covers the path: the request is assembled, the reservation evaluates it under the wallet lock, and NOTHING is inserted or sent.

- `orders, oerr := h.store.RefundOrdersForDeposit(ctx, res.DepositID)`: ASSEMBLED, never sent. No order row, no provider call.

### `TestRefundVerificationRefusesABadProviderAnswer`

TestRefundVerificationRefusesABadProviderAnswer walks the four answers that must never reach a `refund_debit`.

Two of them were UNREACHABLE refusals before this change, because both guards read `if res.ChargeID != "" && …` — a check that switches itself off in exactly the response shape it cannot otherwise vouch for. An unexpanded charge therefore skipped the provenance comparison AND the band comparison, and the order settled on an object nothing had tied to our payment.

- `cases := []struct {`: `resolvable` is what the SWEEP can do afterwards, and the split is the point.

  A refusal about the SHAPE of the answer (no charge expanded, a band the response mis-stated) is recoverable: the order stays in flight and the charge re-read — the authority the refused answer was not — resolves it. A refusal about the MONEY is not: the provider made that refund from our own request and it disagrees with the order about the figure or the currency, so no further reading changes the answer and a human reconciles it. Asserting "terminal" for all four would have been wrong in the direction that matters, and asserting nothing would leave the stranded-reservation branch untested.
- `if refundOrderRow(t, h, out.Order.RefundOrderID).State.Terminal() {`: The order keeps its reservation: we do not know what happened at the provider, and releasing on "we do not know" is how a refund that landed leaves the credit spendable too.
- `_, again := h.svc.RefundDeposit(ctx, refundReq(dep.DepositID))`: It stays visible instead: the reservation is still held, so the order is on the in-flight gauges with an age, which is the signal that reaches a human. And pressing the verb again PAGES rather than pretending.

### `TestSettleRefundRefusesANonSucceededStatus`

TestSettleRefundRefusesANonSucceededStatus pins the store's own guard.

Only `succeeded` means the money has left. A `refund_debit` written for a refund still in flight cannot be taken back if that refund then fails — the customer would keep the credit AND the money — so the verb refuses rather than trusting its caller to have mapped the status correctly. The schema's CHECK is the third copy, for a writer that takes neither path.

- `applied, aerr := h.store.SettleRefund(ctx, billing.SettleRefundCommand{`: The control: the same call with the provider's own `succeeded` applies, so the refusals above are about the status and not about the fixture.

### `TestABoundRereadPersistsTheNewestProviderStatus`

TestABoundRereadPersistsTheNewestProviderStatus covers two of the minors at once, because they happen in the same transaction.

The STATUS: a bound order used to keep whatever status the create returned, forever. A refund created `pending` that later failed left a row still reading `pending`, and `provider_refund_status` is precisely the column an operator compares against the provider's dashboard. The re-read now re-binds the same id with the fresh status before acting on it.

The AUDIT ACTION: the sweep wrote `refund_sweep_settled` for both outcomes, so the trail asserted a settlement over an order whose reservation had just been released. A machine that failed an order says so.

### `TestTheRefundOrderTagRidesTheProviderRequest`

TestTheRefundOrderTagRidesTheProviderRequest pins the metadata contract the recovery now depends on: the value we put in the create is the value a later read finds. A gateway that stopped sending it, or a bridge that stopped reading it back, would silently return the recovery to guessing from amounts alone.

- `charge, cerr := h.gw.ReadCharge(ctx, dep.ProviderChargeID)`: And through the CHARGE enumeration, which is the read the recovery actually performs — a different endpoint, a different projection.
- `if res.Livemode != h.gw.Livemode() {`: The band travels too, and it is now never the zero value — the verifier compares it unconditionally, so a default-false would read as test mode on a live refund.

## selfserve_test.go

The P2 gate suite: intent-anchored deposits, saved cards, auto top-up, the fee tier and the activation verb. DB-backed like the B3 suite, for the same reason — exactly-once is a UNIQUE constraint and a fake store would have to reimplement it.

### `harness.createElements`

createElements starts an in-page purchase.

### `harness.saveCard`

saveCard runs the whole save-a-card path: setup intent, browser confirmation at the fake, webhook, drain. It returns the local row.

### `TestElementsDepositCreditsExactlyOnce`

TestElementsDepositCreditsExactlyOnce is the B3 gate for an intent-anchored deposit: created in-page, paid at the provider, notified twice, swept, and credited exactly once — with the receipt facts stamped from the charge.

- `if got := h.stripe.customerEmail(dep.ProviderCustomerID); got != "dev@example.test" {`: The customer carries the principal's email.
- `again := h.createElements(t, subject, "el-1", "25.00", nil)`: A replay with the same key returns the same intent, 200-shaped.

### `TestAbandonedIntentIsCancelledAtTheProvider`

TestAbandonedIntentIsCancelledAtTheProvider pins the Elements analogue of a session expiring: past the TTL the sweep cancels the intent at Stripe and records the provider's word, never a local guess.

### `TestSavedCardsFollowTheProvider`

TestSavedCardsFollowTheProvider: setup intent -> webhook -> row (first card default); detaching the default promotes the next; the last card cannot leave while auto top-up is on; a replayed setup intent is the same intent.

- `res, err := h.svc.DetachPaymentMethod(ctx, subject, first.PaymentMethodID)`: Detach the default: the other card is promoted, at the provider too.
- `other := h.subject(t, 0x2004)`: A foreign card is a 404, never a 403.
- `if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{`: Auto top-up on, one card left: the detach is refused 409 and the provider is never asked.
- `h.deliver(t, paymentMethodDetachedEvent("evt_pm_det", second.ProviderPaymentMethodID))`: A detach the provider announces is recorded, and the policy loses its card.

### `TestAutoTopupChargesOnceAcrossReplicas`

TestAutoTopupChargesOnceAcrossReplicas: two job replicas run the same pass and exactly one deposit is created and credited; a declined card disables the policy at N failures; frozen and indebted wallets are skipped.

- `replica := h.serviceWith(t, func(*deposits.Config) {})`: Two replicas, one store, one bucket.
- `res, _ := h.svc.RunAutoTopup(ctx, 30*time.Second)`: Above the threshold now: nothing to do.
- `declined := h.subject(t, 0x2011)`: A declining card: two passes in two buckets, then disabled.
- `frozen := h.subject(t, 0x2012)`: Frozen and indebted wallets are never candidates.

### `TestAutoTopupRefusesEnablingWithoutACard`

- `h.saveCard(t, subject, "si-x", "visa", "4242")`: And an amount outside the schedule is the purchase's refusal.
- `for _, raw := range []string{"0", "0.00"} {`: A ZERO THRESHOLD IS A RULE THAT CAN NEVER FIRE: the claim compares `greatest(0, available) < threshold`, and the left side is never below zero. Enabling at "0" used to answer Enabled=true with a safety net that did not exist. Refused as invalid_request (422), like a negative one.
- `}`: The same figure is still accepted while DISABLING (TestAutoTopupCanAlwaysBeDisabled).

### `TestFeeTierPrefersThePersonalSchedule`

TestFeeTierPrefersThePersonalSchedule: a personal subject is priced against the personal tier when one exists and against `any` otherwise; an organization never sees the personal tier.

- `fs, err := h.store.ActiveFeeSchedule(ctx, "USD", h.now, true)`: Before the tier row exists both price against the launch schedule.
- `p := h.create(t, personal, "tier-p", "100.00")`: And the purchase itself quotes the tier: 3% of $100 = $3.00 vs 5.5% = $5.50.
- `` if _, err := pool.Exec(ctx, ` ``: A second open personal schedule is refused by the (currency, tier) index.

### `TestActivationVerbEnforcesTheTwoPhaseRule`

TestActivationVerbEnforcesTheTwoPhaseRule: ENFORCED only from a past-effective ENFORCING or with force; every change writes an audit row with the PRINCIPAL's actor.

- `other := h.subject(t, 0x2041)`: Force skips the rule.
- `if _, err := h.store.SetActivation(ctx, billing.SetActivationCommand{`: And the row refuses an unattributed change.
- `third := h.subject(t, 0x2042)`: An ENFORCING with no effective_at means "effective now", so ENFORCED is reachable through the two-phase rule. It used to store NULL, and the rule then refused ENFORCED forever short of `force`.

### `TestSavedCardPurchaseSettlesInTheCreateCall`

TestSavedCardPurchaseSettlesInTheCreateCall: an Elements purchase against a saved card is confirmed in the create, credited immediately, and a decline is a FAILED deposit with the provider's code — not an HTTP error.

- `other := h.subject(t, 0x2051)`: A foreign saved card is 404 and never reaches the provider.
- `_, err = h.svc.Create(ctx, deposits.CreateRequest{`: Checkout mode refuses the elements-only fields.
- `noKey := h.serviceWith(t, func(c *deposits.Config) {`: Elements without a publishable key is 503.

### `TestAListBeforeTheWebhookStillLeavesADefault`

TestAListBeforeTheWebhookStillLeavesADefault pins the ordering the web app actually produces. After confirming a setup intent the browser polls the card list, so a RECONCILE usually reaches the row before `setup_intent.succeeded` drains. The reconcile used to insert without the promote-if-first rule, and the later webhook's upsert only refreshes the display columns — so the wallet ended up holding a card and no default, and auto top-up then refuses to enable forever. The list is not an observer here: it creates the row.

- `cards, err := h.svc.ListPaymentMethods(ctx, subject)`: The browser's poll, BEFORE the webhook is drained.
- `h.deliver(t, setupIntentSucceededEvent("evt_si-race", h.stripe.setupByID[si.SetupIntentID]))`: The webhook then arrives and must not disturb the choice.

### `TestAReconcileOnlyDetachesCardsItKnewAbout`

TestAReconcileOnlyDetachesCardsItKnewAbout pins the store rule that closes the list/webhook race. The provider's list is read outside the wallet lock, so a card the webhook attaches while the list is in flight is absent from the list without having been removed. Only rows attached BEFORE the list was taken (the caller's snapshot) may be detached; a newer row is left for the next read — because detached_at is write-once, and a wrong detach here would hide a card the provider still holds forever.

- `cards, err := h.store.ReconcilePaymentMethods(ctx, subject, billing.ProviderStripe, nil, nil, h.now)`: A provider list taken before the card existed, with an equally empty snapshot: the reconcile has no business touching the card.
- `cards, err = h.store.ReconcilePaymentMethods(ctx, subject, billing.ProviderStripe, nil, []string{card.Provi...`: A list that knew the card and no longer holds it is the genuine removal.

### `TestAFailedProviderDetachLeavesTheCardAttached`

TestAFailedProviderDetachLeavesTheCardAttached: the provider is asked inside the wallet transaction, so an outage there rolls the projection back instead of leaving a row that says detached for a card the provider still holds — which detached_at's write-once guard would otherwise have made permanent.

- `res, err := h.svc.DetachPaymentMethod(ctx, subject, first.PaymentMethodID)`: The retry goes through, at both the provider and the projection.

### `TestAutoTopupCanAlwaysBeDisabled`

TestAutoTopupCanAlwaysBeDisabled pins the asymmetry between arming and disarming. The amount is a purchase instruction only while the feature is ON, so it is quoted against the fee schedule only then. A form that disables by sending the settings object back with zeroed figures — the ordinary shape of a settings PUT — must not be refused "amount must be positive", because that leaves the customer with no way to switch the feature off at all.

- `got, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{`: Zeroed figures, the way a settings form round-trips them.
- `if got.Threshold.String() != armed.Threshold.String() || got.Amount.String() != armed.Amount.String() {`: AND THE RULE SURVIVES THE SWITCH. The zeroed figures are the form's way of saying "nothing to validate", not an instruction to forget the customer's threshold and amount; a disable-then-enable must find them where they were.
- `if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{`: An amount BELOW the schedule minimum is still refused while enabling.

### `TestSavedCardPurchaseAcceptsEitherCardIdentifier`

TestSavedCardPurchaseAcceptsEitherCardIdentifier pins the fix for a 404 on a card that plainly existed.

Every customer-facing route addresses a saved card by OUR payment_method_id: the list publishes it, set-default and detach take it in the path. So that is what a browser sends when buying with a saved card. The purchase path compared it against the PROVIDER's pm_… id instead and answered "no payment method \<uuid> exists" — while the row sat there, attached and default. The auto top-up job passes the provider id, so both spaces are legitimate; they are disjoint, so both must resolve, and the provider must always be handed its own.

- `pi := h.stripe.intentsByID[res.PaymentIntentID]`: Whichever identifier came in, the provider was handed ITS id.
- `other := h.subject(t, 0x200C)`: A card this subject does not hold is still a 404, by either spelling.

### `TestAnAutoTopupThatStoppedQualifyingIsRefusedAtTheClaim`

TestAnAutoTopupThatStoppedQualifyingIsRefusedAtTheClaim — the job's candidate query reads the policy with no lock and the charge follows a provider call, so a customer who switched auto top-up off between the scan and the charge used to be billed for that cycle. The purchase claim re-checks eligibility under the wallet lock: an unattended charge for a wallet whose policy is off, frozen or in debt is refused before the provider is asked.

- `if _, err := h.svc.SetAutoTopup(ctx, deposits.SetAutoTopupRequest{`: The job selected this wallet a moment ago; the customer then switched off.
- `if _, err := h.svc.Create(ctx, deposits.CreateRequest{`: The same figures as a customer's OWN purchase are unaffected by the rule.

## settlerace_test.go

The direction the monotone rank exists to PERMIT.

Ranking SUCCEEDED above FAILED and CANCELLED is what lets a payment that failed and then settled be recorded. The ranks alone do not make it work: the failure columns have to be cleared in the same statement, because `deposits_failure_reason` only permits a failure code alongside a FAILED or CANCELLED status. Without the clear, the settlement transaction aborts on a CHECK violation — the customer's money is taken and no credit is issued, which is the worst outcome in the system and one no retry recovers, because the payload never changes.

### `TestAsyncSettlementAfterAFailureStillCredits`

TestAsyncSettlementAfterAFailureStillCredits is the realistic shape: the customer's card is declined, they retry, the retry settles.

- `if settled.FailureCode != "" || settled.FailureMessage != "" {`: The stale decline code must be GONE: a settled payment displaying "card_declined" to the customer who just paid is a support ticket, and the CHECK would have refused the credit outright.

### `TestCancelledThenSettledStillCredits`

TestCancelledThenSettledStillCredits is the same hazard on the other negative terminal — `payment_intent.canceled` stamps a cancellation reason.

### `TestSucceededIsReachableOnlyThroughTheSettlementCommand`

TestSucceededIsReachableOnlyThroughTheSettlementCommand pins the ONE place where the four orthogonal aggregates are deliberately coupled.

The monotone rank permits FAILED -> SUCCEEDED, and it must. What it must not permit is reaching SUCCEEDED as a bare STATUS write, because "the provider paid and no wallet was credited" is not a disagreement between two truths — it is money Stripe holds that nobody has. The schema makes the pair unrepresentable, and the store refuses the target at the boundary so the caller gets the rule rather than a CHECK violation from three frames deeper.

- `` _, derr := h.pool(t).Exec(context.Background(), ` ``: The DATABASE refuses it too, independently of the Go guard — otherwise the boundary check is the only thing standing between a repair script and a stranded payment.

  The failure columns are cleared in the same statement on purpose: leaving them would trip `deposits_failure_reason` first, and this assertion is about the NEW constraint rather than about which of two guards happens to fire earlier.
- `paid := h.stripe.pay(res.SessionID)`: And the legitimate route still works, still clears the stale decline code, and still refuses a regression afterwards.

### `TestCreditedPrincipalIsTheQuoteOrNothing`

TestCreditedPrincipalIsTheQuoteOrNothing pins the all-or-nothing credit.

A deposit is one indivisible purchase, so a partial credit is not a smaller version of a real state — it is a wallet that disagrees with what the customer bought, and every LG invariant would still report it balanced. The settlement command cannot produce one (it reads the principal from the deposit's own quote), which is exactly why the guard belongs in the database: the paths that could produce one are the ones no Go test will ever cover.

- `_, err := h.pool(t).Exec(context.Background(),`: A "correction" to a smaller credit. Refused by the write-once rule first, which is the stronger of the two guards.
- `other := h.create(t, subject, "op-partial-2", "25.00")`: And on a FRESH deposit — where the write-once rule does not apply, because nothing was credited yet — the all-or-nothing CHECK is what refuses.

### `TestProviderIdsAreWriteOnce`

TestProviderIdsAreWriteOnce pins all FIVE of them.

the schema protected the session, the intent and the charge and left the balance transaction and the customer rebindable. Those two are what a finance reconciliation joins on — the balance transaction ties our figure to Stripe's payout ledger, the customer is who Stripe thinks paid — so a rebind re-points a settled deposit at another payment's money trail and breaks the join used to prove the books.

- `h.advance(time.Hour)`: Settled through the SWEEP rather than the webhook, because only the authoritative read expands `payment_intent.latest_charge.balance_transaction` — a `checkout.session.completed` payload carries neither. That asymmetry is the reason the duplicate-settlement branch stamps late-arriving ids at all.
- `if d.ProviderChargeID == "" || d.ProviderSettlementID == "" || d.ProviderCustomerID == "" {`: The ids the settlement bound are all present, so the test above is not passing merely because the columns were NULL.

### `TestFeeScheduleRetirementIsFinalAndWindowsDoNotOverlap`

TestFeeScheduleRetirementIsFinalAndWindowsDoNotOverlap pins LG-27's two remaining holes.

the schema said "only effective_to may be stamped" and then permitted every rewrite of it, and it enforced only "at most one OPEN-ENDED schedule per currency" — so two finite windows could cover the same instant and the applicable fee would be decided by a query's ORDER BY. A fee nobody ratified is the same defect whether it comes from a bad rate or from a tie-break.

- `` _, err := pool.Exec(ctx, ` ``: An overlapping successor for the seeded USD schedule (epoch → NULL) is refused. Note this is refused by the OVERLAP trigger, not by the one-open-schedule index: the successor has a finite window.
- `if _, err := pool.Exec(ctx,`: Retiring the seeded schedule and inserting an abutting successor is the SUPPORTED shape: [epoch, T) then [T, ∞).
- `for _, stmt := range []string{`: A retirement is FINAL. Un-retiring would re-open a window the successor already covers, and moving it would re-rate the boundary retroactively.

## sweepterminal_test.go

### `TestSweepTerminatesAnExpiredSessionWithoutAWebhook`

TestSweepTerminatesAnExpiredSessionWithoutAWebhook is the other half of "reconcile-until-terminal", and the half that is easy to leave out.

The sweep reaching every nonterminal deposit is worth nothing if it cannot CONCLUDE anything. An abandoned checkout — the single most common non-success outcome — expires at Stripe, and if the only thing that can record that is the `checkout.session.expired` webhook then a missed or unconfigured event type leaves the deposit nonterminal forever: swept every fifteen minutes, listed as stuck, alerting on age, and never resolvable except by an operator closing it by hand.

So the provider read has to carry enough of the provider's own vocabulary for the sweep to reach a terminal verdict on its own.

- `h.stripe.expire(res.SessionID)`: The customer walks away and Stripe expires the session. No webhook is delivered at all — that is the scenario.
- `if again := h.sweep(t, deposits.ScanFull); again.Visited != 0 {`: And a second sweep no longer sees it, so the queue actually drains.

### `TestSweepDoesNotTerminateAStillOpenSession`

TestSweepDoesNotTerminateAStillOpenSession is the guard on the fix above.

The conservative direction matters more than the terminating one: guessing a terminal state for a session that is merely still open would abandon a payment the customer is about to complete, and nothing downstream can repair that.

- `sess := h.stripe.pay(res.SessionID)`: And it still settles normally afterwards, so staying nonterminal was not a dead end.

### `TestSweepCreditsAnExpiredButPaidSession`

TestSweepCreditsAnExpiredButPaidSession pins the ordering inside the mapping.

A session can be `expired` with `payment_status = paid`: an asynchronous method settles after the window closes. `payment_status` must be consulted FIRST, or the sweep would mark a paid deposit CANCELLED and never credit it.

- `h.stripe.expireKeepingPayment(res.SessionID)`: and the window closes

## workercycle_test.go

The operability suite for the background loops (E4, E5).

It is an IN-PACKAGE test, unlike the rest of the deposit suite, and that is deliberate rather than convenient. What is under test here is the wrapper every loop runs inside and the choice of where a gauge's number comes from — neither is reachable through the exported surface, and both are exactly the kind of plumbing that "passes" while being wired to the wrong source. The money paths stay in the DB-backed `deposits_test` suite next door, where a real UNIQUE constraint is doing the work.

Every fake here embeds its port as a nil interface, the pattern the HTTP suite's `listStore` uses: the methods a test does not name panic with a nil dereference instead of silently answering zero, so a fake is a specification of what the code under test is allowed to touch.

E3 — a panicking pass must not take the process with it

E4 — one failing query must not take four signals with it

E5 — the oldest-deposit gauge must not exclude the oldest deposits

### `fakeLease`

fakeLease runs the pass without a database. `held` makes it answer "the lease is somebody else's", which is the branch that never incremented its counter.

### `fakeLease.Guarded`

- `defer func() { l.releases++ }()`: The real Guarded releases the lease from a deferred call, so a panic in the pass unwinds THROUGH it and the lease is freed anyway. Mirrored here, because the recover's PLACEMENT — outside this call, not inside the pass — is what makes that true, and a fake that returned before the defer would let a wrong placement pass.

### `sweepStore`

sweepStore is the deposit store the four passes read.

### `sweepStore.ReadDisputeDiscoveryWatermark`

The discovery pass's ports: a watermark the store keeps in memory, and a provider that declares DisputeListingByTime and can be made to fail its listing.

### `cycleFixture.withDiscovery`

withDiscovery swaps the fixture's registry for one that also holds a provider the discovery pass runs for. The pass needs the dispute port too.

- `f.store.watermarks = map[billing.ProviderName]billing.DisputeDiscoveryWatermark{`: A watermark two hours behind the clock, so the pass has a window to list: a FIRST pass initialises the watermark at the clock and lists nothing.

### `fakeDisputes`

fakeDisputes and fakeRefunds cover the two gauge-publishing riders.

### `fakeDisputes.ListDisputesForReread`

ListDisputesForReread answers "nothing is due". The re-read pass is not what these tests are about — the GAUGES it publishes afterwards are, because those are the signals the early return used to strand.

### `refusingProvider`

refusingProvider answers every read with a transient failure.

The sweep's per-deposit visit is not what these tests are about, but a page row only reaches the age arithmetic if the pass actually visits it — so the visit has to happen and has to end somewhere harmless. A provider that refuses ends it in `recordReconcileFailure`, which touches one store method and moves no money.

### `refusingRegistry`

refusingRegistry is the one-member registry the fixture's service holds.

### `metricValue`

metricValue reads one collector's current value.

Hand-rolled rather than `prometheus/testutil`, which would add a module to go.mod for one function. `Write` is the same interface the /metrics handler uses, so this reads exactly what an operator would scrape.

### `TestACyclePanicIsContainedCountedAndTheLoopKeepsTicking`

The loops run in their own goroutines inside the process that also serves billing's HTTP surface, and an unrecovered panic in a goroutine cannot be recovered by anyone else: it kills the program. One malformed deposit row therefore stopped the inbox drain, both sweeps and the auto top-up job — every moving part of the money machinery — and the only evidence was a restart.

The test asserts all three properties the fix has to have: the panic does not escape, the loop runs again afterwards, and the panic is COUNTED by job. The last one is what separates the fix from a bare recover(): a loop that panics every tick is a total outage of the deposit machinery wearing the costume of a healthy process.

- `if calls < wanted {`: AT LEAST `wanted`, NOT EXACTLY. The callback cancels from inside the third panic, and `loop`'s select then has both `ctx.Done()` and an already-fired 1ms ticker ready — Go picks between ready cases at random, so a fourth pass before the loop notices cancellation is lawful. Demanding exactly three asserts the scheduler's choice rather than the property, which is the definition of a flaky test.

  The property is: a panicking pass does not stop the loop, and every panic is counted. Pinning the counter to `calls` rather than to a constant is what keeps that second half exact — a swallowed panic still fails here.
- `if got := panicCount(t, f.metrics, jobInboxDrain); got != 0 {`: Labelled by job, so "which loop is crash-looping" is answerable. A sibling's series must not have moved.
- `if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != 0 {`: A panicking cycle is not a successful one.

### `TestAPanicLeavesTheLeaseReleasable`

TestAPanicLeavesTheLeaseReleasable pins where the recover sits.

It has to be OUTSIDE the Guarded call: the panic then unwinds through it, its deferred release runs, and the lease is freed as though the pass had merely failed. Recovering inside the pass would also work for a panicking pass, but not for a panic raised by the lease code itself — and the lease is held for its full `atMostFor` if nothing releases it, which on the full sweep is half an hour of no deposit reconciliation at all.

- `f.worker.runCycle(context.Background(), f.spec(jobDepositScanFull),`: And the next cycle can take it again.

### `TestALeaseHeldElsewhereIncrementsSkippedLock`

TestALeaseHeldElsewhereIncrementsSkippedLock closes the documented-but-dead label.

`reconcile_sweeps_total{outcome="skipped_lock"}` has been documented since B3 as the way to tell a sweep that never wins its lease from a healthy one, and nothing ever incremented it. Lock contention is real information — normal on N replicas, and a stuck lease when it is the only outcome a job records — so the branch increments rather than the documentation shrinking.

- `if got := lastSuccess(t, f.metrics, jobDepositScanFull); got != 0 {`: Losing the lease is not a success: the work did not happen here.

### `TestAFailedDepositQueryStillRunsTheOtherPasses`

The full sweep used to return at the first error, and the deposit sweep is first. A broken deposit query therefore skipped the inbox, dispute, freeze and refund passes — and each of those publishes a GAUGE. An unwritten gauge keeps its last value, so the dashboard went on reporting the last healthy numbers for four subsystems while none of them had run, and every alert stayed green during exactly the incident they exist for.

- `f.store.gauges = billing.DepositGaugeSnapshot{`: The deposit figures come from a DIFFERENT query than the page, so a broken page does not make them unknown.
- `f.svc.markJobSuccess(jobDepositSweep)`: An earlier healthy pass, so the assertion below is "the stale value was KEPT" rather than "the series is empty" — a reset to zero would page for a different reason and hide this one.
- `if got := gaugeOf(t, f.metrics.StuckInboxEvents); got != 1 {`: The four signals the early return used to strand.
- `if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 5 {`: And its own gauges, which the failing pass used to strand along with the others: they are published from an aggregate the page's failure does not touch, and they go out BEFORE the error is returned.
- `if got := lastSuccess(t, f.metrics, jobDepositSweep); got != before {`: The liveness stamps: three advanced, the failed one did not.

### `TestEveryPassErrorIsCollected`

TestEveryPassErrorIsCollected pins the "all of them" half of E4.

First-wins is not enough. "The deposit query failed" and "the deposit query AND the dispute re-read AND the refund resume failed" are a bad row and a database that is gone, they need different responses, and a joined error is the only place that difference survives — the gauges cannot carry it, because the passes that failed are exactly the ones that published nothing.

### `TestAFailedDiscoveryPassIsIsolatedAndUnstamped`

TestAFailedDiscoveryPassIsIsolatedAndUnstamped: the provider's listing fails, the other passes still run and stamp, the discovery job does not, and its failure is in the joined error.

### `TestACleanSweepStampsEveryPass`

TestACleanSweepStampsEveryPass is the other side of the staleness signal: the timestamps have to MOVE on a healthy run, or the alert is a permanent page.

- `f.worker.runCycle(context.Background(), f.spec(jobDepositScanFull), f.worker.fullSweepOnce)`: And the loop-level stamp, which says the whole cycle came back clean.

### `depositOnPage`

depositOnPage builds a nonterminal deposit the sweep will visit.

### `TestTheAgeGaugeComesFromTheAggregateNotThePage`

The sweep walks a LIMITed page ordered by backoff deadline. A per-deposit exponential backoff makes "oldest" and "next due" OPPOSED orderings — the oldest deposit has failed the most times, so it carries the largest deadline and sorts last — so under a backlog the oldest rows are precisely the ones the page does not contain. A gauge computed from the page therefore reports the age of the NEWEST nonterminal deposits, and reports it as the oldest: the age signal systematically misses the rows it exists to find, and it does so at the moment the backlog makes it matter.

- `f.store.page = []billing.Deposit{`: The page: three young deposits, which is all the LIMIT had room for.
- `oldest := 11 * 24 * time.Hour`: The truth: nine nonterminal deposits, and the oldest — eleven days of a customer's payment going nowhere — is off the page.

### `TestTheShortScanPublishesNoGauges`

TestTheShortScanPublishesNoGauges pins the one thing that must NOT change: the responsive pass sees a filtered subset, so its figures would be a fraction of the truth, and a gauge that alternates between the real number and a fraction of it is worse than no gauge.

### `TestParkedDepositsAppearOnTheirOwnGauges`

TestParkedDepositsAppearOnTheirOwnGauges is the second half of E5.

Parking takes a deposit out of every automatic sweep, which is right: an alert that fires every fifteen minutes about a condition only a person can change is an alert that gets filtered. But it also took the deposit out of every GAUGE, so the one deposit guaranteed to need a human was the one nothing counted — invisible to the count, to the age gauge and to every alert built on them.

- `if got := gaugeOf(t, f.metrics.NonterminalDeposits); got != 0 {`: The two sets partition the unfinished deposits: a parked row must not also be counted as nonterminal, or the machine looks like it is still working on something it has given up on.

### `TestAFailedAggregateLeavesTheGaugesAloneAndFailsThePass`

TestAFailedAggregateLeavesTheGaugesAloneAndFailsThePass keeps the fix from introducing the defect core had.

A failed count must not publish zero. Zeroes on these gauges silently resolve every "money is outstanding" alert, which is the most dangerous thing a monitoring path can do: it is indistinguishable from the problem being fixed. So the gauges keep their last values, the error travels back, and the pass records no success — which is what the timestamp beside them is for.

### `TestAStoreWithoutTheAggregatePortFallsBackToThePage`

TestAStoreWithoutTheAggregatePortFallsBackToThePage pins the optional port's off-position. A store that predates the aggregate keeps the old behaviour rather than crashing or publishing nothing — wrong-but-unchanged, which is what an optional port has to mean when the thing it feeds is an alert.

### `gaugelessStore`

gaugelessStore hides the aggregate port from the fake without hiding the rest.

It wraps rather than embeds `*sweepStore` as an interface value, because a struct that embedded the concrete fake would inherit its DepositGauges method and satisfy the very port the test needs it not to satisfy.

### `gaugelessStore.`

The embedded nil answers every method the sweep does not call, as elsewhere in this file.

### `TestASweepThatFailedTwiceSaysSo`

TestASweepThatFailedTwiceSaysSo.

The two failures a full sweep can have are independent: individual deposits that would not reconcile, and a gauge aggregate that would not read. They were written to one `outcome` variable last-write-wins, so a pass that suffered both recorded only `gauge_error` — and the half that matters more, that customer payments went unreconciled, disappeared from the series entirely.
