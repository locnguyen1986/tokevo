# tokevo-web/src/types

## admin.d.ts

Admin Types for User, Provider, Model, and Tool Management

### `OrganizationMember.is_owner`

Marks the org's single owner. The roster row still carries role "admin" — ownership lives on the organization (owner_id) and in the RBAC owner grant, so it is reported separately. Ownership is transferred from the platform Organizations page, never by editing this row.

### `OrganizationMember.email`

Populated by the active-org members endpoint (server-side users join) so the org Members page can show people by name/email.

### `OrganizationMember.disabled_at`

Set while the member is disabled in this organization; null otherwise. Disabled rows are listed only for the owner and admins.

### `OrganizationMember.suspended`

Only from the suspended-members listing: auth suspended the account platform-wide (every organization), which an org cannot undo.

### `OrganizationMember.last_login_at`

The member's last sign-in, listed only for the owner and admins.

### `OrganizationMember.teams`

Only with ?include=teams: the member's non-archived team places.

### `OrganizationMember.is_self`

Marks the caller's own row on the active-org roster. Use it to find "me": the auth-store user id is the identity provider's subject (a Keycloak UUID on real logins), never this numeric user_id.

### `OrganizationMember.sync_state`

Owner/admin roster only: "pending" while the member's latest change has not reached the authorization service, "rejected" when it refused it.

### `OrganizationMemberTeam.path`

Root-first, " / "-separated ("Engineering / Research").

### `ApiKey.attributed_team_id`

The team this key's requests attribute to RIGHT NOW, computed by auth on every read: default_team_id when one was chosen, else the team derived from the owner's live membership for a key minted before the team question existed. Absent when unattributed, and on an auth service that predates the field.

### `ApiKey.organization_id`

Immutable organization binding; absent legacy/pending states need explicit handling.

### `ApiKey.kind`

Key class: "inference" keys may call the LLM dialects; "management" keys are control-plane only and are refused (403) on inference routes.

### `ApiKey.disabled_at`

Reversible deactivation instant; absent means enabled. Distinct from revoked_at, which is terminal (a revoked key can never be re-enabled).

### `ApiKey`

The A2b org binding (contract PB-1…PB-12)

ABSENT on a deployment whose auth service predates A2b. Absence means "this deployment does not report binding state", never "bound" and never "unbound": assuming the first hides a key that cannot serve traffic, and assuming the second puts a migrate button on every key in a deployment that has no bind endpoint.

### `ApiKey.billing_subject_id`

The canonical billing subject (`org_…`) this key spends against. Immutable once set (PB-2). Empty means unbound.

### `ApiKey.binding_state`

"bound" | "pending_org" | "legacy_unbound" (PB-12). The last two both mean "no payer" and mean OPPOSITE things — "not yet" vs "never, by grandfather".

### `ApiKey.unbound`

True for a key with no payer: free models only, excluded from enrolment, and its other properties cannot be changed until it is bound.

### `ApiKey.binding_required_after`

The announced migration deadline, when one is configured.

### `ApiKey.provisioning_state`

The personal-org provisioning state this key is waiting on. A key whose state is not ACTIVE cannot serve inference at all — not even free models.

### `ApiKey.agent_type`

Manual agent classification

The owner's statement of which tool calls through this key. It is a label for attribution only: it grants nothing and never changes payer, class or team. `agent_type` is absent when unassigned; `agent_label` accompanies only a custom type; `agent_id` is the stable grouping identity analytics filters on. `agent_revision` is reported unconditionally (0 = never classified) because the edit endpoint requires it back as expected_revision. Absent on an auth service that predates the migration — treat "undefined revision" as unsupported.

### `CreateApiKeyRequest.organization_id`

Optional: pin the key to a specific org the caller belongs to. When omitted, the backend falls back to the caller's active org. Backend validates membership and 403s if the caller is not a member.

### `CreateApiKeyRequest.kind`

Key class; omitted defaults to "inference".

### `CreateApiKeyRequest.agent_type`

Optional manual agent classification. Omitted means Unassigned.

### `SetApiKeyAgentRequest.agent_type`

Empty string clears the assignment (Unassigned).

### `SetApiKeyAgentRequest.expected_revision`

The agent_revision the client read; a stale value is refused (409 agent_revision_stale) so two tabs cannot silently overwrite each other.

### `GenerationRow`

One generation (request-grade usage row) from /v1/usage/me/requests or /v1/generation. Optional fields are NULL for history that predates the request-grade columns, and for paths that cannot measure them.

### `GenerationRow.billing_status`

The billing settlement state of this generation — `settled`, `reserved`, `released`, `unbilled`, … Absent on history that predates billing and on deployments where billing is not enforced. The Spend tab renders it as a state, never as a truthy check.

### `KeyUsageSummary`

Per-key aggregate from /v1/usage/me/keys. api_key_id null groups unattributed traffic (session requests, pre-attribution history).

## billing.d.ts

Billing Types

The gateway-facing money surface: the wallet read, the deposit flow and the refusal envelope core writes when it will not admit a request.

EVERY AMOUNT IS A DECIMAL STRING, never a number. The backend stores money as `numeric(24,12)` and renders it as a string for exactly one reason: a JSON number is an IEEE-754 double in every mainstream parser, so `12.500000000001` survives the encoder and not the decoder. Nothing in this file may be typed `number` unless it is a count, a version or a minor-unit integer.

Payment methods: /v1/billing/payment-methods

Auto top-up: /v1/billing/auto-topup

GET /v1/billing/deposits/:id

The refusal envelope core writes (C1)

API keys: the A2b org binding

### `BillingCredits.ledger_balance`

`available` is COMPUTED on read (the ledger balance minus reserved and expired credit, never below zero) and has no column — a stored copy would be two writers on one number.

### `BillingCredits.activation_state`

Not in the parity list, but the two facts a caller needs to interpret a zero `available`: "you have no credit" and "your wallet is frozen" are different answers with different remedies.

### `BillingCredits.frozen_at`

Why, and since when. A frozen wallet keeps its balance visible and still accepts deposits, which only makes sense if the customer can be told the reason.

### `BillingCredits.currency`

The unit every amount above is denominated in. The app takes it from here, never from its own build: the right digits under the wrong symbol are a false statement about money.

It is OPTIONAL here rather than required because a gateway that predates D2 will not send it, and this app has to keep working against one. What it must not do is invent a substitute; see `formatAmount`.

### `BillingCredits.purchase`

The ACTIVE fee schedule's bounds, ABSENT when no schedule covers this deployment's currency.

Absent means "this deployment cannot sell credit right now", which is a different thing from a balance being unreadable — the service omits it rather than failing the balance read, so a purchasing outage does not become a billing-page outage. A client that cannot quote must REFUSE to quote; validating an amount against numbers this build carries would admit exactly the purchases the service will then reject.

### `BillingPurchaseBounds`

BillingPurchaseBounds is the fee schedule as the purchase form needs it: what may be bought, and what it will cost on top.

THE RATE IS A RATIONAL, not a decimal. 5.5% is carried as 55000/1000000 because neither a float nor basis points can express every rate finance might ratify, and the service deliberately does not render it to a string on the way out. A client reconstructs the percentage exactly from the two integers; round-tripping it through a decimal would put the lossiness back in at the last possible step, in the UI, where nobody would look for it.

### `BillingPurchaseBounds.min_amount`

Decimal strings in MAJOR units, like every other amount on this surface.

### `BillingPurchaseBounds.min_amount_minor`

The same three figures as minor-unit integers.

TYPED AS NUMBERS AND USED BY NOTHING, which is the honest state of them: the wire type is int64, and a schedule whose maximum exceeds 2^53 minor units would lose digits crossing into JavaScript exactly as an amount would. The decimal strings above are the ones this app validates and compares against, and they are exact. If a future caller needs the integers — reconciling against a provider receipt, say — it must read them off the string rather than trust these, or carry them as BigInt.

### `BillingPurchaseBounds.rounding_mode`

"half_up" | "ceil" | "floor". Published so a client can REPRODUCE max(round(C \* num/den, mode), min_fee) rather than approximate it.

### `BillingDepositRequest.client_operation_key`

REQUIRED. Without it a retried request is indistinguishable from a second purchase, so the backend refuses the call rather than guessing.

### `BillingDepositRequest.mode`

D2 card entry. `mode` names WHICH leg the client intends to pay through; absent means whatever the deployment's `card_entry` says. In `elements` mode a saved card travels as `payment_method_id` and the service confirms server-side; a new card is confirmed in the browser against the returned `client_secret`, and `save_payment_method` asks the service to attach it to the customer for later purchases and auto top-up.

### `BillingCardEntry`

BillingCardEntry is how a deployment takes a card: Stripe's hosted Checkout page (a top-level navigation away and back) or the Payment Element embedded in this app. It comes off `GET /v1/billing/config`, never off this build.

### `BillingReceiptMode`

BillingReceiptMode says whose receipt the purchase history links to. `provider` is the current spelling; `stripe` is the alias the service still answers with until the contract release.

### `BillingPaymentProvider`

BillingPaymentProvider is the service's `provider` vocabulary (MP-2).

### `BillingDepositKind`

BillingDepositKind is which leg created a purchase.

### `BillingConfig`

BillingConfig is the deployment's card-entry configuration.

It is DEPLOYMENT-WIDE rather than per organization — the same publishable key and the same entry mode serve every tenant — which is why the store keeps it outside the organization-keyed slices. The publishable key is exactly that: publishable. It is not a credential and it is fine in a bundle; it is read at runtime anyway so a key rotation is not a web release.

### `BillingConfig.publishable_key`

The historical Stripe field, kept beside `providers.stripe.publishable_key` until the contract release. Empty when Stripe is not configured.

### `BillingConfig.default_provider`

Multi-provider (MP-5, MP-11): where NEW purchases and card setups go, and each configured provider's CLIENT configuration — Stripe's publishable key, Airwallex's environment. Nothing in the map is secret. The browser picks the adapter for a purchase from the deposit RESPONSE's provider and reads that adapter's configuration here.

### `BillingConfig.takes_payments`

Derived by the client, not a wire field. False when the service published an EMPTY providers map: no payment credential is configured, and billing then mounts no purchase surface (GET /v1/billing/deposits answers 404). Absent when the service predates the map and so cannot say.

### `BillingPaymentMethod.payment_method_id`

The billing service's own id, which every write below is keyed on.

### `BillingPaymentMethod.provider`

The provider the card lives at, and its chargeable handle there (Stripe's `pm_…`, Airwallex's consent `cst_…`). The adapter hands the handle back after a setup confirms, and it is how the cards screen recognises the row it is waiting for.

### `BillingSetupIntentRequest`

POST /v1/billing/payment-methods/setup-intents

### `BillingSetupIntentRequest.client_operation_key`

Minted by the caller, like a purchase's. A retried "Add a card" must not leave two setup intents open for one click.

### `BillingSetupIntentCreated.provider`

The adapter the browser has to drive for this setup (MP-11), and — for a provider whose drop-in mounts against the CUSTOMER — that customer's id.

### `BillingAutoTopup.threshold`

Decimal strings in major units, like every other amount on this surface. `threshold` is the balance at or below which a top-up fires; `amount` is the PRINCIPAL bought — the card is charged the gross, fee included.

### `BillingAutoTopup.failures`

Consecutive failed attempts. The service disables auto top-up after enough of them and says why in `disabled_reason`.

### `BillingAutoTopup.default_payment_method`

The card the next attempt will charge, or absent when there is none — which is the one condition under which enabling is refused with a 422.

### `BillingQuote.principal_minor`

The minor-unit integers are what the provider actually charged. They travel beside the decimal strings because a customer reconciling against a Stripe receipt needs the integer rather than a decimal they have to re-round.

### `BillingDepositCreated.provider`

The provider that minted this purchase's objects (MP-2); the browser drives THAT provider's adapter, never the deployment's default.

### `BillingDepositCreated.hosted_launch`

A hosted purchase on a provider that mints no URL: the browser launches the hosted page itself from the intent id and client secret. `checkout_url` is empty when this is set.

### `BillingDepositCreated.replayed`

True when the client operation key matched an existing purchase. The distinction is the whole reason the key is mandatory: it is how a caller tells "my retry was absorbed" from "I just started a second purchase".

### `BillingDepositCreated.callback_token`

Returned exactly once, on the FIRST create. A replay cannot return it because only its hash was stored.

### `BillingDepositCreated.payment_intent_id`

D2 Elements leg. Present when the purchase was created in `elements` mode, in which case `checkout_url` is EMPTY: the card is confirmed in place against `client_secret` instead of by navigating away. `requires_action` means the service already confirmed a saved card and the issuer wants a 3DS step, which the adapter's next-action flow handles.

### `BillingDeposit.status`

`status` is the DERIVED display status a UI renders; `payment_status` is the provider aggregate underneath it. Both, because the derived one is what a customer reads and the raw one is what support needs when the derived one is surprising.

### `BillingDeposit.debt_repaid_amount`

LG-23's snapshot: the part of this purchase that repaid debt rather than becoming spendable credit. Published because it is the reason a purchase may be refund-ineligible, and a customer told "not refundable" with no visible reason files a ticket.

### `BillingDeposit.reversed_total`

B4a's chargeback aggregates. SEPARATE from `refunded_total` because a chargeback is not a refund — the customer did not ask for it, and it may have left the wallet in debt.

### `BillingDeposit.needs_attention`

THE MACHINE HAS STOPPED TRYING. `needs_attention` is the billing service's park indicator: the sweep gave up on this payment and handed it to a human, and `needs_attention_since` is when. Published because a parked purchase is otherwise indistinguishable from a merely slow one — it renders as eternally "pending" while being the single purchase guaranteed to need intervention, which is the worst thing to say to someone whose card was charged.

OPTIONAL ON PURPOSE, though the service never omits it: this build can be served by a billing service that predates the field, and an absent flag must read as "not parked" rather than as `undefined` reaching a template.

### `BillingDeposit.receipt_url`

D2 receipts and provenance. `receipt_url` is Stripe's hosted receipt for the charge; `tokevo_receipt_url` is the billing service's own. Which one the history links to follows `BillingConfig.receipt_mode`, preferring the Tokevo one when both exist. `deposit_kind` says which leg created the purchase, and `payment_method` names the card an Elements or auto top-up purchase charged — a Checkout purchase has neither.

### `BillingDepositPage`

BillingDepositPage is the caller-facing purchase history, one keyset page of it.

IT IS A KEYSET, NOT AN OFFSET, and the shape says so. An offset over a table the customer is adding rows to repeats and skips purchases, and "page 2 is missing a payment" is indistinguishable from the failure this endpoint exists to let them rule out. `next` carries BOTH halves of the cursor because `created_at` is not unique; the service refuses half a cursor with a 422 rather than interpreting it as "start again from the newest".

### `BillingDepositPage.page_size`

The page size the service actually applied, after its own clamp. It is the service's number rather than the one this client asked for, because "was this page full, so is there more" must not be decided against a limit that was capped on the way in.

### `BillingDepositPage.next`

Present ONLY when the page was full. A short page IS the end of the history, and a cursor there would make a client spend a request learning what the response already knew.

### `BillingDepositCursor.before`

RFC3339Nano, the `created_at` of the last row on the page.

### `BillingRefusalDetail.code`

The ADR-0001 §9 code — `insufficient_credit`, `billing_frozen`, `billing_unavailable`, `not_safely_billable`, … This is the field a client switches on.

### `BillingRefusalDetail.retryable`

A 402 is retryable only AFTER funding, which is a different statement from a 503's "retry the same request" — so this is false for a 402 and the balance/top-up pointers carry the remedy instead.

### `BillingRefusalDetail.balance_url`

Present ONLY on the code a customer can act on by adding funds. A "top up here" link on a 503 caused by an outage would be an accuracy failure in link form.

### `ApiKeyBindingState`

BindingState is the A2b PB-12 vocabulary. `pending_org` and `legacy_unbound` both mean "no payer" but mean OPPOSITE things — "not yet" versus "never, by grandfather" — which is why they are distinct values rather than one flag.
