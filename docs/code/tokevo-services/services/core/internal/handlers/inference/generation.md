# tokevo-services/services/core/internal/handlers/inference/generation

## dto.go

The wire shape (OpenRouter parity)

Field names follow OpenRouter's `/api/v1/generation` WHERE THE MEANING IS THE SAME, and diverge — visibly — where it is not. Borrowing a name for a different quantity is the worst of both worlds: a client that trusted the familiar name reads the wrong number and never finds out.

```text
same meaning, same name:   id · model · streamed · total_cost ·
                           native_tokens_prompt · native_tokens_completion ·
                           provider_name
different meaning, our own name: latency_ms (see the field note)
no counterpart upstream:   billing_status · resolution · rated_cost ·
                           authorized_amount · serving_provider ·
                           client_request_id
```

Every money field is an exact JSON number, for the reason usagecost documents: a `numeric(24,12)` charge marshalled through float64 is a rounded charge, and this is the surface a customer reconciles a balance against.

### `amount`

amount renders an optional money field through the same exact-digits path the inference response uses, so the two surfaces cannot disagree about a charge.

## handler.go

Package generation serves generation lookups:

```text
GET /v1/generation?id=<execution_id>          one generation
GET /v1/generations?client_request_id=<value>  the correlation search
```

\# Two paths rather than one polymorphic one

A0 EX-5 makes `client_request_id` a caller-supplied, NON-UNIQUE correlation value, so its search must answer a LIST — including a list of length one, and including an empty one. Serving both from a single path would mean `data` is an object for one query parameter and an array for another, which no typed client can model and which invites exactly the mistake the non-uniqueness rule exists to prevent: treating the first hit as "the" generation.

So the singular path takes only the canonical id, and the plural path takes only the correlation value. Neither can be asked the other's question.

### `Handler`

Handler serves the generation reads.

It once carried a SubjectResolver port that translated the caller's numeric organization onto a billing subject. That translation was the org-id fallback scopeOf deleted (BS-3/PB-8): the readable subject is the SIGNED claim and nothing else. The port survived one release to decorate the transition warning with the subject the fallback would have published; that release has shipped, and a dependency whose only output is a log field is a dependency the wiring has to explain forever. The warning stays; the field is gone.

### `NewHandler`

NewHandler wires the handler.

### `Handler.GetGeneration`

- `responses.HandleNewError(c, platformerrors.ErrorTypeValidation,`: A malformed id is a CLIENT error and is answered as one, before any query runs. Answering 404 would be defensible for a well-formed id nobody owns, but "this is not a uuid" is a different fact and telling a caller their syntax is fine when it is not costs them the debugging session.
- `responses.HandleNewError(c, platformerrors.ErrorTypeNotFound,`: 404, NOT 403, for a generation that belongs to another organization.

  The scope is in the query's WHERE clause, so this handler cannot tell "no such generation" from "somebody else's generation" — and that is the point rather than a limitation. A 403 would confirm the existence of a foreign execution id to anybody who could guess one, turning the endpoint into an oracle over other orgs' traffic. It also matches this repository's existing convention ("not found or access denied").

### `Handler.ListGenerations`

- `if parsed > billinggeneration.MaxListLimit {`: CLAMPED, not refused. A caller asking for more than the page cap has made a reasonable request that this endpoint answers partially; refusing it would turn a page-size preference into an error they cannot act on.
- `data := make([]generationDTO, 0, len(gens))`: An EMPTY ARRAY, never null, and never a 404. "No generation carried that correlation value" is a definite, successful answer to a search; a 404 would say the search itself does not exist.

### `Handler.scopeOf`

scopeOf resolves the caller's identity into both spellings the storage halves use, and writes the refusal itself when it cannot.

THE SUBJECT HALF COMES FROM THE SIGNED `tokevo.billing.subject_id` CLAIM, not from translating the numeric organization claim, and the two are not interchangeable (BS-3/PB-8).

This is the READ side of the same defect the credit gate carried on the spend side. Auth emits an EMPTY subject — never an empty organization id — when the caller is no longer an admissible payer for their active org (the admissibility subquery in `sessionIdentityColumns` requires a live ACTIVE membership). A user removed from the org they were last active in keeps `users.active_organization_id`, so translating that id here handed them the org's per-request CHARGES — the attempt-row half — for every generation it ever billed. Reading the claim instead means an unbound caller matches no attempt row at all: `Get` falls through to the usage half, whose `NOT EXISTS (billing_attempts …)` clause excludes every billed generation, and `ListByClientRequestID` answers an empty list because the attempt table is the only place `client_request_id` lives.

The NUMERIC id deliberately stays as the tenancy filter for the unbilled half. That half is `token_usage`, which is attributed by numeric org throughout the service; changing its tenancy model is a different question from who pays, and answering it here would make every generation on a billing-DISABLED deployment invisible to the customer who produced it.

- `responses.HandleNewError(c, platformerrors.ErrorTypeForbidden,`: A principal with no organization owns no generations. It is a 403 rather than a 404 because the caller's own identity is the problem and telling them so is not an oracle over anybody else's data — the same distinction the usage surface already draws.

### `Handler.warnPayerClaimAbsent`

warnPayerClaimAbsent is the one-release transition warning for a caller whose signed payer claim is absent while a numeric organization is present — exactly the case the deleted fallback used to answer with that organization's charges.

It is a WARN rather than a refusal because the answer is now CORRECT: such a caller sees no billed generations, which is the same thing they see for any other organization's traffic. The log exists so an operator can tell that population apart from "this customer has no generations" while the rollout finishes.

- `log.Warn().`: The numeric organization is the whole of what this warning can name: core no longer translates it to a billing subject anywhere on the read path, so the subject the deleted fallback would have published is not computed even for the log. An operator sizing the affected population has the org id and the spend-side twin of this event in creditgate.

## route.go

### `Route`

Route mounts the generation surface.

### `NewRoute`

NewRoute wires the route.

### `Route.RegisterRouter`

RegisterRouter registers the two reads on the /v1 group.

AuthzAuthOnly at ORG scope, deliberately, and NOT `org.billing.view`:

- PARITY REQUIRES THE INFERENCE CREDENTIAL TO WORK. OpenRouter's `/v1/generation` is called with the same key that made the generation, and that is the whole ergonomics of the surface — a client reads `execution_id` off the response it just received and looks it up. An API key's delegation does not generally carry `org.billing.view`, so gating on it would make the endpoint unreachable from the only credential that has a reason to call it.
- IT DISCLOSES NOTHING NEW. The charge for a generation is already in the `usage.cost` of the response that same credential just received (AT-30); this endpoint is the durable, correctable copy of that one figure, scoped to the caller's own organization. It exposes no wallet balance, no other generation, and no org-wide aggregate — those live on `/v1/billing/credits`, which IS `org.billing.view`.

Org isolation is enforced in the repository's WHERE clause, so a foreign execution id is indistinguishable from a missing one and answers 404.

- `reg.Register(http.MethodGet, "/generations", policy, r.handler.ListGenerations, mw)`: PLURAL, and a different path: the correlation value is non-unique (A0 EX-5), so its answer is a list and must not share a shape with the singular read.
