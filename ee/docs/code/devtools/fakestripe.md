# ee/devtools/fakestripe

## control.go

The control surface for intents and the browser pages the Elements flow lands on. The Stripe-shaped handlers themselves are in intents.go.

### `server.controlConfirm`

controlConfirm is "the customer completed 3DS": it succeeds an intent regardless of its card's script and delivers the webhook synchronously. A succeeded intent is re-announced with the same charge, the redelivery the receiver must dedupe. With only pm=, it clears that card's script.

### `server.controlDecline`

controlDecline fails a payment intent with card_declined now (intent=), or scripts a saved card so every LATER confirm declines (pm=) — the auto top-up case, where the job creates the intent long after the test set the card up.

### `server.controlRequireAction`

controlRequireAction parks a payment intent in requires_action (intent=), or scripts a saved card to need 3DS on every later confirm (pm=).

### `server.setupPage`

setupPage is the hosted leg of saving a card: GET renders a "Save card" button; POST .../confirm mints a visa 4242, attaches it, succeeds the intent, delivers setup_intent.succeeded FIRST (so the return leg races the inbox, as with Stripe) and redirects to return_url — carrying setup_intent, setup_intent_client_secret and redirect_status the way Stripe's redirect does.

### `server.receiptPage`

receiptPage is what a charge's receipt_url points at.

### `safeReturnURL`

safeReturnURL admits only the shape a browser redirect back to the web app takes: an absolute http or https URL with a host. Anything else — a scheme like javascript:, a bare path, an empty host — is refused. Stripe's own return_url takes the same shape; the fake is dev-only and on loopback, and still should not be the one place in the tree that redirects wherever it is told.

## intents.go

This file is the Elements-shaped half of the fake: what stripe-go calls when the billing service saves a card (setup intents), charges one in-app or off-session (payment intents), and manages the saved cards themselves. As with the checkout half, only the fields this codebase reads are modelled.

Outcomes follow Stripe's test cards. A payment method made from 4000000000000002 or 4000000000009995 declines every confirm; one made from 4000002500003155 parks every confirm in requires_action until /_control/confirm completes it. Anything else succeeds.

### `server.updateCustomer`

- `s.fail(w, 400, "invalid_request_error", "",`: Stripe refuses a default that is not attached to the customer, which is what keeps "set default" behind "setup intent succeeded".

### `server.customerRef`

customerRef resolves a customer id, materialising a cus_ id the fake has never seen. A billing database that outlives a fake restart still holds the previous run's customer ids; refusing them, as Stripe would, would make every saved-card flow fail until the schema is reset too. Anything not shaped like a customer id is refused.

### `server.listPaymentMethods`

listPaymentMethods lists a customer's ATTACHED methods, newest first; a detached one is still retrievable by id but is no longer anybody's card.

### `server.detachPaymentMethod`

- `if c := s.customers[pm.CustomerID]; c != nil && c.DefaultPaymentMethodID == pm.ID {`: Stripe clears invoice_settings.default_payment_method when that method leaves the customer; a default pointing at a detached card is a shape the billing service would otherwise have to defend against.

### `scriptForNumber`

scriptForNumber is the fake's reading of Stripe's test cards: the generic decline, the insufficient-funds decline, and the always-authenticate card.

### `cardFromToken`

cardFromToken maps Stripe's test tokens onto the same cards.

### `server.confirmSI`

confirmSI attempts a setup intent with its (or the given) payment method. It returns a non-nil body only for an ERROR; on 200 the caller renders the intent with the expansions it was asked for. force skips the card's script, which is what completing 3DS through /_control/confirm means.

- `pm.CustomerID = si.CustomerID`: Stripe attaches the method to the intent's customer on success; that is the whole point of a setup intent.

### `server.intentMethod`

intentMethod resolves the payment method an intent is being confirmed with, with Stripe's refusals for a missing, unknown, detached or foreign one.

### `server.confirmPI`

confirmPI attempts a payment intent. Same contract as confirmSI: a non-nil body is an error response; on success the caller renders the intent.

- `pi.LastPaymentError = cardError("authentication_required", "authentication_required",`: A saved card that needs 3DS cannot be charged behind the customer's back: Stripe refuses the off-session confirm with authentication_required and leaves the intent in requires_action for the customer to complete on-session.

### `server.succeedPI`

succeedPI mints the charge and moves the intent to succeeded.

- `pm.CustomerID = pi.CustomerID`: setup_future_usage is "save this card": Stripe attaches it on success.

### `server.declinePI`

declinePI records a card_declined attempt: a FAILED charge becomes latest_charge, the intent drops back to requires_payment_method, and the error body that the API answers with is the same map the event carries as last_payment_error.

### `server.mintCharge`

mintCharge creates the charge a confirm produced and points the intent's latest_charge at it. pm is nil for a hosted-checkout payment, which gets the default card; failure is the failure_code of a declined attempt.

### `server.requireClientSecret`

requireClientSecret is the check Stripe applies to a confirm: a caller acting with a PUBLISHABLE key (a browser) must present the intent's client_secret, and any caller that presents one must present the right one. A secret-key caller (the billing service, through stripe-go) never sends it and is not asked to. It answers false after writing the refusal.

## main.go

Command fakestripe is a DEVELOPMENT-ONLY stand-in for the Stripe API, sufficient to drive the whole purchase, dispute and refund flow against a local stack.

WHY IT EXISTS. The economic half of B3/B4a/B4b is proven by the DB-backed deposits suite, which drives an in-process fake over real PostgreSQL. That suite cannot exercise the HTTP surfaces a customer actually touches: the gateway's route policy, the delegation JWT, the checkout callback's binding token, the webhook's signature verification, the balance the web app reads. This binary is what closes that gap on a developer's machine, by answering the nine Stripe calls stripegw makes.

IT IS NOT A STRIPE SIMULATOR. It implements the fields this codebase reads and nothing else, and it is deliberately not wired into any compose file or Makefile target that a deployment uses. Point a TEST-BAND billing service at it with TOKEVO_BILLING_STRIPE_BASE_URL; stripegw refuses that variable on the live band, so it cannot be turned on in production by configuration.

```text
go run ee/devtools/fakestripe -addr :12111 -webhook-secret whsec_...
```

Beyond the Stripe surface it exposes control endpoints, because the flows under test need a provider that can be told what happened:

```text
POST /_control/pay?session=cs_...         mark a session paid, emit
                                          payment_intent.succeeded and
                                          checkout.session.completed
POST /_control/dispute?charge=ch_...      open a dispute, emit
                                          charge.dispute.created
POST /_control/external-refund?charge=... refund outside our own saga,
                                          emit charge.refunded
POST /_control/confirm?intent=pi_|seti_   succeed an intent (the customer
          [&payment_method=pm_]           completed 3DS), emit
                                          payment_intent.succeeded or
                                          setup_intent.succeeded
POST /_control/decline?intent=pi_         fail it with card_declined, emit
                                          payment_intent.payment_failed
POST /_control/decline?pm=pm_             script a saved card to decline on
                                          every later confirm
POST /_control/require-action?intent=pi_  park it in requires_action, emit
                                          payment_intent.requires_action
POST /_control/require-action?pm=pm_      script a saved card to need 3DS
GET  /_control/state                      everything the fake holds
```

Each one signs its webhook the way Stripe does (t=…,v1=HMAC-SHA256 of "t.payload") and POSTs it to -webhook-url, so the receiving service's signature check is exercised rather than bypassed.

The Elements-shaped surface (setup intents, payment intents, payment methods, customer updates) lives in intents.go, its control endpoints and browser pages in control.go; the browser legs are /pay/\<session>, /setup/\<setup_intent> and /receipts/\<charge>.

### `card`

card is the slice of a card Stripe exposes on payment methods and charges.

### `defaultCard`

defaultCard stands in wherever a charge exists without a payment method of its own — a hosted-checkout payment, where the fake never saw a card.

### `charge.Status`

Status is succeeded or failed: a declined confirm mints a FAILED charge, as Stripe does, and the intent's latest_charge points at it.

### `session.PaymentStatus`

- `PaymentStatus string`: unpaid | paid | no_payment_required

### `session.IntentMetadata`

IntentMetadata is payment_intent_data[metadata], which Stripe copies onto the payment intent the session creates; the payment_intent.succeeded event for a checkout payment carries THIS map, not the session's.

### `scriptDecline`

Scripts a payment method can carry. Stripe's test card numbers decide the outcome of every confirm that uses them; the fake keeps that on the method.

### `paymentMethod.CustomerID`

- `CustomerID string`: "" until attached, and again after detach

### `paymentMethod.Detached`

- `Detached   bool`: a detached method can be read but never re-attached

### `setupIntent.Status`

- `Status             string`: requires_payment_method | requires_confirmation | requires_action | succeeded

### `paymentIntent.Status`

- `Status             string`: requires_payment_method | requires_confirmation | requires_action | succeeded

### `paymentIntent.SessionID`

- `SessionID          string`: set when a checkout session minted it

### `server.idem`

idempotency remembers a create's answer under its key, the way Stripe does for about 24 hours. The persisted-request machinery in B3/B4b exists for exactly this behaviour, so a fake without it would let a broken re-drive pass.

### `server.publicURL`

publicURL is the origin a BROWSER can reach this fake on. Checkout sessions carry `url` pointing at /pay/\<session> under it, so a web app that follows the redirect lands on a page that can pay or cancel — the browser leg of the flow, which the _control endpoints alone cannot exercise.

### `server.nonce`

nonce makes every id this process mints distinct from those of a previous run. Stripe ids are globally unique; a counter that restarts at 1 is not, and billing's UNIQUE(stripe_checkout_session_id) turns the collision into a 500 on the next purchase after a fake restart. See newNonce for why it carries nanoseconds and random bytes.

### `envOr`

envOr gives each flag a default from the environment, for deployments that set env but not args (the developer template's common chart has no args). An explicit flag still wins.

### `main`

- `addr := flag.String("addr", envOr("FAKESTRIPE_ADDR", "127.0.0.1:12111"), "listen address (loopback by defau...`: LOOPBACK BY DEFAULT. /_control/\* has no authentication — it forces sessions to succeed and mints signed webhooks that credit wallets — so a binary that listened on every interface out of the box exposed that surface to the network on any shared dev box. Compose overrides this to ":12111" inside the container, where the port mapping (127.0.0.1:12111:12111) is the boundary.

### `newNonce`

newNonce is twelve lowercase hex characters: the low 24 bits of the wall clock in NANOseconds, then three random bytes. The first cut used whole seconds, which let a fast restart mint the same ids as the run it replaced — the very collision the nonce exists to prevent.

### `server.routes`

routes wires the whole surface. The checkout-era handlers dispatch on the path themselves; the Elements-era ones in intents.go use method patterns.

- `mux.HandleFunc("/pay/", s.payPage)`: The browser legs: the page a checkout session's `url` points at, the page a setup intent's hosted flow lands on, and the receipt a charge links to.

### `server.checkoutSessions`

- `amount, _ := strconv.ParseInt(firstNonEmpty(`: The amount arrives as a line item; this fake reads the one shape the gateway sends (price_data with a unit_amount).

### `server.createRefund`

- `s.fail(w, 400, "invalid_request_error", "charge_already_refunded",`: Stripe's own answer, and NOT stored under the idempotency key: the saga's convergence path depends on being able to ask again after adopting the refund that already exists.

### `server.markPaid`

markPaid completes a session, minting its charge and payment intent on first payment, and returns the events to deliver: payment_intent.succeeded then checkout.session.completed, the order Stripe produces them in. Paying twice returns the SAME event shapes for the same charge — which is exactly the redelivery the receiver must dedupe.

- `pi = &paymentIntent{`: Stripe creates the session's payment intent lazily; the fake mints it here, at the moment it becomes observable, carrying the metadata the gateway put in payment_intent_data.

### `server.deliverAll`

deliverAll delivers events in order. The LAST one is the primary result — callers that existed before payment intents were modelled read `webhook_status` off the checkout.session.completed delivery — and the earlier ones ride along under `also`.

### `server.payPage`

payPage is the browser leg: GET renders a page with Pay and Cancel; POST .../confirm pays (delivering the signed webhook FIRST, so the return leg races the inbox the way it does with Stripe) and redirects to success_url; POST .../cancel redirects to cancel_url. Nothing here is a Stripe API shape; it is the minimum a web app needs to walk the purchase without a card.

Both redirects go through safeReturnURL, as the setup page's return_url does: success_url and cancel_url arrive on the session from whoever created it, and a browser redirect to a scheme like javascript: or to a bare path is not something the fake should be the one place in the tree willing to issue.

- `fmt.Fprintf(w, payPageHTML, html.EscapeString(sess.ID), float64(sess.AmountMinor)/100,`: Escaped like its siblings (setupPage, receiptPage). The id is minted here and cannot carry markup today; the pattern is what gets copied.
- `events, ok := s.markPaid(id)`: The lookup above released the lock before markPaid took it again, so the session can have been swept in between; a nil event list would send deliverAll indexing an empty slice. Same answer as _control/pay: 404.
- `u, ok := safeReturnURL(strings.ReplaceAll(sess.SuccessURL, "{CHECKOUT_SESSION_ID}", sess.ID))`: Stripe substitutes the literal template {CHECKOUT_SESSION_ID} in success_url with the session id; the return leg's capability check reads that query parameter, so the fake must do the same.

### `server.controlExternalRefund`

- `s.mu.Unlock()`: A real provider does not create a zero-amount refund on a fully refunded charge; it refuses. The fake used to compute the remainder and create a $0 object, which is a shape no receiver should have to accept.
- `ref := &refund{`: NO metadata, deliberately: an operator's dashboard refund carries none of our tags, which is what makes it externally-attributed.

## shapes.go

### `server.deliver`

deliver POSTs a signed event and reports what the receiver said, so a driver script can assert on the webhook's own outcome rather than guessing.

It MUST be called with s.mu released: the receiver answers a webhook by reading the object back (GET /v1/payment_intents/:id with expansions), and a delivery made under the lock would wait on itself.

### `server.deliverAsync`

deliverAsync is what the Stripe API paths use: Stripe answers the API call and sends the webhook from another process, so the two race — the receiver may see payment_intent.succeeded before its own confirm call has returned. The _control endpoints and browser pages stay synchronous, because their callers want the delivery result.

### `chargeCard`

chargeCard is the card a charge was made with, or the default one for a hosted-checkout charge the fake never saw a card for.

### `server.setupIntentJSON`

setupIntentJSON and paymentIntentJSON expand STRICTLY — nil means nothing expanded — unlike the checkout-era shapes above. The events these objects ride in are built with nil, and Stripe never expands a webhook payload; the receiver's expandable-id decoding is exercised on the bare-string form.

### `cardError`

cardError is the body Stripe returns (HTTP 402) when a confirm is refused by the card network, and the same map lands on the intent's last_payment_error.

### `server.form`

- `r.Header.Set("X-Fake-Body", string(body))`: Stashed so replayed/remember can compare the bytes, which is what makes same-key-different-body an idempotency error rather than a silent replay.

### `server.replayed`

replayed answers a repeat of a create, writing the remembered answer — status and all, a declined confirm replays as the same 402 — and reporting true when the caller has nothing left to do.

THE KEY IS THE KEY, and the stored BODY is compared separately. Keying the entry on `key+body` — which this fake did at first — makes a reused Idempotency-Key with DIFFERENT bytes miss the entry and create a second customer, session or refund. Stripe refuses that outright, and the difference matters: the persisted-request machinery in B3/B4b exists precisely so a re-drive presents byte-identical bytes, and a fake that quietly creates a second object would let a broken re-drive pass locally while doubling money against the real provider.

### `server.rememberWith`

rememberWith stores an answer with its status. Stripe saves the FIRST outcome of a key whatever it was, including a card_error, and a re-driven confirm gets that same refusal back rather than a second attempt.

- `raw = append(raw, '\n')`: The first answer went out through json.Encoder, newline included; the replay must be the same bytes.

### `server.idemKey`

idemKey scopes the key by endpoint, as Stripe does: the same key on /v1/refunds and /v1/customers is two different requests.

### `idemEntry`

idemEntry is one remembered create: the bytes it was made with, and the answer it produced.

### `server.idempotencyError`

idempotencyError is Stripe's answer to a reused key with a different body.

### `withCORS`

withCORS lets a browser talk to the Elements-shaped surface directly, which is what the web app's stub adapter does in place of js.stripe.com. Only the paths a browser legitimately touches are opened: creating a payment method, confirming an intent it holds the client_secret for, and the ONE control endpoint the stub adapter calls to complete 3DS (stripe-adapter-stub.tsx posts /_control/confirm). Creating a payment intent — where the amount lives — stays server-only, and so does the rest of /_control/: pay, decline, dispute, external-refund, require-action and state are driven by tests and curl, never by a page, and the fake's own /pay and /setup pages post same-origin forms that need no CORS. CORS is not what stops a hostile page from POSTing to them — a form post needs no preflight, and the loopback bind is that boundary — but the wildcard did let such a page READ the state and the webhook results back, which nothing in a browser has any business doing.

### `metadataFromFormPrefix`

metadataFromFormPrefix reads a bracketed map out of a form: `prefix` is the opening up to and including the last "[", so "metadata[" reads metadata[k] and "payment_intent_data[metadata][" reads the nested one.

### `typesFromForm`

typesFromForm reads payment_method_types[N] in index order; a request that names none (automatic_payment_methods) gets card, the only type the fake has.

### `expandOf`

expandOf gathers expand[] from wherever stripe-go put it: the query on a GET, the form body on a POST. expandOf collects the requested expansions from the query string and the form body.

STRIPE'S CLIENTS DO NOT AGREE ON THE PARAMETER SHAPE, and reading only one of them is a silent under-expansion rather than an error. curl and the JS SDK send `expand[]=latest_charge`; the GO SDK sends INDEXED keys, `expand[0]=latest_charge&expand[1]=…`; some senders use a bare `expand`. Reading only `expand[]` meant every retrieve from the Go service came back with `latest_charge` as a bare id — so the receipt url and the card brand were absent, the deposit settled without them, and nothing anywhere failed. A fake that under-expands invents an integration bug that production does not have, which is worse than not having the fake.

### `expandedAny`

expandedAny reports whether any requested expansion reaches the given path. Stripe expands a prefix implicitly, so "payment_intent.latest_charge.x" implies "payment_intent.latest_charge" — and this fake is generous on purpose: over-expanding cannot make a caller wrong, while under-expanding makes a guarded dereference look like an absent field.

### `wantsExpand`

wantsExpand is the strict form: only an explicit request (or a deeper path under it) expands, and nil expands nothing.

### `subExpand`

subExpand rebases expansions under a prefix, so latest_charge.refunds becomes refunds for the charge shape. An empty result stays non-nil so the generous checkout-era shape does not read it as "expand everything".

### `orNil`

orNil renders an optional Stripe string field: null when unset, as Stripe does, rather than an empty string a decoder might mistake for a value.
