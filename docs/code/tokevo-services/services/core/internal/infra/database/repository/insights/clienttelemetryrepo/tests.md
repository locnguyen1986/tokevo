# tokevo-services/services/core/internal/infra/database/repository/insights/clienttelemetryrepo: tests

## p5_capture_chunk_pg_test.go

### `p5CaptureChunkEvents`

p5CaptureChunkEvents spans more than two 500-row capture statements while staying inside the service's 2,000-record export cap.

### `TestP5CaptureLargeBatchPostgres`

TestP5CaptureLargeBatchPostgres pins the capture/pending result for one large accepted export, including a pre-existing capture conflict inside the batch and a full replay. It asserts outcomes only, so it holds for both the per-prompt and the batched capture paths; statement counts are logged.

- `p5CaptureAssertSession(t, db, scope, "chunk-a", 401, 401, 0, 1+400)`: 401/400/400 accepted prompts; the conflicting event 600 lands in chunk-a and must not add pending work for the capture it did not store.

## p5_capture_path_pg_test.go

### `p5CaptureTestDB`

These fixtures are deliberately opt-in, serial and database-local. Verify the actual database before AutoMigrate or any fixture mutation; never create roles.

### `p5CaptureOK`

- `t.Fatalf("%s failed: error_type=%T", operation, err)`: Do not render DSNs, SQL parameters, prompt text or PostgreSQL row details.

### `newP5CaptureWriteProbe`

GORM executes repository Raw(...).Scan writes through the Row callback and repository Exec writes through the Raw callback. Registering both after the database operation counts statements that actually reached PostgreSQL and lets the fixture inject an error after a stage write, without changing Repository or production SQL. The callback is active only around one ingest.

### `p5CaptureSnapshot`

Snapshot complete rows, not just totals: a rollback must also restore time, metadata and summaries. Never print the serialized rows in diagnostics.

### `TestP5CaptureAcceptedReplayPostgres`

- `batch[0].Scope = p5CaptureScope(p5CaptureOrgTwo, p5CaptureUserTwo, "", 0)`: untrusted input is overwritten
- `batch = append(batch, batch[0])`: Identical duplicates only. Different-payload, same-ID trace enrichment is a separate pre-existing byID-selection risk, not part of this baseline.

### `TestP5CaptureOptInAndConsumedReplayPostgres`

- `p5CaptureAssertSnapshot(t, db, before)`: opt-in is never retroactive
- `p5CaptureOK(t, db.Exec("DELETE FROM client_prompt_captures WHERE event_id=?", p5CaptureOwnedID(t, scope, on...`: Simulate consumed capture state without invoking a model or summary code.

### `TestP5CaptureAtomicFailurePostgres`

- `p5CaptureIngest(t, service, scope, batch)`: rollback leaves the export retryable

### `BenchmarkP5CapturePathPostgres`

BenchmarkP5CapturePathPostgres is intentionally opt-in and paired-capable: run the same selector before and after an authorized runtime change. The callback reports statement classes rather than claiming a latency result.

### `TestP5CaptureFixtureGuard`

- `if p5CaptureMaxEvents > clienttelemetry.MaxRecords || p5CaptureMaxEvents > 200 {`: Pure fixture geometry guard; no database or subprocess calls.

## repository_pg_test.go

### `TestToolInferenceTotalsAndGroupsPostgres`

Exercise PostgreSQL grouping sets and GORM scanning without financial writes. This temporary query fixture shadows token_usage on this transaction only.
