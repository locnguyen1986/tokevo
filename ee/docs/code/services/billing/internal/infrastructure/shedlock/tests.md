# ee/services/billing/internal/infrastructure/shedlock: tests

## shedlock_test.go

### `TestOnlyOneHolderAtATime`

TestOnlyOneHolderAtATime is the property the whole file exists for.

These jobs contact a payment provider, so two replicas running one sweep is twice the provider calls and two chances to race on a deposit row. Losing the lease must be a plain `false` rather than an error, because on an N-replica deployment N-1 replicas lose it every tick — a caller that logged that as an error would page on normal operation.

- `got, err = b.Acquire(ctx, "other-job", time.Minute, lockNow)`: A different job name is a different lease.

### `TestExpiredLeaseIsReclaimable`

TestExpiredLeaseIsReclaimable is the crash-recovery half of `atMostFor`.

A pod that dies holding a lease releases it when the lease expires rather than when someone notices. Without this, one crash takes a background job out of service until a human intervenes.

- `if got, _ := b.Acquire(ctx, "job", time.Minute, lockNow.Add(29*time.Second)); got {`: Still held one second before expiry.
- `if got, err := b.Acquire(ctx, "job", time.Minute, lockNow.Add(30*time.Second)); err != nil || !got {`: Reclaimable at expiry. The predicate is `lock_until <= now`, so the exact boundary belongs to the reclaimer — a strict `<` would leave a one-clock-tick window where nobody can hold the lease.

### `TestReleaseHoldsForAtLeastFor`

TestReleaseHoldsForAtLeastFor pins the second window.

Every replica's scheduler fires at the same instant, so without `atLeastFor` a job that completes in 200ms is immediately re-runnable and the next replica to wake up runs it again. The release therefore does NOT delete the row and does not set the expiry into the past.

- `finished := lockNow.Add(200 * time.Millisecond)`: The job finished in 200ms; the hold is 30s from ACQUISITION.

### `TestReleaseOfALongRunningJobIsImmediate`

TestReleaseOfALongRunningJobIsImmediate pins the other side of the same formula: a job that ran LONGER than `atLeastFor` is releasable at once.

`max(acquiredAt + atLeastFor, now)` is what makes both true; a bare `acquiredAt + atLeastFor` would put the expiry in the PAST for a long job, which is harmless, while a bare `now + atLeastFor` would punish a slow job by delaying its next run by the full window on top of its own duration.

- `finished := lockNow.Add(5 * time.Minute)`: far longer than atLeastFor

### `TestReleaseIsOwnershipChecked`

TestReleaseIsOwnershipChecked pins that a replica whose lease already expired cannot shorten the new holder's lease on its way out.

- `takeover := lockNow.Add(time.Second)`: `b` takes over after expiry.
- `if err := a.Release(ctx, "job", time.Second, lockNow, takeover); err != nil {`: The stale holder tries to release. It must not affect `b`'s lease.

### `TestReleaseIsFencedToItsOwnAcquisition`

TestReleaseIsFencedToItsOwnAcquisition is the gap the owner check alone leaves.

`locked_by` is a hostname, and a hostname is reused: across a pod restart, and by a single replica overlapping ITSELF when a run exceeds `atMostFor`, loses the lease, and only then reaches its deferred release. In both cases the stale releaser's `locked_by` still matches, so an owner-only predicate lets it shorten a lease it no longer holds — and the job then runs twice against a payment provider.

`locked_at` is the acquisition token that closes it: Acquire already writes it, and a second acquisition carries a different one even from the same host.

- `if got, _ := a.Acquire(ctx, "job", time.Second, lockNow); !got {`: The slow run takes the lease...
- `retake := lockNow.Add(time.Second)`: ...it expires, and the SAME host takes it again for a long window (a restart, or the next tick of a replica whose previous run is still in flight).
- `if err := a.Release(ctx, "job", time.Second, lockNow, retake); err != nil {`: Now the slow run finishes and releases, carrying its OWN acquisition time.
- `if err := a.Release(ctx, "job", time.Second, retake, retake.Add(time.Minute)); err != nil {`: And the CURRENT acquisition can still release normally, so the fence has not made the lease unreleasable.

### `TestGuardedRunsExactlyOneOfManyRacers`

TestGuardedRunsExactlyOneOfManyRacers is the API the workers actually use.

### `TestGuardedReturnsTheJobsError`

TestGuardedReturnsTheJobsError pins that a job failure reaches the caller while the lease is still released — the deferred release must not swallow it.

- `var until time.Time`: The lease was still released, so the next tick can run.

### `TestGuardedReleasesEvenWhenTheContextIsCancelled`

TestGuardedReleasesEvenWhenTheContextIsCancelled pins the reason the release uses a FRESH context.

SIGTERM during a sweep cancels the job's context. A release on that context would be a no-op, leaving the lease held for its full `atMostFor` — which turns every rolling restart into a window where the job does not run at all.

- `cancel()`: the job is interrupted mid-flight
- `if until.After(lockNow.Add(time.Minute)) {`: If the release had used the cancelled context, lock_until would still be the full 10-minute atMostFor.

### `TestNewRejectsAMissingPool`

TestNewRejectsAMissingPool and the owner fallback: an unnamed owner takes the hostname, which is what a container gives you for free and is what makes `locked_by` useful in an incident.

### `TestAcquireValidatesItsArguments`

TestAcquireValidatesItsArguments pins that a nonsense lease is refused rather than producing a lock that expires in the past.
