# ee/services/billing/internal/infrastructure/shedlock

## shedlock.go

Package shedlock is the single-writer lease every billing background worker takes before it touches money.

The table was created by B1 precisely so B3 would add a worker rather than a migration. This is the runner.

\# The two windows, and why both exist

A lease has an `atMostFor` and an `atLeastFor`, ported from the donor's `cloud/lock/shedlock.go`:

- atMostFor bounds how long a HELD lease blocks others. It is the crash recovery: a pod that dies holding the lock releases it when the lease expires rather than when someone notices.
- atLeastFor bounds how SOON the job may run again after finishing. Every replica's scheduler fires at the same instant, so without it a job that completes in 200ms is immediately re-runnable and the next replica to wake up runs it again. That is not a correctness bug for an idempotent job, but it is a job running N times per tick on an N-replica deployment.

Dropping either one produces a working system with a specific bad property, which is why the donor carried both and this does too.

### `Lock`

Lock is a Postgres-backed lease over the `shedlock` table.

### `New`

New builds a Lock. `owner` is recorded in `locked_by` so an operator can see WHICH replica holds a lease; an empty owner falls back to the hostname, which is what a container gives you for free.

### `Lock.Owner`

Owner reports the identity recorded in acquired leases.

### `Lock.Acquire`

Acquire takes the named lease for at most `atMostFor`, or reports that somebody else holds it.

One statement, and the `WHERE` clause on the conflict branch is the whole mechanism: `ON CONFLICT DO UPDATE ... WHERE lock_until <= now` updates the row only when the existing lease has expired, so a live lease matches nothing, affects zero rows, and is reported as "not acquired" rather than as an error.

A failure to acquire is NOT an error, and keeping the two distinguishable matters: a caller that logged every contended tick at error level would page on the normal operation of a multi-replica deployment.

### `Lock.Release`

Release ends the lease, holding it for at least `atLeastFor` from `acquiredAt`.

It does NOT delete the row and does not set `lock_until` to the past. Both would make the job immediately re-runnable, which is the thing `atLeastFor` exists to prevent. The new expiry is `max(acquiredAt + atLeastFor, now)`, so a job that ran LONGER than atLeastFor is releasable immediately and a job that finished quickly is not.

The release is FENCED to the acquisition it belongs to: `locked_by` AND `locked_at` must both still match, so the statement can only affect the lease THIS call took.

`locked_by` alone is not enough, and the gap it leaves is reachable rather than theoretical. Every replica of a deployment runs the same jobs, and `locked_by` is a hostname — but a hostname is reused across a pod restart, and a single replica can also overlap itself: a run that exceeds `atMostFor` loses its lease, another acquisition takes it, and the slow run then reaches its deferred release. With only the owner check it would shorten (or, for the same-hostname case, silently reset) a lease it no longer holds, and the job would run twice against a payment provider.

`locked_at` is the acquisition token. It needs no new column because Acquire already writes it, and it is unique per acquisition in every way that matters: the value is the caller's own clock reading at acquisition, so a second acquisition — by anyone, including the same host — carries a different one.

Zero rows affected is therefore the ORDINARY outcome for a fenced-out releaser, not an error: it means somebody else holds the lease now, which is exactly what should happen and exactly what must not be undone.

### `Lock.Guarded`

Guarded runs `fn` under the lease, or returns (false, nil) when the lease is held elsewhere.

The release is deferred with a FRESH context derived from Background rather than from `ctx`. If it used `ctx`, a cancelled context — a SIGTERM during a sweep, which is the common case — would make the release a no-op and leave the lease held for its full `atMostFor`. That turns every rolling restart into a window where the job does not run.
