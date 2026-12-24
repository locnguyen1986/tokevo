# tokevo-services/services/core/internal/infra/database/repository/limits/trafficlimitrepo

## repository.go

### `Repository.Acquire`

Acquire admits one request against every bucket, or refuses it with the first bucket's refusal in key order. It is FOUR round trips whatever the bucket count: BEGIN, one statement taking the sorted advisory locks, one set-based statement that reads every bucket's state, decides, and writes only when nothing refused, then COMMIT. It used to be six statements per bucket (20 for 3 buckets, 26 for 4) under the same locks.

Why two statements and not one: in READ COMMITTED a statement's snapshot is taken when it starts. The counts must be read AFTER the locks are held, or a replica that committed while this one waited on a lock would be invisible (a stale CTE). So the locks are their own statement, and the decision statement starts once they are granted, exactly as the per-statement reads did before. The semantics are unchanged: the same lock order, the same per-bucket check order (cooldown, then concurrency, then rate), the same first refusal in sorted key order, the switches suppressing the refusal only, and no write at all when anything refused.

- `` if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(k,731)) FROM unnest(?::text[]) AS k`, keyA... ``: unnest emits the (sorted) array in order, so the locks are taken in key order, as the one-statement-per-key loop took them.

### `acquireStatement`

acquireStatement reads, decides and writes for every bucket in one statement. Each data-modifying CTE is guarded by NOT EXISTS (refusal), so a refused admission writes nothing; they all see the one snapshot taken after the locks, and they touch disjoint rows (expired leases and past windows are deleted, a new lease and the current window are written).

Parameters, in order: keys, concurrent, rpm, tpm, disable_cooldown, disable_concurrency, disable_rate (arrays in sorted key order), tokens twice for the rate check, then lease id, TTL seconds and tokens for the writes.

### `textArray`

textArray renders a Postgres text[] literal. Every element is quoted and its backslashes and double quotes escaped, so a scope key can hold any character without changing the array. Passed as one string parameter and cast in SQL, which keeps it independent of how the driver binds slices.
