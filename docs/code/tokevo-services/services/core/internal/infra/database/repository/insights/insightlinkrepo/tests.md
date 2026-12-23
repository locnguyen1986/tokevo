# tokevo-services/services/core/internal/infra/database/repository/insights/insightlinkrepo: tests

## p5_link_cursor_pg_test.go

The scan cursor against PostgreSQL. A quiet tick reads only ids above the floor; these prove it never loses a row: ids that commit out of order (a real open transaction), backdated rows, Insights switched on and off, a backlog larger than one tick, and links deleted after the row was examined. Time is moved by ageing the stored cursor, never by sleeping.

### `p5CursorElapse`

p5CursorElapse moves the stored cursor's clock back: the commit slack (pending) and/or the full-rescan interval (full) have passed.

### `p5CursorSettle`

p5CursorSettle lets the slack pass and ticks until the floor reaches the highest committed id (at most two promotions), without a full rescan.

### `TestP5LinkCursorQuietTickReadsAboveTheFloorPostgres`

- `if got.total() != 6 || got.writeStmts["insights_link_cursor"] != 0 {`: Lock, unlock, scan state, Unlinked above the floor, Stale, Sweep; the unmoved cursor is not rewritten.
- `` p5LinkOK(t, db.Exec(`DELETE FROM insights_link_cursor`).Error, "drop cursor") ``: Deleting the cursor only costs a full scan.

### `TestP5LinkCursorOutOfOrderCommitsPostgres`

Ids are drawn before their transaction commits. A row whose id is below a visible one but whose transaction is still open is not lost: committed within the slack it is read by the next incremental scan; committed after the floor passed it, by the next full rescan.

- `txA := db.Begin()`: Within the slack: A draws an id, B draws a higher one and commits first.
- `txC := db.Begin()`: Past the slack: C stays open while D commits and the floor moves past both.

### `TestP5LinkCursorBackdatedRowsPostgres`

A new id with an old created_at (a late batch, a replay) is above the floor, so the next incremental tick reads it; a row older than the retention is never read, as before.

### `TestP5LinkCursorOptInTogglesPostgres`

Switching Insights on changes the opt-in fingerprint: the next tick is a full scan and backfills the organization's rows below the floor. Off is a change too, so off-then-on backfills what arrived while it was off.

- `p5CursorSettle(t, db, svc)`: the floor moves past the skipped row

### `TestP5LinkCursorBacklogPostgres`

A backlog larger than one tick's budget leaves the cursor as it was until it drains, in full and in incremental mode.

### `TestP5LinkCursorCascadedLinkIsRelinkedByRescanPostgres`

A link deleted after its row was examined (client_sessions ON DELETE CASCADE) is below the floor: the incremental tick does not see it, the periodic full rescan re-links it.

## p5_link_lock_release_pg_test.go

### `p5LinkLockObserver`

Pin the observer BEFORE the tick so it cannot borrow the lock-owning session from the pool: PostgreSQL session locks are reentrant on their owner.

### `p5LinkLockReleasedWithin`

A discarded client connection cannot be reused, but its close does not wait for PostgreSQL to process the disconnect and release session advisory locks. Bound only that server-side teardown wait; a leaked live session must fail.

- `unlockCtx, unlockCancel := context.WithTimeout(context.Background(), time.Second)`: The successful probe owns a lock too; release it even if its wait expired.

### `TestP5LinkDiscardReleasesSessionPostgres`

- `release := p5LinkHold(t, db)`: Negative control: waiting must not report success while another live session still owns the lock, or a pool leak would be hidden by the helper.
- `_ = negativeObserver.Close()`: Reaching the deadline can cancel an in-flight query and close this observer in pgx. Never reuse it for the positive release assertions.
- `discard(r.db)`: Force the same fallback used when cancellation makes unlock impossible.

## p5_link_probe_test.go

### `TestP5LinkProbeClassifiesReconcilerStatements`

The profile probe's classifier runs without a database: it must attribute the reconciler's statement shapes to the right class and tables.

## p5_link_profile_pg_test.go

Baseline: what one RunOnce tick costs the database at fixed synthetic sizes, by statement class and table. Measurement only — cadence, lookback, batch size and SQL are deliberately untouched.

### `p5LinkTables`

p5LinkTables are the relations the reconciler reads or writes.

### `p5LinkClassify`

p5LinkClassify reports the tables a statement writes (INSERT/UPDATE/DELETE targets, including inside a CTE) and the known tables it mentions. A statement with no write target is a read.

### `p5LinkProbeStats.readStmts`

- `readStmts     map[string]int`: read statements mentioning the table

### `p5LinkProbeStats.writeStmts`

- `writeStmts    map[string]int`: write statements targeting the table

### `p5LinkProbeStats.rowsWritten`

- `rowsWritten   int64`: RowsAffected of Exec writes (CTE writes via Scan report 0)

### `newP5LinkProbe`

Same mechanism as clienttelemetryrepo's p5CaptureWriteProbe: Raw(...).Scan runs through the Row callback and Exec through the Raw callback; hooking both after execution counts statements that reached PostgreSQL. BEGIN and COMMIT of Apply/Sweep transactions do not pass through these callbacks.

### `p5LinkProbe.observe`

- `affected := max(tx.RowsAffected, 0)`: Raw(...).Scan writes (data-modifying CTEs) report RowsAffected -1: unknown, not a negative count. Only Exec writes are counted.

### `p5LinkCountingRepo`

p5LinkCountingRepo counts repository calls and the rows each returns, so "rows returned" is exact without parsing result sets in the probe.

### `p5LinkCountingRepo.rows`

- `rows  map[string]int`: rows returned (lookups) or rows submitted (Apply)

### `p5LinkTupleStats`

p5LinkTupleStats is a best-effort pg_stat_user_tables snapshot (rows read by sequential and index scans, per table group). It needs PostgreSQL 15+ (pg_stat_force_next_flush) and a single pooled connection so the backend that ran the tick is the one whose pending counters are flushed.

- `type p5LinkTupleStats map[string][2]int64`: table → {seq_tup_read+idx_tup_fetch, seq_scan}

### `p5LinkSeedProfile`

p5LinkSeedProfile seeds `requests` metered rows over `owners` owners in two Insights-enabled organizations, spread over six hours with one 45-minute silence, and per owner one telemetry session over the first 90 minutes. Per ten requests: 1 request-ref (with its telemetry event), 2 session ids, 1 launch id with telemetry, 1 launch id without, 3 plain keyed, 1 unknown client, 1 without key.

### `p5LinkResetProfile`

p5LinkResetProfile returns the fixture to "nothing linked yet".

### `BenchmarkP5LinkRunOnceProfile`

BenchmarkP5LinkRunOnceProfile records one tick per phase:

```text
cold       — nothing linked: the backfill passes, re-evaluation and sweep;
steady     — immediately after a cold tick: nothing new, nothing stale,
             and the scan floor not yet promoted (still 0);
quiet      — nothing new with the scan floor at the ceiling (the commit
             slack elapsed and a later tick promoted it): the steady state
             of a deployment between full rescans;
rescan     — quiet, but the periodic full rescan is due;
reevaluate — every decision aged past the interval: the weak-link pass.
```

Run with -benchtime=1x; with larger counts each op re-prepares its phase outside the timer.

- `sqlDB.SetMaxOpenConns(1)`: one backend, so pg_stat counters can be flushed and attributed
- `` p5LinkOK(b, db.Exec(`UPDATE insights_link_cursor SET pending_at = pending_at - interval '1 hour'`).Error, "... ``: The slack elapses; the next tick promotes the floor.

## p5_link_repository_pg_test.go

The Insights reconciler against real PostgreSQL. Opt-in, serial, database-local fixtures in the same shape as clienttelemetryrepo's p5CaptureTestDB: a dedicated database, a random schema dropped on cleanup, synthetic organization/user ids only, and no role creation.

### `p5LinkDisposable`

p5LinkDisposable admits only the databases kept for these fixtures: the shared tokevo_perf531_tests database, or a dedicated disposable perf_\* one.

### `p5LinkOK`

- `t.Fatalf("%s failed: error_type=%T", operation, err)`: Never render DSNs or SQL parameters.

### `p5LinkDecisionsSQL`

Decisions and rollups without timestamps the writer refreshes.

### `p5LinkAssertScope`

p5LinkAssertScope checks the invariant every tier must hold: a link and its target session belong to the request's own organization and user.

### `p5LinkSeedTiers`

p5LinkSeedTiers seeds one request per tier plus rows the reader must skip.

- `f.excluded = []int64{`: Never read: wrong source, non-numeric user, no organization, opted out.

### `TestP5LinkTiersAndRollupPostgres`

- `if !ok || otel.Source != "mixed" || otel.LinkQuality != "request" || otel.MeteredRequests != 4 || otel.Mete...`: request + session + launch + window = 10+15 / 20+10 / 40 / 50.

### `TestP5LinkIdempotentRerunAndReevaluationPostgres`

- `probe := newP5LinkProbe(t, db)`: Immediate re-run: nothing unlinked, nothing decided before now−interval.
- `if got.total() != 6 || got.reads != 5 || got.writes != 1 || got.writeStmts["session_usage_links"] != 1 || g...`: A quiet tick is six statements: the single-owner lock and its release, the scan state (cursor and frontier), Unlinked, Stale and the Sweep DELETE (which runs, and opens a transaction, even with nothing to delete). A cursor that did not move is not rewritten.
- `` p5LinkOK(t, db.Exec(`UPDATE session_usage_links SET linked_at = linked_at - interval '10 minutes'`).Error, ... ``: Age every decision past the interval: the weak ones are re-evaluated and decided identically.
- `if stats.Linked != 0 || stats.Reevaluated != 7 || stats.Unchanged != 7 {`: session-api and launch-api (request-derived targets), window, gap-1, gap-2 (window), two none.
- `` if n := p5LinkCount(t, db, `SELECT COUNT(*) FROM session_usage_links WHERE linked_at > now() - interval '5 ... ``: The decision time still advances (the rotation moves on), but nothing else is written: not one client_sessions row, not even its timestamps.

### `TestP5LinkLookbackRetentionAndSweepPostgres`

- `sweptAt := now.Add(-95 * 24 * time.Hour)`: An aged-out request already linked to a telemetry session that carries its figures.
- `tel := p5LinkSession(t, db, p5LinkOrgOne, p5LinkUserOne, p5LinkKeyOne, "late", "", now.Add(-73*time.Hour), ...`: Late telemetry covering both requests: only the one inside the lookback moves.

### `TestP5LinkScopeIsolationPostgres`

- `shared := p5LinkSession(t, db, p5LinkOrgOne, p5LinkUserOne, p5LinkKeyOne, "shared-sess", "L-shared", base, ...`: Evidence exists only for organization one / user one.
- `` p5LinkOK(t, db.Exec(`UPDATE session_usage_links SET linked_at = linked_at - interval '10 minutes'`).Error, ... ``: Re-evaluation keeps the same walls.

### `TestP5LinkBacklogOrderAndGapContinuityPostgres`

- `if fmt.Sprint(perTick) != "[10 10 6 0]" || firstB != 3 {`: OBSERVED: one global oldest-first queue capped at Batch×MaxPasses rows per tick.
- `var rows []struct {`: Five passes over three ticks still built exactly one gap session.

### `TestP5LinkStaleReevaluationAfterOptOutPostgres`

Unlinked and Stale admit the same organizations: once an organization switches Insights off its links are left exactly as they are (the sweep ages them out) — neither re-evaluated nor its request-derived sessions rewritten.

- `` p5LinkOK(t, db.Exec(`UPDATE organizations SET enabled_features = enabled_features || '{"insights": true}'::... ``: Switching back on resumes both passes.

### `p5LinkHold`

p5LinkHold takes the reconciler's tick lock on a connection of its own, the way another core replica mid-tick holds it.

### `p5LinkLockFree`

p5LinkLockFree reports whether nobody holds the tick lock now, by taking and releasing it from a session of its own.

### `TestP5LinkTickIsSingleOwnerPostgres`

- `release := p5LinkHold(t, db)`: Another replica mid-tick: this one reads and writes nothing.
- `repo := NewRepository(db)`: Through Exclusive itself: a tick started while one is in progress skips.
- `boom := errors.New("boom")`: A failing or panicking tick still releases the lock.
- `observer := p5LinkLockObserver(t, db)`: Cancellation can discard the connection instead of confirming an unlock. Client close does not wait for the backend to process the disconnect, so observe bounded release from a session pinned before the tick starts.
- `if stats := p5LinkRun(t, svc); stats.Skipped || stats.Linked != len(f.ids) {`: Free again: the tick runs and links everything.

### `TestP5LinkConcurrentReplicasPostgres`

Concurrent replicas (smoke): of several ticks started together, those that overlap skip and every row is linked once. Whether the goroutines actually overlap is up to the scheduler; TestP5LinkTickIsSingleOwnerPostgres is the deterministic proof of the exclusion.

### `TestP5LinkGuardedWritesStillExtendPostgres`

A request that extends a request-derived session still widens it and rolls it up; the guarded upsert only skips rows it would leave unchanged.

- `` p5LinkOK(t, db.Exec(`UPDATE client_sessions SET metered_requests = 99, metered_cost_usd = 9 WHERE id = ?`, ... ``: Every touched session is still recomputed under unchanged links; only the write is skipped when nothing differs. A rollup that disagrees with the ledger (here forced; in production a figure that moved after the link) is rewritten by the next re-evaluation.
