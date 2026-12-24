# ee/devtools/fakestripe: tests

## main_test.go

The fake is exercised the way the billing service and the web app's stub adapter drive it: form-encoded requests over HTTP, JSON back, and a webhook receiver that verifies the Stripe-Signature the way stripegw does.

### `newEnv`

- `s.publicURL = fake.URL`: receipt_url and the pay/setup pages are minted under publicURL, which is only known once the listener exists; nothing has hit the fake yet.

### `env.next`

next is the next webhook the receiver saw, in delivery order.

### `env.event`

event waits for a webhook of the given type, letting unrelated ones pass.

### `env.noEvent`

noEvent asserts nothing further arrives for a short while — the check that a replayed create did NOT re-run its side effects.

### `verifySig`

verifySig recomputes Stripe's v1 scheme: HMAC-SHA256 over "t.payload".

### `testCardPayment`

- `ev := e.event("payment_intent.succeeded")`: The webhook: signed, unexpanded, and carrying the metadata the receiver anchors on.
- `status, got := e.get("/v1/payment_intents/" + str(pi["id"]) +`: Retrieve with the expansions ReadPayment asks for.
- `status, _, _, raw := e.do(http.MethodGet, "/receipts/"+str(ch["id"]), nil, nil)`: The receipt page exists and shows the card.
- `_, pms := e.get("/v1/payment_methods?customer=" + cus + "&type=card")`: setup_future_usage attached the card to the customer.
- `status, errOut := e.post("/v1/payment_intents/"+str(pi["id"])+"/confirm", form())`: Confirming a succeeded intent again is refused, as Stripe does.

### `testDecline`

- `status, ch := e.get("/v1/charges/" + str(pi["latest_charge"]))`: The attempt left a FAILED charge behind as latest_charge.
- `pm2 := e.card("4000000000009995")`: The insufficient-funds card declines through the /confirm path too.
- `_, pi3 := e.post("/v1/payment_intents", form("amount", "500", "currency", "usd", "payment_method", str(pm2[...`: A payment_method without confirm sits in requires_confirmation.

### `testSetupIntent`

- `status, c := e.post("/v1/customers/"+cus, form("invoice_settings[default_payment_method]", str(pm["id"])))`: Default card, refused until attached — here it is attached.
- `other := e.card("4242424242424242")`: A foreign card cannot become the default.
- `status, det := e.post("/v1/payment_methods/"+str(pm["id"])+"/detach", form())`: Detach: gone from the list, default cleared, event delivered, still readable.
- `status, att := e.post("/v1/payment_methods/"+str(other["id"])+"/attach", form("customer", cus))`: Explicit attach of the other card, then it lists.

### `testIdempotency`

- `status, _, _, _ = e.do(http.MethodPost, "/v1/setup_intents", form("usage", "off_session"), hdr)`: Keys are scoped per endpoint: the same key elsewhere is a fresh request.
- `bad := e.card("4000000000000002")`: A declined confirm is remembered too, 402 and all, and its webhook is not sent twice.
- `good := e.card("4242424242424242")`: A successful confirm replays without minting a second charge.

### `testRequiresAction`

- `_, again := e.get("/v1/payment_intents/" + str(pi["id"]))`: A retrieve keeps it parked; the card stays scripted for every intent.
- `status, res := e.post("/_control/confirm?intent="+str(pi["id"]), nil)`: The customer completes 3DS.
- `status, out := e.post("/v1/payment_intents", form(`: Off-session with the same card: Stripe refuses with authentication_required and leaves the intent in requires_action.
- `_, fresh := e.post("/v1/payment_intents", form("amount", "100", "currency", "usd", "payment_method", str(e....`: _control/require-action parks any live intent; _control/decline fails it.

### `testScriptedCard`

- `status, out := e.post("/v1/payment_intents", form(`: The auto top-up job's confirm, made long after the card was scripted.
- `status, _ = e.post("/_control/confirm?pm="+str(pm["id"]), nil)`: Clearing the script: the next confirm goes through.

### `testCheckoutEmitsBoth`

- `_, ch := e.get("/v1/charges/" + chID)`: The checkout charge wears the default card and has a receipt.
- `e.post("/_control/pay?session="+str(sess["id"]), nil)`: Paying again re-announces the same charge (the receiver's dedupe case).

### `testCORS`

- `_, h, _, _ := e.do(http.MethodGet, "/v1/payment_methods/pm_missing", nil, nil)`: An actual (non-preflight) browser request carries the header too.
- `for _, p := range []string{"/v1/payment_intents", "/v1/payment_intents/pi_x", "/v1/charges/ch_x", "/v1/cust...`: Creating a payment intent, and reading charges, stay server-only. So does every control endpoint except confirm: nothing in a browser needs them, and with the compose override listening on every container interface a page a developer happens to visit should not be able to read the fake's state.

### `TestExpandAcceptsEveryClientParameterShape`

TestExpandAcceptsEveryClientParameterShape pins the fidelity property that matters most about this fake: Stripe's own clients disagree about how to serialise `expand`. curl and the JS SDK send `expand[]=x`; the GO SDK — the one the billing service uses — sends indexed keys, `expand[0]=x`. Reading only the bracket form made every retrieve from the service come back with `latest_charge` as a bare id, so the receipt url and the card brand were simply absent and the deposit settled without them. Nothing failed anywhere: the fake invented an integration bug production does not have.

- `e.next()`: drain payment_intent.succeeded
- `code, got := e.get("/v1/payment_intents/" + id)`: With NO expansion asked for it stays a bare id, as Stripe does.

### `TestNewNonceSurvivesAFastRestart`

TestNewNonceSurvivesAFastRestart pins the nonce's shape and the property the crash-loop fix bought: two processes started within the same second must not mint the same ids. The first cut used whole seconds, so a restart inside one second replayed the ids of the run it replaced.

### `TestReturnURLMustBeAnAbsoluteHTTPURL`

TestReturnURLMustBeAnAbsoluteHTTPURL — the setup page's return_url and the pay page's success_url/cancel_url are browser redirects, so only an absolute http(s) URL with a host is followed.

### `testPayPage`

- `post := func(path string) (int, string) {`: post answers the status and the Location header.
- `id := session("http://app.test/done?session_id={CHECKOUT_SESSION_ID}", "http://app.test/cancelled")`: The happy path: the page renders, Pay delivers both webhooks and lands on success_url with the session id substituted for {CHECKOUT_SESSION_ID}.
- `id = session("http://app.test/done", "http://app.test/cancelled?from=fake")`: Cancel expires an open session and follows cancel_url.
- `for _, bad := range []struct{ success, cancel, action, label string }{`: The return URLs are whatever the session's creator sent. A scheme a browser would execute, or a bare path, is refused at the redirect — the same rule the setup page applies to return_url — instead of being issued.
- `e.next()`: The payment itself still happened — the webhooks went out before the redirect was refused — so drain them to keep the receiver in step.
- `code, _ = post("/pay/cs_missing/confirm")`: A session that is not there is a 404 on every leg, including the one markPaid answers for after the outer lookup released the lock.

### `testClientSecretOnConfirm`

testClientSecretOnConfirm pins the check Stripe applies to /confirm and this stub used to skip: a browser (publishable key) must present the intent's client_secret, any caller that presents one must present the right one, and the secret-key path — stripe-go, which never sends it — is not asked.

- `status, out := e.post(path, form("payment_method", str(pm["id"]), "client_secret", secret+"x"))`: A wrong secret is refused whoever presents it.
- `status, _, out, _ = e.do(http.MethodPost, path, form("payment_method", str(pm["id"])),`: A publishable-key caller with no secret at all is refused.
- `status, out = e.post(path, form("payment_method", str(pm["id"]), "client_secret", secret))`: The right secret confirms.

### `TestExternalRefundShape`

A refund's expanded charge states when the charge was made, and a dashboard refund's id carries the per-run nonce so a restart cannot repeat it.
