# tokevo-services/services/core/internal/handlers/billing/billingadmin: tests

## handler_test.go

### `upstream`

upstream is a fake billing ops surface that records what reached it.

### `newRouter`

- `c.Set("principal", *principal)`: The key the auth middleware uses; RequireAdmin has already run in production by the time these handlers see a request.

### `TestRelay_GetForwardsQueryAndReturnsBillingsAnswerVerbatim`

- `do(r, http.MethodGet, "/v1/admin/billing/ops/wallets/org_00000000000000c1", "")`: A path parameter is escaped, not interpolated.

### `TestRelay_MutationNamesTheAdministratorAndRequiresAReason`

TestRelay_MutationNamesTheAdministratorAndRequiresAReason is the audit contract: billing records the actor as a token fingerprint and has one slot for a human, on_behalf_of. It must be the verified administrator, never what the body said, and a mutation without a reason must not leave core.

- `up.path = ""`: No reason: refused here, billing never sees it.

### `TestRelay_UnconfiguredIs503WithAHint`

- `var none *Handler`: A nil handler is equally safe.

### `TestRelay_UnreachableIs502AndBillingErrorsPassThrough`

- `srv := httptest.NewServer(http.NotFoundHandler())`: Closed server: transport failure.
- `` up := &upstream{status: http.StatusNotFound, payload: `{"error":{"code":"wallet_not_found"}}`} ``: Billing's own refusal comes back as billing said it.

## relay_body_test.go

### `TestRelayMutationForwardsFieldsByteForByte`

TestRelayMutationForwardsFieldsByteForByte: the relay owns exactly two fields — it requires reason and overwrites on_behalf_of — and every other value reaches billing as the operator typed it. A money surface must not turn 5.00 into 5 or round an id above 2^53.

- `forwarded, status := shapeMutationBody(c, h)`: relay() refuses without a client; capture the body the mutation would send by exercising the same shaping the handler does.
