# `token_usage` monthly partitions

The usage fact table `token_usage` is partitioned by month on `created_at` (UTC), so reads of recent
data skip cold history. The core baseline migration creates it partitioned, with partitions for the
current and the next month and a default partition.

## Maintenance

`UsagePartitionJob` (`services/core/internal/infra/jobs/usage_partition_job.go`) runs when core starts
and then daily. An advisory lock lets one replica at a time do the work.

- **Creating months.** It calls `ensure_usage_partition(timestamptz)` for the current and the next
  month. If the default partition already holds rows, the database refuses with
  `usage_partition_maintenance_required`, the job logs a warning, and the rows stay readable where they are.
- **Moving rows out of the default partition** is an operator step, never done by the job. Stop writes
  to `token_usage`, then run `SELECT relocate_usage_partition('<first day of the month>')` as the schema
  owner; the runtime role may not call it. It takes an exclusive lock on the table
  and rolls back if it waits more than 5 seconds or runs more than 60.
- **Retention.** Usage rows are never deleted. Reports and settlement checks read them as evidence, so
  `USAGE_RETENTION_DAYS` above `0` only logs `usage_retention_blocked`. Do not count on it to free space.
- **Client telemetry.** The same job deletes `client_telemetry_events` and `client_sessions` older than
  93 days.

When `token_usage` is not partitioned, the partition work stays idle and everything else keeps working.

Converting an existing unpartitioned table is not a supported procedure. The table carries integrity
triggers and a maintenance function whose signature depends on its row type, so PostgreSQL refuses a
simple table swap, and forcing one would silently remove the triggers. Write a migration that recreates
the function and every trigger.

## Keys and replays

A partitioned table must carry the partition key in every unique index, so the primary key is
`(id, created_at)` and the partial request index is `UNIQUE (request_id, created_at)`. Neither stops the
same event being stored twice under two timestamps.

The `guard_usage_identity` trigger does that. It claims one identity per event in
`usage_event_identities`: the execution id when there is one, otherwise source, user and request id. A
replay with the same evidence is dropped, whatever its `created_at`. A replay with different evidence
fails with `usage_identity_conflict`. A row with neither id is not deduplicated.
