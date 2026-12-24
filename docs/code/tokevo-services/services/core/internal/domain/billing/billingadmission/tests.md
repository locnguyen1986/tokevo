# tokevo-services/services/core/internal/domain/billing/billingadmission: tests

## c1_admission_test.go

The admission truth table, free column

One test per row, because the rows have DIFFERENT differentiated answers and a single "free models are refused" assertion would pass for all of them while telling a frozen customer to retry and an out-of-credit one that billing is down.

The AZ-29 breaker at admission

The per-subject exposure caps

AZ-27 at the coordinator

Compensation and reordering (ADR-0001 client semantics)

### `insufficientCredit`

insufficientCredit is the peer's confirmed-insufficiency refusal, built from the ADR-0001 §9 table so the test cannot disagree with the table about which status a code carries.

### `okLease`

okLease builds a lease that admits.

- `ActivationValidUntil: now.Add(30 * time.Second),`: The AZ-35 bound, stamped exactly as the real CachedActivationSource stamps it. It is REQUIRED on every usable lease: without it the coordinator cannot establish that the lease does not outlive its activation entry, and a bound it cannot establish is one it must not admit on.

### `freeRequest`

- `req.MaxAmount = decimal.Zero`: A free model has a zero ceiling by construction (billingceiling answers OutcomeFree exactly when the priced total is zero), and the coordinator must not apply the AZ-27 positive-ceiling rule to it.

### `TestFreeModel_AdmittedOnAValidLease`

TestFreeModel_AdmittedOnAValidLease is the free cell for an ENFORCED org in good standing: allowed at ledger_balance >= 0, no debt, not frozen.

### `TestFreeModel_FrozenGetsTheFreezeResponse`

TestFreeModel_FrozenGetsTheFreezeResponse. A 503 would tell the customer to retry something that will never succeed until the dispute is resolved.

### `TestFreeModel_InDebtGets402`

TestFreeModel_InDebtGets402 is the debt row applied to the FREE column, which is the OpenRouter parity behaviour (§2.3: 402 on a non-positive balance, free models too). It is the ONLY place a free model produces a payment-required answer, and getting it wrong the other way would let an org that owes money keep consuming a real if unpriced cost.

### `TestFreeModel_UnknownOrExpiredStatusIs503`

TestFreeModel_UnknownOrExpiredStatusIs503 is AT-5. Each of these is a different way of not knowing, and none of them is "probably fine".

- `l.NotAfterUnix = h.clock.Now().Add(24 * time.Hour).Unix()`: A lease that outlives the activation entry reintroduces the stale-SHADOW hazard two-phase activation closes, so core refuses it rather than trusting the peer's arithmetic.
- `l.ActivationValidUntil = time.Time{}`: A MISSING bound is refused, not skipped, and the difference is the whole value of the rule. Treating zero as "nothing to check" meant a source that simply omitted the field bought an unbounded lease — AZ-35 not enforced rather than enforced leniently. There is nothing to fall back to either: the coordinator's separately-resolved activation is a different snapshot, so its valid_until proves nothing about the entry THIS lease came with, and it could be later.

### `TestFreeModel_AStaleFreezeEpochIsRefusedForever`

TestFreeModel_AStaleFreezeEpochIsRefusedForever is AZ-33/AZ-34 and the half of the lease mechanism that is easy to leave out.

With only not_after, a freeze takes effect no sooner than the longest lease lifetime and a disputed wallet keeps being served free traffic for that whole window. The epoch closes it without billing having to reach the replicas holding leases — and the watermark is monotone, so once a replica has seen epoch N it never again admits on an older lease.

- `h.status.lease = okLease(h, 7)`: A lease at epoch 7 admits and raises this replica's watermark to 7.
- `h.status.lease = okLease(h, 6)`: A later lease at epoch 6 — a stale read from a lagging billing replica, or a rollback nobody announced — is refused, even though its not_after is fine.
- `h.status.lease = okLease(h, 7)`: And a fresh lease at 7 works again: the watermark is a floor, not a ratchet that breaks the subject.

### `TestShadow_AllowsBothColumnsAndWritesAnObservationAttempt`

TestShadow_AllowsBothColumnsAndWritesAnObservationAttempt is the truth table's SHADOW row: an unenrolled org is served exactly as before billing existed, and the SHADOW attempt is the observation that makes the soak measurable.

The free column is deliberately NOT routed through the status lease here: an unenrolled org's free traffic was never conditional on a balance, and making it conditional on a lease would refuse requests the pre-billing system served — for a wallet that may not exist.

### `TestDisabled_BypassesButStillMintsTheExecutionID`

TestDisabled_BypassesButStillMintsTheExecutionID.

The mint is not cosmetic. execution_id is the usage key (A0 EX-3) and migration the schema drops the interim uniqueness guard on the proxy request_id namespace on the strength of it being populated on EVERY inference row — including the rows of a deployment that has never enabled billing.

### `TestBreaker_TrippedTripleRefusesAdmissionBeforeAnyRowOrHold`

TestBreaker_TrippedTripleRefusesAdmissionBeforeAnyRowOrHold.

Refusing BEFORE the row matters: refusing after it exists would open and compensate an attempt on every request through a tripped route, turning a pricing defect into a write-amplified one.

- `require.Equal(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code)`: 503 + Retry-After, not 402 (the balance is irrelevant, AZ-31) and not 422 (the client cannot fix a mispriced catalog by changing their body).

### `TestBreaker_ADifferentPricingVersionIsUnaffected`

TestBreaker_ADifferentPricingVersionIsUnaffected. The version is content-addressed over the price lines, so correcting the mispriced row produces a triple the breaker has not tripped — which is the honest reading of AZ-29's "until reviewed".

### `TestBreaker_ACreditAdmissionMustNameItsProvider`

TestBreaker_ACreditAdmissionMustNameItsProvider. A breaker key with no provider is not a wildcard; admitting without one would make the AZ-29 check silently pass for every request, which is the failure it exists to prevent.

### `TestExposure_InFlightCountCapRefusesWith503AndNoRow`

TestExposure_InFlightCountCapRefusesWith503AndNoRow.

Both caps answer 503 + Retry-After rather than 402 or 429: the condition is the platform's, not the customer's, and it clears by itself as the subject's in-flight attempts settle. A 402 would tell a fully funded customer to buy credits for sending requests quickly; a 429 would be indistinguishable from the usage-limit envelope, which carries rate-limit headers this condition has no values for.

- `h.exposure.snap.Count = 2`: One below the cap is admitted: the bound is on CONCURRENT exposure, not a rate.

### `TestExposure_AmountCapCountsTheRequestToo`

TestExposure_AmountCapCountsTheREQUESTToo. The projected total is what matters: a subject just under the cap must not be admitted for a request that takes it past, or the cap would be exceeded by exactly one ceiling every time.

- `h.exposure.snap = billingadmission.Exposure{Count: 2, Authorized: decimal.RequireFromString("6")}`: 6 outstanding plus this request's 5 = 11, past the cap of 10.
- `h.exposure.snap.Authorized = decimal.RequireFromString("4")`: 4 outstanding plus 5 = 9, inside the cap.

### `TestExposure_AnUnreadableExposureFailsClosedWhenACapIsConfigured`

TestExposure_AnUnreadableExposureFailsClosedWhenACapIsConfigured.

An earlier version admitted here, reasoning that the caps bound platform risk rather than protecting a customer so a read failure should not become an outage. That is the wrong trade for a cap an operator explicitly SET: the whole value of a bound is that it holds, and one that silently lifts itself whenever the query is slow is not a bound. It also disagreed with every other unknown in the coordinator, all of which refuse.

The cap being UNSET is a different thing and still admits — there is nothing to evaluate, so the read never happens.

- `noCaps := newHarness(billingattempt.ModeEnforced)`: With NO cap configured the reader is never consulted, so the same failing exposure source is irrelevant.

### `TestBreaker_AnUnreadableBreakerFailsClosed`

TestBreaker_AnUnreadableBreakerFailsClosed is the same rule for the AZ-29 check: "not tripped" and "I could not find out" are different answers, and only the first may admit.

### `TestUnboundableAndZeroCeilingsAreRefused422`

TestUnboundableAndZeroCeilingsAreRefused422 pins the two shapes the coordinator itself refuses, both BEFORE any row and any hold.

### `TestCompensation_ARefusedAuthorizeCancelsAndLeavesNoLiveState`

TestCompensation_ARefusedAuthorizeCancelsAndLeavesNoLiveState.

Crash points K12/K13: a refusal is a DECISION, not a failure. The attempt is compensated — the Cancel is unconditional for a CREDIT_AUTHORIZED attempt because over an absent row it tombstones (AZ-7) and over an ACTIVE one it releases — and the differentiated code passes through unchanged.

### `TestCompensation_ABillingCancelFailureLeavesTheAttemptNonTerminal`

TestCompensation_ABillingCancelFailureAfterAReservationReleaseLeavesTheAttempt NonTerminal.

This is the ordering property that matters most in the whole lattice. CANCELLED asserts "compensated; no provider work is attributed" (AT-8), so writing it while a hold may still be live would be a FALSE terminal statement — and worse, one that stops the reaper looking again. On any compensation failure the row keeps its pre-admission state and records the reason.

### `TestCompensation_AFailedLimitReservationWritesNoRowAndNoHold`

TestCompensation_AFailedLimitReservationWritesNoRowAndNoHold.

AT-6 puts the reservation and the attempt row in ONE transaction, so a refused reservation rolls the row back: an attempt with no reservation and no admission is a row the reaper would have to compensate for a request that never ran. And because it happens before S3, no billing call is made at all — there is nothing to cancel.

### `TestReorder_AuthorizeArrivingAfterItsOwnCancelIsRefused503`

TestReorder_AuthorizeArrivingAfterItsOwnCancelIsRefused503.

ADR-0001 rows 5 and 7 from the CLIENT's side. A cancel with no existing row creates a terminal CANCELLED tombstone (AZ-7), and an Authorize over a tombstone is refused 409 authorization_cancelled — which the client turns into 503, never 402: a tombstone is a compensated operation being replayed, not a statement about the customer's balance.

- `chargeEvent := uuid.New()`: The reaper's speculative compensation lands first: a tombstone for a charge event whose Authorize is still in flight.
- `res, err := h.billing.Authorize(ctx, billingadmission.AuthorizeRequest{`: The Authorize now arrives for the same charge event.

### `TestReorder_CancelIsIdempotentAndTotal`

TestReorder_CancelIsIdempotentAndTotal is what lets one unconditional call compensate crash point K2 — "the Authorize was sent and we do not know whether it landed".

- `require.NoError(t, h.billing.Cancel(ctx, cancel))`: Over an absent row: tombstones.
- `require.NoError(t, h.billing.Cancel(ctx, cancel))`: Over the tombstone it just created: the stored terminal result.

### `TestFreeModel_AMalformedLeaseStillRecordsAFreeze`

TestFreeModel_AMalformedLeaseStillRecordsAFreeze is the review finding that a structurally invalid lease threw away the one fact that matters most.

The three AZ-35 checks refuse a lease whose PACKAGING is wrong. None of them is evidence the status VALUE is untrue — it arrived from billing over the same authenticated channel either way — but recording only after they passed meant a lease that truthfully said FROZEN was discarded, leaving the watermark on a stale OK. PAUSED_CLOSED then read that OK and served the frozen subject.

Each case below is a different way for the packaging to be wrong, and every one of them must still leave the freeze recorded.

- `h.status.lease = okLease(h, 4)`: STEP 1, and the test is worthless without it: a well-formed OK lands first, so there IS a stale watermark for the freeze to have to displace. Skipping this step makes both the fixed and the unfixed code refuse at the end — the unfixed one only because it never recorded anything at all, which is the right answer for the wrong reason.
- `h.clock.advance(time.Second)`: STEP 2: a REAL freeze arrives, on a lease core cannot structurally validate.
- `h.activation.act.Mode = billingattempt.ModePausedClosed`: Now billing goes away and the org rolls back to PAUSED_CLOSED. The fallback consults the watermark, and the freeze observed above has to be what it finds.

### `TestFreeModel_AMalformedLeaseDoesNotRefreshAnOK`

TestFreeModel_AMalformedLeaseDoesNotRefreshAnOK is the other half of the rule, and it is why the fix is asymmetric rather than a blanket move of the Record call to the top of the function.

Record is monotonic in TIME alone. If an OK on an unvalidatable lease were recorded, it would overwrite a FROZEN observed a moment earlier — the same defect in the other direction, and a worse one, because it manufactures permission out of a lease core just refused. Bad news is always kept; good news has to arrive on a lease that checks out.

- `frozen := okLease(h, 4)`: A genuine freeze lands first, on a well-formed lease.
- `h.clock.advance(time.Second)`: Then an OK arrives on a lease core cannot validate. It must NOT displace the freeze, however much later it is.

## coordinator_test.go

### `TestAdmit_DisabledModeTouchesNothing`

TestAdmit_DisabledModeTouchesNothing is the safety property that lets all of C0 merge before the billing service exists.

It is asserted as an EMPTY event log rather than as "no attempt row", because the guarantee needed is stronger than "no row": DISABLED must contact no peer, open no transaction, and reserve nothing, so a billing service that is not deployed cannot affect the request path at all.

### `TestAdmit_ShadowNeverAuthorizes`

TestAdmit_ShadowNeverAuthorizes covers the SHADOW row and AT-4: a shadow attempt is observed, never charged, and never even asks for a hold.

### `TestAdmit_EnforcedHappyPath`

TestAdmit_EnforcedHappyPath walks S1 through S4 and pins the ORDER of the steps as well as the frozen ceiling.

- `events := h.log.all()`: AT-6: the reservation and the insert are in ONE transaction, and it commits before the authorize goes out (AT-31 forbids holding it across the call).

### `TestAdmit_NoLimitPolicyIsBornCREATED`

TestAdmit_NoLimitPolicyIsBornCREATED covers the other half of AT-6: both pre-admission resting states exist, and which one is committed depends on whether a usage-limit policy was in force.

### `TestAdmit_RefusesAnUnusableGrant`

TestAdmit_RefusesAnUnusableGrant: the ceiling is validated on EVERY axis before it is frozen, not just for numeric equality.

Every case below is one that costs money if it is accepted, and every one is compensated rather than merely refused — the hold this answer may have created has to be released, and the 503 has to be a 503 (AZ-31: a protocol violation is unavailability, never a statement about the customer's balance).

- `wantDetail string`: wantDetail is the fragment that must reach the refusal, so a reader can tell WHICH rule refused it rather than only that something did.
- `for _, st := range h.billing.state {`: And the unusable hold is compensated, not left live.

### `TestAdmit_RefusesACeilingThatIsNotAUsableBound`

TestAdmit_RefusesACeilingThatIsNotAUsableBound is the same validation applied to what core ASKS for, before the round trip.

It matters because the grant must EQUAL the request: sending an unusable ceiling would produce a 503 whose reason named billing's answer rather than the request that was wrong, and it would obtain and then compensate a hold for nothing.

### `TestAdmit_UnboundableIsRefusedBeforeAnyHold`

TestAdmit_UnboundableIsRefusedBeforeAnyHold pins AZ-27's ORDERING, which is the part that matters: "MUST be refused 422 not_safely_billable at admission — before any hold, before any provider contact". A 422 raised after a hold existed would have reserved an amount nobody could justify.

### `TestAdmit_BillingUnavailableIs503AndCompensates`

TestAdmit_BillingUnavailableIs503AndCompensates is the distinction ADR-0001 AZ-31 exists for. A generic error would surface as 402 "buy more credits" for a customer whose balance was never in question.

- `` require.Contains(t, h.log.all(), `limits:cancel "grp-1"`) ``: The compensation ran and the attempt is terminal.

### `TestAdmit_LostAuthorizeResponseStillCancelsTheHold`

TestAdmit_LostAuthorizeResponseStillCancelsTheHold is crash point K2, and it is the reason the compensation Cancel is unconditional.

The hold WAS created and only the response was lost. A reaper that skipped the Cancel because the row still said LIMIT_RESERVED would orphan exactly the holds that crashed mid-authorize — the ones most likely to exist.

- `require.Len(t, h.billing.state, 1)`: Exactly one authorization was created, and it is now CANCELLED rather than left ACTIVE holding the customer's credit.

### `TestAdmit_RefusalPassesItsCodeThroughUnchanged`

TestAdmit_RefusalPassesItsCodeThroughUnchanged: a refusal is a DECISION, not a failure, and the differentiated code is the whole point of ADR-0001 §9. A coordinator that rewrote 402 as 503 (or the reverse) would break the §4.7 truth table.

### `TestAdmit_LimitRefusalLeavesNoAttemptRow`

TestAdmit_LimitRefusalLeavesNoAttemptRow: the reservation is refused inside the opening transaction, so the transaction rolls back and no attempt survives. An attempt with no reservation and no admission would be a row the reaper has to compensate for a request that never ran.

### `TestAdmit_ActivationFailuresFailClosed`

TestAdmit_ActivationFailuresFailClosed covers both halves of plan r4-1: an unresolvable activation state and an expired cache entry are each 503, and neither is allowed to become a silent DISABLED (which would un-bill an ENFORCED org) or a silent ENFORCED (which would 503 an unenrolled one).

### `TestAdmit_PausedClosedGrantsNoNewPaidAdmission`

TestAdmit_PausedClosedGrantsNoNewPaidAdmission covers the rollback row: 503, because the customer's balance is not the reason.

### `TestAdmit_FreeModelWithoutAStatusLeaseIs503`

TestAdmit_FreeModelWithoutAStatusLeaseIs503 pins AT-5. The tempting alternative — admit free models optimistically until the lease endpoint ships with B2 — is exactly the "optimistic free admission" AT-5 forbids: a frozen or in-debt org would keep serving free models on the strength of no information.

- `require.Equal(t, billingadmission.CodeBillingUnavailable, dec.Refusal.Code)`: The harness's status source answers ErrNoStatusSource when no lease has been scripted, which is what a build whose peer has no §10 surface reports. The assertion is on the CODE and on the fact that nothing was authorized: the wording of the detail is an operator-facing string, and pinning it would make this test fail on a rephrasing rather than on a behaviour change.

### `TestCompensationFailureLeavesTheAttemptNonTerminal`

TestCompensationFailureLeavesTheAttemptNonTerminal is the single most important negative test in this file.

CANCELLED asserts "compensated; no provider work is attributed" (AT-8). If it were written while a hold might still be live, it would be a FALSE statement — and a terminal one, so the reaper would never look at the row again and the customer's credit would stay reserved forever.

### `TestCompensationFailureOnLimitsAlsoDefers`

TestCompensationFailureOnLimitsAlsoDefers covers the other compensating side. A released hold with a stuck reservation is still an incomplete compensation.

### `TestAdmit_AdmittedWriteFailureCompensates`

TestAdmit_AdmittedWriteFailureCompensates is crash point K3: the hold exists but the row does not know it. Non-contact is structurally proven (DISPATCHING was never reached), so cancelling is both safe and required.

### `TestAdmit_OpeningTransactionFailureLeavesNothing`

TestAdmit_OpeningTransactionFailureLeavesNothing is crash point K0: the transaction never committed, so there is no row and no hold, and nothing to compensate.

### `TestReorder_CancelArrivingBeforeAuthorize`

TestReorder_CancelArrivingBeforeAuthorize is the message-reordering case the plan calls out explicitly ("the kill matrix explicitly includes authorize/cancel message reordering, not just crashes").

A reaper's Cancel for a previous, timed-out attempt at the same charge event lands FIRST. ADR-0001 AZ-7 makes that create a terminal CANCELLED tombstone, and AZ-8 makes the later Authorize refuse over it — so the coordinator must not dispatch, and the client gets 503 (crash point K13). The alternative, a fresh hold over a compensated operation, is double-reserving a customer's credit.

The outcome comes from billingcontract's own transition table, so this test proves the coordinator agrees with ADR-0001 rather than with the test author.

- `ids := &seqIDs{}`: The charge_event_id the coordinator is about to mint: the id source is deterministic, and the first two ids are execution_id then charge_event_id.
- `require.NoError(t, h.billing.Cancel(context.Background(), billingadmission.CancelRequest{`: A late Cancel for that key arrives before anything else.

### `TestReorder_DuplicateAuthorizeIsIdempotent`

TestReorder_DuplicateAuthorizeIsIdempotent: a retried Authorize over an existing ACTIVE hold returns the stored result rather than reserving twice.

- `res, err := h.billing.Authorize(context.Background(), billingadmission.AuthorizeRequest{`: The same operation again, as a transport retry would deliver it.

### `TestReorder_StrandThenCancelIsRefused`

TestReorder_StrandThenCancelIsRefused pins ADR-0001's answer for a Cancel arriving after the hold was stranded: 409 stranded_requires_resolution. A STRANDED hold is post-contact, and cancelling it would assert non-contact nobody established.

### `TestDispatch_CommitsDispatchingBeforeTheProviderCall`

TestDispatch_CommitsDispatchingBeforeTheProviderCall is AT-7, asserted as an ordering rather than as a pair of facts.

This transaction buys nothing except the ability to distinguish NEVER CONTACTED from UNKNOWN. Issuing the call first and recording afterwards makes every crash in the window look like a pre-contact crash, and therefore releasable, which is the leak the state exists to prevent.

- `require.NotNil(t, dec.Attempt.StaleAfter)`: AT-9: stale_after derives from the enforced maximum duration PLUS the skew allowance, and must not be shorter.
- `require.NotNil(t, dec.Attempt.EvidenceWindowUntil)`: AT-34: the evidence window starts at the transition into DISPATCHING.

### `TestDispatch_CommitsTheProviderChildBeforeTheCall`

TestDispatch_CommitsTheProviderChildBeforeTheCall is AT-7's argument applied one level down, and the ordering is the assertion.

The child used to be written only AFTER the provider replied. A crash in that window left core knowing the attempt was dispatched and holding no record of which provider was contacted or under what request identity — so the finalizer had something it must resolve and nothing to query with (AT-26).

- `childAtCallTime, _ = h.repo.ListProviders(ctx, dec.Attempt.ExecutionID)`: Read the children from INSIDE the call: this is the crash window.
- `kids, err := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)`: After acceptance the same child is ANNOTATED, not duplicated.
- `key2, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt,`: A fallback APPENDS a child and does not mint a new execution_id (AT-13). It has to SAY it is a fallback: the default is "retry", because minting a fresh key while an interaction is outstanding is the one of the two mistakes that costs the customer money.

### `TestDispatch_MarksAFailedChildRatherThanDeletingIt`

TestDispatch_MarksAFailedChildRatherThanDeletingIt. AT-14 makes a failed provider's cost platform loss rather than nothing, so the record is the evidence of what the platform absorbed — and it leaves the finalizer able to tell "tried and failed" from "never tried".

### `TestDispatch_OnlyTheCallerThatAppliedDispatchingCallsTheProvider`

TestDispatch_OnlyTheCallerThatAppliedDispatchingCallsTheProvider is a regression test for double dispatch.

Everywhere else an already-at-target transition is idempotent success, which is what makes crashed steps retryable. DISPATCHING is the exception, because the action it authorises is not idempotent: two callers both told "already dispatching, carry on" both issue the outbound call, and one authorization then covers two provider interactions the customer is charged for once.

- `stale := *dec.Attempt`: A second caller holding its own copy that still says ADMITTED.
- `require.Equal(t, billingcontract.AuthorizationActive,`: And the loser must NOT compensate — the winner is mid-flight, so cancelling its hold is exactly the revenue loss the claim exists to prevent.

### `TestDispatch_ARetryResumesTheCommittedRequestKey`

TestDispatch_ARetryResumesTheCommittedRequestKey is the case that costs the customer money.

OpenProviderCall used to decide "is this the first call?" from the caller's in-memory state and mint a new child and a NEW request key whenever that state was not ADMITTED. So a crash-retry from durable DISPATCHING called the provider under a fresh identity — and the key exists precisely so a provider that honours request idempotency cannot bill the generation twice (the AZ-6 argument applied to the provider). It also recorded two children for one interaction, which a settlement summing them would double-count.

- `first, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt, testPlan())`: The first caller opens the call and then dies: DISPATCHING is durable, the child is durable, and nothing resolved it.
- `h.clock.advance(3 * time.Minute)`: Past the AT-9 bound no caller can still be waiting on that call, so a retry may take it over. The clock is what says so — a crash is only distinguishable from a live request by elapsed time.

### `TestDispatch_TwoStaleRetriersRaceAndOnlyOneResumes`

TestDispatch_TwoStaleRetriersRaceAndOnlyOneResumes covers two stale retriers racing: only one resumes.

Resuming past the lease was still a READ-THEN-ACT: the caller compared the child's age, decided it was stale, and returned its committed key. Two retriers arriving after the bound therefore both decided they had won, and the schema's unique index cannot stop them because NEITHER APPENDS ANYTHING.

Two consequences, and the second is the one that surprises:

- at a provider that does not honour request idempotency that is two real generations billed against one credit authorization; and
- both then annotate the same child. RecordProviderOutcome requires it to still be DISPATCHING, so the loser's write matches zero rows, Dispatch reads that as "could not record PROVIDER_ACCEPTED" and STRANDS an attempt whose provider answered — turning a successful request into an UNCERTAIN row holding a customer's credit.

The interleaving is FORCED with a barrier: both retriers are held at the claim itself, so they race the write rather than the read before it. That is the only arrangement in which a read-then-act implementation reliably loses.

- `opened, err := h.coord.OpenProviderCall(context.Background(), dec.Attempt, testPlan())`: The first caller opens the call and dies without resolving it.
- `h.clock.advance(3 * time.Minute)`: Past the lease, so no caller can still be waiting on it and BOTH retriers are entitled to try.
- `barrier.Wait()`: both are here; now race the claim
- `own := *dec.Attempt`: Each retrier holds its OWN copy, as two handlers holding two Decisions would: the coordinator mutates the \*Attempt it is given.
- `require.Equal(t, billingcontract.AttemptProviderAccepted,`: The attempt must be PROVIDER_ACCEPTED, not UNCERTAIN. A losing retrier that had also called the provider would have raced the annotation and stranded a request that succeeded.
- `require.NotNil(t, kids[0].CallLeaseUntil)`: The winner refreshed the lease, which is what refused the loser and what refuses the next retrier for another full bound.

### `TestDispatch_ADuplicateWhileTheCallIsLiveIsRefused`

TestDispatch_ADuplicateWhileTheCallIsLiveIsRefused is the other half of the same discriminator.

Resuming is right for a retry and wrong for a duplicate: two callers issuing the same request concurrently is two real generations at any provider that does not honour request idempotency, and the customer is charged for one. Inside the AT-9 bound a caller may still be waiting, so the winner keeps the call.

- `require.Equal(t, billingcontract.AuthorizationActive,`: And the refusal must NOT compensate: the winner's call is in flight, so cancelling its hold is the revenue loss the refusal exists to prevent.

### `TestOpenProviderCall_RefusesEveryStateThatOwesNoProviderCall`

TestOpenProviderCall_RefusesEveryStateThatOwesNoProviderCall is the durable parent-state gate.

AppendProvider locked the parent and never looked at it, so a handler holding a stale ADMITTED copy could open a fresh provider call against an attempt that was UNCERTAIN (a hold the finalizer is resolving from the evidence it has already read), SETTLING (owned by a fence holder) or terminal (its single financial statement written). The state is read from the ROW, not from the caller's copy, because the caller's copy is exactly what is wrong in each case.

- `stale := *dec.Attempt`: The caller's copy still says ADMITTED, which is the whole hazard.

### `TestOpenProviderCall_FallbackMustBeDeclaredAndEarned`

TestOpenProviderCall_FallbackMustBeDeclaredAndEarned covers the four fallback rules together, because they are one rule seen from four sides: a second child is only lawful when a first interaction FINISHED.

- `h.clock.advance(3 * time.Minute)`: past the resume bound

### `TestOpenProviderCall_ADispatchingAttemptWithNoChildBelongsToItsWinner`

TestOpenProviderCall_ADispatchingAttemptWithNoChildBelongsToItsWinner closes the gap between the two S5 entry points.

MarkDispatching moves the attempt without opening a call, so DISPATCHING alone does not mean a provider was contacted. A second caller must not read that as "nothing in flight, I may open the first call": the winner of the transition is the one entitled to issue it, which is the entire point of making DISPATCHING winner-only.

### `TestDispatch_ProviderFailureStrandsAndNeverCancels`

TestDispatch_ProviderFailureStrandsAndNeverCancels is AT-8.

A client-side error proves this process saw no response; it does not prove no byte reached the provider. TLS-established-then-reset, balancer-accepted-then-dropped and read-timeout-after-write are indistinguishable from here, so the hold stays.

### `TestDispatch_MarkDispatchingFailureDoesNotCallTheProvider`

TestDispatch_MarkDispatchingFailureDoesNotCallTheProvider: if the durable record cannot be written, proceeding anyway is precisely the leak AT-7 prevents. The attempt is still pre-contact, so it compensates.

### `TestAbandonBeforeDispatch_RefusesPastTheDispatchBoundary`

TestAbandonBeforeDispatch_RefusesPastTheDispatchBoundary: AT-8 has no post-dispatch cancellation path at all, so a caller that asks for one is refused rather than served.

### `TestAbandonBeforeDispatch_CompensatesALocalRejection`

TestAbandonBeforeDispatch_CompensatesALocalRejection is the K12 local- post-authorize case: the handler decided not to dispatch after obtaining a hold.

### `TestCompensationRefusesToReleaseALiveHoldPastDispatch`

TestCompensationRefusesToReleaseALiveHoldPastDispatch is the money-leak test, and the specific interleaving matters — a nearby one passes for the wrong reason.

The caller's \*Attempt is a VALUE the coordinator handed back at admission time, and its in-memory State can be STALE. The compensation entry points guard on ProviderContactPossible(), which they evaluate against that copy: a stale ADMITTED reads as "pre-dispatch, safe to cancel" even when the row is durably DISPATCHING and the provider call is in flight.

At that moment the authorization is ACTIVE, and ADR-0001's table says ACTIVE + Cancel -> CANCELLED, 200. So billing RELEASES the hold, for a request it has no way to know core already dispatched. That is the leak AT-8 removes the DISPATCHING->CANCELLED edge to prevent, arriving through a stale pointer instead of a state machine edge.

Note what does NOT catch this: a variant where the row has already been STRANDED passes with or without the fix, because ADR-0001 answers STRANDED + Cancel with 409 stranded_requires_resolution and leaves the state alone. Relying on that would be relying on the PEER to refuse an operation core should never have sent — and the peer is a different codebase (B2).

- `require.NoError(t, h.coord.MarkDispatching(context.Background(), dec.Attempt))`: Commit DISPATCHING, as AT-7 requires before the outbound call. The hold is ACTIVE and the provider call is notionally in flight.
- `stale := *dec.Attempt`: A stale copy still claiming ADMITTED — what a handler holding the original Decision has after another path moved the row.
- `require.Equal(t, billingcontract.AuthorizationActive, h.billing.stateOf(chargeEventID),`: THE ASSERTION THAT MATTERS.

### `TestCompensationRefusesToReleaseAStrandedHold`

TestCompensationRefusesToReleaseAStrandedHold is the same guard one state later. It would pass without the guard too — the contract refuses STRANDED + Cancel — so it is here to pin that core does not even ATTEMPT the call, rather than to prove the hold survives.

### `TestCompensationNeverCancelsWithoutItsClaim`

TestCompensationNeverCancelsWithoutItsClaim covers the two answers only a DISAGREEING repository can give.

Neither is reachable through a correct implementation — the claim's predicate is exactly the pre-dispatch set — and that is precisely why they are worth pinning. The cancels below them are irreversible, so "the claim was refused but the row looks claimable" and "no claim, no row, no error" must both stop the compensation rather than being read as permission to continue. A nil row is also the shape that would panic rather than refuse.

### `TestAbandonVersusDispatchRace`

TestAbandonVersusDispatchRace: the compensation claim now precedes EVERY external cancellation, not just the reaper's.

AbandonBeforeDispatch read the state and then called billing, so a dispatcher could win ADMITTED -> DISPATCHING in between:

```text
abandon:    reads ADMITTED
abandon:    Cancel -> the customer's hold is RELEASED
dispatcher: wins ADMITTED -> DISPATCHING
dispatcher: calls the provider          <-- served with nothing reserved
abandon:    CANCELLED matches zero rows and gives up
```

No ordering of the compensator's own steps fixes it, because releasing last would write CANCELLED while the hold was live — a false terminal statement under AT-8. Only a claim committed before anything external does.

Both orderings are FORCED rather than hoped for, and each one blocks the loser at the exact instant that used to be unprotected.

- `claimCommitted := make(chan struct{})`: The dispatcher runs at the instant the compensation is about to release the hold: the claim is committed, nothing external has happened yet.
- `stale := *dec.Attempt`: A handler holding the original Decision. Nothing in its own copy says anything is wrong. The copy is made BEFORE the goroutine starts because the coordinator mutates the \*Attempt it is given — two concurrent callers each hold their own, exactly as two handlers holding two Decisions would.
- `h.billing.beforeCancel = func() {`: The hook is deliberately NOT reentrant: if the dispatcher ever starts compensating an attempt the claim-holder owns, this panics on the second Cancel rather than quietly passing.
- `<-dispatcherDone`: hold the compensator here until the dispatcher has tried
- `stale := *dec.Attempt`: The compensator's own copy, made before the goroutine starts: the coordinator mutates the \*Attempt it is given, so the two callers must not share one — as two handlers holding two Decisions would not.
- `h.repo.beforeClaimOne = func() { <-dispatched }`: The compensator is held on its way to the claim, so the dispatcher wins the transition and issues the call first.

### `TestCompensationIgnoresAStaleCopyOfATerminalAttempt`

TestCompensationDecidesFromTheDurableRowNotTheCaller'sCopy covers the same mechanism from the other direction: a stale copy that claims a state the row has already LEFT for a terminal one must not produce a second compensation.

- `stale := *dec.Attempt`: A stale copy still claiming ADMITTED.

### `TestCompensationDefersWhenTheDurableStateCannotBeRead`

TestCompensationDefersWhenTheDurableStateCannotBeRead. Without the durable state there is no safe action — cancelling might release a served request's hold, doing nothing might orphan one — so the honest answer is to defer to the reaper, which retries from the row.

### `TestAdmit_RefusesToRunInsideATransaction`

TestAdmit_RefusesToRunInsideATransaction enforces AT-31, and the failure it prevents is the worst outcome in the saga — worse than any crash point, because every one of those leaves either a row or no hold.

The unit of work reuses an ambient transaction FLATLY (no savepoint), so a coordinator running inside somebody else's transaction would not commit the attempt row when its opening unit of work returned — the commit belongs to the outer owner — and would then issue the Authorize anyway. An outer rollback after that leaves billing holding an ACTIVE authorization for an attempt row that never existed: no durable charge_event_id, no row for the reaper to find, and a customer's credit orphaned with nothing on either side able to release it.

- `var inner error`: A context that already carries a transaction, as a caller that wrapped Admit in its own unit of work would produce.

### `TestAmbientTransactionIsRefusedAtEveryExternalBoundary`

TestAmbientTransactionIsRefusedAtEveryExternalBoundary pins the case its name states.

The Admit-side rejection was correctly placed but it was not enough. A handler can admit outside a transaction and then open one around the provider call — a handler that writes its own request log, say. The unit of work reuses an ambient transaction FLATLY (no savepoint), so inside one DISPATCHING and the provider child are NOT durable when the outbound call is issued. An outer rollback then restores durable ADMITTED after the provider was served, and from the row alone non-contact looks structural — so the reaper is entitled to cancel the hold for a request that was answered. That is the leak DISPATCHING costs a transaction to prevent, arriving through the transaction itself.

Every boundary that performs an irreversible external action is covered, and each one asserts the sentinel rather than an error string: a caller has to be able to tell this refusal from a state conflict.

- `admitted := func(t *testing.T) *harness {`: The attempt used by the post-admission boundaries is admitted OUTSIDE any transaction, so each subtest exercises only its own boundary.
- `return h.coord.Dispatch(txCtx, billingadmission.Decision{Proceed: true, Bypassed: true},`: Mode DISABLED writes no bookkeeping, so the rejection buys nothing here — but a guard that only exists once billing is switched on is a guard nobody has run.
- `for _, e := range h.log.all()[billingCallsBefore:] {`: Nothing may have been sent to billing either: the events after the transaction opened are only the begin/commit of the fake's own log.

## fakes_test.go

### `eventLog`

eventLog records the ORDER of the things that happened, across every fake.

Order is what most of these tests are actually about. "DISPATCHING was committed" and "the provider was called" both happening is not the property AT-7 asks for; the property is that the first happened before the second, and only a shared, ordered log can assert that.

### `eventLog.indexOf`

indexOf returns the position of the first event with the given prefix, or -1.

### `seqIDs`

seqIDs mints deterministic uuids. A crash-matrix test that cannot name the charge_event_id it is compensating cannot assert anything about idempotency, so the ids are predictable by construction.

### `seqIDs.NewUUID`

- `u[6] = (u[6] & 0x0f) | 0x40`: Set the version/variant bits so the value is a well-formed v4-shaped uuid, which matters because the real column is typed uuid.

### `txKey`

txKey marks a context as being inside the fake's transaction, so the fake repository can assert that Insert and Reserve really did run under one.

### `fakeUOW.failCommit`

failCommit makes the outermost Within return an error after fn succeeded, modelling crash point K0: the opening transaction never committed.

### `fakeUOW.InTransaction`

InTransaction mirrors the real adapter: it reports whether the context already carries a transaction, which is what lets the coordinator enforce AT-31.

### `fakeUOW.Within`

- `return fn(ctx)`: Flat reuse, matching transaction.Database.WithinTransaction.
- `u.log.add("tx:begin")`: No nesting counter: two concurrent callers each open their own transaction, so a shared depth field would be a data race that says nothing (nothing read it).

### `fakeRepo`

fakeRepo is an in-memory attempt store that enforces the SAME rules the database does: born states, the contract's edge set, fence monotonicity, terminal immutability, and the fence predicate on guarded writes.

Reimplementing the guards is the point. A permissive fake would let the coordinator make an illegal move and the test would still pass, so the fake is written to fail exactly where the schema's triggers fail.

### `fakeRepo.failInsert`

failInsert models a crash before the opening transaction commits.

### `fakeRepo.failApplyTo`

failApplyTo makes the transition INTO this state fail, for the "could not record admission" branches.

### `fakeRepo.failGet`

failGet makes Get and the single-attempt claim fail, so a test can drive the "durable state unreadable" branch of the compensation.

### `fakeRepo.beforeClaimOne`

beforeClaimOne runs before the single-attempt compensation claim, OUTSIDE the lock, so a test can force the compensator-versus-dispatcher interleaving rather than hope for it.

### `fakeRepo.claimOneOverride`

claimOneOverride replaces the single-attempt claim's answer.

It exists to drive the answers only a DISAGREEING repository can give — a refusal on a row the predicate should have granted, or no row, no claim and no error at all. Those branches cannot be reached through a correct implementation, and a compensation that treated either as permission to proceed would run the irreversible cancels without the claim that makes them safe, which is the whole defect the claim exists to fix.

### `fakeRepo.beforeClaimProviderCall`

beforeClaimProviderCall runs before the provider-call takeover, OUTSIDE the lock, so a test can stand two retriers at that line together.

### `fakeRepo.Insert`

- `return fmt.Errorf("fake: Insert ran outside a transaction, violating AT-6")`: AT-6: the attempt row and the usage-limit reservation are committed by the SAME transaction. An insert outside one is the bug this catches.

### `fakeRepo.Apply`

- `if t.HeldFenceToken != nil && *t.HeldFenceToken != row.SettlementFenceToken {`: Fence before state, mirroring the real repository: a fenced-out worker must abort rather than be told "already done" (AT-24).
- `if t.RequireNoCompensationClaim && row.CompensationClaimedAt != nil {`: A claimed attempt is refused: the compensation owns it and its hold may already be gone, so a transition leading to a provider call must not win.
- `r.log.add("attempt:already %s", t.To)`: Idempotent: a retried step finds the work already done.

### `fakeRepo.forceState`

forceState stages a durable state directly, bypassing the edge set.

It is for STAGING a row a test needs to observe from, never for exercising a transition. Several of the states tests need to stage are unreachable from ADMITTED through legal edges (SETTLED, for one), and walking the machine to get there would make the test about the walk rather than about the thing under test — while a test that could not stage them at all would simply not cover them.

### `fakeRepo.ClaimForCompensation`

- `if !row.CreatedAt.Before(c.Now.Add(-c.MinAge)) {`: MinAge: a younger attempt is a LIVE request, not an abandoned one. Without this the reaper races the handler that is about to dispatch it.
- `if row.CompensationClaimedAt == nil {`: Claim it, exactly as the real UPDATE ... RETURNING does.

### `fakeRepo.ClaimOneForCompensation`

ClaimOneForCompensation mirrors the real single-statement claim: the state predicate is the pre-dispatch set, the claim instant and the owner are write-once, and a refusal still returns the row so the caller can decide what the durable state owes.

- `r.beforeClaimOne()`: Outside the lock, so a test can force the interleaving that matters: a dispatcher winning ADMITTED -> DISPATCHING while a compensator is on its way to the claim.

### `fakeRepo.ListFinalizable`

ListFinalizable is the C2 finalizer's query. These tests exercise ADMISSION, so the fake answers "nothing to finalize" rather than duplicating the state filter the real repository and the finalizer's own tests already cover.

### `fakeRepo.AppendProvider`

AppendProvider mirrors the real repository's two durable guards, because a permissive fake would let the coordinator append a child the database refuses and the test would still pass.

- the LOCKED PARENT STATE is validated (the schema's trigger): a child records a provider call, and one appended to an UNCERTAIN, SETTLING or terminal attempt is an interaction the settlement either never accounts for or has already closed.
- at most ONE unresolved child per attempt (the schema's partial unique index): two DISPATCHING children are either two simultaneous calls under one authorization or a retry that minted a second identity for one call.

### `fakeRepo.ClaimStaleProviderCall`

ClaimStaleProviderCall mirrors the real conditional update, predicate for predicate. It has to: the whole property under test is that exactly ONE of several retriers past the lease can win, and a fake that granted every claim would let the coordinator issue duplicate provider calls with the test green.

- `r.beforeClaimProviderCall()`: Outside the lock, so a test can stand two retriers at this line together and make them race the claim itself rather than the read before it.
- `return nil, false, nil`: Still owned. Includes the lease the WINNER of this race just wrote, which is what refuses everybody else.

### `fakeRepo.RecordProviderOutcome`

RecordProviderOutcome mirrors the real predicate: only a DISPATCHING child may be resolved, so a retried annotation matches nothing rather than overwriting a resolution.

### `fakeBilling`

fakeBilling is a billing peer implemented ON TOP OF the contract's own authorization transition table.

That is deliberate and it is what makes the reordering tests meaningful. If the fake encoded my own idea of what a Cancel-before-Authorize should do, the test would prove the coordinator agrees with me. Driving it through billingcontract.TransitionAuthorization proves the coordinator agrees with ADR-0001 — including the parts I would not have thought to write, such as Authorize over a cancellation tombstone answering 409 authorization_cancelled (AZ-8) rather than creating a fresh hold.

### `fakeBilling.authorizeErr`

authorizeErr, when set, is returned instead of contacting the fake's state machine — modelling crash point K2, where the request may or may not have landed. landsAnyway says whether it landed despite the error.

### `fakeBilling.refuse`

refuse makes Authorize answer with a refusal rather than a grant.

### `fakeBilling.cancelErr`

cancelErr makes compensation fail, so the test can assert the attempt is left non-terminal.

### `fakeBilling.strandErr`

strandErr makes the Strand call fail, so the test can drive the durable strand-obligation path.

### `fakeBilling.currency`

currency is what the grant claims to be denominated in. It defaults to the coordinator's own so the happy path works, and a test overrides it to drive the mismatch: a ceiling in another currency does not bound the request, and every later comparison against it would be arithmetic between two units.

### `fakeBilling.beforeCancel`

beforeCancel runs at the instant before the hold is released — after the compensation claim is committed and before anything irreversible. It is where a test stands the dispatcher up, because that instant is where the race used to be lost.

### `fakeBilling.apply`

apply drives one operation through the contract's transition table.

### `fakeBilling.Authorize`

- `b.apply(req.ChargeEventID, billingcontract.OpAuthorize)`: The hold WAS created; only the response was lost. This is the case a speculative Cancel has to clean up.
- `return billingadmission.AuthorizeResult{`: AZ-8 / crash point K13: Authorize over a cancellation tombstone. Core MUST NOT dispatch, and the client gets 503 — never a fresh hold.

### `fakeLimits.group`

group is the reservation group id handed back. Empty models a route with no policy in force, which is the CREATED-versus-LIMIT_RESERVED distinction.

### `fakeLimits.refuse`

refuse makes the reservation answer "not allowed" with a typed error.

### `fakeLimits.cancelErr`

cancelErr makes the compensation fail.

### `harness.dec`

dec is the decision the last admit() produced, so a table-driven test can build an admitted attempt in one place and reach it from the case body.

### `harness.admit`

admit runs Admit OUTSIDE any transaction and remembers the decision.

### `harness.decisionFor`

decisionFor returns the remembered decision.

### `newHarnessWithConfig`

newHarnessWithConfig is newHarness with the coordinator's knobs supplied, for the C1 tests that drive the per-subject exposure caps — those are off by default (zero means "no cap"), so a test that wants one has to say so.

### `fakeStatus`

fakeStatus is the ADR-0001 §10 status-lease source. The zero value answers ErrNoStatusSource-shaped failure, so a test that does not set a lease sees the fail-closed behaviour AT-5 requires rather than an accidental free admission.

### `fakeBreaker`

fakeBreaker reports whichever triples a test has tripped.

### `fakeBreaker.mu`

mu guards everything below. The breaker port is read from the DISPATCH path, which the concurrent-retrier tests exercise from several goroutines at once — so an unsynchronised fake makes `go test -race` unusable for this package and hides any real race behind its own.

### `fakeBreaker.err`

err makes the breaker's state UNKNOWN, which must fail the admission closed rather than admit — the whole reason Tripped returns an error.

### `fakeExposure`

fakeExposure reports a fixed outstanding exposure.

### `testPlan`

testPlan is the provider plan every dispatch test uses.

### `newTestReaper`

newTestReaper builds a reaper whose claim window is wide open, so a test that is not specifically about the minimum-age floor does not have to advance the clock past it. Tests that DO exercise the floor set MinAge explicitly.

## reaper_test.go

### `recoveryOpFor`

recoveryOpFor projects one authorization operation onto the reaper's vocabulary. Capture and Release are RESOLUTIONS: they need the fence and provider evidence, so they are the finalizer's work and the reaper's answer is "leave it alone".

### `allowedRecoveriesByState`

allowedRecoveriesByState derives, from the WHOLE lattice, the set of recovery ops the ADR sanctions for each attempt state.

It is keyed on state rather than on crash point deliberately, and that is the faithful reading rather than a convenience. AT-33 requires the recovery to be derivable from the ROW, so every crash point that recovers at the same state must accept the same answer — and several states carry more than one crash point:

- LIMIT_RESERVED is K1 (nothing owed), K2 (Cancel), K12 (Cancel) and K13 (nothing owed, the hold is already a tombstone). The row cannot tell them apart, which is why ADR-0002 K1's own note says the reaper "MAY send Cancel harmlessly (creates a tombstone)". A Cancel is correct for all four.
- PROVIDER_ACCEPTED is K6/K7/K14 (a first resolution) and K15-PROVIDER_ACCEPTED (Strand, then per resolution). AT-32a makes both correct: STRANDED is ACTIVE with an alarm attached, not a different financial state, so stranding is a precursor to the resolution rather than an alternative to it.

So the assertion is membership in the sanctioned set, plus the two hard invariants asserted separately below. A single expected value per crash point would be asserting something the ADR does not say.

- `out[cp.Recovered][billingadmission.RecoveryNone] = true`: Nothing is REQUIRED. RecoveryNone is obviously allowed; a Cancel is too, when the state is one where non-contact is structural, because Cancel over an absent or already-terminal authorization is a no-op that returns the stored result (AZ-7, ADR-0002 K1's note).

### `TestRecoveryFor_MatchesTheContractLattice`

TestRecoveryFor_MatchesTheContractLattice is the kill-matrix cross-check: for every crash point ADR-0002 §7 enumerates, the recovery this package derives from the attempt row must be one the ADR's own table sanctions for that row.

Driving it from billingcontract.CompensationLattice() rather than from a local copy is what makes it a check instead of a restatement. If the ADR gains a crash point, or changes one's compensation, this test fails until the reaper is brought back into line — which is the only way a table in a document and a switch statement in Go stay the same thing.

Each state is exercised at BOTH sides of its deadline, because staleness is part of the row (AT-9) and the two post-dispatch states legitimately answer differently on each side.

- `continue`: K0: the opening transaction never committed, so there is no row for the reaper to read. Nothing to derive.
- `if rec.Op == billingadmission.RecoveryNone {`: RecoveryNone is always permitted for a row that is not yet due: the reaper declining to act on a live request is not a compensation the ADR forbids, it is the absence of one.

### `TestRecoveryFor_CoversEveryContractState`

TestRecoveryFor_CoversEveryContractState is the totality check plus the two hard invariants. AT-33 says the recovery must be derivable from the row alone, which is only true if every state the contract can produce has an answer.

- `if st.ProviderContactPossible() && !st.IsTerminal() {`: The pivot: a state where the provider may have been contacted must never recover by cancelling (AT-8). This is the invariant a wrong answer here would violate, and it is worth more than any single crash-point comparison.
- `if !st.ProviderContactPossible() && !st.IsTerminal() {`: And the converse: a pre-dispatch state must never strand, which would retain a hold that is provably releasable.

### `TestRecoveryFor_LiveRequestsAreLeftAlone`

TestRecoveryFor_LiveRequestsAreLeftAlone pins the staleness gate. Without it the reaper either strands healthy in-flight generations — the operator-queue flood AT-9 warns about — or never reaches the AT-9 PROVIDER_ACCEPTED -> UNCERTAIN edge at all, leaving a wedged row holding a customer's credit with no alarm on it.

- `for _, st := range []billingcontract.AttemptState{`: The two states ADR-0002 §2 conditions on "stale".
- `for _, deadline := range []*time.Time{&past, &future} {`: SETTLING is deliberately NOT in that list. Its UNCERTAIN edge is conditioned on "finalizer could not determine an outcome" — a judgement only the fence holder can make — and K11's recovery is a fence takeover, not an outside write. Stranding it from the reaper would be the second unfenced writer AT-I11 excludes.

### `TestRecoveryFor_UnknownStateFailsClosed`

TestRecoveryFor_UnknownStateFailsClosed: guessing would mean choosing between releasing a live hold and holding a customer's credit for a request that never ran, and neither is a choice a default is entitled to make.

### `TestReaper_CompensatesThePreDispatchBacklog`

TestReaper_CompensatesThePreDispatchBacklog covers K1/K2: attempts whose admission never completed are cancelled, releasing both the hold and the reservation. The reservation group is read off the ROW, which is exactly why AT-33 requires it to live there.

- `h.repo.failApplyTo = billingcontract.AttemptAdmitted`: Admit two attempts and leave them stranded pre-admission by making the ADMITTED write fail without a compensation path (cancel also fails), so the rows survive for the reaper.
- `h.billing.cancelErr = nil`: Billing comes back and the backoff elapses.
- `require.Contains(t, h.limits.cancelled, "grp-1")`: The reservation is cancelled TWICE — once by the failed compensation during Admit (the limit side succeeded; only the billing side failed) and once by the reaper's retry. That is expected and it is why LimitReserver.Cancel is documented as MUST-be-idempotent: the compensation retries as a whole rather than tracking which half already landed, because per-side success flags on the row would be two more pieces of state that can disagree with reality.

### `TestReaper_RespectsTheStoredBackoff`

TestReaper_RespectsTheStoredBackoff: the schedule lives on the row so a restart cannot forget it, and a sweep that ignored it would hammer a peer that is already known to be failing.

- `res, err := reaper.Sweep(context.Background())`: Still inside the backoff window: the row is not even listed.

### `TestReaper_StrandsStaleDispatchingAttempts`

TestReaper_StrandsStaleDispatchingAttempts covers K4/K5. It never cancels: a stale DISPATCHING row is a request the provider may well have served.

- `h.clock.advance(3 * time.Minute)`: Past stale_after (AT-9: max request duration plus the skew allowance).

### `TestReaper_LeavesALiveProviderAcceptedAlone`

TestReaper_LeavesALiveProviderAcceptedAlone: inside its deadline a PROVIDER_ACCEPTED attempt is a running generation, and touching it would raise an alarm on a healthy request — and be a second unfenced writer on a row whose whole protection is that exactly one fence holder writes (AT-I11).

- `h.clock.advance(30 * time.Second)`: Well inside stale_after (2m + 30s skew).

### `TestReaper_StrandsAStaleProviderAccepted`

TestReaper_StrandsAStaleProviderAccepted is crash point K15-PROVIDER_ACCEPTED. Past the AT-9 deadline the hold is RETAINED and an alarm raised — the row moves to UNCERTAIN, which AT-11 says must carry an open alert until resolved. The finalizer still resolves it from the provider evidence the child record preserves; AT-32a is what makes stranding a precursor rather than an alternative.

- `kids, err := h.repo.ListProviders(context.Background(), dec.Attempt.ExecutionID)`: The provider evidence survives the strand: it is what the finalizer re-derives from (AT-13, AT-26).

### `TestReaper_UncertainIsNotSweptAgain`

TestReaper_UncertainIsNotSweptAgain: AT-34 gives UNCERTAIN exactly one resolution, and it belongs to the finalizer inside the evidence window. A reaper that re-stranded it would produce a second alarm for one hold.

### `TestReaper_ReportsTheUncertainBacklogEveryPass`

TestReaper_ReportsTheUncertainBacklogEveryPass discharges AT-11: UNCERTAIN is NOT terminal and "MUST carry an open alert until resolved".

Each UNCERTAIN row is a customer's credit held on the billing side, and C0 ships no finalizer to resolve them (that is C2). So the backlog is reported on EVERY pass, not only when the sweep moved something — a count that appeared once and then went quiet would let the backlog grow unwatched, which is the one outcome the number exists to prevent.

- `res, err = reaper.Sweep(context.Background())`: Reported even though this pass moves nothing: the rows are UNCERTAIN, which ListStale excludes, so a sweep-triggered count would never see them.

### `TestStrandAfterDispatch_RefusesATerminalAttempt`

TestStrandAfterDispatch_RefusesATerminalAttempt.

ProviderContactPossible() is true for SETTLED and CANCELLED — correctly, both are past the dispatch boundary — so a contact check ALONE would let a settled attempt through and send a Strand for money already resolved. No caller can reach that today, which is exactly why the guard belongs in the method rather than in each call site.

### `TestAbandonBeforeDispatch_RefusesATerminalAttempt`

TestAbandonBeforeDispatch_RefusesATerminalAttempt: a terminal attempt has already been compensated or settled, and cancelling a SETTLED one would try to release a hold whose resolution is already recorded.

### `TestReaper_ClaimBlocksTheDispatcherRace`

TestReaper_ClaimBlocksTheDispatcherRace is the interleaving that loses revenue.

Compensation performs irreversible external calls — release the hold, release the reservation — and only then writes CANCELLED with a conditional update. A dispatcher can win ADMITTED -> DISPATCHING in between:

```text
reaper:     reads ADMITTED
reaper:     Cancel -> the hold is RELEASED
dispatcher: ADMITTED -> DISPATCHING (wins)
dispatcher: calls the provider        <-- served with nothing reserved
reaper:     CANCELLED matches zero rows, gives up
```

No ordering of the reaper's own steps fixes it: releasing last would instead write CANCELLED while the hold was still live, which AT-8 makes a false terminal statement. The fix is a claim committed BEFORE anything external, and a dispatcher that refuses a claimed attempt.

- `h.clock.advance(20 * time.Minute)`: Age the attempt past the claim floor so it is genuinely eligible.
- `reaper := newTestReaper(h)`: The reaper claims and compensates it.
- `stale := *dec.Attempt`: Now a handler holding the original Decision tries to dispatch. Its in-memory copy still says ADMITTED, so nothing in its own state stops it.

### `TestReaper_DoesNotClaimALiveAdmission`

TestReaper_DoesNotClaimALiveAdmission is the other half of the same fix, and without it the claim would make things WORSE rather than better.

A freshly-admitted attempt sits at ADMITTED for the microseconds between two writes, and its compensation_next_at is NULL — so a reaper with no minimum age treats every in-flight admission as abandoned, claims it, cancels its hold, and leaves the handler about to dispatch. A crash is only distinguishable from a live request by elapsed time, so elapsed time is what the claim keys on.

- `reaper := billingadmission.NewReaper(h.coord, 10, "test-reaper", time.Minute, 0)`: A reaper with the production floor: MaxRequestDuration + skew (2m30s here).
- `h.clock.advance(2 * time.Second)`: The attempt is seconds old. It is LIVE.
- `require.NoError(t, h.coord.Dispatch(context.Background(), dec, testPlan(),`: The handler dispatches successfully, as it was always going to.
- `h.clock.advance(20 * time.Minute)`: Past the floor, an abandoned attempt IS claimed — the floor delays recovery, it does not disable it.

### `TestReaper_ExpiredClaimIsTakenOver`

TestReaper_ExpiredClaimIsTakenOver: a compensator that crashed mid-cancel must not leave the attempt stuck. The lease expiring is what lets the next reaper re-run the idempotent cancels.

- `h.billing.cancelErr = nil`: Billing recovers, the lease expires, and a DIFFERENT worker takes over.

### `TestReaper_RetriesAnUnacknowledgedStrand`

TestReaper_RetriesAnUnacknowledgedStrand.

The local UNCERTAIN transition and the billing-side alarm are two different facts, and the first succeeding does not make the second true. An UNCERTAIN attempt whose Strand never landed is a hold billing still believes is ordinary ACTIVE — no alarm, nothing in its operator queue, nothing to distinguish it from a healthy reservation. And the reaper's recovery for an UNCERTAIN row is "finalize", never "strand again", so before this fix nothing would ever retry.

- `h.billing.strandErr = errors.New("billing unreachable")`: The Strand call fails.
- `h.billing.strandErr = nil`: Billing recovers. The reaper retries.

### `TestReaper_StrandRetryKeepsTryingUntilAcknowledged`

TestReaper_StrandRetryKeepsTryingUntilAcknowledged: a retry that fails again must leave the obligation in place. Discharging it on failure would be the original bug with extra steps.

### `TestReaper_OneWedgedAttemptDoesNotStopThePass`

TestReaper_OneWedgedAttemptDoesNotStopThePass: per-attempt failures are recorded on the attempt and the sweep continues, because one stuck row must not stop every other hold from being released.
