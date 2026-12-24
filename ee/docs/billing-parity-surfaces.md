# What customers see of billing

What a caller can learn about the cost of a generation, and how an organization buys and reviews credit. No endpoint in sections 1 to 4 moves money; the writers are [ADR-0002](adr/0002-attempt-admission-settlement.md) (admission and settlement) and the billing service's money API ([ADR-0001](adr/0001-credit-authorization-protocol.md)).

## 1. `usage.cost` — the customer charge

**AT-30**: public `usage.cost` equals `customer_charge`. It is in a response body only for
`POST /v1/images/*`. Chat completions, Anthropic messages and the Responses
dialect are forwarded byte-for-byte
([request fidelity](../../tokevo-services/docs/architecture/overview.md#request-fidelity)),
so nothing is merged into their bodies, streaming or not. The generation id rides the
`X-Tokevo-Execution-Id` response header on all three, and the charge is read
back through `GET /v1/generation` (section 4).

`cost` is **what the customer was debited**, not what the generation cost the
platform. On a capped capture those diverge — AT-28d makes the charge
`min(rated_actual, authorized_amount)` and books the excess as platform loss — so
the rated figure never appears as `cost`.

### The members (images; and the shape `GET /v1/generation` returns)

```jsonc
"usage": {
  // …the dialect's own token counts, unchanged…
  "cost": 0.001234567891,
  "cost_details": {
    "billing_status": "final",       // final | pending | not_billed
    "currency": "USD",
    "estimated_cost": 0.002          // ONLY under not_billed
  }
}
```

| `billing_status` | Meaning | `cost` |
|---|---|---|
| `final` | A settlement resolved the attempt. The charge is what was debited and will not change (AT-38 makes the resolution immutable). Both `CAPTURE` and `RELEASE` are final — a release is a **decided** charge of zero. | present |
| `pending` | The attempt is billable and unresolved: the synchronous settlement failed, or another worker holds the fence and has not recorded its answer. The charge is **unknown, not zero**. | **absent** |
| `not_billed` | This generation is never debited, at all: a `SHADOW` or `FREE_STATUS_APPROVED` admission (AT-4 forbids converting either into a charge by any later process), or a request served with billing switched off. | `0` |

Two readings this shape exists to prevent:

- **`pending` renders no figure.** A `0` there tells the customer they were
  charged nothing for a generation the fenced finalizer is about to settle.
- **`not_billed` is not `final`.** A `SHADOW_OBSERVATION` also carries
  `customer_charge = 0` (the table CHECK guarantees it), so code that looked only
  at the charge would report an unenrolled org as *billed and charged nothing*.
  The resolution **kind** is what separates them.

Under `not_billed`, `estimated_cost` is the counterfactual — what the usage
costs at the pricing version the request was dispatched on. It travels under its
own name so nothing can read it as a debit. On a **bypassed** request (billing
off, or the org not enrolled) it is the same figure
`usagetracking.EstimateCost` writes to `token_usage.estimated_cost_usd`, so the
response and the analytics row cannot disagree.

### Why the amount is a JSON number with exact digits

The charge is `numeric(24,12)` from the database up. Marshalling through
`float64` rounds it — silently, and differently per value — and this is the
surface a customer reconciles a balance against.

Core renders it as a Go `json.Number`, which `encoding/json` writes verbatim as a
JSON **number** token. That gives wire parity (every OpenRouter-compatible client
parses `usage.cost` as a number) *and* exact digits, with no float anywhere in
our path. What a given client's decoder does with those digits is the client's
choice; ours is not to have thrown them away first.

## 2. `execution_id` — the canonical generation id

[EX-1](billing-subject-contract.md#4-execution_id-request_id-client_request_id): server-minted, one per attempt, never caller-suppliable (EX-2), and the
join between the metering half and the money half (EX-3).

It is published two ways:

- **`X-Tokevo-Execution-Id`**, a response header, set at **admission** — before
  any byte of any body — so it is present on a stream from the first frame and on
  a byte-for-byte forward. This is the only channel available to chat
  completions, messages and responses, whose bodies core does not compose.
- **`execution_id`**, a top-level member on `/v1/images/*`, the one dialect
  whose response body core still composes.

It is separate from `id`. OpenRouter can return its
generation id *as* the OpenAI `id` because it mints that id itself; here `id` is
the upstream provider's own value (chat), the Anthropic message id (messages), or
the Responses object's public id that `GET /v1/responses/{id}` takes. Collapsing
the two would destroy a fact in order to publish a different one.

---

## 3. `client_request_id` — the caller's own correlation value

EX-5: **optional, non-unique, never a key**, never an idempotency token, never
an input to a money decision.

Send it as **`X-Client-Request-Id`** on any inference request. It is read once,
in the credit gate, so every producer supports it identically.

It is **not** `X-Request-Id`: that header is core's own server-side correlation
id, synthesized by middleware when the caller does not send one, and conflating
the two would make every request carry a "caller-supplied" value the caller never
supplied.

A value longer than 255 bytes (the column width) or containing control characters
is **ignored** — not truncated, and not refused. Truncating would store a value
the caller can never search for; refusing would fail an inference request over a
field that is explicitly optional.

---

## 4. `GET /v1/generation` and `GET /v1/generations`

```
GET /v1/generation?id=<execution_id>
GET /v1/generations?client_request_id=<value>&limit=<n>
```

Both are gateway-routed, require authentication, and are **org-scoped**.

### Two paths, not one

The correlation value is non-unique, so its search must answer a **list** —
including a list of length one, and including an empty one. Serving both from a
single path would make `data` an object for one query parameter and an array for
another, which no typed client can model and which invites exactly the mistake
non-uniqueness exists to prevent: treating the first hit as *the* generation.

### Authorization

`AuthzAuthOnly` at org scope — deliberately **not** `org.billing.view`.

Parity means the credential that *made* the generation can look it up: a client
reads `execution_id` off the response it just received and queries it. An
inference API key's delegation does not carry a billing permission, so gating on
one would make the endpoint unreachable from the only credential with a reason to
call it.

It discloses nothing new: the same credential already received the charge (images) or the
`execution_id` (the forwarded dialects), and the answer is scoped to the caller's own
organization. Wallet balances and org-wide aggregates live on
`/v1/billing/credits`, which **is** `org.billing.view`.

### 404, never 403

The caller's scope is in the query's **WHERE clause**, so the handler cannot tell
"no such generation" from "somebody else's generation" — and that is the design
rather than a limitation. A 403 would confirm the existence of a foreign
execution id to anybody who could guess one.

### Response

```jsonc
{
  "data": {
    "id": "…",                          // the execution id
    "client_request_id": "retry-loop-7",
    "billing_status": "final",          // same vocabulary as usage.cost_details
    "resolution": "CAPTURE",            // CAPTURE | RELEASE | SHADOW_OBSERVATION
    "admission_kind": "CREDIT_AUTHORIZED",
    "billing_mode": "ENFORCED",
    "attempt_state": "SETTLED",

    "total_cost": 0.001234567891,       // the CUSTOMER CHARGE
    "rated_cost": 0.002,                // what it cost at the frozen catalog
    "authorized_amount": 0.001234567891,// the risk ceiling, never an invoice
    "currency": "USD",
    "pricing_version": "pv-1",
    "settlement_policy_version": "bm-v1",

    "model": "vendor/model",
    "upstream_model": "vendor/model-upstream",
    "provider_name": "openai",          // the analytics label
    "serving_provider": "openai-fallback",
    "provider_request_id": "req_upstream_1",
    "streamed": true,

    "native_tokens_prompt": 100,
    "native_tokens_completion": 50,
    "native_tokens_cache_read": 3,
    "native_tokens_cache_write": 4,
    "native_tokens_total": 150,

    "created_at": "…",
    "provider_first_contact_at": "…",
    "settled_at": "…",
    "latency_ms": 1500
  }
}
```

Field names follow OpenRouter's `/api/v1/generation` **where the meaning is the
same**, and diverge visibly where it is not:

| | |
|---|---|
| same meaning, same name | `id` · `model` · `streamed` · `total_cost` · `native_tokens_*` · `provider_name` |
| different meaning, our own name | `latency_ms` |
| no counterpart upstream | `billing_status` · `resolution` · `rated_cost` · `authorized_amount` · `serving_provider` · `client_request_id` |

`latency_ms` is **provider-first-contact to settlement**. It is *not*
OpenRouter's `latency`, which is time to first token: this build records no
first-token timestamp anywhere, and reporting a different span under the familiar
name would be a plausible wrong number. It is absent whenever either end is
missing.

`serving_provider` is the provider whose evidence justified the settlement, which
after a fallback is **not** the one admission started with — it is the AZ-29
breaker's key component, so it is published separately from the analytics label.

The list endpoint answers `{"data": [...], "has_more": bool}`. An empty result is
a successful `200` with `[]`, never `null` and never a `404`: "no generation
carried that correlation value" is a definite answer to a search.

### Limits

- **`corrected` is not emitted.** AT-38 forbids revising a resolution, and a correction is a **new linked effect on the billing side** (AT-37d, ADR-0003 LG-18) that core holds no record of. The vocabulary is closed so that adding the value is a visible change.
- **The correlation search sees only billing attempts.** `client_request_id` lives on `billing_attempts`, and a fully `DISABLED` deployment creates none, so `GET /v1/generations` returns an empty list there. `SHADOW` organizations do get attempt rows.

---

## 5. Balance, history and the acting organization

- `GET /v1/billing/credits` publishes the balance fields, `activation_state`, the freeze state, `currency` and `purchase`: the active fee schedule's bounds (minimum and maximum principal in major and minor units, the minimum fee, the minor-unit scale, the rounding mode, and the rate as the exact rational `fee_rate_numerator` / `fee_rate_denominator`). `purchase` is **omitted** when no schedule covers the currency, and the web app then refuses to quote rather than falling back to its own numbers.
- `GET /v1/billing/deposits` is the purchase history: scoped to the verified subject, keyset-paginated on `(created_at, deposit_id)`, with the same row as the single read. A failed read (403/503) must never render as "no purchases".
- **The acting organization is asserted.** The gateway sets `X-Tokevo-Organization-Id` on authenticated `/v1/billing/*` and core responses, `/v1/generation` included, from the same value it mints into the delegation JWT, strips it on ingress and from every upstream response, and lists it in `Access-Control-Expose-Headers`. On the billing pages the web app fails **closed** when it disagrees with the active organization and **soft** when it is absent; generation evidence fails closed on both. Soft, because a gateway may legitimately not send it (see the [activation runbook §4](billing-activation-runbook.md#4-funding-ui-live)).
- **The checkout origin is configuration.** The web app refuses to navigate to a checkout URL whose origin is not in `TOKEVO_CHECKOUT_ORIGINS` ([billing.md §2.10](billing.md#210-web-build-time)).

---

## 6. Buying credit

Billing & credits in the customer app names the active organization and shows its available prepaid credit. Usage cost in analytics is a separate request-reporting figure; budgets do not purchase or move credit.

1. Enter the credit amount and choose a saved card or a new card.
2. Review the server-calculated credit, processing fee, tax and total payment, with the organization that receives the credit.
3. Confirm the saved-card payment, enter a new card, or continue to hosted checkout, according to the deployment's payment surface.
4. The return page reads the authoritative purchase and then refreshes credit. Pending payments are checked every five seconds for up to two minutes, with a manual **Refresh payment status** afterward. Parked purchases stop automatic polling and show their support recovery state.

Changing the amount, card selection, save-card preference or organization requires another review. Reviews and card-entry state are scoped to the billing store's organization and identity generation, so a late quote cannot populate another context.

Tokevo receipts are downloaded through an authenticated, organization-checked request and saved as self-contained HTML; no session token is placed in a receipt URL. Provider receipt links keep their separate external destination.

### Quote and review contract

`GET /v1/billing/deposit-quote?amount=25&currency=USD` requires `org.billing.view`. It creates no deposit or provider object. It returns `quote` (exact decimal strings and minor units), `review_id`, `replayed`, and `deposit_id` when recovering an existing purchase. The payer comes from verified delegation claims; there is no caller-selected payer parameter.

- An optional `client_operation_key` reads the original immutable quote for that organization's operation before consulting today's fee schedule, so a lost creation response can be recovered without repricing. A different principal amount or currency for that operation is a purchase-key conflict.
- `POST /v1/billing/deposits` accepts an optional `reviewed_quote_id`; the customer app sends the reviewed value. It binds the payer, fee schedule, currency and exact economic terms, excluding quote time. It is an optimistic comparison, not an authentication token.
- On a new purchase claim, a mismatch returns HTTP 422 `reviewed_quote_changed` before commit or any provider call; the transaction rolls back both the deposit and the claim. An existing operation keeps the original idempotency and replay path and the immutable provider request body.
- Omitting the field is allowed (existing API clients and unattended auto top-up do). The backend's authorization applies either way.

Deploy the billing service and the customer app together for quote review. Browser checks: [customer QA setup](../../qa/CUSTOMER_UX.md).
