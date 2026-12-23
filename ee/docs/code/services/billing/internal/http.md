# ee/services/billing/internal/http

## depositdto.go

### `depositResponse`

depositResponse is the support-grade deposit view (plan D1: "support-grade, not rich").

It publishes all FOUR orthogonal aggregates plus the derived display status, and it deliberately publishes them side by side rather than collapsing them. "The provider says this expired, we credited nothing, and a human closed it" is three facts, and a consumer that can only see one of them cannot tell a stuck payment from an abandoned one.

It does NOT publish the callback token hash, the internal wallet id, or the reconcile bookkeeping. Those are operator concerns and live on the ops surface.

### `depositResponse.Status`

Status is the DERIVED display status; PaymentStatus is the provider aggregate underneath it. Both, because the derived one is what a UI renders and the raw one is what a support engineer needs when the derived one is surprising.

### `depositResponse.DebtRepaidAmount`

DebtRepaidAmount is LG-23's snapshot. It is published because it is the reason a purchase may be refund-ineligible, and a customer told "not refundable" with no visible reason files a ticket.

### `depositResponse.ReversedTotal`

ReversedTotal and ReversalCompensatedTotal are B4a's chargeback aggregates, published for the same reason `debt_repaid_amount` is: they are why a purchase's credit is gone, and a customer whose balance dropped with no visible reason files a ticket. They are SEPARATE from `refunded_total` because a chargeback is not a refund — the customer did not ask for it, and it may have left the wallet in debt.

### `depositResponse.Provider`

Provider names the adapter every provider id below belongs to (MP-11).

### `depositResponse.BalanceTransactionID`

BalanceTransactionID is what a finance reconciliation joins on against Stripe's payout ledger, so it is published rather than kept internal.

### `depositResponse.NeedsAttention`

NeedsAttention says the machine has stopped trying and handed this payment to a person (`deposits.parked_at`).

It is published to the CALLER, not just to the ops surface, because without it a parked deposit renders as `pending` forever: the derived status has no parked value (it is not a payment status — the provider has said nothing, and what happened is that we stopped asking), and a customer who has paid and is being shown a spinner has no way to learn that a human is needed. "Pending, and someone is looking at it" and "pending, and nobody will ever look at it again" are the two states a support ticket is opened to distinguish.

The park REASON is deliberately NOT here. It is machine text about our own idempotency window and provider bookkeeping, it is already on the ops view, and this DTO does not publish the sweep's internals (see the type comment). A boolean and a timestamp are what a caller can act on: contact support, and say since when.

### `depositResponse.DepositKind`

The P2 fields. DepositKind says how the purchase was made; ReceiptURL is the provider's receipt, TokevoReceiptURL ours, each published under the deployment's receipt mode and — for ours — only once the deposit is SUCCEEDED, because a receipt for an unsettled payment is a receipt for nothing. PaymentMethod is the card the settled charge was paid with.

### `cardSummary`

cardSummary is the card a charge was paid with: brand and last four, which is exactly what a receipt shows and nothing a fraudster could use.

### `tokevoReceiptPath`

tokevoReceiptPath is our receipt's path, relative to the gateway's /v1/billing prefix so the same string serves through the gateway and directly.

### `depositToDTOWith`

depositToDTOWith renders the customer view under a receipt mode.

`providerHasReceipt` is the deposit's provider's capability (MP-13). A SUCCEEDED deposit ALWAYS has a receipt (MP-14): the mode says which one it prefers, and when the provider has none the Tokevo receipt is published regardless of mode.

- `if d.PaymentStatus == billing.PaymentSucceeded {`: MP-14: the Tokevo receipt exists for EVERY settled purchase, whatever the mode prefers and whether or not the provider has one of its own. The mode decides only whether the provider's receipt is shown beside it.

### `depositToDTO`

- `NeedsAttention:      d.Parked() && d.ManuallyClosedAt == nil,`: A CLOSED DEPOSIT NEEDS NOBODY, EVEN THOUGH ITS `parked_at` IS STILL SET. `CloseDepositManually` does not clear the park stamp — only the credit path does — so `d.Parked()` alone keeps saying "needs attention" about a purchase an operator has already ruled on, forever. That is also the rule `DepositGauges` already applies (`AND manually_closed_at IS NULL` on both parked subqueries), and the caller-facing answer must not disagree with the gauge an operator is paged from.

### `checkoutOutcomeResponse`

checkoutOutcomeResponse is what the UNAUTHENTICATED redirect leg answers.

It is deliberately much narrower than [depositResponse], because its credential is a CAPABILITY rather than an identity: it proves "you were sent here by the checkout we created" and nothing about who you are. A link pasted into a chat, or a `session_id` sitting in a browser history on a shared machine, is enough to fetch it.

So it carries only what the person who just paid needs: what happened, and how much credit this purchase produced. Everything else on a deposit is a fact about the ORGANISATION — `debt_repaid_amount` says the org had a chargeback or an adjustment against it, `refunded_total` and `reversible_exposure` say how much has been clawed back, and the provider object ids are joinable against a Stripe dashboard. None of that belongs behind a capability, and the support-grade view that does publish it sits behind a delegation JWT with `org.billing.view`.

### `checkoutOutcomeResponse.Status`

Status is the DERIVED display status, which is already a coarse public vocabulary ("credited", "pending", "failed", …) rather than the provider's own.

### `checkoutOutcomeResponse.Credited`

Credited is the credit this purchase produced, as a decimal string. Zero until the settlement command has run, so a customer whose asynchronous payment has not landed is not shown "credited".

### `opsDepositResponse`

opsDepositResponse is the operator view: the customer view plus the sweep's bookkeeping and the age the alert is keyed on.

### `opsDepositResponse.ParkedAt`

ParkedAt and ParkReason are the machine's admission that it has no safe automatic action left. They are the FIRST thing an operator should see on a listing, because a parked deposit is the only kind that will never move again without them.

### `opsDepositResponse.SubjectID`

SubjectID is the org. On the customer view it would be redundant (the caller IS the org); here it is the first thing an operator needs.

### `opsInboxResponse`

opsInboxResponse is the stuck-event view.

The PAYLOAD is deliberately absent. It is the raw provider event, it can be large, and a listing endpoint that inlines it turns "show me the stuck events" into a multi-megabyte response. What an operator needs to decide whether to replay is the type, the age, the attempt count and the error.

### `opsInboxResponse.ProviderEventID`

ProviderEventID is the QUALIFIED key the replay verb takes (MP-3).

### `opsInboxResponse.ReplayedAt`

ReplayedAt and ReplayedBy record that an operator already re-opened this event. Without them the second operator to look at a stuck event cannot tell "nobody has tried" from "somebody tried and it failed again", which is the difference between pressing replay and escalating.

### `opsInboxResponse.Outcome`

Outcome and OutcomeDetail are what the drain DID (B4a). A processed event with no settlement command used to be silent about whether it was ignored, not ours, or refused — and for a dispute those three have very different operational meanings.

### `opsDisputeResponse`

opsDisputeResponse is the dispute queue's row ("list open disputes w/ ages + wallet freeze states").

The wallet's freeze state travels WITH the dispute because the two questions are always asked together, and `active_freeze_holds` is the one that answers what an operator actually wants to know: whether closing this dispute will thaw the wallet. Any value above one means no.

### `opsDisputeResponse.DisputeID`

DisputeID is the QUALIFIED key the close verb takes (MP-3); Provider and ProviderDisputeID are its two halves.

### `opsDisputeResponse.Amount`

Amount is what the provider withdrew (principal plus our fee); Debited is what the wallet was actually charged; PlatformLoss is the difference. They are three columns rather than one because they are three different meanings and adding them together is a category error (plan r5 note 2).

### `opsDisputeResponse.WriteOffReview`

WriteOffReview is written-off credit whose debit is undecided. Above zero, the dispute may be waiting for the write-off verb.

### `opsFreezeHoldResponse`

opsFreezeHoldResponse is one reason a wallet is frozen.

## deposits.go

### `DepositAPI`

DepositAPI is the gateway-facing deposit surface plus the two callback legs.

### `DepositAPI.ReceiptMode`

ReceiptMode says which receipt links the customer-facing DTOs publish (P2). Empty reads as `both`.

### `DepositAPI.Providers`

Providers answers whether a deposit's provider has a receipt URL (MP-13), so MP-14 can publish the Tokevo receipt when it does not.

### `DepositAPI.providerHasReceipt`

providerHasReceipt is the deposit's provider's receipt capability. An unconfigured provider (a row this deployment cannot route) is read as having none, so the Tokevo receipt is published for it.

### `createDepositRequest`

createDepositRequest is the wire shape of POST /v1/billing/deposits.

The amount is a DECIMAL STRING, never a JSON number, for the reason the DTO file states: a JSON number is an IEEE-754 double in every mainstream parser, and a purchase amount that survives the encoder and not the decoder is a customer charged something they did not type.

There are deliberately no `success_url` / `cancel_url` fields. Billing owns both (see deposits.Config.ReturnBaseURL): a client-supplied return URL on a route that mints a capability is an open redirect that leaks the capability through the Referer of whatever page the attacker names.

### `createDepositRequest.ClientOperationKey`

ClientOperationKey is REQUIRED. Without it a retried request is indistinguishable from a second purchase.

### `createDepositRequest.Mode`

Mode is `elements` or `checkout`; empty takes the deployment default (P2).

### `createDepositRequest.PaymentMethodID`

PaymentMethodID is a saved card's provider id (elements only).

### `createDepositRequest.SavePaymentMethod`

SavePaymentMethod keeps the card the customer enters, for auto top-up.

### `DepositAPI.PostDeposit`

PostDeposit is POST /v1/billing/deposits.

Gateway-gated on `org.billing.manage` (the catch-all entry in gatewayRoutePolicies covers every non-GET verb under /v1/billing), and the payer is resolved from the delegation token's subject claim — never from the body. PB-5 rejects request-time org selection outright: a caller-selectable payer is spoofable and is not a security boundary.

- `key := strings.TrimSpace(req.ClientOperationKey)`: The idempotency key may also arrive as a header, which is what most HTTP clients and every Stripe-shaped SDK expect. The body wins when both are present and disagree only in the sense that the body is checked first — there is no merging, because a request naming two different keys has no single intent.
- `email := ""`: The principal's email, from the VERIFIED claims, so the Stripe customer created for this wallet receives Stripe's own receipts. It is read from the claims the middleware verified, never from the body.
- `status = http.StatusOK`: A replay is 200, not 201: nothing was created. The distinction is what lets a client tell "my retry was absorbed" from "I just started a second purchase", which is the whole reason the key is mandatory.

### `DepositAPI.GetDeposit`

GetDeposit is GET /v1/billing/deposits/:depositId — the support-grade read.

It is scoped to the caller's own subject. A deposit id is a UUID and therefore unguessable, but "unguessable" is not an authorization model: a leaked id from a log or a screenshot must not read another org's purchase.

- `writeError(c, billing.ErrDepositNotFound(c.Param("depositId")))`: The SAME answer a missing deposit gets. Distinguishing them would build a cross-org existence oracle out of a 403.

### `DepositAPI.GetDeposits`

GetDeposits is GET /v1/billing/deposits — the caller-facing purchase history.

It exists because without it there ISN'T one. Until D2 the billing service published a create and a by-id read, and listing lived only on the operator surface behind its own service token — so the web UI rendered the purchases THAT BROWSER had started, out of a local record, and said so on the screen. A history that is per-device is not a history: a purchase made on a phone, by a colleague, or before a cache clear was simply absent, and absent is exactly what a customer looking for a missing payment reads as "you never took my money".

Scoping is the resolved subject and nothing else. There is no org parameter to pass, correct or otherwise (PB-5), and the store takes the subject as its own required field rather than as one filter among many.

Pagination is a KEYSET, exposed as an opaque-ish (before, before_id) pair echoed back as `next`. An offset over a table a customer is adding rows to repeats and skips purchases, and "page 2 is missing a payment" is indistinguishable from the failure this endpoint was added to rule out.

- `before, beforeID := strings.TrimSpace(c.Query("before")), strings.TrimSpace(c.Query("before_id"))`: Both halves of the cursor or neither. Half a keyset silently means "start again from the newest", which is the repeat this pagination shape exists to avoid — so it is refused rather than interpreted.
- `if len(found) == q.PageSize() {`: The cursor is published only when the page was FULL. A short page is the end of the history, and handing back a cursor there would have a client make one more request to learn what this response already knew.

### `DepositAPI.GetSuccessCallback`

GetSuccessCallback is GET /v1/billing/checkout/success/:depositId.

OUTSIDE the identity group: Stripe returns the customer's browser here as a top-level navigation, so there is no Authorization header and no delegation JWT to have. The credential is a capability instead, and TWO are accepted:

- `session_id`, which Stripe substitutes into the success URL. It is provider-issued, ~60 characters of entropy, and bound to this deposit through the UNIQUE `stripe_checkout_session_id` column.
- `token`, the service-issued capability returned exactly once from the create call, for a client running its own redirect flow.

Two are accepted because the Stripe idempotency key is bound to the request body: a random token embedded in `success_url` would make every re-drive of a crashed create fail with an idempotency error. See deposits.Service.successURLFor.

The handler does a synchronous reconcile so a customer who just paid sees the credited balance immediately rather than after the next webhook. That is a LATENCY optimisation and nothing more — the webhook and the sweep are what guarantee the credit, and a failure here is not surfaced as a payment failure.

- `writeError(c, invalidCapability())`: Deliberately the generic capability refusal rather than the store's 404: an unauthenticated route must not tell a caller whether a deposit id exists.
- `if a.Service.NeedsReconcile(dep) {`: Best-effort. A provider hiccup here must not look like a failed payment to the customer, so the error is logged and the current state is returned.

  The predicate is NeedsReconcile rather than Nonterminal: a deposit an out-of-order failure event already marked FAILED can still have settled, and this handler — reached by the browser Stripe redirects after a successful payment — is the one place that holds both the deposit and a live provider connection at exactly the moment the customer is looking.
- `c.JSON(http.StatusOK, checkoutOutcomeToDTO(dep))`: The NARROW view. This route's credential is a capability, not an identity, so it must not publish the organisation's financial state — see checkoutOutcomeResponse.

### `DepositAPI.GetCancelCallback`

GetCancelCallback is GET /v1/billing/checkout/cancel/:depositId.

It reads no deposit state and requires no credential, because it has nothing to do. A customer who clicks "back" has NOT cancelled the payment: the session is still open and still payable until it expires, so recording CANCELLED here would assert a status the provider disagrees with — and one the monotone rule would then have to be argued out of when the customer returns and pays.

The authoritative cancellation is `checkout.session.expired`, confirmed by the sweep. This route exists only so Stripe has somewhere to send the browser, and answering without touching state is what keeps it safe to leave unauthenticated.

### `DepositAPI.authorizeCallback`

authorizeCallback verifies whichever capability arrived.

Both comparisons are constant-time. The session-id comparison matters as much as the token's: it is a secret bound to this deposit, and a byte-at-a-time timing signal over it would let an attacker who knows a deposit id recover the session id one character at a time.

- `if exp := dep.CallbackTokenExpiresAt; exp == nil || now.After(*exp) {`: The provider-issued capability shares the service-issued one's expiry, so there is one time bound rather than two that can drift.

### `appendDepositQuery`

appendDepositQuery adds the outcome to the app return URL without assuming whether it already carries a query string. The values are escaped: a deposit id is a UUID and the display status a closed enum today, but the redirect is the one place a future value containing `&` or `#` would inject a parameter or truncate the URL, and escaping costs nothing.

### `appendQuery`

appendQuery joins an already-encoded query fragment onto target with `?` or `&` depending on whether target carries a query string. Both callbacks use it, so the cancel leg can no longer produce a second `?` — which silently dropped `checkout=cancelled` behind an app URL that had its own parameters.

## dto.go

Wire amounts are DECIMAL STRINGS, never JSON numbers.

A JSON number is an IEEE-754 double in every mainstream parser, so `0.000000000123` survives the encoder and not the decoder. Strings make the value exact end to end and make a malformed amount a 422 at the boundary rather than a silently rounded charge — money.Parse accepts at most 12 fraction digits and refuses anything it cannot represent exactly.

The core-facing subject-status shape

GET /internal/v1/subjects/{billing_subject_id}/status answers all three pre-flight facts in ONE round trip, because the design budgets core's admission pre-flight at exactly one billing RTT plus one core INSERT.

Every amount is a DECIMAL STRING for the same reason every other amount on this service's wire is: a JSON number is a float64 in most decoders, and a float money value is a rounding error waiting for a large enough figure.

### `authorizeRequest`

authorizeRequest is POST /internal/v1/authorizations.

### `authorizeRequest.OperationEpoch`

OperationEpoch is AZ-17's immutable creation instant — when core CREATED the operation, not when it sent it and not a retry timestamp.

### `authorizeRequest.DeadlineAt`

DeadlineAt is informational (AZ-23). Its expiry causes no state transition; billing has no timer that releases a hold.

### `resolveRequest`

resolveRequest is the resolution envelope of AZ §2 / AT-19c. Both resolutions carry the SAME fields: `release_reason` and `evidence_kind` are required on a RELEASE and EMPTY — not absent — on a CAPTURE (AZ-6b), and `customer_charge` is carried explicitly as "0" on a RELEASE rather than omitted (AZ-6c).

### `resolveRequest.FenceToken`

FenceToken is the token the finalizer that produced this resolution holds (AZ-22). Billing records the highest ever seen and refuses a lower one.

### `resolveRequest.OperationEpoch`

OperationEpoch and OccurredAt are both part of AT-19c's envelope and both travel: the epoch drives the replay horizon, and `occurred_at` is the sender's own timestamp. Neither is in the semantic core (AZ-20d), so recording them cannot make a legitimate redelivery look divergent — but re-deriving `occurred_at` at receipt time, which is what omitting it forced, meant the stored envelope was not the one that was sent (AT-19a).

### `cancelRequest`

cancelRequest is POST .../cancel.

### `cancelRequest.NonContactProof`

NonContactProof is core's assertion that the provider was never contacted (AZ-10). Billing records it verbatim; it cannot verify it, which is exactly why its absence is refused.

### `strandRequest`

strandRequest is POST .../strand.

### `lateEvidenceRequest`

lateEvidenceRequest is POST /internal/v1/charges/{chargeEventId}/late-evidence.

It carries ONLY the assertion. AT-37f makes every baseline — `settled_rated`, `settled_charge`, `authorized_amount`, the cumulative booked loss and issued credit — billing-owned state loaded inside the applying transaction, because a caller that under-reports the prior booked loss gets the loss booked twice and one that over-reports it suppresses a real loss.

### `lateEvidenceRequest.LossKind`

LossKind and LossAmount classify the CUMULATIVE loss the record asserts, and are checked against the figure derived from owned state — a caller cannot assert a classification the arithmetic does not support.

### `obligationsDTO`

obligationsDTO is AZ-29a's returned obligation set. It is DATA in the response, not a predicate the caller may consult, because a boolean nobody calls is a breaker that never trips.

### `operationResponse`

operationResponse is the truthful-state answer to every authorization operation.

`state` is the ACTUAL stored state, which is not always the state the operation asked for: AZ-14 requires a money-equivalent terminal mismatch to answer 200 with the REAL state so the sender stops retrying. `decided_by` names the ADR-0001 §6a precedence step that answered, so an operator can see WHICH guard fired rather than inferring it from the code.

### `operationResponse.Currency`

Currency denominates `reserved` and `customer_charge`.

It is present on EVERY grant, including a replayed one, because core fails closed without it: an amount with no currency is not a money value, and a hold denominated in something other than the attempt's currency does not bound the request at all — every later comparison against it (the AT-20 settlement validation, the AT-28d cap) would be arithmetic between two different units.

ADR-0001 fixes each operation's REQUEST payload and the status/code it must be answered with, but it does not enumerate the response body, so this field is core's stated requirement rather than something the ADR already said.

### `activationDTO`

activationDTO is the activation entry.

### `activationDTO.ValidUntil`

ValidUntil is AUTHORITY-ISSUED and is never omitted. Core refuses an entry without one rather than defaulting it, because r4-1 makes the bound something only the authority can know and a core-invented expiry is the stale-SHADOW hazard with a plausible timestamp on it.

### `statusLeaseDTO`

statusLeaseDTO is the ADR-0001 §10 lease.

It is a POINTER on the response and `omitempty`, because the lease is OPTIONAL: a subject this deployment may not honestly certify — a lifecycle state that refuses free traffic, a tombstoned wallet — gets activation and no lease, and core degrades to "free models are refused 503" rather than to a failed status read. An empty object would be worse than an absent one: core keys the lease's presence on a non-empty `lease_id`, so a zero-valued lease is an absent one with extra bytes.

### `statusLeaseDTO.BillingSubjectID`

BillingSubjectID is on the LEASE, not merely on the envelope around it.

AZ-32 fixes the lease's shape as `{lease_id, billing_subject_id, status, freeze_epoch, issued_at, not_after}`, and the enclosing response's own `billing_subject_id` does not satisfy it: a lease is a value core RETAINS and re-checks later (AZ-33), so it outlives the envelope it arrived in. Once detached, a lease carrying no subject is one whose binding rests on whatever map key the holder happened to file it under — and a lease that certifies "OK" for the wrong subject is free inference billed to nobody, which is exactly the cross-subject confusion BS-3 and AZ-21 exist to make unrepresentable.

The derived `lease_id` is not a substitute. It commits to the subject (leaseIDFor hashes it in), but a hash is not a readable binding: a holder cannot check it without recomputing every input, and nothing downstream does.

### `statusLeaseDTO.FreezeEpoch`

FreezeEpoch is AZ-34's monotone counter. It is bumped on every freeze, unfreeze and debt-crossing transition, which is what invalidates every outstanding lease with a lower epoch WITHOUT billing having to reach the replicas holding them.

### `statusCreditsDTO`

statusCreditsDTO is the balance projection. No admission decision is taken from it on either side — the authoritative answer to "can this be afforded" is the Authorize call — but it is what lets the refusal for a free model under debt be the 402 the debt row requires rather than an opaque 503.

### `subjectStatusToDTO`

- `BillingSubjectID: a.Lease.BillingSubjectID,`: From the LEASE, not from `a.BillingSubjectID`. They are equal today, and reading the envelope's copy would be the one way to make them stop being equal without anything failing: the field would then describe the request rather than the lease, which is the opposite of what a holder needs.

### `creditsResponse`

creditsResponse is the credits shape, byte-for-byte the field list the parity surface promises.

`available` is COMPUTED on read (LG-4) and has no column: a stored `available` is two writers on one number, which is the classic drift bug, and admission must never decide on a cached one.

### `creditsResponse.ActivationState`

ActivationState and Frozen are not in the parity list but are the two facts a caller needs to interpret a zero available balance: "you have no credit" and "your wallet is frozen" are different answers.

### `creditsResponse.FrozenAt`

FrozenAt and FrozenReason are B4a's addition, and they are the difference between a UI that can explain a freeze and one that can only display it. The design requires a frozen wallet's balance to stay VISIBLE with deposits still allowed, which only makes sense if the customer can be told why the rest is refused.

### `creditsResponse.Currency`

Currency names the unit every amount above is denominated in.

It was absent, and its absence was a stack note: the figures are all in the deployment's single configured currency IMPLICITLY, so a client had to take the unit from its own build-time configuration. A deployment that sells in something other than what the UI was built with then rendered the right digits under the wrong symbol — which is not a rendering bug, it is a statement about money that is false.

### `creditsResponse.Purchase`

Purchase is the ACTIVE fee schedule's bounds, so a client can validate an amount and quote a fee against the same row the service will price the purchase with. It is omitted — rather than defaulted — when no schedule covers this currency: a balance is readable on a deployment that cannot sell anything, and inventing bounds would be the silent fallback the design forbids everywhere else.

### `purchaseBoundsResponse`

purchaseBoundsResponse is the fee schedule as a client needs it: what may be bought, and what it will cost on top.

The amounts are decimal strings in MAJOR units, like every other amount on this surface, and the minor-unit integers travel beside them because a client building a purchase request needs the cent-aligned figure the service will quote against.

THE RATE IS PUBLISHED AS THE RATIONAL IT IS, not as a decimal. 5.5% is held as 55000/1000000 precisely because neither a float nor basis points can carry every rate finance might ratify (billing.FeeSchedule explains which loses what), and rendering it into a decimal on the way out would put the lossiness back in at the last step. A client that wants "5.5%" computes `numerator * 100 / denominator`; a client that wants to PREDICT the fee has the rounding mode too, so it can reproduce `max(round(C * num/den, mode), min_fee)` exactly rather than approximately.

### `feeScheduleToBounds`

feeScheduleToBounds renders the schedule, or refuses. A bound that cannot be converted out of minor units is a corrupt schedule row, and publishing a partial one would let a client validate an amount against a number the service will not honour.

### `walletToCredits`

- `PurchasedPrincipal:   orZeroDecimal(w.PurchasedPrincipal),`: Rendered verbatim: these two are already the exact decimal strings Postgres produced for their numeric(24,12) columns, and they are unbounded accumulators that never enter the int64 money type.

### `orZeroDecimal`

orZeroDecimal renders an unset accumulator in the same canonical form the database would have produced, so a wallet that has never purchased anything and one that has are shaped identically on the wire.

### `parseAmount`

parseAmount is the one place a wire amount becomes money. A malformed or over-precise amount is a 422 naming the field, never a rounded value.

- `return 0, billing.ErrInvalidRequest(field + " must be present as a decimal string (an absent amount is not ...`: Empty is NOT zero. AZ-20a treats an absent core field as divergent, and AZ-6c requires customer_charge to be carried explicitly even when it is zero — so an omitted amount is a malformed message, not a default.

### `resolveRequest.toResolution`

toResolution builds the typed resolution from the wire request.

It parses every field into ONE value (AZ-20e): both the semantic core and the money record are projections of it, so the comparison and the validation can never see contradictory inputs — a field map saying the charge is 0.40 beside a money struct saying 3.00 would pass both checks on its own view.

- `return billing.Resolution{}, &billing.ProtocolError{`: AZ-20f: a payload that disagrees with its operation is NONCANONICAL, not divergent — it is not a valid intent at all, so answering it with a comparison verdict would name the wrong fault.

## errors.go

### `errorEnvelope`

errorEnvelope is the ONE refusal shape every billing endpoint answers with.

AZ-30 requires admission refusals to be distinguishable with one envelope shape across all four API dialects, and the reason is operational rather than aesthetic: the core-side client treats these codes as a TYPED VOCABULARY, so `code` has to be present and stable on every refusal, including the ones that are not admission refusals at all.

### `errorBody.Code`

Code is the stable protocol code — `insufficient_credit`, `authorization_cancelled`, `fenced_out`, … — never a prose string.

### `errorBody.Message`

Message is rendered from THIS service's money type. The projection's own diagnostic text is logged (with its scale labelled) and never copied here: billingcontract.Amount.String renders at 1e-6 while this service's amounts are 1e-12, so a verbatim copy would put a figure a million times too large in front of a customer or an operator.

`omitempty` because several protocol verdicts carry a rule id and no detail (AZ-20's epoch refusal, for one). An ABSENT message is honest; `"message": ""` looks like a bug in the producer, and echoing the code into it would just repeat the field above.

### `errorBody.Rule`

Rule is the ADR clause that fired, so an alert names the contract.

### `errorBody.RetryAfterSeconds`

RetryAfterSeconds is set only with a 503. AZ-31: a 503 MUST NOT be conflated with a 402 — telling a funded customer to buy credits because billing was unreachable is an accuracy failure, so retryability travels explicitly rather than being inferred from the status.

### `errorBody.Conditions`

Conditions lists the named preconditions a multi-condition refusal failed.

It carries LG-22's requirement onto the wire: all eight refund conditions are evaluated, so the answer can name every reason at once. `omitempty` keeps the envelope byte-identical for every other refusal — a caller that switches on `code` sees no change, and one that wants the list does not have to parse the message for it.

### `retryAfterSeconds`

retryAfterSeconds is the Retry-After billing advertises on a 503. Short, because the conditions that produce one (an unprovisioned subject, an unknown activation state) are resolved by another process making progress, not by waiting out a backoff.

### `writeError`

writeError answers with the envelope and discharges the observability obligation the protocol attached to the refusal.

The alert level is part of the contract, not a logging preference: AZ-14 and AZ-15 distinguish "return 200 and count it" from "return 409 and page", and a handler that logged everything at the same level would erase the distinction the protocol spent two rules establishing.

- `c.Header("Cache-Control", "no-store")`: AZ-18b: a 410 or 422 is keyed on a charge_event_id that may later be the subject of a legitimate operation, so a cached refusal at any intermediary would poison it.

### `logAlert`

logAlert emits at the severity the protocol demands. `page` is Error level so an alerting rule can key on it without parsing the message.

- `}`: no alert: nothing to emit

### `adrRulePattern`

adrRulePattern matches an ADR rule id at the start of a diagnostic string.

The projection packs its verdicts as either a bare rule id ("AZ-8") or a rule id followed by a detail ("AZ-28: customer_charge exceeds ..."). Splitting the two lets the envelope carry them in their own fields instead of putting the same string in both `rule` and `message`, which tells a reader nothing twice.

### `splitRule`

splitRule separates an ADR rule id from its detail. A string that does not look like a rule id is returned whole as the detail, with no rule — better an empty `rule` than a `rule` field containing prose.

### `refusedMessage`

refusedMessage is the one message a refused authorization operation answers with; `code` and `rule` say why. See errorBody.Message for why the projection's own text is not used.

### `logRefusal`

logRefusal emits a projection's verdict: the alert by code and rule, and its diagnostic text through logProblem, which labels the scale of its amounts.

### `logProblem`

logProblem records the projection's own diagnostic text.

The field name carries the SCALE, because the text embeds amounts rendered by billingcontract.Amount.String at its documented 1e-6 unit while this service's amounts are 1e-12. Labelling it is the honest alternative to either dropping the text (losing the clause that explains the refusal) or presenting it as if its figures were dollars.

## handlers.go

### `API`

API is the HTTP adapter over billing.Store. Per AGENTS.md R1 it converts DTOs, validates input (R3) and calls the domain — it holds no business logic of its own.

### `API.Now`

Now is injected so the replay-horizon and epoch guards are testable without sleeping.

### `API.SubjectResolver`

SubjectResolver maps an inbound gateway identity onto a billing subject.

### `API.StatusPolicy`

StatusPolicy carries the two authority-issued bounds the status route publishes. It is validated at boot, so a handler never has to decide what to do with an unusable one.

### `API.Lifecycle`

Lifecycle consumes the org-lifecycle facts core POSTs (BS-16). Nil means the ingest route answers 503 rather than pretending to have applied one.

### `API.Currency`

Currency is the one currency this deployment sells credit in (TOKEVO_BILLING_CURRENCY). Every amount on the credits surface is denominated in it, and until D2 that was true only implicitly.

### `API.FeeSchedules`

FeeSchedules resolves the ACTIVE schedule so the credits surface can publish the bounds a purchase will be validated and priced against.

It is a separate, one-method port rather than the whole DepositStore because the credits surface is not the deposit surface: a deployment with no Stripe credential mounts no deposit routes but still answers balances, and the fee schedule is a database row rather than a provider capability. Nil means "this build cannot answer it", and the response omits the bounds rather than inventing them.

### `API.SubjectKinds`

SubjectKinds answers whether the caller is a personal account, for the fee tier (P2). Nil prices against `any`.

### `FeeScheduleSource`

FeeScheduleSource is the credits surface's view of the fee-schedule table. The tier flag (P2) makes the published bounds the ones THIS caller will be priced against, rather than the `any` fallback's.

### `API.PostAuthorization`

PostAuthorization is POST /internal/v1/authorizations.

Idempotent on charge_event_id, refuses over a tombstone, and applies the guard precedence of ADR-0001 §6a exactly — the whole precedence is evaluated inside the store's single transaction, so the answer a caller sees and the state billing committed cannot disagree.

A protocol refusal is a 4xx/410 with its own code, and it is NOT an error in the transport sense: the transaction still committed (a refused fenced operation must durably advance the highest-seen fence, AZ-22d), so the handler writes the refusal from the same result the store returned rather than from a separate error path.

- `writeError(c, billing.ErrInvalidRequest("operation_epoch is required (AZ-17)"))`: AZ-17: the epoch is what the replay horizon is evaluated against. A zero value would read as 1970 and 410 every request, so refusing it as malformed is the honest answer.

### `API.PostResolve`

PostResolve is POST /internal/v1/authorizations/{chargeEventId}/resolve.

It takes the shared CAPTURE/RELEASE envelope (AT-19c) and validates the money equations including the RatedActualKnown coherence rules (AT-28l) — a KNOWN zero rated cost and NO rated figure are different facts that both leave `rated_actual` at zero, and conflating them let a known-zero result be dressed as a positive ESTIMATED loss.

- `writeError(c, billing.ErrInvalidRequest("occurred_at is required on a resolution (AT-19c)"))`: AT-19c lists it in the envelope and AT-19a makes the envelope immutable, so billing cannot supply it: a receipt-time substitute would mean the stored resolution is not the one that was sent.

### `API.PostCancel`

PostCancel is POST /internal/v1/authorizations/{chargeEventId}/cancel.

AZ-7: a cancel with no existing row creates a terminal CANCELLED TOMBSTONE and answers 200 — never 404. That is what makes cancel a complete compensation for "I sent an Authorize and never learned its outcome": the tombstone is what a reordered Authorize then hits (AZ-8).

- `if strings.TrimSpace(req.CancelReason) == "" {`: R3, and AZ-10. Billing records core's non-contact assertion verbatim and cannot verify it, which is exactly why its ABSENCE has to be refused at the boundary: an unattributed cancel is a free request nobody can account for. The store checks it again — a validation that exists only at the transport layer is one an internal caller can bypass.

### `API.PostStrand`

PostStrand is POST /internal/v1/authorizations/{chargeEventId}/strand.

STRANDED is not terminal (AZ-1) and the hold deliberately STAYS. It is the enforcement point for "deadline expiry is operational, never financial": a stranded hold resolves only to CAPTURE or to an audited, evidence-backed RELEASE, and AZ-9 refuses a Cancel over it.

### `API.writeOperation`

writeOperation renders a truthful-state answer, refusal or not.

- `rule, _ := splitRule(res.Problem)`: A refusal still reports the ACTUAL state, so the caller can see what billing holds without a second round trip. AZ-6b guarantees the state is unchanged by the refusal itself.
- `"obligations": obligationsToDTO(res.Obligations),`: The obligations survive a refusal on purpose (AZ-29a / AT-28f): a capped capture that fails validation still owes its breaker trip, because the mispricing is real whether or not the record was well-formed.

### `API.PostLateEvidence`

PostLateEvidence is POST /internal/v1/charges/{chargeEventId}/late-evidence.

Option B of ADR-0002 §8: the correction is derived and committed under one read, keyed on the PAIR (charge_event_id, evidence_id), with the totals RE-DERIVED rather than trusted and the customer credit discharged as an LG-18 downward correction in the same transaction.

- `"cumulative_credit":     out.Result.CumulativeCredit.String(),`: AT-37h's four derived quantities, all four returned, because a consumer that sees only the obligations cannot tell a delta from a total.

### `API.GetCredits`

GetCredits is GET /v1/billing/credits — the gateway-facing parity surface.

It answers the field list, with `available` COMPUTED (LG-4) rather than read from a column. The wallet is resolved from the delegation JWT's identity, never from a caller-supplied org: PB-5 rejects request-time org selection outright, because a caller-selectable payer is spoofable and is not a security boundary.

- `provisioned, _, perr := a.Store.ProvisionWallet(c.Request.Context(), subjectID)`: A subject with no wallet is not an error to the customer: an org that has never been enrolled holds nothing. Provisioning it here (rather than answering 404) is what makes the endpoint safe to call from a UI before the first deposit, and ProvisionWallet is concurrency-safe under the org_public_id UNIQUE constraint.
- `if a.FeeSchedules != nil && a.Currency != "" {`: THE BOUNDS ARE BEST-EFFORT AND THE BALANCE IS NOT.

  A missing or unreadable fee schedule means this deployment cannot sell credit right now. It does not mean the customer cannot see what they hold, and failing the balance read on it would turn a purchasing outage into a billing-page outage — including for the org that is trying to find out why its requests are being refused. The bounds are omitted and the client falls back to refusing to quote, which is the correct client behaviour anyway.

### `API.GetSubjectStatus`

GetSubjectStatus is GET /internal/v1/subjects/{billingSubjectId}/status.

It is the CORE-facing pre-flight read, and it answers three facts in one round trip because the design budgets core's admission pre-flight at exactly one billing RTT: the activation entry with its authority-issued `valid_until` and epoch, the ADR-0001 §10 status lease that lets a free model be admitted as FREE_STATUS_APPROVED instead of refused 503 (AT-5), and the balance projection that turns a free-model refusal under debt into the 402 the debt row requires.

It is a READ. It provisions nothing: an unprovisioned subject is 503, not a wallet created as a side effect of somebody asking about it — provisioning on read would turn a misrouted request into a payer.

EVERY refusal is a 4xx/5xx with the shared envelope, and core reads all of them as "billing unavailable", including a 404. That is deliberate on both sides: enrolment is the ACTIVATION STATE, and a response core could not read tells it nothing about that state, so "no wallet, therefore not enrolled, therefore proceed unbilled" is exactly the reasoning that un-bills an enforced org during a routing mistake.

- `if err := billing.ValidateSubjectID(subjectID); err != nil {`: R3, and BS-2. Validated here as well as in the store, because a validation that exists only in one layer is one the other layer's next caller skips.
- `sampledAt := a.now().UTC()`: THE ANCHOR IS SAMPLED BEFORE THE READ, and it is passed at FULL precision.

  BEFORE, because the lease certifies the state the snapshot shows, so its `issued_at` must not postdate that snapshot. Sampling after would let this sequence happen — read OK at freeze epoch 4, a reversal commits IN_DEBT at epoch 5, and only then is an OK lease stamped with an `issued_at` LATER than the debt crossing. A replica that has not yet observed epoch 5 has no way to tell that the lease describes a state which had already changed, and it serves free traffic that owed a 402. Anchoring first makes the lease honestly retrospective: it says "as of this instant", and the instant precedes the read.

  UNTRUNCATED, because the projection needs both resolutions of "now" and only it knows which is which: the raw instant orders a scheduled cutover against the raw `activation_effective_at` column, and a truncated copy of it is what every published timestamp derives from. Truncating here would hand it one value for two questions, which is how a cutover 300ms away came to look already past.
- `writeError(c, billing.ErrUnavailable(`: 503, never 404-as-"not enrolled". Authorize already answers 503 for an unprovisioned subject for the same reason, and answering the two differently would let a status read be more permissive than the authorization it precedes.
- `if answer.LeaseDeclined != "" {`: A WITHHELD LEASE SAYS WHY, here, because nowhere else can.

  The projection declines a lease only when the lease it just built fails the AZ-35 bound it is checked against — a self-check on this service's own arithmetic. Every other symptom of that shows up on the CORE side, as free-model traffic refused 503 with nothing on this side explaining it.
- `c.Header("Cache-Control", "no-store")`: no-store on every answer. The response carries an authority-issued expiry and a lease bound to an instant, so a cached copy served after either has passed is precisely the stale entry the two-phase activation design exists to make impossible.

### `API.GetAuthorization`

GetAuthorization is GET /internal/v1/authorizations/{chargeEventId}, the read-only truthful-state view reconciliation and an operator queue need. A STRANDED row is the one an operator has to act on, and AZ-1 forbids any sweep from treating it as terminal, so it has to be visible.

## lifecycleingest.go

The org-lifecycle INGEST route (A0 BS-16).

Core emits into `billing_lifecycle_outbox` and POSTs each fact here (core/internal/infra/billing/lifecycle_sender.go); `billing.StoreLifecycleHandler` validates and applies it.

A PUSH ROUTE RATHER THAN A PULL READER: polling core's table would need billing to hold a connection to core's schema, a cross-service database read the service split forbids. Core already has the outbox, the dispatcher, the backoff, the ordering and the lag SLO.

THE STATUS CODES ARE THE RETRY CONTRACT. Core's dispatcher treats 2xx as delivered and anything else as "leave it in the backlog", and it has NO give-up path on purpose: an event billing never learns leaves a subject in the wrong state indefinitely, so a permanently failing one stays visible in the lag rather than parked in a DLQ. So:

```text
applied / ignored  → 200. Ignored covers a replay and a stale
                     subject_version (BS-11a); both mean "this fact needs
                     nothing further", and retrying achieves nothing.
refused            → 422. A malformed subject id or a self-merge will never
                     become acceptable, and per the dispatcher's design that
                     is meant to sit in the backlog where an operator sees
                     it — not be silently accepted.
store failure      → 503. Retryable, and the only case where the fact may
                     still be applied later without an operator.
```

### `lifecycleIngestRequest`

lifecycleIngestRequest is core's wire shape, verbatim (core/internal/infra/billing.lifecycleBody).

The four identity fields are lifted out of the payload so this handler can key on (kind, billing_subject_id, event_id) and apply BS-16a's ordering rule without parsing the payload at all.

### `LifecycleIngest`

LifecycleIngest is the port this route needs — the handler, not the store, so this file never learns how a subject is stored.

### `API.PostSubjectLifecycle`

PostSubjectLifecycle is POST /internal/v1/subjects/lifecycle.

- `writeError(c, billing.ErrInvalidRequest(`: An UNKNOWN kind is refused rather than ignored. BS-16's set is closed, so a kind this build does not recognise means the producer is ahead of this deployment — and silently 200-ing it would acknowledge a state change that was never applied.
- `if req.SubjectVersion > math.MaxInt64 {`: THE RANGE CHECK THE COMMENT BELOW USED TO ONLY CLAIM. subject_version arrives as uint64 and the column is bigint, so a value at or above 2^63 does not convert — it WRAPS, to a negative version that orders BEFORE every fact already applied. That is the one shape that could make a stale replay look like the newest state, so it is refused rather than converted.
- `SubjectVersion: int64(req.SubjectVersion),`: int64 from the wire's uint64, bounds-checked above. Clamping rather than erroring would silently accept an event whose ordering cannot be compared.
- `ev.OccurredAt = ev.Now`: The fact's own instant is what BS-16 records; falling back to receipt time is honest about which one this is, and better than a zero timestamp on a financial state change.

### `applyLifecyclePayload`

applyLifecyclePayload lifts the display and attribution fields out of the payload core sends.

Everything here is OPTIONAL by design: the identity fields above are what the transition depends on, and a payload that is missing a display name must not stop an org from getting a wallet. The whole payload is kept as well, because BS-16 makes it the audit record of what the producer actually said.

## ops.go

### `OpsAPI`

OpsAPI is the in-PR ops surface the design requires ("dashboards + replay tooling in-PR").

JSON only, no UI (D1 owns the web surface), and behind its OWN service token — a third credential, separate from the core-facing money API's and from core's future one. The reason is the same one servicetoken.go gives for the first split: a shared token has no revocation story, so rotating it for one caller breaks the other and in practice nobody rotates it. It also matters more here than usual, because these three verbs are the ones an operator uses at 3am and the ones an attacker would most like: list what is broken, re-trigger an effect, and declare a payment closed.

Every mutating verb writes an audit row naming an ACTOR and a REASON. The reason is REQUIRED FROM THE CALLER — a manual close with no reason is a financial decision nobody signed — and the actor is taken from the VERIFIED PRINCIPAL rather than the body (opsActor), because an audit column filled in by the caller records what they chose to claim rather than who acted. A body may still name a human, as `on_behalf_of`, and that name is stored in its own column beside the actor, logged and echoed — but never stored AS the actor.

### `OpsAPI.Disputes`

Disputes is B4a's read/write surface for the dispute queue. Nil leaves the dispute routes unmounted, on the same presence-gates-mounting rule the rest of the service follows.

### `OpsAPI.Reconciler`

Reconciler runs the operator's authoritative re-read. It is an interface rather than the concrete service so this file keeps knowing nothing about the provider bridge.

### `OpsAPI.DisputeCloser`

DisputeCloser is the audited manual dispute-close verb. Like the reconciler it is an interface, so this file never learns what a Stripe dispute is.

### `OpsAPI.Refunder`

Refunder and RefundReader are B4b's write and read halves of the refund surface, split so the queue view cannot reach the saga. Nil leaves the verb answering "not wired", on the presence rule the rest of the file follows.

### `OpsAPI.Activation`

Activation is P2's audited activation write. Nil leaves the verb unmounted.

### `OpsAPI.Customers`

Customers is the parked-customer bind verb. Nil leaves it unmounted.

### `OpsAPI.Report`

Report is the operator READ surface (opsreport.go): the book at a glance, the wallet listing, one wallet in full, the fee schedules. Nil leaves those routes unmounted.

### `DisputeCloser`

DisputeCloser records a provider-side terminal dispute verdict the webhook missed.

It RE-READS the provider first and refuses unless the provider itself reports a terminal state — a local close would release the wallet's freeze and, on a won verdict, compensate a reversal whose money is still with the cardholder's bank.

### `DisputeCloser.CloseDisputeManually`

`disputeKey` is the QUALIFIED key the listing shows (MP-3).

### `DisputeCloser.DecideWriteOff`

DecideWriteOff answers a debit that waits for review because part of the disputed credit was written off. The audit row names the dispute.

### `DepositReconciler`

DepositReconciler is the operator re-read the ops surface exposes.

It is the recovery path for the two states the machine deliberately will not resolve on its own: a deposit PARKED because no safe automatic action remained, and a payment that settled after its grace window closed. Neither is reachable by waiting, and neither is a manual close — closing records that a human stopped asking, credits nothing, and turns a recoverable payment into an abandoned one with paperwork.

It cannot create a payable session; it only asks about the payment the deposit already has.

### `DepositReconciler.ReconcileNow`

ReconcileNow re-reads the provider. `candidateSession` is the id an operator found during review, for a deposit that has none recorded — the only state from which a re-read has nothing to look at. It is verified before it is used and empty is the normal case.

### `ProviderCustomerBinder`

ProviderCustomerBinder is the operator's answer to a PARKED customer binding: the service verifies the id through the adapter before the store binds it. Nil leaves the verb unmounted.

### `OpsAPI.GetInbox`

GetInbox is GET /internal/v1/ops/inbox.

Defaults to the STUCK set — every event that is not processed — because that is the question an operator actually has. `?min_age_seconds=` narrows it to events old enough to be a real problem, and `?state=` is available for the rarer case of asking about one state specifically.

### `OpsAPI.GetDeposits`

GetDeposits is GET /internal/v1/ops/deposits.

Nonterminal deposits with their ages, ordered oldest-first, which is the queue an operator works. It ignores the per-deposit backoff on purpose: the backoff governs when the MACHINE retries, and a human asking what is stuck should see the deposit that is not due for another six hours — that is precisely the one worth looking at.

- `OldestFirst: true,`: OLDEST FIRST, not the sweep's backoff order. Age is the symptom an operator is looking at, and the backoff actively fights that ordering: the oldest deposit has failed the most times, so it has the largest `next_reconcile_at` and would sort last.
- `IncludeParked: true,`: PARKED deposits are exactly what this listing is for. The sweeps exclude them — that is what parking means — so if the operator view excluded them too, the act of handing a deposit to a human would be the act of hiding it from every human.
- `if age := ageQuery(c); age > 0 {`: The age cutoff goes into the QUERY, not into a loop after it. Filtering in Go would filter rows the LIMIT had already discarded, so `?min_age_seconds=21600` over a backlog of young deposits answered with an empty list — indistinguishable from "nothing is stuck".

### `opsActor`

opsActor is the AUDITED actor for every mutating ops verb: the authenticated ops principal, never a name the request body chose.

\# Why one helper rather than a read at each call site

The six older verbs each took `actor` from their own body, so the authoritative audit column — `deposits.closed_by`, `payment_events`' replay row, `billing_ops_audit.actor`, `refund_orders.actor` — held caller-supplied text. Anyone holding the ops token could file a refund as somebody else, and the audit trail would agree with them. That is a small hole behind a cluster-private token, and it is the wrong shape for the column an investigation starts from.

The activation verb (opsactivation.go) already did this correctly, and the point of lifting it into one helper is the SEVENTH verb: a rule that lives at six call sites is a rule the next author copies from whichever one they happen to read.

\# What the principal is, honestly

ServiceTokenAuth sets `realm:<first 4 bytes of the token digest>` — WHICH configured secret acted, never who held it. A shared token has no per-person identity and a fingerprint is the honest amount of one; the point is that it is unforgeable by the caller, which body text is not.

It fails CLOSED. Empty is unreachable behind ServiceTokenAuth — every ops route is mounted inside that group (server.go mountOpsAPI) — and it is asserted rather than defaulted because the alternative is an audit row that records nothing, which is worse than a refused request.

### `writeMissingOpsActor`

writeMissingOpsActor is the shared refusal for that unreachable case. It is a 500 rather than a 401: reaching a handler with no principal means the route was mounted outside ServiceTokenAuth, which is our bug and not the caller's.

### `opsActionRequest`

opsActionRequest is the shared shape of the mutating verbs.

### `opsActionRequest.OnBehalfOf`

OnBehalfOf is the human an operator is acting for — a support ticket's requester, the engineer who asked. It is DESCRIPTIVE and never the audit actor: it is caller-supplied, so it records a claim rather than a fact.

`Actor` is the same field under its old name, kept so the existing ops scripts and runbook curl lines keep working, and folded into OnBehalfOf below. It is accepted, logged, returned and stored as `on_behalf_of` — and it no longer reaches the actor column.

### `opsActionRequest.Decision`

Decision is who bears written-off credit, for the dispute write-off verb only ([billing.WriteOffDecision]).

### `opsActionRequest.CheckoutSessionID`

CheckoutSessionID is the provider session an operator FOUND during review, for the re-read verb only. It matters because every automatic park happens to a deposit with no session recorded — so without it, the recovery verb would refuse every parked deposit for exactly the reason it was parked.

"No session recorded" is a fact about our row, not about the provider: an ambiguous success leaves a session at Stripe with its response lost, and a human searching by customer, amount and time is the only thing that can find it. It is not trusted — it is re-read through our own credential and must carry this deposit's product binding before anything is written.

### `opsActionRequest.ProviderPaymentID`

ProviderPaymentID is the same for a provider with no session object (plan §5.5): the payment intent the operator found. Verified through our credential and the product binding exactly as a session is; the one difference is that an unpaid intent that verifies is BOUND rather than refused, so the abandonment path can cancel it. At most one of the two.

### `opsActionRequest.onBehalfOf`

onBehalfOf collapses the two spellings of the descriptive name, preferring the new one. Empty is ordinary — most operators are acting for themselves.

### `maxOnBehalfOfLen`

maxOnBehalfOfLen is the bound the schema puts on the two `on_behalf_of` columns (`CHECK length BETWEEN 1 AND 255`). It is checked HERE, before the verb runs, because the alternative is the constraint firing inside the ledger's commit — where an unknown constraint name becomes a bare 500 on a recovery verb (manual close, reconcile, refund, dispute close) for what is a caller's typo. The store still names the constraints (constraintRules) as the backstop; this is the front door.

### `requireOnBehalfOfFits`

requireOnBehalfOfFits refuses a descriptive name the columns cannot hold, and writes the refusal itself. Empty passes: the column is nullable and most operators act for themselves. Length is counted in characters, matching Postgres length(text) on the CHECK.

### `OpsAPI.bindOpsAction`

bindOpsAction reads and validates the shared body plus the verified actor, and writes the refusal itself. `why` completes the sentence "reason is required: …" for the verb being called, because a generic message on a financial verb tells an operator nothing about which decision they are being asked to justify.

REASON stays REQUIRED and ACTOR stops being a body field. The two requirements were always about different things: the reason is a judgement only the human can supply, and the actor is a fact only the request can supply.

### `OpsAPI.requireReasonAndActor`

requireReasonAndActor is THE audit rule for a mutating ops verb, in one place: a reason the human supplied, and an actor only the verified request can supply.

Separate from bindOpsAction because the refund verb carries its own body type (`opsRefundRequest`, which adds `requested_amount`) and so cannot share the bind — but it must not therefore carry its own COPY of the rule. Two implementations of "who is audited for moving a customer's money" is how the next verb added inherits the wrong one.

### `OpsAPI.PostInboxReplay`

PostInboxReplay is POST /internal/v1/ops/inbox/:providerEventId/replay.

It re-opens a non-processed event so the drain picks it up immediately. It is idempotent BY CONSTRUCTION rather than by checking: the settlement command it re-triggers is keyed on the deposit, so the ledger refuses a second effect (LG-7) however many times the button is pressed. That property is what makes a replay button safe to expose at all — a repair tool whose safety depends on the operator pressing it once is not a repair tool.

### `OpsAPI.PostDepositClose`

PostDepositClose is POST /internal/v1/ops/deposits/:depositId/close.

The operator's terminal verdict on a deposit the provider will never resolve. It stops the sweep and it does NOT touch `payment_status` — the status keeps recording the provider's last word, and the close records that a human stopped asking. It refuses a credited deposit, because a credited deposit is already resolved and there is nothing for a human to decide.

### `OpsAPI.PostDepositReconcile`

PostDepositReconcile is POST /internal/v1/ops/deposits/:depositId/reconcile.

The operator's "ask the provider now". It is the recovery path for the two states nothing automatic will resolve:

- a PARKED deposit, where the machine stopped because every remaining automatic action was unsafe (a crashed create past the provider's idempotency retention, where a re-drive could leave two payable sessions);
- a payment that settled AFTER its late-settlement grace window closed, which the sweep no longer looks at by design.

Both used to have only one operator verb available — the manual close — and a close is not payment recovery. It records that a human stopped asking, credits nothing, and would turn a real late payment into an abandoned one with an audit trail saying it was handled.

It audits and then re-reads the provider; only a verified payment object un-parks the deposit. It cannot create a session: an operator asking about a payment is not authorising a new way to pay.

- `if _, err := o.Store.RecordOperatorReconcile(c.Request.Context(), billing.OperatorReconcileCommand{`: The REQUEST is audited first, before anything is read or written, so the attempt is attributable whether or not it succeeds. Auditing on success records only the attempts that worked, which is the opposite of what an audit trail is for — and on this verb the failed attempts are the interesting ones (a wrong session id offered for a parked deposit).

  It does NOT un-park. Un-parking to attempt a read was the defect: every automatic park is a session-less deposit, so the read would refuse for the reason the deposit was parked, and the un-park would put it back in a sweep that immediately re-parks and re-pages. Nothing leaves the parked state until evidence changes, and the only thing that can change it is a verified session — which the settlement then binds, un-parks and credits in one transaction.
- `writeError(c, err)`: The audit row stands, and the deposit is exactly as it was — parked if it was parked. The operator can look again and offer a different session.
- `"credited": dep.CreditedPrincipal.IsPositive(),`: What the operator actually wants to know, without having to read the four aggregates: did this recover the money?

### `OpsAPI.GetDisputes`

GetDisputes is GET /internal/v1/ops/disputes.

Open disputes with their ages and the wallet freeze state beside each one, oldest first — the queue an operator works, and the same ordering the deposit listing uses for the same reason: age is the symptom.

`?state=all` widens it to closed disputes, which is what a finance question ("what did we lose to chargebacks last month") needs.

### `OpsAPI.GetFreezeHolds`

GetFreezeHolds is GET /internal/v1/ops/wallets/:billingSubjectId/freeze-holds.

It answers the question a frozen customer's support ticket actually asks: WHY, and what would have to happen for it to end. `?history=1` includes released holds, which is what tells an operator whether a wallet has been frozen and thawed repeatedly.

### `OpsAPI.PostDisputeClose`

PostDisputeClose is POST /internal/v1/ops/disputes/:disputeId/close.

The audited manual verb for a terminal state the webhook missed — a lost `charge.dispute.closed`, an endpoint reconfigured mid-dispute, a deploy that dropped a delivery. It re-reads the provider FIRST and refuses unless the provider reports a terminal verdict, so it records a verdict rather than reaching one.

The request is audited BEFORE the read, so the attempt is attributable whether or not it succeeds — on this verb the failed attempts are the interesting ones (an operator trying to close a dispute the provider still has open).

### `OpsAPI.PostDisputeWriteOff`

PostDisputeWriteOff is POST /internal/v1/ops/disputes/:disputeId/write-off.

It decides who bears the part of a chargeback whose credit was written off when it lapsed: `customer_debt` or `platform_loss`. The debit waits for this answer with the wallet frozen, and nothing else gives it. The decision, the debit and the audit row commit together.

### `OpsAPI.PostFreezeOverride`

PostFreezeOverride is POST /internal/v1/ops/wallets/:billingSubjectId/freeze-override.

The ONLY way to clear a freeze hold by hand, and it clears all of them. It exists because two hold kinds have no automatic release — `legacy`, recorded for a wallet that was frozen before the holds table existed, and any hold whose owner is a dispute the provider will never resolve.

It does NOT touch the dispute rows. The dispute is still open at the provider, and pretending otherwise is what the manual-close verb refuses to do; this verb says "let this customer trade again", which is a different and smaller claim.

How long it lasts is worth knowing before using it. The override is recorded on the holds it releases, so the redeliveries and reconcile passes that keep finding those disputes open will NOT re-freeze the wallet. What supersedes it is new money: if one of those disputes is an inquiry that later escalates and the provider takes the funds, that withdrawal post-dates this decision and the wallet freezes again — under the same dispute id, with the withdrawal in the log.

### `maxOpsQueryLimit`

maxOpsQueryLimit bounds every ops list query. It is a defence-in-depth cap, not a paging contract: the surface is already behind an ops token.

### `maxOpsQueryAge`

maxOpsQueryAge bounds `min_age_seconds`. It only has to be longer than any row can be old and short enough not to overflow a duration.

### `intQuery`

intQuery reads an integer query parameter that counts rows or days, clamped to maxOpsQueryLimit.

A malformed value falls back to the default rather than 422-ing. This is an operator tool read from a browser address bar, and refusing the whole listing because `limit=abc` was typed is unhelpful in a way a money endpoint's strictness would not be — nothing here writes.

### `ageQuery`

ageQuery reads `min_age_seconds`. Absent, malformed and negative all mean "any age".

## opsactivation.go

### `activationRequest`

activationRequest is POST /internal/v1/ops/wallets/:billingSubjectId/activation.

There is NO actor field. The actor is the authenticated ops principal (servicetoken.go via opsActor), so a body cannot claim to be somebody else. The other six mutating verbs accept `on_behalf_of` for a human name; this one has never had a caller asking for it, so it stays without.

### `activationRequest.Force`

Force overrides the two-phase rule: ENFORCED from anything but a past-effective ENFORCING. It is audited as such.

### `OpsAPI.PostWalletActivation`

PostWalletActivation is the runbook's activation verb (P2). ENFORCED is refused unless the wallet is ENFORCING with a past effective_at, or `force` is set — the two-phase rule, so a customer is announced to before they are charged.

- `actor, ok := opsActor(c)`: Through the SHARED helper, so this verb and the six older ones cannot drift about what an actor is. It was the only verb that got this right, and it getting it right in its own private way is how the rule failed to spread.
- `writeMissingOpsActor(c)`: Unreachable behind ServiceTokenAuth; asserted because the audit row must never record an empty actor.

## opscustomers.go

### `OpsAPI.PostProviderCustomerBind`

PostProviderCustomerBind is POST /internal/v1/ops/wallets/:billingSubjectId/provider-customers/:provider.

A wallet's customer create at a provider that ended ambiguously past the retry budget is PARKED (MP-10): purchases on that provider answer 503 and nothing automatic touches the row again, because re-presenting a create under a key the provider may have forgotten mints a second customer. This verb is the way back: the operator finds the customer at the provider and offers its id. The id is verified through the adapter's own lookup — the provider must hold it under this wallet's merchant reference — before the store binds it and writes the audit row in the same transaction.

- `var req struct {`: The shared action envelope (on_behalf_of / actor / reason and their fold, ops.go) plus this verb's one field, so the fold is defined once.

## opsreport.go

The operator READ surface: the book at a glance, the wallets, one wallet in full, and the fee schedules. Mounted only when OpsAPI.Report is wired (presence gates mounting, like every other optional port here). Everything is GET; the verbs that change the ledger live in ops.go and keep their audit rules.

### `opsWalletResponse`

opsWalletResponse is the wire shape of one wallet for an operator.

### `opsWalletResponse.ProviderCustomers`

ProviderCustomers is one bound customer id per provider (MP-2), filled by the wallet read when the store can list them.

### `boolQuery`

boolQuery reads a flag: 1, true, yes (any case) are true; 0, false, no and absent are false; anything else is false too rather than a surprise inverse.

### `stateCountsToDTO`

stateCountsToDTO passes amounts through as the store reports them: a money state carries its sum (a genuine zero included), a state with no money — the inbox — carries an empty string. Nothing is blanked here; the distinction is the store's, made where the query knows which table it read.

### `OpsAPI.GetReport`

GetReport is GET /internal/v1/ops/report. `days` bounds the daily deposit series (default 30, max 365); the totals are all-time.

### `OpsAPI.GetWallets`

GetWallets is GET /internal/v1/ops/wallets?activation_state=&frozen=1&q=&limit=. frozen is a boolean: 1/true/yes select only frozen wallets; 0/false/no or absent mean all wallets. limit is clamped to billing.MaxWalletListLimit.

### `OpsAPI.GetWallet`

GetWallet is GET /internal/v1/ops/wallets/:billingSubjectId — one wallet with its recent deposits and any active freeze holds, so an operator reading a customer's state has the whole picture on one screen.

### `OpsAPI.GetFeeSchedules`

GetFeeSchedules is GET /internal/v1/ops/fee-schedules. Read-only: the table is guarded by immutability and no-overlap triggers, and a successor is a data change finance makes, not a verb this surface offers.

### `providerCustomerReader`

providerCustomerReader is the optional store surface listing a wallet's bound provider customers (wallet_provider_customers), one per provider.

## quotereview.go

### `DepositAPI.GetDepositQuote`

GetDepositQuote is a read under the gateway's org.billing.view permission. Payer identity comes exclusively from verified delegation claims.

## receipt.go

The Tokevo receipt (P2): GET /v1/billing/deposits/:depositId/receipt.

Self-contained HTML with no external assets — a receipt that loads a script or a stylesheet from somewhere is a receipt whose contents somebody else can change — and the SAME fields as JSON for a client that says so with Accept.

It is scoped to the caller's own subject like every other deposit read (a foreign deposit is the same 404 as a missing one), and it exists only for a SUCCEEDED deposit: a receipt for an unsettled payment is a receipt for nothing, so anything else is a 409.

### `receiptView`

receiptView is the receipt's data, rendered to HTML or to JSON.

### `DepositAPI.GetReceipt`

GetReceipt renders the receipt.

- `log.Error().Err(err).Str("deposit_id", dep.DepositID).Str("billing_subject_id", subjectID).`: Headers are gone; the best that can be done is to log. The client sees a truncated page rather than a JSON envelope inside an HTML document, so the log line is the ONLY record that a receipt went out incomplete — a discarded error here would make a broken template invisible until a customer forwarded the half-page.

### `wantsJSON`

wantsJSON is deliberately narrow: only an explicit application/json wins, so a browser's `text/html,*/*` gets the page.

### `trimScale`

trimScale renders a 12-fraction-digit money string at the currency's scale. Display only; nothing computes with the result.

### `receiptTemplate`

receiptTemplate is inline CSS only: no fonts, no scripts, no images.

## refundops.go

The audited admin refund verb.

This file is the one place the ops surface learns about the refund saga, on the same seam ops.go draws for the reconciler: the HANDLER knows how to read a request and render an outcome, the interface knows nothing about Stripe, and the service behind it is the single driver every refund path shares.

### `DepositRefunder`

DepositRefunder is the refund saga's operator entry point.

It is the app service's own request/outcome pair rather than a narrowed local mirror because — unlike the reconciler, whose inputs are two strings — the refund request's fields ARE the audit record (actor, reason, the amount the admin typed), and re-declaring them here would be a second place for a field to go missing between the wire and the audit row.

### `opsRefundRequest`

opsRefundRequest is the verb's body.

### `opsRefundRequest.OnBehalfOf`

OnBehalfOf is the human the operator is acting for — a support ticket's requester, the customer who asked. DESCRIPTIVE only: the audited actor is the verified ops principal (opsActor), because `refund_orders.actor` is the column an investigation into "who sent this money back" starts from and a caller-supplied value records a claim rather than a fact.

`Actor` is the same field under its old name, accepted so the existing ops scripts keep working and folded into OnBehalfOf. It is logged, echoed and stored as `refund_orders.on_behalf_of`, and no longer reaches the actor column.

### `opsRefundRequest.RequestedAmount`

RequestedAmount is the decimal string the admin typed, or empty for "the whole refundable principal". A partial amount is REFUSED BY NAME (refunds are full-only at launch); the field exists so that refusal can quote the figure the admin asked for rather than silently widening it.

### `OpsAPI.PostDepositRefund`

PostDepositRefund is POST /internal/v1/ops/deposits/:depositId/refund.

It answers synchronously when the provider does — the ordinary card case — and otherwise leaves a durable order the resume sweep finishes, saying so in the response rather than pretending to be synchronous. A deployment whose store predates the B4b schema answers a retryable 503 (refundPortMissing inside the service), which is a deploy-ordering statement and not a refusal of the refund.

- `actor, ok := o.requireReasonAndActor(c, req.Reason,`: THE SHARED RULE, not a second copy of it. This verb binds its own body type (it adds `requested_amount`), so it cannot use `bindOpsAction` — but the reason-and-actor requirement is the same one every mutating ops verb is held to, and it lives in one function so the two cannot drift.
- `onBehalfOf := opsActionRequest{OnBehalfOf: req.OnBehalfOf, Actor: req.Actor}.onBehalfOf()`: The same fold the other verbs use (opsActionRequest.onBehalfOf), not a second copy of it.
- `"settled":              out.Order.State == billing.RefundOrderSucceeded,`: TWO fields, because the operator and the caller are asking different questions and one boolean used to answer both wrongly.

  `settled` is DERIVED FROM STATE: is this refund done? A retry of a verb whose first call settled the order reported `settled: false` — true of that HTTP request and the opposite of what the human pressing the button wanted to know, since the money had in fact gone back.

  `settled_by_this_call` is the exactly-once fact: whether THIS request wrote the `refund_debit`. It is what a script driving the verb needs in order to tell a fresh settlement from a replay.
- `"actor":        actor,`: Echoed so a script can see WHICH actor was recorded, rather than assuming the one it sent was. It is not the one it sent.

### `opsRefundOrderResponse`

opsRefundOrderResponse is the refund order as the ops surface renders it.

### `opsRefundOrderResponse.Provider`

Provider is the adapter the refund is (or will be) issued at (MP-4).

### `opsRefundOrderResponse.ProviderRefundID`

ProviderRefundID is empty until the provider names its object; after that it is the id B4a's external path treats as claimed.

### `opsRefundOrderResponse.OnBehalfOf`

OnBehalfOf is the human the operator acted for, if the request named one.

### `OpsAPI.GetRefundOrders`

GetRefundOrders is GET /internal/v1/ops/refund-orders — the queue view.

`in_flight=true` (the default) answers the question an operator actually asks: which refunds still owe an outcome, oldest first, with how much customer credit they are holding out of `available`.

### `RefundOrderReader`

RefundOrderReader is the queue view's read port — the two RefundStore reads the listing needs, so this file never sees the write half.

## selfserve.go

### `BillingConfigAPI`

BillingConfigAPI is GET /v1/billing/config: how this deployment takes cards.

Mounted whenever the gateway surface is, with or without a payment credential, because a web client needs ONE place to learn whether to render an in-page form or a redirect button — and "no key" is an answer (publishable_key "").

### `BillingConfigAPI.Providers`

Providers is the configured registry, nil when no provider is configured.

### `BillingConfigAPI.ClientConfig`

ClientConfig renders one provider's per-client configuration (MP-11); the server wires it because the config is the adapter's business.

### `BillingConfigAPI.GetConfig`

GetConfig answers the client's configuration. Nothing here is secret: a publishable key is the credential a provider designs to reach a browser.

The existing top-level fields keep their values and VOCABULARY — `receipt_mode` answers `stripe`, never `provider`, until the contract release — so an old web build's parser keeps passing. `default_provider` and the `providers` map are the additions the new client reads (MP-11).

- `publishable := strings.TrimSpace(a.Config.PublishableKey)`: The legacy top-level fields describe the DEFAULT provider, because a legacy client initialises Stripe.js from `publishable_key` and then confirms whatever the service creates. With another provider as the default that key would drive a form no created intent can be confirmed in, so it is published only when Stripe IS the default; `providers.stripe` still carries it for a client that picks its adapter by provider (MP-11).

### `SelfServeAPI`

SelfServeAPI is the saved-card and auto top-up surface (P2). Every route is scoped to the delegation token's subject; there is no org parameter (PB-5).

### `SelfServeAPI.PostSetupIntent`

PostSetupIntent is POST /v1/billing/payment-methods/setup-intents.

### `paymentMethodResponse`

paymentMethodResponse is one saved card on the wire.

### `paymentMethodResponse.Provider`

Provider names the adapter the card lives at (MP-11); a purchase naming this card is created there. ProviderPaymentMethodID is the chargeable handle.

### `SelfServeAPI.GetPaymentMethods`

GetPaymentMethods is GET /v1/billing/payment-methods. It answers from the provider, reconciling the projection on the way.

### `SelfServeAPI.PutDefaultPaymentMethod`

PutDefaultPaymentMethod is PUT /v1/billing/payment-methods/:paymentMethodId/default.

### `SelfServeAPI.DeletePaymentMethod`

DeletePaymentMethod is DELETE /v1/billing/payment-methods/:paymentMethodId. 204 on success; 409 `conflict` for the only card of a wallet with auto top-up on.

### `autoTopupResponse`

autoTopupResponse is the policy on the wire. Amounts are decimal strings.

### `SelfServeAPI.GetAutoTopup`

GetAutoTopup is GET /v1/billing/auto-topup.

### `SelfServeAPI.PutAutoTopup`

PutAutoTopup is PUT /v1/billing/auto-topup. Amounts are DECIMAL STRINGS; a JSON number is refused by the binder rather than rounded.

### `mountSelfServeRoutes`

mountSelfServeRoutes registers P2's customer-facing routes under the gateway group. The gateway's method-based policy gates GET on org.billing.view and everything else on org.billing.manage.

### `subjectKindsOf`

subjectKindsOf discovers the fee tier's reader on the store, or nil.

## selfserveconfig.go

### `selfServeConfig`

selfServeConfig is P2's configuration: how this deployment takes cards.

Every value here is published to the web client through GET /v1/billing/config except the auto top-up cadence, which is the job's. The publishable key is the one Stripe credential that is MEANT to reach a browser; its band is still checked at boot against the deployment's, because a live key in a test deployment has browsers confirming real charges against intents this service created in test mode.

### `selfServeConfig.DefaultProvider`

DefaultProvider is where new purchases go (MP-5), and the payments switch: unset, LoadConfig drops every provider credential and the deposit surface stays unregistered. Never inferred in either direction: guessing it would decide which company charges a customer's card from the order two environment variables happened to be set in. Switching it is the activation step of the multi-provider plan and is gated on the web release.

### `selfServeConfig.PublishableKey`

PublishableKey is Stripe's `pk_test_…` / `pk_live_…`. EMPTY IS ALLOWED, and then this deployment simply does not offer in-page card entry through Stripe: the config route reports "", the default card entry falls back to Checkout (see cardEntry), and a client that asks for `elements` ANYWAY is refused 503 `card_entry_unavailable` rather than handed an intent nobody can confirm.

### `selfServeConfig.CardEntry`

CardEntry is the default surface: `elements` (in-page) or `checkout` (hosted). A purchase request may name either explicitly.

### `selfServeConfig.ReceiptMode`

ReceiptMode says which receipt links deposit DTOs publish: `both`, `stripe` or `tokevo`.

### `selfServeConfig.AutoTopupMaxFailures`

AutoTopupMaxFailures is the consecutive-decline count at which a wallet's auto top-up is switched off.

### `loadSelfServeConfig`

- `rawCardEntry:         serviceruntime.Env("TOKEVO_BILLING_CARD_ENTRY", ""),`: No default here, deliberately: cardEntry() resolves an unset value from the deployment's capability, and validate() treats an EXPLICIT Stripe "elements" without a publishable key as a boot failure. Defaulting the string to "elements" would make those two cases indistinguishable and refuse to boot every stack that never configured Elements.
- `rawAutoTopupMaxFailures: serviceruntime.Env("TOKEVO_BILLING_AUTOTOPUP_MAX_FAILURES", ""),`: The raw text is kept so validate can tell an operator's explicit "0" from a config built in code with the field left unset.
- `c.CardEntry, _ = billing.ParseCardEntryMode(c.rawCardEntry)`: Parsed leniently here and STRICTLY in validate: LoadConfig has no error return, and a misspelling must be a boot failure rather than a silent default.

### `selfServeConfig.validate`

validate refuses a spelling this binary does not implement. A default here would boot the deployment on a mode nobody configured.

- `if strings.TrimSpace(c.rawCardEntry) == string(billing.CardEntryElements) &&`: Explicit Stripe elements mode needs its publishable key at boot. Airwallex uses the customer/intent credentials returned by its adapter and does not need a Stripe key. An unset mode follows provider capability (see cardEntry).
- `if strings.TrimSpace(c.rawAutoTopupMaxFailures) != "" && c.AutoTopupMaxFailures < 1 {`: An EXPLICIT zero is refused. The env default is 2, so "0" in the environment is an operator's own value — and the two sites that consume the figure treat `<= 0` as "use the default", which would silently turn "switch off after the first decline" into "after the second". Refused at boot, where the operator is looking, rather than coerced downstream where nothing would say so; "after the first decline" is spelled 1. A config built in code with the field unset (the raw text empty) keeps the default, which is what every test relies on.

### `selfServeConfig.cardEntry`

cardEntry returns the configured mode with the default applied.

Airwallex defaults to its in-page drop-in. Stripe defaults to Elements when its publishable key is present, otherwise Checkout. Explicit Stripe Elements requires the key at boot; Airwallex does not use that key.

- `switch c.defaultProvider() {`: The default follows the DEFAULT provider's browser half: Stripe's needs the publishable key, Airwallex's drop-in needs nothing this config holds.

### `selfServeConfig.defaultProvider`

defaultProvider is the parsed TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER, or "" when unset. The registry refuses boot on "" whenever a provider is configured.

### `selfServeConfig.receiptMode`

receiptMode returns the configured mode with the default applied.

## server.go

Package httpapi is the tokevo-billing HTTP surface.

Two authenticated surfaces, two different credentials:

- `/v1/billing/*` is the GATEWAY-facing one, behind AcceptGatewayJWT (audience tokevo-billing, purpose billing-access). The design makes `GET /v1/billing/credits` the first real route on it.
- `/internal/v1/*` is the CORE-facing money API of ADR-0001, behind a scoped service token. It is a SECOND, SEPARATE credential from any future core token — see ServiceTokenAuth for why the mono donor's shared token is the thing being avoided.

Both fail closed: a missing JWKS URL leaves the gateway surface unregistered, and a missing service token leaves the internal surface unregistered. A money endpoint that exists without its authenticator is worse than one that does not exist, because the first returns 200.

### `shutdownGracePeriod`

shutdownGracePeriod bounds how long a terminating billing process waits for in-flight requests to finish. Billing answers admission decisions on the inference hot path, so an abrupt close would turn a rolling restart into a burst of 503s for callers whose credit authorization was already being written.

### `Config.DelegationJWKSURL`

DelegationJWKSURL is the gateway's published JWKS document. Empty means billing cannot verify gateway-minted delegation JWTs, and the authenticated route group is not registered at all (fail closed).

### `Config.DelegationAudience`

DelegationAudience is the `aud` claim billing accepts. Pinned at boot; a verifier without one would accept tokens minted for any service.

### `Config.InternalServiceTokens`

InternalServiceTokens holds the comma-separated secrets that authenticate the /internal/v1/\* money API. Empty means the surface is NOT registered (fail closed).

It is a LIST so a rotation can hold the old and the new secret at once, and it is separate from the operator surface's variable so either can be rotated or revoked alone. See ServiceTokenAuth.

### `Config.Status`

Status is the pair of authority-issued bounds the core-facing status route publishes: how long an activation cache entry is valid, and how long a status lease lives. Validated at boot for the same reason Retention is — see billing.StatusPolicy.Validate.

### `Config.CreditExpiryWriteOff`

CreditExpiryWriteOff lets the background sweep write lapsed credit off the ledger. OFF unless the operator turns it on: the write cannot be undone, and it takes away credit a customer paid for. Lapsed credit is unspendable and absent from `available` either way.

### `Config.Retention`

Retention is ADR-0001 AZ-11's replay-horizon / tombstone-retention pair. Validated at boot: AZ-I10 requires a tombstone_retention below the replay_horizon to be REJECTED, because past that point a reaped tombstone lets a delayed Authorize create a new authorization over an operation that was already compensated.

### `Config.OpsServiceTokens`

OpsServiceTokens gates the internal ops surface (the in-PR replay tooling). A THIRD credential, separate from InternalServiceTokens and from core's future one: these three verbs list what is broken, re-trigger an effect and declare a payment closed, which is a different blast radius from the admission API and wants a different secret. Unset means the surface is not registered.

### `Config.Stripe`

Stripe is the deposit flow's configuration plus the Stripe adapter's. See stripeConfig. A second adapter's credentials live beside it; which of them new purchases go to is `SelfServe.DefaultProvider`.

### `Config.Airwallex`

Airwallex is the second adapter's credentials. Its presence registers the adapter beside Stripe's; it does not move the default.

### `airwallexConfig`

airwallexConfig is the Airwallex adapter's configuration. The presence rules mirror Stripe's: a credential registers the adapter, the deployment band must agree with the declared environment at BOOT, the webhook secret gates the webhook route, and the base URL is refused on the live band. The idempotency window has NO default: Airwallex does not document `request_id` retention, so unset means unknown and a crashed create is parked rather than re-driven (MP-10).

### `airwallexConfig.Env`

Env is `demo` or `prod`. REQUIRED with a credential; `prod` ⇔ the `live` band or boot is refused (MP-8, MP-12).

### `airwallexConfig.BaseURL`

BaseURL redirects the adapter to ee/devtools/fakeairwallex. Refused on live.

### `airwallexConfig.IdempotencyWindow`

IdempotencyWindow is the retention this deployment ASSERTS for request_id. Zero = unknown = park.

### `airwallexConfig.Enabled`

Enabled reports whether any part of an Airwallex credential is configured. Half a credential is refused by validate, not silently ignored.

### `airwallexConfig.validate`

validate is the Airwallex half of the boot band check.

### `Config.paymentsEnabled`

paymentsEnabled reports whether ANY payment provider credential is present — the gate on the whole deposit surface.

### `Config.configuredProviders`

configuredProviders lists the adapters this configuration would register, in registry order.

### `loadAirwallexConfig`

- `IdempotencyWindow: time.Duration(serviceruntime.IntEnv("TOKEVO_BILLING_AIRWALLEX_IDEMPOTENCY_WINDOW_HOURS",...`: No default on purpose: unknown retention parks, it never re-drives. A nonzero value is an operator's written assertion and is logged loudly at boot, because it is the one knob that turns a parked ambiguous create into an automatic second present.

### `stripeConfig`

stripeConfig is everything the Stripe bridge and the deposit flow need.

The three presence rules are load-bearing and each one is a different fail- closed shape:

- no SECRET KEY ⇒ the whole deposit surface is unregistered. Billing still serves credits and the money API; it simply cannot sell credit.
- a secret key but NO DEPLOYMENT BAND, or a band that disagrees with the key ⇒ REFUSED BOOT. This is the boot check, and it is possible here only because the key is env-provided: the donor's key lived in an encrypted database column unreadable before the DB was up, so it could only check per-request and a mismatched deployment booted healthy.
- no WEBHOOK SECRET ⇒ the webhook route is not mounted (presence gates mounting), while the rest of the deposit surface still works. A webhook endpoint that cannot verify a signature is not a degraded endpoint, it is an open one.

### `stripeConfig.BaseURL`

BaseURL is the local-development escape hatch, and the only one: with it a stack on a developer's machine drives the whole purchase flow against ee/devtools/fakestripe instead of Stripe. stripegw.New REFUSES it on the live band, so setting it in production is a boot failure rather than a silent redirection of real money.

### `stripeConfig.TerminalGrace`

TerminalGrace is the late-settlement window: how long the full sweep keeps asking the provider about a deposit it already reported as FAILED or CANCELLED. Negative disables the revisit; zero takes the 72h default.

### `stripeConfig.BindingSecrets`

BindingSecrets key the HMAC product binding stored in the provider's metadata. A FOURTH presence rule, and a narrow one: unset means a provider object that carries no id of ours is REFUSED rather than credited on the strength of caller-writable metadata. The rest of the deposit surface is unaffected, because every other attribution goes through our own unique columns.

### `stripeConfig.ProviderIdempotencyWindow`

ProviderIdempotencyWindow is the PROVIDER's idempotency-key retention (24h at Stripe). It bounds the automatic re-drive of a crashed checkout create; past it the deposit is parked for an operator instead.

### `stripeConfig.SelfServe`

SelfServe is P2's configuration: the publishable key, the card-entry mode, the receipt mode and the auto top-up job's cadence. See selfserveconfig.go.

### `stripeConfig.Enabled`

Enabled reports whether a Stripe credential is configured at all.

### `Config.applyPaymentsSwitch`

applyPaymentsSwitch makes TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER the one switch for payments. Unset means this deployment takes none, so every provider credential is dropped before validate or the deposit wiring can see it: with a secret store loaded whole, a key the environment happens to hold must neither mount the deposit surface nor refuse boot over a band that payments-off does not need.

### `loadStripeConfig`

- `Band:    serviceruntime.Env("TOKEVO_BILLING_DEPLOYMENT_BAND", ""),`: No default. Guessing "test" lets a live key into a test deployment and guessing "live" does the reverse, so an undeclared band with a configured key is a boot failure.
- `CreditLifetime:     hours("TOKEVO_BILLING_CREDIT_LIFETIME_HOURS", 365*24),`: 365 days of credit lifetime and a 24h unused-refund window are the OpenRouter parity numbers of LG-22 R1.
- `TerminalGrace: hours("TOKEVO_BILLING_TERMINAL_GRACE_HOURS",`: The late-settlement window. Read in hours so a NEGATIVE value is expressible: it disables the revisit, which zero must not mean, because zero is what an unset variable produces.
- `ProviderIdempotencyWindow: 24 * time.Hour,`: The provider's own retention, not a tuning knob. It is configurable only so a Stripe policy change does not need a release.

### `csvEnv`

csvEnv reads a comma-separated secret list. Empty entries are dropped so a trailing comma — which is what a rotation half-finished by a templating tool leaves behind — is not a secret of length zero.

### `Config.validate`

validate rejects a configuration billing must not boot on.

Unlike tokevo-auth — which has a DB-less core-compat proxy mode and so treats an empty DSN as "skip migrations and carry on" — billing has no meaningful DB-less mode. Every future request either reads or writes money state, so a process with no DSN could only ever serve wrong answers: readiness would have nothing to check, migrations would be skipped, and B2's endpoints would fail per-request instead of at boot. Refuse to start instead.

- `if err := c.Retention.Validate(); err != nil {`: AZ-I10: the retention inequalities MUST hold at all times, including immediately after a configuration change, and lowering tombstone_retention below replay_horizon MUST be rejected at boot. This is the boot.
- `if err := c.Status.Validate(); err != nil {`: The status bounds, for the same reason: a lease longer than its activation entry is refused by every core in the fleet, so the symptom is "every free request 503s in production" and the cause is one environment variable. That is a boot failure, not a per-request mystery.
- `if c.paymentsEnabled() {`: the BOOT band check. Only reachable when a payment credential is configured at all — a deployment with no key sells no credit and has no band to disagree with. Every configured adapter is checked against the ONE deployment band (MP-8): Stripe by its key prefix, Airwallex by its declared environment.
- `if pk := strings.TrimSpace(c.Stripe.SelfServe.PublishableKey); pk != "" {`: P2: the publishable key is handed to every browser, so its band is checked at boot like the secret's. Empty is allowed and means Elements mode refuses purchases 503 rather than minting intents nobody can pay.
- `if c.paymentsEnabled() {`: MP-5: whenever any payment provider is configured the default MUST be named, and it must be one of them. Refused at boot, where the operator is looking. Checked AFTER the band, so a mis-banded key is reported as what it is.

### `Run`

- `ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)`: signal.NotifyContext cancels ctx on SIGINT/SIGTERM, which both stops the background listeners below and releases the HTTP server into its drain window.
- `if err := cfg.validate(); err != nil {`: Fail closed on configuration before anything else touches state.
- `if err := billingdatabase.RunMigrations(ctx, billingdatabase.Config{DSN: cfg.DBDSN, Schema: cfg.DBSchema});...`: Migrations always run on boot — same contract as tokevo-auth. The runner is idempotent (tracked in \<schema>.schema_migrations); a separate opt-in flag would let a deployment run a binary newer than the schema it queries, which for financial state is unacceptable.
- `if _, err := billing.DrainLifecycle(ctx, billing.PushLifecycleSource{},`: The org-lifecycle consumer. The source is the PUSH route: core's billing_lifecycle_outbox dispatcher posts to /internal/v1/subjects/lifecycle. This call drains nothing (there is nothing to poll) and exists for its log line.
- `dep, err := buildDeposits(ctx, cfg, store)`: B3's deposit flow, or nothing. buildDeposits returns (nil, nil) when no Stripe credential is configured, in which case billing still serves credits and the money API and simply cannot sell credit.
- `dep.worker.Run(ctx)`: The background workers start BEFORE the listener, so a replica that takes traffic is a replica already draining its inbox. The other order would open a window where webhooks are accepted and nothing consumes them, which is the one failure mode the store-and-drain split cannot self-heal from quickly.
- `Dur("activation_ttl", cfg.Status.ActivationTTL).`: Logged because the pair is what a core replica's admission behaviour depends on, and a mismatch with core's own skew and lease ceiling is otherwise only visible as "free requests 503 intermittently".

### `serve`

serve serves on listener until ctx is cancelled, then drains in-flight requests within shutdownGracePeriod. It takes the listener rather than a port so tests can bind an ephemeral one without racing on port reuse.

### `_`

The credits surface publishes the active fee schedule's bounds, and it finds that capability on the store by interface. This is the compile-time half of that: the production store MUST answer it, and a refactor that dropped the method would otherwise show up as a missing JSON field in production rather than as a build failure here.

### `NewRouter`

NewRouter builds the billing service router. ctx bounds the lifecycle of anything long-lived it starts (today: the eager JWKS refresh).

`store` may be nil, in which case NEITHER money surface is registered. That is what makes the auth-chain tests runnable with no database while keeping the production path honest: a nil store cannot answer a money question, so mounting a route over it would produce a 500 where a 404 is the truth.

### `NewRouterWithDeposits`

NewRouterWithDeposits is NewRouter plus B3's deposit surface.

`dep` may be nil, which is what a deployment with no Stripe credential gets: the deposit routes, the webhook and the ops surface are simply absent. The two entry points exist rather than one so the B1/B2 auth-chain tests keep calling a constructor that needs no provider, while the production path cannot forget to pass one.

- `serviceruntime.MountHealth(router, ServiceName, func(ctx context.Context) error {`: /healthz is unconditional liveness — the process is up, so an orchestrator must not restart it. /readyz is the traffic gate and is deliberately stricter: it fails on an unconfigured or unreachable DSN, and on a configured schema whose migration ledger is missing or empty, so a billing replica never accepts money traffic against a schema it cannot serve.
- `Lifecycle: billing.StoreLifecycleHandler{Store: store},`: The lifecycle consumer, which was already complete and had no source. StoreLifecycleHandler is what validates the subject id at the boundary (BS-2) and refuses a self-merge (LG-28b), so the ingest route inherits both rather than restating them.
- `if fs, ok := store.(FeeScheduleSource); ok {`: The fee schedule is a row in this service's own schema, not a Stripe capability, so the credits surface reads it whenever the store can answer — including on a deployment with no payment credential, where the bounds still describe what a purchase WOULD be validated against. The assertion is logged rather than silent: a store that cannot answer is a test double, and a production build reaching this branch is a wiring mistake that would otherwise show up as a missing JSON field.
- `}`: The assertion above is a discovery, and a discovery can silently stop discovering. `var _ FeeScheduleSource = (*ledger.Store)(nil)` below turns "the production store answers fee schedules" into a COMPILE error if it ever stops — the runtime warning only covers the case where somebody wraps the store in something narrower, which is the case a compiler cannot see.
- `if err := mountInternalAPI(router, cfg, api); err != nil {`: The core-facing money API. Mounted independently of the gateway surface, with its own credential, because the two callers are different principals with different blast radii (R12: core calls billing directly, with no gateway hop).
- `mountUnauthenticatedDepositRoutes(router, dep)`: The webhook and the cancel callback are mounted BEFORE the gateway-JWT group and OUTSIDE it ("webhook/callbacks outside identity group").

  Stripe has no Tokevo credential and never will: a webhook is authenticated by its signature, and the browser Stripe redirects back carries no Authorization header at all. Mounting them under the identity middleware would make every payment notification a 401.

  The gateway mirrors this with `Public: true` entries in gatewayRoutePolicies, so it forwards these paths without minting a delegation JWT. Both halves are required — the gateway decides whether a credential is demanded, billing decides what it verifies instead.
- `log.Warn().Msg("TOKEVO_DELEGATION_JWKS_URL unset; /v1/billing routes NOT registered")`: Fail closed: without a verifier there is no way to tell a gateway-minted token from an attacker's, so the authenticated surface simply does not exist. Callers get 404, not an unauthenticated 200.
- `billingGroup.GET("/ping", func(c *gin.Context) {`: /ping is KEPT. It is the only route on this surface that needs no wallet, no subject resolution and no database, which makes it the one route that isolates the gateway→billing 401/403/200 auth chain from every money concern. Folding its assertion into /credits would have coupled an auth regression to a provisioning failure, and the two need different responses.
- `configAPI := &BillingConfigAPI{Config: cfg.Stripe.SelfServe, Currency: cfg.Stripe.Currency,`: P2: the client's configuration. ALWAYS mounted — a deployment with no payment credential still reports its card-entry mode, with an empty publishable key and an empty providers map — so a web client has one place to learn how this deployment takes cards.
- `billingGroup.GET("/credits", api.GetCredits)`: The first real gateway-facing route.
- `billingGroup.POST("/deposits", dep.api.PostDeposit)`: POST is gated on org.billing.manage by the gateway's catch-all /v1/billing entry; the GET reads are org.billing.view.
- `billingGroup.GET("/deposits", dep.api.GetDeposits)`: D2: the caller-facing purchase history. Without it the only complete listing was the operator one behind a service token, so a customer's history could only ever be what their own browser remembered starting. No gateway policy change is needed — the method-less /v1/billing GET entry already gates it on org.billing.view.
- `mountSelfServeRoutes(billingGroup, dep)`: P2: the receipt, the saved cards and the auto top-up policy. Same gate as the rest of the deposit surface — a Stripe credential.

### `mountUnauthenticatedDepositRoutes`

mountUnauthenticatedDepositRoutes registers the routes no Tokevo credential can reach: the provider webhook and the two redirect legs.

The webhook is gated on the SIGNING SECRET's presence. A webhook endpoint without a verifier is not a degraded endpoint — it is an endpoint that accepts forged payment notifications — so an unconfigured secret means the route does not exist, exactly as an unconfigured JWKS URL means the gateway surface does not exist.

- `router.GET("/v1/billing/checkout/success/:depositId", dep.api.GetSuccessCallback)`: The redirect legs are always mounted when deposits are enabled: they are authenticated by a capability, not by a shared secret, so there is nothing to gate on.

  They live under /v1/billing/checkout/ rather than nested inside /v1/billing/deposits/\<id>/ so the gateway's policy table can name them: a prefix entry cannot match a path whose variable segment comes first, so the nested form would have required marking the whole deposits prefix public — which would also have exposed the authenticated per-deposit read.
- `if len(dep.webhooks) == 0 {`: One webhook route per configured adapter WITH a signing secret (MP-12). Each path is an exact public entry in the gateway's route table; a prefix would make every future path under it public.

### `providerClientConfig`

providerClientConfig renders the per-provider client configuration the config route publishes (MP-11): Stripe's publishable key, Airwallex's environment. Nothing here is secret.

- `env, err := airwallexgw.ParseEnvironment(cfg.Airwallex.Env)`: The drop-in needs the environment and nothing else; the credential it uses is the per-intent / per-customer client secret. Published in its CANONICAL spelling, the one the adapter parsed at boot.

### `mountOpsAPI`

mountOpsAPI registers the in-PR replay tooling behind its OWN service token.

A third credential, and the reason is the one servicetoken.go already gives for the first split: a shared token has no revocation story. It matters more here because these verbs list what is broken, re-trigger an effect and declare a payment closed — a different blast radius from the admission API, and one an attacker would want more.

Without a payment provider the verbs that move or re-read a payment have nothing to act on, so only the reads and the activation verb are mounted: an operator can still see the wallets and switch one to shadow.

- `ops.POST("/deposits/:depositId/reconcile", api.PostDepositReconcile)`: The recovery verb. A close ends a deposit; this one tries to SAVE it, and it is the only operator path to a payment that settled past its grace window or to a deposit the machine parked.
- `if api.Report != nil {`: The read surface. Presence-gated like everything else here; the ledger store implements it, a stand-in store need not.
- `if api.Activation != nil {`: P2: the activation verb, gated on the activation port's presence.
- `if api.Customers != nil {`: The operator's answer to a PARKED provider customer binding.
- `if api.Disputes != nil {`: B4a's surface. Gated on the dispute port's presence, on the same presence-gates-mounting rule the rest of the service follows: a dispute queue served over a store that cannot answer it would return 500s where a 404 is the truth.

### `depositWiring`

depositWiring holds everything B3 adds, so the router signature does not grow four parameters that are always passed together and are always all-or-nothing.

### `buildDeposits`

buildDeposits constructs the deposit flow, or returns (nil, nil).

The band has already been verified by Config.validate, and it is parsed again here rather than threaded through: [stripegw.New] verifies it a THIRD time against the key, so there is no constructible gateway that skipped the check. Re-deriving a checked value is cheaper than a field that could be set wrongly.

- `var adapters []billing.PaymentProvider`: One adapter per configured credential (MP-1, MP-12). Each constructor re-verifies the band against its own credential, so there is no constructible adapter that skipped the check.
- `awx, err := airwallexgw.New(airwallexgw.Config{`: A rejected credential refuses boot here; an UNREACHABLE Airwallex does not (MP-12): the adapter registers unavailable, its purchase surface answers 503, and it retries the login in the background for the life of the process.
- `registry, err := billing.NewProviderRegistry(cfg.Stripe.SelfServe.defaultProvider(), adapters...)`: The registry (MP-1): every configured adapter, and the one new purchases go to (MP-5). NewProviderRegistry refuses a default that names nobody.
- `ClientConfigured: func(p billing.ProviderName) bool {`: MP-11: Stripe's browser half is the publishable key; Airwallex's is the environment, which the adapter cannot exist without.

### `webhookConfigured`

webhookConfigured is the optional adapter surface that says a signing secret is present. An adapter without it, or one that answers false, gets no webhook route (presence gates mounting, MP-12).

### `webhookAPIs`

webhookAPIs builds one webhook handler per adapter with a signing secret.

### `mountInternalAPI`

mountInternalAPI registers the ADR-0001 money API behind its own service token, or registers nothing at all.

Registering nothing is the fail-closed choice B1 already made for the gateway surface, and it matters more here: `/internal/v1/authorizations` moves customer money, so an unauthenticated version of it is not a degraded service, it is an open one.

- `internal.GET("/subjects/:billingSubjectId/status", api.GetSubjectStatus)`: The core-facing pre-flight read. It mounts behind the SAME middleware as the rest of the surface and needs no new mechanism — only the route. It is a read, but it is not a public one: the answer names an org's balance, its freeze state and its enrolment, which is exactly the set of facts a cluster-private surface exists to keep cluster-private.
- `internal.POST("/subjects/lifecycle", api.PostSubjectLifecycle)`: The org-lifecycle INGEST (BS-16). Core's dispatcher has been POSTing here since C0 and nothing answered, so every fact 404'd and stayed in core's backlog — and because BS-16 is the only path that provisions a billing subject, no organization ever got one through the intended path. See lifecycleingest.go for why this is a push route rather than the pull reader the LifecycleSource interface anticipated.

### `newGatewayJWTMiddleware`

newGatewayJWTMiddleware builds the AcceptGatewayJWT verifier pinned to billing's audience and purpose. It returns (nil, nil) when no JWKS URL is configured — the caller treats that as "do not expose the authenticated surface".

- `if err := keys.Refresh(ctx); err != nil {`: Eager refresh so the first inbound request doesn't pay the round-trip. A failure here is non-fatal: the gateway may still be starting, and PublicKey retries on demand.

### `RevocationSource`

RevocationSource is the one capability the delegation verifier needs from the store: the set of revoked jtis that could still verify. Declared here, next to its consumer, and satisfied by \*ledger.Store — the same shape FeeScheduleSource uses, and for the same reason: billing.Store is the money interface and this is not a money question.

### `newRevocationChecker`

newRevocationChecker builds the delegation revocation checker billing verifies inbound gateway JWTs against.

- the dev/CI opt-in still selects the permissive stub, explicitly and loudly, and production still rejects the value that reaches it;
- otherwise the checker is a snapshot over billing's OWN delegation_revocations table. Billing keeps its own copy rather than reading core's: the two services own separate schemas by contract, and a money service reaching into another service's tables to answer an authentication question couples them in exactly the direction the split exists to prevent.

A store that cannot answer the query is a refusal, not a downgrade. The caller treats an error here as "do not register the authenticated surface", which is the same fail-closed posture a missing JWKS URL gets.

HONEST SCOPE: nothing publishes a delegation revocation yet, so the set is empty. What this buys is a checker that is real and fails closed on an unreadable set, rather than a stub that always answered "fine".

- `checker.Start()`: Process-lifetime singleton; the refresher's lifetime is the process's.

## servicetoken.go

### `minServiceTokenLength`

minServiceTokenLength is the shortest secret this service will boot with. 32 characters of a random token is ~192 bits at base64; anything shorter is guessable at the rate a cluster-private HTTP endpoint can be probed.

### `ServiceTokenAuth`

ServiceTokenAuth authenticates the /internal/v1/\* surface.

\# Why this is a SECOND, SEPARATE credential

TOKEVO_BILLING_INTERNAL_TOKENS authenticates core on the internal money API, and the operator surface has its own variable. Rotating or revoking one caller's secret must not break another caller.

Each variable is comma-separated so a rotation can hold the old and the new secret at once, which is the other half of making rotation actually happen.

\# Constant-time comparison

Every candidate is compared as a fixed-length SHA-256 digest with subtle.ConstantTimeCompare. Hashing first is what makes the comparison genuinely constant-time: comparing the raw strings leaks the token's LENGTH through the early-exit in the length check, and a length oracle plus a byte-at-a-time timing signal is a practical attack on a long-lived secret. Every configured token is checked even after a match, so the number of comparisons does not depend on which token matched.

- `c.Set(servicePrincipalKey, realm+":"+hex.EncodeToString(digest[:4]))`: The PRINCIPAL, for the verbs that audit an actor: the realm plus a fingerprint of the token that matched. A shared token has no per-person identity, and a fingerprint is the honest amount of one — it tells an auditor WHICH configured secret acted, never what the secret is, and a body-supplied actor tells them only what the caller chose to claim.

### `servicePrincipalKey`

servicePrincipalKey is the gin context key the ops verbs read their actor from.

### `servicePrincipal`

servicePrincipal returns the authenticated service principal, or "".

### `unauthorized`

unauthorized answers with the same body for a missing and for a wrong token. Distinguishing them would tell a prober whether it had found the header name, which is free information about a cluster-private surface.

### `ParseServiceTokens`

ParseServiceTokens turns the configured comma-separated secrets into digests.

It fails closed on a short secret rather than warning: a weak token on a money API is not a configuration smell to log, it is the whole boundary. An empty configuration returns no digests, and the caller then declines to register the surface at all — the same fail-closed shape B1 uses for a missing JWKS URL, because an unauthenticated internal money endpoint is worse than a missing one.

## subject.go

### `SubjectResolver`

SubjectResolver maps a verified gateway identity onto a billing subject.

The payer is the `tokevo.billing.subject_id` claim the gateway signs, and there is NO second path. The numeric `tokevo.principal.organization_id` claim is not one: BS-3 forbids storing, indexing, joining on or accepting either numeric org id, because the value is ambiguous between two independently-sequenced tables, and PB-8 says it addresses an RBAC scope, not a payer. Resolving it through an alias would be the same mistake with one more step.

So when the claim is absent the answer is 503 `principal_provisioning` — not a guess and not a 402. A0 PP-2 fixes that status for a principal whose provisioning is incomplete, and AZ-31 forbids conflating it with "buy more credits".

### `billingSubjectClaim`

billingSubjectClaim is the claim name A0 PB-7 fixes.

### `SubjectResolver.Resolve`

Resolve returns the billing subject for the current request.

- `claims := claimsFrom(c)`: The claims are the ones AcceptGatewayJWT verified on this request; without them there is no identity to resolve.
- `if err := billing.ValidateSubjectID(subject); err != nil {`: Validated EXACTLY, with no normalisation. BS-2 makes the subject an opaque, case-sensitive string, so trimming whitespace off a signed claim would mean validating one string and billing another.
- `return "", &billing.ProtocolError{`: The honest answer is that the binding is missing, which is exactly what PP-2 fixes at 503 + Retry-After — never 402, because this is a platform-side gap and not a credit problem (AZ-31).

## webhook.go

### `MaxWebhookBody`

MaxWebhookBody bounds a webhook request body at 1 MiB, for every provider. The signature is computed over the RAW bytes, so the body must be read whole before anything can be trusted, and an unbounded read on an unauthenticated route is a memory-exhaustion primitive.

### `WebhookAPI`

WebhookAPI is POST /v1/billing/webhooks/\<provider>, one instance per configured adapter with a webhook secret.

It lives OUTSIDE the identity group because a payment provider has no Tokevo credential and never will. The authenticator is the adapter's signature check ([billing.PaymentProvider.VerifyWebhook]), and everything below depends on doing things in the right order.

### `WebhookAPI.Provider`

Provider is the adapter that verifies this route's envelopes. The route is NOT MOUNTED for an adapter without a signing secret (presence gates mounting, MP-12), so VerifyWebhook never sees an unsigned deployment — but every adapter asserts the secret anyway, because "verify with an empty secret" is one refactor away from accepting anything.

### `WebhookAPI.Path`

Path is the route this instance answers on.

### `WebhookAPI.PostWebhook`

PostWebhook ingests one provider event.

The order is the security property, and each step is placed where it is for a stated reason:

1. read the RAW body, bounded. The signature is computed over the exact bytes, so any decode-then-re-encode invalidates it; the bound exists because an unbounded read on an unauthenticated route is a memory-exhaustion primitive.
2. VERIFY THE SIGNATURE, in the adapter. Nothing before this point may branch on the payload's content.
3. check the livemode/band. AFTER the signature, so an unsigned caller cannot probe which band this deployment is in by watching which payloads get a different status. An adapter whose provider carries no livemode on events asserts its configured band on the event (MP-8), so the check is satisfied by construction there and catches a dashboard misconfiguration where the provider does carry one.
4. store in the inbox and answer 200.

The EFFECT is not applied here. Storing first and draining after makes the retry ours, with our own backoff, and keeps a slow ledger write from becoming a webhook timeout and a redelivery storm. The consequence is that a 200 no longer means "credited"; the age-based alert and the ops surface exist for exactly that.

- `log.Warn().Int("limit", MaxWebhookBody).Msg("[billing/webhook] body exceeded the limit")`: A body that exactly fills the limit was probably TRUNCATED, and a truncated body cannot verify anyway. Refusing explicitly means the log says "too large" rather than "invalid signature", which is the difference between an operator raising the limit and an operator hunting for a key mismatch.
- `log.Warn().Err(err).Str("provider", string(a.Provider.Name())).`: Terse on purpose: the verification failure reason is never echoed, so a prober learns nothing about the secret or the tolerance window. An adapter's band refusal on the payload's own metadata lands here too, as the same 400.
- `c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.livemode_mismatch"}})`: Signed, and refused by the adapter on its OWN band check (a typed verification failure): the same answer as the route's check below.
- `log.Error().`: 400, NOT a 5xx: this event will never be applicable to this deployment, so a 5xx would make the provider retry it for days. A 400 is the provider's signal to stop.
- `c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "webhook.livemode_mismatch"}})`: The service's own band guard, same disposition as above.
- `log.Error().Err(err).Str("event_id", ev.ID).Msg("[billing/webhook] could not store the event")`: 5xx so the provider retries. This is the ONE failure that genuinely wants provider-side retry: we could not durably record the event, so we have no other copy of it.
- `c.JSON(http.StatusOK, gin.H{"received": true, "stored": fresh})`: A duplicate gets the SAME 200 as a new event. Anything else invites a retry of an event we already hold.
