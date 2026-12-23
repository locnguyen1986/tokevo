# tokevo-services/services/core/internal/handlers/inference/usagelimitguard

## guard.go

The admission coordinator takes the reservation in the transaction that writes the attempt row, so a producer holds its group id and compensates by that id.

### `ApplyAgentTags`

ApplyAgentTags marks a request on an agent's key and reads its request tags for that agent's budgets (usagelimits/tags.go). Both come only from the request itself: Agent from the gateway-signed service-account claim, never a header, so a personal key's tags stay labels whatever they say.

### `PrincipalOrgID`

PrincipalOrgID is principalOrgID for callers outside this package that must agree with usage attribution on which organization a request belongs to.

### `principalOrgID`

principalOrgID returns the authenticated principal's organization, as resolved by the auth middleware ("organization_id" context key). Usage attribution must never trust a client-supplied header here: usagelimits.ResolveSubject applies the explicit org without a membership check, so a spoofable header would let a caller charge quota — and attribute usage rows — to an arbitrary organization. (The previous X-Tokevo-Organization-ID header was exactly that, and nothing legitimate ever sent it; multi-org users therefore always fell through to the ambiguous nil fallback.)

### `CancelGroup`

CancelGroup releases a reservation by group id. Nil, empty and unknown groups are no-ops, so a caller need not know which mode reserved.

### `FinalizeGroup`

FinalizeGroup discharges a reservation by group id at the given amount.

### `FinalizeActualGroup`

FinalizeActualGroup discharges a reservation at the counts the request produced: the provider WAS reached but the usage row could not be written. Cancelling there would give back capacity for work that really happened.

### `WriteLimitExceeded`

- `refusal := result.TagRefusal`: Not an exhausted allowance: the request does not say whose it is. 400, no Retry-After — retrying the same request changes nothing.
- `v := result.Violations[0]`: The budget that refused, in the terms its page uses, so a client can say which one and when it frees up without reading the full result.
- `reqCtx.JSON(http.StatusTooManyRequests, refusaldialect.Envelope(refusaldialect.Of(reqCtx),`: The flat AZ-30 envelope unless the route answers refusals in its own dialect (refusaldialect); `result` and `budget` stay top-level siblings either way.
