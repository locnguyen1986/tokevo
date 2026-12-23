# ee/services/billing/internal/app/deposits

## autotopup.go

Auto top-up (plan P2): the policy a customer sets, and the job that enforces it.

\# What makes an unattended charge safe here

This is the first path in the service that moves a customer's money with no customer present, so its safety properties are stated up front:

- the CANDIDATE SET is a SQL predicate (ledger.ListAutoTopupCandidates): enabled, below threshold, not frozen, no debt, no auto deposit in flight, a default card, an active subject. The job cannot forget a conjunct.
- ONE CHARGE PER BUCKET. The deposit's client_operation_key is `autotopup:<wallet>:<bucket>`, so two replicas racing past the lease, or a process that crashed after the claim, present the SAME key and are answered with the SAME purchase (the (subject, key) uniqueness of B3).
- ONE AUTO TOP-UP IN FLIGHT PER WALLET, across buckets. The job's lease is not renewed, so a pass that outlives it can overlap the next replica's pass in a DIFFERENT bucket, where the key does not dedupe. The claim (ledger.CreatePurchase) refuses a second auto top-up while one is in flight, under the wallet row lock every auto top-up claim takes.
- the charge IS a deposit. It goes through [Service.Create] with the kind set, so it has a persisted provider request, a deposit-derived idempotency key, a monotone status and the ordinary settlement — nothing new touches money.
- a DECLINE is counted and bounded. At MaxFailures the policy is switched off with the provider's decline code as the reason; a transport failure counts for nothing, because it says nothing about the card.
- the FREEZE suppresses it (freeze.go's phase-2 note): the card most likely to be disputed is the one that just was.

### `autoTopupPortMissing`

autoTopupPortMissing is the 503 for a store that predates the schema.

### `Service.AutoTopupAvailable`

AutoTopupAvailable reports whether the job can run on this store.

### `Service.ReadAutoTopup`

ReadAutoTopup is the GET.

### `SetAutoTopupRequest`

SetAutoTopupRequest is the PUT's input. Amounts are DECIMAL STRINGS.

### `Service.SetAutoTopup`

SetAutoTopup validates and stores the policy. The amount is validated against the fee schedule that applies to the caller — the same bounds a purchase is refused on — because the job's charge IS a purchase and a policy naming an amount the schedule refuses would fail on every pass.

- `now := s.now()`: One sample of the clock for the whole PUT: the stored Now and the quote the enable is validated against must describe the same instant, or a schedule boundary falling between two reads would validate the amount against one schedule and record the policy at a time the other governs.
- `if req.Enabled && v.IsZero() {`: ZERO CAN NEVER FIRE. The job's claim compares `greatest(0, available) < threshold`, and the left side is never negative, so a policy at "0" is Enabled=true with a safety net that does not exist — the customer reads "top up when I hit zero" and the wallet runs dry with the rule armed. Refused only while ENABLING: a form that switches the feature off round-trips zeroed figures, and turning something off must not be blocked by validating it.
- `if req.Enabled {`: The amount is only a purchase instruction while auto top-up is ON, so only then is it quoted. TURNING SOMETHING OFF MUST NOT BE BLOCKED BY VALIDATION OF THE THING BEING TURNED OFF: a client that disables by sending the whole settings object back with zeroed figures — which is what a form does — would otherwise be refused "amount must be positive" and have no way to switch the feature off at all. Format is still checked below, so a garbage string is still a 400.
- `if _, _, _, err := s.quoteFor(ctx, req.SubjectID, s.cfg.Currency, raw, now); err != nil {`: Through the quote path, so the refusal is the purchase's refusal — D4's bounds and cent alignment, against the caller's tier.

### `AutoTopupResult`

AutoTopupResult reports one pass.

### `Service.RunAutoTopup`

RunAutoTopup is one pass of the job. `interval` sizes the idempotency bucket: every attempt for one wallet inside one interval presents the same client key.

- `seconds := int64(interval / time.Second)`: The bucket is the run's identity for idempotency across replicas. A sub-second interval would divide by zero; the env loader refuses one, and this refuses it for any future programmatic caller rather than panicking inside a money loop.

### `Service.topUpOne`

topUpOne charges one wallet and records the outcome. It returns the metric label.

- `return s.recordAutoTopupDecline(ctx, c, "", code)`: The provider holds the card and will not charge it (a paused or unverified consent). That IS a verdict about the card, so it counts as a decline against the policy.
- `log.Warn().Err(err).Str("billing_subject_id", c.SubjectID).Str("code", code).`: A refusal of the moment or a provider failure. Neither says anything about the CARD, so neither counts towards the failure limit: the next pass tries again.

### `Service.recordAutoTopupDecline`

recordAutoTopupDecline counts a card verdict against the policy and returns the metric label.

### `autoTopupAmountRefused`

autoTopupAmountRefused tells a PERMANENT refusal from a passing one.

SetAutoTopup validates the amount against the fee schedule once, at set-time. If finance tightens the schedule afterwards — a higher minimum, a lower maximum — the stored amount is refused by [Service.Create]'s quote on every pass, before any provider call. That refusal is a 422: the request is well-formed and this deployment will not sell that amount, and nothing about the next pass changes it. Left as an "error" it would never count towards MaxFailures (by design — it is not a card verdict), so the policy would stay armed, the job would refuse it every thirty seconds forever, and the customer would learn nothing.

The 422 is the whole test, and it is deliberately not a list of codes: every 422 the purchase path can produce for a job-built request is a function of the stored amount and this deployment's schedule, and none of them is transient. Everything else — the 409 for a wallet that stopped qualifying, a 5xx from the store or the provider — is a condition of the moment and stays on the retry path.

### `Service.disableUnpurchasableAutoTopup`

disableUnpurchasableAutoTopup switches the policy off with [billing.AutoTopupDisabledAmountNotPurchasable] and says so at error level: this is a customer whose safety net has silently stopped working and who has to act (choose a new amount) to get it back, which is what the reason on the GET tells them. It returns the metric label.

## discovery.go

The per-provider dispute DISCOVERY pass.

The dispute sweep (disputesweep.go) re-reads disputes we already have rows for. A dispute whose OPENING notification never arrived has no row, and its deposit is SUCCEEDED so no deposit sweep visits it either — so nothing local can find it. A provider whose adapter declares DisputeListingByTime closes the gap: a closed window of the provider's dispute list, by update time, every full sweep, under the same lease.

\# The window rule

Progress is guaranteed by SHRINKING the window, never by paging further. A pass that spends its page or time budget before the window is complete advances nothing and halves the window (floor 1 h); a pass that completes a window advances the watermark to its end and doubles the window back toward 7 days. A 1 h window that still exceeds the budget is an incident — alerted, not looped on. Every item goes through the idempotent dispute settlement, so an item seen twice (inside the 24 h overlap, or on a re-run after a crash) is free, and the pass assumes nothing about the order items arrive in.

\# What prevents watermark advancement

A settlement error leaves the watermark where it was but remaining items are still processed, so one bad item cannot starve healthy disputes. The next pass retries the window; repeated failure surfaces through the watermark-age alert. An item that resolves to NO deposit does not stop the pass: it is recorded as a failed inbox event (`<provider>:discovery:<id>:<ms>`, reason unattributable), where the ops stuck list shows it and a replay re-reads it — the same disposition B4a gives an unattributable withdrawal.

\# What it cannot promise

Cursor completeness is the provider's property, UNVERIFIED for Airwallex (plan §10 Q11) as it is for Stripe's list endpoints. The pass is defence in depth behind the webhook, not a guarantee; the activation runbook requires the provider's own dispute e-mails routed to the operations channel as well.

### `DiscoveryReport`

DiscoveryReport is what one pass over every discovering provider did.

### `DiscoveryReport.Truncated`

Truncated counts provider windows that exhausted their listing budget.

### `activationReader`

activationReader is the optional adapter surface naming when the adapter came up. The first watermark starts there: disputes on payments taken before the adapter existed cannot be ours.

### `Service.DiscoverDisputes`

DiscoverDisputes runs the pass for every provider that declares the capability. `stuckAfter` is the watermark lag that is an alert: with the shrinking rule it means discovery could not complete even small windows. Errors are joined, not first-wins, so one provider's outage does not hide another's settlement failure.

### `Service.discoverFor`

- `defer func() { s.publishDiscoveryAge(name, passStart, wm, stuckAfter) }()`: The gauge is published whatever happens below, from the watermark as it stands when the pass ends; the alert reads the lag, not the pass outcome.
- `return nil`: The watermark is at (or, with a skewed clock, past) our clock: nothing new to list. Not an error and not truncation.
- `recordFailure(facts.DisputeID, &billing.ProtocolError{`: The band guard on the authoritative object, as readDisputeFacts applies it to a retrieve.
- `if len(itemErrors) > 0 {`: Retry incomplete coverage on the next pass, including failed items. Healthy items already committed and replay idempotently; none are starved behind a malformed item. A listing budget still shrinks the window below.
- `s.metrics.DisputeDiscoveryTruncated.WithLabelValues(name, "settlement_error").Inc()`: Count a blocked pass once per reason, independently of the item count.
- `rep.Truncated++`: Budget spent before the window ended. Nothing advances; the window halves.
- `advanced := s.now()`: The whole window was listed and every item settled: advance, once, after the last settlement committed, and grow the window back.

### `Service.publishDiscoveryAge`

publishDiscoveryAge writes the watermark-lag gauge and fires the stuck alert.

### `Service.recordUnattributableDiscovery`

recordUnattributableDiscovery files a discovered dispute that resolves to no deposit as a FAILED inbox event, replayable from the ops surface.

The row is inserted through the ordinary inbox and then processed by the ordinary drain, which re-reads the dispute through the event's adapter, attributes it, and fails it with `dispute_unattributable` — so a replay does exactly what a replay of a real webhook does. The event type is Tokevo's own ([billing.EventTypeDisputeDiscovered]) and the drain classifies it itself, so no adapter has to recognise a shape it never emits; nothing in the payload is trusted, because the drain re-reads before it does anything.

- `entry := log.Error()`: Every occurrence is logged — a re-listing inside the overlap window or after a crash is a repeat signal an operator tailing logs needs, not silence. The first sighting is the error; a repeat says it is one.

## disputes.go

Chargebacks. Dashboard refunds live in refundreversal.go and the periodic repair in disputesweep.go — one file per economic event, which is the same seam the ledger layer is split on.

The three share the attribution helpers below, and they share the DISCIPLINE, which is the part worth reading before changing any of them.

The authority discipline is B3's, unchanged, and it matters more here rather than less. In B3 a stale payload could credit money the provider had already taken back; in B4a a stale payload can DEBIT a customer whose bank has already given the money back, and a debit is what creates debt. So:

- the payload NAMES an object and nothing more. Its ids are compared against the ones we already bound (a disagreement has no innocent reading) and its status is logged, never acted on.
- the provider is RE-READ before any money effect, every time — not only on an operator replay. A backlogged event, a retried event and a redelivery are exactly as stale as a replay and far more common, and a dispute's status is the field most likely to have moved.
- attribution prefers OUR OWN unique columns (the charge, then the payment intent). Metadata may locate a candidate and authorises no mutation until it has proved the product binding, a matching subject, and convergence onto a provider object we created.
- an unattributable withdrawal is REFUSED and RECORDED. It is never dropped and never applied to a guess.

### `Service.handleDisputeEvent`

handleDisputeEvent runs one dispute notification through the settlement.

All five dispute event types arrive here and are treated identically, which is the point: they are five notifications about one object, and what happens is decided by that object's CURRENT state.

- `facts, err := s.readDisputeFacts(ctx, provider, class.DisputeID, "webhook:"+ev.EventType)`: The one authoritative read, with the provider's own answers checked: the id it returned and the band it is in. A provider failure here is not a verdict — it is retryable, and turning it into one would abandon a chargeback because the provider was briefly unavailable. The adapter is the EVENT's (MP-4).
- `if err := disputeFactsAgree(class, facts); err != nil {`: The payload's own ids, COMPARED against the authoritative read. A payload naming a different charge than the dispute actually has is not a stale payload, it is somebody else's event wearing our dispute id.

### `Service.settleDispute`

settleDispute applies the settlement and logs what moved.

It is separate from the event handler so the ops manual-close verb and the B3 gate relaxation reach the same code — three callers, one place where a dispute can change a wallet. `audit`, when non-nil, is written inside the settlement's own transaction and only if something moved. The webhook path passes nil: its inbox row already records the event, the claim and the outcome. The SWEEP passes one, because nothing else would record that a machine decided to move money.

- `entry = log.Warn()`: A money movement is logged at WARN even when it is entirely expected: a chargeback is the one provider event a human wants to see in a log without having to query for it.
- `log.Error().`: ERROR, because nothing but a person ends this wait.
- `log.Warn().`: Its own WARN line, because it is a state nobody expects to see and one an operator has to be able to recognise: the provider has taken money that our ledger has not accounted for yet, deliberately, because another dispute on the same payment is holding the exposure. The wallet is frozen, so nothing can be spent meanwhile, and the sweep brings this dispute back when the other one closes.
- `log.Warn().`: Its own line, at WARN. Buried in the settlement's fields it is one boolean among fifteen; on its own it is the sentence an operator needs to see — this wallet is trading while a chargeback against it is still live, because a human said so.

### `Service.recordDisputeLoss`

recordDisputeLoss moves the loss counters, and it is careful about WHICH loss.

Plan r5 note 2 makes an exposure and a realized loss distinct tagged meanings, and the first version of this collapsed them: it added the whole uncovered amount to a "realized loss" counter at DEBIT time. That overstates in two directions at once —

- a dispute we first hear about as WON debits and compensates in the same pass, so nothing was ever lost, and
- a dispute that is open has lost nothing YET: winning it returns the gross withdrawal, fee included, and the counter had no way to take that back.

So: at debit time the uncovered amount is EXPOSURE (a bound on what could be lost), and it becomes REALIZED only when the dispute reaches a state that says the money is gone. `LOST` is the only such state; WON and PREVENTED return it.

- `if res.StateChanged && res.Dispute.State == billing.DisputeLost &&`: Realized on the transition INTO a losing terminal state, and only on the transition: a redelivery of the closure must not book the loss twice.

### `disputeOutcome`

disputeOutcome projects a settlement onto the inbox's record of it.

The command names the economic effect that actually happened. A call that both debited AND compensated — a dispute we first hear about after it was won — says so explicitly rather than reporting only the compensation: an incident reader needs to know that both halves landed in one pass, because the dispute row's two stamps carry the same timestamp and would otherwise look like a double-application.

- `Detail: "the provider asserts " + string(facts.State) +`: BOTH states. "The provider re-asserted X" alone left the reader guessing what we hold, which is the half that decides whether the refusal is ordinary (a redelivery) or a problem (a provider that went backwards).

### `reversalAttribution.kind`

kind and providerID are for the refusal message: "dispute du_1" reads differently from "refund ch_1" in an alert.

### `reversalAttribution.provider`

provider is the adapter the withdrawal came from, compared against the deposit's (MP-4).

### `Service.attributeReversal`

attributeReversal resolves the deposit a withdrawal belongs to.

The order is by decreasing authority and it is the same order B3 uses, with the CHARGE added at the front because a dispute's most reliable link to us is the charge id we bound at settlement:

1. `deposits.stripe_charge_id` — an id Stripe created and we recorded, UNIQUE.
2. `deposits.stripe_payment_intent_id` — likewise, and it is what attributes a dispute on a payment we never finished crediting.
3. the charge's metadata, which is caller-writable at the provider and therefore authorises nothing until the binding gate has passed AND the claim has been converged onto an object we created.

An unattributable withdrawal is REFUSED, terminal and paging — unlike B3's unattributable payment, which is ordinary. The asymmetry is deliberate and [billing.ErrDisputeUnattributable] states it: a payment we cannot place is somebody else's product, while a withdrawal we cannot place is either somebody else's product OR a hole in our own provenance, and the second one will not fix itself.

- `s.unattributableCounter(in.kind).WithLabelValues("unattributable").Inc()`: On the counter for the flow it came from. Filing an unattributable REFUND under the dispute counter would make a dashboard-refund problem look like a chargeback problem on the one dashboard an operator reads during an incident.
- `if perr := provenanceAgrees(dep, facts); perr != nil {`: Every OTHER identifier is compared against the deposit, immediately after resolution: resolution stops at the first match, so this is the only place that can notice the rest contradicting it.
- `if cerr := s.convergeOnBoundCharge(ctx, dep, in); cerr != nil {`: The metadata gate's convergence requirement, applied to a WITHDRAWAL.

  For a payment, convergence means "the deposit already owns a provider object we can re-read". For a dispute or a refund that is not enough on its own: the object we would re-read is the session, and the object the money moved against is the charge. So the session is re-read through our own credential and its charge must be the one this withdrawal names. A same-account product that copied a valid binding tag onto its own charge fails here, because our session does not point at that charge.

### `Service.unattributableCounter`

convergeOnBoundCharge re-reads the deposit's own session and requires it to name the charge the withdrawal is against. unattributableCounter picks the counter for the flow an attribution failed in.

### `disputeFactsAgree`

disputeFactsAgree compares the payload's ids against the authoritative read.

Present-and-disagreeing only, the same rule the deposit provenance check uses: an absent id in a payload is normal, a present one that names a different object is somebody else's event.

### `Service.SettleDisputeNow`

SettleDisputeNow is the RECONCILER's entry point: re-read one dispute by id and apply whatever the provider's current state calls for.

Its only caller is the dispute sweep. The operator verb next door ([Service.CloseDisputeManually]) deliberately does NOT come through here: it has to check terminality and settle on ONE snapshot, and a helper that takes an id reads twice — so it calls [Service.readDisputeFacts] and [Service.settleAuthoritativeFacts] itself, in that order, with the same facts value.

What the two DO share is `settleAuthoritativeFacts`, which is the part that matters: an operator verb that reached its own settlement logic would be a second place a chargeback can move a wallet, and the two would drift.

### `Service.readDisputeFacts`

readDisputeFacts is the one authoritative read, with the answers the provider owes us checked before anything uses them.

The identity check is the one a review found missing: `ReadDispute(id)` was never verified to have returned THAT id. A provider or bridge inconsistency would then settle a different object while finishing the event that named the first — and every subsequent check would pass, because they all read the returned object.

- `return billing.ProviderDisputeFacts{}, &billing.ProtocolError{`: The band guard on the AUTHORITATIVE object. The webhook route and the drain both check the event's band; this checks the band of the thing the money would move against.

### `Service.settleAuthoritativeFacts`

settleAuthoritativeFacts attributes and settles ONE already-read snapshot.

Taking the facts rather than a dispute id is what lets a caller validate and settle the SAME snapshot. The manual close needs exactly that: it used to check terminality on one read and settle from a second, so a dispute that moved between them could be closed — freeze released, reversal compensated — on a precondition that no longer held.

### `Service.CloseDisputeManually`

CloseDisputeManually is the audited operator verb for a provider-side terminal state the webhook missed (the ops surface).

It re-reads FIRST and refuses unless the provider itself reports a terminal verdict. A local "close" of an open dispute would release the wallet's freeze and, on a won verdict, compensate a reversal whose money is still with the cardholder's bank — so this verb records a verdict, it does not reach one.

The check and the settlement share ONE snapshot. Reading twice — check the first, settle the second — meant a dispute that moved in between could be closed on a precondition that had stopped holding, which is the same class of defect as deciding money from a stored payload.

`disputeKey` is the QUALIFIED key the ops listing shows (MP-3): the bare id for Stripe, `<provider>:<id>` otherwise. It names the adapter to ask.

### `Service.DecideWriteOff`

DecideWriteOff applies an operator's answer to a chargeback whose credit was partly written off. It re-reads the provider first, so the debit is taken on what the dispute is now, and the audit row commits with the debit.

### `amountFloat`

amountFloat renders a money amount for a Prometheus counter.

Metrics are float64 by protocol, so this is the one place a money value is allowed to become one — and it is a COUNTER of observed loss, never an input to any decision. The exact figure lives on the dispute row.

## disputesweep.go

The dispute reconcile sweep (the age-based alerting, plus the repair a review demanded of it).

It exists because a webhook can simply never arrive. Stripe retries and then gives up, and the state that leaves behind is the worst one this service can produce: a wallet frozen indefinitely for a dispute the provider closed weeks ago, or — worse — an inquiry that escalated, took the money, and told nobody. Neither is reachable by waiting, so the machine that applied the freeze owes a periodic check that it should still hold.

Everything here is a READ followed by the ORDINARY settlement. There is no sweep-specific money path, deliberately: a second place a chargeback can move a wallet is a second place for the two to disagree.

### `disputeRereadCap`

Bounds on the sweep's re-read pass.

The CAP exists because "open" is a state a dispute legitimately holds for weeks: without it the sweep would issue one provider call per open dispute per run forever, and the repair it performs is worth a bounded rate, not an unbounded one. Oldest-first ordering makes the bound fair — the dispute that has held a wallet frozen longest is the one visited first.

The FAILURE cap is for the provider being down. Twenty-five identical timeouts per sweep is not twenty-five pieces of information; it is one, logged once.

### `Service.SweepDisputes`

SweepDisputes publishes the dispute alert signals AND repairs disputes whose provider-side movement never reached us.

\# Why it settles rather than only reporting

The first version was a pure read: an open dispute is resolved by the provider's own closure event, and the case where that event never arrives was the ops surface's manual close. A review named the consequence — a lost `charge.dispute.closed` leaves the wallet frozen FOREVER, with no automatic path back, and the customer's only route out is a human noticing a gauge. A freeze is the harshest thing this service does to a paying customer, so the machine that applied it owes the check that it should still hold.

So the sweep re-reads a bounded batch of candidates and runs each through the ordinary settlement — the same one the webhook uses, idempotent on every step: an unchanged dispute writes nothing, and one the provider now reports as WON compensates the reversal and releases the hold. The manual close verb stays, because a provider that reports a state we cannot map, or a dispute settled outside the API, still needs a human.

\# What it selects, and in what order

Candidates are everything the PROVIDER can still move — which includes `WARNING_CLOSED`, an inquiry that ended locally and can escalate months later. Selecting "locally open" disputes misses the expensive direction: the escalation webhook is the one that went missing, money left, and nothing here is looking.

They are ordered by LAST ATTEMPT rather than by age. Oldest-first over a capped batch re-reads the same N oldest disputes on every pass and never visits the N+1st, not even after it closes — so the ordering that looks fair starves exactly the backlog it was meant to drain.

\# The gauges

Published from AGGREGATES, after the repair. A count taken from a page of rows silently stops growing at the page size, and counting frozen wallets row by row counts a customer twice when two chargebacks hold them.

The count and the age travel together for the reason B3's deposit alert gives: a steady count of two young disputes is a business fact, and one three-week-old dispute is a wallet that has been unable to trade for three weeks.

- `gauges, err := s.disputes.DisputeGauges(ctx)`: The gauges are published even when the re-read pass failed, and BEFORE its error is returned: they are the signal an operator uses to notice exactly the trouble a failing pass reports, and returning early would withhold it at the moment it matters most.
- `return gauges.OpenDisputes, billing.ErrInternal(`: DEGRADED, not healthy. The first version swallowed this: a pass in which every re-read failed returned a normal count and a nil error, so a scheduler watching the error saw a clean run and nothing retried promptly. The gauges above are already published, so returning the error costs no visibility.

### `rereadPass`

rereadPass is what one re-read batch did, so the caller can report a degraded run without the pass having to decide what a degraded run means.

### `Service.refreshStaleDisputes`

refreshStaleDisputes re-reads a bounded batch of candidates and settles what it finds.

It returns no error by design. One unreachable dispute must not stop the sweep from repairing the next one or from publishing its gauges; the COUNT of failures travels back so the caller can say the run was degraded.

- `if serr := s.disputes.StampDisputeReread(ctx, row.Dispute.DisputeID, now); serr != nil {`: STAMPED FIRST, and stamped even when the settlement below fails. The stamp is what makes the batch rotate, so a dispute the provider cannot answer for has to leave the head of the queue as surely as one that settled — five permanent failures would otherwise starve every other candidate.
- `res, err := s.SettleDisputeNow(ctx, row.Dispute.Provider, row.Dispute.ProviderDisputeID, "sweep:disputes",`: The audit intent travels WITH the settlement, so the row lands in the same transaction as the money it describes. Writing it afterwards left a machine-initiated money movement with no durable record whenever the process died in between — and the next sweep, seeing a no-op, would never fill the gap.

### `Service.recordSweepRepair`

recordSweepRepair accounts for one settled candidate: its counter and its log line.

The AUDIT row is not written here — it is written inside the settlement's own transaction, from the intent passed in above, and only when something actually moved. That is the point: the ledger records what moved and the dispute row records the verdict, but neither records that a MACHINE decided to move it, and a row written on a second connection after the commit is lost exactly when it matters (the process dies, the next sweep sees a no-op, and the gap never heals).

A re-read that confirmed what we already knew writes nothing at all, in either place: it is the common case by design, and auditing it would bury the interesting rows.

- `repaired := res.StateChanged || res.Compensated || res.Debited || res.ThawedWallet`: A state change, not merely a terminal state. The sweep and a webhook can race on one dispute; when the webhook wins, the sweep gets an idempotent terminal answer and the first version logged it as "the closure notification never arrived" — which is exactly backwards, and it is what an operator would read during an incident.

## elements.go

The intent-anchored purchase (plan P2): the in-page card form and the auto top-up job.

It is the same five-step flow as [Service.Create]'s Checkout path with one substitution — a PaymentIntent for a Checkout session — and every property the Checkout path argues for holds here for the same reasons:

- the deposit is durable BEFORE the provider is contacted;
- the provider request is persisted with the claim and replayed VERBATIM;
- the idempotency key is derived from the deposit, in its own namespace;
- the intent id is stamped write-once and is the object every settlement re-reads.

What is genuinely new is a create that can be a CHARGE (a saved card, confirmed in the call) and therefore a create that can be DECLINED. A decline is not a provider failure: the intent exists, it is the deposit's anchor, and the deposit records the provider's verdict as FAILED with the provider's own code. The customer starts a new purchase with a new key; the auto top-up job counts the decline towards the policy's failure limit.

### `Service.resolveKind`

resolveKind decides how a purchase request is created, and resolves the saved card the request names to THE PROVIDER'S OWN id for it.

TWO IDENTIFIER SPACES REACH THIS FUNCTION, and conflating them was a 404 on a card that plainly existed. Every customer-facing route addresses a saved card by our `payment_method_id` — the list publishes it, the set-default and detach routes take it in the path — so that is what a browser sends in a purchase. The auto top-up job, reading the wallet's default card server-side, passes the provider's `pm_…` id instead. Both are legitimate; the two spaces are disjoint by construction (a UUID versus a `pm_` prefix), so both are accepted and each resolves to the same row. What leaves here is always the provider's id, because that is the only one the provider will accept.

It also decides the PROVIDER (MP-5): a purchase that names a saved card is created on that card's provider — the card belongs to a customer and the customer belongs to a provider — and every other purchase goes to the deployment default. The auto top-up job passes the default card's provider explicitly, because it reads the card server-side. The kind, card ID, and provider are valid only when err is nil; callers must return an error before using any of those values.

- `if req.PaymentMethodID == "" {`: The job's charge needs no browser and therefore no publishable key. It reads the card off the wallet, so ownership is not in question here.
- `card, err := s.resolveOwnedCard(ctx, req.SubjectID, req.PaymentMethodID)`: The card's provider (MP-5). The job names it from the candidate row; a caller that did not is answered from the wallet's own card, which also proves the wallet holds it.
- `return "", "", nil, billing.ErrInvalidRequest("auto top-up names provider " + string(req.Provider) +`: The candidate row named one provider and the wallet's card another: a stale candidate, refused rather than charged at either (MP-4).
- `return billing.DepositKindAutoTopup, card.ProviderPaymentMethodID, provider, nil`: ALWAYS the card's provider handle: the job may name the card by either id, and the provider is charged with its own.
- `return "", "", nil, billing.ErrInvalidRequest("a purchase request does not choose its payment provider")`: Reading C (a caller-chosen provider) is deferred; the field is the job's.
- `if err := s.assertClientConfigured(provider); err != nil {`: A provider with no server-minted URL launches its hosted page from the browser, through its client SDK, exactly as Elements does — so its client half has to be configured for this mode too (MP-11), or the checkout it mints could never be launched.
- `return "", "", nil, billing.ErrInvalidRequest(`: Refused at request validation with a clear message until the provider's consent-on-confirm shape is confirmed.
- `card, err := s.resolveOwnedCard(ctx, req.SubjectID, req.PaymentMethodID)`: The card has to be one of THIS subject's saved cards. The provider would refuse a foreign one anyway (it belongs to another customer), but the refusal here is a 404 that says so, and it never sends a foreign id to the provider at all.

### `Service.assertClientConfigured`

assertClientConfigured refuses an in-page purchase on a provider whose browser half is not configured (MP-11: the config route publishes per-provider client configuration, and a provider with none cannot have its intents confirmed). The refusal is 503 `card_entry_unavailable`, the same answer as before the second provider existed.

### `Service.assertCardUsable`

assertCardUsable refuses a charge against a saved card the provider still holds but will not charge (a paused or unverified consent stays attached and is refused with `card_unusable`). Only a provider whose cards CAN be paused is asked; for the others the projection's "attached" is the whole answer and no provider read is spent before the charge.

### `Service.resolveOwnedCard`

resolveOwnedCard finds one of the subject's saved cards by EITHER identifier — our `payment_method_id` or the provider's `pm_…` — and refuses anything the subject does not hold. The two spaces are disjoint, so matching both is unambiguous; see resolveKind for why both arrive here.

- `var matches []billing.PaymentMethod`: Tokevo's own id first: it is unique by construction. A PROVIDER handle is unique only per (provider, id) (MP-2), so a bare one is accepted only when exactly one of the subject's cards carries it; two providers issuing the same opaque handle is refused rather than charged at whichever came first.
- `return billing.PaymentMethod{}, billing.ErrPaymentMethodNotFound(id)`: A row with no provider id cannot be charged, and sending an empty payment method to the provider would create an unconfirmable intent.

### `Service.createIntentDeposit`

createIntentDeposit is [Service.Create]'s intent-anchored half: claim, then create, then answer.

- `if err := s.assertCardUsable(ctx, provider, strings.TrimSpace(req.PaymentMethodID)); err != nil {`: A saved card the provider will not charge is refused BEFORE the claim, so no deposit row is written for a purchase that cannot proceed.
- `in := billing.CreatePaymentIntentInput{`: The provider request, built BEFORE the claim and persisted with it, exactly as the Checkout path does. Everything in it is fixed by the quote or by this request; nothing comes from a clock or from configuration.
- `claimed, err := s.store.CreatePurchase(ctx, billing.CreatePurchaseCommand{`: No callback token: there is no redirect leg. The browser learns the outcome from Stripe.js and the deposit read, both authenticated.
- `RequestHash: billing.HashPurchaseRequestTerms(billing.PurchaseRequestTerms{`: The self-serve terms, not just the money: a retry under this key that names a different card, or asks to keep it, is a different request and must be the store's 409 — not a replay whose card then fails to match.
- `return CreateResponse{}, err`: The deposit stays CREATED and durable; the sweep re-drives it under the same key and the same body.

### `intentCreateResponse`

intentCreateResponse renders the answer for an intent-anchored deposit.

### `Service.startPaymentIntent`

startPaymentIntent binds the customer and creates the intent from the PERSISTED request, then records the provider's answer on the deposit.

Nothing about the body is recomputed (see startCheckout for why), and the customer id is the one field resolved at call time, for the same exhaustive reason: the customer create precedes the intent create under its own deterministic key.

The status transition is the ordinary monotone one. A create that SETTLED in the call (a confirmed saved card) is stamped PROCESSING and then credited through the settlement command's authoritative re-read — never through an AdvanceDeposit to SUCCEEDED, which the store refuses, and never from the create response's own figures.

- `separateConfirm := provider.Capabilities().SeparateConfirm && in.PaymentMethodID != ""`: MP-15: a provider that confirms in a SECOND call needs the intent stamped and the confirm request persisted between the two, and this binary can only do that on a store that persists confirm requests. Refused BEFORE the create, so no unbound intent is ever minted on a store that cannot record the confirm it would need.
- `if pi.AmountMinor != dep.Quote.GrossMinor ||`: The provider's own view is checked against the quote BEFORE the intent is recorded, exactly as the session is.
- `log.Info().Str("deposit_id", dep.DepositID).`: A webhook beat us; the deposit is already further along, and the intent id is stamped by the settlement path too.
- `updated = dep`: WHAT FLOWS ON MUST BE A DEPOSIT, not the zero value a refused advance leaves in `updated`. Before this re-read the declined branch answered with an empty deposit_id and an empty payment status, and the succeeded branch handed reconcileExisting an empty deposit whose park attempts were nonsense. The row the webhook produced is the truth; the claimed deposit is the fallback if even that read fails.
- `if credited, cerr := s.reconcileExisting(ctx, updated); cerr != nil {`: Credit NOW through the settlement command, so a saved-card purchase or an auto top-up shows its balance without waiting for the webhook. Best effort: the webhook and the sweep still guarantee the credit.

### `confirmRequestStore`

confirmRequestStore is the MP-15 half of the purchase store: it persists the confirm request BEFORE the confirm call, so a crash between create and confirm leaves a bound intent with a recorded, replayable confirm. Discovered on the concrete store; a store that predates the column refuses two-step providers (see startPaymentIntent).

### `confirmRequestStore.PersistConfirmRequest`

PersistConfirmRequest records the confirm body and the key the adapter will present, once, on the purchase operation. A second call with a different body is refused: the body is bound to the key.

### `Service.confirmSeparately`

confirmSeparately is MP-15's second step: persist the confirm request (which includes the created intent ID), bind that ID to the deposit, then confirm.

Persisting first closes the gap where an anchored intent had no durable next step and could silently wait out the checkout TTL. Before the anchor commits, an interrupted create follows ordinary unbound recovery; after it commits, the recorded confirm makes an unknown outcome visible to the ambiguity guard. Neither path automatically re-confirms outside a documented idempotency window.

- `fresh, rerr := s.store.ReadDeposit(ctx, dep.DepositID)`: The stamp was refused as non-monotone: something moved the deposit while the intent was being created. A confirm is a CHARGE, so it is not sent against a deposit that is no longer awaiting one — a webhook may have failed or cancelled it, or a concurrent path may already have confirmed. The unconfirmed intent is answered as it is and the caller's own stamp re-reads the row; nothing is charged twice.
- `if confirmed.ClientSecret == "" {`: The client secret is minted by the create, not the confirm.

### `sentKeyFor`

sentKeyFor derives the key an adapter will present when its limit is shorter than ours (MP-10). Empty when the key is sent unchanged.

### `persistedPaymentIntentInput`

persistedPaymentIntentInput decodes the request body material the claim stored. Same contract as persistedCheckoutInput: missing or unparseable is a REFUSAL, never a reason to rebuild it.

### `Service.abandonStaleIntent`

abandonStaleIntent cancels, AT THE PROVIDER, an intent the customer never confirmed once the session TTL has passed, and returns the provider's word afterwards. Every other shape of facts is returned untouched.

It exists because an intent has no expiry of its own: an abandoned in-page purchase sits `requires_payment_method` forever, and the sweep — which visits every nonterminal deposit until the provider's last word — would visit it forever. A session expires; an intent has to be told to.

A cancel that fails (the intent settled between the read and the cancel, a transport error) is logged and the ORIGINAL read stands: the next pass re-reads and decides again. Nothing here writes a terminal status locally.

- `if !dep.AnchoredOnPaymentIntent() || facts.Paid {`: By the ROW's anchor, not the kind: a hosted-page deposit on a provider with no session object is intent-anchored too, and its intent does not expire on a TTL we set either.

## inbox.go

The inbox: ingest, then drain.

Ingest is synchronous with the webhook request and does the minimum: verify, check the band, store. Draining — classify, resolve the deposit, run the settlement command — happens after the 200 has been sent.

That split is the point. The donor did the work INSIDE the request and answered 5xx on failure so Stripe would retry, which makes Stripe the retry engine and the request timeout the effect's deadline. It works, and it has two consequences worth avoiding: a slow ledger write turns into a webhook timeout and a redelivery storm, and an event whose handler needs 20 attempts consumes 20 inbound HTTP requests that each have to be authenticated and verified again. Storing first and draining after makes the retry OURS, with our own backoff, and the inbound request cheap.

The cost is that a 200 no longer means "credited". That is why the ops surface and the age alert exist: the only way a store-and-drain inbox fails silently is if nobody watches the queue.

### `Service.Ingest`

Ingest stores a VERIFIED event and returns whether it was new.

It runs on the request path and MUST be fast and MUST NOT have side effects beyond the insert — a duplicate is a normal redelivery and gets the same 200 as a new event, because telling the provider anything else invites a retry of an event we already hold.

The event arrives already verified by its adapter ([billing.PaymentProvider.VerifyWebhook]) and is stored under its QUALIFIED key (MP-3), so two providers cannot collide on one event id. The band is asserted here a first time — an adapter whose provider carries no livemode on events has filled it from its configured environment (MP-8), so the comparison holds by construction for such a provider and catches a dashboard misconfiguration for one that does.

### `DrainOptions`

DrainOptions bounds one drain pass.

### `DrainOptions.Lease`

Lease is the claim's lifetime. It must exceed the time one event's processing can take, or a slow event is re-claimed while still in flight — harmless for correctness (the effect is idempotent) but wasteful.

### `Service.Drain`

Drain claims and processes due inbox events. It returns how many it handled.

One event's failure never aborts the pass. A batch that stopped at the first bad event would let one permanently-failing event block every event behind it, which is the head-of-line blocking a per-event backoff exists to avoid.

- `break`: A cancelled context (SIGTERM) stops the pass and leaves the rest claimed. Their leases expire and the next drain picks them up — which is exactly what the renewable claim is for.
- `s.metrics.InboxProcessed.WithLabelValues("fenced_out").Inc()`: Our lease expired mid-flight and the event belongs to somebody else now — another drain, or an operator's replay. Recording a failure would be a lie about their work, and it is fenced anyway; logged at INFO because on a multi-replica deployment this is ordinary, not an incident.

### `Service.handleEvent`

handleEvent runs one event through classification and the settlement command.

- `providerName, ok := billing.ParseProviderName(ev.Provider)`: The adapter is the ROW's (MP-4): a stored event is re-parsed by the provider named in its `provider` column, and a provider this deployment no longer configures is a recorded refusal, never a fallback.
- `if ev.Livemode != provider.Livemode() {`: The band guard, a SECOND time. The webhook route already refused an event whose livemode disagrees with the adapter's band, so this is unreachable through that path — but an event can also arrive through an ops replay of a row inserted by a previous binary, and the check that decides whether real money moves should not depend on which door the event came through.
- `var p billing.DisputeDiscoveredPayload`: Tokevo's own event: a dispute the discovery pass listed and could not attribute. Classified here, not by the adapter, and then handled exactly like the provider's dispute event — the authoritative re-read below is what decides anything.
- `s.metrics.InboxProcessed.WithLabelValues("ignored").Inc()`: Stored and acknowledged, no effect. Keeping the row is deliberate: "the provider told us X and we did nothing" is a fact worth having when a dispute or a support question arrives later.
- `switch class.Kind {`: B4a's two flows branch here, before any of the payment path's attribution runs. They share the inbox, the fencing and the backoff, and nothing else: a payment credits a deposit and a reversal debits one, so the checks that bound them are different in every particular.
- `}`: The payment path below.
- `s.metrics.InboxProcessed.WithLabelValues("unattributed").Inc()`: Not ours. One Stripe account can serve more than this service, so this is a normal outcome rather than a failure — the donor makes the same call (`route`'s `"unknown"` outcome). Marked processed so it stops being retried, with no command recorded.

  This is the PAYMENT path's answer, and B4a's reversal path deliberately does not share it: an unattributable payment is somebody else's product, while an unattributable withdrawal is money leaving our account.
- `if err := provenanceAgrees(dep, billing.ProviderPaymentFacts{`: The payload's provider ids are COMPARED against the ones already bound to the deposit, before anything else looks at the event.

  They are never USED for money — the credit rests on an authoritative re-read — but a disagreement has no innocent reading: two different charges (or intents, or sessions) for one deposit means either two payments, of which we would be acting on one and ignoring the other, or an event from somewhere else. The previous shape discarded the disagreement silently through a `coalesce(stored, new)`, which is the safe half and the quiet half.
- `if class.ReReadRequested {`: MP-16: a provider whose payment object outlives a failed attempt announces a failure as a RE-READ REQUEST, never as a status. The deposit's own provider object is re-read through the ordinary reconcile — the same routine the sweep and the redirect leg use for a deposit that has one — and FAILED / CANCELLED are written only from that authoritative read.

  `reconcileExisting`, deliberately, rather than the sweep's `Reconcile`: an event must never be allowed to CREATE a way to pay, and a deposit with no provider object is refused here exactly as a paid claim on one is.
- `if class.PaidClaim || how == resolvedByMetadata {`: EVERY stored claim that asserts a payment, and EVERY attribution that only metadata could make, converges here: ask the provider what is true now, on the object this deposit already owns.

  The two used to be separate special cases — an operator replay re-read the provider, and a metadata-only credit did too — and both were too narrow. A backlogged event, an event retried after a transient failure and a redelivery are all just as stale as a replay, and a metadata-only attribution could still advance a STATUS or bind a provider id from a payload even though it was not trusted to credit from one.
- `if class.StatusHint != "" {`: A non-paying event resolved through one of OUR unique provider-id columns. That attribution is unforgeable, so the payload's own status hint is trustworthy enough to record — including the provider's failure code, which an authoritative session read does not carry.

  The monotone transition is what makes a LATE failure event harmless — it cannot regress a SUCCEEDED deposit, and the refusal is recorded rather than retried.
- `s.metrics.InboxProcessed.WithLabelValues("regression_refused").Inc()`: The transition was refused as non-monotone. This is the "late failure cannot regress SUCCEEDED" gate firing, and it is the CORRECT outcome — so the event is processed, not failed.

### `Service.finish`

finish is the one place an event is marked processed, so every outcome travels with the row rather than only with a metric.

### `errDisputePortMissing`

errDisputePortMissing is what a dispute or refund event gets on a deployment whose store predates B4a's schema.

RETRYABLE rather than terminal: the resolution is a deploy or a migration, and the event must still be there when it lands. Recording it as handled would discard a chargeback.

### `Service.applyFromProvider`

applyFromProvider resolves an event by ASKING THE PROVIDER, never by trusting the payload, and never by creating anything.

Three properties, each replacing a specific defect:

- it CONFIRMS. The stored payload is what the provider said once; a session's `payment_status` stays `paid` through a refund and a dispute, so a credit taken from stored bytes can move money Stripe has already reclaimed into a write-once credit nothing downstream can undo.
- it does not CREATE. The previous version called the sweep's reconcile, which for a deposit with no session re-drove the checkout — so an event asserting a payment could mint a new payable session for a purchase nobody had paid for. That is the single worst shape available: an assertion of payment producing a way to pay.
- it records the settlement command only if the deposit is ACTUALLY credited. The command names an economic effect (`deposit:<id>:credit`), and stamping it on an event that credited nothing claims an effect that did not happen — which is exactly what the inbox is read for during an incident.

- `if err := s.metadataAttributionAllowed(dep, billing.ProviderPaymentFacts{`: Metadata may LOCATE a candidate; it may not authorise a mutation. The gate wants the product binding, a matching subject, and a provider object this deposit already owns to converge on.
- `command, outcome = billing.DepositCreditCommand(dep.DepositID), billing.OutcomeCreditReplayed`: Already credited before this event. Still the credit command — the event IS a notification of that economic effect — but a replay of it.
- `s.metrics.InboxProcessed.WithLabelValues("paid_claim_unconfirmed").Inc()`: The payload claimed a payment and the configured provider account does not report one. That is not a state to file away as handled: either the claim is not ours (a foreign object naming our deposit) or the provider's own view is lagging, and the two need to be told apart by a human.

  It is RETRYABLE rather than terminal, because a lag resolves itself and a forged claim will keep failing — and a failing event is exactly what the stuck-inbox age alert and the ops listing are for.

### `Service.failEvent`

failEvent records a failure and schedules the retry.

A TERMINAL failure gets a far-future next attempt rather than being marked processed: `failed` with no imminent retry is exactly the state the ops surface is for, and marking it processed would hide a payment that disagrees with its quote — the one thing that must never be hidden.

- `if floor := s.now().Add(6 * time.Hour); next.Before(floor) {`: A WAIT, not a failure, and it is not woken by a timer: the transaction that gives a dispute its terminal verdict marks this deposit's deferred events due immediately (`wakeDeferredWithdrawals`). A verdict is the only thing that can change the answer, so the verdict is what schedules the retry.

  This floor is therefore the SAFETY NET for a wakeup that never happens, and a safety net can be slow. Six hours bounds the cost at four attempts a day per blocked withdrawal for the life of a chargeback, instead of the ninety-six the ordinary 15-minute cap would produce — for an event whose answer cannot change in between.
- `next = s.now().Add(6 * time.Hour)`: Far enough out that the sweep does not spin on it, near enough that a fix deployed today is picked up without an operator having to press replay. The ops surface still lists it immediately, because that query is by AGE and not by next-attempt time.
- `log.Info().Str("event_id", ev.ProviderEventID).`: The event moved on while we were failing it. Whoever holds it now owns its state, and overwriting theirs with our backoff is the thing the fence exists to prevent — most sharply when "whoever" is an operator replay, which would otherwise look like it did nothing.

### `fenced`

fenced reports whether an error is the inbox's lost-claim refusal.

## metrics.go

Package deposits is B3's application layer: the deposit purchase flow, the provider inbox, the settlement command and the reconcile-until-terminal scanner.

It sits between the HTTP handlers and the two ports it composes (billing.DepositStore and billing.PaymentProvider) because the flow is not a single store operation and is not HTTP-shaped either. Putting it in a handler would make the scanner — which has no request — either duplicate it or import the handler package.

The writers the background loops use

They hang off the Service rather than off Metrics so a caller cannot reach a nil collector: the Service is what the worker holds, its `metrics` field is optional at construction (a test may build one without), and a nil check in three helpers is cheaper than one in every loop.

### `Metrics`

Metrics are the counters and gauges the design asks for ("age-based alerts (log + metric)").

They are struct fields rather than package-level `promauto` variables so a test can build a second instance without a duplicate-registration panic, and so the registration point is visible at construction.

### `Metrics.DepositsCredited`

DepositsCredited counts settlements that ACTUALLY applied an effect, labelled by whether the call was the first or a replay. The replay count is the interesting one: a healthy system has many (redelivery is normal), and a system with zero is one where redelivery is not being exercised.

### `Metrics.InboxProcessed`

InboxProcessed counts inbox outcomes by result.

### `Metrics.VerificationRefused`

VerificationRefused counts payments refused by the exact-match check, labelled by which field disagreed. This is the counter that must stay at zero: every increment is either an attack or a bug in the quote path.

### `Metrics.StuckInboxEvents`

StuckInboxEvents is the age-based alert signal for the inbox.

### `Metrics.NonterminalDeposits`

NonterminalDeposits and OldestNonterminalAgeSeconds are the age-based alert signals for the sweep. The COUNT alone is not enough — a steady count of ten young deposits is healthy and a count of one three-day-old deposit is not — so the age travels beside it.

BOTH come from a dedicated aggregate query and never from the sweep's page . Computed from the page they were worst exactly when they mattered: the page is LIMITed and ordered by backoff deadline, the oldest deposit has failed the most times and therefore has the largest deadline, so a backlog pushed the oldest rows off the page and the age gauge reported the age of the NEWEST ones. The signal systematically missed the rows it exists to find.

### `Metrics.ParkedDeposits`

ParkedDeposits and OldestParkedAgeSeconds are the same pair for the deposits the machine has GIVEN UP on.

Parking takes a deposit out of every automatic sweep, which is correct — an alert that fires every fifteen minutes about a condition only a human can change is an alert that gets filtered — but it also took it out of every gauge, so the one deposit guaranteed to need a person was the one nothing counted. A customer had paid, or was about to, and the queue holding their payment was invisible.

The age is measured from `parked_at`, not from `created_at`: this pair answers "how long has a payment been waiting for a human", and the entry event is already reported by `tokevo_billing_checkout_redrives_parked_total` and its log line. The gauges are the standing depth; the counter is the arrival. Nothing here logs per pass, deliberately — see the note above about alerts that repeat.

### `Metrics.ReconcileSweeps`

ReconcileSweeps counts sweep runs by kind and outcome, including the `skipped_lock` case: a sweep that never acquires its lease looks identical to a healthy one in every other metric.

### `Metrics.JobPanics`

JobPanics counts background cycles that PANICKED and were recovered, by job.

It is the observable half of [Worker.runCycle]'s recover. Without it the choice was between a panic that kills the whole billing process — the loops share it with the HTTP listener — and a recover that hides a loop crash-looping on one poisoned row. Any non-zero value is a bug in this service, so the alert is on the counter existing at all rather than on a rate threshold.

### `Metrics.JobLastSuccess`

JobLastSuccess is when each background job last completed a clean pass, as a unix timestamp.

It is the one signal that survives every failure path in the sweep: every other deposit signal is a GAUGE, and a gauge that is not written keeps its last value — so a subsystem that has not run for six hours reports exactly the numbers it reported when it was healthy. There is no threshold on a stale gauge that could tell the two apart. This timestamp can, and it is therefore the metric the staleness alert is keyed on (see ee/docs/billing-settlement-observability.md §5).

LABELLED BY JOB, and there are two families of label: the four LOOPS (`inbox-drain`, `deposit-scan-short`, `deposit-scan-full`, `auto-topup`), which stamp only when the whole cycle came back clean, and the four PASSES inside the full sweep (`deposit-sweep`, `inbox-sweep`, `dispute-sweep`, `refund-order-sweep`), which stamp individually because as of E4 one of them failing no longer stops the others.

It is per-PROCESS, and the lease means only one replica does the work on any given tick — so the alert has to read `max by (job)` across replicas. A per-instance staleness alert pages for every replica that correctly lost the lease.

### `Metrics.TerminalGraceRevisits`

TerminalGraceRevisits counts deposits the sweep re-read because they were negative-terminal and still inside the late-settlement window. It is the COST of that window, and it is published so the cost is visible before somebody widens the window.

### `Metrics.LateSettlements`

LateSettlements counts payments credited by a grace-window revisit — money that the provider had already refused, that settled anyway, and whose success notification never arrived. It is the window's YIELD.

Both counters exist because either one alone is uninterpretable: revisits with no settlements means the window is pure cost, and settlements with no visible revisit count means nobody can size the window against its price.

### `Metrics.MetadataRecoveries`

MetadataRecoveries counts settlements that could only be attributed through the provider's metadata, by outcome — attempted, confirmed, or the specific reason they were refused.

The refusal labels are the interesting ones and they are not interchangeable: `binding_invalid` is a foreign object claiming our deposit id (an attack, or a webhook secret paired with the wrong account's API key), while `no_secret` is our own configuration refusing a legitimate payment. One is a page and the other is a deploy, and a single counter would make them indistinguishable on a dashboard.

### `Metrics.RedrivesParked`

RedrivesParked counts deposits whose crashed checkout create was NOT re-driven because the provider's idempotency retention had lapsed. Each one is a deposit waiting on a human, so a non-zero rate is an operational signal rather than a debugging one.

### `Metrics.CandidateSessions`

CandidateSessions counts operator-supplied checkout sessions by outcome — attempted, recovered, or the reason they were refused.

`binding_invalid` is the label that matters: it is what a mistyped id and a deliberate attempt to attach somebody else's payment look like, and it is the one an operator wants to see the first time rather than the fifth.

### `Metrics.Disputes`

Disputes counts dispute settlements by outcome (B4a). The `unattributable` label is the one that pages: a chargeback we cannot place against any deposit is money leaving the account with no customer behind it.

### `Metrics.ExternalRefunds`

ExternalRefunds counts refunds issued outside our refund flow, by outcome.

### `Metrics.RefundOrdersInFlight`

RefundOrdersInFlight, RefundReservedAmount and RefundOldestInFlight are the refund sweep's alert signals, published from RefundGauges' aggregates for the reason the dispute gauges are: a count off a capped listing stops growing at the cap and reports a healthy number for an unhealthy backlog. The age gauge is what pages; the counters below are the shape-of-traffic view.

### `Metrics.Refunds`

Refunds counts our own refund saga's steps by outcome (B4b): reserved, refused, settled, settle_replayed, redriven, recovered_lost_response, converged_already_refunded, superseded_by_other_refund, provider_pending, provider_unavailable, cancelled. The paging signal stays the ops queue's age gauge; this is the shape-of-traffic view.

### `Metrics.DisputeLossExposure`

DisputeLossExposure and DisputeLoss are the two loss meanings, kept apart.

EXPOSURE moves when a chargeback withdraws more than the deposit's remaining reversible exposure — our fee, plus anything an earlier reversal already took — and it is a BOUND on what could be lost if the dispute stands. REALIZED moves only when a dispute is LOST, because winning one returns the gross withdrawal, fee included.

Plan r5 note 2 makes the distinction contract: an estimate must never be aggregated as a realized loss. One counter for both would have reported a realized loss for every open chargeback — including the ones we go on to win, and including a dispute first seen as WON that lost nothing at all.

Both are separate from anything a customer owes, for the same reason: a dashboard that could add them together is how a platform loss gets reported as revenue at risk from customers.

### `Metrics.ExternalRefundLoss`

ExternalRefundLoss is realized platform loss from a refund issued OUTSIDE our refund flow, and it is a third counter rather than a third writer of DisputeLoss.

Both figures are realized and neither is customer debt, so folding them together looks harmless — and it is exactly wrong during the incident the counters exist for. `DisputeLoss` answers "how much did we lose to chargebacks", which is the number that decides whether to change the fraud rules, contest more disputes, or accept the network's monitoring programme. This one answers "how much did we give back at our own initiative", which decides nothing of the kind — a dashboard refund is a support decision, and its uncovered part is mostly our own fee. One counter for both makes a week of generous refunds read as a chargeback surge.

Realized rather than exposure: a refund is a decision, never given back (see the deferral note in the ledger's ApplyExternalRefund), so unlike an open dispute there is no verdict that could return it.

### `Metrics.OpenDisputes`

OpenDisputes, OldestOpenDisputeAgeSeconds and FrozenWallets are the B4a alert signals.

The count and the age travel together for the reason the deposit sweep's do: a steady count of two young disputes is a business fact, and one three-week- old dispute is a wallet that has been unable to trade for three weeks. FrozenWallets is beside them because a frozen wallet is the CUSTOMER-visible consequence, and it is the number an operator is asked about.

### `Metrics.AutotopupRuns`

AutotopupRuns counts auto top-up attempts by outcome (P2): charged, declined, replayed, error, disabled. AutotopupDisabledWallets is the number of policies the MACHINE switched off — each one a customer who asked to be protected from running out and is not.

### `Metrics.DisputeDiscoveryTruncated`

DisputeDiscoveryTruncated counts discovery passes that could not advance their watermark, by provider and why: `budget` (the window halves), `provider_error` (the listing failed) or `settlement_error` (an item could not be settled, while remaining items were processed). Each reason is counted once per provider pass; item failures have their own item outcome.

### `Metrics.DisputeDiscoveryWatermarkAge`

DisputeDiscoveryWatermarkAge is how far the discovery watermark lags the pass clock, per provider. With the shrinking rule a lag past 2×FullSweepInterval + 7 days means discovery cannot complete even small windows; that is what the stuck alert reads.

### `Metrics.DisputeDiscoveryItems`

DisputeDiscoveryItems counts discovered disputes by provider and outcome (`settled`, `unattributable`, `error`).

### `NewMetrics`

NewMetrics builds and registers the collectors.

### `Service.markJobSuccess`

markJobSuccess stamps a job's liveness timestamp. It is called ONLY on a pass that came back clean — a failed pass leaving the previous value in place is what makes the staleness alert work.

### `Service.countJobPanic`

countJobPanic records a recovered cycle panic. See [Worker.runCycle].

### `Service.countSweep`

countSweep records one sweep-cycle outcome.

## paymentmethods.go

Saved cards (plan P2).

Stripe is the authority on which cards a customer holds; this service keeps a projection so it can answer two questions the provider cannot — whose wallet a card belongs to, and which card the auto top-up job may charge. So every read RECONCILES the projection against the provider's list first, and every write goes to the provider first and to the projection second: a projection that disagrees with the provider is corrected by the next read, while a provider that disagrees with the projection is a card the job charges that the customer removed.

### `paymentMethodPortMissing`

paymentMethodPortMissing is the 503 for a deployment whose store predates the current schema.

### `SetupIntentResponse`

SetupIntentResponse is what POST /v1/billing/payment-methods/setup-intents answers.

### `SetupIntentResponse.Provider`

Provider names the adapter the browser has to drive for this setup (MP-11).

### `SetupIntentResponse.CustomerID`

CustomerID is the provider customer the setup belongs to. The Airwallex drop-in needs it beside the customer's client secret in recurring mode; Stripe's Payment Element does not, and it is empty when unknown.

### `Service.CreateSetupIntent`

CreateSetupIntent starts saving a card: the browser confirms the intent with Stripe.js, and `setup_intent.succeeded` (or the next list read) records the card here.

Idempotent on (subject, client key): a retry answers 200 with the SAME intent, re-read from the provider. The claim is written BEFORE the provider is called, so a crash between the two is recovered by presenting the persisted key again.

- `provider, err := s.defaultProvider()`: A card is saved at the DEFAULT provider (MP-5): a setup names no card, so nothing else can decide. The claim records the provider, so a replay reads the stored setup back from the adapter that created it.
- `claim, replayed, err := s.paymentMethods.ClaimSetupIntent(ctx, subjectID, key, provider.Name(),`: The claim first, so the persisted idempotency key exists before anything external happens. A replay reads the stored intent back from the provider.
- `if provider, err = s.providerNamed(claim.Provider); err != nil {`: The default changed since the claim was written. The claim's provider wins: its idempotency key was presented there.
- `if claim.Closed(provider.IdempotencyPolicy(), s.now()) {`: An UNBOUND claim: the first attempt, or a retry after an ambiguous one (MP-10). After the attempt bound, outside the provider's documented window, the claim is CLOSED rather than parked — a setup is a browser interaction with a fresh client key each time, so there is nothing to recover and the client is told to start a new one.
- `in := billing.CreateSetupIntentInput{`: The PERSISTED body when there is one, or this attempt's, persisted before the call: a retry presents the provider the bytes the first attempt used under the same key, never a rebuilt body.
- `if claim.Attempts > 0 {`: A retry after an ambiguous create first asks the provider for a setup carrying our operation tag and adopts it, before presenting anything.
- `if _, aerr := s.paymentMethods.RecordSetupAttempt(ctx, subjectID, key); aerr != nil {`: The attempt is counted BEFORE the call, so a crash mid-call counts.

### `setupLookup`

setupLookup is the optional adapter surface for a provider that can list a customer's setups (consents) and recognise ours by the operation tag it wrote. A provider without it re-presents the persisted body.

### `Service.ListPaymentMethods`

ListPaymentMethods answers from the providers, reconciling the projection on the way — PER (provider, customer). A wallet with no customer at any provider has no cards and asks nobody.

Each configured provider that holds a customer for the wallet is asked in turn, and the snapshot handed to the store is filtered to THAT provider's cards, so a provider whose listing fails (or is unavailable) leaves ITS cards exactly as they were while the other provider's listing still reconciles. The failure is returned if any bound provider could not be read. The response cannot claim a complete, current listing while one provider is unavailable.

- `known, err := s.paymentMethods.ListPaymentMethods(ctx, subjectID)`: The projection's attached set is read BEFORE any provider is asked, and only those rows may be detached by the reconcile below: a card the webhook records while a provider's list is in flight is absent from that list without having been removed, and detaching it would be final. See the store's ReconcilePaymentMethods for the full sequence.
- `attached = out`: ReconcilePaymentMethods returns the wallet's complete cross-provider list after reconciling this provider, not just this provider's cards. Replace the previous snapshot; appending would duplicate other cards.

### `Service.SetDefaultPaymentMethod`

SetDefaultPaymentMethod makes one of the subject's cards the default, at the provider first (only when ProviderDefaultCard is supported) and here second. Airwallex has no provider mirror. A failed local write after a Stripe mirror can leave its cosmetic default stale; auto top-up reads only our local row.

### `Service.mirrorProviderDefault`

mirrorProviderDefault mirrors OUR default onto the card's provider customer, when that provider has a customer-level default at all (MP-13). Tokevo's own `payment_methods.is_default` is what the job reads either way.

### `Service.DetachPaymentMethod`

DetachPaymentMethod removes a card: the rule check first (so a refused detach never reaches the provider), then the provider, then the projection — the store runs all three under a per-subject card lock and records the detach under the wallet lock only AFTER the provider answered, so a refused or failed detach leaves both sides as they were and a successful one leaves them agreeing, without the wallet's money lock ever being held across the call.

- `if s.autoTopup != nil {`: The last-card rule, checked before anything is written or asked. The store re-checks it under the wallet lock and that copy is the authoritative one; this is the early, loud copy that spares the common refusal a transaction.
- `provider, err := s.providerNamed(pm.Provider)`: The provider is detached by the store, under its card lock: see the port's contract. Doing it here first meant two racing DELETEs on a two-card wallet both reached the provider and only one reached the projection.

  The card lock is held across the provider call, and that window is bounded here so a hung provider cannot hold up the customer's next card change indefinitely. It is NOT the wallet row lock: deposits, purchases, authorizations and auto top-up claims on the wallet proceed while the provider answers. The other half of the window is a LOCAL write failing AFTER the provider has detached: the row says attached for a card the provider no longer holds, and the caller sees an error. That state is self-healing — the provider's `payment_method.detached` webhook and the next list read's reconcile both mark the row detached — and it is the right direction to be wrong in: an attached-looking card that cannot be charged fails a charge loudly, where a detached-looking card the provider still held would have charged silently.

### `providerDetachTimeout`

providerDetachTimeout bounds the provider call the store makes while holding the subject's card lock. Ten seconds is several times a healthy detach and a small fraction of what a hung transport would otherwise hold that lock for.

### `providerCustomerReader`

providerCustomerReader is the per-provider customer binding read (`wallet_provider_customers`). Discovered on the concrete store; a store that predates the table answers from the wallet's Stripe mirror column.

### `Service.customersOf`

customersOf reads the wallet's bound customers, one per provider, without creating any.

### `Service.walletOf`

walletOf reads the wallet through the store's wallet reader, which the concrete store has and the B3 fakes do not.

### `Service.handlePaymentMethodEvent`

handlePaymentMethodEvent is the drain's P2 branch: a setup intent that succeeded, or a card that was detached.

Both RE-READ the provider rather than trusting the payload, and both resolve the wallet through the customer id we bound — never through metadata. A card whose customer is not one of ours is somebody else's product on the same account and is recorded as unattributed, exactly as a foreign payment is.

- `switch class.PaymentMethodAction {`: The drain switches on the DOMAIN's action, never on a provider event name (MP-6).
- `si, err := provider.ReadSetupIntent(ctx, class.SetupIntentID)`: attach: re-read the setup, then the card it attached.
- `if perr := provider.SetCustomerDefaultPaymentMethod(ctx, customerID, pm.ProviderPaymentMethodID); perr != n...`: Mirror the first card onto the customer so the dashboard agrees with us.

### `Service.handlePaymentMethodDetach`

handlePaymentMethodDetach marks the card the event names detached.

When the event names the chargeable handle we store (a Stripe `pm_` id, an Airwallex consent id) the row is marked directly. When it names an id we do NOT store (an Airwallex `mtd_` payment method), the adapter has set CustomerID and the affected consents are resolved through the provider — the customer is first resolved to OUR wallet through the binding we wrote, each consent is re-read, and only one the authoritative read reports gone is marked; the event's own claim is never enough.

- `subjectID, err := s.paymentMethods.ReadSubjectByProviderCustomer(ctx, provider.Name(), class.CustomerID)`: The customer we do not hold is an unattributed event, as today.
- `continue`: A present but unusable consent (PAUSED/PENDING/REQUIRES_\*) stays attached. Only the authoritative gone signal (empty ID, unusable) permits detachment; the event's claim alone is not enough.

### `detachedMethodResolver`

detachedMethodResolver is the optional adapter surface for a provider whose detach event names an id this service does not store.

### `detachedMethodResolver.ChargeableHandlesForDetachedMethod`

ChargeableHandlesForDetachedMethod lists the chargeable handles (consents) of a customer that are backed by the named provider payment method.

## quotereview.go

### `Service.Quote`

Quote has no provider calls or financial writes. Recovery reads the original quote before consulting today's schedule, including after a lost POST response.

## recover.go

Recovery: the paths that exist because a crash, a lost response or a bounded window left a deposit somewhere no ordinary settlement can finish.

They are separated from the settlement command deliberately. Everything in settle.go answers "is this payment real, and has it been credited"; everything here answers "what is safe to DO about a deposit whose provider state we do not have" — and the two questions have different failure modes. A mistake in the first credits the wrong money; a mistake in the second CREATES a way to pay, or hands an operator a button that changes nothing.

Three rules hold across the whole file:

- only the SWEEP may create a checkout session, and only for a deposit that never had one. No event and no operator action can.
- a re-drive presents the PERSISTED request body under the PERSISTED idempotency key, or it does not happen at all.
- a deposit leaves the parked state only when verified evidence arrives, and it leaves it in the same transaction that accounts for the money.

### `Service.ReconcileNow`

ReconcileNow is the OPERATOR's re-read, and it is the recovery path for the two states the machine deliberately will not resolve on its own: a parked deposit, and a payment that settled after its grace window closed.

Neither is reachable by waiting, and a manual close is not a substitute — a close records that a human stopped asking, credits nothing, and turns a recoverable payment into an abandoned one with paperwork. This asks the provider, right now, ignoring every backoff and window, and credits if the money is there.

\# Why it takes a candidate session

EVERY automatic park originates from a deposit with no recorded checkout session — that is the condition that makes a re-drive unsafe in the first place. So a re-read that could only ever look at the deposit's own recorded object would refuse every parked deposit for exactly the reason it was parked, and the operator would learn nothing. "No session recorded" is a fact about OUR row, not about the provider: the whole premise of the ambiguous-success case is that a session may well exist there with its response lost.

What an operator can do that no automatic path can is FIND it — in the Stripe dashboard, by customer, by amount, by time — and that is what this parameter carries. The candidate is not TRUSTED: it is re-read through our own credential and has to prove itself with the product binding before anything is bound or credited (see [Service.settleCandidateSession]).

It cannot CREATE, with or without a candidate. An operator asking about a payment is not authorising a new payable session.

- `if candidate != "" {`: An intent-anchored deposit has no session to recover. A candidate session offered for one is a category error, refused rather than ignored.
- `if candidateIntent != "" {`: The deposit already owns an intent, so a candidate can only agree with it (see the session branch below for why).
- `return dep, &billing.ProtocolError{`: Parked with no intent: a create whose response was lost, on a provider whose idempotency retention does not make a re-drive safe (MP-10). Only an intent the operator found at the provider can move it.
- `return s.redriveCheckout(ctx, dep)`: Not parked and no intent: the ordinary re-drive under the persisted key, which parks it if the provider's window does not allow one.
- `if perr := provenanceAgrees(dep, billing.ProviderPaymentFacts{`: The deposit already owns an object, so a candidate can only agree with it. One that disagrees is the same hazard as a payload that disagrees and gets the same refusal — an operator typing an id is no more authoritative than a webhook carrying one.

### `Service.settleCandidateSession`

settleCandidateSession recovers a parked, session-less deposit from a provider object an operator found during review.

\# What has to be true before anything is written

The candidate arrives as a bare id typed by a human, which is the weakest provenance in the system — weaker than a signed webhook. So it proves itself the way a metadata-only claim does:

1. it is RE-READ through the configured provider credential, so the object and its money are in the account we control;
2. it carries the PRODUCT BINDING for THIS deposit — the HMAC over (deposit, subject, gross, quote version) written at session creation. This replaces the convergence requirement the metadata path uses and this deposit cannot satisfy: with no recorded object to converge on, the tag is the only thing left that a foreign object cannot produce. A mistyped id, another deposit's session and another product's session are all refused by it;
3. it passes the ordinary verification with no tolerance — authoritative paid status, exact amount, currency, both livemode flags, subject, deposit id, and no refund or dispute.

Only then is anything written, and the write is ONE transaction: the settlement command binds the verified session, clears the park and credits the ledger together (see the store's SettleDeposit). Any failure at any step leaves the deposit exactly as it was — parked, uncredited, unbound — because a half-done recovery is worse than none: a session bound to a deposit whose payment nobody confirmed is a provenance claim with nothing behind it.

- `return dep, err`: A provider failure is not a verdict. It is retryable, the deposit stays parked either way, and the operator can simply ask again.
- `return dep, cerr`: Includes every verification refusal and the UNIQUE violation for a session already bound to another deposit. Nothing was written.
- `return refuse("the provider reports it as unsettled, so there is no payment to "+`: Verified as ours, and not paid. There is nothing to recover: the customer never completed it. The deposit stays parked and the operator's remaining verb is the audited close — which is the correct one, because no money exists to account for.

### `Service.settleCandidateIntent`

settleCandidateIntent recovers a parked, intent-less deposit from a payment intent an operator found at the provider.

The proof is the one the candidate-session path demands — re-read through our own credential, the product binding for THIS deposit in the object's metadata, then the ordinary exact verification — with ONE deliberate difference: a candidate intent that verifies but is UNPAID is BOUND (intent stamped, park cleared) rather than refused. Binding is what lets the abandonment path cancel it at the provider after the checkout TTL, and what lets a payment that lands on it later be credited; a session, by contrast, cannot be cancelled by us and expires on its own, which is why the session path refuses an unpaid one.

- `return dep, err`: A provider failure is not a verdict; the deposit stays as it was and the operator can ask again.
- `if facts.AmountTotalMinor != dep.Quote.GrossMinor || !strings.EqualFold(facts.Currency, dep.Quote.Currency) ||`: Verified as ours and not (yet) paid: BIND it. The exact checks a credit would make, made now, so a wrong-amount intent is never bound to this deposit.
- `PaymentIDMustAgree: true,`: THE ROW MUST NAME THIS INTENT, atomically with the bind and the park clear: a second verified candidate — a retried reconcile, two operators, a concurrent recovery — loses to the intent bound first and the store changes NOTHING for it, answering the B3-provenance refusal that names both intents and the possible second payment. Checked in the statement rather than after it, because a refusal issued after the update would describe a park that had already been cleared.
- `return updated, nil`: Terminal-refused and (by the predicate) bound to THIS intent: the deposit already moved on from it (a webhook credited or cancelled it). Nothing to bind.
- `return updated, billing.ErrInternal("the candidate bind returned a row naming another payment intent", nil)`: Unreachable with PaymentIDMustAgree; kept as the invariant's statement.

### `Service.expectsPaymentIntent`

expectsPaymentIntent says whether a deposit's provider object is (or, when nothing is recorded yet, will be) a payment intent rather than a hosted session. The RECORDED anchor decides when there is one; a deposit whose create lost its response records none, and for it the kind and the provider decide — an Elements purchase, and any purchase at a provider with no hosted sessions (Airwallex), mint intents; a hosted checkout at a session provider mints a session. Without this, an intent-less deposit fell into the session branch and the operator's candidate intent could never reach it.

### `Service.redriveCheckout`

redriveCheckout re-creates a session for a deposit that never got one.

- `if dep.Kind.AnchoredOnPaymentIntent() {`: The kind decides which create is re-driven; both present the PERSISTED body under the PERSISTED key.
- `if pe := billing.AsProtocolError(err); pe != nil && pe.Code == billing.CodeOperatorReview {`: A re-drive that cannot present a byte-identical body is not retryable, so it is parked rather than looped on. Every other provider failure (a timeout, a 5xx) stays retryable and is left to the backoff.

### `Service.park`

park hands a deposit to an operator and makes the alert an EVENT.

The previous shape refused, logged and left the row in the sweep, so the same unsafe decision was re-made and the same page re-fired on every pass — every fifteen minutes, about a condition only a human could change. An alert that repeats forever is an alert that gets filtered, which is how the loudest possible failure becomes invisible.

So the state is recorded, the sweeps stop visiting it (the eligibility query excludes `parked_at IS NOT NULL`), and the log fires once — on the transition. The returned error is still the terminal one, so the caller records the outcome; the deposit just will not come back on its own.

- `log.Error().Err(perr).Str("deposit_id", dep.DepositID).`: Could not record the park. Return the ORIGINAL cause — the park is bookkeeping, and reporting a storage failure would hide why the deposit stopped in the first place.

### `createInFlightGrace`

createInFlightGrace is how long after the deposit row was written its first provider create is presumed still running. It matches confirmInFlightGrace.

### `Service.redriveAllowed`

redriveAllowed decides whether re-presenting the persisted provider idempotency key is still SAFE.

The persisted key is what makes a crashed session create recoverable: the retry presents the same key and the provider replays its own answer instead of creating a second session. That guarantee has an expiry, though, and it is the PROVIDER's — Stripe keeps an idempotency key for 24 hours. Past it the key is just a string, and the "retry" becomes an unconditional create.

The failure that makes this worth a gate is specific. Suppose the original create actually SUCCEEDED and the crash happened before the response was recorded. Inside the window a re-drive returns that same session, and everything converges. Past the window it creates a SECOND live session for one deposit — two chances to pay — and the deposit's session column is write-once, so a customer who pays on whichever session did not get recorded presents a session id that disagrees with the bound one. The verification refuses, and the money is taken with no credit. A retry that looks like recovery is the worst possible shape for that bug.

So past the window the machine stops and PARKS the deposit: it leaves every automatic sweep, the page fires once on entry rather than on every pass, and an operator resolves it with the audited re-read action (or a close, if the payment turns out never to have happened).

The interactive first create is not gated here, but it can be OVERLAPPED: the row is committed before the provider is called, so a duplicate request or the short scan can arrive while that call is still running. Until createInFlightGrace has passed the answer is therefore "in progress", and the row is left alone. Parking it then would hide a deposit that is about to become payable from every sweep.

- `policy := provider.IdempotencyPolicy()`: The PROVIDER's window (MP-10), declared by its adapter. Zero means the retention is undocumented, and an undocumented window is no window: the deposit parks once its create can no longer be running, rather than being re-driven on a guess about how long the provider remembers.
- `Terminal: true,`: Terminal: waiting does not help, and every further attempt would make the same unsafe decision.

### `Service.purchaseOperationFor`

purchaseOperationFor recovers the persisted Stripe idempotency key.

The key is what makes a re-drive safe, so it is read from the row rather than recomputed — even though [billing.CheckoutIdempotencyKey] would give the same string today. Recomputing it would mean a future change to the derivation silently orphans every in-flight deposit's Stripe idempotency space, and that is the failure mode the column exists to prevent.

## refundorders.go

Our own refunds: full-only, unused, admin-triggered, 24h.

\# The shape, and why it is a saga rather than a call

A refund crosses out of this process in the middle of itself, so the flow is four durable steps with the provider between the second and the third:

1. RESERVE — one wallet-locked transaction evaluates all twelve conditions against rows read under the lock, marks the lot REFUND_PENDING and writes the order PENDING. Nothing has left the building yet, so a crash here costs nothing but a reservation a cancel releases.
2. REQUEST — the order moves to PROVIDER_REQUESTED \*before\* the provider is contacted. This is B3's PENDING-before-provider, and the reason is the same: a crash during the call must leave a row that says "we may have asked", because a row that says "we were about to" would be resumed by asking again.
3. ASK — the persisted request body, replayed verbatim, under the persisted idempotency key.
4. SETTLE or FAIL — one `refund_debit` and a consumed lot, or a released reservation and a reason.

\# What resolves a crash between 2 and 4

The CHARGE's COMPLETE refund list, re-read from the provider — not the idempotency window, not the settled refunds only, and not a local guess. Four answers and each one has exactly one safe action; see refundrecovery.go, which implements them.

- a refund object on the charge, of our amount, TAGGED with this order → it is definitively ours; bind it whatever its status.
- an unclaimed SETTLED refund of our amount, unambiguously one → adopt it. (Any refund object is claimed by at most one order, enforced by a UNIQUE index, so "adopt" cannot double-count.)
- an unclaimed NONTERMINAL refund of our amount and no evidence of whose it is → we may not create, and we may not bind. The order stays retryable until that refund is terminal, which is a question the provider will answer on its own.
- the charge reports NOTHING refunded and holds no such candidate → the create never happened, so creating is safe whatever the provider's idempotency retention says.

Anything else — money has gone back and none of it can be ours — FAILS the order, releases the reservation, and lets B4a's external-refund path reverse the refund somebody else issued. Failing rather than waiting is the point there: a waiting order holds a reservation, and a reservation makes B4a's reversal undecidable — so an order that parked would deadlock the very path that accounts for the money.

The third answer is the one that took a review to find. `amount_refunded` on a charge counts SETTLED refunds only, so a refund created `pending` leaves it at zero — and a recovery that looked at the settled refunds and the total would see "nothing happened" over a refund that exists, is on its way to the customer's bank, and will be duplicated by a create. That was safe only inside the provider's idempotency retention window, i.e. it was a defect the clock hid.

### `refundPortMissing`

refundPortMissing is what a refund verb gets on a deployment whose store predates B4b's schema.

RETRYABLE rather than terminal, and 503 rather than 500: the resolution is a deploy or a migration, and an admin pressing refund again after it lands should succeed rather than find a permanently-refused deposit.

### `RefundDepositRequest`

RefundDepositRequest is the audited operator verb's input.

### `RefundDepositRequest.OnBehalfOf`

OnBehalfOf is the human the operator acts for, as the request body named them. It is stored on the order and on the audit row beside the actor — never as the actor, which is the verified principal.

### `RefundDepositRequest.RequestedAmount`

RequestedAmount is the decimal string an admin typed, or empty for "the whole refundable principal".

It exists so a partial request is REFUSED BY NAME rather than silently widened to a full refund. A verb that ignored the amount would let an admin asking to give back $10 of a $100 purchase give back all of it, and discover that from the customer.

### `RefundOutcome`

RefundOutcome is what the verb did.

### `RefundOutcome.Created`

Created is true when this call opened the order. False means an order already existed — a retry, or a second admin — and this call drove it forward instead.

### `RefundOutcome.Settled`

Settled is true when this call was the one that wrote the `refund_debit`.

### `Service.RefundDeposit`

RefundDeposit is the audited admin refund (the ops verb).

It reserves, requests and settles in one request when the provider answers immediately, which is the ordinary card case. Everything else — a `pending` refund, a lost response, an unavailable provider — leaves a durable order the resume sweep finishes, and the verb says so rather than pretending to be synchronous.

- `principal := dep.Quote.PrincipalAmount`: FULL-ONLY, enforced at the boundary so the refusal names the rule and the figure. Deferring it to the eligibility list would answer a partial request with "R5_full_remaining_principal", which is true and useless — the caller needs to be told what to ask for instead.
- `ProviderIdempotencyKeySent: sentKeyFor(provider, in.IdempotencyKey),`: MP-10: the key as the adapter will present it, persisted with the order.

### `Service.auditRefundAttempt`

auditRefundAttempt records the operator's ATTEMPT before anything is read.

Before the deposit, before eligibility, before the provider — and the ordering is the whole point. On this verb the REFUSED attempts are the interesting ones (an admin trying to refund a purchase whose credit was spent, or a deposit with no charge bound), and an audit written after the decision records only the attempts that got far enough to succeed. That leaves the ops-audit trail describing a clean history of a verb somebody had been pressing all afternoon.

A failed audit write ABORTS the refund. An unattributable movement of a customer's money is the thing the row exists to prevent, so "we could not record who asked" is not a reason to proceed anyway.

- `amount = raw`: The string the admin TYPED, unparsed. A partial request is refused a moment later and the audit row is the only place the figure they asked for survives.

### `Service.refundRequestFor`

refundRequestFor builds the byte-stable provider request.

Every field comes from the deposit's own immutable state, which is what makes the body reproducible without being recomputed: the order id is minted here (so the idempotency key can be derived before the row exists — B3's trick, applied to the second money-moving call), and everything else is the quote and the bound provider objects.

It does NOT refuse a deposit with no bound charge, and that is a deliberate change of hands rather than a relaxation. The refusal is real and load-bearing — the charge is the object the whole crash-recovery procedure re-reads, so an order that could not name one would have no way to answer "did the refund happen" — but it belongs in the locked admission with the other twelve conditions, not in front of them. Here it made the charge the ONE refund condition that could never be reported beside another, so an admin whose deposit was both unreconciled and whose wallet was frozen learned about one of the two. The body is assembled for admission; a body with no charge is refused before it is inserted or sent.

- `PaymentIntentID: dep.ProviderPaymentID,`: Carried but not preferred; see billing.RefundPaymentInput for why the charge wins here and loses in the donor.
- `Reason:         billing.RefundReasonRequestedByCustomer,`: `requested_by_customer` and nothing else. `fraudulent` adds the card to the provider's block lists, which is a decision about a person rather than about a payment, and it is not one an admin refund verb gets to make implicitly.

### `Service.driveRefundOrder`

driveRefundOrder moves one order as far as the provider's current answer allows.

It is the ONE path from an order to its outcome, and every caller uses it: the operator verb, the resume sweep, and the webhook that finds a refund of ours already settled. A second driver would be a second place a refund can move a wallet, and the two would drift.

It returns the order as it now stands plus whether THIS call settled it, and it is safe to call on a terminal order (it does nothing).

- `if order.ProviderRefundID != "" {`: ALREADY BOUND: the provider named its refund object at some point, so there is nothing to create and the only question is what that object's status is now.
- `if order.State == billing.RefundOrderProviderRequested {`: PROVIDER_REQUESTED with no id is the ambiguous crash. The CHARGE decides; see the file header for the three answers.

### `Service.askProvider`

askProvider makes the call and routes its answer.

- `cancelled, cerr := s.failRefundOrder(ctx, order,`: A TERMINAL provider refusal is the one case where failing the order is honest: the provider will answer identically forever, so the money did not move and the customer's credit is theirs again. Anything else — a timeout, a 5xx, a rate limit — leaves the order PROVIDER_REQUESTED, because "we do not know" must never release a reservation whose refund may have landed.

### `verifyRefundAnswer`

verifyRefundAnswer checks a provider refund before anything is bound to it.

Same discipline as every other provider read in this service: the object we are handed has to be the object we asked about, in our band, for our money. A refund whose amount disagrees with the request is the shape that matters most — it would bind a movement of one figure to a `refund_debit` of another, and LG-7 would then fix the wrong number forever.

\# Why the two "only if present" guards are gone

Both used to read `if res.ChargeID != "" && …`, which is a check that switches itself off in exactly the response shape it cannot otherwise vouch for. A create response whose `charge` was not expanded carried no charge id, so the provenance comparison was skipped and the band comparison with it — and the order settled on an object nothing had tied to our payment. The charge is now REQUIRED (every order this binary can create names one, because the admission refuses a deposit without one), and the band is compared unconditionally, which is possible because the gateway now fills `Livemode` from the configured credential when the response does not expand a charge. Missing provenance must not settle.

It is applied to all three sources of a refund object — the create's answer, a refund ADOPTED off the charge during recovery, and a `ReadRefund` re-read — because each of them can be the last look before a `refund_debit`.

- `return refuse("the persisted request names no charge, so nothing ties this refund to " +`: Unreachable for an order this binary created: the locked admission refuses a deposit with no charge bound, so no request body can omit one. Asserted because the alternative is settling against an object with no provenance.
- `return refuse("the provider's answer names no charge, so nothing ties this refund object " +`: MISSING PROVENANCE DOES NOT SETTLE. An answer that expands no charge is a serialization choice of the provider's, and it may be an ordinary one — but it leaves nothing tying this refund object to the payment we are reversing, and the next step writes a `refund_debit`. The order stays in flight and the recovery path, which reads the charge itself, resolves it.

### `Service.settleFromProviderRefund`

settleFromProviderRefund re-reads the bound refund object and applies whatever its CURRENT status calls for.

The re-read is not optional and it is not an optimisation. A refund can be created `pending` and settle days later (an ACH return, a bank that takes its time) or fail outright, and the status we were handed when we created it says nothing about which. This is the same "the payload names an object, the re-read decides" rule B4a applies to disputes, and a refund's status is exactly as prone to having moved.

- `_, bareRefundID := billing.SplitProviderKey(order.ProviderRefundID)`: The bound id is the QUALIFIED key (MP-3); the adapter is asked with the bare id and its answer is re-qualified before it is compared.
- `if verr := verifyRefundAnswer(order, in, billing.ProviderRefundResult{`: THE FULL VERIFIER, on the re-read too. The id matching is necessary and not sufficient: this read is the last look before a `refund_debit`, so it gets the same amount/currency/charge/band comparison the create's answer gets.
- `rebound, berr := s.refunds.BindProviderRefund(ctx, billing.BindProviderRefundCommand{`: THE NEWEST STATUS IS PERSISTED BEFORE IT IS ACTED ON.

  Re-binding the SAME id with the fresh status is a no-op on the write-once column and an update on `provider_refund_status`, which is the column an operator compares against the provider's dashboard. Without this the row kept whatever status the create returned forever: a refund created `pending` that later failed left a row still reading `pending`, and the only trace of the change was the failure reason on an order the sweep had already cancelled.

### `Service.applyRefundStatus`

applyRefundStatus is the one place a provider refund state becomes an action.

It switches on the MAPPED state (MP-7). An UNMAPPED state is refused, never defaulted — the same rule the dispute bridge follows and for the same reason, doubled here because both defaults are wrong in an expensive direction: treating an unknown status as settled writes a `refund_debit` for money that may not have moved, and treating it as failed releases a reservation for money that may have.

- `s.metrics.Refunds.WithLabelValues("provider_pending").Inc()`: The money has NOT moved yet. The order stays in flight with its refund id bound, and either `charge.refund.updated` or the resume sweep finishes it — which is why the reservation stays too: the credit must not be spendable while a refund of it is on its way to the customer's bank.

### `Service.failRefundOrder`

failRefundOrder releases the reservation and records why.

### `auditRefundSweepSettled`

The two audit actions a MACHINE-initiated step can write. They are separate because the row is the only durable record of what a machine decided about a customer's money, and one name for both outcomes made that record wrong: a `refund_sweep_settled` was filed over every order the sweep CANCELLED, so the trail asserted a settlement for a refund the provider had refused and whose reservation had just been released.

There is deliberately no third action for the neutral pass. A machine that looked and found nothing to do writes nothing — the audit row is written inside the settling or cancelling transaction and only when it applied, so "still pending" leaves no row rather than a row saying nothing happened.

### `Service.machineRefundAudit`

machineRefundAudit is the audit intent a MACHINE-initiated step carries.

The operator verb passes nil, because its own request was already audited before the deposit was even read and a second row would say the same thing twice. The sweep and the webhook pass one, because nothing else would record that a machine, rather than a human, resolved this order — and a row written on a second connection after the commit is lost in exactly the case that matters.

### `persistedRefundInput`

persistedRefundInput decodes the request body the reservation stored before the first provider call, and RE-ASSERTS it against the row it came from.

A missing or unparseable one is a REFUSAL, not a reason to rebuild it. The whole point is that the bytes are the ones the first attempt used; rebuilding them presents the provider a key it remembers with a body it never saw, which is rejected in precisely the ambiguous-success case the key exists for.

The re-assertion is defence in depth, and it is cheap. The reservation verified every one of these fields against the LOCKED deposit before storing them, and the guard trigger makes `provider_request` immutable afterwards — so a disagreement found here is a row written before that check existed, or one written by hand during an incident. Either way the answer is to refuse rather than to present the provider a request the ledger will not match.

## refundrecovery.go

The refund saga's crash recovery: we asked, and we never learned the answer .

Split from refundorders.go on the seam the saga itself draws. That file is the happy path plus the state machine; this one is the single question "what does the charge say, and which of the four safe actions does that license" — which is the part that has to be right when the money has already moved and nothing local records it.

\# Why the settled refunds are not the whole snapshot

The first version of this decided from `charge.SucceededRefunds()` and `charge.AmountRefundedMinor`. Both count SETTLED refunds only, and a refund can be created `pending`:

```text
create a `pending` refund   → the refund object exists at the provider
                              amount_refunded is still 0
                              the settled-refund list is still empty
lose the response           → our order is PROVIDER_REQUESTED, unbound
recover from those two facts → "nothing happened", so create again
```

Inside the provider's idempotency retention that is harmless: the same key replays the same answer and no second refund object appears. Past it the key is forgotten, the "retry" is an unconditional create, and the customer gets their money back twice. So the defect was invisible in every test that ran inside the window — which is every test — and its trigger was a clock.

The fix is to read the COMPLETE list, at every status, and let a nonterminal candidate BLOCK the create even when nothing can bind it. Blocking cannot deadlock: what unblocks it is the provider making that refund terminal, which does not depend on us. The reservation stays in the meantime, which is correct — the credit must not be spendable while a refund of it may be in flight.

Blocking is also NOT the answer when waiting cannot end, and that distinction took a second review to draw: two unclaimed settled refunds of our amount are permanently ambiguous, so an order that blocked on a pending third one would hold its reservation forever AND keep B4a from reversing money that has demonstrably already gone back (B4a defers while any order on the deposit holds a reservation). So ambiguity among the settled outranks the block; see candidatesOnCharge.

\# Two residuals, recorded rather than hidden

- TIME OF CHECK TO TIME OF USE. A foreign refund created between our ReadCharge and our RefundPayment is not visible to this procedure. What bounds it is the provider's own refusal to refund more than the charge holds (`charge_already_refunded`, which converges) plus the idempotency key on our own request; what is NOT bounded is a partial foreign refund landing in that window and leaving our full refund creatable. The result is accounted for — each object gets its own effect or reversal — but the ORDER of the two is luck, and closing the window needs a provider guarantee this port cannot express.
- AN INDEFINITELY PENDING PROVIDER REFUND holds a reservation indefinitely. That is the correct answer to "the money may be in flight", and the escape is the age gauges: RefundOldestInFlight and RefundReservedAmount are aggregates over exactly these orders, so unspendable customer credit shows up with an age rather than silently. What is still owed is an audited operator verb to cancel a reservation the provider will never resolve; today that needs a direct store call.

### `refundCandidates`

refundCandidates is what a charge says about ONE order.

"Candidate" means a refund object on our charge, for our exact amount, that no order already claims. Each half of that is load-bearing:

- exactly our amount, because adopting a refund of a different figure would bind a movement of one amount to a `refund_debit` of another;
- unclaimed, because a refund object belongs to at most one order (a UNIQUE index says so), and adopting one twice is how two orders would each write an effect for one movement of money.

### `refundCandidates.adopt`

adopt is a candidate this order may BIND, with hasAdopt set. Either it carries our own order tag (definitive) or it is the single unambiguous unclaimed SETTLED candidate.

### `refundCandidates.blocking`

blocking is an unclaimed NONTERMINAL candidate carrying no evidence of whose it is. It may be this order's lost create, so nothing may be created while it stands — but nothing may be bound to it either, because "same charge, same amount, still in flight" is also exactly what a dashboard refund issued a second ago looks like.

### `Service.recoverUnboundOrder`

recoverUnboundOrder resolves the ambiguous crash: we asked, and we never learned the answer.

The CHARGE is the authority, for the reason B3 gives about every stored payload — it is the object the money actually moved against, and it is the only thing that can distinguish "the create never happened" from "it happened and the response was lost". See the file header for the four answers.

- `s.metrics.Refunds.WithLabelValues("awaiting_provider_refund").Inc()`: THE CREATE IS OFF THE TABLE and so is the bind. See the file header: this refund may be ours with its response lost, or somebody else's issued a moment ago, and the two are indistinguishable from here. What is NOT ambiguous is that creating another refund of the same amount on the same charge could duplicate it — so the order keeps its reservation and waits for the provider to make that refund terminal, at which point one of the other three answers applies.
- `stamped, merr := s.refunds.MarkRefundRequested(ctx, billing.RefundOrderStepCommand{`: Nothing has gone back AND no in-flight candidate exists, so the create definitively did not happen — which makes re-presenting the request safe regardless of the provider's idempotency retention. Inside the retention window it is doubly safe (the provider replays its own answer); outside it, the charge is the reason it is safe at all.
- `failed, ferr := s.failRefundOrder(ctx, order,`: Money HAS gone back and none of it is ours. Our order did not refund anything, so it fails and hands the credit back — and B4a's external-refund path reverses whatever did. Failing rather than waiting is the point: a waiting order holds a reservation, and a reservation is exactly what makes that reversal undecidable.

### `Service.convergeOnExistingRefund`

convergeOnExistingRefund is the `charge_already_refunded` path.

It is the same decision procedure as [Service.recoverUnboundOrder] minus the re-drive branch: the provider has just told us it will not refund again, so "create" is off the table and the answers are "bind the object that is ours", "wait for an in-flight one to resolve" and "somebody else refunded this, we did not".

### `Service.bindAndApply`

bindAndApply verifies an ADOPTED refund and then binds it.

The verification is not a formality here. An adopted refund is one this process never asked for in this attempt, so it has had no other check at all — and it is about to become the object a `refund_debit` names. It gets the same amount/currency/charge/band comparison the create's own answer gets, with the charge and band taken from the charge we just read.

### `refundAwaitsProviderRefund`

refundAwaitsProviderRefund is the refusal that holds an order still while a refund that might be its own is in flight.

RETRYABLE and a WARNING rather than a page: the resolution needs no human, it needs the provider to finish the refund it is already processing, and the resume sweep asks again on its own cadence. The in-flight gauges are what escalate if it never resolves — an order stuck here holds a reservation, so it shows up as unspendable customer credit with an age, which is the signal an operator can act on.

### `Service.candidatesOnCharge`

candidatesOnCharge asks the provider what is on the charge and classifies every refund object against this order.

AMBIGUITY IS NOT OURS, and the rule has two halves that pull in opposite directions:

- two unclaimed SETTLED candidates cannot be told apart, so neither is adopted and the caller takes the supersede path — which releases the reservation and lets B4a account for both as external refunds. That is exact: each gets its own reversal keyed on its own refund id.
- an unclaimed NONTERMINAL candidate is not adopted either, but it does NOT release anything. It blocks, because the mistake it prevents is creating a second refund rather than mis-attributing an existing one, and that mistake is the expensive one.

A candidate carrying our own order tag skips both rules; see billing.RefundOrderMetadataKey for why the tag is allowed to decide in that direction only.

- `return refundCandidates{}, billing.ErrRefundOrderNeedsOperator(order.RefundOrderID,`: Unreachable for an order this binary created (the locked admission refuses a deposit with no bound charge), asserted because the alternative is guessing about money that has already left.
- `if verr := validateRefundSnapshot(charge); verr != nil {`: The enumeration has to be COMPLETE. A truncated list can make an existing refund of ours look absent, which is the one mistake that leads to creating a second one — so a partial answer is a retryable refusal, never a short list.
- `var tagged, mistagged, settled []billing.ProviderRefund`: THE TAG IS READ BEFORE THE AMOUNT FILTER, and the order of those two lines is load-bearing.

  Filtering by amount first meant a refund carrying THIS ORDER's tag but a different figure was skipped entirely — treated as somebody else's — and with the charge otherwise quiet the recovery went on to create a second refund. It is the one shape where the amount disagreeing is not evidence that the refund is foreign: the tag says the provider made it from our request, so a disagreement about the money is a disagreement we have to stop for rather than look past.
- `continue`: A foreign refund of a DIFFERENT figure is not a candidate, in flight or not, and deliberately does not block. A $1 pending refund an operator issued in the dashboard would otherwise freeze a $25 order indefinitely, and it cannot be this order's own create: our request names one amount and the provider either honours it or refuses. What protects us if the provider ever adjusts an amount is the tag branch above, not this one.
- `out.blocking, out.hasBlocking = r, true`: Note the DEFAULT: an unrecognised status counts as in flight. "I do not know what this status means" must never license a create.
- `return out, billing.ErrRefundOrderNeedsOperator(order.RefundOrderID,`: Two refund objects both tagged with this one order is a state nothing here can produce: the order is created once, the tag is derived from its id, and the create is presented under one idempotency key. Reaching it means a second refund of this amount already went out under our name, and choosing which one the ledger accounts for is not a decision a machine should make silently.
- `out.adopt, out.hasAdopt = settled[0], true`: A definite settled refund of our amount outranks a blocking one: it resolves the order now, and anything else in flight becomes B4a's business.
- `out.hasBlocking = false`: AMBIGUITY OUTRANKS THE BLOCK.

  Two unclaimed settled refunds of our amount cannot be told apart, so neither is adopted and the caller takes the supersede path — which releases the reservation and lets B4a give each one its own reversal. Leaving the block in place instead would hold that reservation forever AND keep B4a from reconciling money that has demonstrably already gone back, because B4a defers while any order on the deposit holds a reservation. Waiting is only safe when waiting can end.

  UNREACHABLE TODAY, and worth saying so rather than implying a test exists: refunds are full-only, so two refunds of the whole principal cannot fit on one charge and `validateRefundSnapshot` refuses the arithmetic before the classification is reached. The branch is here because that stops being true the moment partial refunds land (plan D6), and because the ORDER of these cases is the part that would be wrong by default.

## refundreversal.go

Dashboard refunds, and the B3 gate relaxation they made possible.

Split from disputes.go at the ECONOMIC EVENT, which is the same seam the ledger layer uses and not a line count. A chargeback is money the provider took while we argue about it; a refund is money we agreed to give back. They share the reversal shape and the attribution helpers, and nothing else: their own keys, their own aggregate on the deposit, and only one of them freezes a wallet.

What they also share is the authority discipline, and it is the reason both files are worth reading before changing either: the payload NAMES an object, the provider is re-read before any money effect, provenance is checked under the wallet lock, and a withdrawal we cannot place is refused and recorded rather than applied to a guess.

### `Service.refundChargeID`

refundChargeID resolves the charge whose refunds this event is about.

`charge.refunded` always names one. `charge.refund.updated` may not — a refund object's `charge` is nullable — and filing such an event as "nothing to do" leaves the credit spendable for money that has gone back to the customer, which is the one outcome this whole flow exists to prevent. So there are three answers, tried in order of authority:

1. the charge the event itself names;
2. the charge the PROVIDER says the refund is against, read from the refund object. A thin payload is a serialization choice, not a fact about the money, and the provider will answer if asked;
3. the charge the DEPOSIT owns, found through the refund's payment intent — one of our own unique columns.

A refund none of the three can place resolves to nothing, and the refusal says so rather than pretending it was handled.

- `facts, err := provider.ReadRefund(ctx, class.RefundID)`: ASK THE PROVIDER. This is a re-read of the object the event is about, so it is the same discipline every other money path here follows — and it is the difference between refusing a withdrawal because a payload was thin and refusing one because the provider itself cannot place it.
- `return "", unresolvable("only a provider id of ours may substitute for the missing charge")`: Only our OWN unique columns may stand in for a charge id here. A metadata-only attribution has nothing to converge on yet — the charge is precisely what is missing — so it cannot be the thing that supplies it.

### `Service.handleRefundEvent`

handleRefundEvent runs one refund notification through the external-refund settlement.

The event names a CHARGE (or a payment intent that leads to one); the refund objects come from the authoritative enumeration, which is also the only way to see a second refund that landed while this event was queued.

- `return &billing.ProtocolError{`: The payload's OTHER id, compared. A charge that belongs to a different payment intent than the event said is somebody else's object, and the charge id alone would not have noticed.
- `if err := s.driveDepositRefundOrders(ctx, dep.DepositID, "webhook:"+ev.EventType); err != nil {`: OUR OWN orders first (B4b's claim pass): a `charge.refunded` is often our refund settling, and it must write its `refund_debit` — the payload `InternalRefundExists` reads — before the loop below decides what is external. An error is the event's error; the inbox retries.

### `chargeCarriesRefund`

chargeCarriesRefund closes the loop between the refund the EVENT named and the charge whose refunds we are about to act on.

It matters most on the path that resolved the charge indirectly. `refundChargeID` answers "which charge does this deposit own" through the refund's payment intent, and a payment intent can in principle carry more than one charge — so a refund against a sibling charge would otherwise be answered by enumerating a DIFFERENT charge's refunds, finding nothing to do, and filing the event as handled. The withdrawal would be lost silently, which is the one failure mode this whole flow exists to prevent.

All statuses count, `pending` included: the question is whether the charge owns this refund object, not whether the money has settled.

RETRYABLE, because the two innocent readings are indistinguishable from here — a list that has not caught up with the notification heals on the next attempt, and a genuine mismatch pages and stays visible after the backoff ceiling, which is what B4a does with every unattributable withdrawal.

- `return nil`: `charge.refunded` names no refund object; the charge IS the subject.

### `Service.reverseExternalRefunds`

reverseExternalRefunds applies one reversal per SETTLED provider refund object that is not already accounted for.

Per object rather than per charge because that is where money actually moved: Stripe permits several partial refunds on one charge, and a per-charge key would present the same ledger effect with a different amount on the second one — which LG-7 refuses, correctly, as a divergent financial statement.

- `if err := validateRefundSnapshot(charge); err != nil {`: COMPLETENESS AND CONSISTENCY, inside the shared routine rather than at one caller.

  Both checks used to live in `handleRefundEvent`, which left the gate reconciliation — the other caller — free to reverse a truncated first page and then finish its event, permanently omitting the older refunds. A check that only one of two callers performs is not a check.
- `out.SettlementCommand = ""`: Every settled refund is accounted for and none exists: the refunds on this charge are `pending` (an ACH return, a bank that takes days) or `failed`. Taking credit back for one would be taking it back for money the customer has not received, and `charge.refund.updated` will bring us back here when it settles.

AGGREGATED, not last-write-wins.

One charge can carry several settled refunds with DIFFERENT dispositions: one of ours, one a human issued in the dashboard, a third that found no exposure because a chargeback had already taken it. The first version assigned `Outcome` and `Detail` on every iteration, so the inbox row recorded whichever refund the provider happened to list last and the other two left no trace. That row is the only durable account of what this event did, so it reports the strongest money effect as the outcome and one note per refund as the detail.

AND RUN TO COMPLETION. One refund that cannot be decided yet must not take the rest of the charge's refunds with it — see [deferredRefund] for which errors that applies to and, more importantly, which it does not.

- `claimed, cerr := s.claimedRefundIDs(ctx, dep.DepositID)`: The in-flight half of "ours, not external": a BOUND but unsettled order has no ledger effect for InternalRefundExists to read, and its refund object must still not be reversed here — the money it names is already reserved against the lot, and reversing it would account for the same movement twice.
- `if claimed[r.Key()] {`: Keys are provider-QUALIFIED (MP-3): the order's bound id, the ledger payload and the settlement registry all hold the key.
- `internal, err := s.disputes.InternalRefundExists(ctx, r.Key())`: OUR OWN refunds are not external. B4b's saga writes its provider refund key into the `refund_debit` effect's payload, and this is the query that reads it — without which B4b's refunds would be reversed a second time here, as though a human had issued them in the dashboard.
- `return billing.InboxResult{}, err`: NOT a wait. Abort the whole batch — see [deferredRefund].
- `if res.Settled {`: Nothing left to take back: an earlier chargeback or refund already took the exposure. This is the "no double-count" property holding, and it is not an error.

  The whole refund IS platform loss here, and it is now counted — which it was not, for as long as there was nothing to key the count on.

  There is no ledger effect for this outcome (LG-7a forbids a zero-amount row), so an unanchored Add would inflate the total by one refund per redelivery, and a loss figure that grows with retry volume is worse than an incomplete one. `Settled` is that anchor: the store writes the refund's settlement row in the same transaction and reports it true exactly once per provider refund object, so a redelivery takes the replay path and adds nothing.
- `if res.Plan.PlatformLoss.IsPositive() {`: The loss counter moves ONLY when this call was the one that applied the reversal. `res.Plan` is computed on every pass, including a redelivery whose effect was a duplicate, so an unguarded Add would inflate the platform-loss total by one refund per redelivery — and a loss figure that grows with retry volume is worse than no figure at all. On the EXTERNAL-REFUND loss counter, not the dispute one. Both figures are realized platform loss, and adding them together makes a week of generous dashboard refunds read as a chargeback surge on the one dashboard an operator looks at during an incident.
- `return billing.InboxResult{}, deferredWithProgress(deferred, deferrals, reversals, notes)`: The batch is INCOMPLETE, so the event is not finished — the refusal is returned and the inbox holds the event `failed` and retryable, exactly as it did when the first deferral aborted the loop. What changed is that the refunds this charge COULD decide are decided now instead of waiting behind the one it could not.

  The original refusal is carried through rather than rebuilt: it holds the `BlockedOnDepositID` the verdict wakeup names its rows by, the retry floor's code, and the alert level. Only the message grows, because `last_error` is the durable record of a failed event and "one refund is waiting" reads very differently from "one refund is waiting and two were reversed".
- `switch {`: PRECEDENCE, strongest money effect first. A charge whose refunds were one of ours and one from the dashboard is an EXTERNAL REVERSAL event; reporting it as `internal_refund` because ours sorted last is how a reversal goes unnoticed.
- `out.SettlementCommand = ""`: NO external effect exists, so nothing may name one. The command key is the audit trail's claim that a ledger effect with that source id was written; leaving it on a row whose refunds were all ours, or all already covered by an earlier reversal, makes the trail assert an effect nobody can find.

### `deferredRefund`

deferredRefund reports whether one refund's failure is a WAIT the rest of the batch may safely be processed past, returning it when it is and nil otherwise.

The allowed set has exactly one member, `refund_awaits_dispute`, and it is a CLOSED whitelist rather than a blacklist so that any refusal added later defaults to aborting the batch. Getting this the other way round is how "keep going" quietly becomes "ignore".

\# Why that one is safe to continue past

It is not a failure at all. The ledger says so in three ways: it is `AlertNone`, it is `Retryable`, and it carries a `BlockedOnDepositID` so the transaction that produces the verdict can wake the event. It means "the split between revoked credit and platform loss is not decidable yet", and the only thing that changes the answer is a dispute closing. Nothing about the OTHER refunds on the charge depends on it: each one is planned against the deposit's exposure as read under the wallet lock at its own moment, and the same guard is re-evaluated for each. A refund small enough to fit inside the undisputed exposure is decidable whatever is happening to a larger sibling, and the batch-abort was denying it that decision purely because of where the provider happened to list it.

\# Why everything else must abort

- PROVENANCE and BAND (`verification_failed`, `refund_currency_mismatch`, `refund_livemode_mismatch`). These say the CHARGE FACTS are not trustworthy — wrong currency, wrong livemode, a deposit that disagrees about the charge. Every remaining refund in this batch is planned from that same snapshot, so continuing would apply money effects on a basis we have just refused. This is the "does not swallow a failure that must abort" case, and it is the reason the whitelist is by code rather than by `Retryable`: a provenance refusal can be retryable too.
- INVARIANT and INTERNAL. A broken invariant or an unreachable database is not a fact about one refund object, and the next call would fail the same way — slower, and with more half-applied state to explain.
- A CANCELLED CONTEXT, which arrives as a plain error and therefore falls straight through to the abort.

### `deferredWithProgress`

deferredWithProgress restates a deferral with what the rest of the batch managed to do, without changing anything the inbox routes on.

The copy is deliberate: every field the wait depends on — the code the retry floor keys off, `BlockedOnDepositID`, `Retryable`, `Alert` — is preserved by value, and only `Message` is extended. Building a fresh error here would be the obvious shortcut and would silently drop the wakeup id, which is precisely the field whose absence turns a verdict-driven wakeup back into a six-hour timer.

### `validateRefundSnapshot`

reversalAttribution is one attribution attempt's inputs, named so the two callers cannot pass them in a different order. validateRefundSnapshot refuses a charge whose refund list does not account for the money the charge says went back.

Two failures, one refusal, and the second is the easier to miss:

- INCOMPLETE. `RefundsComplete` false means we did not see all of them, and a reversal of what we did see would leave the rest unaccounted for with nothing recording that anything was missing.
- INCONSISTENT. `amount_refunded = 100` with settled refunds summing to 50 is a snapshot mid-flight. Reversing the 50 and finishing the event loses the other 50 unless another event happens to arrive — and the earlier version of this check only caught the special case of a sum of ZERO, which made a partial mismatch the quiet one.

Both are RETRYABLE: a just-created refund can lag its charge by a moment, and a re-read resolves it. Refusing is the only honest answer while it does not.

### `Service.reconsiderRestoredExposure`

reconsiderRestoredExposure re-runs the external-refund reconciliation when a compensation has just put exposure back.

\# The ordering hole this closes

A dispute and a refund can both hit one charge, and the reversal each can take is capped by the deposit's remaining exposure. So the ORDER decided the outcome:

```text
dispute debits 100      → exposure 0
refund arrives          → nothing left to take; recorded, no effect
dispute is WON          → LG-13 restores the lots, exposure back to 100
                          ...and the refund is still unapplied, forever
```

The customer then holds the credit AND the money on their card. Nothing came back to fix it, because the refund's event was answered 200 and Stripe does not redeliver a success.

The claim is not lost, though — it is the DISCREPANCY between what the provider says was refunded and what the deposit records — so the repair is to look again at the moment the exposure changes. That is here: right after a compensation, outside the transaction (a provider read is not allowed inside one), through the same settlement path a webhook would have used.

A crash between the compensation and this read leaves the discrepancy standing rather than resolved; the next read of that charge — a redelivery, the ops reconcile verb, another dispute event — finds it. What is closed is the case where nothing ever looks again.

- `if !res.Dispute.Compensated() || res.Dispute.ChargeID == "" {`: GATED ON THE DISPUTE'S DURABLE STATE, not on whether THIS call did the compensating.

  `res.Compensated` is true only on the transaction that first stamps `compensated_at`. This function deliberately runs OUTSIDE that transaction — it reads the provider, which cannot happen inside one — so a transient failure here (a Stripe hiccup on ReadCharge, say) leaves the compensation durably committed and the repair undone. The retry then sees `current.Compensated()` already true, gets `Compensated: false` back, and this function no-ops FOREVER.

  Nothing else picks it up either: the dispute is WON/LOST with `debit_settled_at` set by then, so it has already dropped out of `ListDisputesForReread`'s candidate set and the sweep never revisits it. The customer keeps both the wallet credit and the refunded card money, with no automatic path back — which is the opposite of what this function's own docstring promises about the next read of that charge finding it.

  `Compensated()` is the durable fact, so a redelivery repairs. The work is idempotent to repeat: a charge with no refund returns immediately below, and `reverseExternalRefunds` is keyed per refund object (LG-7).
- `fresh, ferr := s.store.ReadDeposit(ctx, dep.DepositID)`: Re-read the deposit: the compensation moved its aggregates, and the plan the reconciliation makes is capped by them.

### `Service.reconcileChargeReversals`

reconcileChargeReversals is the B3 gate relaxation.

\# The state it exists for

B3's settlement verifies an authoritative re-read with no tolerance, and two of its checks are `amount_refunded = 0` and `disputed = false`. That is exactly right for a deposit that has NOT been credited: crediting a payment the provider has already taken back would mint spendable credit for money that is gone. But the same check fires on a deposit that WAS credited and has since been refunded or charged back, and there the verdict is wrong in a specific way: the credit is not in question, the reversal is, and the answer to "the money came back" is now a modelled ledger operation rather than a page.

So: for a CREDITED deposit whose only disagreements are the two reversal flags, the settlement asks this function instead of refusing. It returns a description of what it found, and it is idempotent because the settlements it calls are —

- a reversal that already exists is a duplicate ledger effect and a `debit_settled_at` that is already stamped, so the call writes nothing and reports the stored figures (quiet success);
- one that does not exist is created through the same dispute or external-refund settlement command a webhook would have used.

It does NOT pre-check existence and skip. That was the first shape, and it lost the repair it exists to perform: a dispute whose debit landed and whose CLOSURE event went missing would be skipped as "already reversed" and never compensated.

What it deliberately does NOT do is absorb every disagreement. An amount that does not match the quote, a livemode that does not match the band, a charge that is not ours: those are still terminal refusals with a page, because none of them has a modelled resolution. The relaxation is for the MODELLED case only.

- `return "", &billing.ProtocolError{`: Nothing to reconcile against. Refusing is the honest answer: the flags say money moved and we cannot name the object it moved on.
- `listing, err := provider.ListChargeDisputes(ctx, chargeID)`: The charge says it is disputed and carries no dispute id — Stripe puts no dispute list on a charge — so the disputes are queried and each one is settled through the ordinary path.
- `return "", &billing.ProtocolError{`: An incomplete listing is never acted on as if it were whole (plan §5.7): a dispute the paging did not reach would be a debit nobody applies. Retryable, because the next attempt may complete.
- `if d.ChargeID != "" && d.ChargeID != chargeID {`: The provider's own list filter, VERIFIED. A list queried by charge that answers with a dispute against a different charge is a provider or bridge inconsistency, and settling it would move money on an object this reconciliation never asked about.
- `if err := providerIdentity(provider, &d.Provider, "a dispute"); err != nil {`: EVERY listed dispute goes through the ordinary settlement, including ones whose debit we already hold.

  Skipping the already-reversed ones (an earlier version asked `ReversalApplied` first) looks like an optimisation and loses work: a dispute whose debit landed and whose CLOSURE webhook was the one that went missing would be skipped here and never compensated. Every step inside the settlement is idempotent, so re-running it costs one transaction and can only move the row forward.

## refundsweep.go

The refund resume sweep, and the webhook's claim pass.

Both exist for the same reason and share the one driver: an order that has left RESERVE has possibly moved money at the provider, so the only safe way forward is to ask the provider — and `driveRefundOrder` is the single path that does. The sweep asks on a cadence for orders whose own request died; the claim pass asks when a `charge.refunded` notification arrives, because that notification is often OUR OWN refund settling, and treating it as external would take the customer's credit back twice.

### `Service.SweepRefundOrders`

SweepRefundOrders resumes in-flight refund orders, least recently attempted first, and refreshes the refund gauges.

It mirrors SweepDisputes deliberately: the same rotation-by-attempt ordering (age-first starves the backlog behind a head the provider cannot answer for), the same attempt stamp whether the attempt succeeded or not, and the same aggregate gauges rather than a count off the capped batch.

minAge keeps the sweep off an order whose own HTTP request is still in flight; retryAfter is the per-order backoff between machine attempts.

- `if serr := s.refunds.StampRefundOrderAttempt(ctx, order.RefundOrderID, s.now()); serr != nil {`: The stamp goes FIRST, success or not, or an order the provider cannot answer for sits at the head of the rotation forever and starves the rest.
- `log.Warn().Err(derr).`: One stuck order must not hide the rest of the batch: log, keep its stamp (that is the backoff), move on. The gauges below are what page.

### `Service.publishRefundGauges`

publishRefundGauges refreshes the two refund alert signals from aggregates.

### `Service.driveDepositRefundOrders`

driveDepositRefundOrders is the webhook's claim pass.

Called by `handleRefundEvent` after attribution and BEFORE any external reversal, so that a notification that is really our own refund settling drives OUR order to its outcome — writing the `refund_debit` whose payload `InternalRefundExists` then reads — instead of being reversed a second time as though a human had issued it in the dashboard.

An error here is the event's error: the inbox retries, which is the correct behaviour for a provider that answered the notification but not the re-read.

### `Service.claimedRefundIDs`

claimedRefundIDs is the in-flight half of the "ours, not external" test.

`InternalRefundExists` answers for SETTLED orders — it reads the ledger effect's payload. An order that is BOUND but not yet settled (the provider says `pending`, an ACH return mid-flight) has no effect to read, and its refund object must still not be reversed as external: the money it names is already reserved against the lot, and reversing it would account for the same movement twice.

## scanner.go

The reconcile-until-terminal scanner.

\# What changed from the donor

The donor's scanner was a WINDOW scan: `createdAt > now-24h AND createdAt < now-20min`, over PENDING rows, every 30 minutes. Two consequences follow from the window, and neither is a tuning problem:

1. a deposit that stayed unresolved for more than 24 hours fell out of the scan permanently. Nothing else looked at it. There was no upper bound on how long a payment could sit unreconciled, because past the window there was no process that would ever ask again.
2. a deposit with a blank provider id was skipped with a bare `continue` (`scanner.go:66-68`), which is exactly the row a crashed create leaves behind. The donor's own webhook comment admits the consequence: "or forever, if the transaction had no externalId yet".

This sweep visits EVERY nonterminal deposit until it is terminal or manually closed, including the ones with no session id (they get their checkout re-driven under the persisted idempotency key). The window survives only as an optimisation:

- the SHORT scan runs often, over recently-created deposits whose backoff has elapsed. It is what makes a normal purchase feel responsive when a webhook is delayed.
- the FULL sweep runs rarely, over every nonterminal deposit regardless of age or backoff. It is what makes the guarantee true.

Responsiveness is a feature of the short scan; CORRECTNESS is a feature of the full one. Collapsing them into a single interval would force a choice between hammering the provider and abandoning old rows.

### `ScanKind`

ScanKind distinguishes the two passes.

### `ScanShort`

ScanShort is the frequent, recent-and-due pass.

### `ScanFull`

ScanFull is the periodic every-nonterminal pass.

### `ScanOptions`

ScanOptions bounds one pass.

### `ScanOptions.RecentWindow`

RecentWindow bounds the short scan's `created_at`. Ignored for a full sweep, which has no window by definition.

### `ScanOptions.AlertAfter`

AlertAfter is the age at which a nonterminal deposit is an alert.

### `ScanResult`

ScanResult reports one pass.

### `ScanResult.Resolved`

Resolved counts deposits that left the NONTERMINAL set — the provider reached its verdict. A grace-window revisit that stayed FAILED is not resolved and never was: nothing changed.

### `ScanResult.GraceRevisits`

GraceRevisits counts deposits visited under the late-settlement grace window rather than because they were nonterminal. It is reported separately because it must NOT move the age alert: a declined card inside its grace window is a normal outcome, and folding it into "unresolved provider state" would page an operator for every abandoned checkout.

### `ScanResult.LateSettlements`

LateSettlements counts grace-window revisits that actually credited — a payment that would otherwise have been abandoned. It should be rare and it should never be zero forever; a permanently-zero counter means the window is not doing anything.

### `ScanResult.Oldest`

Oldest is the age of the oldest nonterminal deposit THIS PASS SAW — i.e. the oldest row on its page, which is not the oldest deposit.

The gauge does NOT come from here any more, and the distinction matters: the page is LIMITed and ordered by backoff deadline, and the oldest deposit has failed the most times so it carries the LARGEST deadline and sorts last. A backlog therefore pushed the oldest rows off the page and this figure reported the age of the newest ones — the age signal missing exactly the rows it exists to find. See [Service.publishDepositGauges] for what the alert reads instead. This field stays because it describes the WORK the pass did, which is what the pass's log line is about.

### `Service.Scan`

Scan runs one reconcile pass.

Every deposit is visited independently and a failure never aborts the pass — one permanently-broken deposit must not stop the other hundred from reconciling, which is the head-of-line blocking a per-deposit backoff exists to prevent.

- `q.NegativeTerminalSince = now.Add(-s.cfg.TerminalGrace)`: Only the FULL sweep revisits the negative terminals. The short scan exists to make a live purchase feel responsive, and a deposit the provider has already refused is not a live purchase — it is a correctness backstop, which is what the full sweep is for.
- `q.DueBefore = now`: The short scan respects the per-deposit backoff (`DueBefore`) and the recency window. Both are what keep it cheap enough to run often.

A full sweep leaves BOTH zero, which the store reads as "every nonterminal deposit, backoff or not". Ignoring the backoff is deliberate: the backoff exists to protect the provider from a hot loop, and the full sweep runs rarely enough that one extra read per deposit per hour is not a hot loop. A full sweep that respected the backoff would be a second short scan.

- `threshold := opts.AlertAfter`: The alert threshold is read before the query because the gauges are published on both sides of it.
- `if opts.Kind == ScanFull {`: The gauges are published even though the pass failed, and BEFORE the error is returned — the same call SweepDisputes makes, for the same reason: they are the numbers an operator reads to notice exactly the trouble a failing pass reports, and withholding them at that moment is withholding them when it matters most.

  It is possible here only because the figures come from a DIFFERENT query. `pageFallback{}` says the page produced nothing, so a store without the aggregate port publishes NOTHING rather than publishing zeroes — see [Service.publishDepositGauges].
- `if ctx.Err() != nil {`: The cancellation check comes FIRST, before any figure about this row is recorded. It used to sit after the grace/age accounting, so a shutdown landing exactly on a grace-eligible row counted a revisit — and bumped the age gauge — for a deposit the pass never actually visited. The figures below describe rows the pass reached, and a cancelled pass reached none of the rest.
- `if age := now.Sub(dep.CreatedAt); age > out.Oldest {`: The age gauge measures UNRESOLVED provider state, so only nonterminal deposits contribute. A grace revisit is a resolved deposit being double-checked, and letting it move the gauge would make every declined card look like a stuck payment for three days.
- `out.LateSettlements++`: The window earning its keep: a payment the provider had already refused settled after all, and the webhook that would have told us never arrived. Logged at WARN because it is rare, correct, and the single most useful line in the file when someone asks why a customer was credited three days late.
- `next := now.Add(reconcileBackoff(dep.ReconcileAttempts + 1))`: Success still advances the backoff. A deposit that reconciled and is STILL nonterminal — an open session, a processing payment — must not be re-read on the next pass a second later; the whole point of the backoff is that "nothing has changed yet" is the common answer.

  A grace-window row gets the COARSE schedule instead, derived from the window itself: the exponential backoff caps at 30 minutes, which over a 72-hour window would be 144 provider reads per declined card.
- `gaugeErr = s.publishDepositGauges(ctx,`: Only the full sweep publishes the gauges. The short scan sees a filtered subset, so its counts would be a fraction of the truth — and a gauge that alternates between the real number and a fraction of it is worse than no gauge.
- `return out, gaugeErr`: The RESULT is returned beside the error, the way the dispute sweep returns its count: the pass really did visit and reconcile those deposits, and the caller's log line is more useful with them than without. The error is what stops the liveness stamp from advancing, which is the point — gauges nobody could refresh are stale gauges, and a stale gauge is indistinguishable from a healthy one.

### `pageFallback`

publishDepositGauges refreshes the four deposit alert signals from a DEDICATED AGGREGATE, and falls back to the page only when the store cannot answer one.

\# Why not from the page

The pass above walks a LIMITed page ordered by backoff deadline. A per-deposit exponential backoff makes "oldest" and "next due" opposed orderings — the oldest deposit has failed the most times, so it has the largest deadline and sorts LAST — so under a backlog the oldest rows are exactly the ones that fall off the page. An age gauge computed there reports the age of the NEWEST nonterminal deposits and reports it as the oldest. The count has the same shape of bug from the other side: it silently stops growing at the page size, so a backlog of 10,000 reads as a tidy 500.

`RefundGauges` and `DisputeGauges` already answer their signals this way, for this reason. This is the third and last one.

\# Why a failed read publishes NOTHING

The aggregate returning an error means the figures are UNKNOWN, and unknown must not be published: writing zeroes would silently resolve every "money is outstanding" alert (the same defect as in core), and writing a stale value is what the timestamp beside it exists to expose. So the gauges keep their last value, the error travels back, and the pass's `last_success_timestamp_seconds` does not advance — which is the signal that says "these numbers are old" as opposed to "these numbers are good". pageFallback carries the figures the sweep's own page produced, for the ONE path that still uses them: a store that does not implement the aggregate port.

`known` is false when the page query itself failed. The fallback then publishes NOTHING, because zeroes on these gauges silently resolve every "money is outstanding" alert — the defect core had, which is indistinguishable from the problem having been fixed.

### `sweepOutcome`

sweepOutcome labels a pass by WHAT WENT WRONG, and two things going wrong is its own answer.

This was last-write-wins over one `outcome` variable, so a pass in which individual deposits failed to reconcile AND the gauge read failed recorded only `gauge_error` — losing the more serious half, that customer payments went unreconciled. `partial_gauge_error` keeps `sum by (kind)` meaningful while letting a rule match either condition with `outcome=~".*partial.*"` or `outcome=~".*gauge_error"`.

### `Service.publishDepositGauges`

- `reader, ok := s.store.(billing.DepositGaugeReader)`: The port is OPTIONAL and discovered here rather than at construction, exactly like the dispute and refund ports and for the same reason: a B3 test fake implements `billing.DepositStore` and has no business implementing this too. Unlike those two it is asserted at the call site, because this is its only caller and a field would be state carried across the service for one use. A store without it keeps the old page-derived behaviour, which is wrong-but-unchanged rather than absent.
- `var parkedFor time.Duration`: The parked pair. NO log line, even when the count is high: a parked deposit is a state only a human can leave, the page fired once when it was entered, and an alert that repeats every fifteen minutes about a condition nothing automatic can change is an alert that gets filtered. The gauge is the standing depth and the alert on it carries its own `for:`.

### `Service.recordReconcileFailure`

recordReconcileFailure applies the backoff and records the cause.

A TERMINAL provider failure — the session does not exist, the request is malformed — is backed off hard rather than marked FAILED. That is the donor defect being fixed: its scanner wrote `Status = "FAILED"` on ANY error, including a Stripe timeout, and put the raw Go error string into a customer-visible field. A deposit is only ever moved to a terminal payment status by the PROVIDER's word or an operator's, never by our failure to reach the provider.

- `delay = 12 * time.Hour`: Long, but not infinite, and the ops surface lists it by AGE regardless of when the next attempt is due — so a human sees it now even though the machine will not try again soon.

### `graceRecheck`

reconcileBackoff is the per-deposit exponential backoff.

Capped at 30 minutes. Past the cap the deposit is a human problem, and an unbounded exponential would eventually mean "never" while still looking like progress on a dashboard — the failure mode of a retry schedule nobody plotted. graceRecheck is how often a negative-terminal deposit is re-read inside its grace window.

It is DERIVED from the window rather than configured separately, so the two cannot be set into an absurd relationship — a 2-hour window with a 6-hour recheck would revisit nothing while looking configured. An eighth of the window gives roughly eight provider reads per refused payment, clamped so a tiny window still gets a sane cadence and a huge one does not go a day between checks.

The exponential backoff is deliberately NOT reused: it caps at 30 minutes, which over the 72-hour default would be 144 reads per declined card, and the number of declined cards is not bounded by the number of live payments.

### `Service.SweepInbox`

SweepInbox publishes the inbox's age-based alert signal.

Separate from the drain because the drain only sees events it CLAIMED, and an event whose lease keeps expiring mid-processing is claimed repeatedly while never becoming visible as stuck. The stuck query asks the opposite question — what has been here too long, whatever its state — and it is the one an operator needs.

## service.go

### `Config`

Config is the deposit flow's configuration.

### `Config.ReturnBaseURL`

ReturnBaseURL is where a Checkout session sends the customer's browser back. Billing owns it; the CLIENT DOES NOT SUPPLY IT.

That is a security decision, not an ergonomic one: a client-supplied success/cancel URL on a route that also mints a capability token is an open redirect that leaks the capability in the Referer of whatever page the attacker names. The donor took URLs from its own config for the same reason (`depositReturnURL` builds them from `publicBaseURL`).

### `Config.AppReturnURL`

AppReturnURL, when set, is where the callback leg forwards the browser after it has recorded the outcome. Empty means the callback answers JSON, which is the right default while D1's web UI does not exist yet.

### `Config.CreditLifetime`

CreditLifetime is how long a purchased grant lot lives (365d parity).

ZERO takes the 365-day default; a NEGATIVE value means "never expires". Zero cannot mean never, because zero is what an unset environment variable produces and "the operator forgot to configure expiry" must not silently become "these credits are perpetual" — that is a decision, and it should have to be typed.

### `Config.RefundWindow`

RefundWindow is LG-22 R1's unused-refund window (24h at launch).

### `Config.CallbackTokenTTL`

CallbackTokenTTL bounds the redirect capability.

### `Config.CheckoutSessionTTL`

CheckoutSessionTTL bounds the hosted session.

### `Config.Currency`

Currency is the only currency this deployment sells credit in.

### `Config.TerminalGrace`

TerminalGrace is how long the full sweep keeps revisiting a negative-terminal, uncredited deposit in case the payment settles late (see [billing.Deposit.InTerminalGrace]).

ZERO takes the 72-hour default; a NEGATIVE value DISABLES the revisit. Zero cannot mean "disabled" for the same reason it cannot elsewhere in this struct: zero is what an unset environment variable produces, and "the operator forgot to configure the window" must not silently become "abandon every late payment".

### `Config.BindingSecrets`

BindingSecrets key the HMAC product binding written into the provider's metadata at session creation and verified on a metadata-only recovery ([billing.DepositBinder]).

A LIST so a rotation can be deployed in two steps: the first entry mints, every entry verifies. EMPTY is a supported configuration and it disables metadata-only recovery — the deposit surface still works, because resolution through our own unique provider ids does not need a binding, and an event that can only be attributed through metadata is refused instead of credited on the strength of values a foreign caller can write.

Rotating the minting secret changes the Stripe request body for NEW sessions, and a Stripe idempotency key is bound to the body — so an in-flight deposit whose session create crashed before it was recorded cannot be re-driven across a rotation. Keep both secrets configured and rotate when the nonterminal queue is quiet.

### `Config.CardEntry`

CardEntry is the deployment's DEFAULT card-entry surface (P2): the in-page form (`elements`) or the hosted session (`checkout`). A purchase request may name either explicitly. Empty takes `elements`.

### `Config.ClientConfigured`

ClientConfigured says whether a browser can actually confirm what the named provider mints: Stripe's Elements need the publishable key, Airwallex's drop-in needs only the environment. Without it an Elements purchase on that provider is refused 503 rather than minting an intent nobody can pay. Nil FAILS CLOSED — no provider is browser-ready — so a composition that forgot it cannot mint intents nobody can confirm (MP-12).

### `Config.AutoTopupMaxFailures`

AutoTopupMaxFailures is the consecutive-decline count at which a wallet's auto top-up policy is switched off. Zero takes 2.

### `Config.withDefaults`

withDefaults fills the values that have a safe default and leaves the ones that do not — `ReturnBaseURL` has no default, and [New] refuses without it.

- `if c.AutoTopupMaxFailures <= 0 {`: For a Config built in code with the field left unset. The environment path never reaches this branch with a zero: selfServeConfig.validate refuses TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES below 1 at boot, so an operator's explicit value is never coerced here.

### `Service`

Service is the deposit flow.

### `Service.providers`

providers is the registry of configured adapters (MP-1). Every provider call resolves its adapter from the ROW's provider — the deposit's, the dispute's, the refund order's, the card's, the inbox event's — never from a default (MP-4). New purchases go to the registry's default unless a saved card decides otherwise (MP-5).

### `Service.disputes`

disputes is B4a's port. It is OPTIONAL at construction and nil when the store does not implement it, which is what keeps B3's own tests — and any deployment on an older schema — able to build the service: a nil port makes a dispute event a recorded refusal rather than a panic.

### `Service.refunds`

refunds is B4b's port, discovered like disputes: nil on a store that predates the refund-order schema, in which case the refund verbs answer a retryable 503 rather than panicking.

### `Service.paymentMethods`

paymentMethods, autoTopup and subjectKind are P2's ports, discovered like the two above. Nil leaves the saved-card and auto top-up verbs answering 503 and prices every subject against the `any` fee schedule.

### `New`

New builds the service, refusing a configuration that cannot produce a safe checkout.

- `if app := strings.TrimRight(strings.TrimSpace(cfg.AppReturnURL), "/"); app != "" {`: The app return URL is the browser's destination AFTER the callback — the unauthenticated leg — so it gets the same scheme check as the base URL. A non-http(s) value here would be handed to the browser as a redirect target on every success and cancel callback; it is refused at boot, where the operator who set it is looking, rather than followed at click time. Empty stays allowed: the callback then answers JSON instead of redirecting.
- `if cfg.CallbackTokenTTL <= cfg.CheckoutSessionTTL {`: The callback capability MUST outlive the session it guards. A token that expires while a session is still payable produces a customer who paid and then hit a dead link — the money is fine (the webhook credits it) but the experience is indistinguishable from a lost payment.
- `binder, err := billing.NewDepositBinder(cfg.BindingSecrets)`: A malformed binding secret is a BOOT failure, not a per-settlement one. A secret too short to rely on is worse than none configured, because the deployment looks protected.
- `if ds, ok := store.(billing.DisputeStore); ok {`: B4a's port is discovered rather than injected, for the same reason `depositResolver` is: the dispute methods exist on the one concrete store and have no business on the port a B3 test fake has to implement in full. A fake that omits them yields a service that records dispute events as refusals, which is the correct degraded behaviour and not a crash.
- `if _, ok := store.(billing.DisputeDiscoveryStore); !ok {`: the watermark port is discovered the same way. Without it the discovery pass is a silent no-op, so the absence is SAID at boot: a binary upgraded ahead of its store would otherwise run with lost dispute webhooks undiscovered and no signal beyond an absent metric.
- `if rs, ok := store.(billing.RefundStore); ok {`: B4b's port is discovered the same way and for the same reason. A store without it yields a service whose refund verbs answer 503 refundPortMissing — a deploy-ordering statement, not a crash.

### `CreateRequest`

CreateRequest is one deposit request.

### `CreateRequest.ClientOpKey`

ClientOpKey is REQUIRED. A purchase endpoint without a mandatory client key cannot distinguish a retry from a second purchase, so a network blip becomes a double charge.

### `CreateRequest.ReviewedQuoteID`

ReviewedQuoteID is optional for compatibility with existing clients.

### `CreateRequest.Amount`

Amount is the credit the customer buys, as a decimal string. It must be cent-aligned (plan D4) and inside the schedule's bounds.

### `CreateRequest.Mode`

Mode names the card-entry surface (`elements` | `checkout`); empty takes the deployment default (P2).

### `CreateRequest.PaymentMethodID`

PaymentMethodID is a saved card's PROVIDER id. Elements mode only: the intent is confirmed against it in the create call.

### `CreateRequest.SavePaymentMethod`

SavePaymentMethod asks the provider to keep the card the customer enters, for the auto top-up job.

### `CreateRequest.PrincipalEmail`

PrincipalEmail comes from the delegation claims and is passed to the customer create so Stripe's receipts reach the customer. It is the ONLY principal field the customer carries: the customer body is bound to its idempotency key and persisted with the deposit (see bindCustomer), so a field here has to be stored and re-presented on every re-drive. A name was declared beside the email for a while and never threaded through — a receipt reaches its reader by the address alone — so it is gone rather than left promising a customer name Stripe never received.

### `CreateRequest.Kind`

Kind is set ONLY by the auto top-up job (DepositKindAutoTopup). The HTTP layer never sets it; a customer request derives its kind from Mode.

### `CreateRequest.Provider`

Provider is set ONLY by the auto top-up job, from the default card's provider. A customer request never names one (reading C of the plan is deferred): the SERVICE decides — the saved card's provider when one is named, the deployment default otherwise (MP-5).

### `CreateRequest.OffSession`

OffSession marks the job's charge: no customer present, so a challenge is a decline.

### `CreateResponse`

CreateResponse is what the endpoint answers.

### `CreateResponse.Provider`

Provider names the adapter this purchase was created on (MP-11). The browser picks its payment adapter from THIS field, never from the config's default: the default can change between the config read and the purchase, and a saved card decides the provider on its own.

### `CreateResponse.HostedLaunch`

HostedLaunch is populated for a hosted purchase on a provider whose page the BROWSER launches (no server-minted URL); CheckoutURL is then empty.

### `CreateResponse.CallbackToken`

CallbackToken is returned exactly once, on the FIRST create only. A replay cannot return it because only its hash was stored — which is the whole point of storing a hash.

### `CreateResponse.DepositKind`

The P2 fields. DepositKind is always present; the rest are populated for an intent-anchored deposit and empty for a Checkout one.

### `CreateResponse.ClientSecret`

ClientSecret is what the browser hands Stripe.js to confirm the intent. It IS replayed (unlike the callback token): it is a capability to PAY this one deposit, not to spend or to read anything.

### `CreateResponse.RequiresAction`

RequiresAction is true when the customer has to complete a challenge (3DS) before the payment can settle.

### `CreateResponse.FailureCode`

FailureCode / FailureMessage are the provider's decline, when a confirmed intent was refused. The deposit is FAILED and a new purchase needs a new key.

### `quoteDTO.Principal`

The decimal-string forms are what a client renders. The minor-unit integers travel beside them because they are what the provider actually charged, and a client reconciling against a Stripe receipt needs the integer rather than a decimal it has to re-round.

### `Service.Create`

Create runs the whole purchase flow.

The ORDER is the design, and every step is durable before the next one can have an external effect:

1. price the purchase against the effective fee schedule (a refusal here has cost nothing);
2. claim the client key AND write the deposit CREATED with its immutable quote, in one transaction — the donor's PENDING-before-provider, with the client-idempotency claim folded into the same transaction so a lost claim cannot leave an orphan deposit;
3. bind the wallet's Stripe customer, serialized per wallet, under the deterministic key;
4. create the hosted Checkout session under a deposit-derived idempotency key;
5. advance to CHECKOUT_CREATED and store the response.

A crash anywhere from (2) on leaves a durable deposit the reconcile sweep will finish. A crash between (2) and (4) leaves a CREATED deposit with no session — which the donor could never recover from, because its scanner skipped rows with a blank external id and its webhook resolved by external id, so the row stayed PENDING forever (its own comment: "or forever, if the transaction had no externalId yet"). Here the sweep visits every nonterminal deposit regardless of whether it has a session, and a retry with the same client key re-drives step (4) against the same Stripe idempotency key.

- `req.PaymentMethodID = providerCardID`: resolveKind answers with the PROVIDER'S id for the card the request named, whichever identifier the caller used, and with the ADAPTER the purchase is created on (MP-5). Everything downstream — the persisted request body, the create — speaks to that provider, and its name is persisted on the deposit at claim time so every later step reads it from the row.
- `checkout := billing.CreateCheckoutInput{`: The provider request is built HERE, before the claim, and persisted with it. Everything in it is either fixed by the quote or derived from this instant's configuration — the session expiry, the return URLs, the product binding tag — and every one of those would differ on a later retry. Since a Stripe idempotency key is bound to the request BODY, a recomputed body is a rejected retry, and the rejection lands in the one case the key exists for: the first create succeeded and its response was lost.

  The customer id is the single field filled at call time; see [Service.startCheckout] for why that one is safe.
- `return s.replayResponse(ctx, claimed)`: A replay answers from the STORED response, never from a fresh provider call. Two live sessions for one deposit is two chances to pay, and the second one would carry an amount_total the settlement check has no reason to trust more than the first.
- `return CreateResponse{}, err`: The deposit stays CREATED and durable. The sweep will re-drive it, and a client retry with the same key re-drives it immediately — both against the same provider idempotency key AND the same persisted request body, so neither can produce a second session.
- `stored := out`: The stored response deliberately OMITS the callback token: only its hash was ever persisted, so a replay cannot hand it out again. That is the donor's "plaintext returned exactly once" property, and it is what makes a database dump not a bag of live capabilities.
- `log.Warn().Err(serr).Str("deposit_id", depositID).`: Non-fatal: the session exists and the customer can pay. A missing stored response only degrades the REPLAY path, which falls back to re-reading the deposit.

### `hostedCreateResponse`

hostedCreateResponse renders the answer for a hosted-page deposit. A server-minted URL travels as `checkout_url`; a browser-launched page travels as `hosted_launch` (MP-11).

- `out.ClientSecret = launch.ClientSecret`: The client secret is a capability to PAY this one deposit and nothing else, so it travels in the response exactly as the Elements client secret does.

### `checkoutDescription`

checkoutDescription is the line item the customer sees. It is a constant because it is part of the request BODY: a configurable one would change under a running deployment and break the idempotency of every in-flight re-drive.

### `Service.startCheckout`

startCheckout binds the customer and creates the session from the PERSISTED request.

Nothing about the body is recomputed here, and that is the fix rather than a style choice: a Stripe idempotency key is bound to the body, so the previous version — which recomputed `expires_at` from the current clock — sent a different body on every retry and was rejected with `idempotency_key_in_use`. The rejection landed exactly in the ambiguous-success case (the first create worked and its response was lost), which is the one case a retry cannot resolve on its own. Persisting the body also makes a re-drive independent of configuration and of secrets: changing the return base URL or rotating the binding secret cannot strand a deposit that is already in flight.

The CUSTOMER ID is the one field resolved at call time, because it cannot be persisted before the first call — it is created by the closure below, under its own deterministic key, inside this same call. It is safe, and the argument is exhaustive rather than hopeful: the customer create precedes the session create, so either (a) the first attempt bound a customer, and every re-drive reads that same bound id, or (b) it did not, in which case the session create never ran and the idempotency key is unused, so whatever id this attempt binds is a first use. There is no third case where a session exists under the key with a different customer.

- `customerID, err := s.bindCustomer(ctx, provider, dep.SubjectID, dep.WalletID, in.CustomerEmail)`: Step 3. Serialized per wallet, deterministic key, bind-once.
- `if hosted.AmountTotal != dep.Quote.GrossMinor ||`: The provider's own view of the payment is checked against the quote before it is recorded. One whose amount or livemode disagrees with what we asked for is one we must not hand to a customer — and the check is cheap here, where the alternative is discovering it at settlement, after the money moved.
- `if lerr := hostedLaunchAgrees(provider.Capabilities(), hosted); lerr != nil {`: THE LAUNCH IS CHECKED AGAINST THE ANCHOR before either is recorded or handed to a browser. A hosted-session provider mints a URL for the session the deposit binds; a browser-launched provider hands back the intent id and client secret for the intent the deposit binds. A launch that names another object — or names none — would send the customer to pay for something this deposit cannot be credited from.
- `log.Info().Str("deposit_id", dep.DepositID).`: The webhook beat us: the customer paid before this call finished recording the session. The transition is refused because it would regress a higher status, and that refusal is the CORRECT outcome — nothing is lost, since the session id is stamped by the settlement path too. Logged rather than returned.

### `hostedLaunchAgrees`

hostedLaunchAgrees is the launch-shape rule: exactly the shape the provider's capabilities promise, naming the object the deposit anchors on.

- `if l.ForSessionID != hosted.SessionID {`: The URL is accepted only with the adapter's word on WHICH session it was read off, and that must be the session the deposit binds.

### `Service.providerFor`

providerFor resolves the adapter a deposit's provider objects live at (MP-4). A row whose provider is not configured is a recorded refusal, never a fallback.

### `Service.providerNamed`

providerNamed resolves an adapter by name, for rows that carry the name directly (a card, a dispute, an inbox event).

### `Service.defaultProvider`

defaultProvider is where a purchase that names no saved card goes (MP-5).

### `Service.Providers`

Providers exposes the registry, for the HTTP layer's config route and the webhook mounting.

### `Service.bindCustomer`

bindCustomer binds the wallet's Stripe customer, creating it once under the deterministic key.

The provider call happens INSIDE the store's advisory lock, which is why the store takes a closure rather than returning a "you should create one now" boolean — that shape would put the check and the create in different critical sections and reintroduce the donor's race.

`email` is the one the deposit PERSISTED, not the one the current request carries: the customer body is bound to its idempotency key, so a re-drive after a crash between the provider's create and our bind has to present the same body the first attempt did.

- `body, merr := json.Marshal(in)`: The request material is persisted with the binding BEFORE the call (MP-10), so an ambiguous result has something to recover from.
- `request, err := replayCustomerRequest(in, persisted)`: The store hands back the bytes the FIRST attempt persisted; a retry presents exactly those under the same key, never a rebuilt body (an email that changed in between would otherwise turn a replay into a key-reuse refusal, or a second customer).

### `replayCustomerRequest`

replayCustomerRequest is the request a retry presents: the persisted body, WHOLE, when there is one. It is decoded into a zero value rather than over the current request, so a field the first body omitted (an empty `Email`) does not keep the value the retrying request now carries — that would present a different body under the original key. The key itself is not body; when the persisted row predates its storage the current (deterministic) key stands in.

### `customerLookup`

customerLookup is the optional adapter surface for a provider that can list customers by our merchant customer id: a retry after an ambiguous create asks it before presenting anything. A provider without it re-presents the persisted body under the same key.

### `Service.quoteFor`

quoteFor prices a purchase against the schedule that applies to the SUBJECT.

The tier (P2) is decided here and nowhere else: a personal account is priced against the `personal` schedule when finance has inserted one, and against the launch `any` schedule otherwise. The credits surface asks the same question through the same reader, so what it publishes is what this prices against.

- `if !money.IsMinorAligned(amount, schedule.MinorUnitScale) {`: Cent alignment is checked HERE, at the boundary, so the refusal names the rule. Deferring it to the minor-unit bridge would produce the same refusal from three stack frames deeper with no reference to D4.

### `Service.subjectIsPersonal`

subjectIsPersonal answers the fee tier's question. A store that cannot answer, or a read that fails, prices against `any` — the pre-P2 behaviour — and says so in the log rather than refusing a purchase over a pricing preference.

### `Service.replayResponse`

replayResponse answers a retried request.

- `out.Provider = string(claimed.Deposit.Provider)`: Stored responses predate the field; the row is the authority.
- `log.Warn().Str("deposit_id", claimed.Deposit.DepositID).`: A stored response we cannot decode is a bug in a past version of this code, not a reason to fail the customer's retry. Fall through to the row-derived answer.
- `dep := claimed.Deposit`: No stored response: the first attempt crashed between the claim and the provider call, or the stamp failed. Re-drive the checkout under the SAME Stripe idempotency key, which is why the key was persisted before the provider was ever contacted.
- `if err := s.redriveAllowed(ctx, dep); err != nil {`: Same gate as the sweep's re-drive: past the provider's idempotency retention the persisted key no longer replays, so a "retry" would be an unconditional create and could produce a second payable session for one deposit. A client retrying a day-old key gets the refusal rather than a second checkout URL.

### `Service.successURLFor`

successURLFor is where Stripe sends a customer who completed the checkout.

It carries `{CHECKOUT_SESSION_ID}`, which Stripe substitutes, and it deliberately does NOT carry the capability token. The reason is a hard constraint rather than a preference: a Stripe idempotency key is bound to the request BODY, so a retried session create whose `success_url` differs by even one character is rejected outright. A freshly minted random token in the URL would make every re-drive of a crashed create fail with an idempotency error — the exact recovery path the persisted key exists to enable.

So the redirect leg has TWO accepted credentials, and the callback verifies whichever arrives (see the handler):

- the PROVIDER-issued one: `session_id`, which Stripe substitutes here. It is ~60 characters of provider entropy, bound to this deposit through the UNIQUE `stripe_checkout_session_id` column, and known only to Stripe and the customer who paid.
- the SERVICE-issued one: the capability token, returned exactly once from the create call for a client that would rather run its own redirect flow.

Both are time-bounded by the same `callback_token_expires_at`, and neither is enumerable. Accepting two is not a weakening: each alone is sufficient evidence of "you were sent here by the checkout we created", and requiring both would break whichever flow the client did not choose.

The `{CHECKOUT_SESSION_ID}` query is Stripe's substitution syntax and travels only to a provider with hosted sessions. A provider without them (Airwallex) receives the bare, tokenless callback as its intent `return_url`. The callback then has no credential it can verify for that provider — Airwallex appends the intent id on return under a parameter name it does not document — so it REFUSES such a return (invalid capability), never accepts it; the customer app's own hosted launch uses its own return URL and never reaches this route.

### `Service.cancelURL`

cancelURL is where Stripe sends a customer who backed out.

It carries no credential and the handler reads no deposit state, because the cancel leg has genuinely nothing to do. A customer who clicks "back" has NOT cancelled the payment: the session is still open and still payable until it expires, so recording CANCELLED here would be a status the provider disagrees with — and one that the monotone rule would then have to be argued out of when the customer returns and pays.

The authoritative cancellation is `checkout.session.expired`, confirmed by the sweep. This URL exists only so Stripe has somewhere to send the browser.

### `Service.CallbackURLWithToken`

CallbackURLWithToken builds the service-issued-credential form of the success leg, for a client that holds the plaintext token from its create call.

### `Service.AppReturnURL`

AppReturnURL exposes the configured post-callback destination.

### `Service.Now`

Now is the service's clock, for the transport layer's envelopes.

### `Service.NeedsReconcile`

NeedsReconcile reports whether asking the provider about this deposit could still change anything: it is nonterminal, or it is negative-terminal and inside the late-settlement grace window.

It exists so the redirect callback and the sweep share ONE predicate. The callback used to test `Nonterminal()` directly, which meant a customer who paid after an out-of-order failure — and then followed Stripe's redirect back — was shown a failed purchase by the one code path that had both the deposit and a live provider connection in hand.

### `Service.TerminalGrace`

TerminalGrace exposes the configured window, for the handlers and the worker.

### `persistedCheckoutInput`

persistedCheckoutInput decodes the request body material the purchase claim stored before the first provider call.

A missing or unparseable one is a REFUSAL, not a reason to rebuild it. The whole point is that the bytes are the ones the first attempt used; rebuilding them is what produced the rejected retry this column exists to prevent, so a caller that cannot have them has to be parked for an operator instead of guessing. (No row written by this binary can hit it: the store refuses a claim whose provider request is absent.)

### `minorScaleOf`

minorScaleOf reads the minor-unit scale off a quote.

The store derives it from the quote's own fee schedule (a property of the CURRENCY, never a per-deposit copy that could claim USD with three decimal places), so a stored quote always carries it. The fallback exists only for a quote built in memory and never persisted, and it is the ISO-4217 default rather than a guess about this deployment.

### `quoteToDTO`

- `return "invalid"`: Unreachable for any amount inside D4's $25k cap; rendering "0" would be a lie, so the error is surfaced as an obviously wrong marker rather than a plausible number.

### `Service.BindParkedCustomer`

BindParkedCustomer is the operator's answer to a PARKED customer binding (plan §5.5): a wallet whose provider customer create ended ambiguously past the retry budget answers 503 on that provider until a human supplies the id.

The id is not trusted. It is VERIFIED through the adapter's own lookup — the customer the provider holds under this wallet's merchant reference must be the one offered — before the store binds it. An adapter with no lookup cannot verify, and an unverifiable id is refused rather than bound: binding a foreign customer would attach another buyer's cards to this wallet.

### `providerIdentity`

providerIdentity refuses an adapter's answer that claims another provider (MP-4). Raw object ids are unique only per provider (MP-2), so an answer that names the wrong one could resolve — and move money against — another provider's row with the same raw id. An empty name is the adapter's, then checked like any other.

## settle.go

The settlement command.

ONE command per provider economic effect, keyed `deposit:<id>:credit`. Every path that could credit a deposit — a `checkout.session.completed` webhook, a `payment_intent.succeeded` webhook, an async-payment webhook, the reconcile sweep's authoritative read, an operator's inbox replay — converges here, and the credit itself lands through B2's `deposit_credit` / `debt_repayment` typed operation.

Exactly-once comes from the LEDGER (LG-7's `(effect_type, source_id)` uniqueness on the deposit id), not from any caller. That is why converging on one command matters even though the ledger would refuse a duplicate anyway: with one command the invariant is stated where a reader can see it, and a duplicate is a no-op rather than a constraint violation to interpret.

Empty-versus-mismatched is a deliberate asymmetry in `verify`.

An EMPTY provider id or metadata value is "this payload did not carry that field", which is normal — a `payment_intent.*` event has no session id, a webhook whose expansion is configured in the dashboard may omit a customer. Refusing on absence would refuse legitimate events. A PRESENT value that disagrees is a different fact entirely and always refuses.

The fields that can never be absent — the amount, the currency and both livemode flags — have no empty case, so the asymmetry does not weaken the checks that actually bound the money.

### `verificationFailure`

verificationFailure names the field that disagreed, for the metric label and for the log. Naming the field is the difference between "verification failed" (which tells an operator nothing) and "amount_total was 2500 and we quoted 2580" (which tells them whether it is an attack, a tax setting, or adaptive pricing).

### `verify`

verify checks the provider's facts against the deposit, field by field.

EVERY field is checked and the first disagreement refuses ( "verify authoritative paid status + exact amount/currency/livemode/deposit-id/ org metadata before crediting"). There is deliberately no tolerance anywhere, including on the amount: a payment for a different amount than we quoted is not a payment for this deposit, whatever the difference.

`expectLivemode` is the PROCESS's band, not the deposit's, and both are checked. The deposit's livemode says which band it was created in; the process's says which band this binary is allowed to credit in. A test-mode deposit reaching a live process must not credit even though the deposit's own field agrees with the event's.

- `add("payment_status", "unpaid", "paid")`: The gate the design names explicitly: a `checkout.session.completed` whose `payment_status` is `unpaid` MUST NOT credit. It is not an error — the session completed, the payment did not — so the caller treats this refusal as "nothing to do yet" rather than as a failure.
- `add("provider", string(facts.Provider), string(dep.Provider))`: Facts from one provider about another provider's deposit have no innocent reading (MP-4).
- `if facts.AmountRefundedMinor > 0 {`: "Was paid" and "is still paid" are different questions, and only a read that expands the charge can answer the second one — a session's `payment_status` stays `paid` after a refund and after a dispute. So any path that re-reads (the reconcile sweep, a metadata-only recovery, an operator replay) refuses money the provider has already taken back, while a plain webhook payload leaves these fields zero and is unaffected.

  Crediting a refunded payment would not merely be wrong once: the credit is write-once and refund-eligibility reads it, so the wallet would hold spendable credit for money that is already back with the customer.
- `if facts.ChargeID != "" && dep.ProviderChargeID != "" &&`: The rest of the provenance chain, on the same present-and-disagreeing rule.

  These three used to be recorded without ever being compared: the settlement UPDATE writes them with `coalesce(stored, new)`, so a payload naming a DIFFERENT charge than the one already bound was silently discarded and the credit went through. Discarding is the safe half — the stored id survives — but it is silent about a fact that has no innocent reading: two different charges for one deposit means either two payments (of which we would be crediting one and ignoring the other) or an event from somewhere else. Both need a human, and neither is visible if the disagreement is dropped.

  The customer is included for the same reason it is write-once in the schema: it is who Stripe thinks paid, and a settlement whose customer disagrees with the wallet's bound customer is money arriving from an account we did not expect.

### `onlyReversalDisagreements`

onlyReversalDisagreements reports whether every disagreement is one of the two "the money came back" flags.

It is a whitelist rather than a subtraction, deliberately: a new field added to `verify` is NOT silently absorbed into the relaxed path, it fails closed. The alternative — "ignore these two and see what is left" — would quietly extend the relaxation to whatever the next reviewer adds.

### `CreditResult`

CreditResult is what the settlement command reports.

### `CreditResult.Applied`

Applied is true when THIS call wrote the effect. False with no error means the deposit was already credited (a replay), which is a success.

### `CreditResult.Skipped`

Skipped is true when the payment is not yet settled — an unpaid session, most often. It is not an error and not a credit.

### `Service.Credit`

Credit is the settlement command.

It takes the facts a caller extracted and then does NOT trust them for money. The deposit is re-resolved here — through our own UNIQUE provider-id columns first, the payload's metadata only as a last resort — and the credit itself rests on an AUTHORITATIVE RE-READ of the provider object that deposit already owns. See [Service.confirmPayment] for why the re-read is unconditional and [Service.metadataAttributionAllowed] for what a metadata-only attribution has to prove before it is allowed to mutate anything at all.

- `return CreditResult{}, billing.ErrInvalidRequest("provider payment facts must name their provider")`: (provider, id) or nothing (MP-2): facts that do not say which provider they came from cannot be resolved through any provider-id column.
- `if perr := provenanceAgrees(dep, facts); perr != nil {`: Immediately after resolution and before anything is read or credited. Resolution stops at the first matching identifier, so this is the only place that can notice the OTHER identifiers contradicting it.
- `return CreditResult{Deposit: dep, Skipped: true,`: Nothing asserted yet: an unpaid object is the ordinary "the session completed, the payment did not" case and must not alarm.

### `provenanceAgrees`

provenanceAgrees refuses facts whose provider ids disagree with the ones already bound to the deposit.

It runs on EVERY path that carries caller-supplied provider ids — the inbox drain and the exported settlement command alike — and it runs immediately after resolution, before anything is re-read or credited. The reason it cannot live only in the drain is the shape of resolution itself: `resolveDeposit` stops at the FIRST identifier that matches, so facts naming a foreign checkout session AND this deposit's real payment intent resolve through the intent, and the conflicting session would then simply be dropped on the floor while the stored session was confirmed and credited. The caller's ids are not evidence, but a caller's ids that CONTRADICT each other are a fact about the caller.

Present-and-disagreeing only: an ABSENT id is "this payload did not carry that field", which is normal — a `payment_intent.*` event has no session, a session event has no charge — and refusing on absence would refuse legitimate events. An unbound column is the same case from the other side.

All five provider objects are compared, not just the three a webhook usually carries. The balance transaction and the customer are the two a finance reconciliation joins on, so a disagreement there is the one most likely to be discovered by an accountant rather than by us.

The refusal is terminal: the same payload will say the same thing on every redelivery, so retrying is not a recovery path. A human has to decide which provider object is the real one.

- `log.Error().`: The comparison itself lives on the aggregate, because the STORE re-applies it under the deposit's row lock — this check is the early, loud one and not the authoritative one. What is added here is the log: the store's copy fires with a lock held and cannot afford to say much, and by the time an operator reads the refusal they want to know which object was claimed by whom.

### `Service.confirmPayment`

confirmPayment re-reads the provider object THIS DEPOSIT owns and returns what the provider says NOW.

It is unconditional, and that is the point. A stored payload — a webhook body in the inbox, whether it arrived a second ago or is being retried after a backlog, whether an operator replayed it or the drain picked it up — says what was true when the provider sent it. "Was paid" and "is still paid" are different questions: a Checkout session's `payment_status` stays `paid` after a refund and after a dispute, so a credit taken from stored bytes can move money that Stripe has already taken back. The credit is write-once and refund eligibility reads it, so nothing downstream can undo that.

Gating the re-read on "was this an operator replay" was not enough for exactly that reason: the ordinary paths — a backlogged event, an event retried after a transient failure, a redelivery — are just as capable of being stale, and they are far more common than a replay.

The object is the one on the DEPOSIT, never one named by the payload. A deposit with no recorded provider object cannot be confirmed and is refused rather than re-driven: an event asserting a payment must never be able to create a way to pay.

- `return billing.ProviderPaymentFacts{}, err`: A provider failure is NOT a refusal. It is retryable, and turning it into a terminal verdict would abandon a real payment because Stripe was briefly unavailable — the donor defect this service is built around.

### `Service.readAuthoritative`

readAuthoritative reads the provider object THIS DEPOSIT owns — the Checkout session when it has one, the PaymentIntent otherwise (P2's Elements and auto top-up deposits have no session at all).

The session is preferred when both are bound because it is the object the deposit was created as, and because a session read expands its intent anyway. A deposit with neither is refused, never re-driven: an assertion of payment must never be able to create a way to pay.

### `Service.metadataAttributionAllowed`

metadataAttributionAllowed is the gate every metadata-only attribution passes before it may cause ANY mutation — a credit, a status advance or a provider-id binding.

\# Why metadata is not identity

Resolution through `deposits.stripe_checkout_session_id` or `stripe_payment_intent_id` is unforgeable: those columns hold ids WE created, and they are UNIQUE, so an object that resolves through one of them is definitionally the object we made. Metadata resolution has none of that. It selects the row using a value from the payload, and every check that follows then compares the payload against the row the payload chose — leaving amount, currency and livemode, all three of which the payer picks.

So another product on the same Stripe account, or a webhook secret paired with an API key from a DIFFERENT account (the boot band check proves a band, not an account identity), could name our deposit id and have us act on its object. That is not only a crediting hazard: a foreign `payment_intent.payment_failed` or `checkout.session.expired` could otherwise poison a live deposit's status, and a foreign object's ids could be bound to it write-once.

\# What has to be true instead

1. the PRODUCT BINDING verifies — an HMAC over (deposit id, subject id, gross, quote version) keyed by a server secret and written into the object's metadata at session creation. It is the one metadata value a foreign caller cannot produce.
2. the subject is PRESENT and matches. Elsewhere an absent metadata value is tolerated because payloads legitimately omit fields; here the payload IS the identity, so an omission is indistinguishable from a foreign object.
3. the deposit already owns a provider object, so the claim can be CONVERGED onto something we created and re-read through our own credential.

(3) is not redundant with (1). The tag covers the deposit and the money, not the provider object id, so a same-account product can copy a valid tag onto its own session; without convergence the re-read would then confirm THAT object, in our own account, and every check would pass.

- `return refuse("the object names a different deposit", "deposit_mismatch")`: Unreachable — this path exists because facts.DepositID selected the row — asserted because the consequence would be acting on the wrong deposit.

### `Service.creditDeposit`

creditDeposit is the command with the deposit already resolved. The reconcile sweep uses it directly, since it starts from a deposit row.

- `if len(failures) == 1 && failures[0].field == "payment_status" {`: An unpaid payment is the ONE refusal that is not an alarm: it is the ordinary state of a session that completed without settling. Every other disagreement means the provider charged something other than what we quoted, and that is a page.
- `if s.disputes != nil && onlyReversalDisagreements(failures) && dep.CreditedPrincipal.IsPositive() {`: THE B4a RELAXATION.

  A CREDITED deposit whose only disagreements are the two reversal flags is not a verification failure any more: the credit is settled history, the money coming back is a MODELLED ledger operation, and paging an operator for it was B3's honest answer only because that operation did not exist yet. Now it does, so the path becomes an idempotent decision — already reversed, or reverse it now — and it pages for nothing.

  The narrowness is the safety property. Only `amount_refunded` and `disputed`, only on a deposit that is already credited, and only when every other field still agrees. An amount that disagrees with the quote, a livemode that disagrees with the band, a foreign charge: all still terminal refusals with a page, because none of them has a modelled resolution.
- `final, ferr := s.store.ReadDeposit(ctx, dep.DepositID)`: The deposit is re-read rather than returned from the stale view: the reconciliation above moved its reversal aggregates, and a caller that showed the pre-reversal figures would report a balance that had already changed.
- `Terminal: true,`: Terminal: the payload will say the same thing on every redelivery, so retrying is not a recovery path — a human has to look.

### `resolution`

resolveDeposit finds the deposit a set of provider facts belongs to.

The order is by decreasing authority: our own UNIQUE columns first, the payload's metadata last. Metadata is caller-writable at the provider — the donor made it the identity index and had to defend the resulting query against injection and case-folding — so it resolves nothing here that a unique column could resolve, and when it is the only thing available the subsequent `verify` still compares it against the row it selected. resolution records HOW a deposit was found, because the answer changes what the caller is allowed to do with it. It is a return value rather than a field on the facts so it cannot be set by whoever built the facts.

### `resolvedByProviderID`

resolvedByProviderID means one of OUR unique columns matched: the object carries an id we created, so the attribution is unforgeable.

### `resolvedByMetadata`

resolvedByMetadata means only the payload's `tokevo_deposit_id` matched, i.e. the row was selected using a value the payer could write.

### `Service.resolveDeposit`

- `provider := facts.Provider`: Every provider-id lookup is (provider, id), never id alone (MP-2). Facts with no provider can only come from in-process code, so the provider-id lookups are simply unavailable to them and the metadata path — with its binding gate — is all that remains.
- `if s.disputes != nil && provider != "" {`: The CHARGE, for B4a. It is the most reliable link a dispute or a dashboard refund has to us — an id the provider created and we bound at settlement, UNIQUE per provider on the deposit — and it is tried after the session and the intent only because a payment event that carries all three resolves identically through any of them.
- `return billing.Deposit{}, resolvedByMetadata, &billing.ProtocolError{`: No identifier at all. This is a real case rather than a defensive one: one Stripe account can serve more than this service, so an event that names nothing we know is not ours. It is NOT an error, and the caller records it as an unattributable event.

### `depositResolver`

depositResolver is the optional provider-id lookup half of the store.

It is asserted rather than required on billing.DepositStore because those two methods exist purely for event attribution and have no business on the port a test fake has to implement in full. A fake that omits them makes the command fall back to metadata resolution, which is exactly what happens in production for a payment-intent event with no known intent id.

### `Service.Reconcile`

Reconcile brings ONE deposit closer to terminal, using the provider as the authority. It is the SWEEP's per-deposit body, and the only entry point that may CREATE anything.

The create is the sweep's alone for a reason. A deposit with no session is one whose create crashed before or during the provider call — the donor's scanner skipped exactly those rows (`externalId == ""` was a bare `continue`, and its own comment admits a row could stay PENDING "forever") — and re-driving it under the persisted idempotency key and the persisted request body either returns the original session or creates the only one. Nothing about an incoming EVENT justifies that: see [Service.reconcileExisting].

- `return dep, nil`: A negative-terminal deposit with no provider object, visited under the grace window. There is nothing to ask the provider about — no object ever existed — and re-driving a create for a payment the provider already refused would create a NEW chance to pay against a deposit the customer has moved on from.

### `Service.reconcileExisting`

reconcileExisting asks the provider about the payment this deposit ALREADY owns, and never creates one.

This is the operation every event-driven path uses, and the distinction from [Service.Reconcile] is the whole point. A stored event asserting "this deposit was paid" used to reach a code path that, for a deposit with no session, would CREATE one — so an event claiming a payment could mint a fresh payable session for a purchase nobody had paid for. An assertion of payment is the last thing that should be allowed to create a way to pay.

A deposit with no persisted provider object is therefore a refusal here rather than a re-drive: there is nothing to confirm the claim against, and confirming is the only thing this operation does.

- `if parked, perr := s.parkAmbiguousConfirm(ctx, dep, facts); perr != nil {`: MP-15: a separately-confirmed intent found still awaiting a payment method with a persisted confirm request is a confirm of UNKNOWN outcome. On a provider whose idempotency retention is undocumented it is parked, never re-confirmed automatically.
- `facts = s.abandonStaleIntent(ctx, dep, facts)`: P2: an intent nobody confirmed does not expire on its own the way a session does. Past the session TTL it is cancelled AT THE PROVIDER, and the provider's word after the cancel is what gets recorded — never a local guess at a terminal status.
- `status := statusFromFacts(facts)`: Not settled. Record what the provider says through the monotone transition, which refuses a regression on its own — so a stale read cannot undo a newer webhook.
- `log.Warn().Str("deposit_id", dep.DepositID).Str("source", facts.Source).`: Unreachable: this line is below the `facts.Paid` branch, and statusFromFacts only answers SUCCEEDED for a paid payment. It is clamped rather than passed on because SUCCEEDED is reachable only through the settlement command (deposits_succeeded_iff_credited), so attempting it here would refuse — and a refusal is the wrong signal for "the provider says paid and something above already handled it".
- `ClearPark: dep.Parked() && status.IsTerminal(),`: The provider's OWN terminal verdict ends a park: there is nothing left for a human to decide about a payment the provider has cancelled or refused. A nonterminal read leaves the park exactly as it was.
- `return updated, nil`: The transition was refused as non-monotone, which means the stored state is already at least as advanced. Nothing to do, and not a failure — `updated` carries the truthful current state.

### `confirmInFlightGrace`

confirmInFlightGrace is how long after its request was persisted a separate confirm is presumed still in flight (an HTTP call plus the drain's own stamp), before a missing outcome counts as lost.

### `Service.parkAmbiguousConfirm`

parkAmbiguousConfirm is the recovery rule for a SEPARATE confirm (MP-15) whose outcome was lost.

The shape it looks for is exact: the deposit is anchored on an intent, the provider confirms in a second call, the purchase operation has a PERSISTED confirm request — which is written only immediately before the confirm is sent — and the authoritative read says the intent is still awaiting a payment method. That combination means a confirm was sent and its answer never recorded. Re-sending it would be a second charge attempt under a key whose retention the provider does not document, so the deposit is PARKED with `confirm_ambiguous`; the operator's reconcile verb re-reads it — SUCCEEDED credits through the ordinary path, still-unconfirmed offers the cancel the abandonment path also performs after the checkout TTL — and no second payment is ever minted. A browser-confirmed intent has no persisted confirm request and is untouched here.

Inside a DOCUMENTED retention window a re-confirm under the same key is a replay and the deposit is left to the ordinary path.

- `if dep.PaymentStatus.IsTerminal() {`: A deposit that already recorded a TERMINAL verdict has no lost outcome: a declined separate confirm leaves the intent payable at the provider (REQUIRES_PAYMENT_METHOD) and the persisted confirm request in place, and the terminal-grace re-read would otherwise read exactly the shape below and park a decline as ambiguous — a false page, and a FAILED deposit hidden from the sweep.
- `if op.UpdatedAge < confirmInFlightGrace {`: The confirm request is persisted IMMEDIATELY before the confirm is sent and stamps the operation's updated_at, so an operation younger than the grace is a confirm that may still be in flight — its answer is not lost, it has not arrived. Only an outcome missing past the grace is ambiguous. Keyed off the confirm's own timestamp, not the deposit's age or the retention policy: for a provider whose retention is unknown the policy never permits a re-drive, which would have parked (and paged) every in-flight confirm. Measured on the DATABASE clock at both ends (the stamp and UpdatedAge), so skew between the replica that sent the confirm and the one sweeping cannot shrink the grace.

### `statusFromFacts`

statusFromFacts is the sweep's status verdict.

It prefers the provider's OWN mapped status, which is what makes the sweep able to terminate: an expired, unpaid session maps to CANCELLED, so an abandoned checkout leaves the queue without needing a `checkout.session.expired` webhook to have arrived. Without that the sweep could only ever conclude "not paid yet", and every abandoned purchase would be swept indefinitely and closable only by hand.

The fallback is deliberately CONSERVATIVE, and that direction matters more than the terminating one. A source that carried no usable status maps to a nonterminal state, because guessing a terminal one abandons a payment that may still land — and abandoning a real payment is the single outcome no later process can repair.

- `return billing.PaymentCheckoutCreated`: A session with no payment intent has not been paid for at all, and no status came through to say whether it is still open. Nonterminal.

### `Service.AgeAlert`

AgeAlert is the age-based alert. It logs and it moves a gauge — both, because a log line is what an on-call engineer reads at 3am and a gauge is what pages them in the first place.

## worker.go

### `Worker`

Worker is the background half of B3: the inbox drain and the two reconcile sweeps, each under its own ShedLock lease.

Each job takes a SEPARATE lease. One shared lease would serialise the drain behind the sweep, and the sweep is the slow one — a backlog of nonterminal deposits would then delay every webhook's effect, which is the opposite of what the store-and-drain split bought.

### `leaser`

leaser is the ShedLock surface the loops use.

It is an interface rather than the concrete \*shedlock.Lock for one reason: the wrapper below is the thing that keeps a panicking row from taking the process down, and a wrapper that can only be exercised against a live Postgres is a wrapper nobody tests. `*shedlock.Lock` satisfies it, so production is unchanged.

### `jobInboxDrain`

The job labels. Every background pass carries one, and it is the label on both `tokevo_billing_job_panics_total` and `tokevo_billing_job_last_success_timestamp_seconds`.

The four LOOP labels say "this whole cycle completed"; the four PASS labels inside the full sweep say "this particular query answered". Both exist because one failing pass no longer aborts its siblings, so "the cycle ran" and "the dispute gauges are fresh" became different facts — and the second is the one an operator needs when a gauge is holding a value.

- `)`: jobDisputeDiscovery is declared in discovery.go.

### `WorkerConfig`

WorkerConfig is the schedule. Every interval is config; the RELATIONSHIPS between them are not, and [NewWorker] enforces them.

### `WorkerConfig.DrainInterval`

DrainInterval is how often the inbox is drained.

### `WorkerConfig.ShortScanInterval`

ShortScanInterval and ShortScanWindow are the responsive pass.

### `WorkerConfig.FullSweepInterval`

FullSweepInterval is the correctness pass over every nonterminal deposit.

### `WorkerConfig.StuckAfter`

StuckAfter is the age at which unresolved provider state is an alert.

### `WorkerConfig.AutoTopupInterval`

AutoTopupInterval is the auto top-up job's cadence (P2). Zero takes 30s.

### `NewWorker`

NewWorker builds the worker.

- `if lock != nil {`: A typed nil pointer stored in an interface field is NOT nil, and the cycle's "no lease available" guard reads that field. Filtering the nil here keeps the guard a guard instead of turning a missing lock into a nil-pointer dereference inside Guarded — on a payment-provider job, whose whole reason for holding a lease is that running it unguarded on N replicas is N charges.

### `loopSpec`

loopSpec is one background loop: its lease, its labels and its schedule.

It is a struct rather than six positional parameters because the two label fields are easy to transpose and the consequence of transposing them is a dashboard that attributes one job's panics to another.

### `loopSpec.name`

name is the ShedLock lease name. It is deployment-wide: every replica competes for it, and exactly one wins each tick.

### `loopSpec.job`

job labels this loop's liveness and panic series.

### `loopSpec.kind`

kind labels `tokevo_billing_reconcile_sweeps_total`, whose existing values are the sweep kinds (`short`, `full`, `disputes`). The drain and the auto top-up loop bring their own, because the `skipped_lock` outcome is recorded for every loop and a loop that shared the sweeps' label would make `sum by (kind)` add lock contention to sweep runs.

### `Worker.Run`

Run starts the loops and returns. They stop when ctx is cancelled.

- `if w.svc.AutoTopupAvailable() {`: P2's auto top-up, under its OWN lease: it charges cards, so it must run on exactly one replica at a time, and it must not be serialised behind the sweep. It runs only when the store implements the ports it needs.

### `Worker.drainLease`

drainLease is the drain's `atMostFor`: long enough that a slow batch does not lose its lease mid-flight, short enough that a crashed pod's lease clears in seconds rather than minutes.

### `Worker.drainHold`

drainHold is the drain's `atLeastFor`. Half the interval, so a fast drain on an N-replica deployment runs about once per interval in total rather than N times — every replica's ticker fires at the same instant.

### `Worker.loop`

loop runs `fn` on a ticker, under the named lease.

It uses a ticker rather than sleep-in-a-loop so a slow run does not shift the schedule, and it runs nothing on the first tick — a process that ran every job immediately at boot would make a rolling restart a thundering herd against the provider.

The whole body of a tick is [Worker.runCycle], which is the ONE place a cycle's panic is contained and its outcome recorded. A loop added later inherits both by construction, which is the point of there being one wrapper.

### `Worker.runCycle`

runCycle runs one tick: the lease, the pass, and the record of what happened.

\# Why the recover is here and not inside fn

These loops run in their own goroutines inside the billing process, and an unrecovered panic in a goroutine is not recoverable by anybody else — it kills the process. One bad deposit row would therefore stop the inbox drain, both sweeps and the auto top-up job, i.e. all of the money machinery, and the only evidence would be a restart. That is the failure mode the design names: core's sibling jobs have had `recoverCycle` for exactly this reason and billing's loops had nothing.

The recover sits OUTSIDE the Guarded call on purpose. The panic unwinds THROUGH Guarded, so its deferred release runs and the lease is freed as if the pass had merely failed; recovering inside `fn` would work for a panicking pass but not for a panic raised by the lease code itself.

It is not a swallow. The panic is logged with its stack and COUNTED, because a loop that panics every tick is a hard outage of the deposit machinery wearing the costume of a healthy process — which is what a bare recover() would build.

- `log.Error().Str("job", spec.name).Msg("no distributed lease available; skipping the run rather than running...`: No lease available means no single-writer guarantee. The donor's wrapper makes the same call — "no distributed lock available" and SKIP — and the reason is that these jobs contact a payment provider: running them unguarded on N replicas is N times the provider calls and N chances to race on a deposit row.
- `log.Error().Err(err).Str("job", spec.name).Msg("billing background job failed")`: Logged, never returned: one failing job must not unschedule itself or its siblings. The liveness stamp is deliberately NOT advanced, so a job that fails every tick goes stale and pages even though the process is healthy and the gauges are holding their last good values.
- `w.svc.countSweep(spec.kind, "skipped_lock")`: The `skipped_lock` outcome. It was documented on this counter from the start and nothing ever incremented it, so lock contention — the normal state of an N-replica deployment, and the abnormal state of a deployment whose lease is stuck held — was invisible. It is recorded rather than dropped because a sweep that never wins its lease looks identical to a healthy one in every other metric.

### `Worker.recoverCycle`

recoverCycle contains a panicking cycle to that cycle. See [Worker.runCycle].

### `Worker.fullSweepOnce`

fullSweepOnce is the correctness cycle: the deposit sweep plus the three gauge refreshes that ride on its lease.

\# Why the passes are independent

They were sequential-with-early-return, and the deposit sweep was first. A broken deposit query therefore skipped the inbox, dispute and refund passes entirely — and each of those publishes a GAUGE. A gauge that is not written keeps its last value, so the dashboard went on reporting the last healthy numbers for four subsystems while none of them had run. Every alert stayed green during exactly the incident they exist for.

So each pass runs whatever the others did, every error is collected (not just the first — "the dispute sweep also failed" is the difference between one bad query and a database that is gone), and each pass stamps its OWN `last_success_timestamp_seconds`. That stamp is the signal that survives every failure path in this file: a stale gauge is indistinguishable from a healthy one, and the timestamp beside it is what tells them apart.

The three riders share the sweep's lease rather than taking their own: they are read-mostly refreshes, and three more leases would be three locks' worth of coordination for three queries. Two of them DO contact the provider (the dispute re-read and the refund resume), which is why they must stay under a lease at all — otherwise every replica issues those reads.

- `if _, serr := w.svc.SweepInbox(ctx, w.cfg.StuckAfter); serr != nil {`: The inbox stuck-count gauge. Published from the FULL sweep's lease because it is a read-only gauge refresh; see the note above on why it does not take a lease of its own.
- `if _, derr := w.svc.SweepDisputes(ctx, w.cfg.StuckAfter, 500); derr != nil {`: B4a's dispute pass. The lease matters more here, because this one DOES contact the provider: it re-reads the disputes that have been open past the alert threshold, so a lost `charge.dispute.closed` cannot leave a wallet frozen forever.
- `if rep, xerr := w.svc.DiscoverDisputes(ctx, 2*w.cfg.FullSweepInterval+7*24*time.Hour); xerr != nil {`: the dispute DISCOVERY pass, for the providers whose adapter can list disputes by update time. Under this lease for the same reason as the re-read above: it contacts the provider. The stuck threshold is 2 × FullSweepInterval + 7 days — with the shrinking window rule, a watermark that far behind means discovery cannot complete even small windows.
- `if _, rerr := w.svc.SweepRefundOrders(ctx, time.Minute, w.cfg.ShortScanInterval, 100); rerr != nil {`: B4b's refund resume: it too contacts the provider (an in-flight order is resolved by re-reading the charge), and its rotation-by-attempt ordering makes the capped batch drain rather than re-read its own head. One minute of minimum age keeps it off orders whose own HTTP request is still running; the retry spacing is the short-scan interval, because a refund the provider answered `pending` gains nothing from being asked more often than we ask about everything else.
- `return errors.Join(errs...)`: Joined, not first-wins. The loop logs this and the cycle's own liveness stamp stays where it was, so "one pass failed" and "everything failed" are distinguishable both in the log and on the four per-pass timestamps.
