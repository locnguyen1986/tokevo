# ee/services/billing/internal/infrastructure/airwallexgw: tests

## disputes_contract_test.go

### `TestDisputeReasonObject`

Fixtures follow the provider's documented wire contract, independently of fakeairwallex: reason is an object; page_after is returned and sent as page. https://www.airwallex.com/docs/api/2022-09-09/payments/payment_disputes

### `TestDiscoveryOutOfTimeIsAnUnfinishedWindow`

Its own deadline leaves an unfinished window for the caller to halve; a caller that went away is an error.

## gateway_test.go

The adapter over an httptest fake of exactly the Airwallex shapes it uses. What these tests pin is the adapter's OWN contract — boot behaviour, exact amounts, the derived request_id, the HMAC, the mappings — not Airwallex.

### `TestNewRefusesEveryBandDisagreement`

TestNewRefusesEveryBandDisagreement pins MP-8 / MP-12's local checks: prod ⇔ live, no base URL on live, env required, currency known.

### `TestBootLoginDistinguishesConfigurationFromOutage`

TestBootLoginDistinguishesConfigurationFromOutage pins MP-12: a rejected credential refuses boot; an unreachable provider registers unavailable and its calls answer a retryable 503 until a background login succeeds.

- `f.loginRC.Store(0)`: The background retry picks up once the provider answers.

### `TestDerivedRequestIDIsFixedLengthAndFromTheKeyAlone`

TestDerivedRequestIDIsFixedLengthAndFromTheKeyAlone pins MP-10's derivation: 61 characters, under Airwallex's 64, computed from the persisted key only.

### `TestWebhookVerifiesHMACOverTimestampAndBody`

TestWebhookVerifiesHMACOverTimestampAndBody pins the order: signature first, then the tolerance window, then the band on our own metadata.

### `TestClassifyFollowsMP16`

TestClassifyFollowsMP16 pins the table: failures are RE-READ requests with no status hint, success is a paid claim, consents attach/detach, and the `mtd_` detach carries the customer.

### `TestDisputeStateMappingParksTheUnconfirmedRow`

TestDisputeStateMappingParksTheUnconfirmedRow pins the table, including the PRE-CHARGEBACK ACCEPTED/EXPIRED/LOST row that stays UNMAPPED until Q2 is answered.

### `TestCreatePaymentIntentIsCreateOnlyAndConfirmDeclinesOffSessionChallenge`

TestCreatePaymentIntentIsCreateOnlyAndConfirmDeclinesOffSessionChallenge pins MP-15 and the confirm semantics, plus the exact decimal body.

- `confirmed, err := g.ConfirmPaymentIntent(context.Background(), billing.ConfirmPaymentIntentInput{`: A merchant-triggered confirm answered REQUIRES_CUSTOMER_ACTION is a DECLINE.

### `TestConfirmRefusalIsReReadNotAssumed`

TestConfirmRefusalIsReReadNotAssumed pins the confirm's 4xx branch (MP-16): the intent's own state decides, the re-read's failure is the answer when it fails, a foreign intent is a provenance refusal, and only a decline code on THIS refusal makes a decline — the intent's `last_error` may be an earlier attempt's.

- `pi, err := g.ConfirmPaymentIntent(context.Background(), in)`: A decline code on the refusal itself + a payable intent = the decline, in THIS refusal's words.
- `confirmStatus, confirmCode = 400, "validation_error"`: A non-decline 4xx is NOT promoted to a decline by the intent's last_error.
- `intent["status"] = "SUCCEEDED"`: The intent already charged: the re-read's SUCCEEDED is the answer.
- `readStatus = 503`: The re-read failed: ITS failure is returned (retryable, so the caller parks or retries), not the confirm's terminal 4xx.
- `readStatus = 0`: The re-read answered another intent: a provenance refusal.

### `TestDecimalOfRefusesAnUnknownExponent`

TestDecimalOfRefusesAnUnknownExponent: the outbound bridge fails closed like the inbound one — no currency or an unknown one is a refusal, never the deployment's default scale.

### `TestReadPaymentIntentIsPaidOnlyWhenCapturedEqualsAmount`

- `f.handlers["GET /api/v1/pa/payment_intents/int_1"] = func(w http.ResponseWriter, r *http.Request) {`: An embedded attempt that names NO parent has its provenance READ, never assumed: the attempt's own record decides, and a foreign or parentless one is refused before it can become the charge handle.

### `TestTokenIsRefreshedOnA401Once`

TestTokenIsRefreshedOnA401Once pins the token client's one retry.
