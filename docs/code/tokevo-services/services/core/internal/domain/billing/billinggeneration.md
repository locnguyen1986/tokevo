# tokevo-services/services/core/internal/domain/billing/billinggeneration

## generation.go

Package billinggeneration is the read side of a generation: the attempt, its settlement and its usage row, joined into the one answer behind `GET /v1/generation?id=<execution_id>`.

\# Why a read model of its own

The three tables it joins are each owned by a writer with a very different job — billingattempt runs a state machine, billingsettle commits money, tokenusage feeds analytics rollups — and none of their repositories has a method shaped like this question. Adding one to `billingattempt.Repository` would put a customer-facing query on the interface the coordinator, the reaper and the fenced finalizer all depend on; that interface is money-critical and every method on it is a thing a mock has to implement correctly.

So this is a separate, READ-ONLY port with no writes at all, and the rule that makes it safe to add is that it can only ever answer questions.

\# What it will not do

- IT NEVER RESOLVES A GENERATION ACROSS SUBJECTS. Every query takes the caller's billing subject and filters on it in SQL. A foreign execution id produces no row, which the handler answers 404 — the repository's own convention for "not found or not yours", and the reason this package exposes no unscoped Get for a handler to reach for by mistake.
- IT NEVER PRETENDS `client_request_id` IS UNIQUE. A0 EX-5 makes it a caller-supplied, non-unique correlation value, so the search over it returns a LIST — even of length one — and no single-object endpoint takes it.

StatusCorrected is deliberately absent.

Plan §4.6 lists "pending/final/corrected", and core cannot honestly emit the third: AT-38 forbids revising a resolution, and a correction is a NEW linked effect on the BILLING side (AT-37d, ADR-0003 LG-18) which core holds no record of. Emitting "corrected" would mean deriving it from a table that does not exist here. When the billing service's late-evidence corrections are mirrored back into core, this is the value that carries them — and the vocabulary is closed precisely so adding it is a visible change rather than a silent one.

### `Status`

Status is the billing state of a generation, in the closed vocabulary the inference response's `usage.cost_details.billing_status` already uses.

One vocabulary across both surfaces, because a client that learned the words from the streaming frame reads them the same way here.

### `StatusFinal`

StatusFinal means a settlement resolved this attempt: the charge below is what the customer was debited and it will not change. AT-38 makes the resolution immutable, which is what makes "final" honest rather than optimistic.

### `StatusPending`

StatusPending means the attempt is billable and unresolved — in flight, or waiting on the fenced finalizer. The charge is UNKNOWN, not zero.

### `StatusNotBilled`

StatusNotBilled means this generation is never debited: a SHADOW or FREE_STATUS_APPROVED admission (AT-4 forbids converting either into a charge by any later process), or a request served with billing switched off.

### `StatusCancelled`

StatusCancelled means the attempt reached CANCELLED — which AT-8 makes a STRUCTURAL claim that no provider was ever contacted, not merely a claim that nothing was charged. There is no generation to report usage for.

### `TokenCounts`

TokenCounts are the provider-native counts recorded for the generation.

They are the counts the USAGE ROW holds, not the ones the ceiling was computed from: the ceiling is an estimate made before the request ran, and reporting it here would answer "how much did you think this might be" to a caller asking "what happened".

### `Money`

Money is the four tagged meanings of AT-27, kept apart on the way out for the same reason they are kept apart in storage.

CustomerCharge is a POINTER because "no charge has been decided" and "the charge is zero" are different answers, and a non-pointer zero renders the second when the first is true. RatedActual is a pointer for the AT-28l reason: a rated figure may genuinely not exist.

### `Money.CustomerCharge`

CustomerCharge is what the customer was debited (AT-30). Nil until a settlement decided it.

### `Money.RatedActual`

RatedActual is what the observed usage costs at the frozen pricing version. On a capped capture it is LARGER than the charge, which is why it travels under its own name and never as `cost`.

### `Money.AuthorizedAmount`

AuthorizedAmount is the risk CEILING that bounded the request. Never an invoice and never a default charge (AT-27); it is published because a customer whose request was refused for exceeding it deserves to see it.

### `Generation`

Generation is one answer.

### `Generation.Status`

Status is the billing state; Resolution is the settlement's own word for what it decided (CAPTURE / RELEASE / SHADOW_OBSERVATION), empty when none exists. Both, because the first is what a UI switches on and the second is what a support engineer needs when the first is surprising.

### `Generation.AdmissionKind`

AdmissionKind, BillingMode and AttemptState are the facts Status is derived from. They are published rather than collapsed for the same reason: a derived status that surprises somebody has to be explainable.

### `Generation.Model`

Model is the public model id the caller asked for; RoutingTarget is the upstream model actually executed, which differs whenever routing resolved a different provider model or a fallback fired.

### `Generation.Provider`

Provider is the analytics label on the usage row. ServingProvider is the provider whose evidence justified the settlement — the AZ-29 breaker's key component — which after a fallback is NOT the one admission started with.

### `Generation.CreatedAt`

The latency fields that EXIST. Core records three timestamps on the money path and one on the usage row, and no others: there is no first-token timestamp anywhere in this build, so no time-to-first-token is reported rather than a plausible number derived from the wrong pair of clocks.

### `Generation.LatencyMs`

LatencyMs is provider-first-contact to settlement, in milliseconds — the span the platform can actually attribute to the generation. Nil whenever either end is missing.

### `Repository`

Repository is the read-only port. Every method is subject-scoped; see the package note for why there is no unscoped variant.

### `Repository.Get`

Get answers one generation for one subject, or (nil, nil) when the subject has no such generation — which includes the case where somebody else does.

### `Repository.ListByClientRequestID`

ListByClientRequestID answers every generation the subject correlated under one caller-supplied id, newest first.

### `Scope`

Scope is the caller's identity, in both spellings the two storage halves use.

BOTH ARE REQUIRED, and the reason is that a generation can exist in two shapes. A billed or shadowed request has a `billing_attempts` row keyed by the A0 BS-1 subject string. A request served with billing switched off has NO attempt row at all — only a `token_usage` row, attributed by the numeric organization id. Scoping the second by the subject string would make every generation on a DISABLED deployment invisible to the customer who produced it.

### `Scope.BillingSubjectID`

BillingSubjectID is the A0 BS-1 subject (`org_<16 hex>`). Empty when the caller's organization has no billing subject yet (A0 PP-2 provisioning), in which case only the usage-row half can match.

### `Scope.OrganizationID`

OrganizationID is the numeric core organization id. Zero for an unbound principal, which owns no generations.

### `Scope.Valid`

Valid reports whether the scope can match anything at all.

### `DefaultListLimit`

DefaultListLimit bounds the correlation search.

A client id is a caller-chosen string and nothing stops a caller reusing one for every request they ever make, so an unbounded list is an unbounded response. Newest-first plus a cap answers the question the field exists for — "which generations did my retry loop produce" — without letting one bad correlation value read a whole org's history in one request.

### `MaxListLimit`

MaxListLimit is the ceiling a caller may raise the page to.

## status.go

### `DeriveStatus`

DeriveStatus is the one place a generation's billing state is decided.

It is a pure function on the three facts that decide it, so the repository, the handler and any future reader cannot disagree — and so the rule is readable in one screen instead of spread across a SQL CASE expression.

The order of the branches is the argument:

1. NO ATTEMPT AT ALL means billing never admitted this request — the mode is DISABLED process-wide, or the org is not enrolled. It is not billed, and no later process will make it so.
2. CANCELLED is checked BEFORE the resolution, because AT-8 makes it a STRUCTURAL claim that no provider was ever contacted. Reporting it as "not billed" would be true but would lose the distinction that matters: there is no generation here to report usage for.
3. ADMISSION KIND decides billability before any settlement exists (AT-1 makes it orthogonal to lifecycle and AT-2 makes it immutable), so a SHADOW or FREE_STATUS_APPROVED attempt answers `not_billed` whether or not its observation has been written. The answer cannot change, and making a caller poll for a zero we already know is a pointless round trip.
4. Only then does the resolution decide between `final` and `pending`. A CAPTURE and a RELEASE are both FINAL — a release is a decided charge of zero, which is a different sentence from "this is not billable".
