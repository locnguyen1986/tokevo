# tokevo-services/services/core/internal/domain/billing/billingadmission

## callshape.go

The call shape

The inference handlers reach the coordinator through handlers/inference/creditgate. This is a seam that is hard to use incorrectly, because the ordering constraints here are not stylistic — getting them wrong is how money leaks:

```text
dec, err := coordinator.Admit(ctx, billingadmission.AdmitRequest{
    BillingSubjectID: subject,               // A0 BS-1, translated once here
    CredentialID:     cred,                  // A0 PB-7
    ClientRequestID:  clientReqID,           // A0 EX-5, optional, non-unique
    Classification:   billingroute.MustLookup("POST", "/v1/chat/completions"),
    MaxAmount:        ceiling,               // AZ-27, bounded
    CostIsBoundable:  boundable,
    PricingVersion:   pricingVersion,
    Limit:            limitReq,
})
if err != nil { return err }                      // infrastructure failure
switch {
case dec.Bypassed:
    // mode DISABLED: behave exactly as before billing existed, including
    // calling the existing usagelimitguard helper as the handler does today.
case dec.LimitExceeded():
    return usagelimitguard.WriteLimitExceeded(c, dec.Limit.Err)   // 429
case !dec.Proceed:
    return writeBillingRefusal(c, dec.Refusal)                    // 402/403/422/503
}
```

```text
plan := billingadmission.ProviderPlan{ProviderKey: p.Key, ProviderModel: &m}
err = coordinator.Dispatch(ctx, dec, plan,
    func(ctx context.Context, key billingadmission.ProviderRequestKey) (ProviderContact, error) {
        resp, err := provider.Call(ctx, req, provider.WithIdempotencyKey(key.Key))
        return ProviderContact{ProviderKey: p.Key, RequestID: resp.RequestID, ...}, err
    })
```

A FALLBACK to a second provider is the same call with plan.Fallback set. It must be set: the default is "this is a retry of the interaction already recorded", which resumes the committed request key rather than minting a new one.

Four rules the seam enforces so a handler cannot get them wrong:

1. DISPATCHING is committed BEFORE the outbound call is issued (AT-7). The transaction buys nothing except the ability to distinguish NEVER CONTACTED from UNKNOWN, which is exactly why it cannot be skipped or deferred.
2. A failure after the call was issued STRANDS; it never cancels (AT-8). There is no path from DISPATCHING to CANCELLED in v1, because a client-side error cannot prove no byte reached the provider.
3. A retry presents the SAME provider request key, and a fallback a new one. The key is what stops a provider that honours request idempotency from billing one generation twice, so which of the two a call is cannot be left to inference — hence the explicit flag.
4. Neither call may run inside the caller's own transaction. Inside one nothing above is durable when the provider is contacted (AT-31), and the refusal is ErrAmbientTransaction.

Settlement is NOT part of this seam. billingsettle owns it, and it is deliberately not expressible here: AT-17 makes settlement one transaction that writes the resolution, the token_usage row, the limit finalize and the outbox envelope together, and a handler-facing helper that wrote only some of those would be the partial settlement AT-17 forbids.

### `DispatchFunc`

DispatchFunc issues the outbound provider call and reports what the provider said. A non-nil error means the call failed or its outcome is unknown — the two are indistinguishable from here, which is the whole reason AT-8 exists.

The RequestKey it receives is minted and COMMITTED by core before the call, for the same reason charge_event_id is minted before Authorize (AZ-6): a lost response has to leave core holding the key it needs to ask again. A caller whose provider honours request idempotency MUST pass it through, so a crash-retry cannot be billed twice by the provider.

### `ProviderRequestKey`

ProviderRequestKey identifies one provider interaction, durably, before it happens.

### `ProviderRequestKey.Key`

Key is the core-minted idempotency value to present to the provider.

### `ProviderRequestKey.ChildSeq`

ChildSeq is the provider child this call belongs to, so the caller can annotate the right row afterwards.

### `ProviderPlan`

ProviderPlan is what core knows about the provider it is about to call, before it calls it. It is the input to the child record that must exist first.

### `ProviderPlan.PricingVersion`

PricingVersion is the CHILD's own (AT-13). Empty inherits the attempt's; a fallback to a differently-priced provider must set its own, or it would be rated against a catalog that never applied to it.

### `ProviderPlan.Fallback`

Fallback declares that this call is a NEW provider interaction following one that has already resolved (AT-13), rather than a retry of one.

IT HAS TO BE EXPLICIT, because the two are indistinguishable from the inside and they must not be treated alike. A retry — a crash-retry, a handler retry loop, a duplicated Dispatch — has to present the SAME provider request key, or a provider that honours request idempotency bills the generation twice. A fallback has to present a NEW one, because it is genuinely a second interaction and two rows sharing a key would be one interaction recorded twice (which a settlement summing the children would double-count).

Defaulting to "retry" is the safe half of the choice: minting a fresh key when one interaction is already outstanding is the only one of the two mistakes that costs the customer money. So the flag turns duplication ON, with an explicit declaration, and the coordinator refuses it while a previous interaction is unresolved.

### `Coordinator.Dispatch`

Dispatch runs saga steps S5 through S7 around the caller's provider call.

It exists so the ordering cannot be got wrong by accident. A handler that called the provider first and recorded DISPATCHING afterwards would compile and pass every functional test, and would leak money only under crashes.

- `if err := c.refuseAmbientTransaction(ctx, "Dispatch",`: AT-7, and it is AT-31's argument one state later.

  The Admit-side rejection is not enough on its own: a handler can perfectly well admit outside a transaction and then open one around the provider call (a handler that writes its own request log, say). Inside an ambient transaction the unit of work below reuses it flatly, so DISPATCHING and the child are NOT durable when the outbound call goes out. An outer rollback then restores durable ADMITTED after the provider was served — and from the row alone non-contact looks structural, so the reaper is entitled to cancel a hold for a request that was answered. That is the exact leak DISPATCHING costs a transaction to prevent, arriving through the transaction itself.

  The check is BEFORE the Bypassed branch on purpose. Mode DISABLED writes no bookkeeping, so the rejection buys nothing there — but a guard that only exists once billing is switched on is a guard nobody has run, and the whole point of minting a request key in both modes is that the two paths stay identical.
- `_, err := fn(ctx, ProviderRequestKey{Key: c.ids.NewUUID(), ChildSeq: -1})`: Mode DISABLED. No attempt exists, so there is no bookkeeping to do and no state to leave inconsistent. The request key is still minted so the caller's provider-idempotency plumbing is identical in both modes — a code path that only exists when billing is on is one nobody has run.
- `key, err := c.OpenProviderCall(ctx, a, plan)`: S5. DISPATCHING plus the provider CHILD, in one transaction, before the call.

  The child is committed here rather than after the provider replies, and that is AT-7's own argument applied one level down: a crash between the call and a later child write leaves core knowing the attempt was dispatched and holding no record of WHICH provider was contacted or under what request identity — so the finalizer has an attempt it must resolve and no handle to query.

  If this fails the provider has NOT been contacted, so the attempt is still compensable, and compensating is right: proceeding without the durable record is precisely the leak AT-7 exists to prevent.
- `if errors.Is(err, ErrAlreadyDispatching) ||`: NONE of these refusals may be answered by compensating. Every one of them means a provider interaction is in flight or has already happened — another caller won DISPATCHING, an unresolved child belongs to somebody else, the interaction already resolved, or the attempt has moved past the point where a call is lawful. Cancelling the hold in any of those cases releases money for a request the provider is serving or has served, which is exactly the revenue loss these refusals exist to prevent.

  ErrCompensationClaimed is in the list for a different reason and it is the one that would otherwise cost money twice over: a claim means another worker owns this attempt's compensation and may already have released its hold, so the dispatcher's job is to stand down. Compensating instead would have it issue irreversible money operations on an attempt it does not own, duplicating work the claim-holder is in the middle of.
- `if errors.Is(err, ErrBreakerRefusedProvider) {`: ErrBreakerRefusedProvider is RETURNED, not compensated here, and the reasoning went round twice.

  An earlier version compensated it, on the argument that the breaker refused before anything was issued so the hold is for a request that will never run. Two things are wrong with doing it HERE:

  1. DOUBLE COMPENSATION. Every producer now discharges its own reservation in a deferred lattice and calls AbandonBeforeDispatch when the provider was not reached. Compensating inside Dispatch cancels dec.Limit as well, so the reservation is cancelled twice and the attempt compensated twice.
  2. IT IS NOT TRUE FOR A FALLBACK. The sentinel proves the FALLBACK was not contacted; it says nothing about the primary, which by definition already ran. Compensating the attempt there would release a hold for a request a provider had already served — the AT-8 leak, arriving through a well-intentioned cleanup.

  So compensation stays with the producer, which is the only layer that knows whether ANY provider was reached — and AbandonBeforeDispatch refuses past the dispatch boundary anyway, so the fallback case is safe by construction.
- `c.compensate(ctx, a, dec.Limit, fmt.Sprintf("could not open the provider call: %v", err))`: A genuine write failure. The provider has NOT been contacted, so the attempt is still compensable — and compensating is right, because proceeding without the durable record is the leak AT-7 exists to prevent.
- `persistCtx, cancelPersist := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)`: Persist terminal evidence independently of client delivery. The provider may have completed while the client disconnected; losing this write would strand a known outcome as UNCERTAIN until reconciliation.
- `if failErr := c.CloseProviderCallFailed(persistCtx, a, key, callErr); failErr != nil {`: AT-8: no cancellation path exists past DISPATCHING. The hold stays and the outcome becomes a question for evidence. The child is marked FAILED rather than deleted — AT-14 makes a failed provider's cost platform loss, so the record is evidence.
- `if strandErr := c.StrandAfterDispatch(persistCtx, a, fmt.Sprintf("could not record PROVIDER_ACCEPTED: %v", ...`: Crash point K15: the provider succeeded and core could not persist the fact. Stranding is the honest record — the finalizer re-derives from the child that was committed BEFORE the call, and the hold must not be released in the meantime.

### `AttemptOf`

AttemptOf returns the attempt a decision admitted, or nil when billing is DISABLED. The settlement call site uses it so a handler never has to reach into Decision and reason about which fields are populated together.

## coordinator.go

### `Config`

Config holds the coordinator's timing and versioning knobs.

### `Config.Currency`

Currency of every amount on the wire. One currency in v1; the field exists so the value is stated on the attempt rather than assumed by two sides.

### `Config.SettlementPolicyVersion`

SettlementPolicyVersion is frozen on the attempt at admission (AT-40). Changing the billability matrix MUST NOT retroactively re-rate an attempt admitted under an earlier version, which is only possible if the version travels with the attempt.

### `Config.MaxRequestDuration`

MaxRequestDuration is the ENFORCED maximum a generation may take. stale_after is derived from it plus ClockSkewAllowance and MUST NOT be shorter (AT-9): a short sweep timer turns slow generations into UNCERTAIN rows and floods the operator queue with work that was never wrong.

### `Config.EvidenceWindow`

EvidenceWindow bounds the single-resolution window of AT-34, measured from the transition into DISPATCHING. At its expiry with no evidence, the platform deliberately eats an unknown (audited RELEASE, EXPOSURE_ONLY) rather than hold a customer's credit indefinitely (AT-36).

### `Config.CompensationBackoffBase`

CompensationBackoffBase and CompensationBackoffMax govern the reaper's retry schedule. The backoff is stored on the row, not held in a worker, so a restart cannot forget it.

### `Config.ProviderCallResumeAfter`

ProviderCallResumeAfter is how long a caller OWNS an unresolved provider call before another retrier may take it over. It is written onto the child as a lease, and a takeover is a conditional update on that lease — a reader that compares the child's age and then acts leaves the window where two retriers both call the provider.

It exists because "a retry of a dead caller's call" and "a duplicate of a live caller's call" are indistinguishable from the row, and they need opposite answers: the retry MUST present the committed request key (or the provider bills the generation twice), while the duplicate must not be issued at all (two concurrent calls are two real generations at any provider that does not honour request idempotency, and the customer is charged for one).

Elapsed time is the only discriminator, exactly as it is for the reaper's compensation claim, so the default is the same AT-9 bound: no caller can legitimately still be waiting on a call older than the enforced maximum request duration plus the clock-skew allowance.

### `Config.CompensationOwnerID`

CompensationOwnerID names this process in every claim it takes — the compensation claim on an attempt and the lease on an unresolved provider call — so a stuck one can be traced to a process rather than merely observed. One field because it is one process identity; a second knob naming the same process would only allow them to disagree.

### `Config.CompensationClaimLease`

CompensationClaimLease is how long a claim taken by the synchronous compensation path is exclusive.

### `Config.StatusLeaseMaxLifetime`

StatusLeaseMaxLifetime is the AZ-35 bound a status lease is checked against: a lease may not outlive the activation cache's own entry, or it would reintroduce the stale-SHADOW hazard two-phase activation closes.

It is checked rather than assumed because the lease is issued by the peer: billing could hand out a 24-hour lease and core would have no other reason to notice.

### `Config.MaxInFlightPerSubject`

MaxInFlightPerSubject caps how many CREDIT_AUTHORIZED attempts one subject may hold un-settled at once, so the aggregate loss is bounded per subject.

It is a bound on CONCURRENT EXPOSURE, not a rate limit: a subject with a thousand simultaneous holds has a thousand ceilings' worth of the platform's risk outstanding, and if any of them settle over their ceiling the loss is multiplied by that number. Zero disables the cap.

### `Config.MaxExposurePerSubject`

MaxExposurePerSubject caps the SUM of authorized_amount over one subject's un-settled attempts. Zero disables the cap.

Both caps exist because they bound different shapes of the same risk: many cheap requests and one enormous one are both ways to hold more of the platform's exposure than an operator intended.

### `Config.withDefaults`

- `c.ProviderCallResumeAfter = c.MaxRequestDuration + c.ClockSkewAllowance`: The AT-9 bound: past it, no caller can still be waiting on the call.
- `c.StatusLeaseMaxLifetime = 60 * time.Second`: The same order of magnitude as the activation cache's default lease, per AZ-35: a status lease that outlived the activation entry would be the longer-lived of the two facts, which is the wrong way round.

### `DefaultSettlementPolicyVersion`

DefaultSettlementPolicyVersion is the initial billability-matrix version. It is a constant rather than a computed value because AT-40 requires an attempt to keep the version it was admitted under forever, and a version derived from the code's own state would change under a deploy.

### `ErrAmbientTransaction`

ErrAmbientTransaction means an entry point that performs an IRREVERSIBLE EXTERNAL ACTION was called inside somebody else's transaction.

It is a sentinel rather than a formatted error because it is the one refusal a caller must be able to recognise mechanically. AT-31 forbids holding a unit of work across the billing call, and the reason is not connection-pool hygiene: the unit of work reuses an ambient transaction FLATLY — no savepoint — so nothing the coordinator "commits" inside one is actually durable when it returns. The commit belongs to the outer owner, and every guarantee in this package is stated in terms of what is durable BEFORE an external call:

- Admit: the attempt row must be committed before the Authorize, or an outer rollback leaves billing holding an ACTIVE hold for a row that never existed — no durable charge_event_id, no row for the reaper to find, and a customer's credit orphaned with nothing on either side able to release it.
- Dispatch / OpenProviderCall: DISPATCHING and the provider child must be committed before the outbound call (AT-7). Inside an ambient transaction they are not, so an outer rollback restores durable ADMITTED — after the provider was served — and the reaper is then entitled to cancel the hold, because from the row alone non-contact looks structural.
- the compensation paths: the claim must be committed before any external Cancel, which is the whole point of the claim (see compensateErr).

A savepoint would not fix any of it. Releasing a savepoint still does not commit, so the external call would still race an outer rollback.

### `Coordinator.refuseAmbientTransaction`

refuseAmbientTransaction is the AT-31 gate, ENFORCED rather than documented.

`consequence` names what the specific caller would leave behind, because the generic sentinel cannot: the error a developer reads has to say which durable write would have gone missing.

### `Coordinator`

Coordinator runs the ADR-0002 §7 saga.

### `Deps`

Deps is the coordinator's dependency set.

It is a struct rather than thirteen positional parameters because the positional form had already reached ten in C0 and every C1 addition made a silent mis-ordering more likely — two `interface` parameters of different types are caught by the compiler, but Clock and IDSource were the only distinct pair left and the next same-shaped addition would not be.

The optional members are optional for a stated reason, not for convenience:

- Status nil means FREE_STATUS_APPROVED cannot be justified, and every free admission in an enforcing mode is refused 503 (AT-5). That is the honest behaviour for a peer with no status surface, and it is what C0 shipped.
- Breaker nil means the AZ-29 admission check is skipped. See billingbreaker.Breaker.Tripped for why the absence of a breaker must not refuse everything.
- Exposure nil means the per-subject caps are not evaluated. The caps bound platform risk; a missing reader is an availability problem, not a licence to refuse traffic.

### `Deps.Status`

Status is the ADR-0001 §10 status-lease source. Optional.

### `Deps.Breaker`

Breaker is the AZ-29 overage circuit breaker. Optional.

### `Deps.Exposure`

Exposure reads a subject's outstanding authorized exposure. Optional.

### `NewCoordinator`

NewCoordinator wires the saga. Every dependency is an interface so the crash-and-reorder matrix can drive it without a database, a provider or a billing service.

### `Coordinator.MintExecutionID`

MintExecutionID mints the A0 EX-1 canonical generation id.

IT IS THE ONLY MINTER, and that is the point of exposing it. Before C1 the four inference handlers each minted their own `arc_…` request id for the usage row while the coordinator minted execution_id for the attempt — two server-side identities for one generation, with the money half keyed on one and the metering half on the other. EX-3 makes execution_id the join between them, which is only true if there is one value; so the handlers now take theirs from here, including when billing is DISABLED and no attempt row exists.

The DISABLED case is the reason this is exported rather than internal. Migration the schema kept a uniqueness guard on the proxy request_id namespace precisely because execution_id was not yet populated; C1 drops that guard, and it is only safe to drop if EVERY inference row carries an execution_id — including the rows of a deployment that has never enabled billing.

### `AdmitRequest`

AdmitRequest is what a handler knows at admission time.

### `AdmitRequest.BillingSubjectID`

BillingSubjectID is the A0 BS-1 subject, already translated from the numeric org id. The translation happens exactly once, here at the boundary (BS-3), and the result is immutable on the attempt.

### `AdmitRequest.CredentialID`

CredentialID is the inference-capable principal (A0 PB-7).

### `AdmitRequest.ClientRequestID`

ClientRequestID is optional, non-unique correlation (A0 EX-5).

### `AdmitRequest.Classification`

Classification is the CI-enforced route classification. It is passed in rather than looked up here so a handler cannot accidentally admit under a producer that is not its own.

### `AdmitRequest.MaxAmount`

MaxAmount is the bounded ceiling for this request (AZ-27). It is a RISK BOUND, not an estimate of the price and not a default invoice.

### `AdmitRequest.CostIsBoundable`

CostIsBoundable is false when the request shape cannot be bounded and cannot be clamped by injecting max_tokens or unit caps. It is refused 422 before any hold and before any provider contact (AZ-27).

### `AdmitRequest.UnboundableIsTransient`

UnboundableIsTransient says the cost could not be bounded because something was UNREADABLE rather than because the request cannot be priced.

The two need different codes and the difference is not cosmetic: an unpriced model is AZ-27's 422 and no retry will change it, while a price catalog that could not be read is a retryable 503 — and telling a caller their request shape is invalid because a database was briefly unavailable sends them to fix a body that was never wrong.

### `AdmitRequest.UnboundableReason`

UnboundableReason is what to tell the caller when CostIsBoundable is false.

It travels with the flag because the 422 detail IS returned to the client for this code — it is a statement about the caller's request shape (an unpriced model, an unbounded output length, a price unit the request cannot bound), and an unactionable 422 is a support ticket. The coordinator cannot compute it: the reason lives in whatever priced the request.

### `AdmitRequest.PricingVersion`

PricingVersion is the catalog version the ceiling was computed at. It is part of the Authorize semantic core (AZ-6 table) and it is frozen on the attempt, because a settlement rated at a different version is a different financial statement.

### `AdmitRequest.Limit`

Limit carries through what the existing usage-limit reservation needs.

### `AdmitRequest.FreeModel`

FreeModel marks a request eligible for FREE_STATUS_APPROVED admission. It is only honoured when a status lease can be validated (AT-5): an unknown or expired status is 503, never an optimistic free admission.

### `AdmitRequest.ProviderKey`

ProviderKey names the provider the route plan will contact FIRST. It is the second component of the AZ-29 breaker triple, so admission can refuse a pricing version that has already been invalidated on this provider.

It is required for a CREDIT_AUTHORIZED admission and the reason is the breaker rather than bookkeeping: a key missing its provider is not a wildcard, and admitting without one means the breaker check silently passes for every request (see billingbreaker.ErrIncompleteKey). A fallback to a second provider is checked again at OpenProviderCall, because that is the first moment its identity is known.

### `Decision`

Decision is the coordinator's answer.

### `Decision.Proceed`

Proceed says the caller may contact the provider — through Dispatch, or after OpenProviderCall has returned. Neither is optional (AT-7): the provider may only be called once DISPATCHING and the provider child are durable.

### `Decision.Bypassed`

Bypassed is true only when the org's activation mode is DISABLED. No attempt row was written, no peer was contacted, and the caller must behave exactly as it did before billing existed. It is a separate field from Proceed so a handler cannot confuse "billing said yes" with "billing is not switched on".

### `Decision.Attempt`

Attempt is the durable attempt row. Nil when Bypassed.

### `Decision.Refusal`

Refusal is set when Proceed is false and the refusal is a billing decision.

### `Decision.Limit`

Limit is the usage-limit outcome, passed back so the handler keeps rendering the existing 429 envelope from the existing typed error rather than a second one.

### `Decision.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id, populated on EVERY decision that lets the caller proceed — including the Bypassed one, where no attempt row exists.

It is on the decision rather than only on the attempt because it is the USAGE key (EX-3), and usage is recorded in both modes. A field that were only populated when billing is on would leave the DISABLED deployment's rows with no uniqueness guard at all, which is exactly the double-count migration the schema documents.

### `Decision.UsageExecutionID`

UsageExecutionID hands the execution id to a usage row, or nil when the decision never granted one (a refusal).

It returns \*uuid.UUID rather than \*string because the column is `uuid` and usagetracking.UsageEvent is typed to match: rendering it to text here only to have the driver parse it back was a conversion that could fail in the middle of recording a charge, on a value this process minted itself.

### `Decision.LimitExceeded`

LimitExceeded reports whether the refusal came from usage limits rather than from billing. The two produce different HTTP shapes (429 with rate-limit headers versus the billing envelope), so the caller must be able to tell them apart without inspecting an error string.

### `Coordinator.Admit`

Admit runs saga steps S1 through S4: resolve activation, classify, open the attempt with its usage-limit reservation in one transaction, obtain the credit authorization outside that transaction, and freeze the ceiling.

On any failure after the attempt row exists, Admit compensates before returning: it cancels the authorization (idempotently, tombstoning if none was ever created) and the reservation, then marks the attempt CANCELLED. If a compensation step fails, the attempt is deliberately LEFT non-terminal for the reaper — CANCELLED asserts "compensated", so writing it while a hold may still be live would be a false statement that stops anyone looking again.

- `if err := c.refuseAmbientTransaction(ctx, "Admit",`: AT-31, ENFORCED rather than documented, and the consequence here is the worst outcome in the whole saga — worse than every crash point the lattice covers, each of which leaves either a row or no hold.
- `if coded := codedRefusal(err); coded != nil {`: AZ-31: activation state unknown is 503, never 402. It is not a statement about the customer's balance.

  A §9 code the source preserved is honoured here as well as on the status path, and it matters MORE here: in the standard wiring the activation and status reads are the same endpoint, so a `principal_provisioning` answer fails activation resolution first and never reaches freeAdmission's extraction. Without this the code was flattened for every request.
- `return Decision{Refusal: refusalFor(CodeBillingUnavailable,`: Plan r4-1: past valid_until a replica MUST verify synchronously or fail closed. Serving on an expired cache entry is exactly how a partitioned replica keeps treating stale SHADOW as authoritative after a cutover.
- `return Decision{Proceed: true, Bypassed: true, ExecutionID: c.ids.NewUUID()}, nil`: Nothing is written and nothing is contacted. This is the branch that makes the whole of C0 inert until an operator enrols an org.

  The execution id is still minted, for the reason MintExecutionID states: it is the usage key in both modes, and a value that only existed when billing was on would leave every unbilled deployment's usage rows with no uniqueness guard.
- `if kind == billingcontract.AdmissionCreditAuthorized {`: AZ-27, and it happens HERE: before the row, before the reservation, before any hold. An unboundable request that got as far as a hold would have reserved an amount nobody could justify.
- `return Decision{Refusal: refusalFor(CodeBillingUnavailable, reason)}, nil`: Not 422: the caller's request shape is fine and no change to it would help. This is a server-side read failure, so it is retryable.
- `if !req.MaxAmount.IsPositive() {`: A ceiling that is not a usable bound is refused HERE, with the reason, rather than sent and then rejected on the way back.

  A zero ceiling passes AZ-27's "bounded" test on a technicality and bounds nothing: the attempt could never lawfully capture anything, so whatever the provider costs would become platform loss — and since the grant must EQUAL the request, sending it would produce a 503 whose reason named the grant rather than the request that was wrong. AT-28h states the same rule from the other end of the lifecycle.

  A ceiling carrying more precision than the canonical scale would be rounded on the wire, so the figure core froze and the figure billing reserved would differ in the last digits of a value every settlement is validated against.
- `return Decision{Limit: limit}, nil`: The reservation was refused, so the transaction rolled back and no attempt exists. Nothing to compensate.
- `if err := c.admitWithoutHold(ctx, attempt); err != nil {`: SHADOW and FREE_STATUS_APPROVED need no hold, so admission is complete once the row is durable. They will settle as observations and are never debited, not even later (AT-4).
- `res, err := c.billing.Authorize(ctx, AuthorizeRequest{`: S3. No transaction is held across this call (AT-31).
- `c.compensate(ctx, attempt, limit, fmt.Sprintf("authorize failed: %v", err))`: Crash point K2: the Authorize was sent and the outcome is unknown. The hold MAY exist, so the compensation is an unconditional Cancel — which tombstones when no row was ever created (AZ-7) and releases when one was. That totality is why one call covers both possibilities.
- `c.compensate(ctx, attempt, limit, "authorization refused")`: Crash point K12/K13: a refusal is a decision, not a failure. Compensate and pass the differentiated code through unchanged.
- `granted := res.AuthorizedAmount`: S4. Freeze the ceiling that every settlement is validated against.
- `c.compensate(ctx, attempt, limit, fmt.Sprintf("admitted-state write failed: %v", err))`: The hold exists but the row does not know it. Compensate: the Cancel is what stops an orphaned hold, and it is safe because we have not reached DISPATCHING (non-contact is structurally proven — crash point K3).

### `Coordinator.validateGrantedCeiling`

validateGrantedCeiling checks everything that has to be true of a hold before the attempt freezes it, and returns a problem a refusal detail can carry.

EVERY CHECK HERE IS ONE THAT COSTS MONEY IF IT IS SKIPPED, and the review that found this had only the numeric-equality one:

- CURRENCY. An amount without its currency is not a money value. A hold denominated in something other than the attempt's currency does not bound this request at all, and every later comparison against it — AT-20's settlement validation, AT-28d's cap — becomes arithmetic between two different units. An ABSENT currency is the same failure: it cannot be checked, so it cannot be relied on.
- SIGN. The ceiling is the exposure bound, so a zero or negative one bounds nothing. AT-28h makes the point at the other end of the lifecycle: an EXPOSURE_ONLY release requires authorized_amount to be positive, because a zero ceiling cannot bound a loss. An attempt frozen at zero can never lawfully capture anything, so proceeding would guarantee that whatever the provider costs becomes platform loss.
- CANONICAL SCALE. ADR-0001 §6 compares a retry against the stored operation field by field as STRINGS, so a ceiling carrying more precision than the numeric(24,12) both sides store is a value that will not survive the round trip: it is silently rounded somewhere, and the two sides then disagree about a figure every settlement is validated against.
- EXACT REQUESTED AMOUNT. ADR-0001 defines no partial authorization, and both directions cost money. granted \< requested leaves a ceiling that no longer covers the route plan, so AT-28d caps the charge and books the excess as platform loss on every such request. granted > requested reserves more of the customer's credit than the request could ever consume and inflates the AT-36 exposure bound. Either way the safe answer is to compensate and 503, never to dispatch against a ceiling nobody agreed on.

### `Coordinator.admissionKind`

admissionKind maps activation state and request shape onto the orthogonal admission kind (AT-1), or refuses. It is the admission truth table, read row by row.

- `return billingcontract.AdmissionShadow, nil`: Plan §4.7 row 1: allowed, not charged, for paid and free models alike. SHADOW writes observation attempts and is never debited, not even later (AT-4).

  The free column is NOT routed through the status lease here, and that is the row read literally: an unenrolled org's free traffic was never conditional on a balance, so making it conditional on a lease would refuse requests that the pre-billing system served — and refuse them for a wallet that may not exist.
- `if !req.FreeModel {`: Plan §4.7: the rollback state grants no NEW paid admission and lets already-authorized attempts drain. It answers 503 rather than 402 because the customer's balance is not the reason.
- `return "", refusalFor(CodeBillingUnavailable,`: A mode this build does not know is fail-closed. Guessing would mean choosing between un-billing an enforced org and 503-ing an unenrolled one, and neither is a choice a default is entitled to make.

### `Coordinator.refuseTrippedBreaker`

refuseTrippedBreaker is the admission half of AZ-29.

It runs BEFORE the attempt row and before any hold, and that ordering is the whole value: refusing after the row exists would mean opening and compensating an attempt on every request through a tripped route, which turns a pricing defect into a write-amplified one.

The refusal code is `billing_unavailable` (503 + Retry-After) rather than 422 or 402, and each of the alternatives is wrong for a stated reason. It is not 402: the customer's balance has nothing to do with it, and AZ-31 forbids conflating the two. It is not 422 either, even though the request cannot currently be priced safely — 422 in AZ-27 describes a request SHAPE the client could fix, and a client cannot fix a mispriced catalog; answering "your request is invalid" would send them to change a body that was never the problem. 503 with Retry-After says what is true: this is a server-side condition, it is being worked on, and the request is worth retrying later.

- `return refusalFor(CodeBillingUnavailable,`: A breaker key with no provider is not a wildcard. Admitting here would make the check silently pass forever, which is the failure mode AZ-29 exists to prevent — so the honest answer is to refuse the admission that cannot be checked.
- `c.log.Error().Err(err).`: UNKNOWN state fails closed, like every other unknown here. Admitting on an unread breaker is admitting against a pricing version that may already be invalidated, which is the bleed AZ-29 exists to stop.

### `Coordinator.refuseOverExposure`

refuseOverExposure enforces the per-subject caps.

Both caps answer 503 + Retry-After for the same reason the breaker does: the condition is the platform's, not the customer's, and it clears by itself as the subject's in-flight attempts settle. A 402 here would tell a fully funded customer to buy credits because they were sending requests quickly, and a 429 would be indistinguishable in every client from the usage-limit envelope, which carries rate-limit headers this condition has no values for.

- `c.log.Error().Err(err).`: A CONFIGURED cap that cannot be evaluated fails closed.

  An earlier version admitted here, reasoning that the caps bound platform risk rather than protecting a customer so a read failure should not become an outage. That is the wrong trade for a cap an operator explicitly set: the whole value of a bound is that it holds, and a bound that silently lifts itself whenever the query is slow is not a bound. It also disagreed with every other unknown in this file, all of which refuse.

  The cap being UNSET is a different thing entirely and is handled above: no cap means nothing to evaluate, and this branch is unreachable.
- `if maxCount > 0 && snap.Count >= int64(maxCount) {`: THE READ IS NOT ATOMIC WITH THE ADMISSION, and the overshoot that permits is bounded and documented rather than hidden.

  Two requests for one subject can both read a below-cap value and both be admitted, so the true bound is cap + (concurrent admissions in flight for that subject at that instant). Making it exact would need the count reserved inside the opening transaction under a per-subject lock — and the AMOUNT could not be made exact at all, because the authorized figure is not known until the Authorize returns, which AT-31 forbids holding a transaction across.

  That is an acceptable trade for what these caps ARE: a bound on how much of the platform's exposure one subject can hold at once, not a correctness invariant like the ledger equations. A brief overshoot proportional to one subject's concurrency is a different order of risk from an unbounded one, which is what no cap at all gives. Stated here so nobody later reads the check as exact and builds on it.

### `Coordinator.open`

open is saga step S1: the usage-limit reservation and the attempt row, in ONE transaction (AT-6). Both are pre-admission resting states and both compensate identically, so the only thing that matters is that they are durable together.

- `executionID := c.ids.NewUUID()`: The request's execution id. Settlement stamps the token_usage row with this same id, which is what EX-3 joins billing_attempts to token_usage on. A request billing does not track has no attempt, and its usage row gets an id from usagetracking.NewExecutionID instead.
- `id := c.ids.NewUUID()`: Minted HERE, in the opening transaction, and never by billing (AZ-6): a lost Authorize response has to leave core holding the key it needs to compensate with.
- `return errLimitRefused`: Roll the transaction back so no attempt row survives a refused reservation. An attempt with no reservation and no admission is a row the reaper would have to compensate for a request that never ran.
- `UsageUserID:         req.Limit.UserID,`: The analytics attribution, from the reservation request this admission was already given. It is stamped HERE rather than being asked of the producers because the settle transaction's usage row has to be writable from the attempt alone — the finalizer settles requests whose handler is gone.
- `return nil, limit, fmt.Errorf("billingadmission: open attempt: %w", err)`: Crash point K0: the opening transaction never committed, so there is no row and no hold. Nothing to compensate.

### `errLimitRefused`

errLimitRefused rolls the opening transaction back without being reported as a failure. It never escapes this package.

### `Coordinator.admitWithoutHold`

admitWithoutHold moves a SHADOW or FREE attempt to ADMITTED. There is no ceiling to freeze: authorized_amount stays NULL, which is what the AT-3 table CHECK requires and what makes a shadow observation's authorized_amount zero at settlement (AT-28d).

### `ErrAlreadyDispatching`

MarkDispatching is the STATE MOVE of saga step S5 on its own, and it MUST be called, and MUST return, before the outbound provider call is issued (AT-7).

This transaction buys nothing except the ability to distinguish NEVER CONTACTED from UNKNOWN, and that is precisely why it is non-negotiable. Issuing the call first and recording afterwards makes every crash in that window indistinguishable from a pre-contact crash, and therefore releasable — which is the money leak this state exists to prevent.

PREFER OpenProviderCall, which commits this move AND the provider child in one transaction. This method moves the attempt without recording which provider is about to be contacted, so a crash after it leaves the finalizer an attempt it must resolve and no handle to query with (AT-26). A caller that uses it must open its own provider call afterwards, and no other caller may: an attempt at DISPATCHING with no child belongs to whoever applied the move, and OpenProviderCall tells everyone else so. ErrAlreadyDispatching means another caller already committed the DISPATCHING transition for this attempt.

It is an ERROR rather than a success, and that is the whole point. Everywhere else in the saga an already-at-target transition is idempotent success — a crashed step re-running finds its work done and continues. DISPATCHING is the one exception, because the action it authorises is not idempotent: it is the outbound provider call. Two callers both told "already dispatching, carry on" both issue that call, and one authorization then covers two provider interactions the customer is charged for once.

### `Coordinator.MarkDispatching`

- `staleAfter := now.Add(c.cfg.MaxRequestDuration + c.cfg.ClockSkewAllowance)`: AT-9: derived from the enforced maximum request duration plus a clock-skew allowance, never shorter.
- `evidenceUntil := now.Add(c.cfg.EvidenceWindow)`: AT-34: the evidence window is measured from the transition INTO DISPATCHING, which is this moment.
- `RequireNoCompensationClaim: true,`: RequireNoCompensationClaim: a reaper that has claimed this attempt may already have cancelled its authorization, so dispatching now would send a request to the provider with no hold behind it.
- `if outcome != billingattempt.OutcomeApplied {`: The winner is the caller that APPLIED the transition. Anyone else — a retry, a concurrent handler, a duplicated Dispatch — must not proceed to the provider.

### `ProviderContact`

ProviderContact is what the provider told us when it accepted the request.

### `ProviderContact.RequestID`

RequestID is the provider's own identifier for the interaction. It may be empty when a provider does not issue one, in which case first-byte receipt is the evidence and the finalizer has only local inference to work from.

### `ProviderContact.PricingVersion`

PricingVersion is the child's own (AT-13). A fallback child priced at the parent's version would be rated against a catalog that never applied to it.

### `ErrProviderCallInFlight`

Provider-call refusals. Each one is a sentinel because the caller's response differs, and because NONE of them may be answered by compensating: every one of them means an interaction is in flight or has already happened, so releasing the hold would be the revenue loss they exist to prevent.

ErrProviderCallInFlight means this attempt already has an UNRESOLVED provider interaction, so a second one may not be opened alongside it.

### `ErrProviderCallResolved`

ErrProviderCallResolved means every interaction this attempt made has resolved, so a further call is a FALLBACK (AT-13) and must declare itself one.

### `ErrProviderCallNotOpenable`

ErrProviderCallNotOpenable means the attempt's durable state admits no provider call at all.

### `ErrBreakerRefusedProvider`

ErrBreakerRefusedProvider means the AZ-29 overage breaker refused THIS provider — either it is tripped for the triple, or its state could not be established.

It is its own sentinel because it is the one pre-contact refusal in OpenProviderCall that IS compensable. Every other refusal there means an interaction is in flight or has already happened, so releasing the hold would pay for work that was done; this one means nothing was contacted and nothing will be, so the customer's hold is for a request that will never run and should be released now rather than at the reaper's next sweep.

### `Coordinator.OpenProviderCall`

OpenProviderCall is saga step S5 done properly: it commits DISPATCHING AND the provider child record, in one transaction, BEFORE the outbound call.

Committing the child first is AT-7's own argument applied one level down. The child used to be written after the provider replied, which meant a crash in the window left core knowing the attempt was dispatched and holding no record of which provider was contacted or under what request identity — so the finalizer had something it must resolve and nothing to query with (AT-26).

A RETRY RESUMES THE EXISTING CHILD AND ITS KEY. This is the reason the method reads the durable state rather than the caller's copy.

The earlier version decided "is this the first call?" from the in-memory a.State, and minted a new child and a new key whenever that was not ADMITTED. Every retry therefore duplicated the interaction: a crash-retry from durable DISPATCHING, and a second Dispatch holding the attempt the first one already mutated, both called the provider with a NEW request key. The key exists so a provider that honours request idempotency cannot bill the generation twice (the AZ-6 argument applied to the provider), and minting a fresh one on retry throws away exactly that protection — while also recording two children for one interaction, which a settlement summing them would double-count.

So: an unresolved child IS the in-flight call, and a non-fallback caller resumes it. Appending a second child is a FALLBACK, which the plan must declare (ProviderPlan.Fallback) and which is refused while anything is unresolved. The database carries the same rule where no writer can route around it: a partial unique index permits at most one DISPATCHING child per attempt (migration the schema), so duplication is structurally impossible rather than merely unlikely.

THE DURABLE PARENT STATE IS CHECKED, not the caller's copy. Without it the method served UNCERTAIN, SETTLING and terminal attempts: AppendProvider locked the parent but never looked at it, so a handler holding a stale ADMITTED copy of a stranded attempt could open a fresh provider call against a hold the finalizer was resolving.

- `if err := c.refuseAmbientTransaction(ctx, "OpenProviderCall",`: AT-7 again, and this is the layer that actually owns the promise: the whole value of this method is that its two writes are DURABLE when it returns. Inside an ambient transaction they are not, and the caller — which issues the provider call the moment this returns — has no way to tell.
- `if c.breaker != nil && a.AdmissionKind == billingcontract.AdmissionCreditAuthorized {`: The AZ-29 breaker, checked again HERE and not only at admission.

  Admission checks the provider the route plan meant to contact first. A FALLBACK is a different provider, and its identity is not knowable until this call — so a route whose primary is fine and whose fallback is mispriced would pass admission and then bleed through the fallback, which is precisely the case the triple's provider component exists to distinguish.

  IT CARRIES ITS OWN SENTINEL rather than reusing ErrProviderCallNotOpenable, and that is a money fix rather than tidiness. Dispatch treats every refusal in that list as NON-compensable, correctly — each of them means a provider interaction is in flight or has already happened, so releasing the hold would pay for work that was done. This refusal is the opposite: NOTHING has been contacted, so the customer's hold is for a request that will never run, and leaving it for the reaper means it sits reserved for a sweep interval. A distinct sentinel lets Dispatch compensate exactly this one.
- `return fmt.Errorf("open provider call %s: cannot read the durable state: %w",`: Including ErrNotFound: an attempt row that is not there cannot authorise a provider call, and inventing a child for it would be a charge with no admission behind it.
- `default:`: The only states from which a provider interaction may be opened or resumed. UNCERTAIN and SETTLING are the finalizer's — it is resolving the hold from evidence, and a new call would add evidence it has already finished reading. The terminal states have a recorded outcome, and a provider call after one is a charge nothing accounts for.
- `a.State = durable.State`: The caller's copy is refreshed from the row it just read, so a resumed retry annotates against the real state rather than its stale one.
- `claimed, won, err := c.providers.ClaimStaleProviderCall(txCtx,`: A LIVE CALLER MAY STILL OWN THIS CALL, and only elapsed time can say.

  Resuming is right for a RETRY — the process that opened the call is gone, and the retry has to present the committed key or the provider bills the generation twice. It is wrong for a DUPLICATE, because two callers issuing the same request concurrently is two real generations at any provider that does not honour request idempotency, and the customer is charged for one. It is also what strands a healthy attempt: both callers then annotate the same child, RecordProviderOutcome requires it to still be DISPATCHING, so the loser's write matches zero rows and Dispatch strands an attempt whose provider answered.

  The two are indistinguishable from here, exactly as a crashed compensator is indistinguishable from a live admission, and the discriminator is the same one: elapsed time.

  BUT ELAPSED TIME HAS TO BE CHECKED BY THE WRITE, not by a reader. Comparing the child's age here and then returning its key is a read-then-act: two retriers arriving after the bound both compute "stale" and both proceed, and the schema's unique index cannot stop them because neither APPENDS anything. So the takeover is a conditional update on the child's lease — the same shape as the compensation claim — and the winner's refreshed lease is what the loser's predicate fails against.
- `Lease: c.cfg.ProviderCallResumeAfter,`: The same bound the first caller was given, so a takeover hands out neither shorter nor longer ownership than the original.
- `switch {`: The claim carries every condition, so the reason is worked out from the child already read rather than from a second query.
- `return fmt.Errorf("%w: the claim reported a win but returned no resumable child",`: The predicate requires a request key, so this cannot happen against a correct repository — and a nil dereference here would be a panic on the dispatch path rather than a refusal.
- `firstCall := durable.State == billingcontract.AttemptAdmitted`: Nothing is in flight, so this call would APPEND. Whether it may depends on whether the attempt has ever opened an interaction — which is a fact about the CHILDREN, not about the state: MarkDispatching moves the attempt without opening a call, so DISPATCHING alone does not mean one was ever issued.
- `return fmt.Errorf("%w: attempt %s is durably %s with no provider child; the caller "+`: The attempt was moved to DISPATCHING by a caller that has not opened its call yet. Appending here would let a SECOND caller issue the outbound request the winner is entitled to issue — the whole point of making DISPATCHING winner-only. There is no key to resume, so the honest answer is the same one MarkDispatching gives its losers.
- `if err := c.markDispatchingTx(txCtx, a); err != nil {`: Only the FIRST call moves the attempt, and only the caller that applies the move may proceed (see MarkDispatching).
- `requestKey := c.ids.NewUUID()`: Minted here rather than before the transaction, so a resumed retry mints nothing at all: an id source that advanced on the resume path would leave the impression that a second identity had been created.
- `startedAt := c.clock.Now()`: The opening caller's lease, written WITH the child. A lease added by a second statement would leave a window in which the call was takeable by anyone, which is the window the lease exists to close.
- `EvidenceKind: billingcontract.EvidenceUnspecified,`: No evidence statement: nothing has been observed yet. Claiming an evidence kind here would let a settlement rest on a figure nobody has (AT-28l), and the DISPATCHING child CHECK refuses a billable one.

### `leaseDescription`

leaseDescription renders a call lease for a refusal message. A nil lease is reported as such rather than as a zero time: "no lease was ever declared" and "the lease expired at the epoch" are different facts, and the first is the one that says a writer skipped the field.

### `unresolvedChild`

unresolvedChild returns the attempt's in-flight provider interaction, or nil.

At most one can exist — the schema makes that a partial unique index — so the first match is the answer rather than an arbitrary one.

### `Coordinator.markDispatchingTx`

markDispatchingTx is MarkDispatching's body, without its own transaction, so OpenProviderCall can commit it together with the child.

### `Coordinator.MarkProviderAccepted`

MarkProviderAccepted is saga step S7: the provider accepted, so its own request id (or first-byte evidence) is recorded on the child that was already committed, and the attempt advances.

It ANNOTATES rather than appends. The child exists from OpenProviderCall, which is what makes a crash between the call and this write recoverable.

- `if _, err := c.attempts.Apply(txCtx, billingattempt.Transition{`: Idempotent: a fallback's second acceptance finds the attempt already PROVIDER_ACCEPTED, which is fine — the value here is the child annotation.

### `Coordinator.CloseProviderCallFailed`

CloseProviderCallFailed marks a child FAILED after a call that never got an acceptance.

The row is kept, not deleted: AT-14 makes a failed provider's cost platform loss rather than nothing, so the record is the evidence of what the platform absorbed. It also leaves the finalizer able to tell "this provider was tried and failed" from "this provider was never tried".

### `maxOutcomeBytes`

maxOutcomeBytes bounds what goes into the child's outcome column, which is varchar(32) in the schema.

### `Coordinator.AbandonBeforeDispatch`

AbandonBeforeDispatch is the compensation a handler calls when it decides, AFTER admission, not to contact the provider — a local policy rejection, a model deny-list, a validation failure found late.

It is only legal before DISPATCHING. Past that point AT-8 leaves no path to CANCELLED at all, and the caller must use StrandAfterDispatch instead.

- `return fmt.Errorf("billingadmission: attempt %s is %s (terminal) and needs no "+`: A terminal attempt has already been compensated or settled. Cancelling again would, for a SETTLED one, try to release a hold whose resolution is already recorded.

### `Coordinator.StrandAfterDispatch`

StrandAfterDispatch is the post-dispatch compensation (crash points K4, K5, K15): the hold is deliberately RETAINED and the attempt becomes UNCERTAIN for the finalizer to resolve against evidence.

It never releases. A client-side connection error proves that THIS PROCESS saw no response; it does not prove that no byte reached the provider, and TLS-established-then-reset, balancer-accepted-then-dropped and read-timeout-after-write all look identical from here (AT-8).

- `if err := c.refuseAmbientTransaction(ctx, "StrandAfterDispatch",`: The Strand is an external call and the UNCERTAIN transition that carries its obligation is a local write. Inside an ambient transaction the alarm would be raised on the billing side and an outer rollback would then discard the local record of it — leaving a STRANDED hold that core's own row says nothing about.
- `if a.State.IsTerminal() {`: Terminal states are checked FIRST, and separately from the contact check.

  ProviderContactPossible() is true for SETTLED and CANCELLED — correctly, since both are past the dispatch boundary — so a contact check alone would let a settled attempt through. Stranding one would send a Strand for money that has already been resolved: harmless on the billing side (the protocol answers with the stored result) but it would raise an alarm on a closed record, and the local transition would then fail against the terminal-state trigger, turning a caller's real error into a confusing constraint violation.

  No caller can reach this today — Dispatch only strands a DISPATCHING attempt and the reaper's query excludes terminal rows — which is exactly why the guard belongs here rather than in each caller.
- `strandPending := false`: strandPending records whether billing acknowledged. It is committed WITH the UNCERTAIN transition, because a failure that is only logged is a failure that is forgotten: once the row is UNCERTAIN the reaper's recovery for it is "finalize", never "strand again", so billing would keep an ACTIVE authorization with none of the alarm AZ-1 requires and nothing would ever tell it otherwise.
- `strandPending = true`: The attempt still becomes UNCERTAIN: the alarm on the billing side is desirable but the local truth is what recovery reads, and leaving the row at DISPATCHING would hide it from the operator queue. The obligation travels with it so the reaper retries.
- `transition.CompensationNextAt = &next`: Schedule the retry on the same backoff the compensation uses.

### `Coordinator.RetryStrand`

RetryStrand re-sends a Strand that billing never acknowledged, and clears the obligation when it does.

It exists because the local UNCERTAIN transition and the billing-side alarm are two different facts, and the first succeeding does not make the second true. An UNCERTAIN attempt whose Strand never landed is a hold billing still believes is ordinary ACTIVE — no alarm, no operator queue entry, nothing to distinguish it from a healthy reservation.

- `if err := c.attempts.DischargeStrandObligation(ctx, a.ExecutionID); err != nil {`: Terminal, or never credit-authorized: there is nothing to alarm about, so discharge the obligation rather than retry it forever.

### `Coordinator.compensate`

compensate is the pre-dispatch compensation, logging rather than returning the error. Used on the Admit paths, where the caller's answer is already decided and a failed compensation must not replace the refusal the client needs.

### `Coordinator.compensateErr`

compensateErr performs the compensation lattice for a pre-dispatch attempt.

ORDER AND FAILURE HANDLING ARE THE POINT.

The billing Cancel goes first because it is the one that releases customer money, and it is unconditional for a CREDIT_AUTHORIZED attempt regardless of whether the Authorize is known to have landed: over an absent row it tombstones (AZ-7), over ACTIVE it releases, over a terminal row it returns the stored result. That totality is what makes crash point K2 — "sent, outcome unknown" — compensable with a single call.

CANCELLED is written ONLY if both compensations succeeded. CANCELLED asserts "compensated; no provider work is attributed" (AT-8), so writing it while a hold may still be live would be a false statement — and worse, a terminal one that stops the reaper looking again. On failure the row keeps its pre-admission state, records the reason, and gets a backoff.

THE ATTEMPT IS CLAIMED BEFORE ANYTHING EXTERNAL HAPPENS, and that claim is the serialisation point, not a bookkeeping nicety. Earlier only the reaper claimed, and every synchronous compensation path — a refused Authorize, a failed admitted-state write, AbandonBeforeDispatch — read the state and then called billing. So:

```text
compensator: reads ADMITTED
compensator: Cancel -> the customer's hold is RELEASED
dispatcher:  wins ADMITTED -> DISPATCHING
dispatcher:  calls the provider          <-- served with nothing reserved
compensator: CANCELLED matches zero rows and gives up
```

No ordering of the compensator's OWN steps fixes it: releasing last would write CANCELLED while the hold was live, which AT-8 makes a false terminal statement. The claim is what the two workers were missing, and because it is a conditional UPDATE on the same row as the dispatch transition, Postgres serialises them and exactly one wins. Claim first and the dispatcher is refused; dispatch first and the claim finds the state moved and takes the AT-8 branch below.

The claim also supplies the DURABLE STATE, which is load-bearing rather than defensive. The caller hands in an \*Attempt whose in-memory State can be STALE: Dispatch holds one that says ADMITTED and compensates when the DISPATCHING write fails, but the reason it failed may be that the row has already moved on. Cancelling on the strength of the stale copy would release a hold for a request that may have reached the provider — the exact money leak AT-8 removes the DISPATCHING->CANCELLED edge to prevent.

The concrete sequence that reaches it: a caller invokes Dispatch twice (a retry loop in a handler). The first call strands the attempt to UNCERTAIN; the second finds the transition refused, compensates against its stale ADMITTED copy, and releases a hold the finalizer is still supposed to resolve from evidence.

- `if err := c.refuseAmbientTransaction(ctx, "compensation",`: The claim below MUST be committed before the Cancel goes out, so an ambient transaction would defeat the one thing this function relies on. Checked here as well as at the public entry points because this is where the ordering promise actually lives.
- `return nil`: The opening transaction never committed (K0): no row, and therefore no charge_event_id was ever durable to authorize against. Nothing to do.
- `return fmt.Errorf("compensate %s: cannot claim the attempt or read its durable state: %w",`: Without the durable state there is no safe action: cancelling might release a served request's hold, and doing nothing might orphan one. The reaper retries from the row, so deferring is the answer.
- `return fmt.Errorf("compensate %s: the repository returned neither a claim nor a "+`: A repository that reports neither a claim, nor an error, nor a row has told us nothing, and nothing is not a state to compensate from. DEFER: without the durable state, cancelling might release a served request's hold and doing nothing might orphan one, so the only honest answer is to leave it for the reaper — the same answer an unreadable row gets.
- `a.State = durable.State`: The claim's predicate is exactly the pre-dispatch states, so a refusal means the row is not one of them.
- `return nil`: Already compensated or already settled. Either way there is nothing owed, and a second Cancel over a settled attempt would be a release against a recorded resolution.
- `return fmt.Errorf("billingadmission: attempt %s is durably at %s; AT-8 gives no "+`: AT-8: past DISPATCHING there is no cancellation path at all. The hold must be stranded and resolved from evidence, which is StrandAfterDispatch's job, not this one's. Reaching here having LOST the race to a dispatcher is the interleaving described above, answered correctly: nothing external was done.
- `return fmt.Errorf("billingadmission: attempt %s is durably at %s, which the "+`: Pre-dispatch and NOT claimed is not a state the predicate can produce, so the repository and this function disagree about what is claimable. Refusing is the only safe answer: proceeding would run the cancels without the claim that makes them safe, which is the whole defect this path exists to fix.
- `a.State = durable.State`: The claim is committed. From here on, decide from the DURABLE row — and no dispatcher can win this attempt any more, whatever happens below.
- `NonContactProof: fmt.Sprintf("attempt never left %s; the provider call was never issued", a.State),`: The proof is STRUCTURAL, not evidential: this attempt never reached DISPATCHING, so the outbound call was never issued (AT-8).

### `Coordinator.backoff`

backoff doubles from the base up to the cap. It is deterministic because the schedule is stored on the row: a worker computing a random delay would produce a next_attempt_at another worker cannot reason about.

## exposure.go

The C1 ports

Three seams the coordinator gained in C1. All three are interfaces here and implementations elsewhere (R1), and all three are optional — see Deps for the stated consequence of each absence.

### `BreakerKey`

BreakerKey is the AZ-29 (route, provider, pricing_version) triple, restated in the domain as plain strings.

It is NOT billingbreaker.Key, and the duplication is deliberate. The coordinator consults the breaker; it does not own it. Importing the breaker package here would put the durable-store port, the read cache and the ops surface on the coordinator's dependency graph so that it could ask one boolean question — and it would make the breaker package impossible to build on top of the coordinator later without an import cycle. Three strings is the whole question.

### `BreakerGate`

BreakerGate is the one question admission asks the overage breaker.

It has no Trip method on purpose. Tripping is a SETTLEMENT obligation (billingcontract.SettlementObligations.TripOverageBreaker, discharged in C2), and an admission-time interface that could also trip would let the hot path invalidate a pricing version — a decision that belongs to the code holding the rated amount, not to the code holding an estimate.

### `BreakerGate.Tripped`

Tripped reports whether ENFORCED admissions on this triple must fail closed.

The ERROR is not decoration: "not tripped" and "I could not find out" are different answers and only the first may admit. Every other unknown in this package fails closed — an unresolvable activation state, an unusable status lease, a grant that cannot be checked — because the thing being protected is a money decision, and AZ-29's "MUST fail closed until reviewed" cannot be honoured by a reader that treats "I don't know" as "no".

An UNCONFIGURED breaker answers (false, nil): with no store, no triple has ever been tripped, so there is nothing to fail closed about.

### `Exposure`

Exposure is a subject's outstanding, un-settled authorized risk.

### `Exposure.Count`

Count is how many CREDIT_AUTHORIZED attempts are non-terminal.

### `Exposure.Authorized`

Authorized is the SUM of their authorized_amount — the ceiling total, which is the platform's exposure rather than a receivable. It must never be read as revenue or as a loss (plan r4-6: an exposure bound is not a realized figure).

### `ExposureReader`

ExposureReader reads a subject's outstanding exposure.

It is derived from the attempt table rather than tracked in a counter, and that is the choice that makes it correct across restarts: a process-local counter forgets every hold it was holding when it died, and the reaper's whole reason for existing is that those holds outlive the process. A query over the durable rows cannot forget.

### `SubjectResolver`

SubjectResolver translates a verified numeric organization id into the A0 BS-1 billing subject id.

THE TRANSLATION HAPPENS EXACTLY ONCE, AT THE ADMISSION BOUNDARY (BS-3), and this port is where. BS-3 forbids a numeric org id in any financial row for a concrete reason: core has two independently-sequenced organization tables, so "org 42" is ambiguous, and an ambiguous key on a money row cannot be disambiguated afterwards.

It lives in the domain and is implemented over the organization store in infra, because the gate that needs it sits in handlers and handlers do not reach into infra.

### `SubjectResolver.BillingSubject`

BillingSubject returns the immutable subject id for an organization.

A missing organization MUST be an error rather than an empty string. Empty would flow into AdmitRequest.validate as "required field absent" and produce an internal error rather than the A0 PP-2 answer the situation calls for, and the two are different things: an org that does not exist is a caller whose principal is not provisioned, which is a 503 the client may retry.

## ports.go

Package billingadmission is the core-side admission coordinator of ADR-0002 §7: the saga that turns a request into a durable attempt with a durable credit hold, and the compensation lattice that cleans up when any step of it dies.

Everything in this package is inert while the org's activation mode is DISABLED. That is what lets a deployment run without the billing service: with mode DISABLED the coordinator writes no attempt row, contacts no peer, and returns a decision that tells the caller to proceed exactly as it did before billing existed.

This package defines the ports and implements the saga. Infrastructure implements the ports (R1); nothing here imports HTTP or a database.

### `AuthorizeRequest`

AuthorizeRequest is the ADR-0001 §2 Authorize payload. Its semantic core is (billing_subject_id, max_amount, currency, pricing_version) keyed on charge_event_id (AZ-6 table); the epoch and op id travel with it but are excluded from equality (AZ-20d), because a retry is a new op id of the same operation and comparing it would make every retry look divergent.

### `AuthorizeRequest.ChargeEventID`

ChargeEventID is minted by CORE, once, in the attempt's opening transaction (AZ-6). Billing must never mint it: a lost Authorize response has to leave core holding the key it needs to compensate.

### `AuthorizeRequest.MaxAmount`

MaxAmount MUST be bounded (AZ-27). A request whose cost cannot be bounded and cannot be clamped is refused 422 not_safely_billable at admission — before any hold, before any provider contact.

### `AuthorizeRequest.OperationEpoch`

OperationEpoch is the operation's immutable creation instant, evaluated by the replay-horizon guard (AZ-18) before any payload comparison.

### `AuthorizeRequest.OpID`

OpID is per-attempt transport identity, deliberately outside the semantic core.

### `AuthorizeResult`

AuthorizeResult is what billing durably decided.

### `AuthorizeResult.Granted`

Granted is true only for a live ACTIVE hold. A refusal is not an error: it is a decision, and it carries the differentiated code the client sees.

### `AuthorizeResult.AuthorizedAmount`

AuthorizedAmount is the ceiling billing actually reserved, and every settlement is validated against it (AT-20).

It MUST equal what was asked for. ADR-0001 defines no partial authorization: AZ-27 says Authorize is GIVEN a bounded max_amount and the protocol answers with a hold for it or a refusal. Both directions of a mismatch cost money — a lower ceiling silently books the excess as platform loss on every request (AT-28d), a higher one reserves credit the request could never consume and inflates the AT-36 exposure bound — so the coordinator treats any difference as a protocol violation and fails closed.

### `AuthorizeResult.Currency`

Currency is the currency billing says it reserved in.

It is carried so it can be CHECKED. An amount without its currency is not a money value, and a hold denominated in something other than the attempt's currency is a ceiling that does not bound this request at all — every comparison against it afterwards (AT-20's settlement validation, AT-28d's cap) would be arithmetic between two different units.

### `AuthorizeResult.Refusal`

Refusal carries the reason when Granted is false.

### `CanonicalMoneyScale`

CanonicalMoneyScale is the FIXED number of fraction digits every amount on the billing wire carries. It matches the numeric(24,12) storage on both sides (ADR-0003 preamble).

It lives here, next to the wire types, rather than in the transport: the scale is part of the PROTOCOL, not of the HTTP client. ADR-0001 §6 compares a retry against the stored operation field by field AS STRINGS, so a value rendered at a different scale is a different string and a legitimate retry would be classified DIVERGENT and answered 409 with an alert (AZ-13) — a paged incident manufactured by formatting. That makes the scale a rule the domain enforces on what it accepts, not merely a formatting choice on what it sends.

It is deliberately NOT billingcontract's Amount scale: that type is micro-USD integers, chosen so the contract's invariant checks are exact integer arithmetic, and production storage is finer.

### `CancelRequest`

CancelRequest is the ADR-0001 Cancel payload. Cancel over an absent row atomically creates a terminal CANCELLED tombstone (AZ-7), which is why the reaper may send it without knowing whether an Authorize ever landed.

### `CancelRequest.NonContactProof`

NonContactProof records WHY non-contact is asserted. It is a structural claim, never an evidential one: the only lawful values describe an attempt that never reached DISPATCHING (AT-8), because a client-side connection error cannot distinguish "no byte left" from "served then reset".

### `StrandRequest`

StrandRequest is the ADR-0001 Strand payload. STRANDED is ACTIVE with an alarm attached (AZ-1), not a different financial state, so stranding is a recovery step rather than a resolution.

### `AuthorizationClient`

AuthorizationClient is the call seam to the billing service. It is an interface in the domain and an HTTP client in infra (R1), which is what lets the whole coordinator be tested against reordered and failing peers without a server.

Every method MUST be idempotent on ChargeEventID (ADR-0001 §2): a retry returns the stored result rather than acting twice.

### `AuthorizationClient.Cancel`

Cancel is safe to call speculatively. Over an absent row it tombstones (AZ-7); over an ACTIVE row it releases the hold; over a terminal row it returns the stored result. That total definition is what lets the reaper compensate crash point K2 — "the Authorize was sent and we do not know whether it landed" — with a single unconditional call.

### `AuthorizationClient.Strand`

Strand retains the hold and raises an alarm. It is the post-dispatch compensation: AT-8 leaves no path to CANCELLED once the outbound call was issued, so the hold stays and the finalizer resolves it against evidence.

### `ErrBillingUnavailable`

ErrBillingUnavailable is what an AuthorizationClient returns when it could not obtain a durable answer: a timeout, a 5xx, a transport failure, or an unconfigured client.

It is a distinct sentinel because the response differs from every other failure: ADR-0001 AZ-31 requires 503 with Retry-After, never 402. Telling a funded customer to buy credits because billing was unreachable is an accuracy failure, not a UX nit — and it is the failure a generic error would produce, since "no answer" and "refused" both end up as `err != nil`.

### `LimitReservation`

LimitReservation is the outcome of the pre-flight usage-limit reservation that already exists on the request path.

### `LimitReservation.GroupID`

GroupID identifies the reservation group. It is recorded on the attempt row because AT-33 requires the reaper's compensation to be derivable from that row alone, and "cancel the reservation" is not derivable if the group id only ever lived in a handler's local variable.

### `LimitReservation.Allowed`

Allowed is false when a policy in block mode would be exceeded.

### `LimitReservation.Err`

Err carries the typed limit-exceeded error so the handler can render the existing 429 envelope unchanged.

### `LimitReservation.Headroom`

Headroom is what the tightest blocking USD budget has left after this request's own reservation; nil when none matched. It feeds the X-Tokevo-Budget-\* response headers and nothing else.

### `BudgetHeadroom`

BudgetHeadroom is the remaining allowance a response reports.

### `LimitReservation.Reserved`

Reserved reports whether a reservation actually exists to compensate.

### `LimitReserver`

LimitReserver is the seam onto the existing usage-limit machinery. It is a port rather than a direct call so the coordinator can run the reservation INSIDE the same unit of work as the attempt insert (AT-6) without the domain knowing how transactions are threaded.

### `LimitReserver.Cancel`

Cancel releases a reservation. It MUST be idempotent: the reaper may call it after a previous attempt already succeeded but crashed before recording the fact.

### `LimitReserveRequest`

LimitReserveRequest is the subset of the existing usage-limit inputs the coordinator needs to pass through. It is deliberately not the usagelimits types themselves: the coordinator has no business knowing how a policy matches, only whether a reservation was made and how to release it.

### `LimitReserveRequest.OrgKey`

OrgKey: the organization's own provider key serves the request (bring your own key); budgets that exclude such traffic are not reserved.

### `LimitReserveRequest.Agent`

Agent, Tags and MalformedTagKeys feed an agent's per-tag budgets; the gate sets them from the signed principal and the request's own tags (usagelimitguard.ApplyAgentTags), never from the producer.

### `Activation`

Activation is the per-org cutover state billing is authoritative for and core caches.

### `Activation.Epoch`

Epoch is the activation epoch, frozen onto every attempt (AT-2). It is what makes a stale replica detectable: an attempt admitted under an old epoch is identifiable as such forever.

### `Activation.ValidUntil`

ValidUntil is the authority-issued expiry of this cache entry (plan r4-1). Past it, a replica MUST synchronously verify or fail closed. A cache entry with no expiry is what lets a partitioned replica treat stale SHADOW as authoritative after the cutover.

### `Activation.Expired`

Expired reports whether the cached activation may no longer be relied on.

### `ActivationSource`

ActivationSource resolves a subject's activation state.

A resolver that cannot answer MUST return an error rather than a default. Defaulting to DISABLED would silently un-bill an ENFORCED org during a billing outage; defaulting to ENFORCED would 503 every request for an org that was never enrolled. Neither is a decision a cache is entitled to make, so the coordinator turns the error into the differentiated 503 of AZ-31.

### `Clock`

Clock is injectable so the kill-and-reorder matrix can drive deadlines without sleeping.

### `IDSource`

IDSource mints the two identifiers the saga depends on. Injected so tests can pin them: a crash-matrix test that cannot name the charge_event_id it is compensating cannot assert anything about idempotency.

## reaper.go

### `RecoveryOp`

RecoveryOp is the compensating action a recovery path issues.

### `RecoveryNone`

RecoveryNone means nothing is owed.

### `RecoveryCancel`

RecoveryCancel releases the hold and the reservation and drives the attempt to CANCELLED. Legal only where non-contact is STRUCTURAL — the outbound call was never issued.

### `RecoveryStrand`

RecoveryStrand retains the hold, raises the alarm, and drives the attempt to UNCERTAIN for the finalizer to resolve against evidence.

### `RecoveryFinalize`

RecoveryFinalize means the attempt is the finalizer's business, not the reaper's: a fenced worker must query the provider and settle it. C2 owns the finalizer; the reaper's job here is to not touch these rows.

### `Recovery`

Recovery is what the reaper should do about one attempt.

### `Recovery.Target`

Target is the state the recovery drives towards. Empty for RecoveryNone and RecoveryFinalize, which do not move the row themselves.

### `Recovery.Why`

Why is recorded on the row so the next operator to look at it can see what the previous decision was based on.

### `RecoveryFor`

RecoveryFor derives the recovery action from the attempt row ALONE.

AT-33 makes this a requirement rather than a convenience: "The reaper MUST be able to derive its action from the attempt row alone. If the correct compensation cannot be determined from the durable state, the state machine is wrong, not the reaper." Keeping it a pure function is what makes that claim checkable — the crash matrix drives it with no database, no provider and no billing service, so a state whose recovery is ambiguous fails a test instead of producing a wrong answer in production.

The pivot is billingcontract.AttemptState.ProviderContactPossible(), which is consulted rather than reimplemented. One answer to "may the provider already have been contacted" is the whole point of the machine, and a second opinion here would be the one that releases a hold for a request that was served.

`now` is the second input, and it is not a convenience either: STALENESS is part of the durable state (AT-9 puts stale_after on the row), and without it the reaper cannot tell an in-flight generation from an abandoned one. A staleness-blind reaper either touches live requests or never touches dead ones, and both post-dispatch states have a legitimate answer for each case.

- `stale := a.StaleAfter != nil && !now.Before(*a.StaleAfter)`: stale reports whether the row's own deadline has passed. A nil stale_after on a post-dispatch row should not happen (it is written on the DISPATCHING edge), and it is treated as NOT stale: a missing deadline is not evidence that time has run out, and acting on it would strand live requests.
- `return Recovery{Op: RecoveryNone, Why: "terminal"}, nil`: Terminal. AT-I1: it may never change again, so there is nothing to recover and nothing the reaper is allowed to do.
- `return Recovery{`: Crash points K1, K2, K3, K12, K13. The outbound call was never issued, so non-contact is structural rather than evidential and the hold — if one exists at all — may be released.

  The Cancel is unconditional for a CREDIT_AUTHORIZED attempt even at CREATED, because K2 is "the Authorize was sent and we do not know whether it landed": a reaper that skipped the call whenever the row said pre-admission would orphan exactly the holds that crashed mid-authorize. Cancel over an absent row tombstones (AZ-7), which is why one unconditional call is correct for both possibilities.
- `if !stale {`: Crash points K4, K5, K15. AT-8 gives this state no edge to CANCELLED at all. A recorded connection failure is not proof of non-contact: it proves this process saw no response, and TLS-established-then-reset, balancer-accepted-then-dropped and read-timeout-after-write are indistinguishable from it. So the hold stays and the outcome becomes a question for evidence.

  But only once the deadline has passed. A DISPATCHING row inside its stale_after is a request that is still running, and stranding it would raise an alarm on a healthy generation — which is exactly the operator- queue flood AT-9 warns about, arriving from the other direction.
- `if stale {`: This state carries two ADR crash points and they are NOT in conflict.

  K6/K7/K14 are the normal path: there is provider evidence to fetch, so a fenced finalizer queries and resolves it. K15-PROVIDER_ACCEPTED is the stale path, where the ADR declares Strand, "then per resolution".

  AT-32a is what makes both correct — STRANDED is ACTIVE with an alarm attached, not a different financial state, so every recovery MUST produce the identical settlement against either. Stranding is therefore an alarm-raising precursor to the resolution, never an alternative to it.

  Staleness is the discriminator, and the transition table names it: ADR-0002 §2 gives PROVIDER_ACCEPTED -> UNCERTAIN the condition "stale" (AT-9). Without consulting stale_after that edge would be unreachable, and a wedged row would sit holding a customer's credit with no alarm on it.
- `return Recovery{`: Not stale: real evidence to fetch, and fetching it requires the fence.
- `return Recovery{`: SETTLING is NOT staleness-driven, and reading it as such was a real error this package's contract-driven test caught.

  ADR-0002 §2 conditions PROVIDER_ACCEPTED -> UNCERTAIN on "stale" but conditions SETTLING -> UNCERTAIN on "finalizer could not determine an outcome" — a judgement only the fence HOLDER can make, having queried the provider. And K11's declared recovery is a fence takeover, not a strand: "lease expires; the next finalizer claims with a higher token".

  So a reaper that stranded a stale SETTLING row would be exactly the second unfenced writer AT-I11 exists to exclude — overwriting the state a live (or merely slow) fence holder is working under. SETTLING is claimable by the next finalizer once its lease expires (AT-23a, which is why SETTLING is in the claimable set at all), and that takeover is the recovery.
- `return Recovery{`: AT-11: not terminal, and it MUST carry an open alert until resolved. AT-34/AT-36: it resolves exactly once, within the bounded evidence window, and at expiry with no evidence the resolution is an audited RELEASE with loss_kind EXPOSURE_ONLY. Both are the finalizer's.
- `return Recovery{}, fmt.Errorf(`: An unknown state is fail-closed. Guessing would mean choosing between releasing a live hold and holding a customer's credit for a request that never ran, and neither is a choice a default is entitled to make.

### `Reaper`

Reaper sweeps incomplete admissions.

It does three things and refuses to do a fourth. It compensates PRE-DISPATCH attempts whose admission never completed, it strands POST-DISPATCH attempts that went stale, and it retries Strand calls billing never acknowledged. It never settles anything: settlement needs the fence and provider evidence, and a reaper that settled would be the second writer the fence exists to exclude.

### `Reaper.ownerID`

ownerID names this worker in the claims it takes, so a stuck claim can be traced to a process rather than just observed.

### `Reaper.claimLease`

claimLease is how long a claim is exclusive. When it expires another reaper takes over and re-runs the idempotent cancels, which is what makes a crashed compensator recoverable rather than terminal.

### `Reaper.minAge`

minAge is how long an attempt must have existed before it may be claimed, and it is the field that stops the reaper racing live traffic.

A freshly-admitted attempt sits at ADMITTED for the microseconds between two writes, with compensation_next_at NULL. Without a floor the reaper treats every in-flight admission as abandoned, cancels its hold, and the handler then dispatches to a provider with nothing reserved behind it. A crash is only distinguishable from a live request by elapsed time, so elapsed time is what the claim keys on.

### `NewReaper`

NewReaper builds the sweeper. The batch bound exists so one pass cannot hold a connection for an unbounded time on a backlog.

- `minAge = c.cfg.MaxRequestDuration + c.cfg.ClockSkewAllowance`: Derived from the same bound AT-9 uses for staleness: an attempt cannot legitimately sit pre-dispatch for longer than a request may take, so anything older than that is abandoned rather than slow.

### `Reaper.claim`

claim builds the claim spec for one pass.

### `SweepResult`

SweepResult reports one pass, for metrics and for the job's log line.

### `SweepResult.StrandsRetried`

StrandsRetried counts Strand calls that billing had not acknowledged and this pass re-sent successfully.

### `SweepResult.Uncertain`

Uncertain is the standing UNCERTAIN backlog after this pass.

It is reported on every pass, not only when the sweep moved something, because AT-11 makes UNCERTAIN an alerting obligation: it is not terminal and "MUST carry an open alert until resolved". Each row is a customer's credit held on the billing side, and nothing in C0 resolves them — the fenced finalizer is C2 — so a backlog that grows silently is the one outcome this number exists to prevent.

### `Reaper.Sweep`

Sweep runs one pass. It returns the tally and the first error that was not already recorded on a row; per-attempt failures are recorded on the attempt (with a backoff) and do not abort the pass, because one wedged attempt must not stop every other one from being compensated.

- `pending, err := r.coordinator.attempts.ClaimForCompensation(ctx, r.claim(now))`: CLAIM, then compensate. The claim commits before any external cancel, which is what stops a dispatcher winning ADMITTED -> DISPATCHING after the hold has already been released — the interleaving that had a provider serving a request with nothing reserved behind it.

  compensateErr claims again, per attempt, and the two are not redundant. THIS claim is the SELECTION: it finds rows that look abandoned, applies the age floor that stops the reaper racing live traffic, and takes the lease that stops two reapers doing the same work. The per-attempt claim is the SAFETY, and it has to be there because the synchronous compensation paths — a refused Authorize, a handler abandoning after admission — never come through here.
- `out.Skipped++`: The query is scoped to the pre-dispatch states, so anything else here means the row moved under us. Leaving it alone is correct: it is now someone else's business.
- `limit := LimitReservation{GroupID: a.UsageLimitReservationGroupID, Allowed: true}`: The reservation group is read off the row, which is exactly why AT-33 requires it to live there.
- `out.Skipped++`: PROVIDER_ACCEPTED and SETTLING are the finalizer's under a fence (C2). Counting them as skipped rather than silently dropping them is what makes the backlog visible before the finalizer exists.
- `strandRetries, err := r.coordinator.attempts.ClaimStrandRetries(ctx, r.claim(now))`: Retry the Strand calls billing never acknowledged.

  An UNCERTAIN attempt whose Strand never landed is a hold billing still believes is ordinary ACTIVE: no alarm, nothing in its operator queue, nothing distinguishing it from a healthy reservation. The local transition succeeding does not make the remote fact true, so the obligation is retried until it is acknowledged.
- `if n, err := r.coordinator.attempts.CountUncertain(ctx); err != nil {`: AT-11: UNCERTAIN is not terminal and must carry an open alert until resolved. A failure to READ the backlog must not fail the pass — the compensations above already happened, and losing them to a failed count would be a worse trade than losing one observation.

## refusal.go

### `Refusal`

Refusal is a differentiated admission refusal (ADR-0001 §9).

The distinction the vocabulary exists to preserve: 503 for unavailability, never 402 (AZ-31). Telling a funded customer to buy credits because billing was unreachable is an accuracy failure, and it is the failure a single "admission denied" error would produce, because "no answer" and "refused" both arrive as a non-nil error.

### `Refusal.Detail`

Detail is safe to log. It is NOT the client message: a refusal reason may name an internal host or a peer's status, and C1's writers render the code.

### `refusalFor`

refusalFor builds a Refusal from the ADR-0001 §9 table, looked up by code.

Looking the status and Retry-After up from billingcontract rather than writing them at each call site is what keeps the four dialects answering the same thing: the table is the contract, and a literal 402 typed here would be a second opinion about it.

- `return &Refusal{`: An unknown code is a programming error, and the only safe answer is the fail-closed one: a refusal we cannot classify must not become a 200, and it must not become a 402 either (it is not a statement about the customer's balance).

### `CodeInsufficientCredit`

The refusal codes this package produces. They are the ADR-0001 §9 rows, named so a caller can switch on them without string literals.

CodeInsufficientCredit is the only code that tells a customer to add funds. It requires a CONFIRMED insufficiency, not a failure to ask.

### `CodeBillingFrozen`

CodeBillingFrozen is the documented freeze response for a disputed wallet.

### `CodeBillingUnavailable`

CodeBillingUnavailable covers billing unreachable, activation state unknown, an expired status lease, and an Authorize refused over a cancellation tombstone (AZ-8) — all fail-closed, none of them a statement about the customer's balance.

### `CodeNotSafelyBillable`

CodeNotSafelyBillable is AZ-27: a request whose cost cannot be bounded and cannot be clamped is refused BEFORE any hold and before any provider contact.

## status.go

Status leases (ADR-0001 §10)

A FREE_STATUS_APPROVED admission takes no hold, but it still rests on a billing FACT: the subject is not frozen and not in debt (the free column of the admission truth table). AT-5 forbids resting it on an unknown or expired fact, so this file is the machinery that makes "known" mean something.

The lease is an advisory read with two independent expiries, and both are load-bearing:

- not_after is wall-clock. Past it the lease says nothing (AZ-33).
- freeze_epoch is a monotone counter billing bumps on every freeze, unfreeze and debt crossing (AZ-34). A lease with a lower epoch than the highest core has ever seen for that subject is stale even if not_after has not passed — which is what lets a freeze invalidate every outstanding lease WITHOUT billing having to reach the replicas holding them.

The epoch half is the one that is easy to leave out and expensive to omit: with only not_after, a freeze takes effect no sooner than the longest lease lifetime, and a disputed wallet keeps being served free traffic for that whole window.

### `StatusLease`

StatusLease is core's copy of the ADR-0001 AZ-32 lease. It is the contract type plus the observation instant, which the cache needs and the wire does not carry.

### `StatusLease.ObservedAt`

ObservedAt is when core received it. Used only for logging and for the staleness metric: every admission decision is taken against NotAfterUnix, which is the authority's own expiry rather than core's opinion of one.

### `StatusLease.ActivationValidUntil`

ActivationValidUntil is the expiry of the activation entry this lease was issued ALONGSIDE, carried so AZ-35 can be evaluated within one snapshot.

It is on the lease rather than read from the coordinator's separately-resolved Activation because the two are separate calls into the cache: if the entry expires between them, the coordinator holds the OLD entry while Status returns a lease from a FRESH one, and comparing them refuses a peer that did nothing wrong.

EVERY USABLE LEASE MUST CARRY IT. Zero is not "skip the check" — a lease whose AZ-35 bound cannot be established is refused, because skipping the check is how an unbounded lease gets admitted. A source that cannot supply it is a source that cannot support free admission.

### `SubjectStatusSource`

SubjectStatusSource resolves a subject's admission-relevant status.

It is a separate port from ActivationSource even though one billing call can answer both, because the two facts have different lifetimes and different failure meanings. Activation is a cutover state that changes by operator action; status changes when a dispute lands or a balance crosses zero. Fusing them into one port would force one cache lifetime on both, and AZ-35 requires the lease to be no longer-lived than the activation entry — a constraint you cannot state if there is only one number.

A source that cannot answer MUST return an error. Returning "probably OK" is precisely the optimistic free admission AT-5 forbids.

### `ErrNoStatusSource`

ErrNoStatusSource is what a build with no configured status source answers.

It is a sentinel so the refusal detail can say WHY rather than "unknown", but the answer is the same either way: 503, never a free admission. That is the honest behaviour for a deployment whose billing peer does not implement the status surface yet.

### `CodedRefusal`

CodedRefusal is implemented by an infrastructure error that already knows which ADR-0001 §9 row it is.

It is an INTERFACE in the domain rather than a concrete type, so the domain does not have to import the transport that produced the error — the transport declares the code it read from the peer and the domain renders it.

### `CodedRefusal.RefusalCode`

RefusalCode is the §9 code. An empty string means "no opinion", and the caller then uses its own default.

### `codedRefusal`

codedRefusal extracts a §9 code from an error, or nil.

- `return refusalFor(code, coded.Error())`: refusalFor looks the status and Retry-After up from the table, so an unrecognised code still fails closed as a 503 rather than becoming whatever the peer implied.

### `FreezeEpochWatermark`

FreezeEpochWatermark remembers the highest freeze_epoch core has observed per subject, which is the other half of AZ-33.

It is a process-local monotone maximum, and that is deliberately weaker than a shared one: two replicas can hold different watermarks, and a replica that has never seen the bump will accept a lease the other rejects. What it guarantees is the property that matters — ONCE a replica has seen epoch N for a subject, it never again admits on an older lease — which makes the bump irreversible per replica rather than merely likely. A shared watermark would need a round trip per free request, which is the cost §10 exists to avoid.

### `NewFreezeEpochWatermark`

NewFreezeEpochWatermark builds an empty watermark.

### `FreezeEpochWatermark.Observe`

Observe records an epoch and returns the resulting watermark. It never decreases.

### `FreezeEpochWatermark.Highest`

Highest reports the watermark for a subject.

### `Coordinator.freeAdmission`

freeAdmission decides a FREE_STATUS_APPROVED admission, or refuses it with the differentiated code the free column requires.

The mapping is the free column read literally:

```text
status OK          -> allowed (ledger_balance >= 0, no debt, not frozen)
status IN_DEBT     -> 402 insufficient_credit  (row "debt > 0 or ledger < 0":
                      402 for the FREE column too — OpenRouter parity)
status FROZEN      -> the freeze response (403-class)
status UNKNOWN     -> 503 + Retry-After
lease expired      -> 503 + Retry-After (AZ-33)
lease epoch stale  -> 503 + Retry-After (AZ-33/AZ-34)
```

The 402-on-debt row is the one worth stating out loud, because it is the only place a FREE model produces a payment-required answer: a subject in debt is refused everything until the debt is repaid, and answering 200 for free models would let an org that owes money keep consuming a real (if unpriced) cost. The resolved Activation is DELIBERATELY not a parameter. It was one, as the fallback expiry for the AZ-35 check, and the fallback was the hole: it is a different snapshot, so nothing about its valid_until proves it belongs to the entry the lease came with. The lease has to carry its own bound or be refused.

- `if coded := codedRefusal(err); coded != nil {`: AZ-31: never 402 for a failure to ask. But if the source preserved a §9 code — `principal_provisioning`, say — that code is what the client should see: both are 503 and both retryable, and the table lists them separately so a client can tell "your credential is still being set up" from "our billing service is down".
- `if lease.Status != billingcontract.SubjectStatusOK {`: THE LEASE IS VALIDATED BEFORE ITS EPOCH IS OBSERVED, and the order is a fix.

  The watermark is monotone and never lowered, so observing an epoch from a lease that turns out to be malformed, misrouted or over-long POISONS it permanently: a peer that once answered with epoch 2^40 would make every subsequent legitimate lease look stale, and the subject's free traffic would be refused forever with nothing to clear it. Structural validity first, watermark second.

  AZ-35 IS AN ABSOLUTE COMPARISON, not a comparison of durations.

  The rule is that a status lease may not OUTLIVE the activation cache entry, because a lease that is still valid after the entry has expired is exactly the stale-SHADOW window two-phase activation closes. So the check is `lease.not_after <= activation.valid_until` — two timestamps the authority issued.

  An earlier version compared the lease's SPAN against the entry's REMAINING lifetime, which refused perfectly good leases: a peer that issues a 30-second entry and a 30-second lease together satisfies the rule exactly, but by the second request the cached entry has 25 seconds left and a 30-second span looks over-long. It only passed the first request after every fetch. The expiry compared against is the one the LEASE'S OWN snapshot carried, not the separately-resolved Activation's. The coordinator resolves activation and status in two calls, so if the cache entry expires between them it holds the old entry while the lease came from a fresh one — and comparing across the two refuses a peer that did nothing wrong.

  IT IS REQUIRED, NOT OPTIONAL, and that is the fix for a hole. An earlier version fell back to act.ValidUntil and skipped the check entirely when both were zero — so a source that simply omitted the field bought an unbounded lease, which is AZ-35 not being enforced at all rather than being enforced leniently. Nothing about the fallback value proved it belonged to the entry the lease was issued alongside, either, so it could be LATER and pass an over-long lease.

  A lease with no associated expiry is therefore refused. It is a source defect and 503 is the honest answer: core cannot establish that free admission is safe, which under AT-5 is the same as it not being safe. THE RESTRICTIVE OBSERVATION IS RECORDED BEFORE THE STRUCTURAL CHECKS, and the ordering is the whole point.

  The three AZ-35 checks below refuse a lease whose PACKAGING is wrong — no associated entry expiry, a lifetime outliving that entry, a lifetime over the configured bound. None of them is evidence that the status VALUE is untrue: it arrived from billing over the same authenticated channel either way. Recording only after they pass meant a lease that truthfully said FROZEN, but was mis-packaged by a peer bug, clock skew, or an operator lowering StatusLeaseMaxLifetime, was discarded — leaving the watermark on a stale OK. PAUSED_CLOSED then read that OK and served the frozen subject's free traffic, which is the exact sequence LastGoodStatusLog exists to prevent, reintroduced through the validation path rather than the original one.

  ONLY THE RESTRICTIVE STATUSES, deliberately, and NOT a blanket move of the Record call. Record is monotonic in time alone, so an OK carried by a lease core cannot validate would overwrite a FROZEN observed a moment earlier — the same defect in the other direction. Bad news is never discarded; good news has to come on a lease that checks out. The asymmetry can only ever make the PAUSED_CLOSED fallback more conservative, never less.
- `if bound := int64(c.cfg.StatusLeaseMaxLifetime / time.Second); bound > 0 {`: The configured ceiling on a lease's own lifetime, independent of the entry: the freeze-propagation bound of AZ-35's first clause.
- `watermark := c.freezeEpochs.Observe(subject, lease.FreezeEpoch)`: Now the watermark. It is raised BEFORE the admission decision, so a lease carrying a newer epoch raises the bar for every subsequent request even if this one is refused for another reason.
- `c.lastGood.Record(subject, lease.Status, now)`: EVERY observation is recorded, not only the admitting ones — see LastGoodStatusLog for the sequence that served a frozen subject when only OK was recorded. A restrictive status was already recorded above, before the structural checks; this call is what captures an OK from a lease that passed them, and re-recording the restrictive case is harmless (Record is monotonic, and the timestamp is the same `now`).
- `switch {`: LeaseAdmits is one boolean over three conditions, so the refusal has to re-derive which one failed — a 503 for a frozen wallet would tell the customer to retry something that will never succeed.

### `Coordinator.pausedClosedFreeAdmission`

pausedClosedFreeAdmission is the PAUSED_CLOSED free cell: "allowed per last-known non-frozen status".

It is deliberately NOT the same rule as the ENFORCED free cell. PAUSED_CLOSED is the ROLLBACK state: the operator has decided that enforcement is doing more harm than good and is draining. Failing free traffic closed there would turn a rollback into a second outage, which is the opposite of what a rollback is for. So an expired lease is tolerated here — and only here — provided the last thing core knew was that the subject was not frozen and not in debt.

The bound on that tolerance is that it must be something core ACTUALLY OBSERVED. A subject core has never seen a status for gets the ENFORCED treatment, because "last-known" is not a synonym for "assume fine".

- `if refusal.Code != CodeBillingUnavailable {`: A frozen or in-debt subject is refused in PAUSED_CLOSED exactly as it is in ENFORCED: those are the two facts the rollback state still honours (plan §4.7 lists the frozen row as a freeze response in every mode).
- `return "", refusal`: Never observed. "Last-known" is not a synonym for "assume fine", so a subject core has nothing on gets the ENFORCED treatment.
- `c.log.Warn().`: The last thing core knew was FROZEN or IN_DEBT. The rollback tolerates an UNKNOWN status; it does not tolerate a known-bad one.

### `LastGoodStatusLog`

LastGoodStatusLog remembers, per subject, the LATEST status core observed and when.

IT RECORDS EVERY OBSERVATION, NOT ONLY THE GOOD ONES, and the first version's failure to do so was a way to serve a frozen subject. That version stored only OK observations, so this sequence served a disputed wallet:

1. core observes OK for subject S and records it;
2. S is frozen; core observes FROZEN and refuses — but records nothing, so the older OK entry survives untouched;
3. billing becomes unreachable and the org is PAUSED_CLOSED. The rollback tolerance looks up "last known status", finds the stale OK from step 1, and admits S's free traffic.

Storing the latest status makes step 2 overwrite step 1, so step 3 finds FROZEN and refuses. "Last known" has to mean the last thing known, not the last good thing known.

It holds a STATUS and a TIMESTAMP rather than a lease. A stored lease would be re-usable as if it were live, and something that looks like a valid lease is exactly what AT-5 forbids; "we saw FROZEN at T" cannot be mistaken for authorisation.

### `NewLastGoodStatusLog`

NewLastGoodStatusLog builds an empty log.

### `LastGoodStatusLog.Record`

Record notes an observation, whatever it said.

Out-of-order arrivals are dropped rather than applied: two replicas' clocks and two concurrent requests can interleave, and a stale OK overwriting a fresh FROZEN would reintroduce exactly the defect this log was fixed for.

### `LastGoodStatusLog.LastKnown`

LastKnown reports the latest observed status for a subject.
