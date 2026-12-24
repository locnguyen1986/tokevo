# tokevo-services/services/core/internal/handlers/billing/billingops: tests

## breakers_test.go

### `fakeBreakers.tripped`

- `tripped map[billingbreaker.Key]string`: cleared by, "" while tripped

## handler_test.go

### `newRouter`

newRouter mounts the two verbs the way the admin route does, with the principal already on the context — the surface takes the actor from there and nowhere else.

### `TestTheRedriveIsAuditedAgainstTheVerifiedPrincipal`

TestTheRedriveIsAuditedAgainstTheVERIFIEDPrincipal.

The audit row is the whole reason this is a verb rather than SQL somebody runs, and an actor taken from the request body would make it an audit trail of whatever the caller typed.

- `if !strings.Contains(repairs.audits[0].Reason, "misconfigured") {`: The reason is the OPERATOR's, recorded verbatim: the next person reads it.

### `TestAnUnattributableRepairIsRefused`

TestAnUnattributableRepairIsRefused.

No verified principal means no owner for the money movement. It is a 401 rather than a fallback to "unknown", which is the value an audit trail is worthless with.

### `TestAnUnknownActionAndAMissingReasonAreRefused`

TestAnUnknownActionAndAMissingReasonAreRefusedWithTheirOwnMessage.

They are 4xx rather than 500 because they are statements about what the operator asked for, and a 500 would make them retry a request the system will never accept.

- `if w.Code != http.StatusBadRequest {`: 400, not 409: the COMMAND is wrong, and retrying it unchanged is pointless. Answering a conflict would tell the operator to look at the state when the problem is what they typed.

### `TestEachRepairFailureClassGetsItsOwnStatus`

TestEachRepairFailureClassGetsItsOwnStatus.

Collapsing them was an operational cost rather than an aesthetic one: a database outage answered as 409 tells an operator to stop trying while a money message stays parked, and a malformed command answered as 500 tells them to retry something the system will never accept.

- `if strings.Contains(w.Body.String(), errStorage.Error()) {`: The body must NOT carry the repository's own text: it can contain a query, a constraint name or a hostname, and the operator's next action is the same either way.

### `TestGetShowsWhyAnEnvelopeIsParked`

TestGetShowsWhyAnEnvelopeIsParked, which is what an operator needs before deciding: redriving a malformed envelope twelve more times is not a repair.

- `if strings.Contains(w.Body.String(), "customer_charge") {`: The immutable payload is NOT exposed: showing it invites a request to edit it.

### `TestAnAttemptWithNoEnvelopeIsDiagnosed`

TestAnAttemptWithNoEnvelopeIsDiagnosedRatherThanJust404d.

It is a SETTLEMENT problem rather than a delivery one, and the operator's next step is different — so the answer says which.

### `TestAnUnconfiguredDeploymentAnswers503`

TestAnUnconfiguredDeploymentAnswers503RatherThanPanicking.

The routes are mounted in every deployment on purpose — a route that only exists once billing is switched on is a route nobody has called — so the off state has to be a state an operator can read.

### `TestANonUserPrincipalIsStillAttributable`

TestANonUserPrincipalIsStillAttributable, because a service credential running a scripted redrive is a legitimate operator — it just has to be named.
