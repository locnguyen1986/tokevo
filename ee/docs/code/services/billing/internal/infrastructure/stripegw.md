# ee/services/billing/internal/infrastructure/stripegw

## band.go

Package stripegw is the Stripe bridge: the only package in this service that imports the Stripe SDK.

\# SDK pin

ONE major, pinned: `github.com/stripe/stripe-go/v84`. The donor carried v82 and v84 in one module and one binary (the "two SDK majors"), which meant two incompatible client shapes, two sets of `stripe.String` helpers and — the part that actually bit — two webhook verifiers with DIFFERENT default behaviour on API-version skew. v84 is chosen over v82/v83 because it is the current major and its client is the context-aware one (`stripe.NewClient(key)`, `client.V1CheckoutSessions.Create(ctx, params)`), so a request deadline actually reaches the HTTP call instead of being smuggled through a `params.Context` field.

\# Upgrade policy

A Stripe SDK major bump changes the wire API version it pins (`stripe.APIVersion`, today `2026-02-25.clover`), which changes the shape of objects inside webhook payloads. So an upgrade is a code change, not a dependency bump:

1. bump the single import path in this package (nothing outside it imports the SDK — that is the whole reason the bridge exists as a package);
2. re-check every field this package reads off a Stripe object against the new major's struct definitions;
3. re-record the httptest fake's fixtures against the new API version, since they are the only thing that would otherwise still pass;
4. deploy with the Stripe dashboard's webhook endpoint moved to the new API version, or leave [ignoreAPIVersionMismatch] doing its job through the transition.

Two majors are never in the module at once. If a migration genuinely needs both, it needs two deployments.

### `Band`

Band is a deployment's declared Stripe band. Ported from the donor's `cloudsvc/deploymentband.go`.

### `BandTest`

BandTest is a deployment that must only ever hold test-mode money.

### `BandLive`

BandLive is a deployment that handles real customer money.

### `ErrBandMismatch`

ErrBandMismatch is the boot failure.

### `ParseBand`

ParseBand parses a declared band. There is deliberately NO default in either direction: guessing `test` lets a live key into a test deployment, and guessing `live` does the reverse. An undeclared band is an error here, and the caller decides whether that is fatal.

### `BandOfKey`

BandOfKey reads the band a Stripe secret key announces about ITSELF.

Prefix only, no API call. That is the donor's reasoning and it holds here: the check runs at boot, so it must not depend on Stripe being reachable, and a key's prefix cannot disagree with the key. `rk_` is a restricted key and is accepted alongside `sk_`.

An unreadable prefix returns "" — which this package treats as a boot failure, NOT as a pass. That is the one place it diverges from the donor deliberately: the donor's key arrived from an encrypted database column through a fail-open decryptor, so an unreadable key usually meant "ciphertext", and it had a separate warning for that. Ours arrives from the environment. An env var that does not look like a Stripe key is a misconfiguration with no other explanation, and passing it through would mean discovering it when a customer tries to pay.

### `BandOfPublishableKey`

BandOfPublishableKey reads the band a PUBLISHABLE key announces about itself (`pk_test_` / `pk_live_`). Same contract as BandOfKey: an unreadable prefix is "" and the caller treats it as a boot failure.

### `VerifyPublishableKeyBand`

VerifyPublishableKeyBand is the boot check for the publishable key (P2). The key is handed to every browser, so a live one on a test deployment would have customers' browsers confirming real charges against intents this service created in test mode — a payment the customer made and nobody recorded.

### `VerifyBandAgainstKey`

VerifyBandAgainstKey is the BOOT check.

The donor could only run this per-request (its key lived in an encrypted document unreadable before the database was up), so a mismatched deployment booted healthy and failed at the first payment. Our key is env-provided, so the check runs before the process serves anything — which is the difference between a deployment that refuses to start and one that takes traffic it must not take.

BOTH directions are fatal, and the message says which way round the danger runs, because "mismatch" alone tells an operator nothing:

- live band + test key: revenue that looks recorded and does not exist. The symptom appears a month later, in a reconciliation.
- test band + live key: real customers charged by a deployment nobody is watching.

## dispute.go

The dispute and refund reads (B4a).

Everything here is an AUTHORITATIVE read. B3 established the rule and B4a needs it more, not less: a stored payload says what was true when the provider sent it, and a dispute's status is precisely the field that moves afterwards. An event asserting `needs_response` can arrive — or be redelivered, or be replayed by an operator — long after the dispute was won, and a money effect taken from those bytes would debit a customer whose funds the bank has already given back.

So the payload's job is to name an object, and this file's job is to say what that object is NOW.

### `DisputeStatusToState`

DisputeStatusToState maps Stripe's dispute status onto our state machine.

The mapping is many-to-one in exactly one place — the two inquiry statuses collapse into WARNING, because neither withdraws money and the difference has no ledger consequence — and one-to-one everywhere else, because each of the three terminal verdicts implies a different ledger action.

An UNRECOGNISED status returns the empty state, and the caller refuses. There is deliberately no default:

- defaulting to an inquiry state would skip the debit, so money would leave the account and the ledger would record nothing;
- defaulting to a live-dispute state would debit a customer for an inquiry.

A status this binary does not know is a Stripe API evolution, which is a code change with a review — the same conclusion the package doc reaches about a major SDK bump.

### `Gateway.ReadDispute`

ReadDispute retrieves one dispute and the charge it is against.

`charge` is EXPANDED, and that is load-bearing rather than an optimisation: a dispute object carries no metadata of ours — we never create one — so the only place `tokevo_deposit_id` and the product binding can come from is the charge's own metadata, inherited from `payment_intent_data.metadata` at session creation. Without the expansion a dispute on a deposit whose charge id we never bound would be unattributable, which is the one outcome B4a treats as a page.

### `Gateway.ListChargeDisputes`

ListChargeDisputes returns every dispute the provider holds against a charge.

It exists for the path that knows a charge is disputed and not WHICH dispute did it: a `charge.disputed = true` on a re-read of a deposit's payment. Stripe puts no dispute list on a charge object, so the only way from a charge to its disputes is this query.

The iterator auto-pages, and the error is yielded as the last item rather than returned — so a partial list is never mistaken for a complete one: the first error aborts and nothing is returned.

- `return billing.ProviderDisputeListing{Disputes: out, Complete: true}, nil`: The iterator auto-pages to the end or yields an error, so a returned list is by construction complete.

### `Gateway.ReadRefund`

ReadRefund reads ONE refund object, for the notification that names nothing else. See billing.PaymentProvider.ReadRefund.

The charge and the payment intent are the fields being fetched for, so both are read as expandable ids: a refund created against a payment intent carries the intent even when its `charge` is null, and that intent is a unique column of ours.

- `Livemode: g.Livemode(),`: The CONFIGURED CREDENTIAL's band as the floor, overridden by the charge's own when the response expanded one. Never the zero value: B4b's settlement verifier compares this field unconditionally, and a default-false would read as "test mode" on a live refund whose `charge` simply was not expanded.
- `if r.Charge.Created != 0 {`: Only an EXPANDED charge may override the credential's band: unexpanded, `charge` is an ID-only stub whose zero-value Livemode would read a live answer as test mode. `Created` is the expansion proof (see refund.go).

### `Gateway.ReadCharge`

ReadCharge is the authoritative read of a charge's current money state, with EVERY refund enumerated.

The refunds are listed through their own paged endpoint rather than read off the charge's embedded list, and that is a correctness requirement rather than a preference. A charge object carries only the most recent page of refunds, so a charge refunded many times reports a TRUNCATED list — and a caller that summed it would under-count the money that went back, while a caller that refused it would refuse forever, because no number of re-reads can make an embedded page complete. Listing auto-pages, so the answer is either whole or an error.

`RefundsComplete` is therefore true whenever the enumeration finished. It stays on the port because the port cannot promise which provider a future implementation talks to, and "I could not see all of it" has to remain expressible.

- `facts.Refunds = nil`: The refunds, all of them. The iterator yields its error as the last item, so a partial page followed by a failure returns NOTHING rather than a list that looks complete.

### `factsFromDispute`

factsFromDispute projects the SDK object onto the domain's facts.

Every expandable field is nil-guarded. This is not defensive style: an unexpanded `charge` is the normal shape of a webhook payload, and a bare `.ID` on it panics.

- `f.DepositID = ch.Metadata["tokevo_deposit_id"]`: The charge's metadata, which is OURS: written into `payment_intent_data.metadata` at session creation precisely so a refund or dispute event — which carries no session — can still name its deposit.

### `factsFromCharge`

- `RefundsComplete: true,`: An absent refund list is COMPLETE: a charge with no refunds has nothing truncated. Defaulting to incomplete would refuse every un-refunded charge.
- `return f`: The charge's own embedded refund list is deliberately IGNORED: it is one page, and [Gateway.ReadCharge] enumerates the refunds through their own endpoint instead. Reading both would give two answers to one question, and the truncated one would win whenever the charge object happened to be expanded.

### `refundToDomain`

- `Metadata: copyMetadata(r.Metadata),`: The refund's METADATA travels, because our own creates tag themselves with their order id and B4b's crash recovery reads that tag back — it is what distinguishes a refund we created and lost the response to from one somebody else issued for the same amount. Copied rather than aliased so nothing downstream can mutate the SDK's map.

### `RefundStatusToState`

RefundStatusToState maps Stripe's refund status onto the domain's mapped state (MP-7). Exactly four words map; EVERYTHING ELSE returns the empty state, which every predicate treats as still in flight — "I do not recognise this status" must never license a second create or a settlement.

## event.go

### `MaxWebhookBody`

MaxWebhookBody bounds a webhook request body at 1 MiB — the donor's `maxWebhookBody`, and the reason is the same: the signature is computed over the RAW bytes, so the body must be read whole before anything can be trusted, and an unbounded read on an unauthenticated route is a memory-exhaustion primitive.

### `ignoreAPIVersionMismatch`

ignoreAPIVersionMismatch is passed to every ConstructEvent call, and it is a decision rather than a convenience.

The SDK's DEFAULT is to reject any event whose `api_version` differs from the version the SDK pins (today `2026-02-25.clover`). A Stripe account's API version moves independently of our dependency graph, so that default turns routine skew into a 400 on EVERY delivery — Stripe then retries for days and the money never lands.

It is safe here for a specific reason: the SIGNATURE is still fully verified (this flag only relaxes the version comparison that happens afterwards), and this package reads a deliberately small, long-stable set of fields off each payload — ids, `payment_status`, `amount_total`, `currency`, `livemode` and our own metadata. None of those has changed shape across a Stripe API version. The upgrade policy in the package doc is what keeps that claim true.

### `VerifyEvent`

VerifyEvent verifies a webhook signature and returns the parsed event.

The order is not negotiable: signature FIRST, everything else after. In particular the livemode/band guard runs on the result of this call, never before it — otherwise an unauthenticated caller could probe which band the deployment is in by watching which payloads get a different status.

- `return stripe.Event{}, errors.New("stripegw: refusing to verify a webhook with an empty signing secret")`: Unreachable in production: the route is not mounted without a secret (presence-gates-mounting). Asserted anyway, because "verify with an empty secret" is a function call away from accepting anything.

### `Gateway.VerifyWebhook`

VerifyWebhook is the port's inbound verb (MP-6): signature FIRST over the raw body, then the band asserted from the event's own `livemode`, which Stripe carries on every event (Capabilities().LivemodeOnEvents). The envelope's `Stripe-Signature` header is the credential.

- `if ev.Livemode != g.Livemode() {`: The band, asserted on the way in (MP-8): a validly signed event from the other mode is a mis-paired endpoint secret, refused before storage rather than admitted for the drain to notice.

### `Gateway.Classify`

Classify is the port's classification verb (MP-6): it re-parses the stored verified payload into the SDK event and maps it onto the domain's vocabulary.

The stored payload is the RAW verified body, so this cannot fail on a row this service wrote — but it is parsed rather than trusted structurally, because the alternative is storing a decoded struct and losing the ability to re-derive a decision from what the provider actually said.

### `parseStoredEvent`

parseStoredEvent re-parses a stored payload into an SDK event.

- `Terminal: true,`: Terminal: the bytes will not change, so retrying re-reads the same unparseable payload forever.

### `EventCheckoutCompleted`

Event types this service acts on.

The set is small and every member maps to ONE economic effect. Anything else is still stored in the inbox — a claimed-and-ignored event is a record that the provider told us something, which is worth having — but it produces no command.

### `EventDisputeCreated`

The B4a set. Five dispute notifications and one refund notification, and they collapse onto two economic effects: the dispute's debit and the reversal of that debit (plus the external refund's own reversal).

`funds_withdrawn` and `funds_reinstated` are handled beside created/updated/closed rather than instead of them, because Stripe does not promise which of them arrives first and either can be the only one that arrives. They all mean "go and look at this dispute", and the dispute's current status — re-read — is what decides what happens.

### `EventSetupIntentSucceeded`

The P2 set: saved cards. Neither moves money; both are store-and-drain like the rest so a redelivery is a no-op and a lost delivery is repaired by the list reconciliation on the next read.

### `eventSession`

eventSession and eventPaymentIntent are the minimal projections this package decodes out of an event payload.

Decoding a narrow struct rather than the SDK's full `stripe.CheckoutSession` is deliberate: the fields below are the ones the settlement decision rests on, and keeping the projection small is what makes [ignoreAPIVersionMismatch] defensible — a version bump that reshapes a field we do not read cannot change a money decision.

### `eventSession.Customer`

Expandable fields arrive as either a bare id string or an object, so they are decoded through json.RawMessage and resolved by [expandableID].

### `classifyEvent`

Classify decides what one verified event means.

The mapping is many-to-one BY DESIGN ("converge on ONE settlement command per provider economic effect"). `checkout.session.completed`, `checkout.session.async_payment_succeeded` and `payment_intent.succeeded` are three notifications of one fact — this deposit was paid — and all three produce `deposit:<id>:credit`. Giving each its own command would credit three times and rely on the ledger to reject two of them, which works but hides the real invariant behind a constraint violation.

### `eventSetupIntent`

eventSetupIntent and eventPaymentMethod are the P2 projections, narrow for the same reason the others are.

### `classifySetupIntent`

classifySetupIntent reads the ids and nothing else: the drain re-reads the intent, because the payload's payment method may be absent on an expansion the dashboard did not configure.

### `classifyPaymentMethodDetached`

classifyPaymentMethodDetached names the card. Its `customer` is already null by the time the event fires, which is why the store marks by provider id.

### `eventDispute`

eventDispute and eventRefund are the narrow projections of a dispute and a refund payload, for the same reason [eventSession] is narrow: the fields below are the only ones a decision rests on, and a version bump that reshapes a field we do not read cannot change a money decision.

Note what is ABSENT: the amount. A dispute's amount is read from the provider, never from the payload, so carrying it here would only offer a second, staler source of truth for the figure that decides how much a customer is debited.

### `classifyDispute`

classifyDispute reads the ids a dispute event names and nothing else.

Every one of the five dispute event types produces the SAME classification, which is the point: they are five notifications about one object, and the drain's job is to go and ask what that object says now. Giving each its own command would mean five chances to decide differently about one chargeback.

- `return billing.EventClassification{}, errors.New("stripegw: dispute event " + ev.ID + " carries no dispute ...`: A dispute event with no dispute id names nothing re-readable, and the re-read is the only thing that may decide a money effect.

### `classifyChargeRefunded`

classifyChargeRefunded reads the charge a refund event names.

`charge.refunded`'s data object is the CHARGE, not the refund — so the refund objects themselves come from the authoritative re-read, which is also the only way to see a second refund that landed after this event was queued.

### `classifyRefundUpdated`

classifyRefundUpdated is the same economic effect from the other direction: a refund object that changed state.

It matters because a refund can be created `pending` and only later succeed — an ACH refund, a bank that takes days — and `charge.refunded` fires at creation. Acting only on the creation event would take credit back for a refund that may still fail; acting only on this one would miss the ordinary instant case. Both converge on the same command and the same authoritative read, which is what makes handling both safe.

- `return billing.EventClassification{`: ACTIONABLE even with no charge id.

  The first version filed that shape as `ignored`, which is the wrong disposition for a withdrawal notification: if this is the only event that arrives — no aggregate `charge.refunded` — then filing it means the credit stays spendable for money that has gone back to the customer. A refund's payment intent is enough to find the deposit, and the deposit owns the charge to re-read; a refund carrying NEITHER resolves to nothing and is refused and recorded rather than quietly accepted.

### `classifySession`

- `out.StatusHint = SessionStatusToPayment(s.Status, s.PaymentStatus)`: An expired session with `payment_status = paid` is not a contradiction worth resolving here: SessionStatusToPayment already put `payment_status` first, so the hint is SUCCEEDED and the credit path below still runs. Expiry only becomes CANCELLED when nothing was paid.

### `classifyPaymentIntent`

- `Binding:         pi.Metadata[billing.BindingMetadataKey],`: Inherited from `payment_intent_data.metadata` at session creation, which is why that map is written in BOTH places: a payment-intent event is exactly the case that has no session id of ours to resolve through, so it is the case that needs the binding most.

### `expandableID`

expandableID resolves a Stripe expandable reference to its id.

Stripe renders these as either a bare JSON string (`"cus_123"`) or a whole object (`{"id":"cus_123",...}`) depending on the expand parameters of the request that produced the payload — and a WEBHOOK payload's expansion is configured in the dashboard, not by us. So both shapes have to be handled; assuming either one is how a field silently becomes empty in production.

## gateway.go

### `Gateway`

Gateway implements billing.PaymentProvider over the pinned Stripe SDK.

### `Gateway.webhookSecret`

webhookSecret is the endpoint signing secret. Empty means the webhook route is not mounted (presence gates mounting) and VerifyWebhook refuses.

### `Gateway.idempotencyWindow`

idempotencyWindow is Stripe's documented key retention (24h), overridable only so a Stripe policy change does not need a release. Zero means "no re-drive" to the service, so a negative configuration collapses to it.

### `Gateway.sessionTTL`

sessionTTL bounds a hosted Checkout session. A session with no expiry is a payment link that outlives the fee quote it was priced from.

### `Config`

Config configures the bridge.

### `Config.WebhookSecret`

WebhookSecret is the Stripe endpoint secret. Empty leaves the webhook unmounted; see [Gateway.WebhookConfigured].

### `Config.IdempotencyWindow`

IdempotencyWindow is the provider's key retention. Zero takes Stripe's documented 24h; a NEGATIVE value disables automatic re-drive by reporting an unknown window (MP-10).

### `Config.Band`

Band is the DECLARED deployment band. Required: [New] refuses to build a gateway whose band it cannot verify against the key.

### `Config.HTTPClient`

HTTPClient is injected by tests to point the SDK at an httptest server. Nil uses the SDK's default.

### `Config.BaseURL`

BaseURL overrides the Stripe API base. Empty uses the real API.

FAIL-CLOSED AGAINST THE LIVE BAND: [New] refuses to build a gateway that both declares `live` and redirects the API, because that combination has exactly one meaning — real customer money being asked to move against something that is not Stripe — and no legitimate use. A test-band key with an override is the local-development case this exists for.

### `minSessionTTL`

minSessionTTL is Stripe's own floor for `expires_at` (30 minutes from creation). Asserted here so a misconfiguration is a boot failure rather than a per-purchase 400 from the provider.

### `maxSessionTTL`

maxSessionTTL is Stripe's ceiling (24 hours).

### `New`

New builds the gateway, refusing every configuration that could charge the wrong band.

The band verification happens HERE rather than in the caller so there is no way to construct a gateway that skipped it.

- `return nil, errors.New("stripegw: the API base URL may not be overridden on the live band; " +`: Refused at CONSTRUCTION, not at call time: a gateway that exists is a gateway something will eventually use, and the failure this prevents is not recoverable by the caller.
- `if cfg.BaseURL != "" {`: MaxNetworkRetries 0 in tests: the SDK's default retry would hide a fake's deliberate 5xx behind a silent second attempt, and "does the caller retry" is exactly what several of the B3 tests assert.

### `defaultIdempotencyWindow`

defaultIdempotencyWindow is Stripe's documented idempotency-key retention.

### `Gateway.Name`

Name is the registry key (MP-1).

### `Gateway.Capabilities`

Capabilities declares what Stripe can do (MP-13). Every flag here is the inverse of the Airwallex adapter's, which is the point of declaring them.

### `Gateway.IdempotencyPolicy`

IdempotencyPolicy is Stripe's documented contract: keys up to 255 characters, retained for 24 hours (MP-10), as configured.

### `Gateway.WebhookConfigured`

WebhookConfigured reports whether a signing secret is present, i.e. whether the webhook route may be mounted.

### `Gateway.Livemode`

Livemode reports the band of the configured credential.

Derived from the DECLARED band, which [New] has already proved equal to the key's own prefix. Reading it back off the key here would be a second parse of the same string with a second chance to disagree.

### `Gateway.Band`

Band exposes the verified band, for the webhook guard.

### `Gateway.CreateCustomer`

CreateCustomer creates the wallet's Stripe customer under a deterministic idempotency key.

There is NO search. The donor resolved customer identity by querying Stripe for a metadata field (stripe.go:136-182), which forced two defences — search query-language escaping and an exact case-sensitive re-check, because Stripe matches metadata case-INSENSITIVELY — and still left the race its own comment documents, since Stripe Search is eventually consistent.

The metadata written below is therefore for HUMANS reading the Stripe dashboard, never an index. Nothing reads it back.

- `return "", errors.New("stripegw: refusing to create a customer without an idempotency key")`: A customer create with no idempotency key is exactly the donor defect being fixed, so its absence is refused rather than tolerated.
- `if email := strings.TrimSpace(in.Email); email != "" {`: P2: the principal's email, so Stripe's own receipts reach the customer. Part of the body under a body-bound key — see CreateCustomerInput.Email for why the deposit persists the email it was created with.

### `Gateway.CreateHostedPayment`

CreateHostedPayment creates the hosted Checkout session. The answer is a server-minted URL ([billing.HostedLaunch.URL]) plus the session and intent ids; the deposit anchors on the session.

- `meta := map[string]string{`: Metadata is written in BOTH places, deliberately, and the donor's reason is the one that matters: session metadata classifies SESSION events, while `payment_intent_data.metadata` is inherited by the Charge — and a refund or dispute event carries only a Charge, so without it a B4a event could not name its deposit at all.

  It is a CROSS-CHECK, never the authority. The authority is `deposits.stripe_checkout_session_id`, which is UNIQUE, so a settlement resolves through our own row and uses the metadata only to refuse a mismatch.
- `if in.Binding != "" {`: The product binding is the ONE metadata value that is evidence rather than documentation. Everything else in this map is caller-writable at the provider and is therefore a cross-check; the binding is an HMAC over (deposit, subject, gross, quote version) keyed by a server secret, so a settlement that has no provider id of ours to resolve through can still prove the object was created by us for this deposit.

  Omitted rather than written blank when binding is not configured, so a deployment that enables it later can distinguish "minted before binding existed" from "minted with a tag".
- `PaymentMethodTypes: stripe.StringSlice([]string{"card"}),`: `card` only. The donor restricted to {card, link} and thereby made `checkout.session.async_payment_*` unreachable; that was an accident there and is a decision here — an async payment method settles days later, which changes what a nonterminal deposit means and is out of B3's scope. The inbox still HANDLES the async events (defensively: a dashboard change can enable a method without a deploy), it just does not expect them.
- `AdaptivePricing: &stripe.CheckoutSessionCreateAdaptivePricingParams{Enabled: stripe.Bool(false)},`: The donor's `AdaptivePricing.Enabled = false`, and it is load-bearing rather than tidy: adaptive pricing DEFAULTS TO ENABLED on new sessions and charges in the buyer's local currency, which would make `amount_total` a number in a currency we never quoted — and the settlement command compares `amount_total` for exact equality.
- `LineItems: []*stripe.CheckoutSessionCreateLineItemParams{{`: Automatic tax is NOT enabled. Stripe computes tax from an address the customer types AFTER the quote is written, so enabling it makes the gross unknowable at quote time — and the exact-amount verification rests on the gross being known. Plan D4's tax line items are modelled (`deposits.tax_minor`, `fee_schedules.collects_tax`) and deliberately unused at launch. The donor enabled automatic tax and then never quoted the tax, which is the worst of both.
- `ClientReferenceID: stripe.String(in.DepositID),`: A unique reference so a human in the Stripe dashboard can find the deposit without opening our database.

### `Gateway.ReadPayment`

ReadPayment is the reconcile sweep's authoritative read.

It expands `payment_intent.latest_charge.balance_transaction` in one call rather than chasing three round trips: the balance-transaction id is what ties our figure to Stripe's payout ledger, and a sweep that needs three calls per deposit is a sweep that gets rate-limited under a backlog.

### `SessionStatusToPayment`

SessionStatusToPayment maps a session's provider state onto a [billing.PaymentStatus].

`payment_status` is consulted BEFORE `status`, which is the whole subtlety: a session can be `complete` with `payment_status = unpaid`, and the design makes "unpaid session must not credit" a gate. Reading `status` first would map that to SUCCEEDED.

Unrecognised combinations map to PROCESSING — nonterminal — rather than to a terminal guess. An unknown provider state is a state the sweep should keep asking about, and guessing FAILED would abandon a payment that may have settled.

- `return billing.PaymentCancelled`: Expired-and-unpaid is the customer walking away. It is CANCELLED rather than FAILED because nothing was declined — the donor keeps the same distinction in its status map.

### `sessionToDomain`

- `if s.PaymentIntent != nil {`: Every expandable field on a Stripe object is a POINTER that may hold only an id or a whole object, so each dereference is guarded. This is not defensive style: an unexpanded `payment_intent` is the normal shape of a create response, and a bare `.ID` on it panics.

### `factsFromSession`

factsFromSession extracts the facts the settlement command compares.

`Paid` comes from `payment_status`, not from `status`. That single line is what makes "`checkout.session.completed` with `payment_status=unpaid` must NOT credit" true.

- `Status:            SessionStatusToPayment(string(s.Status), string(s.PaymentStatus)),`: The provider's own verdict, mapped here rather than by the caller. This is what lets the reconcile sweep TERMINATE an expired session on its own, instead of only ever concluding "not paid yet" and sweeping every abandoned checkout forever. SessionStatusToPayment reads `payment_status` before `status`, so an expired-but-settled session still maps to SUCCEEDED.
- `f.AmountRefundedMinor = ch.AmountRefunded`: The CURRENT state of the money, not just "it was paid once".

  A session's `payment_status` stays `paid` after a refund and after a dispute, so an authoritative read that reported only `paid` would let an operator replay credit a payment Stripe has already taken back. This is the read that can see it — the charge is expanded here and nowhere else — so this is where it is captured.
- `applyChargeReceiptFacts(&f, ch)`: P2: the receipt facts live on the charge too.

### `providerError`

providerError wraps a Stripe failure as a retryable 503 or a terminal 4xx.

The distinction is the donor's missing piece (its scanner marked any error — including a network timeout — permanently FAILED, `scanner.go:71-77`). A Stripe API error with a 4xx status is a request we will never succeed at; a 5xx, a rate limit or a transport error is one to retry. Conflating them either abandons recoverable payments or retries a malformed request forever.

- `retryable := serr.HTTPStatusCode >= 500 ||`: `api_error` is Stripe's own "something went wrong on our end" and is retryable regardless of the status it arrived with. 408 and 409 are not verdicts either: 409 is `idempotency_key_in_use`, another request with this key still running, and the money may be about to move. Everything else in the 4xx range — an invalid request, a declined card, a key reused with a different body — will fail identically forever.

## paymentintent.go

PaymentIntents (plan P2): the in-page card form and the auto top-up job both anchor a deposit on an intent this service creates directly, instead of on a hosted Checkout session.

Everything B3 established about the session create applies unchanged: a deposit-derived idempotency key, a body persisted before the call and replayed verbatim, metadata as a cross-check and the HMAC binding as the one metadata value a foreign caller cannot produce. What is NEW is that a create may be a CHARGE — `confirm=true` against a saved card — and a charge can be DECLINED. A decline is reported as a RESULT, not an error: the intent exists at the provider (Stripe returns it inside the card error), the deposit records it as its anchor and goes FAILED with the provider's own code, and the auto top-up job counts it towards the policy's failure limit.

### `paymentIntentDescription`

paymentIntentDescription is the statement descriptor line. Part of the request BODY, so a constant for the reason checkoutDescription is.

### `Gateway.CreatePaymentIntent`

CreatePaymentIntent creates the intent an Elements or auto top-up deposit is anchored on.

- `return billing.PaymentIntent{}, errors.New("stripegw: a payment intent needs the wallet's customer")`: A saved card is attached to a customer and a card entered in-page is saved onto one; an intent with no customer could do neither.
- `meta := map[string]string{`: The same metadata the session writes onto its intent, so every downstream reader — the payment-intent webhook classifier, the dispute path through the charge — sees one shape regardless of how the deposit was created.
- `PaymentMethodTypes: stripe.StringSlice([]string{"card"}),`: `card` only, for the reason the session gives: an asynchronous method changes what a nonterminal deposit means.
- `params.Confirm = stripe.Bool(true)`: A saved card is charged in the create call. A card the browser has not yet collected cannot be, so `confirm` travels with the payment method.
- `var serr *stripe.Error`: A DECLINE on a confirmed create. Stripe answers 402 `card_error` and puts the intent it created inside the error; the intent is real and is the deposit's anchor, so it is returned as a result the caller records.
- `out.FailureCode = string(serr.DeclineCode)`: `card_declined` is the class; the decline code is the reason the issuer gave, and it is what a customer can act on.

### `Gateway.ReadPaymentIntent`

ReadPaymentIntent is the authoritative read of an intent-anchored deposit.

It expands the latest charge and its balance transaction in one call, for the reason ReadPayment does — and the charge is ALSO where the receipt facts live: `receipt_url` and `payment_method_details.card` are on the charge, not the intent.

### `Gateway.CancelPaymentIntent`

CancelPaymentIntent abandons an intent the customer never confirmed.

It is the Elements analogue of a session expiring: without it an abandoned in-page purchase sits `requires_payment_method` at the provider forever and the sweep visits it forever. The provider's own word after the cancel is what the deposit records — never a local guess.

### `Gateway.ConfirmPaymentIntent`

ConfirmPaymentIntent is MP-15's second verb. Stripe confirms in the create call, so there is nothing to send: the intent is RE-READ and its current state returned, which is what a caller that persisted a confirm request and crashed before recording the answer needs.

### `PaymentIntentStatusToState`

PaymentIntentStatusToState maps Stripe's intent status onto the domain's mapped state (MP-7).

`requires_confirmation` is folded into `requires_action`: both mean the browser has something to finish. After a decline the intent returns to `requires_payment_method`; the FAILED the webhook recorded outranks it, so the sweep's hint is refused as a regression, which is correct. An unrecognised status maps to PROCESSING for the reason SessionStatusToPayment gives.

### `PaymentIntentStatusToPayment`

PaymentIntentStatusToPayment maps the provider's intent status onto the deposit's payment status, through the mapped state.

### `factsFromPaymentIntent`

factsFromPaymentIntent extracts the facts the settlement command compares.

`Paid` is `status == succeeded`, and the AMOUNT compared is `amount_received` once paid — the authoritative settled figure — and `amount` before, so a pre-payment read still reports what the intent will charge.

### `applyChargeReceiptFacts`

applyChargeReceiptFacts copies the receipt and card facts off an EXPANDED charge. Guarded on `Created` like refundResultOf's charge check: an unexpanded charge is an id-only stub whose every other field is the zero value, and Created is the one field a real charge can never have at zero. The first cut wrote `Created == 0 && ReceiptURL == ""`, which Go's precedence made "a stub unless it happens to carry a receipt URL" — and a stub with that one field set then had its card facts read from a nil PaymentMethodDetails, silently as empty strings.

## paymentmethods.go

Saved cards (plan P2): SetupIntents and the customer's payment-method list.

None of these moves money. What they share with the money calls is the provenance rule: a card is attributed to a wallet through the customer id WE bound to it (`wallets.stripe_customer_id`), never through a metadata value the object carries about itself. The metadata written below is for a human in the Stripe dashboard.

### `Gateway.CreateSetupIntent`

CreateSetupIntent creates the intent a browser confirms to save a card.

- `Usage:              stripe.String("off_session"),`: `off_session`: the card is saved so the auto top-up job can charge it with no customer present. It is what makes a later `authentication_required` a decline rather than a challenge.

### `Gateway.ReadSetupIntent`

ReadSetupIntent is the authoritative read the webhook path uses: the payload says a setup intent succeeded, the re-read says which payment method it attached and to which customer.

### `SetupIntentStatusToState`

SetupIntentStatusToState maps Stripe's setup-intent status onto the domain's mapped state (MP-7). An unrecognised status maps to processing — in flight, never succeeded.

### `Gateway.ListPaymentMethods`

ListPaymentMethods is the authority on which cards a customer holds.

### `Gateway.ReadPaymentMethod`

ReadPaymentMethod reads one card.

### `Gateway.DetachPaymentMethod`

DetachPaymentMethod removes a card from its customer at the provider.

### `Gateway.SetCustomerDefaultPaymentMethod`

SetCustomerDefaultPaymentMethod mirrors OUR default onto the customer's `invoice_settings.default_payment_method`, so a human in the dashboard sees the same card the job will charge.

### `paymentMethodToDomain`

- `out := billing.ProviderPaymentMethod{Provider: billing.ProviderStripe, ID: pm.ID, Livemode: pm.Livemode, Us...`: Every Stripe card is usable: an attached payment method has no paused state (MP-13).

## refund.go

Our own refunds, provider half (B4b).

This is the second — and last — call in this service that moves money at the provider, and the only one that moves it OUT. Everything B3 established about the first one applies here and is worth restating, because the failure modes are the more expensive direction:

- the IDEMPOTENCY KEY is mandatory and is derived from the refund ORDER, and the body it is presented with is the one persisted before the first attempt. A key with a recomputed body is rejected exactly when the first attempt succeeded and its response was lost, which is the one case a retry cannot resolve on its own.
- the AMOUNT is explicit. A Stripe refund with no `amount` refunds the whole charge — principal, platform fee and tax — and the fee is not refundable at launch (plan D4). Omitting it would give the customer back money that was consideration for a service already rendered, silently.
- `charge_already_refunded` is a SUCCESS. An operator refunding in the dashboard first, and a re-drive past the provider's idempotency retention, both land there; reporting either as an outage makes the saga retry a completed refund forever. It comes back as a result rather than an error, and the CALLER converges — because the caller is the side that knows which refund objects its own orders already own.

What is deliberately NOT here: any decision about which existing refund object a converging order should adopt. That needs the refund-order registry, which lives on the other side of the port (R1: infrastructure reports provider facts, the application decides what they mean).

### `Gateway.RefundPayment`

RefundPayment issues a refund of a deposit's principal. See billing.PaymentProvider.RefundPayment.

- `return billing.ProviderRefundResult{}, errors.New(`: A refund with no idempotency key is a refund that can happen twice. It is refused rather than tolerated, the same way a keyless customer or session create is: the whole recovery story rests on the key, so its absence is a programming error and must fail loudly at the call site.
- `return billing.ProviderRefundResult{}, errors.New(`: An absent or non-positive amount means "refund the whole charge" to Stripe, which is the gross. Refused here so the fee can never leave by omission.
- `Metadata: map[string]string{`: Metadata for a HUMAN reading the Stripe dashboard, and — for the order tag specifically — the evidence crash recovery reads back to tell "the refund I created and lost the response to" from "a refund somebody else issued for the same amount". See billing.RefundOrderMetadataKey for the limits on what that tag is allowed to decide.

  It is part of the request BODY, so both values have to be deterministic for a given order — and both are, because the order id and the deposit id are fixed before the first attempt.
- `if charge != "" {`: The CHARGE when we have it; see billing.RefundPaymentInput for why the preference is the inverse of the donor's.
- `var serr *stripe.Error`: ALREADY REFUNDED IS NOT A FAILURE. See the file header.

### `Gateway.refundResultOf`

refundResultOf projects the SDK object onto the port's result.

The band comes from the CHARGE when the response expanded one and from the CONFIGURED CREDENTIAL otherwise — never from the zero value, and that is the correction. A refund object does not carry `livemode` in every API version and `charge` is expandable, so an unexpanded response used to yield `Livemode: false`; the verifier's band comparison was therefore written as "only if a charge came back", which is a check that switches itself off in exactly the response shape it cannot otherwise vouch for. Filling the field from the credential we actually called with makes the comparison meaningful in both shapes: a live credential answering with an unexpanded refund now agrees with a live process instead of silently reading as test mode.

- `if r.Charge.Created != 0 {`: The CHARGE's own band when we can see it: it is the stronger statement (the object the money moved against), and a disagreement with the credential is precisely what the verifier exists to refuse.

  "See it" means EXPANDED. `charge` is an expandable field, and unexpanded it arrives as an ID-only stub — a non-nil \*stripe.Charge whose every other field is the zero value, `Livemode` included. Overriding the credential's band with that zero value made a live credential's answer read as test mode, a false cross-band refusal that strands a bound refund. `Created` is the expansion proof: every materialized charge has one, no stub does.
