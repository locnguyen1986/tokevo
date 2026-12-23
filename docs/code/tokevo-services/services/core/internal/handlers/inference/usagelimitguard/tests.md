# tokevo-services/services/core/internal/handlers/inference/usagelimitguard: tests

## agent_tags_test.go

### `TestApplyAgentTagsOnlyOnSignedAgentKeys`

Tags reach a budget only on an agent's key, and "agent" comes only from the gateway-signed service-account claim.

### `TestWriteLimitExceededTagRefusal`

A per-tag refusal is the client's to fix: 400 with the budget named, never the 429 a client reads as "allowance used", and no Retry-After.

## guard_test.go

### `TestResolveSubjectUsesPrincipalOrgNotClientHeaders`

- `c.Request.Header.Set("X-Tokevo-Organization-ID", "999")`: A client-supplied header must never attribute usage: usagelimits.ResolveSubject applies the explicit org without a membership check, so honoring the header would let a caller charge an arbitrary organization's quota.
- `c.Set("organization_id", uint(42))`: The org resolved by the auth middleware (principal attributes) applies.
