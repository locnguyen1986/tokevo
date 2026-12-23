# ee/devtools/fakeairwallex

## control.go

The control surface and the browser page. Everything here is what a human (or the drop-in) would have done at the provider; each verb records the fact and delivers the webhook SYNCHRONOUSLY, so a caller can assert the receiver's verification from the answer.

### `server.controlPay`

controlPay is "the customer paid in the drop-in": a fresh card (or the named consent) settles the intent. An already-succeeded intent re-announces the same event, the redelivery the receiver must dedupe.

- `s.verifyConsent(c, cd)`: Paying with a consent in the drop-in verifies it too.

### `server.controlDecline`

controlDecline fails the intent's attempt (intent=), or scripts a consent to decline every later confirm (consent=).

### `server.controlRequireAction`

controlRequireAction parks an intent in REQUIRES_CUSTOMER_ACTION (intent=), or scripts a consent to need 3DS on every merchant-triggered confirm (consent=).

### `server.controlVerify`

controlVerify is "the customer verified the consent in the drop-in".

### `server.controlPause`

controlPause is a consent the provider still holds but will not charge.

### `server.controlDispute`

controlDispute opens a dispute against the intent's settled attempt.

### `server.controlDisputeMove`

controlDisputeMove moves a dispute to another stage/status, the way the scheme would, and announces it.

### `server.controlExternalRefund`

controlExternalRefund is a refund issued from the provider's dashboard: no metadata of ours, SUCCEEDED at once.

### `server.controlSettleRefunds`

controlSettleRefunds settles every RECEIVED refund now, for a test that does not want to wait for the settle delay.

### `server.controlOutage`

controlOutage scripts the login: `login=503` makes every login answer 503 (an outage: the adapter registers unavailable and retries), `login=0` clears it. A 401 is a configuration error and refuses boot; script it with login=401.

### `server.payPage`

payPage is the browser leg: what a web stub adapter lands on in place of the Airwallex drop-in. Pay settles the intent and follows return_url; Fail declines the attempt and stays.

## main.go

Command fakeairwallex is a DEVELOPMENT-ONLY stand-in for the Airwallex Payment Acceptance API, sufficient to drive the whole purchase, saved-card, dispute and refund flow against a local stack — the Airwallex half of the provider matrix ee/devtools/fakestripe covers for Stripe.

WHY IT EXISTS. The economic half of the multi-provider plan is proven by the DB-backed deposits suite over an in-process fake. That suite cannot exercise the HTTP surfaces a customer touches: the gateway's route policy for /v1/billing/webhooks/airwallex, the HMAC over x-timestamp ‖ body, the boot login, the request_id idempotency, the config route's providers map. This binary closes that gap by answering the Airwallex calls airwallexgw makes.

IT IS NOT AN AIRWALLEX SIMULATOR. It implements the fields this codebase reads and nothing else, and it is wired only into compose.dev.yml. Point a TEST-BAND billing service at it with TOKEVO_BILLING_AIRWALLEX_BASE_URL (env demo); airwallexgw refuses that variable on the live band, so it cannot be turned on in production by configuration.

```text
go run ee/devtools/fakeairwallex -addr :12112 -webhook-secret ...
```

Beyond the API it exposes control endpoints, because the flows under test need a provider that can be told what happened:

```text
POST /_control/pay?intent=int_…              the customer paid in the drop-in:
          [&consent=cst_…][&card=4242…]      attempt SETTLED, intent SUCCEEDED,
                                             emit payment_intent.succeeded
POST /_control/decline?intent=int_…          the attempt failed: intent back to
                                             REQUIRES_PAYMENT_METHOD, emit
                                             payment_attempt.failed_to_process
                                             and payment_intent.payment_failed
POST /_control/require-action?intent=int_…   park it in REQUIRES_CUSTOMER_ACTION
POST /_control/verify?consent=cst_…          the customer verified the consent
          [&card=4242…]                      in the drop-in: VERIFIED, emit
                                             payment_consent.verified
POST /_control/decline?consent=cst_…         script a consent to decline every
                                             later merchant-triggered confirm
POST /_control/require-action?consent=cst_…  script a consent to need 3DS
POST /_control/pause?consent=cst_…           PAUSED (present, not chargeable)
POST /_control/dispute?intent=int_…          open a dispute, default stage
          [&stage=&status=]                  CHARGEBACK / REQUIRES_RESPONSE,
                                             emit payment_dispute.<status>
POST /_control/dispute-move?dispute=dsp_…    move it (stage/status), emit
          &stage=&status=                    payment_dispute.<status>
POST /_control/external-refund?attempt=att_… refund outside our own saga,
          [&amount=10.00]                    SUCCEEDED, emit refund.succeeded
POST /_control/settle-refunds                settle every RECEIVED refund now
POST /_control/outage?login=503|0            make the login fail (MP-12 demo)
GET  /_control/state                         everything the fake holds
```

Each one signs its webhook the way Airwallex does — x-signature is the hex HMAC-SHA256 of x-timestamp ‖ raw body under the subscription secret — and POSTs it to -webhook-url, so the receiver's verification is exercised rather than bypassed. Objects carry no livemode; the fake is the demo environment.

The browser leg is /pay/\<intent>: the page a web stub adapter lands on in place of the Airwallex drop-in, with a Pay and a Fail button.

### `consent.Script`

Script decides what a merchant-triggered confirm does with this consent: "" succeeds, "decline" fails the attempt, "require_action" demands 3DS.

### `server.idem`

idem remembers a create's answer under (path, request_id). The persisted request machinery in the service exists for exactly this behaviour, so a fake without it would let a broken re-drive pass.

### `envOr`

envOr gives each flag a default from the environment, for deployments that set env but not args (the developer template's common chart has no args). An explicit flag still wins.

### `main`

- `addr := flag.String("addr", envOr("FAKEAIRWALLEX_ADDR", "127.0.0.1:12112"), "listen address (loopback by de...`: LOOPBACK BY DEFAULT: /_control/\* has no authentication. Compose overrides this to ":12112" inside the container, where the port mapping (127.0.0.1:12112:12112) is the boundary.

### `newNonce`

newNonce keeps ids distinct across restarts (see fakestripe for why the wall clock alone was not enough).

### `server.routes`

routes wires the whole surface. Every /api/v1/pa/\* route sits behind the bearer check, exactly as the real API does; login and the control surface do not.

### `server.login`

login is `POST /api/v1/authentication/login` with x-client-id and x-api-key: a bearer token that expires in 30 minutes. A missing or (when configured) wrong credential is 401 — the answer the adapter treats as a configuration error at boot; -outage flips it to 503, the answer it treats as an outage.

## objects.go

The Airwallex-shaped surface: JSON in, JSON out, decimal amounts, request_id idempotency, cursor and page_num paging where the adapter uses each.

### `decimal`

decimal renders minor units as the decimal string Airwallex uses.

### `minor`

minor parses a decimal amount exactly; a fraction of a minor unit is refused the way the real API refuses it.

### `server.body`

body decodes the JSON request body (numbers kept as json.Number) and stashes the raw bytes for the idempotency comparison.

### `server.replayed`

replayed answers a repeat of a create under the same (path, request_id): identical bytes replay the remembered answer, different bytes are refused — the behaviour the service's persisted-request machinery relies on.

### `corsPath`

corsPath is what a page from another origin may call: the two control paths the web app's stub payment form posts to, and the hosted payment page. The rest of /_control/ is driven by tests and curl.

### `server.eventJSON`

eventJSON is Airwallex's envelope: {id, name, account_id, data:{object}, created_at, version}.

### `server.deliver`

deliver signs and POSTs one event: x-timestamp (unix ms) and x-signature = hex HMAC-SHA256(secret, timestamp ‖ body). Returns what the receiver said, so a control caller can assert the verification happened.

### `server.confirmIntent`

confirmIntent is the merchant-triggered (or customer-triggered) confirm with a consent. The consent's script decides the outcome; the webhooks go out asynchronously, as the real ones do.

### `server.succeed`

succeed settles an intent on a fresh attempt: attempt SETTLED, intent SUCCEEDED with captured_amount == amount.

### `server.failAttempt`

failAttempt records a failed attempt; the INTENT survives it and goes back to REQUIRES_PAYMENT_METHOD with last_error — the shape MP-16 exists for.

### `page`

page slices one page, oldest first. The callers build `all` from a map, whose order changes on every call, so it is sorted here or pages would repeat and miss rows.

### `server.createRefund`

- `a.RefundedMinor += amount`: Reserved at creation, so a second refund cannot exceed what is left even while the first is still RECEIVED.
- `events = append(events, s.settleRefund(ref.ID)...)`: Settled inline: RECEIVED then SUCCEEDED, delivered in that order on one goroutine so a receiver never sees the settlement before the receipt.

### `server.settleRefund`

settleRefund moves a RECEIVED refund to SUCCEEDED and returns its event.

### `server.listDisputes`

listDisputes serves both listings the adapter uses: by payment_intent_id (the complete per-payment listing) and by from_updated_at/to_updated_at (the discovery window). The response's `page_after` cursor is sent as `page`.

### `server.deliverAsync`

deliverAsync posts events in the background, after the API answer — the order the real provider produces, and the one that exercises the receiver's "webhook before the create's response" race.
