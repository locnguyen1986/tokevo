# tokevo-services/services/core/internal/responses/usagecost

## usagecost.go

Package usagecost carries the ONE public money figure an inference response is allowed to show, in the shape every dialect renders it.

ADR-0002 AT-30: "Public `usage.cost` = `customer_charge`, in every dialect, including the final SSE frame." That sentence is the whole specification, and the two halves people get wrong are both encoded here rather than left to five producers to remember:

1. `cost` IS THE CHARGE, NOT THE COST. `rated_actual` — what the generation cost the platform at the frozen catalog — is a DIFFERENT number, and on a capped capture it is larger. Publishing it as `cost` would show a customer a figure larger than the one they were debited, which is the AT-27 collapse the four tagged money meanings exist to prevent. So the rated figure is reachable from here only through [Cost.RatedEstimate], only on a request that will NEVER be debited, and only under a differently named member.
2. ABSENCE IS A STATE. A settlement that has not resolved yet has no charge, and rendering `"cost": 0` for it tells the customer they were charged nothing — which becomes false the moment the finalizer settles the attempt. An undecided charge therefore OMITS `cost` and says `pending`, and the caller reads `GET /v1/generation` once it is final.

\# Why the amount is a json.Number and not a float64

The customer charge is `numeric(24,12)` all the way down; `decimal.Decimal` is what every layer above the database holds it in. Marshalling through float64 would round it — silently, and differently on different values — and a money figure a customer can reconcile against their balance must render the digits that were stored.

[encoding/json] writes a [json.Number] verbatim as a JSON \*number\* token, so this gives wire parity (every OpenRouter-compatible client parses `usage.cost` as a number) AND exact digits, with no float64 anywhere in the path. What a given client's decoder then does with those digits is the client's choice; ours is not to have thrown them away first.

The single hazard is that an INVALID json.Number is a marshal ERROR rather than a bad value — it would fail the whole response — so [Amount] validates before it returns one, and returns "unset" rather than a number it cannot prove is renderable. A response that lost its cost field is a bad response; a response that failed to serialize is a 500 for a generation that already happened.

### `Status`

Status is the billing state of the generation the usage object describes.

It is a CLOSED vocabulary shared with `GET /v1/generation`, so a client that learned the words from one surface reads them the same way on the other.

### `StatusFinal`

StatusFinal means a settlement resolved this attempt and the charge below is what the customer was debited. It is the only status under which `cost` is the answer to "what did this cost me".

### `StatusPending`

StatusPending means the attempt is billable and no resolution exists yet — the synchronous settlement failed, or another worker holds the fence and has not recorded its answer. The charge is UNKNOWN, not zero, so no `cost` is rendered and the caller reads `GET /v1/generation` for the final figure.

### `StatusNotBilled`

StatusNotBilled means this generation is never debited, at all, ever: a SHADOW or FREE_STATUS_APPROVED attempt (AT-4 forbids converting either into a charge by any later process), or a deployment/org where billing admits nothing. `cost` is 0 because 0 is the true charge, and the rated figure travels separately as `estimated_cost` so the two are never confused.

### `Cost`

Cost is the set of members a dialect merges into its `usage` object.

It is EMBEDDED into each dialect's own usage struct rather than nested under a key of its own, because AT-30 names the member `usage.cost` and a nested object would not be that. The dialects whose usage type is vendored (OpenAI's) shadow the vendored field with a local struct that embeds both.

### `Cost.Cost`

Cost is the customer charge. Empty — and therefore omitted — when no charge has been decided; see [StatusPending].

### `Cost.Details`

Details is the interpretation. It is a pointer so a response built before this PR's fields existed, or by a code path with nothing to say, renders byte-identically to how it did.

### `Details`

Details says how to read the number — or how to read its absence.

### `Details.BillingStatus`

BillingStatus is the [Status] vocabulary.

### `Details.Currency`

Currency is the charge's unit. A money value without one is not a money value; core fails an admission closed for exactly this reason (see the internal status contract), so it is not going to publish an amount without it either.

### `Details.EstimatedCost`

EstimatedCost is the RATED figure — what this generation costs at the pricing version it was dispatched on. It appears ONLY under [StatusNotBilled], and the naming is the point: on a billable request the rated figure and the charge diverge (AT-28d caps the charge at the authorized ceiling), and publishing the larger of the two next to a charge invites exactly the confusion AT-27 forbids.

Under `not_billed` there is no charge to confuse it with, and the number answers the one question an org running in SHADOW actually has: what would this have cost.

### `Final`

Final builds the members for a settled, billable generation.

### `Pending`

Pending builds the members for a billable generation whose charge is not decided yet. No amount is rendered — see the package note.

### `NotBilled`

NotBilled builds the members for a generation that will never be debited.

`rated` is the counterfactual: what the usage costs at the catalog the request was dispatched on. A zero-and-unknown rated figure renders no estimate rather than a fabricated zero, because "we never priced it" and "it priced to nothing" are different answers and only one of them is worth showing.

- `Cost: Amount(decimal.Zero),`: The charge is REALLY zero here, and saying so is the honest answer to "what was I charged" — AT-4 makes it permanent.

### `Cost.Members`

Members renders the cost as the JSON members a dialect merges into a `usage` object it did not construct.

The two SSE paths that forward a provider's own bytes — OpenAI's final usage chunk and Anthropic's `message_delta` — need this rather than a struct: their usage object carries whatever members that provider version sends, and round-tripping it through a local type would silently drop the ones this build has not learned. Merging keys into the decoded object adds without removing.

Returns nil when there is nothing to say, so a caller can tell "no cost" from "a cost of zero" without inspecting the map.

### `Cost.MergeInto`

MergeInto adds the cost members to a decoded `usage` object and reports whether it changed anything.

### `Amount`

Amount renders one decimal as an exact JSON number, or as "unset" when it cannot prove the rendering is valid.

See the package note for why an unrenderable amount is dropped rather than passed to the encoder: an invalid [json.Number] fails the WHOLE response.

### `validNumber`

validNumber is the JSON grammar's number production, checked against exactly what [decimal.Decimal.String] can emit: an optional sign, digits, and at most one fractional part. It deliberately does NOT accept an exponent — String() does not produce one, and accepting a form we never emit would only widen what a future change could smuggle past this guard.

### `normalizeCurrency`

normalizeCurrency defaults the unit the whole stack denominates in.

An empty currency reaching here means a settlement that recorded none, which the database does not permit (`currency char(3) NOT NULL DEFAULT 'USD'`), so the default is a rendering convenience rather than a money decision.
