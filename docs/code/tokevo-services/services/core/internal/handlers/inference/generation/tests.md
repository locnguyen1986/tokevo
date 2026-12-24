# tokevo-services/services/core/internal/handlers/inference/generation: tests

## handler_test.go

The generation lookup

The properties under test are the ones that would be expensive to get wrong:

1. A generation belonging to another organization answers 404, NOT 403 — a 403 confirms that an execution id exists, which turns the endpoint into an oracle over other orgs' traffic.
2. The scope reaches the REPOSITORY. A handler that filtered after the fetch would pass the same 404 assertion while loading another org's money into this process, so the fake records what it was asked rather than only what it answered.
3. The correlation search always answers a LIST, and an empty result is a successful 200 rather than a 404 (A0 EX-5: the value is not unique, so "no matches" is a definite answer to a search).
4. `total_cost` is the customer charge and renders as an exact JSON number.

The unbilled and undecided shapes

### `wrongSubj`

wrongSubj is what the org-id -> subject RESOLVER answers in every test in this file, and it is deliberately not callerSubj.

That is the C1 pin, applied to the whole suite at once: the readable subject comes from the signed `tokevo.billing.subject_id` claim, so no assertion here may pass because the resolver agreed with it. Before the fix the resolver decided the scope and every scope assertion below saw this value.

### `fakeRepo.gotScope`

What the handler asked for. Asserted directly, because "the scope reached the query" is the security property and an answer alone cannot demonstrate it.

### `callAs`

callAs is call with the signed payer claim spelled out, so a test can drive the case auth actually emits for a caller who is no longer an admissible payer for their active org: a numeric organization id and NO subject.

### `TestGetGenerationReturnsTheSettledCharge`

- `require.Equal(t, callerSubj, repo.gotScope.BillingSubjectID)`: 2. THE SCOPE REACHED THE QUERY.

### `TestAForeignGenerationIs404NotFound`

TestAForeignGenerationIs404NotFound is property 1.

The repository answers nil for an execution id that is not the caller's, because the scope is in its WHERE clause — so the handler genuinely cannot tell "no such generation" from "somebody else's", and the status code must not pretend otherwise.

### `TestTheReadableSubjectIsTheSignedClaimNeverTheNumericOrg`

TestTheReadableSubjectIsTheSignedClaimNeverTheNumericOrg is the C1 read-side pin (contract BS-3/PB-8).

The identity under test is the one AUTH ACTUALLY EMITS for a user who was removed from the organization they were last active in: `organization_id` is still B (`users.active_organization_id` survives the removal, and auth deliberately does not narrow the numeric claim — it is the RBAC/analytics scope), and there is NO billing-subject claim, because the admissibility subquery requires a live ACTIVE membership.

Before C1 this handler translated that numeric claim and handed the caller org B's per-request CHARGES for as long as the credential lived. The `wrongSubj` resolver answer stands in for that translation: if it reaches the scope, the leak is back.

What the caller is left with is the numeric-org half — `token_usage` rows for generations billing never admitted — and that is deliberate rather than residual: `token_usage` is attributed by numeric org throughout the service, the repository's `NOT EXISTS (billing_attempts …)` clause keeps every BILLED generation out of it, and re-scoping the unbilled half is a tenancy question rather than a payer one.

- `"a whitespace claim is no claim": {"   ", ""},`: Whitespace is not a subject. BS-2 makes it opaque and case-sensitive, so the only legal normalisation is "trim, then require non-empty".

### `TestWithNoPayerClaimNoBilledGenerationIsReadable`

TestWithNoPayerClaimNoBilledGenerationIsReadable states the consequence in the repository's own terms, so the pin does not rest on the scope struct alone.

`Scope.Valid()` is still true (the numeric org is present), so the read runs — and both halves of the query then decline: the subject-scoped half is skipped on an empty subject, and the correlation search has nowhere to look because `client_request_id` lives only on the attempt row.

### `TestAnEmptySearchIs200WithAnEmptyArray`

TestAnEmptySearchIs200WithAnEmptyArray — never a 404, and never `null`.

### `TestHasMoreIsSetWhenThePageFills`

TestHasMoreIsSetWhenThePageFills tells a caller to ask for the next one.

### `TestAPendingGenerationPublishesNoCharge`

TestAPendingGenerationPublishesNoCharge — the charge is undecided, and a zero would be a claim the finalizer is about to contradict.

- `require.Equal(t, json.Number("0.5"), data["authorized_amount"])`: The ceiling is still published: the request was admitted under one.

### `TestAnUnmeteredGenerationOmitsTheTokenCounts`

TestAnUnmeteredGenerationOmitsTheTokenCounts — "not measured" and "measured as nothing" are different answers, and zeros would render the second.

### `dataObject`

dataObject decodes the envelope with UseNumber, so money assertions are on the digits that went over the wire rather than on a float64 the test produced.
