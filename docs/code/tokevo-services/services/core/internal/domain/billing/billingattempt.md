# tokevo-services/services/core/internal/domain/billing/billingattempt

## attempt.go

Package billingattempt is the core-side attempt row of ADR-0002 and the guarded operations over it.

The attempt row is the single most important recovery artefact in the system. If core dies between "I authorized $2" and "I called the provider", nothing else can distinguish NEVER CONTACTED from CONTACTED AND WE DO NOT KNOW: the first is a free release, the second is a hold that must stay held. Every design choice here follows from making that distinction durable BEFORE the risky action rather than after it (AT-7), and from AT-33 — the reaper must be able to derive its action from this row alone.

The state machine itself is not redefined here. It lives in services/contract/billingcontract, which is the executable projection of the ADR, and this package consults it. Two definitions of one machine is how the two drift, and the one that decides money would be whichever writer got there first.

### `Mode`

Mode is the per-org activation state of the cutover machine. It is recorded on the attempt and immutable there (AT-2), which is what makes "dispatch-time state never reclassifies" enforceable rather than aspirational.

### `ModeDisabled`

ModeDisabled is the pre-enrolment state and the default everywhere. No attempt row is written, no authorization is requested, and the request path behaves exactly as it did before billing existed.

### `ModeShadow`

ModeShadow writes observation attempts and charges nothing, ever (AT-4).

### `ModeEnforcing`

ModeEnforcing is the two-phase cutover window: effective_at is set beyond the maximum cache lifetime plus a clock-skew allowance, so no replica can still be treating stale SHADOW as authoritative when ENFORCED begins.

### `ModeEnforced`

ModeEnforced requires a durable credit authorization before the provider is contacted.

### `ModePausedClosed`

ModePausedClosed is the rollback state. It DRAINS: already-authorized attempts settle normally and no new paid admission is granted. It deliberately does not reclassify anything.

### `AllModes`

AllModes enumerates the closed set, in cutover order.

### `Mode.Valid`

Valid reports whether m is a known mode.

### `Attempt`

Attempt is one row of billing_attempts.

The pointer fields are the ones that are genuinely absent for part of the row's life or for a whole class of attempts, and each absence means something specific:

- ChargeEventID is nil exactly when the admission kind is not CREDIT_AUTHORIZED (AT-3, a table CHECK).
- AuthorizedAmount is nil before admission freezes it (AT-12) and forever on a non-credit attempt.
- UsageLimitReservationGroupID is nil when the route had no limit policy in force, which is the CREATED-versus-LIMIT_RESERVED distinction of AT-6.

### `Attempt.ExecutionID`

ExecutionID is the A0 EX-1 canonical generation id: server-minted, one per attempt, never caller-suppliable (EX-2), and the join key between the metering half and the money half (EX-3).

### `Attempt.ChargeEventID`

ChargeEventID is the ADR-0001 idempotency key. Minted in the opening transaction (AZ-6) so a lost Authorize response still leaves core holding the key it needs to compensate.

### `Attempt.BillingSubjectID`

BillingSubjectID is the A0 BS-1 string subject. Never a numeric org id: those are ambiguous between two independently-sequenced tables (BS-3).

### `Attempt.CredentialID`

CredentialID identifies the inference-capable principal (A0 PB-7).

### `Attempt.ClientRequestID`

ClientRequestID is caller-supplied, optional and NON-unique (A0 EX-5). It must never be used for idempotency, deduplication, or any money decision.

### `Attempt.AuthorizedAmount`

AuthorizedAmount is the risk CEILING, never an invoice and never a default charge (AT-27).

### `Attempt.UsageUserID`

UsageUserID, UsageOrganizationID, UsageModel and UsageProvider are the ANALYTICS ATTRIBUTION for the token_usage row the settle transaction writes (AT-17), and they are on the attempt because the FINALIZER has to write that row when the request handler is long gone.

Without them a finalizer settlement does not write a missing row, it writes a WRONG one: token_usage.user_id, model and provider are NOT NULL with no foreign key, so it would insert user "0" with an empty model — into a table whose three rollups are maintained by INSERT triggers and cannot be recomputed. Reconciliation would not catch it either, because it counts usage rows and a wrong row counts.

NO MONEY DECISION READS THEM. The subject is BillingSubjectID, the credential is CredentialID, the route is RouteProducer. They are stamped from the usage-limit reservation request admission already receives, so no producer had to be taught anything new.

### `Attempt.StaleAfter`

StaleAfter is derived from the enforced maximum request duration plus a clock-skew allowance, and MUST NOT be shorter (AT-9): a short sweep timer turns slow generations into UNCERTAIN rows and floods the operator queue.

### `Attempt.EvidenceWindowUntil`

EvidenceWindowUntil bounds the single-resolution window of AT-34, measured from the transition into DISPATCHING.

### `Attempt.CompensationClaimedAt`

CompensationClaimedAt and CompensationOwner are the durable claim the reaper takes BEFORE it issues any external cancel.

The claim is the serialisation point the reaper and the dispatcher were missing. Compensation releases the credit hold and the usage-limit reservation — both irreversible — and only then writes CANCELLED with a conditional update. Without a claim a dispatcher can win ADMITTED -> DISPATCHING in between and call the provider with nothing reserved behind it, which no ordering of the reaper's own steps can fix: releasing last would instead write CANCELLED while the hold was live, and AT-8 makes that a false terminal statement.

It is WRITE-ONCE. It may be re-owned when the lease (CompensationNextAt) expires, so a crashed compensator is recoverable, but it is never cleared: clearing it would re-open an attempt for dispatch after core had already asked billing to release its hold.

### `Attempt.StrandPending`

StrandPending is true when the local transition to UNCERTAIN committed but billing has not acknowledged the Strand.

Without it a failed Strand is invisible: the hold stays ACTIVE on the billing side with none of the alarm AZ-1 requires, while core believes the attempt is safely stranded — and the reaper's recovery for an UNCERTAIN row is "finalize", never "strand again", so nothing would ever retry it.

### `ErrNotFound`

Errors the domain raises. They are values because the caller's response differs per case: a conflict is a real concurrency event to be reported, a stale fence means abort without retrying (AT-24), and an illegal transition is a programming error.

ErrNotFound means no attempt row exists for the execution id. It is a real, reachable state of the recovery problem (billingcontract.AttemptAbsent, crash point K0), not necessarily an error.

### `ErrIllegalTransition`

ErrIllegalTransition means the requested edge is not in billingcontract.AttemptTransitions(). It is a bug, not a race.

### `ErrStateConflict`

ErrStateConflict means the row was in neither an accepted source state nor the target state, so the caller's view of the world is wrong.

### `ErrFenceLost`

ErrFenceLost means the conditional fence predicate matched zero rows. The holder MUST abort rather than retry under its old token (AT-24).

### `ErrCompensationClaimed`

ErrCompensationClaimed means the transition was refused because a compensator holds a claim on the attempt.

It is distinct from the general ErrStateConflict (which it accompanies rather than replaces) because the CALLER's next move is different. An ordinary state conflict means "your view is stale, work out what is owed"; a claim conflict means "another worker owns this attempt's compensation and may already have released its hold". A dispatcher that answered the second by compensating would be performing irreversible money operations on an attempt it does not own, duplicating work the claim-holder is in the middle of.

### `ErrImmutable`

ErrImmutable means a caller tried to change a field AT-I8 freezes.

### `Attempt.Validate`

Validate checks the invariants that must hold for any attempt the domain hands to a repository. They are also table CHECKs (AT-3 says so explicitly), and both layers are wanted: the CHECK is what a repair command cannot route around, and this is what gives a caller an error it can read.

- `hasCharge := a.ChargeEventID != nil && *a.ChargeEventID != uuid.Nil`: AT-3 / AT-I2, both directions. The reverse direction — a shadow attempt carrying a charge event — is the half that gets forgotten when the rule is written as two one-way checks, and it is the more dangerous half: it is a money key attached to something that must never be debited (AT-I10).

### `Attempt.CompensationClaimed`

CompensationClaimed reports whether a compensation claim exists.

A claimed attempt MUST NOT be dispatched: core may already have told billing to release the hold, so the provider would serve a request with nothing reserved behind it.

### `IsBornState`

IsBornState reports whether s is a state an attempt may be created in (AT-6).

### `BornState`

BornState returns the state the opening transaction commits: LIMIT_RESERVED when the route had a usage-limit policy in force, CREATED otherwise (AT-6). Both are pre-admission resting states and both compensate identically.

### `Attempt.ProviderContactPossible`

ProviderContactPossible reports whether the provider may already have been contacted. It is the pivot of the whole machine (AT-7/AT-8) and it is delegated to the contract so there is exactly one answer.

### `Attempt.HoldsAuthorization`

HoldsAuthorization reports whether a live credit authorization is expected to exist for this attempt AND is still this package's business to compensate.

It is true from CREATED onwards for a CREDIT_AUTHORIZED attempt, not from ADMITTED: crash point K2 is precisely "the Authorize was sent and the outcome is unknown", so a recovering process must assume a hold MAY exist as soon as the charge event id was minted. Assuming otherwise is how a hold is orphaned.

Both TERMINAL states return false, and that is the safe default for the thing this predicate gates — a remote Cancel or Strand. CANCELLED has already been compensated. SETTLED is the subtler one: a hold may genuinely still be live there, between the settle transaction and the dispatcher delivering the envelope (crash point K8), but the operation owed at that point is the RECORDED resolution, not a compensation. AT-33a is explicit that post-settlement recovery "redelivers the resolution the attempt recorded, not 'capture or release, whichever'", so the dispatcher branches on that stored resolution and has no reason to consult this predicate. Returning true here would only ever serve a caller that was about to do the wrong thing.

## provider.go

### `ProviderAttemptState`

ProviderAttempt is one child provider interaction (AT-13).

A fallback APPENDS a child; it does not create a new attempt and does not mint a new execution_id. Two reasons, and both are load-bearing: execution_id is 1:1 with a customer-visible generation (A0 EX-1), and one credit authorization covers the route-plan MAXIMUM across every child rather than one authorization per provider.

AT-15: a settlement MUST NOT be derived from a child alone. The attempt-level resolution is the single financial statement; children are the evidence it rests on. ProviderAttemptState is the child's own lifecycle.

It exists because AT-7's argument applies one level down and was missing: the child used to be written only after the provider accepted, so a crash between the call and that write left no record of WHICH provider was contacted or with what request identity — leaving the finalizer an attempt it knows was dispatched and no handle to query.

### `ProviderDispatching`

ProviderDispatching is committed BEFORE the outbound call. From here on the provider may have been contacted.

### `ProviderAccepted`

ProviderAccepted means the provider replied and its request id (or first-byte evidence) is recorded.

### `ProviderFailed`

ProviderFailed means the call failed without acceptance. The row is KEPT: AT-14 makes a failed provider's cost platform loss rather than nothing, so the record is evidence, not litter.

### `ProviderAttempt.ChildSeq`

ChildSeq orders the children within one attempt. Assigned by the repository, not the caller: two concurrent appends choosing their own sequence would collide on the uniqueness constraint, and the loser would lose its evidence.

### `ProviderAttempt.State`

State is the child's own lifecycle (see ProviderAttemptState).

### `ProviderAttempt.RequestKey`

RequestKey is minted by CORE before the outbound call, exactly as charge_event_id is minted before Authorize (AZ-6) and for the same reason: a lost response must leave core holding the key it needs to ask again. It is what a crash-retry presents to a provider that honours request idempotency, so a retried generation cannot be billed twice by the provider.

### `ProviderAttempt.ProviderRequestID`

ProviderRequestID is persisted as early as possible (AT-32 S7). It is the only handle a finalizer has for querying the provider (AT-26), so a settlement whose child never recorded it can only fall back to local inference.

### `ProviderAttempt.PricingVersion`

PricingVersion and PricingSnapshot are the child's OWN (AT-13). A fallback child priced at the parent's version would be rated against a catalog that never applied to it.

### `ProviderAttempt.Billable`

Billable is per child because AT-14 makes a failed provider's cost before a successful fallback platform loss in v1: the customer is charged for the serving provider only.

### `ProviderAttempt.CallLeaseUntil`

CallLeaseUntil is the instant until which the caller that opened — or last took over — this provider call OWNS it. It is the discriminator that makes a resume winner-only.

A DISPATCHING child says "a provider call was issued and its outcome is unknown", and two things can be true of it: a caller is still waiting on the response, or the caller is gone. Only elapsed time distinguishes them, so the child carries the deadline rather than a reader computing it — a reader that computes "is this stale?" and then acts on the answer has a window between the two in which another reader computes the same answer, and both then call the provider. That is two real generations at any provider without request idempotency, billed to one authorization, and it also races the two outcome annotations: the loser's write matches zero rows and strands an attempt whose provider actually answered.

So a takeover is a CONDITIONAL UPDATE on this column, exactly as the compensation claim is one on the attempt, and the lease is refreshed by the winner. NULL means no owner was ever declared: that is claimable, because the alternative — an unresumable child — would leave the interaction permanently unrecoverable.

### `ProviderAttempt.CallOwner`

CallOwner names the process holding the lease, so a stuck provider call can be traced to one rather than merely observed.

### `ProviderCallClaim`

ProviderCallClaim is the takeover of one attempt's unresolved provider call.

Every condition for a LAWFUL resume is in the claim, so the conditional update either takes the call over or writes nothing at all. That matters because the refusals are not rare paths: a caller whose plan names a different provider must not have refreshed a lease on the way to being refused, and inside a rolled-back transaction it would not have — but the rule should not depend on the caller being inside one.

### `ProviderCallClaim.ProviderKey`

ProviderKey is the provider the caller intends to call. It is part of the PREDICATE: resuming a child committed for a different provider would hand the caller a request key minted for somebody else, and the annotation afterwards would file this provider's request id against that provider's evidence.

### `ProviderCallClaim.OwnerID`

OwnerID names the claiming process.

### `ProviderCallClaim.Now`

Now is the claim instant.

### `ProviderCallClaim.Lease`

Lease is how long the winner owns the call before another retrier may take it over. It is the same bound the first caller was given, so a takeover does not hand out a shorter or longer ownership than the original.

### `ProviderCallClaim.Validate`

Validate rejects a claim that could not be safe.

### `ProviderAttempt.Validate`

Validate enforces the coherence rules that are also table CHECKs, so a caller gets a readable error instead of a constraint violation.

- `if p.State == ProviderDispatching && (p.Billable || p.RatedActualKnown) {`: A child still DISPATCHING has, by definition, no evidence yet, so it cannot be billable — the AT-39 rule stated for the state where it is easiest to get wrong.
- `if !p.RatedActualKnown && p.RatedActual != nil && !p.RatedActual.IsZero() {`: AT-28l: "the provider reported zero cost" and "we never obtained a rated figure" are different facts that both leave the amount at zero, so the presence flag and the amount must agree.
- `if p.Billable && (!p.RatedActualKnown || p.EvidenceKind == billingcontract.EvidenceAbsent) {`: AT-39: a customer charge requires durable evidence attributable to the serving provider. A child marked billable with no figure asserts the opposite of what it is being used to justify.

### `ProviderOutcome`

ProviderOutcome is the annotation applied to a child once its call resolves.

It is a narrow struct rather than a full ProviderAttempt because the caller at that point knows only what HAPPENED, not the child's whole identity — and passing a whole entity would invite it to rewrite the pricing snapshot or the request key that were committed before the call.

### `ProviderOutcome.State`

State must be ACCEPTED or FAILED. A child never returns to DISPATCHING.

### `ProviderOutcome.ProviderRequestID`

ProviderRequestID is the provider's own identifier, when it issues one.

### `ProviderOutcome.Outcome`

Outcome is a short reason, for a FAILED child.

### `ProviderOutcome.Validate`

Validate rejects an annotation that would corrupt the child's meaning.

### `ProviderRepository`

ProviderRepository is the child-record port. It is separate from Repository because the two have different write patterns — the attempt is a guarded state machine, a child is append-then-annotate — and merging them would put an append with no state precondition next to methods that are nothing but preconditions.

### `ProviderRepository.AppendProvider`

AppendProvider inserts a child and returns its assigned sequence. It MUST join the caller's ambient transaction so the child and the parent's state change commit together: a PROVIDER_ACCEPTED attempt with no child is a row asserting the provider replied while holding no record of which provider.

### `ProviderRepository.ClaimStaleProviderCall`

ClaimStaleProviderCall atomically takes over an attempt's unresolved provider call and returns the child, or reports that it is not the caller's to take.

It is ONE STATEMENT for the same reason the compensation claim is: the thing it authorises — issuing the outbound call under the committed request key — is not idempotent at a provider that does not honour request keys, so a read-then-act would let two retriers both decide they had won.

`claimed` false means the call is not resumable by this caller: the lease is still live, the child names a different provider, it carries no request key, or it resolved between the caller's read and this statement. All four mean "not yours", and the caller composes the reason from the child it already read.

### `ProviderRepository.RecordProviderOutcome`

RecordProviderOutcome resolves a child that was committed before its call: ACCEPTED with the provider's own request id, or FAILED with a reason.

It is the ONE write the dispatch path makes, and it must not be able to touch the pricing snapshot or the request key that were committed before the call — those are the evidence the call was made under.

### `ProviderRepository.ListProviders`

ListProviders returns an attempt's children in sequence order. The finalizer reads them to decide which provider actually served the request (AT-14).

## repository.go

### `TransitionOutcome`

TransitionOutcome is what a conditional transition did. It is three-valued on purpose: "applied" and "already there" are both success, and collapsing them would hide the difference between doing the work and discovering someone else already did.

### `OutcomeApplied`

OutcomeApplied means this call moved the row.

### `OutcomeAlreadyAtTarget`

OutcomeAlreadyAtTarget means the row was already in the target state, so the call was a no-op. This is what makes every step of the saga safely retryable: a coordinator that crashed after committing tx3 and restarted finds DISPATCHING already set and continues rather than failing.

### `Transition`

Transition is one conditional, idempotent state move.

It is expressed as data rather than as a method per edge because the preconditions are the interesting part: every write in this machine is `UPDATE ... WHERE state IN (:from) [AND settlement_fence_token = :held]`, and the row count is the answer. A method per edge would hide the predicate, and the predicate is what makes the machine crash-safe.

### `Transition.From`

From is the set of states from which this move is legal for the caller. More than one entry is normal: the pre-admission states CREATED and LIMIT_RESERVED compensate identically (AT-6), so a compensation names both.

### `Transition.HeldFenceToken`

HeldFenceToken, when non-nil, adds `AND settlement_fence_token = :held` to the predicate (AT-24). A finalizer whose lease was stolen then matches zero rows and MUST abort rather than retry under its old token.

### `Transition.SetFenceToken`

SetFenceToken raises the settlement fence in the SAME statement as the transition, making the claim and the commit one compare-and-set.

It exists because AT-19 requires a POSITIVE fence token on every CAPTURE/RELEASE envelope, and the live handler settles at whatever token the attempt carries — which is 0 for an attempt no finalizer has ever claimed. The obvious alternative is for the handler to call ClaimFence first, but that is two statements with a window between them, and it needs a lease the handler discards microseconds later. Raising it here means the predicate `settlement_fence_token = :held` and the new value commit together: a finalizer that claimed a higher token first matches zero rows, and one that claims afterwards finds a terminal state it may not claim (AT-23b).

Only on the edge into SETTLED, and only strictly upwards. The schema's trigger enforces monotonicity in the database; Validate refuses a non-increase here so a caller gets a readable error rather than a constraint violation three layers down.

### `Transition.AuthorizedAmount`

AuthorizedAmount is written on the transition into ADMITTED and never again (AT-12: frozen at admission). Passing it on any other edge is a caller error the repository refuses.

### `Transition.StaleAfter`

StaleAfter and EvidenceWindowUntil are set on the transition into DISPATCHING: the moment the outbound call becomes possible is the moment both clocks start (AT-9, AT-34).

### `Transition.ProviderFirstContactAt`

ProviderFirstContactAt is stamped with PROVIDER_ACCEPTED.

### `Transition.LastError`

LastError records why a compensation is being retried. It is on the row rather than in a worker's memory so a restart cannot forget it.

### `Transition.RequireNoCompensationClaim`

RequireNoCompensationClaim adds `AND compensation_claimed_at IS NULL` to the predicate. It is what makes the compensation claim mean something: a reaper that has claimed the attempt may already have released its hold, so a transition that would lead to a provider call MUST NOT win against it.

### `Transition.SetStrandPending`

SetStrandPending records that billing has not acknowledged the Strand, so the reaper must keep retrying it. Only meaningful on the edge into UNCERTAIN.

### `Transition.CompensationNextAt`

CompensationNextAt schedules the next retry. Set alongside SetStrandPending so the obligation and its schedule commit together — a pending obligation with no due time would either never be picked up or be retried in a tight loop, depending on how the query reads NULL.

### `Transition.ClearCompensation`

ClearCompensation resets the reaper's backoff bookkeeping. Set when the attempt has moved on and is no longer the reaper's business.

### `Transition.Validate`

Validate rejects a transition the contract does not allow, before it reaches the database.

The database has the same guard as a trigger, and both are wanted: the trigger is what a repair command or a second writer cannot route around, and this is what turns a bug into a readable Go error at the call site instead of a constraint violation three layers down.

### `CompensationClaim`

CompensationClaim is the reaper's durable claim on one attempt.

It is taken BEFORE any external cancel, which is the whole point: the cancels are irreversible, so the claim has to be the thing that excludes a concurrent dispatcher rather than the CANCELLED write that follows them.

### `CompensationClaim.OwnerID`

OwnerID names the worker, so a stuck claim can be traced to one.

### `CompensationClaim.Now`

Now is the claim instant.

### `CompensationClaim.Lease`

Lease is how long the claim is exclusive. When it expires another reaper may take over and re-run the idempotent cancels — that is what makes a crashed compensator recoverable instead of terminal.

### `CompensationClaim.MinAge`

MinAge is how long an attempt must have existed before it may be claimed.

It is the most important field here. A freshly-admitted attempt sits at ADMITTED for the microseconds between two writes, and its compensation_next_at is NULL — so without a minimum age the reaper would treat every live, in-flight admission as abandoned and race the handler that is about to dispatch it. A crash is only detectable by elapsed time, so elapsed time is what the reaper must key on.

### `CompensationClaim.Limit`

Limit bounds one batch.

### `CompensationClaim.Validate`

Validate rejects a claim that could not be safe.

### `AttemptClaim`

AttemptClaim is a compensation claim on ONE named attempt.

It is a different shape from CompensationClaim on purpose, and the two fields it LACKS are the interesting part.

No MinAge. The batch claim needs an age floor because it is speculatively picking rows that MIGHT be abandoned, and a freshly-admitted attempt is indistinguishable from one by anything except elapsed time. A single-attempt claim is taken by the worker that already owns the attempt — the handler that just admitted it and has decided not to dispatch, or a reaper that claimed it in this pass — so there is no live third party to race.

No Limit, and no lease-free predicate. The claim is WRITE-ONCE, so a second claimer cannot un-claim it; it only refreshes the lease. Two compensators running the same idempotent cancels is harmless, and what must never happen — a dispatch winning after a hold was released — is excluded by the state predicate plus Transition.RequireNoCompensationClaim, not by claim exclusivity.

### `AttemptClaim.OwnerID`

OwnerID names this process. It is recorded only when no owner exists yet, so re-claiming does not erase the identity of a worker that may be stuck mid-compensation.

### `AttemptClaim.Now`

Now is the claim instant.

### `AttemptClaim.Lease`

Lease is how long the claim holds off the reaper's next attempt.

### `AttemptClaim.Validate`

Validate rejects a claim that could not be safe.

### `FenceClaim`

FenceClaim is the AT-23 takeover: a single conditional update that raises the token, records the owner, and extends the lease.

### `FenceClaim.NewToken`

NewToken MUST strictly exceed the stored token. The repository does not compute it: a worker that cannot name the token it is claiming cannot carry it in the resolution envelope either (AT-25).

### `FenceClaim.Validate`

Validate checks what the claim can be checked for without reading the row.

### `Repository`

Repository is the persistence port. Domain defines it; infra implements it (R1). Every method's contract is stated in terms of what is DURABLE after it returns, because that is the only thing recovery can read.

### `Repository.Insert`

Insert commits the attempt row. It MUST run inside the caller's ambient transaction when there is one, so the row and the usage-limit reservation commit together (AT-6).

The state must be a born state (AT-6); the repository rejects anything else rather than letting an attempt appear already-dispatched, which would have no provable pre-contact history for the reaper to reason about.

### `Repository.Get`

Get returns the attempt, or ErrNotFound. ErrNotFound is a legitimate answer — it is crash point K0 — so callers distinguish it rather than treating it as a failure.

### `Repository.Apply`

Apply performs one conditional transition and reports what happened.

Zero rows matched is NOT automatically an error: the repository re-reads the row to tell the three cases apart, because they need different responses. Already at the target is idempotent success; a different state is ErrStateConflict; a fence mismatch is ErrFenceLost, which the holder must not retry (AT-24).

### `Repository.ClaimFence`

ClaimFence takes ownership per AT-23. The claimable set is exactly {DISPATCHING, PROVIDER_ACCEPTED, SETTLING, UNCERTAIN} — SETTLING included, because it is the state a worker occupies while doing out-of-process provider work and therefore the one most likely to be interrupted (AT-23a). Returns false when the lease is still held by someone else.

### `Repository.ClaimForCompensation`

ClaimForCompensation atomically claims up to Limit pre-dispatch attempts and returns them.

It is a CLAIM, not a query, and that is the fix for the dispatcher race: the claim commits before the caller issues any external cancel, and MarkDispatching refuses a claimed attempt, so the two workers can no longer both believe they own it.

Only CREATED, LIMIT_RESERVED and ADMITTED are eligible — the states where non-contact is STRUCTURAL and the only ones from which CANCELLED is reachable (AT-8) — and only once they are older than MinAge, because a younger one is a live request rather than an abandoned one.

### `Repository.ClaimOneForCompensation`

ClaimOneForCompensation atomically claims ONE named attempt and returns the row as it stands after the claim.

It exists because the claim has to precede EVERY external cancellation, not just the reaper's. The synchronous compensation paths — a refused Authorize, a failed admitted-state write, a handler that decides after admission not to dispatch — read the state and then called billing, so a dispatcher could win ADMITTED -> DISPATCHING in between and issue a provider call whose hold had already been released.

The claim and the read are ONE statement, because a claim-then-read (or a read-then-claim) reopens exactly the window it exists to close.

`claimed` is false when the row exists but is no longer claimable — it has reached or passed DISPATCHING, or it is terminal. The row is STILL returned, because the caller's next decision (AT-8 strand, or nothing owed) is made from that durable state. ErrNotFound means no row at all: crash point K0, nothing was ever committed, nothing is owed.

### `Repository.ClaimStrandRetries`

ClaimStrandRetries returns UNCERTAIN attempts whose Strand billing has not acknowledged, claimed the same way.

### `Repository.DischargeStrandObligation`

DischargeStrandObligation clears strand_pending once billing acknowledges.

It is its own method rather than a Transition, because clearing a flag is not a state change: an UNCERTAIN attempt stays UNCERTAIN, and UNCERTAIN -> UNCERTAIN is deliberately absent from the contract's edge set. Expressing it as a transition would mean either faking a self-edge the ADR does not have, or loosening Validate to permit self-edges everywhere — and a machine that permits self-edges cannot tell "no change" from "change refused".

### `Repository.ListStale`

ListStale returns post-dispatch attempts past their stale_after. They become UNCERTAIN, never CANCELLED (AT-8, AT-10).

### `Repository.ListFinalizable`

ListFinalizable returns attempts a fenced finalizer may resolve: the post-dispatch states with provider work outstanding, oldest first.

The set is exactly {PROVIDER_ACCEPTED, SETTLING, UNCERTAIN} — the AT-23b claimable set MINUS DISPATCHING. The exclusion is deliberate rather than an oversight: ADR-0002 §2 gives DISPATCHING no SETTLED edge at all, because a failure there cannot distinguish "no byte left" from "served then reset" (AT-8). Its recovery is the reaper's strand, which moves it to UNCERTAIN, and only then is it this worker's business — a finalizer that claimed a DISPATCHING row would hold a fence it could not use.

A row whose settlement lease is still LIVE is excluded, because another finalizer owns it. That is not a correctness requirement — ClaimFence would refuse it anyway — but returning rows the claim is going to reject makes every pass look like a batch of failures.

AND A ROW WHOSE REQUEST MAY STILL BE RUNNING IS EXCLUDED, which is the predicate that makes this a finalizer rather than a race. A PROVIDER_ACCEPTED attempt is the NORMAL state of a live streaming request between the provider's first byte and the settlement at the end of the response — it holds no lease, so without a staleness bound this query returned every in-flight request in the fleet. The finalizer would then claim their fences on a 30-second timer, and the handler that actually watched the generation would be fenced out and its evidence discarded on essentially every long request: the settlement would be made from the child record's partial figures, or released as EXPOSURE_ONLY platform loss when there was none.

So the bound is the SAME one the reaper uses (ListStale): `stale_after`, which MarkDispatching writes as `now + max_request_duration + clock_skew`. Past it, a request cannot legitimately still be running. UNCERTAIN is exempt because nothing is coming back for it — it was stranded — and it is the state AT-11 makes an open alert.

### `Repository.CountUncertain`

CountUncertain reports how many attempts are sitting in UNCERTAIN.

AT-11 makes this an obligation rather than a nicety: UNCERTAIN is NOT terminal and "MUST carry an open alert until resolved". Each one is a customer's credit held on the billing side, and nothing in this PR resolves them — the fenced finalizer is C2. So the only thing C0 can honestly do is make the backlog impossible to miss, which is why this is a port method the reaper reads every pass rather than a metric registered somewhere quiet.

### `Repository.CountUnfinished`

CountUnfinished reports how many attempts have not reached a terminal state (SETTLED or CANCELLED); UNCERTAIN counts as unfinished, because it still owes a final resolution and its hold stays stranded until then.

Asked by a disabled loop to decide whether it must run after all. Recovery cannot be switched off just because new production is: an unreaped CREDIT_AUTHORIZED attempt is a hold nothing will release, and the customer's symptom is being unable to spend credit they never used.

It counts ALL non-terminal attempts, not only the CREDIT_AUTHORIZED ones. That is deliberately conservative rather than precise: SHADOW and FREE_STATUS_APPROVED attempts hold no credit, but they still owe a terminal state and an observation, and a probe that had to reason about admission kind would be one more thing to get wrong for no benefit — the answer only gates whether a loop runs.

### `Repository.RecordCompensationFailure`

RecordCompensationFailure advances the backoff and stores the reason, leaving the state untouched. It is separate from Apply because a failed compensation must NOT move the attempt: the row is the reaper's only input (AT-33), and a state change on failure would lose the fact that the compensation is still owed.

### `UnitOfWork`

UnitOfWork is the transaction port. Domain declares it so the coordinator can require atomicity without importing a database package (R1, depguard's domain-purity fence).

AT-31: no unit of work may be held open across the HTTP call to billing. A transaction whose commit depends on a peer's latency turns a billing slowdown into core connection-pool exhaustion.

### `UnitOfWork.InTransaction`

InTransaction reports whether ctx already carries an open transaction.

It exists so AT-31 can be ENFORCED rather than documented, and the failure it prevents is the worst one in the saga. The implementation reuses an ambient transaction FLATLY — no savepoint — so a coordinator running inside somebody else's transaction would:

1. not actually commit the attempt row when its opening unit of work returns, since the commit belongs to the outer owner; and then
2. issue the Authorize anyway.

If the outer transaction later rolls back, billing holds an ACTIVE authorization for an attempt row that never existed — so core has no durable charge_event_id, the reaper has no row to find, and the customer's credit is orphaned with nothing on either side able to release it. That is strictly worse than every crash point the lattice covers, all of which leave either a row or no hold.

A savepoint would not fix it: releasing a savepoint still does not commit, so the Authorize would still race an outer rollback.
