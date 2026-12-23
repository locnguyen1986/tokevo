# tokevo-services/services/core/internal/infra/usagejournal: tests

## db_measure_pg_test.go

### `TestPGJournalMeasure`

TestPGJournalMeasure reports intake latency and drain throughput of the database journal against the file journal on the same machine. It asserts only completeness; the numbers are for the rollout review. Opt-in on top of the fixture gate: TOKEVO_TEST_JOURNAL_MEASURE=1.

- `const reserved = 500`: Entries carrying a reservation settle one transaction each after the batch persist (both journals finalize per entry).

## db_pg_test.go

PostgreSQL tests for the shared usage journal driven by the real usagetracking replay, the real token_usage writer and the real usage-limit finalizer. Opt-in, serial and database-local: the DSN must name the disposable tokevo_perf531_tests database, the actual database is verified before AutoMigrate or any mutation, every test runs in a random schema dropped on cleanup, every id is synthetic and no role is created. Run them only with TOKEVO_TEST_ALLOW_PIPELINE_FIXTURES=1.

### `pgJournalOK`

- `t.Fatalf("%s failed: error_type=%T error=%s", operation, err, strings.ReplaceAll(err.Error(), os.Getenv("TO...`: Do not render DSNs or SQL parameters.

### `pgJournalRig.reserve`

reserve admits one request against the seeded policy and returns its group.

### `hookRepo`

hookRepo wraps the real token_usage writer. before fails a call without writing; after fails it AFTER the rows were written inside the journal's transaction (a crash before commit).

### `countingFinalizer`

countingFinalizer counts finalizations per group around the real one.

### `intake`

intake submits through a service so events are normalized exactly as in production before Put.

### `replayOnce`

replayOnce runs exactly one durable replay tick: Start replays immediately, Stop waits for it.

### `TestPGJournalReplayPersistsExactValuesAndAcknowledgesAtomically`

- `` require.Equal(t, "0.000123456789", rig.str(t, `SELECT payload->>'CostUSD' FROM usage_journal_entries WHERE ... ``: The payload keeps money as an exact decimal string.

### `TestPGJournalCrashBeforePersistCommitLeavesTheEntryIntact`

- `crashing := &hookRepo{Repository: rig.repo, after: func([]*tokenusage.TokenUsage) error { return errors.New...`: The rows are written inside the journal transaction, then the process "dies" before commit (every attempt of the ladder).
- `time.Sleep(20 * time.Millisecond)`: past the 2ms backoff

### `TestPGJournalCrashAfterPersistBeforeSettleSettlesOnceOnTakeover`

- `lease, entries, err := dying.Claim(context.Background(), 10)`: Replica A claims and commits the persist step, then dies before Settle.
- `b := rig.journal(t, "replica-b", DBConfig{}, nil)`: Before the lease expires nobody else may take it.
- `held, err := dying.Settle(context.Background(), lease, entries[0].ID, func(context.Context) error {`: The dead replica's late Settle finds nothing it holds.

### `TestPGJournalExpiredLeaseIsTakenOverAndTheOldOwnerIsFenced`

- `called := false`: The stalled replica wakes up while the successor holds the entries: it must neither write, settle, fail nor release them.

### `TestPGJournalDuplicateExecutionIDIsOneEntryAndOneRow`

- `replayOnce(j, rig.repo, nil, 10)`: Redelivered after its first copy was already persisted and deleted.
- `group := rig.reserve(t)`: Reservation-only events (no usage row, no execution id) get distinct keys.

### `TestPGJournalOutageFallsBackToFileAndDrainsIntoTheTable`

- `tx := rig.db.Begin()`: Hold the table so the insert cannot finish within PutTimeout.
- `up := rig.journal(t, "replica-up", DBConfig{}, fallback)`: Recovery on another replica (or the same one after restart): DrainAll at startup, twice to prove the move is idempotent.

### `TestPGJournalPoisonIsIsolatedBackedOffAndDeadLettered`

- `calls := repo.callCount()`: Not due yet: a tick neither claims nor counts it.
- `` require.NoError(t, rig.db.Exec(`UPDATE usage_journal_entries SET dead_lettered_at = NULL, attempts = 0, nex... ``: The operator requeue documented in usage-metering.md.

### `TestPGJournalClaimOrderIsDueFirstThenFIFO`

- `` require.NoError(t, rig.db.Exec(`UPDATE usage_journal_entries SET next_attempt_at = created_at WHERE id = ?`... ``: Once due again it is the oldest due entry and comes first.

### `TestPGJournalClientTelemetryNeverEntersUsage`

- `pgJournalOK(t, fallback.Put(otlp), "legacy file entry")`: A legacy file journal may still hold OTLP records: drained dead-lettered.

## p5_journal_crash_test.go

Failure-path tests for the file journal against the real usagetracking replay loop: a crash between persistence and Ack, corrupt and half-written files, Ack idempotency, intake failure and Pending's page order.

### `p5Finalizer`

p5Finalizer settles each reservation group at most once, as the status='reserved' filter in usagelimitsrepo.FinalizeReservationGroup does.

### `p5CrashingJournal`

p5CrashingJournal persists nothing on Ack: the process "dies" after the usage row was written and the reservation settled, before the file is removed.

### `TestP5JournalCrashBetweenPersistAndAckRecoversOnce`

- `first.Start()`: durableLoop replays once immediately
- `require.Equal(t, map[string]int{"a": 2, "b": 2, "c": 2}, finalizer.calls)`: Observed: the finalizer is invoked again on re-delivery; the effect stays single only because finalization is idempotent.

### `TestP5JournalCorruptEntryDoesNotStarveReplay`

- `require.NoError(t, os.WriteFile(filepath.Join(dir, names[1]), []byte("{not json"), 0600))`: Corrupt the second entry in name order.

### `TestP5JournalHalfWrittenPutIsInvisibleAndKept`

- `tmp := filepath.Join(dir, ".pending-123456")`: A crash inside Put leaves only the temp file; Put never returned success, so the caller never transferred ownership of the event.
- `require.NoError(t, err)`: Observed: orphaned temp files are neither replayed nor cleaned up.

### `TestP5JournalIntakeFailureKeepsOwnershipWithCaller`

- `require.NoError(t, os.RemoveAll(dir))`: the volume vanished after boot

### `TestP5JournalPendingPageOrder`

Pending's page order is the precondition for the replay-stall defect pinned in usagetracking TestP5JournalSlowPoisonsCanStallReplay: when the backlog fits in one page, every tick sees the same order, so the same poison leads it.

## replay_test.go

### `TestServiceRestartReplaysDurableIntakeBeyondBufferCapacity`

- `for i := 0; i < 20; i++ {`: Simulate a process exiting after acceptance, before any worker starts.
