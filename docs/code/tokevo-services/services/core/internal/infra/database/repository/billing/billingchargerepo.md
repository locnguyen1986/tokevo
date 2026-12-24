# tokevo-services/services/core/internal/infra/database/repository/billing/billingchargerepo

## repository.go

Package billingchargerepo implements the ADR-0002 AT-19 charge-outbox port for PostgreSQL.

Append joins the caller's ambient transaction, which is what makes the outbox an outbox: the resolution, the usage row, the limit finalize and the envelope all commit together (AT-17). A row that could commit without its cause is not an outbox, it is a second source of truth that can disagree with the first.

Every other method is the DISPATCHER's, and each one is fenced on the claim generation the caller holds. That is not the same protection Append needs: a dispatcher's transaction is one row and one send, and what has to be excluded is a SECOND WORKER that took over the claim while the first was mid-flight — which no transaction can prevent, because the send happens outside it.

### `PostgresRepository`

PostgresRepository implements billingcharge.Repository.

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the transaction-aware handle.

### `maxLastErrorBytes`

maxLastErrorBytes bounds what is stored from a peer's error text.

It is duplicated from the sibling repositories rather than shared, matching what the tree already does: a peer that answers with a megabyte of HTML would otherwise put it in a column an operator reads, and the truncation belongs next to the write that could overflow.

### `PostgresRepository.Append`

Append writes one envelope in the caller's ambient transaction.

A DUPLICATE ON execution_id IS ErrAlreadyQueued, not a generic constraint failure. AT-I11 makes one envelope per attempt structural (the primary key), so a second Append is a writer that LOST a race — an ordinary outcome the settle transaction answers by aborting, which leaves the winner's envelope in place. Reporting it as an internal error would make the loser retry, and a retry that keeps failing looks like a broken database rather than a resolved race.

- `res := r.conn(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "execution_id"}}, DoNothing: t...`: ON CONFLICT DO NOTHING plus a row count, rather than letting the unique violation surface: the violation is what a duplicate LOOKS like, and turning it into a typed sentinel here is what lets the caller tell a lost race from a broken database.

### `PostgresRepository.ClaimBatch`

ClaimBatch atomically claims up to `limit` due rows and returns them.

ONE STATEMENT, and the shape matters. `FOR UPDATE SKIP LOCKED` alone serialises one PASS, and the pass ends when the transaction commits — so two replicas whose passes do not overlap in time will both pick up the same row and both send it. The CLAIM is what makes the exclusion outlive the transaction, and it EXPIRES so a worker that dies mid-send does not park the row forever.

The claim is NOT the delivery guarantee. Exactly-once is billing's, from the idempotency of the resolution operation on charge_event_id (AZ-12); the claim only stops two workers doing the same work at the same time. A claim that tried to be the guarantee would have to be released before the send (duplicate) or after it (lost), which is the same argument the deposit inbox makes.

The generation is BUMPED on every claim, which is what makes the subsequent writes fenced: a worker holding generation N whose claim was taken over by generation N+1 matches zero rows and knows it must not record anything.

- `if _, dlErr := r.DeadLetter(ctx, rows[i].ExecutionID, rows[i].ClaimGeneration,`: A row whose stored envelope will not decode is NOT skipped silently: it is a money message nobody can send, and skipping it would leave the hold standing with nothing in any log. It is dead-lettered on the spot, with the decode error as the reason, so it appears in the DLQ where a human looks rather than in a batch that quietly shrank.

### `PostgresRepository.MarkDelivered`

MarkDelivered records a billing 2xx, fenced on the claim generation.

A worker whose lease expired and was re-claimed by another matches zero rows and is told so. It MUST NOT retry: its send may have been the losing duplicate, and marking the row delivered would tell the reconciler a message landed that this worker cannot prove landed.

### `PostgresRepository.RecordFailure`

RecordFailure advances the backoff and releases the claim, fenced the same way.

The claim is RELEASED rather than left to expire, so the next pass can pick the row up as soon as its backoff elapses. Leaving it would make the effective retry delay `max(backoff, claim lease)`, which silently lengthens every schedule an operator reads off the row.

### `PostgresRepository.DeadLetter`

DeadLetter parks the row, fenced the same way.

IT RAISES THE CLAIM GENERATION as well as setting the terminal columns, which is the difference between clearing a claim and INVALIDATING it. It matters most on the OPERATOR path: Ops.Repair parks using the generation it just read, and a dispatcher whose send was already in flight still holds that same value — so without the raise its stale write would still match, and it could resurrect the row's dispatch state after an audited decision to stop it. Neither the repair log nor the claim history would then explain the resulting state.

- `reason = "dead-lettered with no reason recorded"`: The table CHECK ties `dead_lettered_at` and a non-empty reason together, so an empty one would roll back rather than park. A parked row with no reason would also be the worst kind of DLQ entry: an operator can see it is stuck and not why.

### `PostgresRepository.Get`

Get reads one row.

- `return nil, nil`: ABSENT IS NOT AN ERROR. An attempt with no envelope is a settlement problem rather than a delivery one, and the reconciler reports it as AT-I11 — so the caller distinguishes it rather than treating it as a failed read.

### `PostgresRepository.Requeue`

Requeue moves a dead-lettered row back into the queue.

IT IS NOT FENCED on a claim generation, and that is deliberate: a dead-lettered row holds no claim (parking releases it), so there is no holder to exclude. What it IS conditioned on is `dead_lettered_at IS NOT NULL AND dispatched_at IS NULL` — so a live row cannot have its backoff reset by an operator who thought it was parked, and a delivered one cannot be resurrected.

The attempt counter is RESET, because the schedule an operator redrives into should start from the base rather than from the cap the previous failures reached. The last error is KEPT: it is why the row was parked, and clearing it would lose the only record of that once the redrive succeeds.

### `PostgresRepository.PendingCount`

PendingCount is the backlog of outstanding resolutions.

### `PostgresRepository.OldestPendingAge`

OldestPendingAge is how long the oldest outstanding resolution has been waiting.

TWO FIGURES RATHER THAN ONE, and this is the second: a backlog of ten thousand young rows is a throughput problem, and a backlog of ONE row three hours old is a stuck resolution — a customer's hold standing on the billing side — and an alert that can only see the count will not fire on the second.

It measures from `created_at` rather than from `next_attempt_at`, because the question is how long the MONEY has been unresolved, not how long until the next try.

- `var oldest sql.NullTime`: sql.NullTime rather than \*time.Time, and that is a bug the settlement e2e caught: MIN() over an empty set is NULL, and gorm cannot scan a NULL into a \*\*time.Time — so on an EMPTY outbox this read failed. The failure is swallowed by the dispatcher's observe() (the backlog is observability, the delivery is correctness), which is exactly what made it invisible: the lag gauge simply stayed at zero forever, including once the backlog was real.

### `PostgresRepository.DeadLetterCount`

DeadLetterCount is the standing depth of the DLQ.

It is reported every pass, unlike the per-row page that fires once on entry: an alert that repeats forever about a condition only a human can change gets filtered, but a DEPTH that stays above zero is exactly what should keep showing on a dashboard.
