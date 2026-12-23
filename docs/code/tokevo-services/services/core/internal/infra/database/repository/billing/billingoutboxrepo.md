# tokevo-services/services/core/internal/infra/database/repository/billing/billingoutboxrepo

## repository.go

Package billingoutboxrepo implements the lifecycle-outbox ports for PostgreSQL.

Append and Next both join the caller's ambient transaction (via transaction.Database), which is what makes the outbox an outbox: the lifecycle fact, its ordering version, and the org write that caused them all commit together. A row that can commit without its cause is not an outbox, it is a second source of truth that can disagree with the first.

### `billingOutboxDispatchLockID`

billingOutboxDispatchLockID keys the advisory lock that serializes dispatch across core replicas. Distinct from authSyncDispatchLockID: the two outboxes drain independently, and sharing a key would make a slow billing dispatch block auth's membership facts.

### `PostgresRepository`

PostgresRepository implements both the outbox and the version allocator.

### `NewPostgresRepository`

NewPostgresRepository binds the repository to the transaction-aware handle.

### `PostgresRepository.Next`

Next allocates the subject's next version (BS-11a).

One statement: an UPSERT that inserts version 1 for a new subject and increments under a row lock for an existing one, returning the value it assigned. A read-then-write would let two concurrent lifecycle changes on one org read the same version and both write it — and two events sharing a version are two facts a consumer cannot order, which BS-16a resolves by discarding one.

It runs in the CALLER's transaction on purpose. A version allocated in its own transaction and then lost to the caller's rollback leaves a permanent gap in the subject's sequence, and a gap is indistinguishable to a consumer from an event that was produced and dropped.

- `return 0, platformerrors.NewError(ctx,`: Defence in depth: the statement above cannot return zero, so a zero here means the scan did not bind — and an event carrying version 0 can never satisfy BS-16a, so it would be silently discarded forever.

### `PostgresRepository.Append`

Append inserts the lifecycle fact.

### `PostgresRepository.ClaimBatch`

ClaimBatch takes ownership of due, undelivered events.

Ordered by id, which is the insertion order and therefore per-subject event order too, since the version is allocated in the same transaction as the insert. Delivering a subject's events out of order is survivable — BS-16a's version check makes the consumer discard the stale one — but it costs the consumer a state it then has to reach by another route, so in-order delivery is worth the ORDER BY.

### `PostgresRepository.MarkDispatched`

MarkDispatched records acknowledgement. Called only on a billing 2xx.

- `return nil`: Zero rows means someone else already delivered it. That is not an error: delivery is at-least-once by design (BS-17), so a concurrent duplicate is a normal outcome rather than a fault.

### `PostgresRepository.RecordFailure`

RecordFailure advances the backoff without marking the event delivered.

The event stays pending on purpose. A lifecycle fact billing never learns is a subject whose state is permanently wrong — an archived org still admitting requests, or a deleted one whose wallet never froze — so there is no give-up-and-drop path here. Persistent failures surface through the pending backlog and the stored last_error.

### `PostgresRepository.PendingCount`

PendingCount reports the backlog for the lag SLO.

### `PostgresRepository.WithDispatchLock`

WithDispatchLock serializes dispatch across replicas, mirroring authsyncoutboxrepo.WithDispatchLock. The lock is transaction-scoped so it can never leak on a crashed or returned connection.

### `PostgresRepository.UnreportedOrganizations`

UnreportedOrganizations compares each organization with the last fact recorded about its existence or archival. Public ids of another shape cannot be billing subjects and are left out.
