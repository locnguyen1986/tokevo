# tokevo-services/services/core/cmd/backfill_model_offerings: tests

## completion_pg_test.go

### `newFixture`

newFixture migrates a schema with four active providers.

### `TestBackfillProcessesAKeyReorderedBeforeItPostgres`

A model reordered in the catalog admin before the backfill ran has a position on every offering. Completion is the backfill's own stamp, not the position, so the key is still processed: cost and sell versions, pricing_source manual, and the admin's order kept. A rerun writes nothing.

- `` f.exec(`UPDATE provider_models SET route_position = 1 WHERE id = $1`, dear) ``: The admin's reorder: the dearer offering first, the reverse of LegacySelect's order.

### `TestBackfillPositionedNewRowNeedsReconcilePostgres`

A row added after the backfill that already has a position (the catalog admin's map places it after its siblings) is not backfilled: the key needs -reconcile, and a manual price on it gets a manual cost.

### `TestBackfillSeedsTheDefaultFromARoutableOfferingPostgres`

The default sell price is seeded only from an offering inference can route to: a priced offering on a disabled provider, or a paused one, that ranks first is passed over, and keeps its own price as an override.

- `` f.exec(`UPDATE providers SET deleted_at = now() WHERE id = $1`, f.provider[3]) ``: A soft-deleted provider serves nothing, whatever its active flag.
- `cOnly := f.catalog("acme/disabled-only", true)`: Its only priced offering is on the disabled provider: no default.

### `TestBackfillKeepsAMirroredSellEditsCostLegacyPostgres`

A sell edit made in the catalog admin before the backfill reached its key marks the offering pricing_source manual and, before cutover, keeps a legacy cost equal to the new price (mirrorOffering). That manual mark is the mirror's, not an administrator's pre-#666 price, so the backfill keeps the legacy cost and creates no manual one, which would outrank the legacy cost and stop following later sell edits.

- `` f.exec(`UPDATE provider_models SET pricing = $1::jsonb, pricing_source = 'manual' WHERE id = $2`, price(per... ``: The pre-cutover sell edit's mirror: the price, the manual mark and a legacy cost equal to it.
- `old := f.row(1, "acme/edited", c, price(perRequest(30)), "manual", true)`: A price an administrator set before offerings existed: manual, with no cost yet.
- `` f.exec(`UPDATE offering_costs SET superseded_at = now() WHERE provider_model_id = $1 AND source = 'legacy' ... ``: A later pre-cutover sell edit moves the legacy cost, which stays the cost in effect: nothing outranks it.

## isolation_pg_test.go

### `TestBackfillTransactionsAreReadCommittedPostgres`

F1: the backfill writes price versions with plain SQL, so it must run at READ COMMITTED like the price repository, even when the server's default is REPEATABLE READ: an older snapshot could miss a version a repository writer committed before the backfill's locks.

## lock_order_pg_test.go

### `waitBlockedBy`

waitBlockedBy waits until a backend other than blocker is waiting on a lock blocker holds (pg_blocking_pids), bounded at 30 s.

### `TestBackfillAndAdminSellEditDoNotDeadlockPostgres`

A backfill of a key and an admin sell edit of its model run at once. The admin edit takes the model row FOR UPDATE, appends a sell version and then writes the offering's mirrored price (catalogadmin.AppendSellPrice's lock order). The backfill used to lock the key's offering rows first and then insert sell versions, whose foreign key needs the model row: each waited on the other and PostgreSQL aborted one with a deadlock. It now locks the model rows first, in id order, so it waits behind the edit, and both complete.

- `admin, err := db.Conn(ctx)`: The admin edit, on its own connection: the model lock first.
- `done := make(chan error, 1)`: The backfill of the key runs until it waits on a lock the edit holds.
- `` _, err = adminTx.ExecContext(ctx, `INSERT INTO model_sell_prices (model_catalog_id, provider_model_id, pric... ``: The rest of the edit: a sell version, then the offering's mirror.
- `require.NotNil(t, f.position(offering), "the backfill did not process the key")`: The backfill ran after the edit and saw its price.

### `TestBackfillRetriesAKeyWhoseRowChangedModelPostgres`

A row of the key moves to another model after the backfill locked the key's models and before it locked the rows: an admin remap holds the new model and the row. The backfill reads the moved row when its row lock is granted, finds its model unlocked, rolls back and retries the key, locking the new model too, rather than writing under a model it does not hold.

- `` _, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, to) ``: The remap: the target model's lock, then the row.
- `waitBlockedBy(t, db, adminPID)`: The backfill has locked acme/move's model and waits on the row.

### `TestBackfillDryRunLocksModelsInOneGlobalOrderPostgres`

A dry run keeps one transaction open across every key. Key acme/a's row is linked to model m2, and key acme/b's rows to m1 and m2 (m1 \< m2). An admin edit holds m1 and then needs m2. Locking per key, the dry run held m2 from acme/a and waited on m1 for acme/b while the edit waited on m2: PostgreSQL aborted one with a deadlock. The dry run now locks every model in id order before its first key, so it waits on m1 holding nothing the edit needs, and both complete.

- `waitBlockedBy(t, db, adminPID)`: The dry run waits on m1, which the edit holds.
- `` _, err = adminTx.ExecContext(ctx, `SELECT id FROM model_catalogs WHERE id = $1 FOR UPDATE`, m2) ``: The rest of the edit needs m2.

### `TestBackfillDryRunNeverWaitsOnAModelCreatedSinceItsGlobalLockPostgres`

A model created after the dry run locked every model is outside its global order. Key acme/b has no model when the dry run starts; one is created while the dry run waits on acme/a's row, and another transaction holds it. Reaching acme/b, the dry run, which holds acme/a's row, takes that model NOWAIT and fails at once: waiting would close a cycle the moment the holder needs acme/a's row.

- `waitBlockedBy(t, db, rowPID)`: The dry run holds every model and waits on acme/a's row.
- `` _, err = modelHolder.ExecContext(ctx, `SELECT id FROM provider_models WHERE id = $1 FOR UPDATE`, a) ``: The holder can take acme/a's row: the dry run released it.

## long_key_pg_test.go

### `TestBackfillLeavesAKeyTooLongForAModelIDUnlinkedPostgres`

An unlinked row's routing name can be up to 128 characters, a model's public id only 64. No catalog can match such a key, and creating one failed the insert and stopped the run before the later keys. The key is now processed without a model: its rows stay unlinked, still get their position and cost, and a note names it; the key after it is linked to a new model as usual.

- `st, _ = f.run(options{reconcile: true})`: A second run, and a reconcile, write nothing more for it.

## main_pg_test.go

### `newBackfillDB`

newBackfillDB migrates a throwaway schema and returns a handle and the schema name. It reads TOKEVO_CORE_TEST_DB_DSN and skips without it.

### `fixture.row`

row inserts an offering; catalog 0 means none.

### `fixture.costs`

costs returns the open cost versions of an offering as "source:price".

### `fixture.sell`

sell returns the open sell price of a model (offering 0: the default), or "".

### `fixture.jsonb`

jsonb renders a pricing document the way PostgreSQL prints jsonb.

### `TestBackfillModelOfferingsPostgres`

- `cTwo := f.catalog("acme/two", true)`: Two rows priced differently; the dearer one has a manual price.
- `cMixed := f.catalog("acme/mixed", true)`: An unpriced row next to priced ones.
- `cFree := f.catalog("acme/free", false)`: A model with no priced row, and an inactive catalog.
- `e1 := f.row(0, "acme/orphan", 0, price(perRequest(7)), "synced", true)`: Rows with no catalog, priced the same.
- `cSplit := f.catalog("acme/split", true)`: One key whose rows belong to two models: the second model's only row is unpriced and still borrows the key's maximum.
- `cShared := f.catalog("acme/shared", true)`: One model under two keys, priced differently: the key processed second keeps the first key's default and gets an override.
- `cInactive := f.catalog("acme/inactive", true)`: The only priced row is inactive: no default borrowed from it.
- `cAliased := f.catalog("acme/aliased-model", true)`: Rows linked to a model whose public id is not the key.
- `cInactFirst := f.catalog("acme/inactive-first", true)`: The cheapest row is inactive: the default comes from the active row.
- `cSpread := f.catalog("acme/spread", true)`: One model under two keys: only the second key has an active priced row, so the model is not counted as having none.
- `cLate := f.catalog("acme/late", true)`: Unpriced at backfill; a priced row arrives later.
- `st, out := f.run(options{dryRun: true})`: A dry run prints the plan and writes nothing.
- `require.Equal(t, realOut, out, "the dry run's plan is the real run's")`: The dry run planned against the earlier keys' writes, so it printed exactly the real run's plan: acme/shared-b gets an override, not a second default.
- `require.Equal(t, 2, st.noRoutablePriced)`: acme/inactive, and tokevo-1-preview, which the schema seeds on an inactive provider; acme/spread has an active priced row under another key.
- `require.Equal(t, pos(1), f.position(a1))`: Positions: LegacySelect order, ties by id.
- `require.Equal(t, []string{"legacy:" + f.jsonb(price(perRequest(100)))}, f.costs(a1))`: Costs: priced rows only, manual where the price was manual.
- `require.Equal(t, f.jsonb(price(line(domainmodel.Per1KCompletionTokens, 30), line(domainmodel.Per1KPromptTok...`: The borrowed maximum, per unit, over the active priced rows.
- `` cOrphan, err := parseID(f.str(`SELECT id::text FROM model_catalogs WHERE public_id = 'acme/orphan'`)) ``: Rows with no catalog are linked to a new live model.
- `require.Equal(t, []string{"acme/aliased-model:live", "acme/free:draft", "acme/inactive:live", "acme/inactiv...`: Lifecycle from active; every processed row is now manual.
- `` writes := f.str(`SELECT (SELECT count(*) FROM offering_costs) || '/' || (SELECT count(*) FROM model_sell_pr... ``: A second run makes no writes.
- `` f.exec(`UPDATE provider_models SET pricing = $1::jsonb WHERE id = $2`, price(perRequest(120)), a1) ``: Drift after the backfill: an edited price, a new row, a lifecycle out of step with active.
- `st, out = f.run(options{})`: Without -reconcile the key with a new row is only reported.
- `require.Equal(t, f.jsonb(price(perRequest(30))), f.sell(cLate, 0))`: The unpriced row keeps its position; the default comes from the new priced row, never from the unpriced one ranked first.
- `st, _ = f.run(options{reconcile: true})`: Reconcile is idempotent too.
- `` f.exec(`UPDATE model_sell_prices SET superseded_at = now() WHERE model_catalog_id = $1 AND provider_model_i... ``: An empty open default (as an earlier build could write) is repaired.
- `` f.exec(`UPDATE provider_models SET active = false WHERE id IN ($1, $2)`, m2, m3) ``: When nothing active is priced any more, the borrowed override closes.

## plan_test.go

### `TestFitsCatalogPublicID`

A routing name can hold 128 characters, a model's public id 64; the planner links unlinked rows to a catalog only when the key fits.

- `{strings.Repeat("é", 64), true},`: varchar counts characters: 64 two-byte runes fit.

### `TestCostSource`

costSource: a manual cost only for an administrator's pre-#666 manual price, never for the manual mark the sell mirror leaves with a legacy cost on a row the backfill has not reached.

## price_history_pg_test.go

### `fixture.overlaps`

overlaps counts pairs of versions of one key whose intervals overlap, in both version tables. A NULL superseded_at is an open, unbounded interval.

### `TestBackfillRefusesAVersionBeforeClosedHistoryEndsPostgres`

A key whose closed history ends after the instant the backfill would start its version: the backfill writes through the price repository, whose bound covers every version of the key, closed ones included, so it refuses the write and the key's transaction commits nothing. It used to insert a version starting at now(), inside the closed one.

### `TestBackfillStartsAfterAVersionClosedWhileItWaitedPostgres`

A price repository writer holds the parent row the backfill must lock and, while the backfill waits, closes the key's open version and commits. The backfill's version must start after that close: it is timed after the backfill holds its locks, not at its transaction's start. It used to start at now(), the transaction's start, before the close, and overlap the closed version.

- `conn, err := f.db.Conn(ctx)`: The writer, on its own connection: the repository's first lock, the parent row FOR KEY SHARE.
- `res, err := wtx.ExecContext(ctx, closeOpen, target)`: The backfill's transaction has started and waits; the writer closes the open version now and commits.

### `TestBackfillReconcileKeepsAnIndependentManualCostPostgres`

After the backfill, a manual cost independent of the sell price is set (sell 100, cost 25), with no creator. A reconcile never replaces it, whatever its reason: nothing on the version proves the backfill wrote it, and a reason of "reconcile" is one an administrator can type too. That offering's cost is refused with a message; another key's drifted legacy cost is still brought to its price in the same run.
