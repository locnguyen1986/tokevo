# tokevo-services/tests/e2e/billing: tests

## airwallex_test.go

The AIRWALLEX half of the provider matrix: the same money paths billing_test.go and elements_test.go prove against fakestripe, driven through fakeairwallex.

A purchase does NOT choose its provider (MP-5): new purchases and new saved-card setups go to the deployment's DEFAULT. So this half runs as its own phase of `make test-e2e-billing`, after the stack's billing service is recreated with TOKEVO_BILLING_DEFAULT_PAYMENT_PROVIDER= airwallex — and every test here skips loudly unless the config route reports that default (CI turns a skip into a failure, so the matrix cannot silently shrink to one provider). The Stripe rows created in the first phase stay routed to Stripe while the default is Airwallex, which is MP-4 in the wild.

MP-4 across a default switch

### `skipUnlessAirwallexConfigured`

skipUnlessAirwallexConfigured needs the adapter registered and its fake up.

### `skipUnlessAirwallex`

skipUnlessAirwallex additionally needs Airwallex to be the DEFAULT, because a purchase cannot name its provider (MP-5).

### `awx`

awx drives fakeairwallex's control surface.

### `TestAirwallexDepositAnchorsOnAnIntentWithNoHostedURL`

- `resp, body := testclient.Post(t, "/v1/billing/deposits", map[string]any{`: A hosted checkout on a provider without sessions: no URL is minted; the browser launches the hosted page itself from the intent id and client secret, and the deposit anchors on the intent.

### `TestAirwallexPaymentCreditsThePrincipalExactlyOnce`

- `res := awx(t, "/_control/pay?intent="+dep.PaymentIntentID)`: The customer pays in the drop-in. The webhook is HMAC-verified over x-timestamp ‖ body and STORED; the drain re-reads the intent through the Airwallex adapter and credits the principal.
- `awx(t, "/_control/pay?intent="+dep.PaymentIntentID)`: Redelivery never credits twice.
- `resp, body := testclient.Get(t, "/v1/billing/deposits/"+dep.DepositID+"/receipt")`: MP-14: the Tokevo receipt is published for a provider with no receipt URL.

### `TestAirwallexFailedAttemptKeepsTheDepositPayable`

A failed attempt is a RE-READ, never a terminal verdict (MP-16): the intent survives it and stays payable; paying afterwards credits normally.

### `TestAirwallexSavedCardChargesThroughASeparateConfirm`

Saved cards are PaymentConsents; a charge on one is create + SEPARATE confirm (MP-15). The card list is per provider and the row records `airwallex`.

- `resp, body = testclient.Post(t, "/v1/billing/deposits", map[string]any{`: Saving a card DURING a payment is refused until the provider's behaviour is known.

### `TestAirwallexDisputeAndRefundFlows`

Disputes and refunds, through the ops surface: the same verbs the Stripe rows use, resolved to the Airwallex adapter by the row's provider.

- `res := awx(t, "/_control/dispute?intent="+dep.PaymentIntentID)`: A chargeback: the wallet freezes; the ops listing shows the qualified key.
- `awx(t, "/_control/dispute-move?dispute="+strings.TrimPrefix(disputeKey, "airwallex:")+"&status=WON")`: The dispute is WON: the freeze lifts.
- `before, _ = readCredits(t)`: Our own refund (B4b), on a FRESH Airwallex deposit: LG-22's rule refunds a lot's entire remaining principal, and the disputed deposit's lot has been through a debit and a compensation above. The order settles when the provider settles the refund, and exactly the principal comes back out.
- `resp, body := ops(http.MethodGet, "/refund-orders?in_flight=false&deposit_id="+dep.DepositID+"&limit=100", ...`: The listing shows in-flight orders by default; `in_flight=false` shows the settled ones too, and this deposit's are the only ones asked for.
- `require.True(t, strings.HasPrefix(o.ProviderRefundID, "airwallex:rfd_"), "a qualified Airwallex refund key,...`: The ops surface shows the QUALIFIED key (MP-3): `airwallex:rfd_…`.
- `awaitAvailable(t, "the refund left the wallet exactly", func(v *big.Rat) bool {`: EXACTLY the principal comes back out — the balance returns to where it was before the purchase — and a second settlement of the same refund moves nothing. A one-cent debit, an over-debit and a double debit all fail here.

### `matrixStateFile`

matrixStateFile is where phase 1 (Stripe default) leaves a Stripe deposit for phase 1b (Airwallex default) to finish: the row was created on Stripe and MUST keep routing to Stripe — its webhook, its re-read, its credit — whatever the deployment's default says now. Set TEST_MATRIX_STATE_FILE for both phases; without it both halves skip loudly.

### `TestStripeDepositLeftOpenForTheMatrix`

TestStripeDepositLeftOpenForTheMatrix runs in phase 1: an UNPAID Stripe checkout is created and recorded for the Airwallex phase to pay.

### `TestAirwallexDefaultKeepsStripeRowsOnStripe`

TestAirwallexDefaultKeepsStripeRowsOnStripe runs in phase 1b: with Airwallex as the default, the Stripe deposit from phase 1 is paid at FAKESTRIPE and its webhook, re-read and credit all route to Stripe (MP-4). The Airwallex fake must not see it.

- `require.Equal(t, awxBefore, awxState(t), "the Airwallex fake saw traffic for a Stripe deposit (MP-4 fallbac...`: Nothing about this deposit reached the Airwallex fake: no intent, no customer, no attempt was created there by a Stripe row's settlement.
- `require.Equal(t, st.SessionID, readDeposit(t, st.DepositID).CheckoutSessionID)`: Its re-read goes to Stripe too: the deposit's own history reads back a Stripe session id, never an Airwallex intent.

### `awxState`

awxState is a fingerprint of everything fakeairwallex holds.

## billing_test.go

Package billing_test is the end-to-end suite for the customer-facing money path: gateway route policy -> delegation JWT -> billing service -> the Stripe stand-in (ee/devtools/fakestripe) -> signed webhook -> inbox drain -> ledger.

It is the Go form of ee/devtools/payment-flows.sh flows 3–5, written so CI can run it. Unlike the shell walk it asserts DELTAS, not absolute balances, so it can run repeatedly against the same wallet.

Requirements (skipped otherwise, loudly):

- a running stack with compose.dev.yml (billing has a test-band key pointed at fakestripe); TEST_GATEWAY_URL (default http://localhost:8080)
- a session credential: TEST_ACCESS_TOKEN, or preview auth (the shared testclient falls back to POST /auth/preview-login when no token is set)
- TEST_FAKESTRIPE_URL (default http://localhost:12111), reachable from the test process — the pay/cancel control calls go straight to it

The webhook path is store-then-drain (B3), so every money assertion polls.

The browser leg (fakestripe's /pay page)

### `drainSettle`

The inbox drain interval is 10s by default; a redelivery that WOULD double-credit lands within one interval. Wait longer than that.

### `depositCreated.DepositKind`

Elements mode: the deposit is anchored on a PaymentIntent the browser confirms with the publishable key, and there is no hosted URL to send it to.

### `skipUnlessDepositSurface`

skipUnlessDepositSurface skips when the deposit routes are not mounted. They are registered only when billing holds a Stripe key (presence gates mounting), so a 404 here means "plain stack, no compose.dev.yml" and not a bug.

### `awaitAvailable`

awaitAvailable polls the balance until pred holds or the timeout passes.

### `createDeposit`

createDeposit buys credit through the HOSTED CHECKOUT surface, and says so explicitly rather than relying on the deployment's default card entry. That default follows the deployment's capability — a stack holding a publishable key defaults to Elements — so a test that omitted the mode would exercise whichever surface the stack happened to be configured for, and would silently stop testing the hosted leg the day someone set a key. Elements has its own coverage in elements_test.go.

### `createDepositIn`

createDepositIn buys credit through the named surface. `extra` carries the per-mode fields (a saved card's payment_method_id, save_payment_method).

### `control`

control drives fakestripe's control surface and returns its JSON answer.

### `TestCreditsSurfaceAnswersWithAttribution`

- `require.NotEmpty(t, resp.Header.Get("X-Tokevo-Organization-Id"),`: D2 stack note 10: the gateway names the acting organization on every authenticated billing response, so a client can fail closed on mismatch.
- `want := new(big.Rat).Sub(rat(t, c.LedgerBalance), rat(t, c.Reserved))`: available = max(0, ledger - reserved), computed on read (never stored).

### `TestDepositQuoteMatchesThePublishedFeeSchedule`

- `scale := c.Purchase.MinorUnitScale`: fee = max(round_half_up(principal \* num/den), min_fee), in minor units, and the customer pays principal + fee. This is the arithmetic the web form reproduces from the same published rational, so it is pinned here against the service's own quote.
- `principalMinor := new(big.Int).Mul(big.NewInt(25),`: 25 major units in minor units, for whatever scale the schedule publishes.

### `TestPaymentCreditsThePrincipalExactlyOnce`

- `res := control(t, "/_control/pay?session="+dep.CheckoutSessionID)`: FLOW 4: the provider says paid; the webhook is verified and STORED, not applied inline; the drain credits the principal, never the gross.
- `control(t, "/_control/pay?session="+dep.CheckoutSessionID)`: FLOW 4b: redelivering the same event must not credit twice. Wait past a full drain interval, because a second credit WOULD land inside one.
- `d := readDeposit(t, dep.DepositID)`: FLOW 5: the deposit reads back terminal with its grant and refund window.
- `resp, body := testclient.Get(t, "/v1/billing/deposits?limit=50")`: D2: the caller-facing history lists it.

### `TestBrowserPayPageCompletesTheCheckoutReturnLeg`

- `require.Contains(t, dep.CheckoutURL, "/pay/"+dep.CheckoutSessionID, "checkout_url points at the fake's pay ...`: The web app follows checkout_url. With the fake, that is its /pay page.
- `noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLa...`: Pressing Pay delivers the signed webhook first, then redirects the browser to the success leg the SERVICE minted (never a client-supplied URL).
- `req, err = http.NewRequest(http.MethodGet, loc, nil)`: The success leg is PUBLIC at the gateway (a capability, not a session): it answers without a bearer, and either forwards to the web app (CHECKOUT_APP_RETURN_URL set) or renders the outcome as JSON.

### `TestCancelledCheckoutCreditsNothing`

- `time.Sleep(drainSettle)`: The cancel leg reads no state and mutates nothing; give the drain a chance to prove nothing arrived for it to apply.

### `TestForeignDepositIs404NotForbidden`

- `resp, body := testclient.Get(t, "/v1/billing/deposits/00000000-0000-4000-8000-000000000000")`: A UUID nobody owns. 404, never 403: a 403 would confirm the existence of another tenant's purchase.
- `var env struct {`: The body is the protocol envelope, not a hint about whose deposit it was.

## elements_test.go

The self-serve surfaces a customer touches in the browser: in-page card entry (Stripe Elements), saved cards, and auto top-up. The hosted-checkout leg lives in billing_test.go; these exercise the paths that replaced it.

The browser half is stood in for by fakestripe: the web app would confirm a PaymentIntent with the publishable key through Stripe.js, and here the test confirms it through the fake's control surface. What that leaves genuinely covered is everything on OUR side of the browser — the intent we mint, the anchor we settle on, the webhook we verify, the credit we post — which is the half a browser test cannot assert precisely anyway.

In-page card entry

### `paymentMethod.Provider`

Provider and ProviderPaymentMethodID are the multi-provider fields (MP-2).

### `skipUnlessElements`

skipUnlessElements skips when this deployment cannot serve in-page card entry. Absence is a configuration fact, not a defect: without a publishable key the service deliberately falls back to hosted checkout.

### `fakeForm`

fakeForm POSTs form-encoded to the provider stand-in, the way the Stripe API is actually spoken. The shared testclient sends JSON, which Stripe's API (and therefore the fake) does not accept.

### `newFakeCard`

newFakeCard mints a payment method at the provider, the way Stripe.js would from the browser. `number` selects the fake's scripted outcome.

### `attachCard`

attachCard runs the whole add-a-card flow and returns the saved row.

- `deadline := time.Now().Add(pollTimeout)`: The row appears when the webhook is drained, never because the browser said so — so poll for it.

### `TestElementsDepositMintsAnIntentAndNoHostedURL`

- `require.Equal(t, 0, new(big.Rat).Add(rat(t, dep.Quote.Principal), rat(t, dep.Quote.Fee)).`: The fee is quoted identically whichever surface takes the card.

### `TestElementsPaymentCreditsThePrincipalExactlyOnce`

- `pm := newFakeCard(t, "4242424242424242")`: The browser attaches a card and confirms; here the card is minted at the fake and named on the confirm, which is the same two facts in the same order.
- `control(t, "/_control/confirm?intent="+dep.PaymentIntentID+"&payment_method="+pm)`: The same event again: settlement resolves on the PI anchor, and exactly once, the same way the checkout-session anchor does.

### `clearCards`

clearCards returns the wallet to "no saved cards, auto top-up off".

These suites share ONE wallet — the preview identity's organization — so a test that assumed a clean slate would instead read whatever the test above it left behind, and the failure would look like a defect in the code rather than in the ordering. Each auto top-up case therefore establishes its own precondition instead of inheriting one.

### `TestAutoTopupRoundTrips`

- `resp, body = testclient.Delete(t, "/v1/billing/payment-methods/"+card.PaymentMethodID)`: Removing the only card while auto top-up is armed would leave the job with nothing to charge; that is refused rather than silently disarmed.

## enforced_test.go

The pay-as-you-go half: an ENFORCED wallet with no credit is refused 402 insufficient_credit BEFORE any provider is contacted, the envelope points at the balance and the top-up routes, and after a purchase the same request is admitted and settles against the balance.

Needs, beyond the deposit surface:

- TEST_BILLING_URL          billing's published port (default http://localhost:8093)
- TEST_BILLING_OPS_TOKEN    an entry of TOKEVO_BILLING_OPS_TOKENS, to move the wallet to ENFORCED through the ops verb
- TEST_BILLING_PAID_MODEL   a PRICED model routed to a reachable upstream (default "openai/usagestub-mini": compose.dev.yml runs the stub, `make billing-dev-seed-provider` prices it)
- core at TOKEVO_BILLING_MODE=AUTHORITY (the dev override does this)

The wallet is moved to ENFORCED for the duration of the test and back to its previous state afterwards, so the rest of the suite (and the developer's stack) keeps the activation it had.

### `setActivation`

setActivation drives the E1 ops verb. It is the only place the suite talks to billing directly (the ops surface is not behind the gateway by design).

### `billingSubject`

billingSubject reads the caller's subject id from the deposit list's X-Tokevo-Organization-Id sibling: the credits response does not name it, but /v1/me/organizations does (public_id of the active org).

- `for _, o := range out.Data {`: Mirror the gateway's own fallback: the active row, else the first.

### `TestEnforcedEmptyWalletIs402ThenPaysAfterTopUp`

- `if rat(t, c.Available).Sign() != 0 {`: An empty wallet is what the refusal is about; a funded developer wallet would make this test pass by accident. Refuse to run rather than drain it.
- `var resp *http.Response`: Core caches the activation entry for up to the lease TTL (30s); poll until the refusal is the enforced one rather than sleeping a fixed interval.
- `var env struct {`: AZ-30: one envelope across dialects, balance_url/top_up_url ONLY on 402.
- `_, dep := createDeposit(t, "10.00", opKey("enforced"))`: Top up through the same path a customer uses, then the same request is admitted. The upstream answer itself is the stub's business; what this pins is that admission moved from 402 to "not a billing refusal".
- `require.NotEmpty(t, resp.Header.Get("X-Tokevo-Execution-Id"),`: AT-30, as the forward-only routes honour it: the response is the provider's byte for byte — no cost member is merged into it — and the charge is reachable through the X-Tokevo-Execution-Id header and GET /v1/generation. What is pinned here is the header and the ledger, not a body edit.
