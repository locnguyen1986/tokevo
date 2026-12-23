# tokevo-services/services/core/internal/domain/billing/billingsettle

## commit.go

### `Settler.commit`

commit is the AT-17 transaction. Every write below is in it, and the ORDER is the design.

1. THE FENCED TRANSITION FIRST, RAISING THE TOKEN. AT-19a guards the whole commit on `settlement_fence_token = :held`, and putting the guarded write first means a fenced-out worker aborts before it has written anything — so "a worker not holding the current fence produces NO envelope" is structural rather than a property of what happens to be rolled back. That is what makes ADR-0001 §11 row 32 unreachable rather than merely detected. The token is RAISED in the same statement because AT-19 requires a positive one on every envelope, and a separate ClaimFence call would be two statements with a window between them plus a lease the caller discards microseconds later.
2. THE RESOLUTION SECOND, and its execution_id primary key is what makes AT-18/AT-35's "exactly one" impossible to violate rather than unlikely. A duplicate here is a race that lost, not a broken database, so it surfaces as ErrAlreadySettled and the caller answers with the stored result.
3. THE USAGE ROW AND THE LIMIT FINALIZE, in that order, because the finalize is the one that consumes a customer's window: a quota charged for a settlement whose usage row then failed to write would be a window spent on nothing. Both join the ambient transaction, so neither survives a rollback of the other.
4. THE ENVELOPE OR THE OBSERVATION, never both. A billable attempt gets an outbox row; a shadow one gets an observation row and no path to the authorization surface at all (AT-22, AT-I10).
5. THE BREAKER TRIP LAST, and INSIDE the transaction. AZ-29a makes the trip a returned obligation rather than a predicate somebody may consult, because a dropped trip leaves a mispriced route bleeding — and a trip issued after the commit is a trip a crash can drop. In the transaction it commits with the settlement that owed it, or not at all.

- `newToken := held + 1`: THE TOKEN THE ENVELOPE WILL CARRY. It must be the RAISED value, not `held`: the reconciler cross-checks attempt, resolution and envelope for one token (AT-25), and — the sharper reason — a later finalizer claiming `held + 1` would present the SAME token to billing, so AZ-22's fence precedence could not tell the two writers apart.
- `outcome, err := s.deps.Attempts.Apply(ctx, billingattempt.Transition{`: 1. SETTLED, fenced, token raised.

  The From set is exactly the states ADR-0002 §2 gives a SETTLED edge: PROVIDER_ACCEPTED (AT-17, the live handler), SETTLING (AT-24, a finalizer that claimed the fence) and UNCERTAIN (AT-34, a finalizer resolving a stranded attempt). DISPATCHING is deliberately absent: AT-8 gives it no settlement edge, because a failure there cannot distinguish "no byte left" from "served then reset", so it strands and the finalizer decides.
- `ClearCompensation: true,`: The reaper's bookkeeping is no longer relevant to a terminal attempt, and leaving a due compensation_next_at on a SETTLED row would keep it in the sweep's sight forever.
- `return SettleResult{}, ErrAlreadySettled`: Already SETTLED. The resolution that goes with it is the answer (AT-38), and it is read outside this transaction because this one is about to be rolled back.
- `OperationEpoch: req.Now,`: AZ-17's epoch is "when core CREATED the operation", and the operation here is the CAPTURE or RELEASE — which core creates now. It is deliberately NOT the attempt's creation instant: billing evaluates its replay horizon against this field, so an UNCERTAIN attempt legitimately finalized after the 30-day horizon would arrive as 410 outside_replay_horizon and strand permanently.
- `OccurredAt: req.Now,`: AT-19c/AT-19a: the sender's own timestamp, stored so the envelope that is redelivered is the one that was sent rather than one re-derived at receipt. It equals the epoch because for a resolution the two are the same instant — the envelope is stored at creation and never re-derived.
- `res.ChargeEventID = nil`: AT-3/AT-I10: a shadow observation has NO charge event, and the table CHECK makes the two facts one. Clearing it here rather than trusting the attempt means a mis-stamped attempt cannot smuggle a money key onto something that must never be debited.
- `usage := req.Usage`: 3. The usage row, then the limit finalize.

  `usage.cost` IS THE CUSTOMER CHARGE (AT-30) and nothing else. It is set here rather than taken from the caller because the caller's own figure is the analytics ESTIMATE the pre-billing code recorded, and leaving it in place would put a guess in the column an invoice is read from. The execution id is likewise the ATTEMPT's, so a caller cannot attribute a charge to another generation (A0 EX-3).
- `if req.Observed.RatedActualKnown {`: THE TOKEN FIGURES FOLLOW THE EVIDENCE, NOT THE OTHER WAY ROUND. When the provider's report was rated, the row carries the RATED figures — the disjoint prompt/cache split the money was computed from — so the customer's row and the customer's charge describe the same breakdown. When there is NO rated figure (the report was absent, or the producer refused an inconsistent one under AT-28l), Observed holds zeros that mean "nothing was rated", not "nothing was said": the producers deliberately keep the raw figures on the analytics event so the anomaly stays recorded, and this used to overwrite them with those zeros. The row keeps what the provider said. The money is untouched either way — `usage.cost` is still the charge and a refused report still charges nothing.
- `out := SettleResult{Resolution: res, Obligations: plan.obligations}`: 4. The envelope, or the observation.
- `return SettleResult{}, ErrAlreadySettled`: AT-I11 permits one envelope per attempt, so this is a writer that lost. It is reported as already-settled because that is what it means: the winner committed a resolution, and this transaction must not add a second envelope for it.
- `return SettleResult{}, fmt.Errorf(`: THE TRIP IS PART OF THE TRANSACTION, so a failure to record it fails the settlement. That is the strict reading of AZ-29a and it is the right one: the alternative is a committed capped capture whose breaker never tripped, which is a mispriced route serving on forever with the evidence of the mispricing already banked. The attempt stays resolvable and the next pass tries again.
- `if plan.kind != billingcontract.ResolutionShadowObservation {`: 5b. THE FAILED INTERACTIONS' OWED TRIPS, as durable WORK rather than as an attempted effect (AT-14 + AZ-29).

  The row commits with the settlement — so a crash cannot lose it — and the finalizer's own loop discharges it with retries. Neither the customer's authorization nor this transaction's success depends on the breaker store being reachable, which is the property both of the earlier shapes lacked: inside the transaction a failing breaker held their credit, and after it a crash dropped the trip silently.

  NOT FOR A SHADOW OBSERVATION, and this is the THIRD place the same rule has had to be written. The contract predicate and `Money`'s conversion fallback were both fixed to exclude it; this call was not, and it reaches the same breaker table by a different route — a FAILED SIBLING interaction. `planShadow` leaves `Money.AuthorizedAmount` at its zero value, so any failed interaction carrying a positive rated cost read as exceeding a zero ceiling and enqueued breaker work that `billingadmission.refuseTrippedBreaker` then uses to refuse real ENFORCED admissions on the route.

  Three copies of one rule is the actual defect here. The exclusion is not a property of any one predicate; it is a property of the RESOLUTION — a settlement with no ceiling cannot be over one — and every path that reaches the breaker has to know it.
- `a.State = billingcontract.AttemptSettled`: The in-memory attempt is advanced so a caller that keeps using it — the finalizer's own loop, a producer that logs afterwards — sees the state that was actually committed rather than the one it read.

### `observationOf`

observationOf builds the AT-4 counterfactual.

- `would := decimal.Zero`: WHAT A PAID ATTEMPT WOULD HAVE BEEN CHARGED. There is no ceiling on a shadow attempt — it never obtained one — so the counterfactual is the rated cost itself, uncapped. That is the honest figure for the shadow soak: capping it against a ceiling that was never computed would understate what enforcement is going to cost, which is the exact question the soak exists to answer.

### `limitTotalFor`

limitTotalFor is the figure the usage-limit reservation is finalized at.

With a RATED report the four figures are disjoint by construction (the producers split OpenAI's cache-inclusive prompt, and Anthropic's classes are disjoint already), so their sum is the tokens consumed. WITHOUT one the four are the provider's raw figures, and the relationship between prompt and cache-read is exactly what a refused report failed to state: under OpenAI's schema the cached tokens are INSIDE the prompt, so adding them again counts them twice, and under Anthropic's they are outside it. A refused report used to finalize at ZERO (Observed's zeros were summed), which let real usage through every limit; summing the raw four would over-count the other way.

So the unrated figure is branched on the SHAPE of the report, and the shape is read from the attempt's route producer because that is the one marker the settlement carries — neither Observed nor UsageRow says which dialect the raw figures were spoken in:

- The Anthropic Messages producers (messages.create, messages.count_tokens) only ever decode Anthropic's schema, whose cache-read class is DISJOINT from input_tokens. Their refusal is a negative or a backwards-running count, never a cache/prompt overlap, so the four raw figures are the four classes consumed and all four count. Excluding cache-read here undercounted a cached Claude Code request by the whole cache — 120k tokens against a limit that recorded 4 — which is the same bypass in the other direction.
- Every other producer either decodes OpenAI's cache-inclusive prompt (chat.completions, responses.create) or, for passthrough.forward, does not say which upstream it spoke to: a refused passthrough report is either an OpenAI `cached_tokens` larger than the prompt it is a subset of — where cache-read IS the contradicted figure — or a negative count in either dialect. Those stay on the headline pair plus the cache-write class, which is disjoint in every dialect that reports it — never zero, never doubled.

### `cacheReadIsDisjointFor`

cacheReadIsDisjointFor reports whether a producer's RAW usage figures already keep cache-read outside the prompt, i.e. whether it speaks Anthropic's schema and nothing else. See limitTotalFor for why passthrough is not on this list.

## envelope.go

### `envelopeRowFor`

envelopeRowFor renders the AT-19 envelope from the resolution that was just committed.

IT IS DERIVED ONCE, HERE, AND NEVER AGAIN. AT-19b makes every successor redeliver the stored bytes: a dispatcher, a redrive and a disaster replay all send this exact payload. Two guarantees depend on it — current attempt state changes after settlement (late evidence arrives, policy versions roll), so a re-derived envelope could silently differ from one already delivered; and ADR-0001 AZ-22a may evaluate fence precedence BEFORE payload equality only because a lower fence arriving at billing proves a fenced-out writer rather than an artefact of re-derivation.

Every amount is rendered with Canonical (StringFixed, not String), because ADR-0001 §6 compares operations as STRINGS and a trimmed trailing zero is a different string from the one billing's numeric(24,12) column produces — which would classify a legitimate redelivery as DIVERGENT and answer 409 with an alert (AZ-13).

- `return billingcharge.Row{}, fmt.Errorf(`: AT-22/AT-I10. Reaching here means a shadow attempt is one line away from the authorization surface, which must be impossible rather than caught.
- `return billingcharge.Row{}, fmt.Errorf(`: AZ-22/AT-19: a fence token is required on CAPTURE/RELEASE, and zero is the never-claimed value. The settle transaction raises the token as part of committing, so reaching this means the raise was dropped — and an envelope carrying zero would make billing's fence precedence compare against a token nobody held.
- `LossAmount:    Canonical(res.Money.LossAmount),`: ALL THREE LOSS AMOUNTS TRAVEL, and the two that do not apply travel as an explicit zero rather than being omitted. AZ-6b/AT-19c make the field set identical for both resolutions, and billing's own decoder refuses an absent amount outright ("an absent amount is not zero"): a nullable field that is sometimes absent and sometimes zero is two shapes wearing one name, and a consumer cannot tell a malformed message from a well-formed one.
- `OpID: uuid.NewString(),`: The op id is minted ONCE and stored, so every delivery of this envelope is byte-identical (AT-I11a). It is outside the compared semantic core (AZ-20d), so a stable value cannot make a redelivery look divergent — and a per-send value would break byte-identity for no protocol gain.
- `if err := row.Validate(); err != nil {`: VALIDATED BEFORE IT IS STORED, not before it is sent. The row is immutable once committed, so a malformed one is a permanent dead-letter — and a dead-lettered resolution is a customer's hold standing until an operator redrives something that will never succeed. Refusing here rolls the settlement back and leaves the attempt resolvable instead.

## evidence.go

### `Finalizer.gather`

gather collects the best evidence available for one attempt.

AT-26: "A finalizer MUST query or cancel the provider BEFORE resolving, and MUST prefer authoritative provider evidence over local inference. Local inference is a fallback, and its use MUST be recorded in `evidence_kind`."

So there are three sources, in that order, and the LAST one is not a source at all:

1. THE PROVIDER, if it can be asked. Authoritative — the provider is the party that will bill us — so its figure is the one a capture may rest on.
2. THE CHILD RECORD, which was committed BEFORE the outbound call (AT-7/AT-13) and may have been annotated with the provider's reported usage afterwards. A rated figure here came from the provider too, so it is authoritative in substance; what makes it a fallback is that it may be STALE — the request may have continued after the annotation — and that is what evidence_kind records.
3. NOTHING. Not an error and not a zero: AT-28l makes "the provider reported zero cost" and "we never obtained a figure" different facts, and the settler's classification turns on which one this is.

\# Why "no provider is queryable" is not a failure

None of core's provider clients exposes a generation lookup — ChatCompletionClient, AnthropicMessagesClient and the image service all take a request and return a response, with no "what did interaction X cost" surface — so in this build the authoritative source answers "not queryable" every time. Modelling that as an error would make every finalizer pass log a failure for behaving correctly, and would bury the passes that failed for a real reason. It answers `queryable: false` and the fallback runs.

The seam exists anyway, and deliberately: it is where a provider that DOES have such a surface gets wired in, and a port added later is a port whose callers were never reviewed against AT-26's ordering.

- `child := servingChild(kids)`: THE SERVING CHILD is the last one, not the first. AT-13 appends a child per provider interaction, so on a fallback the last one is the provider that actually served the request — and AT-39's "multi-provider fallback then success" row charges the SERVING provider only, with the failed provider's cost as platform loss.
- `serving := servingIdentityOf(child)`: THE SERVING IDENTITY COMES OUT OF THIS SAME READ, and that is the point of returning it rather than asking again. An earlier version listed the children a second time to name the provider, so a child appended between the two reads could pair one interaction's evidence with another's provider — and the AZ-29 breaker would then be keyed on a provider that did not produce the figure.

  It carries the PRICING VERSION too. AT-13 gives a fallback child its own, so a settlement rated from the fallback's snapshot and keyed on the parent's version would trip a triple the mispricing has nothing to do with.
- `if f.evidence != nil && child != nil && child.ProviderRequestID != nil && *child.ProviderRequestID != "" {`: 1. The provider itself.

  A child with no PROVIDER REQUEST ID cannot be looked up at all: AT-32 S7 says the id is persisted "as early as possible" precisely because it is the only handle a finalizer has, so its absence means this attempt can only ever fall back to local inference.
- `f.log.Warn().Err(err).`: A queryable provider that could not be reached. It is NOT fatal: the child may still carry a figure, and failing the whole pass would leave the hold standing for a reason the fallback could have resolved.
- `obs.EvidenceKind = billingcontract.EvidenceAuthoritative`: AUTHORITATIVE. The provider told us what it charged.
- `return Observed{`: The provider has a lookup surface and does not recognise the request. That is a POSITIVE statement: it never billed us for it. AT-28l's known-zero case, and it is the one path that legitimately produces a zero-cost capture rather than a release.
- `EvidenceKind:     billingcontract.EvidencePartial,`: PARTIAL, not authoritative, and the distinction is AT-26's fallback being RECORDED. The figure came from the provider, but it was annotated at a point that may not have been the end of the generation — a stream that continued after the annotation is rated short here — so the record says the evidence is partial and the settlement's loss classification gets to reflect that.
- `return Observed{`: 3. Nothing. Explicitly nothing, with the evidence kind saying so, because a

  zero rated figure and no rated figure settle differently (AT-28l).

### `failedInteractions`

failedInteractions collects every child that cost something and did not serve the request.

It is derived from the SAME read that produced the evidence, so a child appended between two reads cannot pair one interaction's cost with another's identity. The serving child is excluded by identity rather than by outcome, because "the one whose cost this settlement charges" is exactly the one that must not be double-counted against a breaker.

- `continue`: No evidenced cost. AT-28l again: not knowing what it cost is not the same as it having cost nothing, and neither one is an overage to trip on.

### `servingIdentity`

servingIdentity is the interaction a settlement is attributed to: who served it and at which prices.

The two travel together because they are ONE fact, and the AZ-29 breaker key is built from both. Splitting them let a caller supply half — which is what happened: the finalizer named the serving provider and silently kept the parent's pricing version, so an abandoned fallback tripped the primary's healthy triple.

### `servingChild`

servingChild returns the provider interaction that actually served the request.

It is the highest child_seq with a non-failed outcome, falling back to the highest child_seq at all. The fallback matters: when EVERY child failed there is no serving provider, and the last one is still the right key for the breaker and the observation — attributing a settlement to the first provider tried would name a provider that may have been perfectly healthy.

\# KNOWN LIMITATION: a failed provider's own cost is not recorded

AT-14 makes the cost of a provider interaction that failed after doing work PLATFORM LOSS. This settlement does not record it: the resolution carries ONE rated figure — the serving child's — and AT-28's equations tie every other money field to it (`loss_amount = rated - charge` on a capped capture, and so on), so there is no field on the ADR-0001 wire that a second interaction's cost could go in. Adding it to `rated_actual` would charge the customer for the failed attempt; adding it to `loss_amount` would break the AT-28 validation the contract enforces.

The consequence, stated so it is not rediscovered: on a failed-primary-then- successful-fallback generation, the primary's evidenced spend is absent from the settlement and from loss accounting, and an overage on the primary alone cannot trip its own breaker. It is bounded — the fallback path is rare and the primary failed, so its consumption is usually the prompt only — and closing it needs a linked per-child loss effect on the BILLING side, which is a B-stack change rather than something this side can invent a field for.

### `intOrZero`

intOrZero reads a nullable token count. A nil is zero rather than an error: the child's counts are annotations, and their absence is what RatedActualKnown already reports.

## finalizer.go

The fenced finalizer (ADR-0002 §5, §8)

It resolves the attempts nothing else will: the ones whose handler died, whose provider call failed after dispatch, or whose previous finalizer crashed holding the fence. Each one is a customer's credit reserved on the billing side until something resolves it, and AT-11 makes an UNCERTAIN row an OPEN ALERT rather than a queue entry — so the finalizer's job is to make the backlog drain, not to make it tidy.

FOUR RULES, each of which is a defect if dropped:

1. IT CLAIMS THE FENCE FIRST, with a strictly higher token (AT-23). The claim is what excludes a live handler and every other finalizer: the settle transaction is guarded on `settlement_fence_token = :held`, so once this worker has raised the token, a handler still holding the old one commits nothing and emits no envelope (AT-19a).
2. IT QUERIES THE PROVIDER WHERE IT CAN, and prefers authoritative evidence over local inference (AT-26). Where it cannot — which is every provider in this build, because none of core's clients exposes a generation lookup — it falls back to the CHILD RECORD committed before the outbound call, and records that it did so in `evidence_kind`. AT-26 requires the fallback to be recorded, not merely permitted.
3. IT RESOLVES EXACTLY ONCE (AT-34), and the enforcement is structural: the resolution table's execution_id primary key. A second finalizer that got past the fence would still fail there.
4. AT THE EVIDENCE WINDOW'S EXPIRY WITH NOTHING, IT RELEASES (AT-36): an audited RELEASE at EXPOSURE_ONLY for the full ceiling, the route flagged, the customer unblocked. It is the one place the platform deliberately eats an unknown rather than hold a customer's credit indefinitely, and the conservative direction is the customer's — nobody is charged for a generation nobody can evidence.

WHAT IT DELIBERATELY WILL NOT DO is settle an attempt whose evidence window is still open and whose evidence it could not obtain. Doing so would turn every transient provider outage into a wave of platform-absorbed releases, which is AT-34's window existing for no reason. Those rows stay UNCERTAIN and keep alarming, which is what AT-11 asks for.

### `FinalizerConfig`

FinalizerConfig holds the sweep knobs.

### `FinalizerConfig.Batch`

Batch bounds one pass so a backlog cannot hold a connection open indefinitely.

### `FinalizerConfig.Lease`

Lease is how long a fence claim is exclusive. It MUST exceed the provider query's own timeout, or the claim expires while the query is in flight and a second finalizer raises the token — at which point the first one's settle matches zero rows and its whole pass was wasted.

### `FinalizerConfig.OwnerID`

OwnerID names this worker in the claims it takes, so a stuck lease can be traced to a process rather than merely observed.

### `Finalizer`

Finalizer resolves abandoned attempts.

### `NewFinalizer`

NewFinalizer wires the sweeper.

### `FinalizeResult`

FinalizeResult reports one pass.

### `FinalizeResult.Backlog`

Backlog is how many attempts are still UNCERTAIN after the pass. AT-11 makes it an open alert rather than a gauge somebody may consult.

### `Finalizer.Sweep`

Sweep claims and resolves one batch.

PER-ATTEMPT FAILURES DO NOT ABORT THE PASS. One attempt whose provider is unreachable must not stop every other attempt's hold from being released, and the failure is durable on the row rather than held in this worker.

### `Finalizer.finalizeOne`

finalizeOne claims the fence, gathers evidence and settles.

- `token := a.SettlementFenceToken + 1`: 1. THE FENCE, FIRST AND STRICTLY HIGHER.

  The token is `current + 1` rather than a timestamp or a random value: AT-23 requires it to strictly exceed the stored one and billing refuses a lower one (AZ-22), so it has to be an ordering the two sides agree on. A worker that cannot name the token it holds cannot carry it in the envelope either (AT-25).
- `out.FencedOut++`: Somebody else holds a live lease. Not a failure: it is what the lease is for, and the other worker is doing the work.
- `var progress *SettleRequest`: A complete live observation takes precedence over partial child evidence. Reuse the original outcome and request dimensions, but the newly claimed fence.
- `observed, serving, failed, source, err := f.gather(ctx, a)`: 2. EVIDENCE. Authoritative first (AT-26), then the child record, then

  nothing.
- `if !observed.RatedActualKnown && progress != nil && (a.StaleAfter == nil || !now.Before(*a.StaleAfter)) {`: What the provider had reported when the handler was lost. It is partial, so it is used only when nothing better was found, and only once the request can no longer be running: a stranded one may still settle with the final report.
- `var outcome Outcome`: 3. THE OUTCOME, derived from what the evidence says rather than from the

  attempt state — the state says how far the machine got.
- `outcome = OutcomeClientDisconnect`: Evidence exists. Whatever interrupted the request, the provider did work and reported it, so the evidenced cost is chargeable (AT-39 rows 3–5). The row used is the disconnect one because that is what an interrupted generation with obtainable usage IS — the finalizer never sees a request that completed cleanly on the handler's own path.
- `outcome = OutcomeEvidenceWindowExpired`: AT-36. The audited discretionary release.
- `out.Deferred++`: The window is still open and there is nothing to rate. Settling now would turn every transient provider outage into a wave of platform-absorbed releases, which is AT-34's window existing for no reason. The row stays UNCERTAIN and keeps alarming (AT-11).
- `ServingProvider:       serving.ProviderKey,`: BOTH HALVES OF THE SERVING IDENTITY, from the one read that produced the evidence. Naming the provider and letting the pricing version fall back to the parent's is what made an abandoned fallback trip the primary's triple.
- `FailedInteractions: failed,`: AT-14's safety half: a provider that failed after doing work still cost the platform money, and if it alone exceeded the hold its own triple is mispriced. See SettleRequest.FailedInteractions.
- `out.FencedOut++`: A higher token took over between the claim and the commit. Abort without retrying under the old token (AT-24).
- `out.Settled++`: Somebody settled it. That is the outcome this pass wanted.
- `f.log.Error().`: AT-36 is AUDITED precisely because it is discretionary. Error level with a stable event name, and it names the amount so the standing exposure is countable rather than merely visible.

### `DiscretionaryReleaseEvent`

DiscretionaryReleaseEvent is the stable log event name an alert rule keys on.

### `Finalizer.recordDeferral`

recordDeferral notes why an attempt was left unsettled.

It writes the reason onto the row rather than only logging it, because the row is what the next operator reads (AT-33's argument applied to the finalizer): a log line says what one pass decided, and the row says what the attempt is waiting for.

An attempt already at UNCERTAIN needs no transition to stay there — ADR-0002 §2 has no self-edge, deliberately, because a machine that permits self-edges cannot tell "no change" from "change refused" — so there is nothing to apply and nothing to record beyond the log line.

### `Finalizer.windowExpired`

windowExpired reports whether AT-34's evidence window has closed.

A NIL window is treated as NOT expired, and the direction is deliberate: the window is written on the DISPATCHING edge, so a nil one on a post-dispatch row should not happen — and if it does, the absence of a deadline is not evidence that time has run out. Treating it as expired would release holds for live requests.

### `uncertainSources`

uncertainSources are the states a deferral may re-assert UNCERTAIN from.

### `usageRowFor`

usageRowFor builds the analytics row for a finalizer-driven settlement.

IT CARRIES NO USER AGENT, NO CLIENT NAME AND NO CONVERSATION. Those are request-scoped facts and the request is long gone; inventing them would put fabricated analytics beside a real charge. What it does carry is what the money half needs — the token counts, and (stamped by the settler) the execution id and the customer charge — because AT-17 makes the usage row part of the settlement and a settlement with no usage row is a charge the customer cannot see.

`Source` is not "proxy": a row written by the finalizer was not observed by a request handler, and an operator looking at an anomaly should be able to tell the two apart without joining to the attempt.

- `UserID:         a.UsageUserID,`: THE ATTRIBUTION COMES FROM THE ATTEMPT, which is the only reason it is stored there (see billingattempt.Attempt). token_usage.user_id, model and provider are NOT NULL with no foreign key, so a row written without them would not be a missing row but a WRONG one — user "0" with an empty model, in a table whose three rollups are maintained by INSERT triggers and cannot be recomputed.

## metrics.go

Settlement outcome telemetry

WHY THIS FILE EXISTS: A DOWNGRADED CAPTURE WAS INVISIBLE.

`plan()` may decide that a policy row said CAPTURE while the evidence supports none, and under AT-39 that is the system saying it COULD NOT PROVE A CHARGE — so it releases the hold and books the ceiling as platform exposure. Every part of that is correct. What was missing is that it left no trace an operator could see: no metric, no log line, a `release_reason` of `no_provider_evidence` buried in a column, and a reconciler that calls the row perfectly consistent — because it IS consistent. The record agrees with itself; it is the WORLD that is wrong.

That is the exact shape of the defect this branch fixed: `SetResult` consumed the response body, so every successful non-streaming completion looked unevidenced and settled as `RELEASE / no_provider_evidence` with the ceiling booked as exposure. The platform charged nothing, forever, and nothing anywhere alerted. It was found by driving a browser against a real stack, which is not a monitoring strategy.

So: a counter whose labels let a DOWNGRADE RATE be alerted on, and a total of what was actually captured so a COLLAPSE IN REVENUE is a series rather than a support ticket.

\# Where the collectors live, and why not in bootstrap

In the domain package that decides the fact, exposed for explicit registration by bootstrap — the arrangement `authsync` and `usagetracking` already use. The settler is called inline from six handlers rather than from a job loop, so there is no per-pass result struct a runtime-side sink could read; and this repo deliberately avoids the global prometheus registerer, so the collectors cannot simply self-register. Declaring them here and registering them from bootstrap/runtime/billing_metrics.go keeps one registry and one exposition endpoint.

\# Cardinality

Every label below is a CLOSED, BUILD-TIME enum, and the bound is asserted by a test rather than asserted in a comment (see maxSettlementSeries):

```text
resolution     3  billingcontract.AllSettlementResolutions()
outcome        7  AllOutcomes()
evidence_kind  4  AllEvidenceKinds() plus the unspecified zero value
downgraded     2
```

Nothing here is derived from a request, a subject, a route, a provider key, a model name or an error string. Those all belong on the log line, which carries them below, and putting any of them on a label is how a metrics backend falls over on a bad deploy.

`outcome` is what makes the downgrade signal usable rather than merely present: FOUR of the seven outcomes are chargeable, so four can downgrade, and only one of them (provider_success) is suspicious when it does. See downgradeIsExpectedFor. An alert on the unscoped downgrade ratio would fire on every cancelled stream.

### `SettlementDowngradedEvent`

SettlementDowngradedEvent is the stable log event name for a capture the evidence could not support.

It exists so `no_provider_evidence` can be alerted on BY RATE rather than found by scanning `billing_settlement_resolutions.release_reason` after somebody notices the revenue is missing.

ONE EVENT NAME AT BOTH LEVELS, so a grep by event finds every downgrade; only the LEVEL varies, by downgradeIsExpectedFor. A log-based rule must key on this field and not on the message text.

### `downgradeIsExpectedFor`

downgradeIsExpectedFor reports whether a chargeable outcome that produced no rated figure is an ORDINARY result rather than a suspicious one.

NOT EVERY DOWNGRADE IS A DEFECT, and treating them alike would have made this whole signal useless. Four of the seven outcomes carry `Chargeable: true`, so four can downgrade — and they do not mean the same thing:

- provider_success — the provider served the WHOLE request and reported nothing. There is no benign story for this at volume: either that provider genuinely never reports usage (rare, and flat per route) or core is failing to READ usage it was sent. It is the exact shape of the defect this branch fixed, and it is the only outcome the anomaly alert keys on.
- client_disconnect — AT-21 settles independently of client delivery, so a cancelled or dropped stream is settled with whatever arrived, and the provider's final usage frame frequently never did. A downgrade here is the policy working: the customer is not charged for output nobody can price. A0's disconnect settlement makes this ROUTINE production traffic.
- provider_error_after_work / safety_kill_after_work — the interaction was cut short on purpose or by failure, and usage is often unavailable for the same reason.

So the three below log at Info and the alert excludes them. This predicate is the single source of that classification; the PromQL in ee/docs/billing-settlement-observability.md mirrors it, and the two have to be changed together.

It is deliberately NOT a metric label. The `outcome` label already separates these series, so an alert can scope itself without the classification being baked into stored data — where a later change of mind would leave old series carrying the old verdict forever.

### `settlementsTotal`

settlementsTotal is one increment per COMMITTED settlement.

`downgraded` is the label that matters and it is the one that could not be reconstructed from anything else: a downgraded release and a genuine release are the same resolution kind, and `release_reason` cannot separate them because a caller-supplied hint wins over `no_provider_evidence` when it has one (see releaseReasonFor). So the fact is carried explicitly.

### `settledChargeUSDTotal`

settledChargeUSDTotal is what customers were actually debited.

IT IS THE OTHER HALF OF THE DOWNGRADE ALERT. A downgrade RATIO can look healthy while the absolute amount collapses (traffic moved to a provider whose usage core cannot read), and a downgrade ratio cannot fire at all when the bug makes every request settle as a well-formed release. A rate of zero on this series while requests are being served is the one signal that catches both.

Denominated in the deployment's single configured currency, which is USD (`billingadmission` stamps one currency on every attempt and refuses a resolution in another). A multi-currency deployment needs a labelled sibling rather than a re-interpretation of this series.

### `chargeWithoutUsageTotal`

chargeWithoutUsageTotal counts committed settlements that DEBITED the customer over a settlement that observed nothing: every token figure zero, no images, no web searches.

A positive charge is only lawful against evidence (AT-39), and evidence is a usage report — so a charge with no usage behind it is either a report whose figures were lost between the producer and the row, or a rating that priced something the settlement did not record. Neither is a customer's fault and neither is visible from the downgrade counter, which only sees charges that were NOT made. Image generation is the lawful exception — it is priced per image and legitimately reports no tokens — which is why Observed carries the image count: without it this series would fire on every picture and be muted within the week.

Labelled by outcome only, so the cardinality stays the closed set of AllOutcomes(); the route, provider and execution id are on the log line.

### `ChargeWithoutUsageEvent`

ChargeWithoutUsageEvent is the stable log event name an alert rule keys on for the detector above.

### `PrometheusCollectors`

PrometheusCollectors returns the settlement collectors for explicit registration by bootstrap.

### `chargeWithoutUsage`

chargeWithoutUsage is the detector's predicate over what the settlement observed: nothing at all, in any unit the catalogs price.

### `maxSettlementSeries`

maxSettlementSeries is the cardinality bound on settlementsTotal.

Stated as arithmetic over the enumerations themselves rather than as a number, so adding a settlement outcome moves it and the test that reads it cannot go quietly stale.

- `(len(billingcontract.AllEvidenceKinds()) + 1) *`: \+1 for the unspecified zero value

### `evidenceLabel`

evidenceLabel renders an evidence kind for a label.

The zero value becomes "unspecified" rather than the empty string: AT-19c makes a CAPTURE state no evidence at all, so the empty value is the COMMON case here, and an empty label value renders as a blank in every dashboard and query language — indistinguishable from a label somebody forgot to set.

### `boolLabel`

boolLabel keeps the two label values spelled one way.

### `Settler.observeCommitted`

observeCommitted records one settlement that HAS COMMITTED.

IT MUST BE CALLED AFTER THE TRANSACTION, NEVER INSIDE IT, and that is the whole design constraint. A counter incremented inside the settle transaction survives a rollback — the counter is process memory and the transaction is not — so a settlement that was refused, fenced out, or lost to ErrAlreadySettled would leave a series claiming money moved that no row anywhere supports. Reconciling a metric against the database then finds a discrepancy that is entirely an artefact of the metric, which is worse than having no metric: it burns the credibility of the one number an operator has.

It is also why the downgrade WARNING is emitted here rather than in `plan()`, where the fact is decided. `plan()` runs before the transaction and runs again on every retry, so logging there would announce a downgrade that never committed, and announce it repeatedly. Once per committed settlement is the honest cadence.

- `if charge := plan.money.CustomerCharge; charge.IsPositive() {`: Guarded against a negative: a Counter panics on one, and a settlement that somehow produced a negative charge is a bug to report rather than a reason to take down the process that is serving traffic. AT-28 refuses it upstream, so this branch is unreachable and named once instead of trusted silently.

  A FLOAT64 COUNTER OF A DECIMAL, AND SO NOT A SOURCE OF TRUTH. Prometheus counters are float64, so each charge is rounded on the way in and the sum accumulates rounding error under volume — millions of sub-cent settlements drift it away from the ledger by a small, unbounded amount. That is fine for what it is for: the §2 "is the platform charging for anything" trend and the revenue-collapse rule, which want a rate and a shape, not a figure. The money is the settlement resolutions and the ledger they were delivered to; reconcile against those, never against this series.
- `if chargeWithoutUsage(req.Observed) {`: THE CHARGE-WITHOUT-USAGE DETECTOR. Money moved against a settlement that observed nothing — not a downgrade (those charge nothing), the opposite: a debit the evidence on hand cannot explain. Post-commit for the same reason as every counter here; and one Warn line per hit, because the route and provider are what an operator needs and they are not labels.
- `expected := downgradeIsExpectedFor(req.Outcome)`: ONCE PER COMMITTED SETTLEMENT, AND THE LEVEL SAYS WHETHER TO CHASE IT.

  Warn, not Error, even for the suspicious case: the downgrade is the correct and conservative resolution of missing evidence, so a provider that legitimately reports nothing would page forever. The RATE is the alert; this line is how an operator finds which route, provider and outcome to look at.

  Info for the outcomes where a missing figure is the expected shape — a client disconnect above all, which A0's disconnect settlement makes routine traffic. This codebase's own rule, stated for the deposit grace window: an alert that fires on the normal case is an alert that gets muted. Warning on every cancelled stream would bury the provider_success downgrades that matter.

## money.go

The four money fields (ADR-0002 §6, AT-27)

Four DISTINCT, TAGGED meanings that must not be collapsed and must not be aggregated together:

```text
rated_actual       what the observed usage costs at pricing_version
customer_charge    what the customer is debited — the ONLY value usage.cost
                   exposes (AT-30)
authorized_amount  the risk CEILING. Never an invoice, never a default charge
loss / exposure    what the platform absorbed, tagged by epistemic status
```

\# Why the equations are not reimplemented here

billingcontract owns them (SettlementMoney.Validate is the executable projection of AT-28, and the schema's CHECK set is the same rules restated where no writer can skip them). Two implementations of a money rule is exactly the drift the projection exists to prevent, and the one that decides money would be whichever writer got there first.

The obstacle is UNITS, not rules. billingcontract.Amount is int64 micro-USD, chosen so the contract's invariant checks are exact integer arithmetic with no decimal dependency; production storage is numeric(24,12), and the figures that reach a settlement really are finer than a micro-dollar — billingceiling prices a token line as `micro_usd_per_1k × tokens / 1000`, which lands on 1e-9 USD routinely. Rounding to micro-USD before validating would make the AT-28d equation `customer_charge = min(rated, ceiling)` fail on values that satisfy it exactly.

\# The resolution: every rule is SCALE-INVARIANT

Read AT-28 as a set of relations and not one of them mentions an absolute amount. They are comparisons between the fields (`charge <= authorized`, `charge = min(rated, authorized)`, `loss_amount = rated - charge`, `estimate <= rated`, `bound = authorized`), sign tests against zero, and exclusivity rules over which field is populated. A set of homogeneous relations holds under a change of units.

So this package converts the four fields to int64 AT THE 1e-12 SCALE — the storage scale, where every value is exactly representable — hands them to the contract, and converts the obligations back. The contract stays the single source of the equations; production stays exact; nothing is rounded before a money decision.

TWO CONSEQUENCES, both handled explicitly below:

- the RANGE narrows, and it narrows GENUINELY rather than nominally. int64 at 1e-12 tops out near $9.22M, while numeric(24,12) storage holds ~$1e12 and the contract's own micro-USD int64 holds ~$9.22e12. An earlier note claimed the three bounds were equivalent; they are not, and the difference is a settlement this adapter refuses that both the database and the normative contract would accept.

```text
It is kept rather than widened because the bound is unreachable in practice
and reaching it would be a different bug: AZ-27 refuses a request whose ceiling
cannot be bounded, admission's per-subject exposure cap defaults to $250, and a
$9.22M ceiling on ONE generation is a mispriced catalog rather than a customer.
The refusal is loud, the attempt stays visible and unsettled, and the operator
sees a figure that should never have been authorized.
```

```text
It is checked and refused rather than wrapped, because a wrapped total is the
one arithmetic failure that makes an invariant checker report "balanced" on a
corrupt record.
```

- the contract's PROBLEM TEXT renders amounts at its documented 1e-6 unit, so a verbatim copy would put a figure a million times too large in front of an operator. It is logged with the scale labelled and never returned on the wire, exactly as the billing service handles the same text.

### `Scale`

Scale is the number of fraction digits every amount here carries. It matches numeric(24,12) storage and the canonical wire scale of ADR-0001 §6.

### `scaleFactor`

scaleFactor is 10^Scale, as a decimal, so the conversion is exact rather than float arithmetic.

### `MaxRepresentable`

MaxRepresentable is the largest amount this package can validate: int64's ceiling at Scale digits, about $9.22M.

IT IS NARROWER THAN BOTH NEIGHBOURS — numeric(24,12) storage holds ~$1e12 and billingcontract's micro-USD int64 holds ~$9.22e12 — so it is this adapter's bound and not the system's. See the package note for why it is kept: a single generation authorized above it is a mispriced catalog, and a loud refusal that leaves the attempt visible is the right answer to one.

### `Money`

Money is the four tagged meanings in production precision.

### `Money.RatedActualKnown`

RatedActualKnown says whether a rated figure EXISTS at all (AT-28l).

It is a separate field because "the provider reported zero cost" and "we never obtained a rated figure" are different facts that both leave RatedActual at zero. Conflating them let a KNOWN-ZERO result be dressed as a positive ESTIMATED loss — claiming the platform lost money on an interaction the provider had said was free.

### `Obligations`

Obligations are the side effects a validated settlement MUST discharge (AT-28e).

They are RETURNED AS DATA rather than exposed as a predicate the caller may or may not consult: a boolean method is an invitation to forget, and the thing being forgotten here is the circuit breaker that stops a mispriced route from bleeding indefinitely.

The two AT-37 correction obligations — ReduceBookedLoss and IssueCustomerCredit — are deliberately ABSENT. A fresh settlement is the baseline a correction is measured against, so it can neither reduce a booked loss nor owe a credit; those arise only from late evidence, which is the billing service's ApplyLateEvidence path. Carrying always-zero fields here would invite a caller to plumb them somewhere.

### `Obligations.TripOverageBreaker`

TripOverageBreaker requires invalidating this (route, provider, pricing_version) triple and failing subsequent ENFORCED admissions closed until reviewed (AZ-29).

Set ONLY for a genuine ceiling overage (AZ-28j). A malformed or misclassified record that stayed under its ceiling must trip nothing: taking a route offline over a formatting error is a self-inflicted outage with no pricing defect behind it.

### `Obligations.RecordRealizedLoss`

RecordRealizedLoss is the evidence-backed amount to book as platform loss. Zero means none.

### `Obligations.AlertPlatformLoss`

AlertPlatformLoss requires a human-visible alert, not just a counter.

### `Obligations.Excess`

Excess is the realized overage (rated − authorized) the breaker is keyed on. It is carried separately from RecordRealizedLoss because the two are different figures on a capped capture: the loss booked is `rated − charge`, and the excess the breaker records is `rated − authorized`. They coincide today because a capped capture charges exactly the ceiling, and writing them as one field would make that coincidence load-bearing.

### `Money.Validate`

Validate checks the AT-28 money record against the contract's own rules and returns the obligations it owes.

The `problem` string is the CONTRACT's diagnostic, and it renders its amounts at billingcontract.Amount's documented 1e-6 unit while these amounts are 1e-12. The caller logs it with the scale labelled (see Settler.settle) and never returns it on the wire — a verbatim copy would show a figure a million times too large. THE OBLIGATIONS COME BACK ON THE FAILURE PATH TOO, and that is not defensiveness. AT-28f is explicit: "a capped capture that fails validation still owes the trip — the mispricing is real whether or not the record was well-formed." The contract's own validator returns the trip alongside its refusal for exactly that reason, and dropping it here would leave a mispriced route serving forever on the strength of a formatting error. The caller discharges a trip carried by a refused record before it returns the refusal.

- `return err.Error(), m.overageObligation(res), false`: Out of representable range, or finer than storage holds. It is a REFUSAL rather than a truncation: this is the one arithmetic failure that would let an invariant checker report "balanced" on a corrupt record.

  THE OVERAGE OBLIGATION STILL TRAVELS WITH IT, and an earlier version dropped it on the argument that a failed conversion establishes nothing about the record. That argument is wrong about this one field. AZ-28j's predicate is `rated > authorized`, which is a COMPARISON — it needs neither field to be representable as an int64, and decimal answers it exactly. So the case the drop covered was the worst one to be silent about: a rated cost so large it overflows the money type is an enormous ceiling overage, and it would have left the mispriced route serving with nothing tripped.
- `if out.TripOverageBreaker {`: The excess is derived here rather than read from the contract, because the contract has no field for it: AZ-29a's obligation is the TRIP, and AZ-28j keys it on `rated > authorized`. Deriving it under the same predicate the contract used means the figure recorded against the breaker cannot disagree with the decision to trip.
- `if rawObligations.ReduceBookedLoss != 0 || rawObligations.IssueCustomerCredit != 0 {`: A settlement does not owe a CORRECTION obligation: ValidateWithObligations sets ReduceBookedLoss and IssueCustomerCredit nowhere, because they come only from DeriveCorrection on the AT-37 late-evidence path. The guard is here so that a contract change which starts producing one is a FAILING settlement rather than an obligation this path silently drops — it has nowhere to discharge either of them.

### `Money.overageObligation`

overageObligation is the AZ-28j predicate answered in DECIMAL, for the records the conversion cannot represent.

It mirrors billingcontract.SettlementMoney.tripsOverageBreaker exactly — `rated > authorized`, with no presence guard, because AT-28l already forces a zero rated figure when none is known — so the two implementations agree on the trip for every record either of them can evaluate.

INCLUDING THE SHADOW EXCLUSION, which is why it takes the resolution. Mirroring the contract predicate is the whole contract of this function, and for a while it mirrored the OLD one: the contract layer stopped shadow observations tripping the breaker and this fallback did not, so the same failure survived on the one path that reaches it. That path is not exotic — `Validate` falls back here whenever `toContract` refuses, which is whenever `RatedActual` is finer than 12 decimals or overflows int64, and `planShadow` feeds a provider-derived rated figure that can legitimately be either while leaving AuthorizedAmount at zero. So a shadow observation with an unrepresentable rated cost still closed the AZ-29 breaker for the whole route/provider/pricing-version.

The two implementations have to move together. They are the same rule written twice, and the second copy is only safe while it is kept identical.

### `Money.toContract`

toContract converts to the projection's type at the 1e-12 scale.

It refuses rather than rounds on two conditions, and both are the same argument: a settlement this function cannot represent exactly is one whose validation would be about different numbers than the ones being stored.

### `toContractAmount`

toContractAmount converts one amount, exactly or not at all.

- `if v.Exponent() < -Scale {`: MORE PRECISION THAN STORAGE HOLDS is a refusal, not a rounding. A value with a 13th fraction digit is one numeric(24,12) will round on the way in, so the figure validated here and the figure stored would differ — and every later comparison against the stored one (billing's AT-20 settlement validation, AT-28d's cap) would be against a number this side never checked.
- `return 0, fmt.Errorf("%s does not scale to an integer at %d digits", v, Scale)`: Unreachable given the exponent check above; kept because the two together are what make the conversion provably exact, and an unreachable guard on a money conversion is cheaper than the alternative.

### `fromContractAmount`

fromContractAmount converts back. It is exact by construction: the value came from arithmetic over integers this package produced at the same scale.

### `Canonical`

Canonical renders an amount for the wire at the canonical scale.

It is StringFixed rather than String, and that is a protocol requirement rather than formatting: ADR-0001 §6 compares operations as STRINGS, and decimal.Decimal.String trims trailing zeros — so a value of 5 would render as "5" while billing, rendering the same amount from its numeric(24,12) column, produces "5.000000000000". Those two strings are unequal, so a legitimate redelivery would be classified DIVERGENT and answered 409 with an alert (AZ-13): a paged incident manufactured by formatting.

## ops.go

Operator repairs

Three verbs, and every one of them writes an AUDIT ROW IN THE SAME TRANSACTION as the change it makes.

AT-36 audits the discretionary release "precisely because it is a discretionary loss", and the same reasoning covers these: a redrive RE-SENDS a money message, a forced dead-letter STOPS one being sent, and a requeue un-stops it. Each is a human deciding something about money that the machine declined to decide, and an unattributed one is a money movement nobody owns — the same objection AZ-29's "until reviewed" makes to an unattributed breaker clear.

The audit is in the transaction rather than logged afterwards because a log line is not a record: a crash between the change and the log leaves a repaired row with no repairer, which is indistinguishable from a machine that did it.

### `ErrRepairInvalid`

The three failure CLASSES a repair can have, so a caller can answer them differently.

They exist because collapsing them is a real operational cost: a database outage answered as "your request conflicts with the state" tells an operator to stop trying while a money message stays parked, and an invalid action answered as a server error tells them to retry something the system will never accept. The classes are the CALLER's, not the store's — what the operator asked for, what the state permits, and what went wrong underneath.

ErrRepairInvalid means the COMMAND is malformed: an unknown action, a missing actor or reason, no execution id. Retrying it unchanged is pointless.

### `ErrRepairNotFound`

ErrRepairNotFound means there is no envelope to repair. An attempt with no envelope is a SETTLEMENT problem the reconciler reports as AT-I11, not a delivery one, and the operator's next step is different.

### `ErrRepairConflict`

ErrRepairConflict means the envelope's STATE does not permit this repair: it is already delivered, already parked, not parked, or a dispatcher holds a newer claim. The operator has to look again rather than retry.

### `RepairAction`

RepairAction is the closed set.

### `RepairRedrive`

RepairRedrive puts a dead-lettered envelope back in the queue. It is the only path back from the DLQ, and it is what an operator uses after fixing whatever made billing refuse the message — a peer that was misconfigured, a subject that was not provisioned.

### `RepairDeadLetter`

RepairDeadLetter parks an envelope by hand, before its retry schedule has run out. It exists for the case the dispatcher cannot recognise: an operator who KNOWS the message is wrong and wants it out of the queue while they work out what to do, rather than watching it retry for hours.

It does NOT resolve anything. The hold is still standing on the billing side, the reconciler still counts the row as unresolved, and the reason is recorded so the next person can see it was a decision rather than a failure.

### `RepairRequeueFromDLQ`

RepairRequeueFromDLQ is RepairRedrive's sibling for a row parked by hand. They are separate actions because they answer different questions in an audit — "this failed and we fixed the cause" versus "we parked this and have changed our minds" — and collapsing them would lose which one happened.

### `RepairCommand`

RepairCommand is one audited operator action.

### `RepairCommand.Actor`

Actor is REQUIRED. It is the whole reason the audit row exists: a repair nobody owns is a money movement nobody owns.

### `RepairCommand.Reason`

Reason is REQUIRED, for the same reason. "Redriven" is not a reason.

### `RepairCommand.Validate`

Validate rejects a command the audit could not describe.

### `RepairAudit`

RepairAudit is the append-only record.

### `RepairAudit.BeforeState`

BeforeState is the row as it stood, so the audit answers "what did this change" without a second source.

### `RepairRepository`

RepairRepository is the write side of the operator verbs.

### `RepairRepository.Audit`

Audit appends the record. It MUST run in the caller's ambient transaction, so a repair and its audit commit together or not at all.

### `Ops`

Ops is the operator surface.

### `NewOps`

NewOps wires the operator verbs.

### `Ops.Repair`

Repair applies one audited command.

The audit is written FIRST, inside the transaction, and that order is deliberate: if the change fails, the transaction rolls back and there is no audit row for a repair that did not happen; if the audit fails, the change does not happen either. Writing it second would be the same atomicity with the failure modes reversed, and this way round the audit's own constraints (a non-empty actor, a known action) are checked before anything is touched.

- `return fmt.Errorf(`: A DELIVERED resolution is not repairable, and refusing is the point. Re-sending one would present a second CAPTURE for one settlement; billing answers a redelivery with the stored result, so it is usually harmless — but "usually harmless" is not a licence, and an operator who wants that has an unstated reason worth finding out about.
- `fresh, err := o.outbox.Get(txCtx, cmd.ExecutionID)`: THE SNAPSHOT IS RE-READ INSIDE THE TRANSACTION, and the one above is kept only for the pre-flight refusals.

  The audit's whole claim is "this is what the row looked like immediately before I changed it". Reading it outside the transaction let a concurrent dispatcher pass touch the row in between, so the recorded BeforeState could describe a version that was never the predecessor of this write. The mutation itself stays fenced by the storage layer's conflict check either way — what was wrong was the audit trail, which is the thing an operator reads afterwards to find out what happened.
- `ok, err := o.outbox.DeadLetter(txCtx, cmd.ExecutionID, row.ClaimGeneration,`: The claim generation the row currently carries. A repair that raced a dispatcher mid-send matches zero rows and is reported rather than silently doing nothing.

### `RepairEvent`

RepairEvent is the stable log event name an audit trail keys on.

### `snapshotEnvelope`

snapshotEnvelope renders the fields an operator needs to see "what changed".

Shared so the audit's BeforeState and any future reader cannot drift apart on which fields count as the envelope's state.

## plan.go

plan: from an outcome and its evidence to the money record

### `settlementPlan`

settlementPlan is what the settler decided before it opened a transaction.

It is computed OUTSIDE the transaction on purpose. The money record is a pure function of the attempt, the frozen policy and the observed evidence, and computing it inside would put the AT-28 validation — which can fail — between two writes, so a refusal would roll back a transition that had already committed. Deciding first and committing second means a refused settlement writes nothing at all.

### `settlementPlan.downgraded`

downgraded records that the policy row said CAPTURE and the evidence did not support one. It drives the log line and the release reason, not the arithmetic: a route whose provider keeps failing to report usage is a route somebody should look at, and the only place that fact exists is here.

IT IS REPORTED AFTER THE COMMIT, NOT HERE. `plan()` runs outside the transaction and runs again on every retry, so a metric or a log line raised at this point would announce a downgrade that may never commit, and announce it repeatedly. Settler.observeCommitted is the one place it becomes visible — a counter with `downgraded="true"` and one Warn line under SettlementDowngradedEvent. Before that existed, this field reached a column and nothing else: the downgrade was correct, self-consistent, and completely invisible.

### `Settler.plan`

plan turns the frozen policy row plus the observed evidence into the money record, and validates it before anything is written.

\# The downgrade rule, which is AT-39's default rule doing its work

A policy row may say CAPTURE while the evidence says nothing was rated. AT-39's default rule settles it: "a customer charge requires durable evidence attributable to the serving provider." So a chargeable row with no rated figure becomes a RELEASE, and the loss is classified by what was actually observed:

- evidence ABSENT (the provider succeeded and reported no usage at all): EXPOSURE_ONLY at the full ceiling. It is the coherent classification and the CONSERVATIVE one — the customer is not charged, the platform records the exposure rather than a loss it cannot evidence (AT-29 forbids aggregating an evidence-free ceiling as realized loss), and the route is flagged. It is the same shape AT-36 gives the evidence-window expiry, for the same reason.
- evidence PARTIAL with no figure: ESTIMATED, bounded by the ceiling (AT-28k). Unreachable from the live path — a provider that reports SOME usage yields a rated figure, which is a capture of the evidenced cost (AT-39 row 3) — and implemented because the finalizer is the caller that will produce it, and a branch added later is a branch nobody reviewed.

- `if a.AdmissionKind != billingcontract.AdmissionCreditAuthorized {`: AT-18's consistency matrix, applied first: a SHADOW or FREE attempt produces a SHADOW_OBSERVATION whatever the outcome was, because it never held an authorization to resolve. It is applied here rather than duplicated into every policy row: the row describes the BILLABILITY of an outcome, and whether the attempt was billable at all is a property of its admission.
- `m.RatedActual = decimal.Zero`: AT-28l: no figure means the field is zero, never a stale value somebody could aggregate.
- `plan.downgraded = true`: THE DOWNGRADE. AT-39's default rule: a customer charge requires durable evidence attributable to the serving provider, and there is none — so this is the system stating it could not prove a charge. Observability for it is owed at the post-commit boundary, not here; see settlementPlan.downgraded.
- `m.CustomerCharge = decimal.Min(m.RatedActual, ceiling)`: AT-28d: the charge is min(rated, ceiling) EXACTLY, not "at most". A validator that only checked `charge <= ceiling` would leave every UNDER-charge unaccounted for.
- `m.LossKind = billingcontract.LossRealized`: A CAPPED capture. The excess is REALIZED loss — it is evidenced, the provider charged us for it — and it is what trips the AZ-29 breaker.
- `m.EvidenceKind = billingcontract.EvidenceUnspecified`: AT-19c/AZ-6b: a CAPTURE makes no evidence statement, so evidence_kind is the unspecified zero value on the wire — except on the ESTIMATED combination AT-28a admits, which this branch cannot produce.
- `if !ceiling.IsPositive() {`: The downgrade, the window expiry, and any other release with nothing rated. AT-28l: on a RELEASE, "no loss" is a positive claim — not knowing the cost is not the same as there being none — so NONE is unavailable and the classification is EXPOSURE_ONLY or ESTIMATED.

  BOTH need a POSITIVE ceiling: EXPOSURE_ONLY because AT-28h makes the ceiling the bound, and ESTIMATED because AT-28k bounds the estimate by it and the contract requires a positive estimate. A CREDIT_AUTHORIZED attempt always has one (AZ-27 refuses a zero ceiling at admission), so this is the impossible case named once rather than twice.
- `m.LossEstimate = ceiling`: AT-28k: with no rated figure the estimate is bounded by the CEILING, which is the only bound that exists.
- `if m.RatedActual.IsPositive() {`: A RELEASE with a rated figure: the provider's cost is evidenced and unbillable. AT-28d forbids loss_kind NONE with a non-zero rated cost — that was the evasion path, where the record looked well-formed while the platform's whole cost vanished — so a positive rated figure is REALIZED and a known zero is NONE.
- `m.EvidenceKind = billingcontract.EvidenceAuthoritative`: AT-28l: a RELEASE must STATE its evidence. A known-zero rated figure came from somewhere, and AUTHORITATIVE is what "the provider told us it cost nothing" means.
- `if plan.kind == billingcontract.ResolutionRelease {`: AZ-6b/AT-19c: release_reason is required on a RELEASE and EMPTY — not absent — on a CAPTURE.
- `plan.obligations = obligations`: THE OBLIGATIONS ARE KEPT EVEN ON A REFUSAL (AT-28f). A capped capture that fails validation still owes its breaker trip, and the caller discharges it before returning the refusal — see Settler.tripForRefusedPlan.
- `s.log.Error().`: The projection's text is LOGGED with its scale labelled and never returned verbatim: billingcontract.Amount renders at 1e-6 while these amounts are 1e-12, so a copy would put a figure a million times too large in front of whoever reads it.

### `Settler.planShadow`

planShadow builds the AT-4 observation.

A shadow settlement charges nothing, EVER, and the record says so structurally: zero charge, zero ceiling, loss NONE. The counterfactual — what a paid attempt with this evidence would have been debited — goes to the observation table, which nothing can dispatch.

### `releaseReasonFor`

releaseReasonFor names why a release happened, within the column's width.

The caller's hint wins when it has one, because the caller sometimes knows something the outcome does not — which moderation rule fired, which local policy refused. The outcome's own name is the fallback, so a release is never recorded with an empty reason, which AZ-I3 forbids and the table CHECK refuses.

### `maxReleaseReason`

maxReleaseReason matches `billing_settlement_resolutions.release_reason`'s varchar(64). Truncating here rather than letting the insert fail is the right way round: a reason too long for the column would roll back a whole settlement over a diagnostic string.

## policy.go

Package billingsettle is the core-side settlement half of ADR-0002: the versioned billability matrix of §9, the money record it produces, the single transaction that commits it (AT-17), the fenced finalizer that resolves abandoned attempts (§5, §8), and the row-level reconciliation that proves the two sides agree.

It is a domain package: ports here, Postgres and HTTP in infra (R1). Nothing here imports a database, a handler or the transport.

\# Division of labour with the contract projection

services/contract/billingcontract owns the protocol DECISIONS — the AT-28 money equations, the AT-18 resolution/admission matrix, the AT-23 fence rules, the ADR-0001 §6a guard precedence. This package owns the CORE-SIDE state those decisions are applied to, plus the one thing the projection deliberately cannot express: production money.

Money is decimal.Decimal here, because production storage is numeric(24,12) and a settlement's figures are finer than the contract's micro-USD. The equations are still the contract's: money.go converts each figure to an exact integer at the storage scale and lets the contract decide.

The billability matrix (ADR-0002 §9)

AT-39's default rule is one sentence: \*\*a customer charge requires durable evidence attributable to the serving provider.\*\* Everything below is that sentence applied to the outcomes an attempt can actually land on, and the asymmetry it produces is deliberate — evidence-free ambiguity and failed-fallback costs are PLATFORM loss in v1, never a customer debit.

\# Why it is a table and not a switch

AT-40 freezes `settlement_policy_version` on the attempt at admission and forbids a matrix change from retroactively re-rating it. A switch statement has exactly one version — the one that is deployed — so the moment the rules change, every in-flight attempt is settled under rules it was not admitted under, silently. A table keyed on the version makes the frozen value MEAN something: a settlement looks up the policy the attempt names, and an attempt naming a version this build does not carry is refused rather than settled under today's rules.

\# Why it is per-route

The plan calls it a "versioned per route/provider" matrix. In v1 every producer shares one set of rows, and the per-producer layer below is deliberately empty rather than absent: the mechanism is what a later version needs (an image producer whose partial output is unbillable, say), and a mechanism added later would have to be added at the same time as the first rule that uses it — which is when it gets the least scrutiny.

### `Outcome`

Outcome is the row of the AT-39 table an attempt landed on.

It is the SETTLER'S input, decided by the caller that watched the request happen, and it is deliberately not derived from the attempt state: the state says how far the machine got, the outcome says what the provider did, and the same state carries several outcomes. PROVIDER_ACCEPTED covers a clean success, a mid-stream client disconnect and a safety kill, and those three are three different rows.

### `OutcomeProviderSuccess`

OutcomeProviderSuccess is the ordinary path: the provider served the request and reported usage.

### `OutcomeProviderRejectedBeforeWork`

OutcomeProviderRejectedBeforeWork is a refusal the provider issued without generating anything — a 400, an auth failure, a model-not-found. AT-39 row 2: no charge, RELEASE, no loss, because nothing was consumed.

### `OutcomeLocalPolicyRejection`

OutcomeLocalPolicyRejection is core refusing AFTER the authorization was obtained but before or instead of consuming anything. Same row as the provider's own pre-work rejection: the hold is released and nobody is charged.

### `OutcomeProviderErrorAfterWork`

OutcomeProviderErrorAfterWork is AT-39 row 3: a provider error that provably incurred work, or an accepted-then-failed generation with known prompt usage. The evidenced cost is charged and the remainder released.

### `OutcomeClientDisconnect`

OutcomeClientDisconnect is AT-39 row 4: partial output, a client cancel, a disconnect or a timeout, with the provider's usage still obtainable. The evidenced cost is charged.

It exists as its own row rather than being folded into a success because AT-21 makes settlement independent of client delivery: the customer disconnecting does not make the tokens free, and treating it as a success would lose the reason the generation stopped.

### `OutcomeSafetyKillAfterWork`

OutcomeSafetyKillAfterWork is AT-39 row 8: a moderation or safety stop after the provider did work. Parity with the row above — the prompt side may bill — because the provider charged us for it either way.

### `OutcomeEvidenceWindowExpired`

OutcomeEvidenceWindowExpired is AT-36: the AT-34 window closed with no evidence. An audited RELEASE, EXPOSURE_ONLY at the full ceiling, the route flagged and the customer unblocked. It is the one place the platform deliberately eats an unknown rather than hold a customer's credit indefinitely, and it is audited precisely because it is discretionary.

### `AllOutcomes`

AllOutcomes is the closed set, in AT-39 table order, so a table-driven test can walk it and a new row cannot be added without appearing here.

### `Outcome.Valid`

Valid reports whether o is a row this build knows.

### `Row`

Row is one cell-set of the matrix: what an outcome resolves to, and whether it may charge.

### `Row.Resolution`

Resolution is the ADR-0001 operation this outcome produces for a CREDIT_AUTHORIZED attempt. A SHADOW or FREE attempt always produces SHADOW_OBSERVATION regardless (AT-18), which is applied by the settler rather than duplicated into every row here.

### `Row.Chargeable`

Chargeable says whether the row may debit the customer at all. It is a separate field from the resolution because a CAPTURE of zero and a RELEASE are different financial statements: the first says "we charged what the evidence supports and it happened to be nothing", the second says "we charged nothing because nothing was billable".

### `Row.AuditedDiscretionaryLoss`

AuditedDiscretionaryLoss marks the row where the platform absorbs an unknown by choice (AT-36). It drives the alert, not the arithmetic.

### `Row.Why`

Why is the ADR sentence this row encodes, kept on the row so an operator reading a settlement can see the rule rather than infer it.

### `PolicyVersion`

PolicyVersion identifies one frozen matrix.

### `Policy`

Policy is one version of the matrix.

### `Policy.rows`

rows is the default behaviour, shared by every producer.

### `Policy.perProducer`

perProducer overrides a row for one producer. Empty in v1 — see the package note on why the mechanism exists before its first user.

### `Policy.RowFor`

RowFor resolves the matrix cell for one producer and outcome.

An UNKNOWN outcome is an error rather than a default. Both plausible defaults are wrong in a way that costs money: defaulting to RELEASE gives away every outcome a future version adds, and defaulting to CAPTURE charges for one.

### `Policy.Outcomes`

Outcomes lists the outcomes this policy describes, sorted, for tests and for the ops surface.

### `V1`

V1 is the matrix as ADR-0002 §9 states it, and the only version this build carries.

It is named after the value billingadmission stamps on every attempt at admission, so the frozen string and the rules it selects cannot drift apart.

### `policies`

policies is the registry. A settlement looks up the version the ATTEMPT names, never the current one.

### `PolicyFor`

PolicyFor resolves a frozen version.

AT-40 is the whole reason this can fail: an attempt keeps the version it was admitted under forever, and a build that no longer carries that version cannot settle it correctly. Refusing is the honest answer — the attempt stays unsettled and visible — where settling it under today's rules would silently re-rate money against a matrix that never applied to it.

### `KnownPolicyVersions`

KnownPolicyVersions lists what this build can settle, for the boot log.

## ports.go

Ports

Every one of these is implemented in infra (R1). They are separate interfaces rather than one wide "settlement store" because the settle transaction has to join FOUR pre-existing writers — the attempt row, the usage row, the usage-limit reservation and the outbox — and each of them is owned by a different package that already exists. A single fat port would mean one implementation reaching into all four, which is the ad-hoc SQL path into a financial table that LG-20 forbids on the billing side and that this side has no better reason to allow.

### `Resolutions`

Resolutions writes the AT-18 settlement resolution and reads it back.

There is deliberately no Update and no Delete. AT-38 makes the resolution immutable and a correction a new linked effect on the billing side, and the schema enforces it with a trigger — so a port method that looked like it could revise one would be a method whose only possible outcome is an error.

### `Resolutions.Insert`

Insert writes the resolution. It MUST run inside the caller's ambient transaction, and a duplicate on execution_id MUST surface as ErrAlreadySettled rather than as a generic constraint failure: the difference is between "this attempt is already settled, stop" and "the database is broken", and only the first is an ordinary outcome of a race.

### `Resolutions.Get`

Get returns the stored resolution, or (nil, nil) when the attempt has none. Absent is a legitimate answer — an unsettled attempt has no resolution — so it is not an error.

### `Observations`

Observations records the counterfactual for a SHADOW or FREE attempt (AT-4).

It is a separate port from Resolutions, and the separation is the enforcement: there is no method here that can reach the outbox, so "a shadow attempt is never debited" is a property of the type set rather than of a branch somebody has to keep getting right (AT-I10).

### `Observations.Record`

Record writes the observation. The name differs from Resolutions.Insert on purpose: one Postgres type implements both ports, and two methods called Insert with different payloads cannot coexist on it. Naming them apart is cheaper than splitting the implementation, and "record an observation" against "insert a resolution" is the honest distinction anyway — the first is evidence, the second is a financial statement.

### `UsageWriter`

UsageWriter inserts the `token_usage` row keyed on execution_id (A0 EX-3).

It MUST join the ambient transaction. AT-17 makes the usage row part of the one settle transaction, and a writer on its own connection would leave a settled attempt with no usage row after a rollback — or, worse, a usage row for a settlement that rolled back, which double-counts `estimated_cost_usd` in the two INSERT-trigger-maintained rollups that cannot be recomputed.

### `LimitFinalizer`

LimitFinalizer discharges the usage-limit reservation the admission took.

It MUST join the ambient transaction, because the reservation and the settlement are one fact (AT-17): finalizing outside would charge a customer's quota for a settlement that rolled back.

It is idempotent by construction on the existing implementation — the finalize selects reservations whose status is still `reserved`, so a second call finds none and writes nothing — which is what makes it safe for a producer's fallback path and the finalizer to both reach it.

### `BreakerTripper`

BreakerTripper discharges the AZ-29a obligation.

WHERE IT IS CALLED FROM DEPENDS ON WHETHER THE SETTLEMENT COMMITTED, and the asymmetry is AT-28f's:

- a settlement that COMMITS trips inside its own transaction, so a crash cannot leave a capped capture banked with no breaker tripped;
- a settlement that is REFUSED still owes the trip ("the mispricing is real whether or not the record was well-formed"), and there is no transaction to join, so it is discharged on its own before the refusal is returned.

The obligation is about the ROUTE, not about this attempt's money, which is what makes the second case coherent rather than a leak.

### `Outbox`

Outbox appends the immutable resolution envelope (AT-19).

### `Outbox.Append`

Append writes the envelope in the caller's ambient transaction. A duplicate on execution_id MUST surface as billingcharge.ErrAlreadyQueued, for the same reason Resolutions.Insert distinguishes its duplicate: AT-I11 makes one envelope per attempt structural, so a second one is a race that lost rather than a broken database.

### `BreakerWork`

BreakerWork is the durable record of an AZ-29 trip a settlement owes for a provider interaction that did NOT serve the request (AT-14).

IT EXISTS BECAUSE THE TRIP HAS NOWHERE ELSE SAFE TO LIVE. Inside the settle transaction it makes the customer's authorization the retry lease for somebody else's route protection — a persistently failing breaker write would hold their credit indefinitely while the mispriced route kept serving anyway. After the transaction it is at-most-once: a crash between commit and the trip loses it with no log at all, because the crash comes before the log.

So the WORK is committed with the settlement and the DOING of it is drained afterwards, with retries. The customer's money is not involved in either.

### `BreakerWork.Enqueue`

Enqueue appends the owed trips in the caller's ambient transaction. It MUST be idempotent on (execution_id, child_seq): one failed interaction owes one trip, however many times a settlement is retried.

### `BreakerWork.ClaimPending`

ClaimPending returns owed trips that are due, oldest first.

### `BreakerWork.Discharge`

Discharge runs trip and closes the row in one transaction, so each owed trip is counted once. It answers false without running trip when another worker has already closed the row. Defer records a failure and backs the row off.

### `BreakerWork.PendingCount`

PendingCount is the standing depth, for the lag SLO: every row is a route that may be mispriced and is still serving.

### `PendingTrip`

PendingTrip is one owed AZ-29 trip.

### `ProviderEvidence`

ProviderEvidence is the finalizer's authoritative source (AT-26).

It is a port with a "not queryable" answer rather than a method that returns an error, because not-queryable is the COMMON case in v1 and it is not a failure: none of core's provider clients exposes a generation lookup, so the honest implementation answers `queryable=false` and the finalizer falls back to the child record and then to AT-36. Modelling that as an error would make every finalizer pass log a failure for behaving correctly, and bury the passes that failed for a real reason.

AT-26 requires the FALLBACK to be recorded, which is why the finalizer stamps `evidence_kind` from what it actually used rather than from what it hoped for.

### `ProviderEvidence.Lookup`

Lookup asks the provider what one interaction cost. `queryable` is false when this provider has no such surface; `found` is false when it has one and does not recognise the request id — which is a POSITIVE statement that it never billed us, and the one path that legitimately yields a known-zero cost.

### `Clock`

Clock is injectable so the kill matrix, the backoff and the window-expiry paths can be driven without sleeping.

## reconcile.go

Row-level reconciliation

The invariant is "every SETTLED billable attempt ↔ exactly one resolution outcome". Half of that is the BILLING side's — a CAPTURE corresponds to exactly one charge effect in the ledger, which is ADR-0003's own invariant and is checked by billing's CheckWalletInvariants — and this is the CORE side's half, which is everything core can prove without asking the peer:

```text
AT-I3   every SETTLED attempt has exactly one resolution
AT-18   the resolution's kind is consistent with the admission kind
AT-3    the resolution resolves THIS attempt's authorization and no other
AT-I11  a billable resolution has exactly one outbox envelope
AT-19   the envelope's PAYLOAD — charge event, resolution kind, both versions,
        currency, both money figures, the evidence semantics, the epoch and the
        fence — is what the resolution recorded, and every required field is
        present ON BOTH SIDES (AT-19c). The outbox row's own ROUTING columns are
        checked separately, because the dispatcher derives the URL from them
AT-30   `usage.cost` is the customer charge the settlement decided
AT-19b  that envelope is TERMINAL — delivered, or dead-lettered and visible
AT-25   the fence token agrees across attempt, resolution and envelope
AT-I10  a SHADOW/FREE resolution has NO envelope and one observation
A0 EX-3 the token_usage row is keyed on THIS attempt's execution_id, and
        exactly one exists
```

THE CROSS-ROW COMPARISONS ARE THE POINT OF THE AT-3 AND AT-19 LINES. Every per-row check can pass while the resolution and the envelope name a DIFFERENT authorization from the attempt: the fences agree, the envelope is delivered, one usage row exists. Authorization Y is then debited and attempt X's hold stands forever, and a checker that only looked at each row on its own would call it green.

\# Why it runs forward from a watermark

The alternative is a full-table pass, which is affordable nightly and not continuously — and nightly is the wrong cadence for an invariant whose violations are money. Forward from a watermark makes the cost proportional to what has settled since the last pass, so it can run every minute.

THE WATERMARK ONLY ADVANCES PAST ROWS PROVED CONSISTENT. A pass that finds a discrepancy leaves it where it was, so the next pass re-examines the same row and the alarm keeps firing until the repair lands. That is the difference between a reconciler and a report: a report tells you once.

\# Why the envelope has to be TERMINAL and not merely present

An envelope that exists and has never been delivered is a settled charge billing has not been told about — a hold still standing, or a debit never taken. Counting its mere existence as consistency would make the reconciler green over exactly the failure it exists to find. A DEAD-LETTERED envelope is counted as terminal-but-unresolved: the money is still owed, and it is reported separately because the remedy is different (an operator redrive, not a wait).

### `Finding`

Finding is one inconsistency.

### `Finding.Rule`

Rule is the ADR clause the row violates, so an alert names the contract rather than describing the symptom.

### `Finding.Detail`

Detail is for an operator. It never contains a money figure rendered from the contract's own type — see Money.Validate on why that text is logged with its scale labelled instead.

### `Finding.awaitingDelivery`

awaitingDelivery marks the finding time alone may resolve: an envelope that is queued and not dead-lettered.

### `Report`

Report is one reconciliation pass.

### `Report.Findings`

Findings is capped: a systemic break would otherwise produce one alert per settled row and bury the first, which is the one that says what happened.

### `Report.Inconsistent`

Inconsistent counts every finding, including the ones past the cap, so the metric is not truncated along with the list.

### `Report.AdvancedTo`

Advanced reports the watermark this pass moved to. It is the last row proved consistent, so a discrepancy pins it.

### `Report.UndeliveredEnvelopes`

UndeliveredEnvelopes and DeadLettered are the outstanding-money figures, separated because the remedies differ: the first drains on its own, the second needs a human.

### `Report.Clean`

Clean reports whether the pass found nothing.

### `maxFindingsPerPass`

maxFindingsPerPass caps the list. The count is not capped.

### `ReconcileRepository`

ReconcileRepository is the read side of the check plus the watermark.

It is one port with several narrow reads rather than a "give me everything" method, because the checks are per-invariant and a single wide row struct would make a new invariant a schema change to the port.

### `ReconcileRepository.HistoricalPage`

HistoricalPage serializes replicas on a persisted cursor separate from Watermark. Consume and cursor advancement commit together; errors retry the same page, and an empty page wraps the next sweep to the beginning.

### `ReconcileRepository.Watermark`

Watermark reads the forward cursor.

### `ReconcileRepository.AdvanceWatermark`

AdvanceWatermark moves it, and records what the pass saw. It MUST NOT move it backwards: a cursor that went back would re-alarm on rows already repaired and, worse, could skip forward again past the repair.

### `ReconcileRepository.SettledSince`

SettledSince returns settled attempts in (at, id) order, forward from the watermark. The PAIR, not the timestamp: two attempts can settle in the same microsecond, and a timestamp-only cursor would either re-check one forever or skip one silently.

### `ReconcileRepository.UndeliveredEnvelopeCount`

UndeliveredEnvelopeCount and DeadLetteredCount are the outstanding-money figures for the report.

### `SettledRow`

SettledRow is one settled attempt joined to everything core can check it against. The pointers are the absences the checks are about.

### `SettledRow.ResolutionKind`

ResolutionKind is empty when no resolution row exists — the AT-I3 violation.

### `SettledRow.ResolutionChargeEventID`

ResolutionChargeEventID is the authorization the RESOLUTION says it resolves. It is read separately from the attempt's so the two can be compared: a resolution naming another attempt's authorization is a debit against the wrong customer, and every per-row check would pass.

### `SettledRow.ResolutionRatedKnown`

ResolutionRatedKnown and ResolutionEpoch stay POINTERS, because absence is a finding in its own right. Collapsing a NULL rated_actual_known into false would have made a resolution that never recorded the flag agree with an envelope that says "no figure" — the exact resolution-side omission the both-sides rule was added to catch, arriving through the repository's own mapping.

### `SettledRow.EnvelopePresent`

Envelope facts. EnvelopePresent distinguishes "no row" from "a row with nothing delivered", which are different violations.

### `SettledRow.EnvelopeChargeEventID`

THE ENVELOPE'S OWN PAYLOAD, read out of the stored JSON rather than off the row's scalar index columns.

That distinction is the whole point of these fields. The scalar columns are an INDEX — they exist so the dispatcher can route and the reconciler can join without parsing json — while the payload is what is actually SENT. They are written together and can only diverge through a defect, which is precisely the defect worth finding: comparing the index against itself would report green while the wire message moved money somewhere else.

An EMPTY value here means the field is absent from the payload, which is itself a violation: AT-19c makes the field set mandatory and billing refuses a message missing one.

### `SettledRow.EnvelopeEpoch`

EnvelopeEpoch is the payload's instant, and EnvelopeEpochRaw is what the payload literally contained. The raw form travels because a malformed one has to become a FINDING rather than an error: casting it in SQL would abort the whole batch, so one corrupted envelope could blind reconciliation for every row behind it.

### `SettledRow.EnvelopeRowChargeEventID`

EnvelopeRowChargeEventID is the outbox ROW's own charge-event column — the DISPATCHER's routing fact, since the URL it POSTs to is derived from it. It is compared as well as the payload's: a payload that agrees with the resolution while the row routes it to another authorization is a correct message sent to the wrong place, and checking only one of them cannot see that.

### `SettledRow.EnvelopeRowSubject`

EnvelopeRowSubject is the outbox ROW's own subject column, not a payload field.

The AT-19c envelope does NOT carry a subject: the authorization is named by the charge event, and the URL the dispatcher POSTs to is derived from it. The row's column is an INDEX — it is what the DLQ listing and the operator surface show — so a disagreement with the attempt is an operator looking at the wrong customer's queue rather than money moving to one, which is why it is compared separately and not required to be present in the payload.

### `SettledRow.UsageSealed`

UsageSealed is `token_usage.settled_at IS NOT NULL`.

The seal is what makes the customer-facing copy of the charge immutable, and a settled attempt whose usage row is UNSEALED is a charge anything can still rewrite — with the forward watermark guaranteeing no later pass would look. The database refuses a false seal; this is the other direction, which only a checker can see.

### `SettledRow.UsageCost`

UsageCost is `token_usage.estimated_cost_usd` for this execution, rendered at the canonical scale. AT-30 makes it the customer charge and nothing else, so a disagreement with the resolution is a charge the customer is shown that is not the charge they were billed.

### `SettledRow.UsageRows`

UsageRows is how many token_usage rows carry this execution_id. Both zero and two are violations, and they are different ones: zero is a charge the customer cannot see, two is a cost double-counted in the rollups.

### `SettledRow.UsageRollupShort`

UsageRollupShort is B2's invariant, evaluated by the repository over the row's OWN five-minute bucket: `settled_usage_rollup_shortfall` for the bucket window that contains the row's created_at, filtered to the row's key group, and true when that group's bucket holds LESS than its sealed source rows sum to.

It is a statement about the BUCKET, not about the row. A per-row check is not writable — a bucket is a SUM, so no query can say whether one particular row's charge is inside it — but the aggregates are derived, so for any key group the sum over token_usage is the truth and the bucket should reach it. Shortfall only: a bucket may legitimately outlive a dropped token_usage partition, so a bucket LARGER than its surviving rows is history rather than damage. The check is scoped to groups containing a sealed row because that is B2's damage class — a settlement whose fold never happened — and because it is what makes the reconciler's answer actionable: repair_settled_usage_rollups(from, to) adds exactly what this reports.

### `deliveryGrace`

deliveryGrace is how long a resolution envelope may wait for the charge dispatcher, which runs every few seconds, before its absence is a finding.

### `Reconciler`

Reconciler checks the settled watermark.

### `NewReconciler`

NewReconciler wires the checker. A nil repository yields a reconciler whose Check is a no-op, which is what a deployment with the flag off gets.

### `Reconciler.Check`

Check runs one pass.

- `advanceTo, advanceID, stalled := at, id, false`: advanceTo tracks the last row proved consistent. It stops moving at the first inconsistency, which is what makes the next pass re-examine it.
- `reported := len(found)`: The dispatcher may not have had its turn yet, so a missing delivery alone is not a finding. The row is not proved consistent either: hold the watermark so a later pass examines it again.

### `InconsistencyEvent`

InconsistencyEvent is the stable log event name an alert rule keys on.

### `checkRow`

checkRow applies every core-side invariant to one settled attempt.

It is a PURE FUNCTION of the row, deliberately: the whole check is then testable by handing it a hand-broken row, which is the only way to prove the reconciler goes red when it should. A checker that needs a database to be wrong in order to be tested is a checker nobody tests against the interesting cases.

- `if row.ResolutionKind == "" {`: AT-I3: exactly one resolution.
- `return out`: Everything below is about the resolution, so there is nothing more to say.
- `if !billingcontract.ResolutionAllowedFor(row.AdmissionKind, row.ResolutionKind) {`: AT-18: the resolution's kind must be consistent with the admission kind.
- `if row.ResolutionFence == nil || *row.ResolutionFence != row.AttemptFence {`: AT-25: the fence agrees across all three rows. A disagreement means one of them was written by a worker that did not hold the token the others record, which is the fenced-out writer the design says cannot commit.
- `if !sameID(row.ChargeEventID, row.ResolutionChargeEventID) {`: AT-3: THE RESOLUTION RESOLVES THIS ATTEMPT'S AUTHORIZATION AND NO OTHER.

  Every other check on this row can pass while the resolution names a different charge event: the fences agree, the envelope is delivered, one usage row exists. The result is that authorization Y is debited and attempt X's hold stands forever, and nothing says so. The three rows carry the identity separately precisely so it can be compared, and comparing it is the only thing that turns that into a finding.
- `if row.ChargeEventID != nil {`: AT-I10: never associated with a charge effect, at any point in its life.
- `if row.ChargeEventID == nil {`: AT-3: a CAPTURE or RELEASE always names its authorization.
- `if !row.EnvelopePresent {`: AT-I11: exactly one envelope.
- `checkEnvelopeField(add, "charge_event_id", idString(row.ChargeEventID),`: AT-19: THE ENVELOPE IS WHAT BILLING ACTS ON, so every field of the identity it carries has to be the one this settlement decided. A divergence here is not a stale copy — the envelope is immutable — it is a message that will move money somewhere the resolution does not describe. AT-19c: EVERY FIELD OF THE PAYLOAD IS CHECKED, AND ABSENCE IS A VIOLATION.

  The comparisons are against the stored JSON rather than the row's scalar index columns, because the JSON is what is sent — and a missing field is not "no opinion", it is a message billing refuses. An earlier version compared the index columns and skipped empty values, which meant a payload that had lost a field, or carried a different one, reported green.
- `if row.EnvelopeRowSubject != "" && row.BillingSubjectID != "" &&`: The subject is checked against the ROW's column rather than the payload, because AT-19c's field set does not include one — see EnvelopeRowSubject.
- `checkEnvelopeField(add, "loss_kind", row.ResolutionLossKind, row.EnvelopeLossKind,`: The EVIDENCE semantics decide how billing classifies the loss (AT-28l), so a disagreement changes what the platform books even when every figure matches.
- `switch {`: PRESENCE ON BOTH SIDES, here too. These three had custom comparisons that bypassed checkEnvelopeField and re-introduced its hole from the other direction: a resolution missing the flag or the epoch passed as long as the envelope carried one.
- `switch {`: AZ-6b/AT-19c: evidence_kind is EMPTY on a CAPTURE and REQUIRED on a release. BOTH halves are rules, and checking only one of them made equality stand in for schema validation — a capture whose resolution and envelope both carried the same non-empty kind passed while claiming release-style missing-evidence semantics alongside a known capture.
- `add("AT-28l", fmt.Sprintf(`: NON-EMPTY IS NOT THE RULE, RECOGNISED IS. Requiring only non-emptiness let a corrupted release carry an arbitrary string in both copies and pass, with no defined evidence semantics at all — equality standing in for schema validation again, one field further along.
- `switch {`: AZ-17/AZ-18: the epoch is what billing's replay-horizon guard evaluates BEFORE it looks at anything else. A wrong one is answered 410 and the settlement strands with the hold standing.
- `checkEnvelopeField(add, "charge_event_id (outbox routing column)",`: THE ROW'S OWN ROUTING COPY. The dispatcher derives the URL from it, so a payload that agrees with the resolution while the row points elsewhere is a correct message delivered to the wrong authorization.
- `checkEnvelopeField(add, "customer_charge", row.ResolutionCustomerCharge,`: AT-28/AT-30: the money. Compared as CANONICAL STRINGS because that is how ADR-0001 §6 compares them — a difference in rendering is a difference billing sees as divergence, and a difference in value is money moving somewhere this settlement does not record.
- `switch {`: THE VERSION RULE IS TWO RULES, because "can this still be sent" and "was this ever a valid message" are different questions.

  An UNDELIVERED envelope must be at the version this build speaks: nothing running can deliver anything else, so it is a money message with no sender. A DELIVERED one only has to be a version the system has EVER spoken — it is retained for the replay window precisely so it can be re-sent as it was, and flagging it for not being current would turn every version bump into a wave of findings about settlements that already completed correctly.

  An earlier version simply skipped the check for delivered rows, which let version 0 — a value no schema has ever had, i.e. a payload with no `v` at all — through as history.
- `switch {`: AT-19b: TERMINAL, not merely present.
- `if row.ResolutionKind != billingcontract.ResolutionShadowObservation && row.UsageRows == 1 {`: AT-30: `usage.cost` IS the customer charge. A usage row that shows a different figure from the resolution is the customer being SHOWN one number and BILLED another, which is the specific failure AT-30 exists to prevent — and counting the row without comparing its cost would report green over it.

  The comparison is skipped for a settlement with no resolution charge to compare against (a shadow observation charges nothing and its usage row is analytics).
- `add("AT-30", "the settlement's usage row carries no cost at all, so the charge "+`: A NULL cost passes the row COUNT and shows the customer nothing. An earlier version compared only when both sides were non-empty, so this state — one usage row, no cost on it — reported green.
- `if row.UsageSealed && row.UsageRollupShort {`: B2: THE CHARGE REACHED THE AGGREGATES. The row being sealed and costed is half of what the customer is shown; the other half is the five-minute and daily buckets every Spend view sums, and since that schema change only a fold puts a settlement there. A sealed row whose key group's bucket is short of its own sealed source rows is a charge the customer sees once, in the request list, and never in the total — which is exactly how every credit-gated request disappeared from the Spend tab before that schema change.
- `switch {`: A0 EX-3: exactly one usage row, owned by THIS attempt.

  The ownership half is the part a count alone cannot see, and it is why the query counts rows whose execution_id EQUALS this attempt's rather than joining loosely: `token_usage.execution_id == billing_attempts.execution_id` is what makes the metering half and the money half the same generation, and a usage row attributed to another attempt is a charge the customer sees against the wrong request.

### `recognisedEvidenceKind`

recognisedEvidenceKind reports whether a release's evidence kind is one the contract defines.

The set comes from billingcontract rather than being listed here, for the reason every other projection in this package gives: a second copy of a closed set is a second thing to keep in step, and the one that decides money would be whichever was edited last.

### `checkEnvelopeField`

checkEnvelopeField compares one field of the stored payload against what the settlement recorded, and reports ABSENCE as a violation in its own right.

Absence is not "no opinion": AT-19c makes the field set mandatory and billing refuses a message missing one, so an envelope that lost a field is a money message that cannot be delivered — and a comparison that ran only when both sides were non-empty would call it consistent.

- `if want == "" {`: PRESENCE IS REQUIRED ON BOTH SIDES. An earlier version skipped the comparison when the SETTLEMENT's own value was empty, which meant a resolution missing its pricing version, its currency or its charge event passed silently as long as the envelope carried something — the comparison quietly became "the envelope has a value", which is not the invariant.

### `sameID`

sameID compares two optional identities. Both absent is agreement — a shadow settlement has no charge event on either side, and that is the correct state.

### `sameExactMoney`

Compare monetary values, not formatting. A legacy scale-six value may equal a scale-twelve charge; a genuine rounding difference must still be reported.

## reconcile_history.go

### `Reconciler.CheckHistorical`

CheckHistorical revisits one bounded page independently of the forward watermark. It detects old damage (including missing usage/rollups) without resetting the live reconciler or allowing one old finding to hide later ones. Replicas and restarts share progress; no financial state is mutated.

## recovery.go

### `ErrEvidenceUnavailable`

ErrEvidenceUnavailable distinguishes a storage failure from an invalid request. The live handler may still complete the ordinary atomic settlement in this case.

### `SettlementEvidence`

SettlementEvidence keeps the live provider observation independently of the settlement transaction. Remember is first-write-wins; replay cannot replace the original observation with an estimate or a different outcome. The one exception is a provisional observation, which any later one replaces.

### `Settler.Remember`

Remember preserves the live tail before any settlement write can roll back. It changes no balance, attempt state, fence, usage row or resolution.

- `policy, err := PolicyFor(PolicyVersion(req.Attempt.SettlementPolicyVersion))`: These policy/plan lookups are pure, local calculations, not database reads. Validate before remembering, and validate again when Settle replays against its current attempt so persisted evidence cannot bypass settlement rules.
- `saved.Attempt, saved.Now = req.Attempt, req.Now`: The observation is immutable; settlement authority always comes from the current attempt and the current operation time, never the archived fence.

### `Settler.RememberProgress`

RememberProgress keeps what the provider has reported for an answer that is still running. A core that dies mid-answer leaves nothing else to charge from: the finalizer settles from this as partial evidence (AT-39: accepted, then failed, with known usage), and the platform absorbs what came after it.

It validates nothing and decides nothing. Settle applies every rule when the finalizer replays it, and Remember replaces it when the handler finishes.

## route_baseline.go

### `routeBaseline`

routeBaseline is the usage row's routing document with an auto-routed request's strongest-tier cost recorded on it (model_route.baseline_cost_usd, tokenusage.WithRouteBaseline) — the figure the routing report's savings are summed from. The analytics recorder adds it to the rows it writes; a gated request's row is written here instead, and without this every billed routed request reported no saving at all.

ONLY A CAPTURE CHARGED ITS FULL RATED FIGURE IS PRICED. The row's cost is the customer charge (AT-30), and a saving is that charge set against the same tokens at the baseline's price, so a charge that is not the tokens' price would put a false saving on the report: a shadow observation and a release charge nothing, a capture capped at its ceiling (AT-28d) charges less than the tokens cost, and without a rated figure the tokens on the row are the producer's raw report rather than the ones any charge was computed from.

It is priced BEFORE the settle transaction opens. The catalog lookup is a read of its own, and nothing the transaction does depends on it.

## settler.go

The settle transaction (ADR-0002 §4)

AT-16 removes the fire-and-forget usage write from the billable path, and AT-17 makes what replaces it ONE core transaction that atomically writes:

```text
state = SETTLED
the settlement resolution and its four money fields
the token_usage row keyed on execution_id
the usage-limit finalize
the outbox append
```

"No partial settlement is observable" is the whole requirement, and every piece of it is a different failure if it lands alone: a SETTLED attempt with no resolution is a charge nobody can reconstruct; a resolution with no envelope is a hold that never resolves; an envelope with no usage row is a charge the customer cannot see; a usage row with no finalize leaves a quota reserved until the window rolls.

\# Why the fence predicate is on the FIRST write

AT-19a requires the whole commit to be guarded by `AND settlement_fence_token = :held`. The transition is the first statement, so a worker whose lease was stolen matches zero rows there and the transaction aborts before it has written anything — which is what makes "a fenced-out worker produces NO envelope" structural rather than a property of what happens to be rolled back. That in turn is what makes ADR-0001 §11 row 32 (a lower-fenced capture arriving first and winning) unreachable rather than merely detected: there is nothing in flight for the loser to win with.

The LIVE HANDLER holds the fence implicitly at whatever token the attempt carries — 0 when nothing has ever claimed it — so it passes that value, and the same predicate excludes it once a finalizer has claimed a higher one. One mechanism, one predicate, no special case for "the ordinary path". The token is RAISED in that same statement, because AT-19 requires a positive token on every envelope and the raise plus the predicate together are a compare-and-set with no window between them.

### `ErrAlreadySettled`

ErrAlreadySettled means the attempt already carries a resolution.

It is a sentinel because it is an ORDINARY outcome rather than a failure: the handler and the finalizer can both reach a settled attempt (the handler finished while the finalizer was mid-claim, or a retry re-entered), and AT-38 makes the stored resolution the answer. The caller returns the stored result instead of settling twice.

### `ErrFencedOut`

ErrFencedOut means this worker no longer holds the settlement fence.

The caller MUST abort without retrying under its old token (AT-24). Retrying would be a second writer racing the one that took the lease, which is the case the fence exists to make impossible rather than unlikely.

### `SettleRequest`

SettleRequest is one settlement.

### `SettleRequest.Attempt`

Attempt is the row as the caller holds it. Its SettlementFenceToken is the token the conditional write is guarded on.

### `SettleRequest.Outcome`

Outcome is the AT-39 row the caller observed. It is the caller's to decide because only the caller watched the request happen — the attempt state says how far the machine got, not what the provider did.

### `SettleRequest.Observed`

Observed is what the provider reported, rated at the attempt's OWN pricing snapshot (AT-40: the version frozen at admission), never at the current catalog.

### `SettleRequest.ServingProvider`

ServingProvider is the provider whose evidence justifies the charge. It is what the AZ-29 breaker is keyed on, so a mispriced FALLBACK trips the fallback's triple rather than the primary's healthy one. The attempt itself cannot supply it: AT-13 puts providers on CHILD records precisely because a fallback means an attempt has more than one.

### `SettleRequest.ServingPricingVersion`

ServingPricingVersion is the pricing version the RATING was computed at. Empty means the attempt's own, which is the ordinary case.

It exists for the same reason ServingProvider does, and it has to travel with it. AT-13 gives a FALLBACK child its own pricing version precisely because a fallback provider is priced differently, so a settlement that rated the observed usage at the fallback's lines and then keyed the AZ-29 breaker on the PARENT's version would trip a triple the mispricing has nothing to do with — taking a healthy route offline while the dear one keeps serving. The two fields are the serving interaction's identity, and splitting them would let a caller supply half of it.

### `SettleRequest.Usage`

Usage is the analytics row to write. The settler OVERRIDES its cost with the customer charge (AT-30: `usage.cost` exposes customer_charge and nothing else) and its execution id with the attempt's, so a caller cannot attribute a charge to another generation.

### `SettleRequest.FailedInteractions`

FailedInteractions are the provider calls that did NOT serve this request but were evidenced to have cost something (AT-14).

THEY DO NOT AFFECT THE CUSTOMER'S CHARGE, and they cannot: ADR-0001's resolution carries ONE rated figure, and AT-28 ties every other money field to it, so a second interaction's cost has nowhere on the wire to go. What they DO affect is the AZ-29 breaker, and that is a core-owned safety control rather than a ledger entry — a route whose primary provider keeps failing after doing work above the hold is a route that should stop serving, and leaving it armed only for the SERVING provider means a repeatedly-failing primary accumulates unbounded platform loss with nothing to trip.

The trip is derived from `billing_attempt_providers`, which is already the authoritative record, and the breaker's own state is keyed on the triple rather than on the attempt — so this is a projection of a fact the system holds, not a second set of books.

### `SettleRequest.ReleaseReasonHint`

ReleaseReasonHint lets a caller name WHY a release happened when the outcome alone does not say (which moderation rule fired, which local policy refused). Empty takes the policy row's own wording.

### `SettleRequest.Provisional`

Provisional marks what a provider had reported while its answer was still running (Settler.RememberProgress). Only the finalizer settles from it, for a request whose handler never came back with the final report, and the final report replaces it.

### `SettleRequest.pricingVersion`

pricingVersion is the version this settlement's figures were computed at.

The attempt's own is the fallback rather than the primary answer, because that is the direction that fails safe: a caller that forgets to name the serving version gets the version the ceiling was frozen at, which is what the ordinary single-provider request rated against anyway.

### `FailedInteraction`

FailedInteraction is one provider call that cost something and served nothing.

It carries its OWN provider and pricing version, because AT-13 gives each child its own and the breaker is keyed on the triple that was mispriced — attributing a failed primary's overage to the fallback that rescued the request would take the healthy route offline and leave the broken one serving.

### `FailedInteraction.ChildSeq`

ChildSeq names WHICH interaction this was. The breaker itself is keyed on the (route, provider, pricing_version) triple and is idempotent on it — a second trip of the same triple is the same state — so this is not an idempotency key and must not be read as one. It is here so the trip's reason, and the error if it cannot be recorded, name the interaction an operator has to go and look at.

### `Observed`

Observed is the provider-reported usage a settlement is rated from.

### `Observed.RatedActualKnown`

RatedActualKnown is AT-28l's presence flag, and it is the most consequential boolean here: with it false, no CAPTURE is lawful at all, because AT-39's default rule requires durable evidence attributable to the serving provider before a customer may be charged.

### `Observed.EvidenceKind`

EvidenceKind is what was actually observed, cross-checked against RatedActualKnown and the loss classification (AT-28l). AT-26 requires a FALLBACK to be recorded, which is why this is what the caller used rather than what it hoped for.

### `Observed.RatedActual`

RatedActual is the observed usage priced at the attempt's pricing_version.

### `Observed.CacheWrite1hTokens`

CacheWrite1hTokens is the one-hour part of CacheWriteTokens, a subset.

### `Observed.Images`

Images and WebSearches are the whole-unit counts that HAPPENED, for the catalogs that price them. They travelled as far as the rating call and stopped there, so a settled image request looked, from here, like a charge with no usage behind it — which is exactly the shape the charge-without-usage detector (metrics.go) exists to page on. Carrying them is what lets that detector tell "priced per image" from "the token figures were lost".

### `Observed.VoiceInputTokens`

The voice token classes (audio and image, on top of the text figures above, which a realtime report keeps text-only) and a transcription's billed seconds. The row's token columns carry text plus voice, so a realtime row reads as the whole turn.

### `UsageRow`

UsageRow is the token_usage insert, expressed as what the settler needs rather than as the analytics package's own type.

It is a domain struct rather than usagetracking.UsageEvent because R1 keeps this package free of the analytics layer's dependencies, and because the two fields that matter for money — the execution id and the cost — are set by the settler and not by the caller. Handing the caller's own event through would invite a caller to set them.

### `UsageRow.TeamID`

Request dimensions survive settlement just as they do analytics ingestion.

### `UsageRow.AgentType`

AgentType / AgentID / AgentRevision: the key's manual agent classification as admitted. Carried for the same reason as WorkloadClass — the gated row must not lose a column the bypassed row carries.

### `UsageRow.ProviderCostUSD`

ProviderCostUSD is the cost to serve — what the provider charged for the tokens, as the PRODUCER priced it from the admitted provider model's catalog lines. Carried, not recomputed: the settlement has no pricing of its own, and a gated row that dropped it read as "$0 provider cost, 100% margin" while the bypassed row carried the figure. Nil when the model had no line.

### `UsageRow.ProjectID`

ProjectID and RequestID are the analytics correlation values the pre-billing recorder already wrote, carried through so making the tail synchronous does not silently drop columns a support query reads.

RequestID is the caller's or the producer's own NON-unique correlation value (A0 EX-5): the Responses producer puts its public response id here. It is never the money key — the execution id is (EX-3) — which is why it travels as an opaque string the settlement has no opinion about.

### `UsageRow.WorkloadClass`

WorkloadClass is the caller-declared class of work, carried so the gated write agrees with the bypassed one — the row must not lose a column because the write moved into the settlement.

### `UsageRow.LaunchID`

LaunchID, ClientSessionID and UpstreamRequestID are the client-attached join labels: the `tokevo launch` process id, the agent's own session id and the request id the client saw on the response. Insights links client telemetry to this row by them, so a settled row that dropped them could only ever be linked by time window. Labels only — the settlement reads none of them, and none is a money, pricing or quota input.

### `UsageRow.Tags`

Tags are the caller X-Tokevo-Tag labels; labels only.

### `UsageRow.PromptTokens`

The token figures as the PRODUCER recorded them — the provider's raw report. The settler replaces them with the rated figures when it has a rated figure and keeps them when it does not (a refused or absent report), so the row never says "zero" about a provider that said something.

### `UsageRow.CacheWrite1hTokens`

CacheWrite1hTokens is the one-hour part of CacheWriteTokens, written to token_usage.cache_creation_1h_tokens.

### `UsageRow.ExecutionID`

ExecutionID and Cost are OVERWRITTEN by the settler. They are on the struct so the type is complete for the infra adapter that writes it.

### `UsageRow.LimitGroupID`

LimitGroupID is the usage-limit reservation to finalize. It is taken from the ATTEMPT rather than from the caller, for the same reason as the two above.

### `UsageRow.CredentialSource`

CredentialSource and PoolCredentialID say which secret served the request (domain/routing/credentialsource): "provider_key" or "pool", plus the Claude Pool row when pooled. Nil means the producer did not say, which reads as the provider key. Carried for the same reason as ProjectID/RequestID: moving the write into the settlement must not change what the row CONTAINS.

### `Resolution`

Resolution is the AT-18 record, in production precision.

### `Observation`

Observation is the SHADOW/FREE counterfactual (AT-4).

### `Observation.WouldHaveCharged`

WouldHaveCharged is what a CREDIT_AUTHORIZED attempt with this evidence would have been debited. It is the number the shadow soak compares against, and it has nowhere else to live: the resolution row is CHECK-constrained to a zero charge for a shadow observation, which is correct and is the point.

### `SettleResult`

SettleResult is what the settlement committed.

### `SettleResult.Stored`

Stored is true when the answer came from an ALREADY-SETTLED attempt rather than from this call. It is the idempotent success case: a handler that retried, or a handler that finished after a finalizer had already resolved the attempt.

### `SettleResult.Queued`

Queued is true when an envelope was appended, i.e. the attempt was billable.

### `SettleResult.FailedTrips`

FailedTrips are the AZ-29 trips this settlement recorded as owed by provider interactions that did NOT serve the request (AT-14). They are committed with the settlement and discharged by the finalizer's drain — see BreakerWork.

### `Deps`

Deps is the settler's dependency set.

### `NewSettler`

NewSettler wires the settler.

### `Settler.Settle`

Settle commits one settlement in one transaction.

It contacts no peer, so nothing here is held open across a network call (AT-31), and the resolution reaches billing through the outbox rather than from inside the transaction that decided it.

- `req.Now = req.Now.UTC().Truncate(time.Microsecond)`: PostgreSQL timestamps retain microseconds. Store and send the same instant.
- `policy, err := PolicyFor(PolicyVersion(a.SettlementPolicyVersion))`: THE POLICY THE ATTEMPT NAMES, not the current one. AT-40: changing the matrix MUST NOT retroactively re-rate an attempt admitted under an earlier version, so an attempt naming a version this build does not carry is refused rather than settled under today's rules.
- `s.tripForRefusedPlan(ctx, a, plan, req)`: AT-28f: A CAPPED CAPTURE THAT FAILS VALIDATION STILL OWES ITS TRIP.

  The mispricing is real whether or not the record was well-formed, and there is no settlement transaction to put the trip in — so it is discharged on its own, before the refusal is returned. The obligation is about the ROUTE rather than about this attempt's money, which is what makes that coherent: nothing about the attempt is being asserted, only that this (route, provider, pricing_version) triple has now been observed over its ceiling.
- `stored, rerr := s.deps.Resolutions.Get(ctx, a.ExecutionID)`: IDEMPOTENT SUCCESS. The stored resolution is read OUTSIDE the aborted transaction and answered with: AT-38 makes it the answer, and a caller that treated this as a failure would strand a settled attempt.
- `return SettleResult{}, fmt.Errorf(`: A SETTLED attempt with no resolution violates AT-I3. It is reported rather than papered over: the reconciler's whole job is to find this, and something has produced it inside one transaction.
- `s.observeCommitted(a, plan, req)`: COMMITTED. This is the post-commit boundary, and the only place a settlement counter may be touched: everything above returns on a path where the transaction was rolled back, so a counter written earlier would claim money moved that no row supports. See observeCommitted.

### `pendingFailedTrips`

pendingFailedTrips turns the failed interactions that exceeded the hold into the work rows a settlement owes.

It is pure, so the settle transaction decides WHAT is owed while it commits and does nothing else about it.

### `Settler.DrainBreakerWork`

DrainBreakerWork discharges the AZ-29 trips owed by provider interactions that did not serve their request (AT-14).

It is a DRAIN over durable rows rather than an effect attempted inline, for the reason BreakerWork states: neither the customer's authorization nor the settle transaction may depend on the breaker store being reachable, and a trip attempted after the commit is one a crash drops before it can even be logged.

Per-row failures do not abort the pass, and they back off on the row.

EVERY EXTERNAL CALL HERE IS BOUNDED ON ITS OWN, and the bookkeeping runs on a context the trip cannot have spent. One breaker store that accepts a connection and never answers would otherwise consume the whole pass's deadline, then take the deferral write down with it — leaving the row immediately due and the next pass repeating the same stall. A hung dependency is allowed to cost one row's timeout; it is not allowed to cost the sweep behind it.

- `if ctx.Err() != nil {`: The caller's deadline still governs the PASS. Stopping here rather than starting a trip that cannot finish is what keeps a drained-but-unrecorded row from being manufactured on the way out.
- `next := s.deps.Clock.Now().Add(breakerWorkBackoff(w.Attempts))`: FROM THE CLOCK AFTER THE FAILURE, not from the start of the pass. A trip that consumed its ten-second bound would otherwise be backed off to an instant already past, leaving the row immediately due and the next pass repeating the same stall — the bug this whole section exists to end, reintroduced by measuring the delay from the wrong instant.
- `deferCtx, cancelDefer := context.WithTimeout(`: WithoutCancel, because the deferral is the record that the attempt happened: writing it under the context the trip just exhausted would discard the backoff exactly when the backoff is what is needed.

### `Settler.PendingBreakerWork`

PendingBreakerWork is the standing depth of owed trips, for the lag SLO.

It is read on EVERY pass including the ones that drain nothing, because the figure an operator needs is "is the backlog falling", and a gauge that is only written when there is work to do holds its last value while a backlog quietly grows.

### `breakerWorkStepTimeout`

breakerWorkStepTimeout bounds ONE call to the breaker store or to the work table.

It is per step rather than per pass because the two failures are different: a pass that runs long is fine, and a pass where one call never returns must not become a pass that never finishes. Ten seconds is long enough for a loaded write and short enough that a full batch of hung trips still leaves the sweep behind it a deadline.

### `breakerWorkBackoff`

breakerWorkBackoff doubles from five seconds to ten minutes, deterministically so the stored next_attempt_at is a figure an operator can reason about.

### `FailedInteractionTripEvent`

FailedInteractionTripEvent is the stable log event name an alert rule keys on.

### `Settler.Resolution`

Resolution reads the stored resolution for one attempt, or nil when it has none.

It exists for the AT-24 caller: a worker that has been fenced out must be able to tell "the winner recorded its resolution" (nothing left to do) from "the winner claimed the fence and has not settled" (this generation is unsettled and the caller's evidence is about to be lost). A fence claim is ownership, not a resolution, and treating the two as the same is how a served generation gets released as platform exposure.

### `Settler.tripForRefusedPlan`

tripForRefusedPlan discharges an AZ-29 trip carried by a record that did not validate.

A failure to record it is LOGGED and not returned: the caller is already returning the validation refusal, which is the more specific fault, and replacing it with "and also the breaker write failed" would hide why the settlement was refused in the first place. The rising log line is what an alert keys on.
