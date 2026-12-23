# ee/services/billing/internal/infrastructure/airwallexgw

## amount.go

The ONLY place decimals appear (MP-9). Airwallex speaks decimal major units ("$9.99 is represented as 9.99"); the domain speaks integer minor units. Out: integer division and formatting. In: json.Number → money.Parse (exact-or-error) → money.ToMinorExact (refuses fractions of a minor unit).

### `iso4217Scale`

iso4217Scale is the adapter's ISO 4217 exponent table. A currency that is not here refuses at boot for the deployment's configured currency and at call time otherwise — never a guessed 2.

- `"AED": 2, "ARS": 2, "AUD": 2, "BDT": 2, "BGN": 2, "BRL": 2, "CAD": 2, "CHF": 2, "CNY": 2,`: two-decimal (the common set)

### `CurrencyScale`

CurrencyScale answers the exponent for an ISO 4217 code, or false.

### `minorToDecimal`

minorToDecimal renders minor units as a decimal string with exactly `scale` fraction digits, by integer arithmetic. `1050` at scale 2 is "10.50"; `5` at scale 0 is "5"; `-1050` at scale 2 is "-10.50".

### `decimalToMinor`

decimalToMinor bridges a provider decimal into minor units EXACTLY. A figure that does not parse, or that carries a fraction of a minor unit, is a verification refusal — never rounded (MP-9).

## consents.go

Saved cards as PaymentConsents. The consent id is the chargeable handle `payment_methods` stores; there is no customer-level default card.

### `ConsentStatusToState`

ConsentStatusToState maps a consent status onto the domain's setup state (MP-7): VERIFIED → succeeded; REQUIRES_\* / PENDING → in progress; DISABLED and a verification failure → failed.

### `consentUsable`

consentUsable is the rule: VERIFIED is chargeable; PAUSED, PENDING and REQUIRES_\* are present but not (`card_unusable`); DISABLED is gone.

### `Gateway.CreateSetupIntent`

CreateSetupIntent: `POST /api/v1/pa/payment_consents/create` with `next_triggered_by: merchant`, `merchant_trigger_reason: unscheduled`, the derived `request_id`, and our operation tag in the metadata (the lookup adopts by it). The browser verifies with the drop-in in `mode: 'recurring'` using the CUSTOMER's client secret.

### `Gateway.ReadSetupIntent`

ReadSetupIntent: the consent for status and card facts, plus a FRESH customer client secret so a replayed setup request hands the browser a usable credential.

### `Gateway.consentToSetup`

- `out.PaymentMethodID = c.ID`: The consent id IS the chargeable handle.

### `Gateway.LookupSetup`

LookupSetup is the §5.5 recovery read: the customer's consents, adopting one whose metadata carries our operation tag.

### `Gateway.ListPaymentMethods`

ListPaymentMethods: the customer's consents WITHOUT a status filter, paged to completion. Unfilled setup consents are not cards. VERIFIED is usable; PAUSED / PENDING / REQUIRES_\* with a payment method are present and unusable; DISABLED is omitted, which reconciliation reads as detached (plan §5.8; whether a PAUSED consent can resume is Q10, and keeping it attached and unusable loses nothing either way).

### `Gateway.ReadPaymentMethod`

ReadPaymentMethod retrieves one consent as a card. A DISABLED consent is returned with an EMPTY id and Usable false, which the callers read as "gone".

### `emptySetupConsent`

Creating a setup consent precedes collecting a card. Listing that placeholder would adopt an empty card and could make an abandoned setup the default.

### `Gateway.DetachPaymentMethod`

DetachPaymentMethod: `POST /api/v1/pa/payment_consents/{id}/disable`.

### `Gateway.SetCustomerDefaultPaymentMethod`

SetCustomerDefaultPaymentMethod is a NO-OP: Airwallex has no customer-level default card (`Capabilities().ProviderDefaultCard == false`), and Tokevo's own `payment_methods.is_default` is what the job reads.

### `Gateway.ChargeableHandlesForDetachedMethod`

ChargeableHandlesForDetachedMethod resolves the consents of a customer backed by an Airwallex payment method (`mtd_…`), for a `payment_method.detached` event that names an id we do not store.

- `for page := 0; ; page++ {`: Paged to completion: a partial answer would leave later consents attached and chargeable for a card the provider no longer holds.
- `pm := c.PaymentMethod`: The provider's filter, VERIFIED: a consent that does not name this method is not detached by this event. One whose method the listing does not show is retrieved rather than assumed.

## disputes.go

Disputes: the stage × status mapping into the existing DisputeState machine, the complete per-payment listing, and the discovery pass's time-windowed listing.

### `DisputeStateOf`

DisputeStateOf maps stage × status onto the DisputeState machine. The one financial assumption — that a CHARGEBACK-stage dispute has debited the merchant balance — is not documented by the provider; the PRE-CHARGEBACK row that depends on the OTHER half of that answer (ACCEPTED / EXPIRED / LOST) is UNMAPPED, which the drain records as a refusal and pages, so no automatic debit and no double accounting happens on an unconfirmed fact. An unrecognised pair is unmapped too, as every adapter's is.

### `Gateway.ReadDispute`

ReadDispute: `GET /api/v1/pa/payment_disputes/{id}`, with the intent's metadata as the cross-check fields (a dispute carries no metadata of ours).

### `disputePageSize`

Dispute listing budgets: 200 per page, at most 5 pages per call, one 20 s timeout around the whole call.

### `Gateway.ListChargeDisputes`

ListChargeDisputes(attemptID): the attempt is read for its intent, the intent's disputes are listed by cursor until `page_after` is empty, filtered to the attempt. `Complete` is true only when paging finished; exceeding the page budget is a refusal with a page, never a partial list.

### `Gateway.listDisputesForIntent`

- `return billing.ProviderDisputeListing{Disputes: out, Complete: false}, &billing.ProtocolError{`: A repeated cursor cannot establish a complete listing.

### `Gateway.DiscoverDisputes`

DiscoverDisputes lists every dispute updated inside [from, to]: `from_updated_at`/`to_updated_at`, `size=200`, cursor paging until `page_after` is empty or the pass's budget (10 pages) is spent, under one 60 s timeout. It assumes NOTHING about the order items come in; every item is processed idempotently by the caller. Cursor completeness is the provider's promise, not this method's.

An item that cannot be converted is returned in Failures beside the others. Running out of time after the listing has answered is an unfinished window, not an error: the caller halves the window and settles what was read. A listing that never answered is an error, because a smaller window would not help.

- `outOfTime := func() bool { return ctx.Err() != nil && parent.Err() == nil }`: This method's own deadline, as opposed to a caller that is shutting down.
- `return res, &billing.ProtocolError{`: A repeated cursor must not advance the discovery watermark.

## gateway.go

Package airwallexgw is the Airwallex adapter: the second implementation of billing.PaymentProvider.

\# No SDK

Airwallex publishes no Go SDK, so this package is hand-written over net/http and encoding/json — and that is the whole of its third-party surface. Every money field is decoded with `Decoder.UseNumber()` into `json.Number`, parsed exact-or-error by `money.Parse`, and bridged to integer minor units by `money.ToMinorExact`; every outbound amount is rendered by integer arithmetic (amount.go). No `float64` touches a money field anywhere in this package (MP-9).

\# What is different from Stripe, and where each difference lives

- Authentication is a LOGIN that mints a ~30-minute bearer token (`x-client-id` + `x-api-key` → `token`, `expires_at`). The token is cached and refreshed single-flight before it expires; a 401 mid-call re-logs-in once and retries once.
- Keys carry NO BAND. The environment (`demo` | `prod`) is configuration, asserted against the deployment band at boot (MP-8, MP-12), and the one login at boot is what proves the key belongs to the declared environment: a 401/403 is a configuration error and REFUSES BOOT, a network error or 5xx registers the adapter as UNAVAILABLE and retries in the background.
- Idempotency is a BODY FIELD, `request_id`, at most 64 characters, with an UNDOCUMENTED retention. The adapter derives a 61-character key FROM the persisted key (never from the body) and declares a zero retention window, so the service never re-drives a money-moving create automatically: it parks (MP-10).
- Amounts are DECIMAL MAJOR units (amount.go).
- There is no hosted session object. The browser launches the hosted page from a PaymentIntent (`HostedLaunch{IntentID, ClientSecret}`) and the payment intent is the authoritative read for every deposit.
- A saved-card charge is CREATE then CONFIRM (MP-15).
- Webhooks are HMAC-SHA256 over `x-timestamp ‖ body`, carry NO livemode, and retry for ~3 days with a stable `id` (webhook.go).
- The payment intent OUTLIVES a failed attempt, so no failure event may terminalise a deposit: they request a re-read (MP-16).

Everything the plan could not confirm from Airwallex's documentation is a numbered question in its §10, and nothing here enables money behaviour on an unconfirmed fact: PRE-CHARGEBACK ACCEPTED/EXPIRED/LOST is left unmapped (a recorded refusal), `SaveForFutureUse` is refused, the settlement id stays empty, and the hosted-page return parameter and origins are the web app's Q3.

### `Environment`

Environment is Airwallex's sandbox / production split. Keys carry no band, so the environment is DECLARED and checked against the deployment band.

### `demoBaseURL`

Base URLs, per Airwallex's API reference.

### `ParseEnvironment`

ParseEnvironment accepts the two spellings and nothing else; there is deliberately no default in either direction.

### `ErrBandMismatch`

ErrBandMismatch is the boot failure for an environment that disagrees with the deployment band.

### `Config`

Config configures the adapter.

### `Config.Env`

Env is the declared Airwallex environment. REQUIRED. `prod` ⇔ the `live` band, or [New] refuses (MP-8, MP-12).

### `Config.Live`

Live is the deployment band as a boolean: true for `live`.

### `Config.BaseURL`

BaseURL overrides the API base, for `ee/devtools/fakeairwallex`. REFUSED on the live band exactly as Stripe's is: a live credential talking to something that is not Airwallex has one meaning and no legitimate use.

### `Config.WebhookSecret`

WebhookSecret is the subscription's HMAC secret. Empty leaves the webhook unmounted (presence gates mounting).

### `Config.IdempotencyWindow`

IdempotencyWindow is the retention this deployment ASSERTS for `request_id` (TOKEVO_BILLING_AIRWALLEX_IDEMPOTENCY_WINDOW_HOURS). Default ZERO = unknown = park, never re-drive (MP-10).

### `Config.Currency`

Currency is the deployment's configured currency; its ISO 4217 exponent is resolved at boot so an unknown currency is a boot failure rather than a per-purchase refusal.

### `Config.HTTPClient`

HTTPClient is injected by tests. Nil uses a client with a 20 s timeout.

### `Config.BootTimeout`

BootTimeout bounds the one login at boot. Zero takes 10 s.

### `Config.RetryContext`

RetryContext bounds the background availability retry started when the provider is unreachable at boot. Nil uses context.Background().

### `Gateway`

Gateway implements billing.PaymentProvider over Airwallex's HTTP API.

### `Gateway.activatedAt`

activatedAt is when this adapter was constructed; the dispute discovery pass starts its first watermark here.

### `Gateway.discoveryTimeout`

discoveryTimeout bounds one dispute discovery listing.

### `Gateway.mu`

token state, guarded by mu. refreshing is the single-flight latch.

### `Gateway.availMu`

available is MP-12's registry state: false while the provider was unreachable at boot and the background retry has not succeeded.

### `tokenRefreshLead`

tokenRefreshLead is how long before `expires_at` the token is refreshed.

### `New`

New builds the adapter, refusing every configuration that could charge the wrong band, and performs the one boot login (MP-12).

- `if cfg.Env == EnvProd && !cfg.Live {`: MP-8 / MP-12: prod ⇔ live, both directions fatal, with the consequence spelled out because "mismatch" alone tells an operator nothing.
- `client := cfg.HTTPClient`: NO REDIRECTS, on the injected client too: the login carries the credential in custom headers Go's redirect policy does not strip, so a cross-origin 30x from anything in the path would forward x-client-id / x-api-key to the redirect target. A provider API never legitimately redirects.
- `timeout := cfg.BootTimeout`: The ONE login at boot. Its outcome is what distinguishes a configuration error from an outage (MP-12): a rejected credential can only mean the key does not belong to the declared environment, and that refuses boot; a provider that cannot be reached registers the adapter as unavailable and retries in the background while every other provider keeps serving.

### `Gateway.Name`

Name is the registry key (MP-1).

### `Gateway.Capabilities`

Capabilities declares what Airwallex can do. Every flag is the inverse of Stripe's, which is the point of declaring them; nothing in the service branches on Name().

### `Gateway.IdempotencyPolicy`

IdempotencyPolicy: `request_id` is at most 64 characters and its retention is undocumented (Q1). Zero retention means the service parks a money-moving create on the first ambiguous failure rather than re-driving it (MP-10).

### `Gateway.Livemode`

Livemode is the configured environment (MP-8): `prod` is live money.

### `Gateway.Available`

Available is MP-12's registry hook.

### `Gateway.WebhookConfigured`

WebhookConfigured reports whether a signing secret is present.

### `Gateway.Environment`

Environment exposes the declared environment, for the client config.

### `Gateway.DerivedIdempotencyKey`

DerivedIdempotencyKey is MP-10's fixed-length key: `awx1-` + the first 56 hex characters of SHA-256 over the PERSISTED key (61 characters, under the 64-character limit). Computed from the key alone, never from the body, so a re-drive presents the identical `request_id` for the identical body; the service persists the derived value so an operator can search Airwallex by it.

### `DerivedRequestID`

DerivedRequestID is [Gateway.DerivedIdempotencyKey] as a function, for tests and the dev fake.

### `Gateway.login`

login mints a bearer token. A 401/403 is a TERMINAL protocol error (the credential does not belong to this environment); anything else is retryable.

- `expires = g.now().Add(10 * time.Minute)`: A token with no readable expiry is refreshed on the conservative side.

### `Gateway.retryLogin`

retryLogin is the background half of MP-12: capped exponential backoff until the provider answers, then the adapter is available.

- `log.Error().Err(err).Msg("PAGE: airwallexgw: the configured credential is rejected; the adapter stays unava...`: The credential is now REJECTED. This cannot be waited out and the process has already booted, so it stays unavailable and pages.

### `Gateway.bearer`

bearer returns a valid token, refreshing single-flight before expiry.

### `Gateway.call`

call performs one authenticated request. A 401 mid-call re-logs-in once and retries once; every other non-2xx is classified by providerError.

- `g.mu.Lock()`: The token expired under us (or was revoked): re-login once.

### `decodeJSON`

decodeJSON decodes with UseNumber so every money field arrives as a json.Number and never as a float64 (MP-9).

### `apiError`

apiError is Airwallex's error envelope.

### `providerAPIError`

providerAPIError retains machine-readable provider data while unwrapping to the ordinary billing protocol error at the HTTP and retry boundaries.

### `providerReadTimeout`

One budget spans every page and supporting read, even for background callers.

### `providerError`

providerError classifies a failure: a 4xx (other than 408, 409 and 429) is a request that will fail identically forever and is TERMINAL; a 5xx, a 429 or a transport error is retryable. Same shape and reasoning as the Stripe adapter's.

- `ambiguous := status == http.StatusRequestTimeout || status == http.StatusConflict ||`: 408 (request timeout), 409 (a conflicting request still in progress) and 429 are not verdicts: the provider may have committed the operation before answering, or be about to, so they are AMBIGUOUS and retryable, and a money-moving caller parks on them under MP-10 exactly as on a transport failure.

### `apiErrorCode`

apiErrorCode reads the provider's error code off a refusal, for the callers that branch on one (a refund of nothing remaining).

### `parseAirwallexTime`

parseAirwallexTime accepts the timestamp shapes Airwallex uses.

### `Gateway.minorOf`

minorOf bridges a decimal money field into minor units exactly (MP-9): a provider answer that is not minor-aligned is a verification refusal, never rounded.

- `cur := strings.TrimSpace(currency)`: The currency the PROVIDER names decides the exponent; an object with no currency, or one this adapter has no exponent for, is refused rather than converted at the deployment's scale (MP-9).

### `Gateway.decimalOf`

decimalOf renders minor units as Airwallex's decimal string, without float64.

Fail-closed like its inbound sibling minorOf: no currency means no exponent, and a guessed exponent is a wrong amount by a power of ten.

### `verificationRefused`

verificationRefused is the MP-9 refusal for a provider figure the bridge cannot represent exactly.

### `Gateway.ActivatedAt`

ActivatedAt is when this adapter booted. The dispute discovery pass uses it as the first watermark ("first run starts from the provider's activation timestamp"); disputes on payments taken before the adapter existed cannot belong to this deployment.

### `refuseRedirect`

refuseRedirect is the HTTP client's redirect policy: none. See New.

## payments.go

Customers and payment intents.

### `checkoutDescriptor`

checkoutDescriptor is the statement descriptor (≤ 32 characters [doc]). A constant because it is part of the request BODY under a body-bound key.

### `Gateway.CreateCustomer`

CreateCustomer: `POST /api/v1/pa/customers/create` with `request_id` derived from the persisted key, `merchant_customer_id` = the wallet id, and metadata for humans plus the binding tag the lookup adopts by.

### `Gateway.LookupCustomer`

LookupCustomer is the §5.5 recovery read: `GET /api/v1/pa/customers?merchant_customer_id=<wallet id>` [doc], adopting a customer whose metadata carries our wallet tag. Found-and-untagged is "not ours": a merchant id collision at the provider is not a binding.

- `var matches []string`: Paged to completion, with a cap: "not found" is only authoritative when the whole list was seen, and a list that cannot be finished is an error rather than a miss (a miss would license another create).
- `return "", false, &billing.ProtocolError{`: Two customers carrying OUR tag for one wallet is the duplicate the binding exists to prevent; adopting either would hide it. Refused for an operator.

### `Gateway.customerClientSecret`

customerClientSecret mints a fresh 60-minute customer secret [doc], which is what the drop-in needs for a consent.

### `intentObject`

intentObject is the narrow projection of a PaymentIntent: the fields a money decision rests on, decoded with json.Number.

### `attemptObject`

attemptObject is a PaymentAttempt [doc].

### `IntentStatusToState`

IntentStatusToState maps Airwallex's intent status onto the domain state (MP-7). Only SUCCEEDED and CANCELLED are terminal [doc]; REQUIRES_CAPTURE, PENDING and PENDING_REVIEW are in flight; an unrecognised status is in flight too, for the reason every adapter gives.

### `Gateway.intentMetadata`

intentMetadata is the metadata every intent carries.

### `Gateway.CreateHostedPayment`

CreateHostedPayment: `POST /api/v1/pa/payment_intents/create`. There is no session object; the browser launches the hosted page from the intent id and client secret, and the deposit anchors on the intent.

### `Gateway.ReadPayment`

ReadPayment is NOT supported: there are no sessions (`Capabilities().HostedSessions == false`), and ReadPaymentIntent is the authoritative read for every Airwallex deposit.

### `Gateway.ReadPaymentIntent`

ReadPaymentIntent is the authoritative read: `Paid` iff SUCCEEDED with `captured_amount == amount`, the attempt's refunded amount and card, and `Disputed` from a COMPLETE dispute listing — or a refusal if the listing cannot be completed.

### `Gateway.CancelPaymentIntent`

CancelPaymentIntent: `POST /api/v1/pa/payment_intents/{id}/cancel`, the abandonment path for an intent nobody paid.

### `Gateway.factsFromIntent`

factsFromIntent projects an intent onto the settlement facts. `withDisputes` says whether to run the complete dispute listing (an authoritative read does; a cancel's answer is never credited and does not).

- `full, rerr := g.readAttempt(ctx, at.ID)`: The embedded attempt names no parent, so its provenance is not on the page: the attempt is READ and its own `payment_intent_id` decides. Provenance is never optional — the attempt becomes the charge handle refunds and disputes are keyed by.
- `return billing.ProviderPaymentFacts{}, &billing.ProtocolError{`: A paid intent with no attempt has no charge handle to refund or dispute against and no way to complete the dispute listing: not an authoritative "paid", a refusal.
- `if withDisputes && paid {`: BalanceTransactionID stays EMPTY until Q5 confirms `acquirer_reference_number` is the reconciliation handle finance wants.

### `Gateway.CreatePaymentIntent`

CreatePaymentIntent is CREATE ONLY (MP-15): the intent comes back unconfirmed whether or not a saved card was named; the service stamps its id, persists the confirm request and calls ConfirmPaymentIntent. Without a saved card the create alone returns the client secret for the drop-in.

- `return billing.PaymentIntent{}, &billing.ProtocolError{`: Refused until the consent-on-confirm shape is confirmed.

### `Gateway.ConfirmPaymentIntent`

ConfirmPaymentIntent: `POST …/payment_intents/{id}/confirm` with a derived `request_id`, the consent, and `triggered_by` = merchant (off-session, the job) or customer (present). A REQUIRES_CUSTOMER_ACTION answer to a MERCHANT-triggered confirm is a DECLINE (`authentication_required`), exactly as Stripe's off-session path is treated; a declined confirm is a RESULT, never an error.

- `var pi intentObject`: A 4xx on the confirm is NOT taken as a decline on its own: a malformed request, a lost permission, a missing intent or an idempotency conflict all answer 4xx too, and one of them can follow a confirm that already charged. The intent is RE-READ (MP-16) and its own state decides: SUCCEEDED is the charge; REQUIRES_PAYMENT_METHOD is the decline ONLY when this refusal itself carries a decline code — the intent's `last_error` may belong to an earlier attempt and is not consulted; anything else propagates the refusal so the deposit stays payable for the sweep or an operator.
- `return billing.PaymentIntent{}, rerr`: The re-read's OWN failure is the answer: an unreachable provider is ambiguous and retryable, a refused read is its own refusal. The confirm's 4xx must not stand in for it — it would hide an outcome we could not verify.

### `Gateway.intentToDomain`

- `out.Declined = true`: A saved-card confirm the provider declined leaves the intent payable and records the failure on it.

### `urlEscape`

urlEscape escapes a value interpolated into a PATH SEGMENT (an object id between slashes): the standard library's segment escaper.

### `queryEscape`

queryEscape escapes a value placed after `?` or `&`: the query escaper, which unlike the segment escaper also escapes `&`, `=` and `+`, so a value can never inject or override an adjacent parameter.

### `isDeclineCode`

isDeclineCode is the documented Airwallex decline vocabulary on a confirm: the codes that mean the CARD was refused, as opposed to the request.

## refunds.go

Refunds: our own (B4b) and external (B4a).

### `RefundStatusToState`

RefundStatusToState maps Airwallex's refund status onto the domain state (MP-7): SUCCEEDED → succeeded, FAILED → failed, RECEIVED/ACCEPTED → pending; anything else is the empty state, in flight.

- `case "SUCCEEDED", "SETTLED":`: retain the original adapter's legacy spelling

### `Gateway.RefundPayment`

RefundPayment: `POST /api/v1/pa/refunds/create` against the ATTEMPT (never the intent, so a sibling attempt can never be refunded by mistake), with the amount ALWAYS explicit (omitted means "everything remaining", the same trap as Stripe's). A create that fails because nothing refundable remains is `AlreadyRefunded` ONLY after a re-read confirms `refunded_amount == captured_amount` on the attempt; every other error is an error.

- `at, rerr := g.readAttempt(ctx, attempt)`: ALREADY REFUNDED is reported only after the attempt itself says nothing remains: the provider's refusal alone is not evidence of where the money went.

### `Gateway.ReadCharge`

ReadCharge(attemptID): the attempt for `captured_amount`, `refunded_amount`, `payment_intent_id`; then `GET /api/v1/pa/refunds?payment_attempt_id=` paged until `has_more` is false. `RefundsComplete` is true only then, and a paging failure returns an error rather than a partial list. Every refund is checked to name this attempt before it is admitted.

- `var pi intentObject`: The metadata cross-check fields come from the INTENT, which is where the adapter writes them.
- `var (`: Every refund, paged to completion.
- `return billing.ProviderChargeFacts{}, &billing.ProtocolError{`: The provider's own list filter, VERIFIED (AGENTS.md: a refund's own id is checked against the charge we resolved).
- `listing, derr := g.listDisputesForIntent(ctx, at.PaymentIntentID, at.ID)`: Disputed: a COMPLETE listing, or a refusal.

### `Gateway.ReadRefund`

ReadRefund: `GET /api/v1/pa/refunds/{id}`; the refund carries both the intent and the attempt [doc], so the thin-event problem does not arise.

### `truncate`

truncate cuts s to at most n BYTES on a rune boundary, so a multi-byte character is dropped whole rather than split into invalid UTF-8.

### `rfc3339`

rfc3339 renders a time for the list filters.

## webhook.go

The webhook and event classification (MP-6, MP-8, MP-16).

### `MaxTimestampSkew`

MaxTimestampSkew bounds how far an event's `x-timestamp` may be from our clock. The signature covers the timestamp, so a replayed request outside the window is refused without anything about the body being examined.

### `event`

event is Airwallex's envelope: `{id, name, account_id, data:{object}, created_at, version}` [doc].

### `Gateway.VerifyWebhook`

VerifyWebhook authenticates an envelope: HMAC-SHA256(secret, x-timestamp ‖ raw body), hex, compared constant-time against `x-signature`, with a timestamp tolerance window — FIRST, before anything branches on the body.

Airwallex events carry NO livemode (MP-8). The event's band is the configured environment's, asserted here; and because the adapter writes `tokevo_livemode` into every intent's metadata at creation, a payment or refund event whose `data.object.metadata` disagrees with the environment is refused with the same 400 the signature failure gets, BEFORE it is stored. Dispute events carry no metadata of ours and rely on the per-subscription secret, own-id attribution and the live-credential re-read.

- `tsInt, err := strconv.ParseInt(ts, 10, 64)`: The timestamp is milliseconds since the epoch [doc]; seconds are accepted too, because the difference is unambiguous by magnitude.
- `if liv, present := metadataLivemode(ev.Data.Object); present && liv != g.Livemode() {`: The band guard on OUR metadata. A tag that is present but is neither "true" nor "false" is refused too: it is not a value this adapter ever writes.

### `metadataLivemode`

metadataLivemode reads `metadata.tokevo_livemode` off an object, when present.

- `return false, false`: Present but neither value: not ours, or corrupted. This function cannot say so; metadataLivemodeMalformed does, and the caller refuses it.

### `metaDepositID`

Metadata keys the adapter writes. The three `tokevo_*` keys are the same ones the Stripe adapter writes, so every downstream reader sees one shape.

### `Gateway.Classify`

Classify maps an event `name` onto the domain's classification.

The rule for Airwallex is MP-16: the intent survives a failed attempt, so no attempt-level event and no `payment_failed` event may terminalise a deposit; they request a re-read, and the re-read maps `REQUIRES_PAYMENT_METHOD` back to CHECKOUT_CREATED (still payable) and `CANCELLED` to CANCELLED.

- `return billing.EventClassification{Actionable: false}, nil`: received, authorized, capture_requested, settled, paid, pending_authorization, authentication_redirected: stored, no effect — the intent event carries the fact.

### `eventIntent`

eventIntent is the narrow projection of a payment intent payload: the ids the drain resolves through and our metadata. Amounts are deliberately absent — a stored payload is history and every credit rests on a re-read.

### `Gateway.classifyRefund`

classifyRefund: `refund:<attempt>:external` with the refund id; the settlement enumerates the ATTEMPT's refunds. A refund carries both ids [doc], so the thin-event problem Stripe has does not arise; one that carries neither is refused and recorded by the drain.

### `Gateway.classifyConsent`

classifyConsent: the consent id IS the chargeable handle `payment_methods` stores, so a `verified` attaches through it and a `disabled` detaches it directly.

### `Gateway.classifyPaymentMethod`

classifyPaymentMethod: an `mtd_…` id we do NOT store. The action is `detach` with the method id and the customer, and the handler resolves the affected consents through the provider after resolving the customer to our wallet.

### `SignWebhook`

SignWebhook builds the `x-signature` value for a body and timestamp, for the dev fake and the tests. The production route never signs.

### `metadataLivemodeMalformed`

metadataLivemodeMalformed reports a `tokevo_livemode` tag that is present but is not one of the two values this adapter writes.
