# tokevo-services/services/core/internal/handlers/inference/creditgate: tests

## budget_test.go

The p99 pre-flight budget (C1 gate)

The design states the budget as a SHAPE rather than a number: "pre-flight = one billing RTT + one core INSERT (the path already writes limit reservations); measured p99 gates in C1/C2". A latency number measured on a laptop against an httptest server is not a production p99 and pretending otherwise would be worse than measuring nothing, so what is asserted here is the shape, plus a wall-clock ceiling generous enough to be meaningful only as a regression alarm.

THE THREE BOUNDS, and why each is the one that matters:

1. THE DEFAULT DEPLOYMENT PAYS NOTHING. With the DISABLED ceiling the gate performs one predicate call and one UUID mint: no peer, no catalog read, no row. Documented budget: under 20µs per admission, which is ~2 orders of magnitude of headroom over the measured cost and would only fail if someone added I/O to that path.
2. ONE BILLING RTT PER ADMISSION, NOT TWO. The activation state and the status lease come from ONE cached snapshot, so an enforcing admission makes exactly one Authorize call and — after the first request warms the cache — zero status calls. That is the assertion that keeps §4.3's stated shape true; a refactor that split the status read back out would double the pre-flight cost of every free request and this test is what would catch it.
3. THE CACHE ACTUALLY CACHES. N requests must not produce N status reads. This is asserted as a RATIO rather than a latency, because it is the property that determines the p99 rather than the mean: a cache that missed on every hundredth request would look fine in an average and put a full RTT into the tail.

Latencies are reported by the benchmarks below for a human to read; the test gates on the counts, which are deterministic.

### `budgetPerBypassedAdmission`

budgetPerBypassedAdmission is the documented wall-clock ceiling for the pre-billing path. It is deliberately loose: the point is to fail if the branch grows a database read or an HTTP call, not to measure a machine.

### `TestBudget_DisabledCeilingCostsAlmostNothing`

TestBudget_DisabledCeilingCostsAlmostNothing pins bound (1).

It measures the GATE, not the gin round trip, by calling Admit directly against a request context: the surrounding HTTP machinery costs an order of magnitude more than the gate does, so including it would make the budget a measurement of gin and would not fail if the gate grew a database read.

- `_, err := r.gate.Admit(ctx, c, build(c))`: One warm-up so the first call's lazily-initialised structures are not in the measured window.

### `TestBudget_OneBillingRTTPerAdmission`

TestBudget_OneBillingRTTPerAdmission pins bounds (2) and (3).

### `TestBudget_FreeAdmissionMakesNoBillingCallAtAll`

TestBudget_FreeAdmissionMakesNoBillingCallAtAll is the free path's own budget. A free model needs no hold, so after the cache is warm it costs one core INSERT and nothing else — which is the whole reason ADR-0001 §10 leases exist.

### `BenchmarkAdmission_Bypassed`

BenchmarkAdmission_Bypassed reports the pre-billing path's cost: what a deployment that has never enabled billing pays for the gate being compiled in.

### `BenchmarkAdmission_Enforced`

BenchmarkAdmission_Enforced reports the enforcing path's cost including the billing RTT — which is a LOCAL httptest round trip, so the absolute number is not a production p99. The useful signal is its ratio to the bypassed benchmark: that ratio is the cost billing adds to the pre-flight, and §4.3's budget is a statement about the shape of that cost (one RTT plus one INSERT) rather than about a millisecond count.

- `r.post(b, "/chat")`: Warm the activation cache, so the benchmark measures the steady state rather than the first request's extra RTT.

### `BenchmarkAdmission_FreeStatusApproved`

BenchmarkAdmission_FreeStatusApproved reports the free path, which after the first request makes NO billing call at all — the property §10's leases exist to buy.

## byok_row_test.go

### `TestRow_OrgKeyIsServedWithAnEmptyWalletAndNothingReachesBilling`

TestRow_OrgKeyIsServedWithAnEmptyWalletAndNothingReachesBilling is bring your own key's money rule at the gate: an ENFORCED organization that is out of credit is refused 402 on Tokevo capacity, but the SAME request served by the organization's own provider key (ChargeExempt) is admitted without billing being asked anything — no authorization, no hold, no attempt row — because the upstream bills the organization directly.

### `TestRow_OrgKeyReservationIsMarkedForBudgets`

TestRow_OrgKeyReservationIsMarkedForBudgets: the org key's request is still reserved against budgets, and marked as key-served, so a budget that caps only Tokevo-charged spend (usage_limit_policies.exclude_org_key) skips it.

## cost_test.go

What `usage.cost` says, per admission kind (ADR-0002 AT-30, AT-4)

The gate is the ONE place that turns four tagged money fields into the single public figure, so the semantics are asserted here rather than five times over in the producers. Three answers, and the middle two are the ones a careless reading collapses:

```text
CREDIT_AUTHORIZED, settled   → "final",      cost = customer_charge
CREDIT_AUTHORIZED, unsettled → "pending",    NO cost at all
SHADOW / FREE / bypassed     → "not_billed", cost = 0 + a rated estimate
```

Collapsing the second into `cost: 0` tells a customer they were charged nothing for a generation the finalizer is about to settle. Collapsing the third into "final" tells an org that is not enrolled that it was billed — and AT-4 says it never will be.

### `TestASettledCaptureReportsTheCustomerCharge`

TestASettledCaptureReportsTheCustomerCharge is the ordinary billable answer.

The assertion is that the reported figure equals the RESOLUTION's customer_charge and not its rated_actual — the two diverge whenever a capture is capped at the authorized ceiling (AT-28d), and publishing the larger one would show a customer a figure bigger than the one they were debited.

- `require.NotContains(t, string(mustJSON(t, report.Cost)), "estimated_cost")`: And the estimate member is absent: on a billable generation the rated figure is not the customer's business, because it is not what they paid.

### `TestAFailedSettlementReportsPendingWithNoFigure`

TestAFailedSettlementReportsPendingWithNoFigure is the second answer. The charge is genuinely undecided — the fenced finalizer will decide it — so the response says so instead of publishing a zero that is about to become false.

- `fenceOut(t, r, &ticket, 99)`: A finalizer takes the fence and records nothing: the AT-24 case where this handler's evidence is lost and no resolution exists.

### `TestAShadowAttemptIsNotBilledAndCarriesItsRatedEstimate`

TestAShadowAttemptIsNotBilledAndCarriesItsRatedEstimate is the third answer, and the one the plan calls out by name: an unenrolled or SHADOW org gets the rated estimate under a distinguishing member.

The charge is published as a real zero because it IS zero and AT-4 makes that permanent — no backfill, no repair command, no reconciliation converts a shadow attempt into a debit.

### `TestABypassedRequestReportsTheAnalyticsEstimate`

TestABypassedRequestReportsTheAnalyticsEstimate covers the fourth shape, which has no attempt at all: billing off process-wide, or an org billing reports as DISABLED.

The figure must be the SAME one `token_usage.estimated_cost_usd` receives. Deriving the customer-facing number from a different calculation would make the response and the analytics row disagree about a request whose entire point is that neither is a charge.

### `TestAnUnmeasuredBypassedRequestPublishesNoEstimate`

TestAnUnmeasuredBypassedRequestPublishesNoEstimate keeps "we never priced it" distinct from "it priced to nothing": a provider that reported no usage leaves this path nothing to estimate from, and the pre-billing recorder wrote no row for it either.

### `TestTheGenerationIDIsPublishedOnAdmission`

TestTheGenerationIDIsPublishedOnAdmission is the "returned in response metadata", asserted at the seam every producer shares — including the two that have no body member to carry it (passthrough, the direct Anthropic stream).

### `TestAZeroTicketPublishesNoGenerationID`

TestAZeroTicketPublishesNoGenerationID — a rendered all-zeroes uuid looks exactly like an id, and a client that stored one would query a generation that can never exist.

### `TestReservationSettledByBillingFollowsAdmission`

TestReservationSettledByBillingFollowsAdmission: a bypassed ticket has no attempt, so no settlement will ever finalize its usage-limit reservation and the producer must; an admitted one is settled — by the tail, by the response path, or by the fenced finalizer — and a producer that finalized it at the admission estimate first made the finalizer's figure unwritable (FinalizeReservationGroup touches only `reserved` rows).

## fallback_test.go

DispatchFallback: the second provider, against the first one's hold

DispatchFallback re-prices the request for the provider it is falling back TO and refuses when that ceiling exceeds the hold the attempt already froze. It is new money logic reached from chat_handler.go and messages_handler.go, and until these tests it had no coverage at all — which matters because the two ways to get the comparison wrong fail in opposite and equally expensive directions:

- Inverted or absent, a dearer fallback is served on a hold that never covered it. AT-28d caps the customer debit at the authorized amount and the excess becomes platform loss, on every fallback, with no breaker trip that names the provider responsible.
- Too strict, and every legitimate fallback is blocked. The primary has already failed by the time this runs, so over-refusing here turns a recoverable upstream 429 into a hard error for the caller — an availability regression on exactly the path that exists to prevent one.

So both branches are pinned, and so is the boundary between them.

### `fallbackProbe`

fallbackProbe records what DispatchFallback did.

It captures the error VALUE rather than a rendered body because the contract is errors.Is(err, ErrFallbackExceedsHold) — that sentinel is what the producers branch on, and a test that matched on message text would pass against a handler that returned the right words with the wrong type.

### `fallbackProbe.primaryFails`

primaryFails makes the first provider call return an error, which is what really happens before a fallback. It is OFF for the hold-comparison tests, and TestDispatchFallback_AfterAFailedPrimaryIsRefusedByTheStateMachine below is why: a failed primary strands the attempt UNCERTAIN, and the coordinator then refuses to open ANY further call — so a test that failed the primary would never reach the ceiling comparison it means to be testing, and would pass for the wrong reason.

### `rig.mountFallback`

mountFallback registers a producer shaped like the real fallback path: admit, contact the primary, then offer the SAME ticket to DispatchFallback.

It goes through a mounted route rather than building a Ticket directly because it has to: Ticket.dialect and Ticket.units are unexported, and they are the two fields the re-price depends on. A hand-built ticket would re-price against a zero dialect and empty units and quietly test nothing.

- `probe.err = r.gate.DispatchFallback(c.Request.Context(), &ticket, probe.plan,`: BY POINTER, which is C2's change and not an accident of the call: the fallback records the served interaction's identity ON the ticket, so the settlement rates against the provider that actually answered. Passing a copy would leave the producer's ticket naming the primary and rate the request at the wrong prices.

### `fallbackCatalog`

fallbackCatalog builds a priced catalog for the provider being fallen back to, at the given per-1000-token rates. The primary (paidModel) is 3000 prompt / 15000 completion with the same caps, so passing those values reproduces the primary's own price exactly.

### `TestDispatchFallback_WithinTheHoldIsServed`

TestDispatchFallback_WithinTheHoldIsServed is the availability half.

The hold is the primary's own ceiling, so a fallback at or below the primary's prices must go through. If it did not, every fallback would be refused and the path would be dead code that only ever converted a retryable upstream failure into a hard one.

The primary's ceiling, checkable by hand: 1000 prompt tokens at 3000 µUSD/1k plus the injected 4096-token output bound at 15000 µUSD/1k.

```text
prompt     = 1000 * 3000  / 1e9 = 0.003
completion = 4096 * 15000 / 1e9 = 0.06144
                                = 0.06444
```

The primary here SUCCEEDS, which is not what triggers a fallback in production. That is deliberate and it is not the shape being dodged: a failed primary strands the attempt UNCERTAIN and the coordinator then refuses to open any further call at all, so a test written that way would never reach the ceiling comparison and would pass on a refusal that has nothing to do with the hold. TestDispatchFallback_AfterAFailedPrimaryIsRefusedByTheStateMachine covers that shape on its own, and explains why it is C2's to resolve.

- `"a cheaper fallback": fallbackCatalog(2000, 10000),`: Strictly cheaper: the ordinary case, a cheaper provider standing in.
- `"a fallback priced exactly at the hold": fallbackCatalog(3000, 15000),`: EXACTLY the hold. The comparison is GreaterThan, not GreaterOrEqual, and that is deliberate: a fallback priced identically to the primary is covered to the last digit by the hold the primary's price produced. Refusing it would refuse the commonest fallback of all — the same model on a second provider at list price.
- `require.NotNil(t, primary.RequestKey, "%s", name)`: A FALLBACK IS A SECOND INTERACTION AND NEEDS ITS OWN REQUEST KEY. A retry must present the COMMITTED key, or a provider honouring request idempotency bills one generation twice; a fallback must present a NEW one, or a settlement summing the children counts one interaction twice. That is why DispatchFallback is a separate method rather than a flag.
- `require.NotEmpty(t, fallback.PricingVersion, "%s", name)`: AND ITS OWN PRICING VERSION (AT-13). A fallback rated at the parent's is rated against a catalog that never applied to it — and the AZ-29 breaker key derived from it would name the PRIMARY's triple, so a mispriced fallback would take a healthy route offline instead of its own.

### `TestDispatchFallback_OverTheHoldIsRefusedBeforeContact`

TestDispatchFallback_OverTheHoldIsRefusedBeforeContact is the money half, and the assertion that matters most is the negative one: the provider is never reached. A refusal that still made the call would be a log line, not a bound.

- `"a dearer fallback": {`: A dearer provider — the case the check exists for.
- `"a fallback dearer by the smallest representable amount": {`: ONE MICRO-USD DEARER, which pins the direction of the comparison. An inverted or absent test would let this through, and a test that only used the obviously-dearer catalog above could not tell the difference.
- `"no catalog supplied": {`: NO CATALOG AT ALL. A fallback whose price cannot be established cannot be shown to fit the hold, and AZ-27 refuses what cannot be bounded — so this must not silently inherit the primary's version and dispatch unchecked, which is what an earlier version did by making the re-price conditional.
- `"a fallback catalog with no completion line": {`: A catalog that exists but prices nothing this request consumes: the completion line is missing, so the output side would be priced at zero.
- `children := r.attempts.providers()`: The attempt keeps its hold and settles against the primary's failed child, which AT-14 already makes platform loss. No second child is opened for a provider that was never contacted.

### `TestDispatchFallback_AfterAFailedPrimaryIsRefusedByTheStateMachine`

TestDispatchFallback_AfterAFailedPrimaryIsRefusedByTheStateMachine pins a CONFLICT rather than a desired behaviour, and it is written down because discovering it from the passing tests above would be impossible.

Every real fallback follows a FAILED primary — that is the only thing that triggers one (chat_handler.go and messages_handler.go both reach it from isRateLimitError). But Coordinator.Dispatch answers a failed provider call by stranding the attempt to UNCERTAIN (callshape.go S6, AT-8: no cancellation path exists past DISPATCHING), and OpenProviderCall admits a call only from ADMITTED, DISPATCHING or PROVIDER_ACCEPTED — "UNCERTAIN and SETTLING are the finalizer's" (coordinator.go). So the fallback is refused ErrProviderCallNotOpenable before its ceiling is ever compared against the hold.

TWO RULES THAT ARE EACH RIGHT AND DISAGREE. AT-13 says a resolved interaction may be followed by a fallback; AT-8/AT-9 say a failed call leaves an outcome only evidence can settle. A 429 is the case that breaks the tie badly: the provider definitively generated nothing, so there is nothing uncertain about it, but Dispatch cannot tell a definite refusal from a lost response and strands both.

The money is SAFE either way — the hold stays, the failed child is evidence, and AT-14 already makes it platform loss. What is lost is availability: the fallback never runs, and chat_handler.go swallows the error into BuildFallbackResponse, so the caller gets a synthetic answer rather than the fallback provider's real one. Resolving it means either letting a caller declare a failure DEFINITE, or letting OpenProviderCall admit a fallback from UNCERTAIN when every child has resolved — both changes to the finalizer's contract, which is C2's.

This test exists so that stays a decision rather than a surprise: when C2 resolves it, this test fails and says so.

- `Catalog: fallbackCatalog(1000, 5000),`: Comfortably within the hold, so nothing here refuses on price.

### `TestDispatchFallback_ABypassedTicketNeedsNoCatalog`

TestDispatchFallback_ABypassedTicketNeedsNoCatalog is the other side of the mandatory-catalog rule, and it is why that rule is scoped to admitted tickets.

A DISABLED or unenrolled org holds nothing, so there is no hold for a fallback to exceed and nothing for a catalog to be compared against. Demanding one there would refuse fallbacks for orgs that are never charged — a bound with nothing to protect, taken out of the availability budget.

## offering_prices_test.go

PRICE_SOURCE: the gate admits at the offering prices

With PRICE_SOURCE=offerings the producer hands the gate the serving offering's sell price and the sell prices of every offering the router may pick. The hold covers the dearest of them; the snapshot, which settlement rates at, keeps the serving offering's lines and names its versions. With PRICE_SOURCE=shadow the same prices are quoted beside the legacy ones and only counted.

### `admitProbe`

admitProbe captures the ticket a mounted producer was admitted with.

### `TestOfferingsHoldCoversTheDearestOfferingAndSettlesAtTheServingOne`

TestOfferingsHoldCoversTheDearestOfferingAndSettlesAtTheServingOne pins the cutover's three money rules on one request. The serving offering sells at 3000/15000 µUSD per 1K (ceiling 0.06444, see fallback_test.go); a sibling the router may pick sells at 6000/30000:

```text
1000 * 6000 / 1e9 + 4096 * 30000 / 1e9 = 0.006 + 0.12288 = 0.12888
```

The model key is one the legacy catalog does not price at all, so the admission can only have come from the offering prices.

### `TestOfferingsWithoutASellPriceNeverBorrowsTheKeysRate`

TestOfferingsWithoutASellPriceNeverBorrowsTheKeysRate is the "not priced" rule: the legacy catalog prices the key (paidModel), but the serving offering has no sell price, so the request is unboundable and a credit-authorized admission is refused 422 rather than charged another offering's price.

### `TestOfferingsHoldIsRaisedAboveAFreeServingPrice`

TestOfferingsHoldIsRaisedAboveAFreeServingPrice: a free serving offering never lowers the hold below a priced sibling the router may pick; the snapshot keeps the serving (zero) lines.

### `TestOfferingsHoldRatesEachCandidateAtItsOwnLimits`

TestOfferingsHoldRatesEachCandidateAtItsOwnLimits: a sibling whose own max_completion_tokens is larger bounds a larger output, so its ceiling is computed at its own limits, not the serving row's. Serving: 3000/15000 at max 1024 output tokens; sibling: the same price at max 8192, so 1000\*3000/1e9 + 8192\*15000/1e9 = 0.003 + 0.12288.

### `TestOfferingsRaisedHoldCapturesAtTheServingPrice`

TestOfferingsRaisedHoldCapturesAtTheServingPrice: the hold covers the dearest candidate, but the capture is the observed usage rated at the serving offering's sell price, never the hold's.

### `TestShadowPricesAreQuotedButNeverAdmittedAt`

TestShadowPricesAreQuotedButNeverAdmittedAt: under PRICE_SOURCE=shadow the legacy catalog admits (0.06444 for paidModel) and the offering quote is only counted, here as a difference of 0.12888 - 0.06444.

### `TestShadowCountsAMatchingHold`

TestShadowCountsAMatchingHold: equal prices count a match, no difference.

### `TestOfferingPricesOf`

TestOfferingPricesOf builds the gate's prices from a row the price source annotated, and nothing from a row it did not.

### `TestShadowComparesHoldsWithBillingDisabled`

TestShadowComparesHoldsWithBillingDisabled: the shadow comparison does not depend on the request being charged, so a deployment with billing off (or an exempt request) still counts it.

### `TestShadowSettleComparesThroughTheGate`

TestShadowSettleComparesThroughTheGate (settle shadow) through the gate's own Settle: the charge is the legacy rating, and the difference to the offering rating is counted.

## reject_metrics_test.go

### `TestAdmissionRefusalsAreCountedAtTheCreditStage`

Every refusal WriteAdmissionRefusal renders is counted at stage=credit under its own code; a usage-limit breach under usage_limit_exceeded, so the two systems are never summed by accident.

### `TestANonRefusalIsNotCounted`

An error that is neither refusal is not written, and not counted.

## settle_cache_ttl_test.go

### `TestSettleRatesOneHourCacheWritesThroughARealGate`

TestSettleRatesOneHourCacheWritesThroughARealGate is the same rule at the seam: a passthrough forward that wrote a 1h cache, settled through a real gate on a catalog with no 1h line (every catalog today), is charged for the 1h writes at the cache-creation rate, stays within its ceiling, and its usage row carries the 1h part.

## settle_images_test.go

### `TestRate_ImagesDialectIgnoresTokenLines`

The Images dialect's ceiling bounds per_image and per_request only, so the settlement must rate those lines only: a catalog row that also carries token lines would otherwise settle every request with a usage block above its own ceiling. The token figures still reach the settler's record (analytics).

- `require.True(t, images.RatedActual.Equal(decimal.RequireFromString("0.081")),`: 2 × $0.04 + $0.001, and not a cent for the 4,191 tokens.
- `tokens := g.rate(Ticket{Quote: quote, dialect: billingceiling.DialectPassthrough}, outcome)`: The same snapshot rated as a token dialect charges the tokens: the exclusion is the dialect's, not a property of the lines.

## settle_test.go

The settlement seam, through the real gate

The settler's own transaction, fencing and money rules are covered in billingsettle. What is only testable HERE is the SEAM: what the gate reports back to a producer, because that is what every producer's compensation lattice reads. Two of its answers were wrong in the first version of this PR, and both were the kind of wrong that only shows up as money weeks later:

- a fenced-out handler reported "settled, nothing owed" without checking that the winner had actually recorded a resolution;
- a FAILED settlement reported the reservation as the producer's to compensate, so the producer finalized it with an estimate that the real settlement could never correct (FinalizeReservationGroup is one-shot).

Minimal settlement ports

They are stubs rather than the in-memory transactional set billingsettle uses, because what is under test is the GATE's report — the settlement's own atomicity has its own suite, and duplicating it here would test the fakes.

### `settlingGate`

settlingGate builds a gate over the rig's real coordinator and attempt store, with a real Settler behind it.

### `admitAndDispatch`

admitAndDispatch drives one request to PROVIDER_ACCEPTED through the real coordinator, which is the state a producer settles from.

It goes through a real gin context with a real principal, because the gate reads both — a hand-built ticket would skip the half of admission that decides whether there is an attempt to settle at all.

### `fenceOut`

fenceOut has a finalizer take the settlement fence, and leaves the ticket holding the token the HANDLER read at admission.

The restore is not a cheat, it is the production shape. The in-memory attempt store keeps the very pointer the coordinator handed the ticket, so a claim through it would also mutate the handler's own copy — and the handler would then hold a token it never read. The real repository returns rows by value, so a live handler genuinely carries the token from admission while the database has moved on. That gap IS the fence race, and a test that let the two stay in sync would be testing the fake.

### `TestSettleCommitsAndReportsTheReservationSettled`

TestSettleCommitsAndReportsTheReservationSettled is the ordinary path.

### `TestSettleIsNotCancelledByAClientDisconnect`

TestSettleIsNotCancelledByAClientDisconnect is AT-21, asserted the way it fails: with a context that is ALREADY cancelled, which is what a producer holds after a mid-stream disconnect.

- `Outcome:          billingsettle.OutcomeClientDisconnect,`: The row a disconnect actually produces: partial output with the usage obtainable. The tokens were generated and they are not free.

### `TestAFencedOutHandlerWithNoStoredResolutionReportsFailure`

TestAFencedOutHandlerWithNoStoredResolutionReportsTheSettlementDidNotHappen.

A fence claim is OWNERSHIP, not a resolution: the winner can claim and then defer (no evidence yet, window still open) or fail. Reporting success here told the producer the accounting was complete while nothing had been written, and threw away the only good evidence for the generation.

- `fenceOut(t, r, &ticket, 9)`: A finalizer claims the fence and does nothing else.
- `require.True(t, report.LimitSettled)`: The reservation is STILL the settlement's — the finalizer owns it — so the producer must not compensate it with an estimate the finalizer cannot correct.

### `TestAFencedOutHandlerWithAStoredResolutionReportsSuccess`

TestAFencedOutHandlerWithAStoredResolutionReportsSuccess is the other half: the winner settled, so there is nothing left to do and it is not an error.

- `require.NoError(t, stubs.Insert(context.Background(), billingsettle.Resolution{`: The winner's resolution, as the finalizer would have written it.

### `TestASettlementFailureLeavesTheReservationWithTheSettlement`

TestASettlementFailureLeavesTheReservationWithTheSettlement.

FinalizeReservationGroup selects only rows still `reserved`, so a producer that compensated here would write an estimate the finalizer can never correct — and a customer would walk past their cost limit permanently.

- `Outcome:         billingsettle.Outcome("something_new"),`: An outcome the frozen matrix does not describe: refused rather than settled under a default, because both defaults move money the ADR did not authorise.

### `TestAnUnevidencedSuccessStillSettles`

TestAnUnevidencedSuccessStillSettles, because the alternative is a hold standing until the finalizer sweeps it.

### `TestSettleRatesFromTheAttemptsOwnSnapshot`

TestSettleRatesFromTheAttemptsOwnSnapshot is AT-40 at the seam: the charge is computed from the prices the ticket was admitted at, not from the live catalog.

- `want, err := billingceiling.RateFromSnapshot(snapshot, billingceiling.Observed{`: The rating is the snapshot's, so it is reproducible from the ticket alone.

### `TestSettleRatesTheCacheClassesThroughARealGate`

TestSettleRatesTheCacheClassesThroughARealGate is the passthrough shape — four uncached prompt tokens, 120k served from cache, 8k written to it — settled through a REAL gate over the real coordinator, not a stub of Settle.

The passthrough handler's own tests construct their identity with no gate, so the `ids.Gate != nil` branch that prices CacheReadTokens and CacheWriteTokens through creditgate.Settle ran under CI green without an assertion on the settled amount. This is that assertion: the rated figure is the snapshot's rate for all four classes, and it is strictly more than the two headline classes alone — which is what the passthrough row used to be billed at, about $0.000012 against a real ~$0.066.

- `require.Equal(t, 1, stubs.usage)`: AT-17: the usage row rides on the settlement and carries all four classes.

### `TestSettleOnANilGateIsInert`

TestSettleOnANilGateIsInert, because the handler constructors document a nil gate as supported and a panic there would take out every request.

### `TestSettleCarriesTheCredentialAttribution`

TestSettleCarriesTheCredentialAttribution: the Claude Pool stamps WHICH secret served the request on the producer's event; the settled row must carry it, or every credit-gated pooled generation would be attributed to the provider key.

- `ticket2 := admitAndDispatch(t, r, gate)`: A producer that says nothing yields NULL, as usagetracking.Record does.

### `TestEvidenceStorageFailureStillAttemptsAtomicSettlement`

- `require.True(t, evidence.deadline.Before(stubs.settleDeadline))`: Evidence gets a shorter deadline; fallback keeps the original 30s bound.

### `progressEvidence`

progressEvidence hands every observation to the test.

### `TestRecordProgressKeepsTheUsageReportedSoFar`

A running answer keeps what the provider has reported, rated like the final report would be; the final report then settles as it always did.

## settle_usage_row_test.go

### `TestUsageRowFromCarriesProviderCost`

TestUsageRowFromCarriesProviderCost pins the gated write path: the cost to serve the producer priced must reach the settler's row, or every billed request lands with provider_cost_usd NULL and the cost-to-serve view reports a 100% margin on exactly the traffic that matters.

### `TestUsageRowFromCarriesWorkloadClass`

TestUsageRowFromCarriesWorkloadClass pins the gated write path: the class the caller declared must reach the settler's row, or every billed request lands with workload_class NULL and the breakdown shows nothing but "No workload class" on exactly the traffic that matters.

### `TestUsageRowFromCarriesTheInsightsJoinLabels`

TestUsageRowFromCarriesTheInsightsJoinLabels pins the first hop of the gated write: the three client-attached labels must reach the settler's row. Without them every settled row (every request on a band with billing on, SHADOW included) can be linked to client telemetry by time window at best.

### `settledUsageRepo`

settledUsageRepo captures the row the settlement writer inserts.

### `settledRowExemptions`

settledRowExemptions are the token_usage columns a settled row and a bypassed row of the same request may legitimately disagree on. Every other column must be identical: a column added to one writer and not the other fails TestSettledAndBypassedRowsCarryTheSameColumns until it is carried, or named here with its reason.

- `"OrgCredentialID": "bypass-only: an org-key request never settles",`: Bypass-only by design: an organization's own key is ChargeExempt, and a ChargeExempt ticket always takes the bypass, so no settled row has one.
- `"ExecutionID":                  "settler: the attempt's execution id (EX-3)",`: The settler's own: set from the attempt and the evidence (commit.go), never from the producer's event.

### `fullyLabelledEvent`

fullyLabelledEvent sets every UsageEvent field that reaches a token_usage column, each to a value both writers keep verbatim (lower-case model ids, short labels, a consistent token total), so the parity test compares real values rather than two NULLs.

### `TestSettledAndBypassedRowsCarryTheSameColumns`

TestSettledAndBypassedRowsCarryTheSameColumns drives one request's event down both write paths (the bypass, for billing DISABLED and BYOK, through usagetracking; the settlement through usageRowFrom and the infra adapter) and requires the two token_usage rows to agree on every column outside the exemption list.

It is the parity check that was missing when the settled row silently lacked launch_id, client_session_id and upstream_request_id, so that on every billing band Insights could not link a request to its client session or launch.

- `row.ExecutionID = uuid.New()`: the settler's, as commit.go sets it

### `shown`

shown renders a column value for a failure message, through its pointer.

## shadow_bypass_branches_test.go

### `TestShadowSettlesEveryBypassBranch`

TestShadowSettlesEveryBypassBranch: every successful ticket admission returns carries the shadow state (one shared step), so a bypassed request is compared at settlement whichever branch bypassed it: the organization's own key (charge-exempt), an organization billing has not enrolled (the coordinator's DISABLED answer) and an unbound principal (unattributable). The legacy and offering rates differ, so each settlement counts differs with its delta, and nothing is charged.

- `"unattributable (unbound principal)": {billingattempt.ModeEnforced, freeModel, false, "", 0.0021},`: Legacy 0 (a free model); offering 0.0021.

## shadow_evidence_test.go

PRICE_SOURCE=shadow evidence is explicit

### `TestShadowTwoUnpricedHoldsAreUnavailableNeverAMatch`

TestShadowTwoUnpricedHoldsAreUnavailableNeverAMatch: neither the legacy catalog (unpricedModel) nor the offering (no sell lines) prices the request, so there is nothing to compare: counted unavailable, not match.

### `TestShadowAdmittedSettlementWithNoUsageIsUnavailable`

TestShadowAdmittedSettlementWithNoUsageIsUnavailable: an admitted, charged request whose usage was not reported has nothing to compare at settlement; it is counted unavailable rather than skipped.

### `TestShadowComparesTheSettlementOfABypassedRequest`

TestShadowComparesTheSettlementOfABypassedRequest: with billing off the ticket is bypassed and has no rating snapshot, yet its settlement is compared at the snapshots admission kept (legacy 3000/15000 against the offering's 6000/30000), and nothing is charged. With no reported usage it is counted unavailable.

## shadow_prospective_test.go

Shadow's hold is the prospective route's

Under PRICE_SOURCE=shadow the hold is compared at what offerings would admit: the offering offerings would serve (its own sell price and limits), raised to the dearest prospective candidate. The settlement is compared at the offering legacy actually served, at its own sell version: never at a replacement's.

### `shadowAdmit`

shadowAdmit admits one shadowed chat request at prices with billing off, so the ticket is bypassed and its settlement compared, never charged.

### `TestShadowHoldsAtTheProspectiveRoute`

TestShadowHoldsAtTheProspectiveRoute: legacy serves offering 1, which offerings would not route to (no cost version: its own sell side is unpriced); offerings would serve offering 2. The hold is compared at offering 2's sell price, exactly as a request admitted at offering 2 is, never counted offering_unpriced because the legacy row is.

- `diff = inferencemetrics.PriceShadowDiffUSD(stage)`: The same request admitted at offering 2 itself.

### `TestShadowSettlesAtTheProducersOwnVersions`

TestShadowSettlesAtTheProducersOwnVersions: legacy serves offering 1 (sold at 6000/30000); offerings would serve offering 2 (12000/60000). The observed usage is compared at offering 1's sell price: legacy 100\*3000/1e9 + 50\*15000/1e9 = 0.00105 against 0.0021, a 0.00105 delta, never offering 2's 0.0042.

### `TestShadowRemappedProducerSettlesUnavailable`

TestShadowRemappedProducerSettlesUnavailable: the served offering was remapped and repriced after this replica cached it (ProducerChanged): the hold is still compared at the prospective route, while the settlement is unavailable, never rated at the replacement upstream's sell version.

## shadow_remap_pg_test.go

### `TestShadowSameOfferingRemapPostgres`

TestShadowSameOfferingRemapPostgres, end to end from the repository read to the observation: a warm shadow replica has cached offering 1 (upstream x-one, sell v1, cost v1). Another replica then remaps that same offering to x-one-v2 AND publishes a new sell and cost version in ONE committed transaction. The warm replica's next request still forwards to its cached x-one; the price read finds the replacement's versions. The hold is compared at the fresh route (the new sell price), and the settlement is counted unavailable, never rated at the replacement's sell version.

- `cached, err := domainmodel.NewProviderModelService(models, catalogs).FindActiveByModelKey(ctx, catalog.Publ...`: The warm replica: its resolution cache, read before the remap.
- `var v2 domainmodel.SellPriceVersion`: Another replica: remap and reprice in ONE committed transaction.

## shadow_settle_internal_test.go

### `TestShadowSettleRatesTheUsageAtTheOfferingSnapshot`

TestShadowSettleRatesTheUsageAtTheOfferingSnapshot: PRICE_SOURCE=shadow re-rates the observed usage at the offering snapshot and counts the difference with the settled figure; the settled figure itself is not touched (observeShadowSettle returns nothing).

- `unpriced := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultOfferingUnpriced)`: An offering with no sell price is counted, not rated.
- `before := inferencemetrics.PriceShadowCount(stage, inferencemetrics.PriceResultMatch) +`: No shadow snapshot (legacy, offerings) or a fallback that served: nothing is compared.

### `TestShadowSettleCountsWhatItCannotCompare`

TestShadowSettleCountsWhatItCannotCompare: a shadowed settlement whose legacy side has no rated figure (an unratable snapshot) or was served by a fallback at a snapshot the shadow did not price is counted unavailable, never skipped.

## team_claim_test.go

### `TestAdmitReservesAgainstTheSignedTeamClaimOnly`

A team budget binds a member only through the team their credential is attributed to: the signed tokevo.principal.team_id claim. A team a producer copied into the request, or a caller header, must never reach the reservation — otherwise a member could spend another team's pool, or escape their own by naming a team with headroom.

### `TestAdmitPublishesBudgetHeadroom`

An admitted request reports the tightest blocking budget's remaining USD and its reset before the first byte, so streamed responses carry it too.

## truthtable_rows_test.go

One test per truth-table row

C1: the payer is the signed claim

Review fixes, each pinned by the sequence it broke

### `TestRow_EnforcedAuthorizationGranted`

TestRow_EnforcedAuthorizationGranted: the happy path, and the assertions that make it meaningful — the provider IS contacted, the attempt is CREDIT_AUTHORIZED, and its frozen ceiling is exactly the figure that was asked for (ADR-0001 defines no partial authorization, and both directions of a mismatch cost money).

- `require.Equal(t, "0.064440000000", rows[0].AuthorizedAmount.StringFixed(12))`: 1000 prompt tokens at $3/M plus the injected 4096-token default at $15/M.

### `TestRow_EnforcedInsufficientCreditIs402WithTheTopUpPointer`

TestRow_EnforcedInsufficientCreditIs402WithTheTopUpPointer.

The nested-envelope handling is what this really exercises: the fake peer answers the way the billing service does, with the code under "error". A client that read only the top level would report 503 here, which is the AZ-31 accuracy failure — a customer who is genuinely out of credit told that billing is down.

- `require.Equal(t, "/v1/billing/credits", env.Billing.BalanceURL)`: The pointers name paths the GATEWAY ACTUALLY ROUTES. `/v1/credits` — the plan's spelling, which C1 took literally — is routed nowhere, so the one response whose entire point is the remedy was handing customers a 404.
- `rows := r.attempts.all()`: The attempt was compensated: CANCELLED asserts "compensated", and both compensations succeeded.

### `TestRow_BillingUnreachableIs503WithRetryAfterAndNeverA402`

TestRow_BillingUnreachableIs503WithRetryAfterAndNeverA402 is AZ-31, which the plan calls out as an accuracy failure rather than a UX nit. Both ways of being unreachable are covered: the status read and the authorize call.

### `TestRow_ActivationPastItsValidUntilFailsClosed`

TestRow_ActivationPastItsValidUntilFailsClosed is plan r4-1. The peer stops answering after the first read, so the second request has an expired entry and no way to verify — which must be 503, not a serve-stale.

### `TestRow_ActivationWithNoValidUntilIsRefused`

TestRow_ActivationWithNoValidUntilIsRefused. The expiry is authority-issued (r4-1) because only the authority knows the cutover's effective_at; a core-invented one is the stale-SHADOW hazard with a plausible timestamp.

### `TestRow_FreeModelAtZeroIsAllowedAndDeniedUnderDebt`

TestRow_FreeModelAtZeroIsAllowed_AndDeniedUnderDebt is the free column, both halves, and the pair is the point: the same model, the same request, two different peer statuses, two different differentiated answers.

- `{`: Allowed: status OK means ledger_balance >= 0, no debt, not frozen.
- `{`: Denied under debt: 402 for the FREE column too (OpenRouter parity).
- `{`: Frozen: the freeze response, in the free column as well as the paid one.
- `{`: No lease at all: 503, never an optimistic free admission (AT-5).

### `TestRow_UnenrolledIsLegacyBehaviourAndWritesAShadowAttempt`

TestRow_UnenrolledIsLegacyBehaviourAndWritesAShadowAttempt is the shadow row. The attempt row is what makes the soak measurable; the 200 is what makes it a soak rather than a rollout.

- `peer.mode = billingattempt.ModeDisabled`: Billing reports the org as DISABLED — it is not enrolled.
- `peer.mode = billingattempt.ModeEnforced`: And an org billing reports as ENFORCED is capped at SHADOW by the process ceiling, which IS the soak: an observation attempt, no hold, no charge.

### `TestRow_DisabledCeilingContactsNothingAtAll`

TestRow_DisabledCeilingContactsNothingAtAll is the default deployment, and the p99 property that keeps billing free for everyone who has not enabled it.

- `var body struct {`: The execution id is minted ANYWAY. The schema drops the interim proxy-request_id uniqueness guard on the strength of it being present on every inference row, in every deployment.

### `TestRow_UnbillableShapeIs422`

TestRow_UnbillableShapeIs422 is AZ-27, driven through a real request. The unpriced model is ABSENT from the catalog, which is what "nobody has priced this" looks like — as distinct from the free model, which is priced at zero.

### `TestRow_UnboundPrincipal`

TestRow_UnboundPrincipal is the "legacy unbound key" row: free only, excluded from enrollment. A paid request nobody can be billed for is not admissible, and the code says what is true — the principal's provisioning is incomplete, and it is worth retrying.

THE CEILING IS A COLUMN OF THE TABLE, because unattributable() documents three answers and the third is independent of free/paid: under the SHADOW ceiling a paid request from an unbound principal PROCEEDS, unbilled, with no attempt row and no hold. An observation soak must not become an outage — 503-ing every request from a user with no organization would take the deployment down in order to collect data about the outage. Without this row the table pinned only the AUTHORITY column, and the SHADOW answer could have drifted to a refusal with nothing failing.

### `TestC1_ThePayerIsTheSignedClaimNeverTheNumericOrg`

TestC1_ThePayerIsTheSignedClaimNeverTheNumericOrg is the pin on the SPEND path (contract BS-3 / PB-8 / PB-9).

\# The identity being driven

The unbound rows carry `organization_id = 42` and NO `tokevo.billing.subject_id`, which is not a contrived shape — it is exactly what auth emits once a user is no longer an admissible payer for their active org. `users.active_organization_id` is an ordinary FK with no membership invariant and survives the removal (membership_sync.go does not clear it), so auth's admissibility subquery answers an EMPTY SUBJECT and deliberately leaves the numeric claim alone: that claim is the RBAC/analytics scope, and narrowing it would change authorization rather than billing.

\# What the fallback did

Core used to translate that numeric claim into a subject and debit the wallet it named, on the one path with no RBAC check to catch it — for every completion, indefinitely. Meanwhile the SAME credential on `GET /v1/billing/credits` was refused 503 `principal_provisioning` by billing's own resolver: the money service refused to name the payer while core charged it.

\# Why the free row is served rather than refused

PB-3 and the design make an unbound principal FREE-MODELS-ONLY, not unusable (`BindingAdmitsFreeInference(legacy_unbound)` is true, and `pending_org` is the state that is unusable — the two must not be conflated, PB-12). Nothing in either arm debits a wallet, which is the property that closes the hole; the difference between the arms is only whether an unattributable request is served for nothing or refused.

The resolver is wired throughout this suite to answer a subject NOBODY's peer knows (fixedSubject / resolverSubject), so a regression that puts the translation back on the payer path fails here and in every other row.

- `"an org id with no payer claim refuses a paid request": {`: The defect, on the path that costs money: a paid completion from a credential auth has ruled out as a payer.
- `"a whitespace payer claim refuses a paid request": {`: A whitespace-only claim is not a claim. BS-2 makes the subject opaque and case-sensitive, so the only legal normalisation is "trim, then require non-empty" — anything else validates one string and bills another.
- `"a signed payer claim is charged": {`: The happy path, and it is the other half of the pin: the wallet that gets charged is the one the CLAIM names.

### `TestC1_AnUnboundPrincipalStillTakesItsUsageLimitReservation`

TestC1_AnUnboundPrincipalStillTakesItsUsageLimitReservation.

PB-3 exempts an unbound principal from BILLING, not from usage policy, and the exemption is the whole reason this needs its own assertion: an unattributable request writes no attempt row, so there is nothing in the money tables to show that a request happened at all. If the reservation were skipped with it, "arrange to have no payer claim" would be a documented way to bypass every usage limit in the deployment.

### `TestReview_AnInjectedOutputBoundIsAppliedToTheOutboundRequest`

TestReview_AnInjectedOutputBoundIsAPPLIEDToTheOutboundRequest.

The defect: an absent max_tokens was priced at the injected 4096 default, but the flag producers branched on was true only for a CLAMP — so the request went upstream with no limit and the provider could generate up to its native maximum while the hold covered 4096. rated_actual then exceeds authorized_amount on essentially every such request.

- `req := chatRequest(paidModel)(c)`: The caller declares NO output limit, which is the case the injection covers.

### `TestReview_ChoiceMultiplicityIsPricedAndClamped`

TestReview_ChoiceMultiplicityIsPricedAndClamped. `n` multiplies the billable output: one request, n completions, each up to max_tokens, all billed. Omitting it authorized one completion's worth for a request that could be rated for n.

- `require.Equal(t, "0.248760000000", rows[0].AuthorizedAmount.StringFixed(12))`: One choice would be 0.06444 (1000 prompt at $3/M + 4096 output at $15/M). Four choices multiply only the OUTPUT side: 0.003 + 4\*0.06144 = 0.24876.

### `TestReview_AnAbsentPriceLineIsUnboundableNotFree`

TestReview_AnAbsentPriceLineIsUnboundableNotFree.

The defect: "at least one relevant line exists" was treated as sufficient, so a catalog with a completion line and no prompt line priced the whole input side at zero — and for a 200k-token context that is most of the bill, lost on every request. A model that is genuinely free carries explicit zero lines.

- `Lines:               []domainmodel.PriceLine{line(domainmodel.Per1KCompletionTokens, 15000)},`: Output priced, INPUT not priced at all.

### `TestReview_ACatalogReadFailureIsRetryableNotA422`

TestReview_ACatalogReadFailureIsRetryableNotA422.

The defect: a database failure was indistinguishable from an unpriced model, so an outage answered a NON-retryable "your request shape is unbillable" — and cached it, so the outage outlived itself.

### `TestReview_AnUnenrolledOrgStillReservesItsUsageLimit`

TestReview_AnUnenrolledOrgStillReservesItsUsageLimit.

The defect: the coordinator's per-org DISABLED branch returns before it opens its transaction, so it reserves nothing — and the gate's own bypass only ran when billing was off PROCESS-wide. An enabled deployment serving an org billing reported as DISABLED fell between the two, silently disabling usage limits for every unenrolled org, which in a staged rollout is most of them.

### `TestReview_AMissingIdentityIsNotAnUnboundPrincipal`

TestReview_AMissingIdentityIsNotAnUnboundPrincipal.

The defect this row guards against, in its original form: every subject-resolution failure took the "legacy unbound key: free only" exemption, so a transient organization-store error served a free request without ever consulting the status lease — and the principal may have been perfectly well bound to a frozen or indebted org.

After C1 the payer is read from the signed claim, so a lookup failure cannot happen on that path at all. The distinction the gate must still not collapse is the surviving one: a request with NO VERIFIED PRINCIPAL is a wiring or middleware failure, not a statement about a credential, and it must fail closed with `billing_unavailable` rather than borrow the free-models-only exemption.

- `r.engine.POST("/chat", func(c *gin.Context) {`: Deliberately NO contract.SetAuthorizedRequest: the producer runs without the gateway-JWT middleware ever having populated an identity.

### `TestReview_AGateInfrastructureFailureIs503NotASyntheticSuccess`

TestReview_AGateInfrastructureFailureIs503NotASyntheticSuccess.

The defect: the producers' error ladders have no branch for "the gate failed", and what they do with an unrecognised error is worse than dropping it — the chat route answers 200 with a synthetic assistant message and the messages route returns having written nothing. A database failure while inserting the attempt row would have been delivered to the customer as model output.

- `req := chatRequest(paidModel)(c)`: A request with NO classification is an internal error, not a refusal — exactly the shape that used to escape as a bare error.

### `TestReview_PausedClosedIsNotPromotedToShadowByTheCeiling`

TestReview_PausedClosedIsNotPromotedToShadowByTheCeiling.

The defect: CeilingShadow mapped every non-DISABLED mode to SHADOW, including PAUSED_CLOSED — so an operator who pulled the rollback brake would find paid traffic still flowing, and flowing for free.

### `TestReview_AStatusAnswerAboutAnotherSubjectIsRefused`

TestReview_AStatusAnswerAboutAnotherSubjectIsRefused.

The defect: the response's billing_subject_id was ignored and the lease's subject overwritten with the requested one, so any misrouting turned into an authorization — org A's request answered with org B's OK status.

### `TestRow_PausedClosedDrainsRatherThanServes`

TestRow_PausedClosedDrainsRatherThanServes is the rollback state: no new paid admission, and free traffic tolerated on the last-known non-frozen status so a rollback does not become a second outage.

### `TestRow_BreakerTrippedRefusesAdmission`

TestRow_BreakerTrippedRefusesAdmission drives the AZ-29 breaker through the gate rather than through the coordinator's port directly, so the whole chain — the trip API, the durable state, the adapter, the coordinator, the writer — is what is asserted.

- `pricingVersion := r.attempts.all()[0].PricingVersion`: The C2 caller trips it. In C1 the trip is exercised through the same API C2 will call from the settlement path, which is what makes the mechanism live rather than latent.
- `cleared, err := r.breaker.Clear(context.Background(), breakerKeyFor(pricingVersion), "ops@example.com")`: A review clears it and admissions resume.

### `TestRow_ExposureCapsRefuseWith503`

TestRow_ExposureCapsRefuseWith503 drives both per-subject caps through a real request.

- `require.Equal(t, http.StatusOK, r.post(t, "/chat").Code)`: Two admissions fill the cap; the third is refused. The exposure is read from the ROWS, so the cap is filled by real un-settled attempts rather than by a counter a test poked.

### `TestRow_TheGrantMustBeUsableOrTheAdmissionFailsClosed`

TestRow_TheGrantMustBeUsableOrTheAdmissionFailsClosed. A grant core cannot check is not a grant: every settlement is validated against the frozen ceiling (AT-20), so proceeding on an unverifiable one would validate against a figure nobody agreed on.

- `"no currency on the grant": func(p *billingPeer) { p.omitCurrency = true },`: The requirement C0 declared on the peer and B2 does not yet satisfy.

### `TestRow_TheGrantMayArriveAsReservedRatherThanAuthorizedAmount`

TestRow_TheGrantMayArriveAsReservedRatherThanAuthorizedAmount is the other half of the B2 reconciliation: the billing service reports the ceiling it reserved as `reserved`, and a client that read only `authorized_amount` would refuse every grant as unusable and 503 every ENFORCED admission.

### `TestEveryProducerIsClassifiedAndGatesUnderItsOwnProducerKey`

TestEveryProducerIsClassifiedAndGatesUnderItsOwnProducerKey.

The four dialect routes plus passthrough and image, each driven through its OWN classification and dialect. A producer wired with another's classification fails here: the attempt row records route_producer, and the assertion is that each request lands on its own.

### `TestPassthroughCannotBeAdmittedWithoutACatalogCap`

TestPassthroughCannotBeAdmittedWithoutACatalogCap. Passthrough is the one dialect that may not have a limit injected, so a model with no declared max_completion_tokens is 422 rather than admitted unbounded.

### `TestChoicesAreClampedWhereTheRequestCanBeRewritten`

TestChoicesAreClampedWhereTheRequestCanBeRewritten.

The translating dialects build their own outbound request, so an over-large `n` is reduced to the cap and the ceiling is computed on the reduced number. The caller gets fewer completions than they asked for, which is a result they can act on; the ceiling and the outbound request agree, which is what AZ-27 needs.

- `require.Equal(t, int64(2), applied)`: The clamp has to reach the OUTBOUND request, not just the price: a ceiling for 2 completions on a request that still asks for 40 is the overage this whole mechanism exists to prevent.

### `TestPassthroughChoicesOverTheCapAreRefusedRatherThanClamped`

TestPassthroughChoicesOverTheCapAreRefusedRatherThanClamped.

Passthrough is the one producer that cannot reduce `n`: the bytes are the customer's and go out unchanged, so clamping the ceiling while forwarding the original count would authorize 2 completions for a request that returns 40. Pricing all 40 is the unbounded cost AZ-27 forbids. The only honest answer left is 422 — and it must be the SAME refusal envelope as any other unbillable shape.

- `require.Empty(t, r.attempts.all())`: Refused BEFORE any attempt row: there is no admission to compensate, and no authorization was asked for.

### `TestPassthroughChoicesOverTheCapStillServeAnUnchargedOrg`

TestPassthroughChoicesOverTheCapStillServeAnUnchargedOrg.

The over-cap `n` is reported as an unboundable QUOTE rather than refused in the gate, and this is the row that difference exists for. A SHADOW or unenrolled org is observed and never charged, so there is nothing for a bound to protect — refusing it would turn a billing-side cap into an outage for the orgs billing has explicitly not switched on, which is precisely what the soak forbids.

### `TestPassthroughChoicesAtOrUnderTheCapAreAdmittedAndPricedInFull`

TestPassthroughChoicesAtOrUnderTheCapAreAdmittedAndPricedInFull. The refusal is a bound, not a ban: at the cap the request is served, and the ceiling covers every completion it can return — because passthrough cannot reduce the count, pricing one completion's worth would be the under-bound the refusal exists to avoid.

- `require.Equal(t, "0.248760000000", rows[0].AuthorizedAmount.StringFixed(12))`: EXACT, not merely positive. Passthrough may inject nothing, so its output bound is the catalog's own max_completion_tokens (8192 for paidModel), and the prompt is the 1000 tokens producerRequest declares. At $3/M prompt and $15/M completion: 0.003 + 2 \* (8192 \* 15/1e6) = 0.003 + 0.24576 = 0.24876.

  The multiplication is the assertion. A ceiling that validated the count against the cap but priced one completion would be 0.12588 — the exact under-bound this row exists to catch — and "is positive" would not tell them apart.
- `r2 := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})`: One completion, same everything else: exactly the single-completion figure.

### `TestPassthroughUnboundableReasonRefusesACreditAuthorizedAdmission`

TestPassthroughUnboundableReasonRefusesACreditAuthorizedAdmission.

The producer sometimes knows something the ceiling cannot see. Passthrough reads cost-bearing fields out of a body the gate never receives, and a field that is PRESENT but undecodable — `"max_tokens": "512"`, which some clients send — is positive evidence that the request declares a bound this layer cannot compute, while the bytes carrying it go out unchanged. Treating that as "no limit declared" priced it at the catalog cap and hoped.

- `peer := newPeer()`: And it is a QUOTE, not a gate refusal, so an org that is never charged is still served — same reasoning as the over-cap choice count.

### `TestAFreeCatalogIsNotMadeUnboundableByACap`

TestAFreeCatalogIsNotMadeUnboundableByACap.

The three-way quote outcome earning its keep. When the catalog prices every unit this request consumes at ZERO, there is no amount for a bound to bound — so a cap on the billable count has nothing to protect, and overriding the quote would turn a genuinely free row into a 422. "Priced at zero" and "priced by nobody" produce the same number and must not produce the same decision.

- `r := buildRigWith(t, newPeer(), billing.CeilingAuthority, rigOpts{MaxChoices: 2})`: freeModel is priced at explicit ZEROS in the shared catalog — that is what makes it free rather than unpriced.

### `TestImageCountIsClampedRatherThanRefused`

TestImageCountIsClampedRatherThanRefused. /v1/images/\* validates nothing about `n` today, so an over-large count is a caller mistake rather than an attack — and serving the capped number is a result they can act on, where a 422 would tell them their request shape is unbillable when the fix is one integer.

- `require.Equal(t, "0.400000000000", rows[0].AuthorizedAmount.StringFixed(12))`: 10 images (the cap) at $0.04 each.

### `TestStreamingRefusalIsWrittenBeforeTheFirstByte`

TestStreamingRefusalIsWrittenBeforeTheFirstByte.

The Responses streaming path gates in CreateResponse precisely because the stream has not started yet: a 402 written after the SSE headers are committed would be appended to a stream the client is already parsing, and its status line would be 200. This asserts the property the ordering exists to guarantee — that a refusal is a complete JSON response with the right status and no stream bytes at all.

- `ticket, err := r.gate.Admit(c.Request.Context(), c,`: Exactly the ordering CreateResponse uses: admit, and only then open the stream.
- `streamStarted = true`: Past this line nothing can be written but stream frames.

## truthtable_test.go

Package creditgate_test drives the truth table end to end, through a real gin engine, the real admission coordinator, the real HTTP clients, and a fake billing service that speaks the billing service's own wire shapes.

WHAT "END TO END" MEANS HERE, precisely, because the phrase is often used to mean less than it says. Everything C1 owns is REAL in these tests: the gin request pipeline, contract.AuthorizedRequest, the credit gate, the ceiling calculator, the coordinator's saga, the activation cache with its valid_until and epoch rules, the status-lease validation, the authorization HTTP client (over a real net/http round trip to httptest), the writers, and the ADR-0001 §9 refusal table. Two things are fakes and are named as such: the attempt repository (in-memory, so a Postgres instance is not required to assert an HTTP status — the repository's own concurrency properties are covered by the DB-backed suite in infra/database/migrationtest) and the upstream model provider, which C1 never reaches on any refusal path.

The five producers are driven through their OWN classifications, dialects and unit shapes, so a producer wired with the wrong classification or the wrong dialect default fails here rather than in production.

The fake billing service

It answers on the BILLING SERVICE's own wire shapes rather than on the shapes ADR-0001's prose implies, because those differ and the difference is what would silently destroy every differentiated refusal: the B2 branch nests code/message under "error" on refusals and reports the granted ceiling as `reserved` rather than `authorized_amount`. Testing against the prose would have passed while production answered 503 to every out-of-credit customer.

The fakes that are genuinely fakes

### `billingPeer.mode`

activation is what the status endpoint reports.

### `billingPeer.refuseStatus`

authorize scripts the Authorize answer.

### `billingPeer.answerAboutSubject`

answerAboutSubject makes the status response name a DIFFERENT subject than the one asked about, modelling a misroute. Core must refuse it rather than authorize one org's free traffic on another's status.

### `billingPeer.serve`

- `hj, _ := w.(http.Hijacker)`: A transport-shaped failure: the caller cannot tell whether the hold was created, which is crash point K2.
- `body := map[string]any{`: The grant, in the billing service's own shape.

### `writeNested`

writeNested renders a refusal the way the billing service actually does: the code, message and retry hint under "error", not at the top level.

### `memAttempts`

memAttempts is an in-memory billingattempt.Repository + ProviderRepository + UnitOfWork. It exists so an HTTP-status assertion does not need a Postgres instance; the repository's real concurrency properties (FOR UPDATE, the transition triggers, the fence predicate, the one-in-flight-child index) are covered by the DB-backed suite under infra/database/migrationtest.

### `memAttempts.children`

children records the provider children in append order.

AppendProvider used to discard them and return a constant sequence of 1, which meant no test could see a second interaction at all — and a fallback IS a second interaction, with its own request key and its own pricing version. See fallback_test.go, which asserts on both.

### `memAttempts.Apply`

- `if tr.HeldFenceToken != nil && row.SettlementFenceToken != *tr.HeldFenceToken {`: THE FENCE PREDICATE, which C2's settlement depends on and C1 never exercised. AT-19a guards the settle commit on `settlement_fence_token = :held`, and a fake that ignored it would let a fenced-out handler commit — which is the one failure the fence exists to make impossible.

### `memAttempts.ClaimFence`

ClaimFence is IMPLEMENTED rather than stubbed, because C2's settlement seam depends on it: a fenced-out handler has to be reachable in a test, and a stub that always answered false would make the fence race untestable from here.

It reproduces the AT-23 predicate the real repository enforces — a strictly higher token, and no live lease held by somebody else.

### `memAttempts.ListFinalizable`

ListFinalizable is the C2 finalizer's query. The gate never calls it — these tests exercise admission — so the fake answers "nothing to finalize" rather than reimplementing the state filter a second time.

### `memAttempts.CountUnfinished`

CountUnfinished counts the rows this fake holds that have not reached a terminal state. It is DERIVED from the rows rather than stubbed to zero: the gate tests assert that a refusal leaves no unfinished attempt behind, and a constant would make that assertion pass without looking.

### `memAttempts.AppendProvider`

AppendProvider assigns the child sequence the way the repository does — per attempt, by the repository rather than the caller — and keeps the row.

### `memAttempts.providers`

providers returns every child appended through this fake, in append order.

### `memAttempts.RecordProviderOutcome`

RecordProviderOutcome annotates the child, which is what makes a child RESOLVED. The no-op it replaces left every child permanently DISPATCHING, so OpenProviderCall's unresolvedChild check saw an interaction still in flight and refused any successor — a fallback could never have been tested at all.

It keeps the repository's own precondition: a child is annotated only while it is still DISPATCHING, so a second writer's annotation matches nothing rather than overwriting the first's.

### `memAttempts.Outstanding`

Outstanding is the row-derived exposure read, mirroring the Postgres query: CREDIT_AUTHORIZED attempts that are not in either terminal state, summed over authorized_amount.

It is expressed as the COMPLEMENT of the terminal states, exactly as the SQL is, so a lifecycle state added later is counted as exposure by default — over-counting (refusing a little traffic) rather than under-counting (admitting past the bound).

### `memCatalog`

memCatalog is the price catalog, in memory.

### `memCatalog.err`

err models a catalog READ FAILURE, which must produce a retryable 503 rather than the non-retryable 422 an unpriced model gets.

### `cachedModel`

cachedModel carries all four token lines, so a settlement that reports the cache classes has catalog lines to rate them on. paidModel deliberately does not: its two-line shape is what the ceiling tests were written against.

### `testCatalog`

- `freeModel: {`: PRICED AT ZERO, which is what makes it a free model rather than an unpriced one. The distinction is the whole reason the ceiling has three outcomes rather than two.
- `}}`: unpricedModel is deliberately ABSENT: a lookup miss is what AZ-27 refuses 422, and an entry with no lines would be a different (and weaker) test.

### `rig.subjectClaim`

subjectClaim is the `tokevo.billing.subject_id` the mounted producer stamps on its principal. Empty is rigOpts.Unbound: an identity with an organization and no payer claim.

### `rigOpts`

rigOpts are the knobs a row test needs. The zero value is the ordinary enforcing deployment.

### `rigOpts.Unbound`

Unbound strips the signed `tokevo.billing.subject_id` claim from the principal while LEAVING THE NUMERIC ORGANIZATION ID IN PLACE — the PB-3 unbound-principal row, in the exact shape auth emits it (an empty subject, never an empty org id, once the active membership is gone).

It used to make the org-id -> subject RESOLVER report unbound instead. That could no longer reach the row after C1: the resolver is not on the payer path.

### `rigOpts.WithBreaker`

WithBreaker installs a REAL billingbreaker.Breaker over an in-memory store, reached through the real infra adapter, so the trip API, the adapter, the coordinator's port and the writer are all exercised rather than stubbed.

### `rigOpts.WithExposure`

WithExposure installs the row-derived exposure reader, and Caps configures the per-subject bounds. Both off by default: zero means "no cap", and a cap firing in an unrelated test would make every other assertion depend on it.

### `rigOpts.Limits`

Limits counts reservations, for the tests that assert a bypassed request still takes one.

### `rigOpts.Catalog`

Catalog overrides the price catalog, for the tests that drive an incomplete one or a read failure.

### `rigOpts.MaxChoices`

MaxChoices sets the per-request `n` cap. Zero (the default) leaves it disabled, so the tests that assert on a priced multiplicity see the number they asked for rather than a clamped one.

### `countingLimits`

countingLimits is a usage-limit reserver that records how often it was asked.

It exists for one assertion that no other fake can make: that a request the coordinator BYPASSES still reserves. The gate holds the concrete \*usagelimits.Service, so a test cannot substitute a port there — but the coordinator's LimitReserver IS a port, and a bypassed request must reach it through the gate's own reservation path rather than the coordinator's.

### `countingLimits.orgKey`

- `orgKey   []bool`: LimitReserveRequest.OrgKey, per reservation

### `countingLimits.teams`

- `teams    []*uint`: LimitReserveRequest.TeamID, per reservation

### `countingLimits.headroom`

headroom is returned on every reservation when set.

### `reserverFor`

reserverFor picks the reservation port both the gate and the coordinator use. Sharing one instance is the point: the test then counts reservations wherever they were taken.

### `rebuildGateWithCatalog`

rebuildGateWithCatalog rebuilds the rig's gate over a different price catalog, keeping everything else identical.

### `buildRig`

buildRig wires the REAL components against the fake peer: the real status and authorization HTTP clients, the real activation cache, the real coordinator, the real gate, and (optionally) the real breaker and exposure reader.

### `buildRigWith`

- `var reserver billingadmission.LimitReserver = allowAllLimits{}`: The gate's reserver is the SAME port the coordinator uses, so a test can count reservations on either path.
- `Ceiling:     billingceiling.Config{InputSafetyBasisPoints: billingceiling.NoInputSafetyMargin},`: The bare plan formula, so the ceilings these tests assert on are hand-checkable. The margin has its own tests in billingceiling.
- `subjectClaim := testSubject`: An UNBOUND rig keeps its organization id and loses its payer claim, which is the identity auth emits once the active membership is gone.

### `memBreakerStore`

memBreakerStore is an in-memory billingbreaker.Repository with the same semantics the Postgres one implements. The Postgres implementation's own constraints and write-once trigger are covered by the DB-backed migration suite.

### `allowAllLimits`

allowAllLimits reserves nothing and refuses nothing: usage limits are a separate concern with their own tests, and a policy firing here would make every billing assertion depend on it.

### `fixedSubject`

fixedSubject answers the org-id -> subject translation with a DELIBERATELY WRONG subject, and that is the C1 pin applied to this whole suite at once.

After C1 the payer is the signed `tokevo.billing.subject_id` claim and this port feeds nothing but the transition warning (gate.go unboundPayer). So every row test below charges the right wallet only if the CLAIM decided: if the translation ever gets back onto the payer path, the fake billing peer is asked about a subject it has never heard of and the suite fails loudly rather than subtly.

Before C1 this fake returned testSubject and the resolver decided.

### `resolverSubject`

resolverSubject is what the translation answers. It is a well-formed BS-2 subject that no test's peer knows about.

### `rig.mount`

mount registers a minimal producer that does exactly what the five real ones do around the gate: admit, render a refusal through the shared writer, and otherwise "contact the provider" inside Dispatch.

### `envelope`

envelope is the one shape AZ-30 requires across all four dialects.

### `chatRequest`

chatRequest is the shape the chat producer builds.

### `dialectRequest`

dialectRequest is the shape a route-mounted producer builds, keyed on its own classification so a producer cannot borrow another's.

### `producerRequest`

producerRequest is the shape a producer with no route of its own builds — passthrough is the only one, and MustLookupProducer is how it is found.

### `imageRequest`

imageRequest is the shape the image producer builds: an image count rather than an output-token bound.

### `setPrincipal`

setPrincipal stamps the ordinary BOUND identity: a numeric organization for scope and analytics (PB-8), plus the signed payer claim the gate bills on (BS-3/PB-9). The two are different ids on purpose and neither is derived from the other.

### `setPrincipalWithSubject`

setPrincipalWithSubject is setPrincipal with the payer claim spelled out, so a test can drive the identity auth emits for a caller who is no longer an admissible payer for their active org: an organization id and NO subject.

## unpriced_candidates_test.go

D-6a1: a writer that leaves an offering unpriced never gets it routed

Under PRICE_SOURCE=offerings an offering is a routing candidate only if it has an open sell version billing its dialect and an open cost version, judged at request time (pricesource.Candidate). The writers (a provider activated, a category changed, a historical synced cost accepted) are not guarded; each leaves its offering in a state below, and the request is routed to the priced sibling, or, with none, refused as an unpriced model is (422 for a charged request).

### `TestOfferingsRoutesAroundAnOfferingAWriterLeftUnpriced`

- `"provider activated": {row: domainmodel.ProviderModel{}, resolved: offeringprice.Resolved{}},`: A provider activated with an offering no one priced: no sell and no cost version.
- `"category changed": {row: domainmodel.ProviderModel{Category: "image"}, resolved: priced},`: The offering's category changed to images: its text sell price no longer bills the dialect it serves.
- `"historical cost accepted": {row: domainmodel.ProviderModel{}, resolved: offeringprice.Resolved{Sell: textS...`: A historical synced cost was accepted: the manual cost is closed and no cost version is open.

### `servedBy`

servedBy is a chat request on paidModel (which the legacy catalog prices) admitted at the offering prices of pm, the selected row, as the producers build it.
