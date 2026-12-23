# ee/devtools/fakeairwallex: tests

## main_test.go

The fake's own contract: what airwallexgw reads, signed the way airwallexgw verifies. A receiver stands in for billing and checks the HMAC.

### `TestPayDeclineAndCancelFollowTheIntentLifecycle`

- `res := e.control("/_control/decline?intent=" + id)`: A decline leaves the intent PAYABLE with last_error (MP-16's premise).
- `e.control("/_control/pay?intent=" + id + "&card=5555555555554444")`: Then the customer pays: SUCCEEDED with captured_amount == amount.
- `e.control("/_control/pay?intent=" + id)`: Paying again re-announces; cancelling a paid intent is refused.

### `TestConsentsVerifyChargeAndFollowTheirScripts`

- `pi := str(e.intent(cus, "int-c1")["id"])`: Unverified: a confirm is refused.
- `out := e.api(http.MethodPost, "/api/v1/pa/payment_intents/"+pi+"/confirm", map[string]any{`: A merchant-triggered confirm succeeds and settles.
- `e.control("/_control/decline?consent=" + cid)`: Scripted decline: the intent stays payable with last_error; scripted 3DS: REQUIRES_CUSTOMER_ACTION.
- `e.control("/_control/pause?consent=" + cid)`: Paused is present and unchargeable; disabled is gone from the list.

### `TestRefundsAndDisputesAgainstASettledAttempt`

- `ref := e.api(http.MethodPost, "/api/v1/pa/refunds/create", map[string]any{`: Our own refund: RECEIVED on create, SUCCEEDED (settle delay 0) with its event.
- `if status, _ := e.call(http.MethodPost, "/api/v1/pa/refunds/create", map[string]any{`: Over-refund refused; the attempt's refunded_amount reflects the total.
- `e.control("/_control/dispute?intent=" + id)`: A dispute: default CHARGEBACK / REQUIRES_RESPONSE, then WON.
- `e.control("/_control/dispute?intent=" + id + "&stage=RFI&status=REQUIRES_RESPONSE")`: The discovery window lists by updated_at with cursor paging.

### `TestConsentPagesAreStable`

Every row appears exactly once across the pages, in the same order each time.
