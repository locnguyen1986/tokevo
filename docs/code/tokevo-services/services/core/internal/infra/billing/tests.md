# tokevo-services/services/core/internal/infra/billing: tests

## authorization_client_test.go

### `grantBody`

grantBody is the answer a conforming peer gives to authorizeReq(): the exact requested ceiling, at the canonical scale, in the requested currency. Anything else is a protocol violation and is tested as one.

### `TestAuthorize_SendsTheADR0001SemanticCore`

TestAuthorize_SendsTheADR0001SemanticCore pins the wire shape. Every field of the Authorize semantic core (AZ-6's table) must be on the wire, or billing cannot compare a retry against the stored operation — and a comparison that omits a field is a field the protocol has promised not to notice.

- `require.IsType(t, "", got["max_amount"])`: Amounts are decimal STRINGS. A JSON number decodes to float64 in most decoders, and a float money value is a rounding error waiting for a large enough figure.
- `require.Empty(t, got["idempotency_key"])`: There is deliberately no transport idempotency header: charge_event_id in the payload IS the key (ADR-0001 §2), and a second key would be a second answer to "is this the same operation".

### `TestAuthorize_AmountsAreRenderedAtAFixedScale`

TestAuthorize_AmountsAreRenderedAtAFixedScale is the protocol hazard the fixed scale exists to close, and it is not cosmetic.

ADR-0001 §6 compares a retry against the STORED operation field by field, as strings. decimal.String() trims trailing zeros, so the same amount reaches the wire as "5" from one computation and "5.000000000000" from billing's numeric(24,12) column — and those strings are unequal, so a legitimate transport retry would be classified DIVERGENT and answered 409 authorization_semantics_conflict WITH AN ALERT (AZ-13). That is a paged incident manufactured by a formatting difference.

The test drives several spellings of the same value and asserts they all render identically.

- `var got map[string]any`: And a value with real sub-micro precision survives at full scale — the whole reason the storage is numeric(24,12).

### `TestAuthorize_RejectsARequestThatCannotBeSentFaithfully`

TestAuthorize_RejectsARequestThatCannotBeSentFaithfully. Both refusals are about what core ASKS for, and both are refused before the round trip because sending them would obtain a hold that then has to be compensated.

- `"more precision than the canonical scale",`: amountString would silently ROUND it, so core would freeze one figure and billing would reserve another.

### `TestAuthorize_RejectsAnUnusableGrant`

TestAuthorize_RejectsAnUnusableGrant runs at the layer that can see the RENDERING as well as the value.

The client used to parse authorized_amount and accept whatever came back. Every case here is an answer core would otherwise have frozen onto the attempt as the figure every settlement is validated against (AT-20), and each one is answered with unavailability — so the coordinator compensates and the client sees a 503, never a 402.

- `"a noncanonical rendering of the right number",`: "5" and "5.000000000000" are the same number and different strings, and ADR-0001 §6 compares operations AS STRINGS. A peer that renders the first will classify its own stored value as DIVERGENT on the next retry and answer 409 with an alert (AZ-13), so accepting it means core has confirmed a hold whose retry is a paged incident.

### `TestAuthorize_AcceptsTheExactGrant`

TestAuthorize_AcceptsTheExactGrant is the positive half: a conforming answer is accepted and its currency is carried through, so the coordinator can check it too rather than trusting this client to have done so.

- `` `{"code":"stored_result","authorized_amount":"5.000000000000","currency":"USD"}`, ``: stored_result is the protocol's answer to an equal retry, and it grants the same hold (AZ-12).

### `TestAuthorize_RefusalMapping`

TestAuthorize_RefusalMapping is the ADR-0001 §9 table on the wire. The one that matters most is that nothing except a CONFIRMED insufficiency becomes a 402: telling a funded customer to buy credits because billing answered oddly is an accuracy failure (AZ-31).

- `"a 5xx is an error, not a refusal", http.StatusBadGateway,`: A 5xx has no refusal to pass through: it is an outage, and the coordinator turns it into 503 after compensating.
- `"a semantics conflict is an error", http.StatusConflict,`: A semantics conflict means a retry asserted something different. It is a bug to page on, not a balance statement — so it must not become 402.
- `{`: Status/code MISMATCHES

  The status alone is not enough. A 402 carrying billing_unavailable — a plausible shape from a peer whose own dependency is down — used to become "confirmed insufficient credit", which is exactly the accuracy failure AZ-31 exists to prevent: a funded customer told to buy credits because something else broke.
- `"a refusal code on a 200 is not a refusal", http.StatusOK,`: The other direction: a genuine refusal code arriving on a status the protocol does not pair it with. Fail closed rather than pick whichever half looks more authoritative.

### `TestAuthorize_A2xxThatIsNotAGrantIsNotAGrant`

TestAuthorize_A2xxThatIsNotAGrantIsNotAGrant. Proceeding on a 200 whose code is not "authorized" would dispatch against a hold that does not exist, and the settlement would then have no authorization to capture from.

- `` `{"code":"authorized"}`, ``: no amount at all

### `TestUnconfiguredClientFailsClosed`

TestUnconfiguredClientFailsClosed is the property that lets this package land before billing is deployed without becoming a hazard.

A client that silently succeeded when unconfigured would turn a missing environment variable into free inference for every ENFORCED org — and it would look exactly like a working deployment, because nothing would error.

### `TestTransportFailureIsUnavailability`

TestTransportFailureIsUnavailability: a timeout or a refused connection leaves it unknowable whether any byte reached billing, which is exactly why the coordinator compensates with a tombstoning Cancel rather than assuming either way. What the client owes is the right error TYPE.

- `srv.Close()`: nothing is listening now

### `TestCancel_IsTotalOverEveryTerminalAnswer`

TestCancel_IsTotalOverEveryTerminalAnswer. Cancel is the compensation the coordinator and the reaper issue unconditionally for crash point K2, so every answer that means "the authorization holds nothing" must be success — including the tombstone it creates when no row existed (AZ-7).

### `TestAcknowledgementPairsAreTheContractsOwn`

TestAcknowledgementPairsAreTheContractsOwn pins what the derivation produces.

The pairs are DERIVED from billingcontract's transition table rather than listed, so an ADR change cannot leave core accepting an answer the protocol no longer gives. This test is the other half of that: it states, as literals, what the derivation currently yields, so a change to the table shows up here as a diff to read rather than as a silently widened or narrowed set.

Both halves are visible in it. Cancel accepts NO 409 — `409 stranded_requires_resolution` and `409 cancel_over_capture` both leave the hold live. Strand accepts exactly one — `409 already_terminal`, where the money is resolved and there is nothing left to alarm about.

- `refused map[int][]string`: refused are answers that must NOT discharge the obligation, with the reason.
- `200: {"authorized", "stranded", "captured"},`: `200 authorized` is the one that used to make core write CANCELLED while the customer's credit was still reserved.

### `TestCancel_RefusesAnAnswerThatIsNotAnAcknowledgement`

TestCancel_RefusesAnAnswerThatIsNotAnAcknowledgement. Cancel accepted ANY 2xx, so `200 authorized` — a peer that answered the wrong operation, or one whose codes drifted — made core write CANCELLED over an authorization that still held the customer's credit. AT-8 makes that a false terminal statement, and terminal statements stop anyone looking again.

- `` {"a 201 carrying the right code", http.StatusCreated, `{"code":"cancelled"}`}, ``: 201 is not in the protocol's table at all: every Cancel answer is a 200.

### `TestStrand_RefusesAnAnswerThatIsNotAnAcknowledgement`

TestStrand_RefusesAnAnswerThatIsNotAnAcknowledgement is the other half of Cancel's guard, and the obligation it protects is subtler than Cancel's.

strand_pending exists because the local UNCERTAIN transition and the billing-side alarm are two different facts. Clearing it on an arbitrary answer leaves a hold that is ACTIVE with no alarm on it — indistinguishable from a healthy reservation — and the reaper's recovery for an UNCERTAIN row is "finalize", never "strand again", so nothing would ever look at it again.

- `` {"already_terminal on a 500", http.StatusInternalServerError, `{"code":"already_terminal"}`}, ``: The old code accepted already_terminal / stored_result at ANY status.

### `TestRefusalMismatchAlerts`

TestRefusalMismatchAlerts.

A status/code disagreement already became a 503, which is correct — but a 503 is indistinguishable in every dashboard from a 503 caused by billing being down. So a peer that had started answering wrongly looked exactly like an outage that never resolved, and the accuracy failure AZ-31 exists to prevent would have been invisible for as long as the outage was tolerated.

### `TestCancel_RefusesToSwallowADisagreementAboutMoney`

TestCancel_RefusesToSwallowADisagreementAboutMoney. A cancel over a captured authorization means core believed the provider was never contacted while billing has a charge. That is the one case where the two sides disagree about money, and returning nil would hide it.

### `TestCancel_RefusesAStrandedAuthorization`

TestCancel_RefusesAStrandedAuthorization: a STRANDED hold is post-contact, so cancelling it would assert non-contact nobody established (AT-8). The caller must leave it for the finalizer.

### `TestStrand_AcceptsAPostSettlementReordering`

TestStrand_AcceptsAPostSettlementReordering. A Strand arriving after the attempt settled is a legitimate reordering, not a fault: the authorization is already terminal and there is nothing left to alarm about.

### `TestActivationCeiling_RefusesWhatItCannotHonestlyServe`

TestActivationCeiling_RefusesWhatItCannotHonestlyServe.

C1 replaced the static activation source with the billing-backed cache, but the boot guard it carried is the same fact and had to survive: a deployment whose ceiling is above DISABLED with no reachable peer would either write attempt rows nothing settles or 503 every billable request, and the operator would find out from production traffic. Refusing at boot turns that into a startup error with the reason in it.

- `src, err := billing.NewCachedActivationSource(nil, billing.CeilingDisabled, 0, log)`: DISABLED needs no peer: it is core's own default, and there is nothing for it to be stale about while the service that enrols orgs is undeployed.
- `peer := &fakeSnapshots{}`: With a peer both are legitimate.
- `for _, m := range []billing.ModeCeiling{"ENFORCING", "ENFORCED", "PAUSED_CLOSED", "INVENTED"} {`: The per-ORG state names are not ceilings. They are refused by config.Load with the "per-organization" message; here the cache simply does not know them.

### `TestActivationCache_DisabledCeilingAnswersLocallyWithAnExpiry`

TestActivationCache_DisabledCeilingAnswersLocallyWithAnExpiry pins plan r4-1 plus the p99 property of the DISABLED default.

The expiry matters because a cache entry with no valid_until is what lets a partitioned replica keep treating stale SHADOW as authoritative after a cutover; populating it even on the local answer means the coordinator's Expired() path is exercised in every environment rather than only after activation day.

The "no peer contacted" assertion matters for a different reason: the default deployment must pay nothing for billing being compiled in, and a test is the only thing that keeps that true as the code grows.

- `_, err = src.Resolve(context.Background(), "")`: An empty subject is refused rather than answered DISABLED: under DISABLED the coordinator proceeds unbilled, so answering it for an unresolvable subject would turn an attribution bug into free inference.

### `fakeSnapshots`

fakeSnapshots is a billing.SubjectSnapshotSource that answers from a script.

## export_test.go

This file exposes the acknowledgement tables to the external test package.

They are unexported because nothing outside this package may decide what discharges a money obligation. But they are DERIVED from billingcontract's transition table rather than written down, and a derivation nobody asserts on is a derivation that can silently widen — so the test needs to see the result, and only the result.

### `AcknowledgementPairsForTest`

AcknowledgementPairsForTest returns the derived acknowledgement set for an operation, keyed by the operation's protocol name.

## settlement_agent_test.go

### `TestSettlementWriterPreservesAgentAttribution`

The SETTLED write path carries the agent classification exactly as the bypassed path does. Without this the gated (billed) rows — the ones that matter most — would read Unassigned while free traffic was attributed.

## settlement_dimensions_test.go

### `TestSettlementWriterCarriesTheInsightsJoinLabels`

TestSettlementWriterCarriesTheInsightsJoinLabels pins the second hop of the gated write: the client-attached labels on the settler's row must reach the token_usage insert. A test on the creditgate hop alone passes when this adapter forgets them, and then every settled row links by window at best.

### `settledColumnsNeverWritten`

settledColumnsNeverWritten are the token_usage columns the settlement adapter leaves to someone else. Every other column must be filled from a fully populated UsageRow; the creditgate parity test (TestSettledAndBypassedRowsCarryTheSameColumns) then checks the values against the bypassed row.

### `TestSettlementWriterFillsEveryColumn`

TestSettlementWriterFillsEveryColumn writes a UsageRow with every field set and requires every token_usage column outside settledColumnsNeverWritten to be set on the insert, so a new UsageRow field that the adapter forgets to map, or a new column the settled path never fills, fails here.
