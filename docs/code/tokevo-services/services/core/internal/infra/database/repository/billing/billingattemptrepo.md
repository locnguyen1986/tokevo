# tokevo-services/services/core/internal/infra/database/repository/billing/billingattemptrepo

## exposure.go

### `PostgresRepository.Outstanding`

Outstanding reports a subject's un-settled authorized exposure.

IT IS DERIVED FROM THE ROWS, not tracked in a counter, and that choice is what makes it survive a restart. A process-local counter forgets every hold it was holding when the process died — and the reaper exists precisely because those holds outlive the process, so the one thing the cap must not do is under-count after a crash and admit a subject straight past its bound.

"Un-settled" is `NOT state IN (SETTLED, CANCELLED)`, expressed as the complement of the two terminal states rather than as a list of the seven live ones. The complement is the safe direction: a state added by a later ADR revision is counted as exposure by default, which over-counts (refusing a little traffic) rather than under-counting (admitting past the bound). A positive list would silently stop counting the new state.

It counts only CREDIT_AUTHORIZED attempts, because they are the only ones that hold money: a SHADOW or FREE_STATUS_APPROVED attempt has no authorization and no authorized_amount (AT-3), so including them would make an org's shadow traffic consume a cap that exists to bound real holds.

- `Select("COUNT(*) AS count, COALESCE(SUM(authorized_amount), 0) AS authorized").`: COALESCE, because SUM over zero rows is NULL and a NULL scanned into a decimal is a decoding error rather than a zero — which would surface as "exposure unknown" for every subject with no attempts, i.e. for every subject's first request.

## repository.go

Package billingattemptrepo implements the ADR-0002 attempt ports for PostgreSQL.

Every state write here is a CONDITIONAL update whose WHERE clause carries the precondition, and the row count is the answer. That shape is the whole design: an unconditional `UPDATE ... SET state = ...` would let a retry reopen a terminal attempt, and a read-then-write would race a concurrent reaper. The database's own triggers enforce the same rules a second time, where no writer — including a repair command or a future finalizer — can route around them.

### `PostgresRepository`

PostgresRepository implements both attempt ports. They are separate interfaces in the domain (different write shapes) and one implementation here (one table family, one transaction).

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the transaction-aware database handle, so every method joins the caller's ambient transaction when there is one. That is what makes AT-6 achievable: the attempt insert and the usage-limit reservation are one commit.

### `PostgresRepository.inTransaction`

inTransaction reports whether ctx carries an open transaction.

GetTx returns the ambient handle when there is one and the BASE handle otherwise, so comparing against the base is what distinguishes them. It matters for AppendProvider, whose FOR UPDATE lock is only meaningful inside a transaction — outside one it is taken and released by the same statement.

### `PostgresRepository.Insert`

Insert commits the attempt row.

- `if !billingattempt.IsBornState(a.State) {`: AT-6: a row is born pre-admission. Checked here as well as by the database trigger so the caller gets a readable error rather than a constraint name.

### `PostgresRepository.Get`

Get reads one attempt.

### `PostgresRepository.Apply`

Apply performs one conditional transition.

Zero rows matched is NOT treated as an error on its own: the three reasons a conditional update can miss need three different responses, and only a re-read can tell them apart.

- The row is already at the target: idempotent success. This is what makes every saga step safely retryable — a coordinator that crashed after committing tx3 restarts, finds DISPATCHING already set, and continues.
- The row is in some other state: ErrStateConflict. The caller's view of the world is wrong and it must not proceed.
- The fence token no longer matches: ErrFenceLost. The holder MUST abort rather than retry under its old token (AT-24).

Collapsing them into one error would make the first case — the common one — look like a failure, and a coordinator that treated a successful retry as a failure would compensate an attempt that had already moved on.

- `updates["settlement_fence_token"] = *t.SetFenceToken`: AT-19a: the fence is raised in the SAME statement whose predicate checks the held one, so the claim and the commit are one compare-and-set with no window between them.
- `updates["settlement_owner"] = nil`: The lease goes with the token. A SETTLED attempt is terminal and unclaimable (AT-23b), so leaving a live owner and lease on it would leave a dead reservation on a row nothing can ever claim — visible in every operator query about stuck leases, and meaningless.
- `q = q.Where("settlement_fence_token = ?", *t.HeldFenceToken)`: AT-24: every subsequent write by a fence holder carries its token.
- `q = q.Where("compensation_claimed_at IS NULL")`: The compensation claim's whole purpose. A reaper that holds a claim may already have released this attempt's hold, so a transition that leads to a provider call MUST NOT win against it.
- `current, err := r.Get(ctx, t.ExecutionID)`: Nothing matched. Re-read to find out why.
- `if t.RequireNoCompensationClaim && current.CompensationClaimed() {`: A claimed attempt is refused explicitly, before the state and fence classification, so the caller gets the reason rather than a bare conflict: the compensation owns this attempt and its hold may already be gone.
- `return "", fmt.Errorf("%w: %w: attempt %s is claimed for compensation by %s",`: BOTH sentinels. It is a state conflict — the caller's view is wrong — and it is specifically a claim conflict, which a dispatcher must answer by standing down rather than by compensating an attempt the claim-holder owns.
- `if t.HeldFenceToken != nil && current.SettlementFenceToken != *t.HeldFenceToken {`: FENCE FIRST, then state. The order is not cosmetic.

  A fenced-out worker MUST abort without retrying (AT-24), and reporting "already at target" invites the opposite: the caller reads it as success and carries on issuing writes under a token it no longer holds. That is reachable here — the re-read is a second statement, so between the failed UPDATE and it the winning worker can have moved the row to exactly this target, and a state-first check would then answer AlreadyAtTarget to a worker whose real problem is that it lost the lease.

  ADR-0001 AZ-22a settles the same question the same way one layer up, and for the same reason: evaluate authority before content, because a writer with no authority has not said anything worth comparing.

### `PostgresRepository.ClaimFence`

ClaimFence is the AT-23 takeover, as one conditional update.

The predicate is the ADR's verbatim: a claimable state, an expired or absent lease, and a strictly higher token. SETTLING is in the claimable set because it is the state a worker occupies while doing out-of-process provider work and therefore the one most likely to be interrupted — excluding it made K11 unrecoverable, with the attempt sitting in SETTLING forever, a dead owner, and the customer's credit held (AT-23a).

### `PostgresRepository.ClaimForCompensation`

ClaimForCompensation atomically claims pre-dispatch attempts and returns them.

ONE STATEMENT, and it must be one statement. The claim is what excludes a concurrent dispatcher, so it has to be durable before the caller issues any external cancel — a select-then-claim would reopen the very window the claim closes. `UPDATE ... RETURNING` gives claim-and-read atomically, which a GORM query chain cannot express, so this is raw SQL.

Three predicates carry the safety:

- state IN (CREATED, LIMIT_RESERVED, ADMITTED) — exactly the states where non-contact is STRUCTURAL and CANCELLED is reachable (AT-8). Saying "not terminal" instead would include DISPATCHING, and cancelling one of those is the money leak the whole state exists to prevent.
- created_at \< now - MinAge — a younger attempt is a LIVE request. Its compensation_next_at is NULL, so without this floor the reaper would claim every in-flight admission, cancel its hold, and leave the handler about to dispatch to a provider with nothing reserved.
- the lease is free — either never claimed, or claimed by a worker whose lease has expired, which is how a crashed compensator is taken over rather than leaving the attempt stuck forever.

- `c.Now,`: claimed_at, first claim only

### `PostgresRepository.ClaimOneForCompensation`

ClaimOneForCompensation claims ONE named attempt and returns it.

ONE STATEMENT, for the same reason ClaimForCompensation is one: the claim is what excludes a concurrent dispatcher, so it has to be durable before the caller issues any external cancel. A read-then-claim would reopen the window it exists to close.

The predicate is only the state, and deliberately so:

- state IN (CREATED, LIMIT_RESERVED, ADMITTED) — the states where non-contact is STRUCTURAL and CANCELLED is reachable (AT-8). It is also the mutual exclusion: Apply's dispatch predicate is `state = ADMITTED AND compensation_claimed_at IS NULL`, so Postgres's row lock serialises the two and exactly one can win. Claim first and the dispatcher matches zero rows because the claim is set; dispatch first and this matches zero rows because the state moved.
- NO age floor. That floor belongs to the batch claim, which speculatively picks rows that MIGHT be abandoned; here the caller already owns the attempt and there is no live third party to race.
- NO lease-free requirement. The claim is write-once, so a second claimer cannot un-claim it, and two compensators running the same idempotent cancels is harmless. The owner is only recorded when none exists, so re-claiming never erases the identity of a worker stuck mid-compensation.

A zero-row update is not a failure: it is the answer "not claimable", and the row is re-read so the caller can decide what the durable state owes.

- `current, err := r.Get(ctx, executionID)`: Not claimable. The state moved, or the row is gone.

### `PostgresRepository.ClaimStrandRetries`

ClaimStrandRetries claims UNCERTAIN attempts whose Strand billing never acknowledged.

MinAge is deliberately NOT applied here. Unlike a pre-dispatch attempt, an UNCERTAIN row with strand_pending is not ambiguous: the local transition has already committed, so there is no live handler to race, and the sooner billing learns the hold is stranded the sooner it carries the alarm AZ-1 requires.

### `PostgresRepository.DischargeStrandObligation`

DischargeStrandObligation clears strand_pending once billing acknowledges.

### `PostgresRepository.ListStale`

ListStale returns post-dispatch attempts past their AT-9 deadline.

UNCERTAIN is excluded: it is already stranded and carrying an alert, and re-stranding it would raise a second alarm for one hold. SETTLING is excluded because its recovery is a fence takeover by the next finalizer, not an outside write (AT-23a, K11) — a reaper writing to a row a fence holder owns is the second unfenced writer AT-I11 excludes.

### `PostgresRepository.ListFinalizable`

ListFinalizable returns the attempts a fenced finalizer may resolve (AT-23b minus DISPATCHING — see the port's doc for why that state is excluded).

NO ROW LOCK, and that is the difference from ListStale. This is a CANDIDATE read: the finalizer claims each row with ClaimFence, which is its own conditional update, so holding a lock across the whole batch would serialise every finalizer in the fleet on one pass for no gain. ListStale locks because the reaper acts on the rows it read inside the same transaction.

Rows whose settlement lease is still live are filtered out: another finalizer owns them, ClaimFence would refuse them, and returning them would make every pass look like a batch of failures.

AND ROWS WHOSE REQUEST MAY STILL BE RUNNING ARE FILTERED OUT, which is the predicate that makes this a finalizer rather than a race — see the port's doc. PROVIDER_ACCEPTED is the normal state of a live streaming request, and it holds no lease, so without `stale_after` this query returned every in-flight request in the fleet for the finalizer to fence out.

- `if s == billingcontract.AttemptDispatching {`: The contract's claimable set is the source, minus the one state that has no SETTLED edge. Deriving it rather than restating it means a change to FenceClaimableStates cannot leave this query behind.
- `Where("state = ? OR (stale_after IS NOT NULL AND stale_after <= ?)",`: UNCERTAIN OR PAST ITS STALE_AFTER. An UNCERTAIN attempt was stranded, so nothing is coming back for it and it is claimable immediately; a PROVIDER_ACCEPTED or SETTLING one may be a request that is still streaming, and `stale_after` is the instant past which it cannot legitimately be.

  The NULL case is deliberately EXCLUDED rather than defaulted. MarkDispatching always writes stale_after on the DISPATCHING edge, so a post-dispatch row without one is a C0 invariant violation; treating it as claimable would race live handlers, which is the failure this predicate exists to prevent.
- `Order("state_changed_at ASC").`: OLDEST FIRST, by the instant the row entered its current state. Each one is a customer's credit held on the billing side, so the queue is drained in the order the money was reserved rather than in the order rows happen to sort.

### `PostgresRepository.CountUncertain`

CountUncertain reports the UNCERTAIN backlog (AT-11).

It is served by idx_billing_attempts_uncertain, which is partial on state = 'UNCERTAIN' — so this is a scan of live work rather than of the whole table, and it stays cheap on a table whose steady state is almost entirely SETTLED rows.

### `PostgresRepository.CountUnfinished`

CountUnfinished counts attempts that have not reached a terminal state.

It answers one question for a switched-off loop: is there durable billing work outstanding? An operator who turns TOKEVO_BILLING_JOBS_ENABLED off while nonterminal attempts exist would otherwise strand the holds that the CREDIT_AUTHORIZED ones carry, because the reaper that compensates them stops running. Production being disabled is not a reason to disable recovery.

Terminal is SETTLED or CANCELLED (billingcontract.AttemptState.IsTerminal). UNCERTAIN is deliberately counted as unfinished: it still owes a single final resolution within its evidence window (AT-34), and its hold is stranded until it gets one.

WHY THREE QUERIES INSTEAD OF ONE `state NOT IN ('SETTLED','CANCELLED')`. No index serves that predicate. Every state index on this table is PARTIAL on a specific non-terminal set, so the negated form has to be answered by a sequential scan of a table whose steady state is almost entirely SETTLED rows — paid on every boot that has the loops switched off, which is the default.

Each group below is written to match one partial index's predicate EXACTLY, so the query implies the index predicate and the planner is ELIGIBLE to answer it from that index instead of the heap:

```text
{CREATED, LIMIT_RESERVED, ADMITTED}              idx_billing_attempts_pending_compensation
{DISPATCHING, PROVIDER_ACCEPTED, SETTLING}       idx_billing_attempts_stale
{UNCERTAIN}                                      idx_billing_attempts_uncertain
```

Eligible, not guaranteed — the choice is the planner's, and index-only execution additionally depends on visibility-map coverage. What is guaranteed is that the negated form had no usable index at all.

Those three sets must be exactly the non-terminal states. That is checked against billingcontract's own state list by TestUnfinishedStateGroupsCoverEveryNonTerminalState rather than assumed.

### `unfinishedStateGroups`

unfinishedStateGroups partitions the non-terminal states to match the partial indexes the schema installs. Order is irrelevant; coverage is not.

### `PostgresRepository.RecordCompensationFailure`

RecordCompensationFailure advances the backoff WITHOUT moving the state.

Leaving the state alone is the point. CANCELLED asserts "compensated", so a failed compensation must not write it — and any other move would lose the fact that the compensation is still owed. The row keeps its pre-admission state, which is what the reaper reads next time (AT-33).

### `PostgresRepository.AppendProvider`

AppendProvider inserts a child, assigning the next sequence.

IT LOCKS THE PARENT ATTEMPT ROW FIRST, and that lock does two jobs.

Sequence allocation. Computing MAX(child_seq)+1 inside the INSERT is atomic per statement but NOT serialised across statements: two concurrent fallbacks both read the same maximum and the second loses to uq_billing_attempt_providers_seq. A unique violation here is not a retryable nuisance — it aborts the whole Postgres transaction, so the caller cannot simply loop, and the child that lost carries the provider request id, the pricing snapshot and the billability evidence for a provider that WAS contacted. AT-39 makes a customer charge require durable evidence attributable to the serving provider; losing that child turns a real cost into an evidence-free release.

Ordering against settlement. The lock also stops a child landing after settlement has begun reading the children. Without it, the fallback path — where the parent transition is already-at-target and therefore touches no rows — holds no lock at all, so the attempt could advance to SETTLING between the sequence read and the insert, and the new child would be missing from the settlement already being computed.

The lock is per attempt, which is exactly the granularity needed: two generations never contend, and the only writers it serialises are the fallback children of one request.

- `if !r.inTransaction(ctx) {`: The lock is only meaningful inside a transaction — outside one it is taken and released by the same statement. The caller (MarkProviderAccepted) always opens one; refusing here rather than silently degrading is what stops a future caller from losing the serialisation without noticing.
- `return 0, billingattempt.ErrNotFound`: No parent. Inserting would fail on the foreign key anyway; saying so here distinguishes "the attempt is gone" from a constraint name.
- `if !childAppendable(billingcontract.AttemptState(locked.State)) {`: THE LOCKED STATE IS VALIDATED, not merely locked.

  The lock alone serialised the sequence allocation and said nothing about whether a child was allowed at all, so this method appended one to any parent in any state: an UNCERTAIN attempt whose hold the finalizer is resolving from evidence, a SETTLING one owned by a fence holder, or a SETTLED one whose financial statement is already written. A child is the record of a provider call, so appending one to those rows records an interaction that either nobody will account for or that arrives after the accounting closed.

  It belongs HERE rather than only in the coordinator because this is the write that holds the lock. A check made before the lock is a check made against a state the row may have left by the time the insert lands, and the database's own trigger then enforces the same rule against every other writer, including a repair command.
- `p.CallLeaseUntil, p.CallOwner,`: The lease the opening caller holds. Written with the child rather than afterwards: between the insert and a second statement the call would be takeable by anyone, which is the window the lease exists to close.

### `PostgresRepository.ClaimStaleProviderCall`

ClaimStaleProviderCall takes over an attempt's unresolved provider call.

ONE STATEMENT, and every condition for a lawful resume is in the WHERE clause:

- state = 'DISPATCHING' — only an UNRESOLVED call can be resumed. A resolved child's outcome is recorded, and calling the provider again under its key would be a second interaction wearing the first one's identity.
- call_lease_until \<= :now — the owner's lease has run out, so no caller can still be waiting on the response. This is the whole exclusion: two retriers racing here both hit the same row, Postgres serialises them, and the winner's refreshed lease is what the loser's predicate then fails against.
- provider_key = :provider — a child committed for another provider carries a request key minted for somebody else, and the annotation afterwards would file this provider's request id against that provider's evidence.
- provider_request_key IS NOT NULL — with no key there is nothing to resume that could keep the provider from billing twice.

A NULL lease is claimable. It means no owner was ever declared, and the alternative — a child nobody can resume — leaves the interaction permanently unrecoverable, which is strictly worse than one extra takeover.

Zero rows is not a failure: it is "not yours", and the caller composes the reason from the child it has already read.

- `return nil, false, nil`: More than one would mean two unresolved children for one attempt, which the schema's partial unique index makes impossible; zero is the ordinary refusal.

### `PostgresRepository.RecordProviderOutcome`

RecordProviderOutcome resolves a child committed before its call.

The predicate requires the child to still be DISPATCHING. A child never returns to that state, so this makes the write exactly-once: a retried annotation matches zero rows rather than overwriting a resolution, and the pricing snapshot and request key committed before the call cannot be touched at all — they are the evidence the call was made under.

- `return fmt.Errorf("billingattemptrepo: no DISPATCHING provider child %d for attempt %s "+`: Either the child does not exist, or it has already resolved. Both are reported, because a settlement path that silently accepted "already resolved" would not notice it had annotated nothing.

### `PostgresRepository.ListProviders`

ListProviders returns an attempt's children in sequence order.

### `childAppendable`

childAppendable reports whether a parent in this state may gain a provider child.

The set is exactly the states where a provider call may be issued or is still unresolved: ADMITTED (the call is about to be issued in this transaction), DISPATCHING and PROVIDER_ACCEPTED (a fallback appends a successor, AT-13). Everything else is excluded for a reason of its own:

- CREATED / LIMIT_RESERVED — no admission, so no authorization; a provider call from here is unmetered spend.
- UNCERTAIN — the finalizer is resolving the hold from the evidence that already exists (AT-34), and a new child adds evidence after it read.
- SETTLING — owned by a fence holder; an outside write into the evidence it is reading is the second unfenced writer AT-I11 excludes.
- SETTLED / CANCELLED — terminal. The financial statement is written, so a provider interaction recorded now is one nothing accounts for (AT-I1).

### `ownerOf`

ownerOf renders the claim owner for an error message.

### `maxLastErrorBytes`

maxLastErrorBytes bounds what goes into last_error.

The column is text, so this is not about the database: a joined multi-error from a failed compensation can carry several wrapped transport errors, and an unbounded one makes the operator queue unreadable and bloats every row read.
