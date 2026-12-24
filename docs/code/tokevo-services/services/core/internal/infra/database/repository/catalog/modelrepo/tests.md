# tokevo-services/services/core/internal/infra/database/repository/catalog/modelrepo: tests

## catalog_write_version_test.go

### `TestModelCatalogWritesInvalidateResolutions`

Whether a catalog is active or deleted decides whether its models resolve, so every catalog write must bump the version the resolution cache keys on. Without it a catalog PATCHed off kept serving for the cache TTL.

- `_ = write()`: a dry run reaches no database; only the version bump is under test

## concurrency_helpers_pg_test.go

### `extraPool`

extraPool opens another pool on db's schema, for tests that need more concurrent connections than a fixture's pool of two.

### `waitForLockWaiters`

waitForLockWaiters waits, up to 30 s, until at least n backends of this database are waiting on a heavyweight lock (a row, transaction or advisory lock) while running a statement that contains like.

## discovery_lock_order_pg_test.go

### `TestDiscoveryUpsertLocksRowsInOneOrderPostgres`

two syncs that list the same ids in opposite orders lock the stored rows in one order and so cannot deadlock. A third transaction holds row "a" so that both upserts are queued before either runs: the [a, b] one waits for "a" holding nothing; unsorted, the [b, a] one would lock "b" first and then wait for "a", and once "a" is released each would wait for the other's row (PostgreSQL aborts one with 40P01).

## discovery_pg_test.go

### `TestDiscoveryUpsertKeepsAdminStatePostgres`

- `mapped, err := repo.SetMapped(ctx, byID["a"].ID, f.pm1.ID)`: Map and ignore, then sync again: the admin's state stays.

### `TestDiscoveryUpsertIsMonotonicPostgres`

TestDiscoveryUpsertIsMonotonicPostgres: a sync that listed earlier but writes later never moves last_seen_at backwards or replaces the newer sighting's payload and price.

- `later := newer.Add(time.Minute)`: An equal or later sighting still updates the row.

### `TestDiscoveryInboxViewsPostgres`

- `_, err = prices.AppendCost(ctx, domainmodel.CostVersion{ProviderModelID: f.pm1.ID, Price: priceOf(10), Sour...`: A synced cost alone is the cost in effect: nothing to decide.
- `_, err = prices.AppendCost(ctx, domainmodel.CostVersion{ProviderModelID: f.pm1.ID, Price: priceOf(10), Sour...`: A manual cost at the same price: still nothing.
- `synced, err := prices.AppendCost(ctx, domainmodel.CostVersion{ProviderModelID: f.pm1.ID, Price: priceOf(12)...`: Upstream moves while the manual cost holds: price changed.
- `require.NoError(t, repo.SetAcknowledgedCost(ctx, ids["mapped"], synced.ID))`: Acknowledged: gone from the view until the next synced version.

### `TestDiscoveryPriceChangedOverALegacyCostPostgres`

An offering with only a legacy cost (a backfilled one) shows each new synced cost against the legacy cost, which the row reports as the cost in force, until it is acknowledged; a newer synced cost brings it back. An offering with only synced costs compares against the acknowledged, else the previous, synced version.

- `first := appendCost(f.pm2.ID, domainmodel.CostSourceSynced, 20)`: Synced-only: the first version has no baseline; the next one differs from it; acknowledged, it leaves; a third differing from the acknowledged one is back.

### `TestDiscoveryUpsertStoresAPayloadWithANULEscapePostgres`

A JSON-escaped NUL is valid JSON that jsonb cannot store. It is replaced before the batch is measured and written, so the rest of the batch persists with it; an escaped backslash before u0000 is plain text and kept.

## legacy_sync_pg_test.go

Legacy sync (a provider without native discovery) writes a listed price with the same conditional write native sync uses: only while the row's pricing_source is 'synced' at write time, and never the source as read.

### `editBetweenReadAndWrite`

editBetweenReadAndWrite runs edit once, right after legacy sync has read the existing row and before it writes it, as an admin acting in between would.

### `pricedListingOf`

pricedListingOf is a legacy listing entry carrying a price other than the row's priceOf(100).

### `TestLegacySyncKeepsPriceOfEditBetweenReadAndWritePostgres`

A manual edit committed after legacy sync read the row (still synced) and before it wrote: the price and the source stay the admin's.

### `TestLegacySyncMetadataOnlyListingKeepsANewerSyncedPricePostgres`

A legacy listing without price lines refreshes only metadata: it read the row at 100, a priced legacy sync committed the listed rate after that read, and the metadata-only write keeps that newer synced rate instead of restoring the 100 it read.

## legacy_sync_provider_edit_pg_test.go

### `pausingOfferings`

pausingOfferings holds the legacy sync at its first provider-scoped read of the provider's offerings, after the caller has read the provider, until release is closed.

### `TestLegacySyncKeepsAProviderEditCommittedDuringTheSyncPostgres`

An operator's auto-enable edit, committed through the provider update path while a legacy sync that read the provider earlier is still running, survives the sync: legacy sync records last_synced_at alone and never writes back the provider it read.

## native_sync_pg_test.go

### `newSyncRepo`

newSyncRepo builds a repository on a throwaway schema with one provider.

### `TestNativeSyncKeepsPriceOfPatchBetweenReadAndWritePostgres`

A PATCH that lands between sync's read and its write must keep the price: the source is tested in the write statement, not taken from sync's snapshot.

- `snapshot := discoveredFrom(row)`: sync read the row while it was still synced

### `inboxTx`

inboxTx runs a sync's per-model writes in one transaction, as the wired catalog.SyncTx does.

### `newInboxService`

newInboxService wires a ProviderService in inbox mode on the fixture's schema, as ProvideInboxSync does.

### `backdate`

backdate makes the provider's last sync an hour old, so the next full sync counts misses again.

### `TestNativeInboxSyncPostgres`

Native sync in inbox mode: the feed becomes reported prices and synced costs, nothing is published, and absence counts no missed syncs.

- `sync(nativePrice("claude-pgtest", "30"), nativePrice("claude-pgnew", "25"))`: A feed change appends a synced cost; the same feed appends nothing.
- `` require.NoError(t, db.Exec(`UPDATE provider_models SET active = true WHERE id IN (?, ?)`, pm.ID, other.ID).... ``: A model dropped from the price feed is still upstream: native sync counts no missed syncs.

### `TestInboxSyncOmitsValuesTooLongForTheDiscoveryColumnsPostgres`

A listed id that fits upstream_model_id but whose suggestion exceeds suggested_model_public_id is stored without a suggestion, and an id too long for its own column is skipped; neither fails the batch.

- `long := strings.Repeat("m", 200)`: fits 255, its key exceeds 128

### `TestInboxSyncMissedSyncsPostgres`

A generic provider in inbox mode: misses count only once per gap, pause at two, never the last eligible offering; listing resumes a missed-sync pause but never an admin one.

- `backdate(t, db, providerID)`: Two back-to-back full syncs count one miss.
- `backdate(t, db, providerID)`: The second miss: the last eligible offering is not paused.
- `` require.NoError(t, db.Exec(`UPDATE provider_models SET active = true WHERE id = ?`, other.ID).Error) ``: An eligible offering with no legacy price is no replacement: admission would have no rate for it.
- `require.NoError(t, offerings.SetPricingMirror(ctx, other.ID, priceOf(5)))`: A sibling priced per request only is no replacement for a text model either: text admission needs a completion-token rate.
- `require.NoError(t, offerings.SetPricingMirror(ctx, other.ID, domainmodel.Pricing{Lines: []domainmodel.Price...`: With another eligible offering priced for every required unit, the next miss pauses it.
- `sync("gone-model", "kept")`: Listed again, even right after a sync: resumed and reset.
- `require.NoError(t, offerings.Pause(ctx, pm.ID, domainmodel.PausedReasonAdmin, time.Now()))`: An admin pause is never resumed by sync.

### `TestDiscoveryMapIfOpenPostgres`

MapIfOpen maps only a row that is neither mapped nor ignored.

### `TestProviderSyncStampsPostgres`

ClaimMissCount claims once per gap; Stamp records a sync without claiming or postponing a claim.

### `TestInboxSyncWaitsForTheModelLockPostgres`

Inbox sync takes the model's row lock, the one the catalog admin service takes, before it counts a miss, so a sync waits for an admin write to the same model.

- `_, err = svc.SyncProviderModelsWithOptions(ctx, provider, svc.ListingStart(), listed("lockme", "other"), fa...`: The first sync links the existing offering to its discovered row.

### `TestLegacySyncCreatesLiveCatalogsPostgres`

Legacy sync creates the models it serves live, and the database keeps it.

### `TestInboxSyncSkipsUnstorableIDsPostgres`

One listed id PostgreSQL cannot store (a NUL byte, invalid UTF-8) among good ones is skipped on its own: the batch still records the good ids, and a NUL in a good id's description is replaced by the repository (replaceNULEscapes), not a reason to drop the row.

### `TestDiscoveryListSightingsIsScopedPostgres`

ListSightings returns only the provider's rows mapped to one of the offering ids, with one of the upstream ids or suggesting one of the keys, and reads only the columns the stale-sighting check needs: the raw payload and reported price are not loaded.

- `got, err = discovery.ListSightings(ctx, providerID, domainmodel.SightingQuery{ModelKeys: []string{key}})`: One criterion alone, the others empty, still matches.

### `TestInboxSyncResumeJudgesTheModelKeyFallbackRatePostgres`

Sync judges a resume at the price admission charges: the key is served by an unpriced offering billed at the model-wide rate an active row of another model on a disabled provider supplies, read by sync under the model's lock. The prompt-only offering paused for missed syncs and listed again would become the routed winner, unbillable on its own price: left paused. With that row prompt-only, nothing billable was routed: resumed.

### `TestInboxSyncBoundsALongExactMatchDisplayNamePostgres`

An exact-match offering whose listed display name is longer than provider_models.model_display_name (varchar 255) no longer aborts the sync: the name is cut to 255 characters, the offering is created, and the later steps still run, a reported price appended as a synced cost and a miss counted for an offering not listed.

## offering_price_lock_order_pg_test.go

### `poolWith`

poolWith is extraPool with extra connection parameters appended to the DSN, such as a default transaction isolation.

### `TestOfferingPriceRefusesAStaleSnapshotCallerPostgres`

F1: a caller's REPEATABLE READ transaction whose snapshot predates a version another writer appended and closed must not commit an overlapping version. The one-open unique index cannot catch it (the other version is closed) and the interval CHECK looks at one row only, so the repository refuses a caller's transaction that is not READ COMMITTED before it writes.

- `if err := w.append(ctx, repo, f, now.Add(-2*time.Hour)); err != nil {`: Another connection appends a version and closes it after this snapshot was taken.

### `TestOfferingPriceOwnTransactionIsReadCommittedPostgres`

F1: a transaction the repository starts itself is READ COMMITTED even when the server's default is REPEATABLE READ. The writer's snapshot is taken before it waits for the key's lock; once the holder (which appended and closed a version) commits, the writer must see that version and refuse a start inside it, not commit an overlap.

### `lockOrderCase`

lockOrderCase is one F2 interleaving: a holder transaction takes a parent row lock the way inbox sync or the catalog admin does, a standalone write of the same key starts and blocks, then the holder writes that key too.

### `lockOrderCase.seed`

seed runs first, outside both transactions.

### `lockOrderCase.hold`

hold takes the holder's parent row lock in its transaction.

### `lockOrderCase.standalone`

standalone is the write in a transaction the repository starts.

### `lockOrderCase.write`

write is the holder's own write of the key, after standalone blocked.

### `TestOfferingPriceParentLockBeforeKeyLockPostgres`

F2: a holder that locked the offering rows (LockByModelKey, as inbox sync and the catalog admin's lockOffering do) or the model row (LockForUpdate, as lockModel does) and then writes a price of that key must not deadlock with a standalone write of the same key. Every writer takes the parent rows' locks before the key's advisory lock, so the standalone write waits at the parent, holding nothing the holder needs. Without that order the standalone write takes the advisory lock, blocks on the foreign key's KEY SHARE lock of the parent, and the holder then waits for the advisory lock: PostgreSQL aborts one with 40P01.

## offering_price_pg_test.go

### `offeringFixture`

offeringFixture is a throwaway schema with one provider, one model and two offerings of it.

### `TestOfferingPriceAppendJoinsCallerTransactionPostgres`

An append runs in the caller's transaction: a rollback undoes both the close and the insert.

### `TestOfferingPriceAppendRefusesEarlierStartPostgres`

A version cannot start before the open version it replaces.

- `_, err = repo.AppendCost(ctx, domainmodel.CostVersion{ProviderModelID: f.pm1.ID, Price: priceOf(12), Source...`: Another source is another key, so an earlier start is fine there.

## offering_price_race_pg_test.go

### `priceWriter`

priceWriter appends or closes one key's version: a cost (offering pm1, manual) or the model's default sell price.

### `requireNoInvertedOrOverlapping`

requireNoInvertedOrOverlapping checks the key's history: no version ends before it starts, at most one is open, and each version starts at or after the previous one ends.

### `runHolding`

runHolding runs write in a transaction on its own connection and keeps the transaction open, holding the key's lock, until release is closed. It returns once write has run.

### `TestOfferingPriceAppendRechecksAfterWaitingPostgres`

an append that waited for a concurrent append of the same key rechecks against what that append committed. B starts after the open version V but before the version W the concurrent append added; it must be refused as too early, never close W before W starts.

### `TestOfferingPriceAppendConflictIsTypedPostgres`

an append in a caller's transaction whose snapshot can miss a concurrent writer (REPEATABLE READ, SERIALIZABLE) is refused with ErrPriceVersionIsolation before it writes anything, whether or not the key had an open version.

- `if err := w.append(ctx, repo, f, now.Add(-time.Hour)); err != nil {`: Another writer commits after this snapshot.

### `TestOfferingPriceClosedVersionBoundsTheNextPostgres`

a new version may not start before a closed version ends, and a version cannot be closed before it starts.

### `TestOfferingPriceAppendWaitsForCloseAndRechecksPostgres`

a close and an append of one key serialize on the key's lock. The append that waited for the close sees the closed version's end and is refused, instead of opening a version that overlaps it.

### `TestOfferingPriceOwnTransactionHasALockBudgetPostgres`

An append in its own transaction gives up on the key's lock after its lock_timeout with PostgreSQL's lock_not_available, and writes nothing.

## price_source_bind_budget_pg_test.go

### `manyEligible`

manyEligible is an EligibleRows returning rows as listed.

### `bindBudgetIDs`

bindBudgetIDs is more ids per list than Postgres' 65,535 bind parameters allow once the offering list is bound twice and the model list once.

### `TestOpenPricesBindsEachIDListAsOneArrayPostgres`

TestOpenPricesBindsEachIDListAsOneArrayPostgres: the per-request price read and the boot preflight bind each id list as ONE array parameter (= ANY), never one parameter per id, so a catalog of 22,000 models and offerings (66,000 ids in all) is read in one statement instead of failing on the 65,535 bind parameter limit.

- `models := []uint{f.catalog.ID}`: The model list and the offering list, each 22,000 ids, the fixture's among ids that do not exist.
- `rows := manyEligible{f.pm1, f.pm2}`: The preflight's read: 22,000 routable offerings, each on its own model, judged from one statement.

## price_source_identity_pg_test.go

### `TestPeerReplicaForwardsTheRemappedUpstreamAtTheNewPricePostgres`

TestPeerReplicaForwardsTheRemappedUpstreamAtTheNewPricePostgres: two core replicas share one database. The peer below is a warm replica whose resolution cache holds the model key's candidates as read before another replica remapped an offering's upstream id and published a new sell version. Under PRICE_SOURCE=offerings the peer's next request reads the candidates' prices AND identity in one statement, so it forwards to the replacement upstream at the new sell version: never the old upstream at the new price. A reorder, a pause and an inactive provider written by the other replica are followed the same way, and the cached rows themselves are never written.

- `service := domainmodel.NewProviderModelService(f.models, f.catalogs)`: The peer's resolution cache: the candidates as read before the writes.
- `require.NoError(t, f.models.SetUpstreamModelID(ctx, f.pm1.ID, "replacement"))`: The other replica remaps offering 1 and reprices the model.
- `require.NoError(t, f.models.SetRoutePositions(ctx, map[uint]*int{f.pm1.ID: intPtr(2), f.pm2.ID: intPtr(1)}))`: A reorder on the other replica: offering 2 is now first.
- `require.NoError(t, f.models.Pause(ctx, f.pm2.ID, domainmodel.PausedReasonAdmin, time.Now().UTC()))`: A pause of offering 2: offering 1 serves, at the replacement upstream.
- `` require.NoError(t, f.db.Exec(`UPDATE providers SET active = false WHERE id = ?`, f.pm1.ProviderID).Error) ``: Offering 1's provider deactivated: nothing serves the key.

### `TestPeerReplicaSkipsAnOfferingDeactivatedWithoutAPausePostgres`

TestPeerReplicaSkipsAnOfferingDeactivatedWithoutAPausePostgres: another replica sets an offering active = false and leaves paused_at NULL. The warm peer, whose cache still holds the row as active, routes its next request to the sibling, and refuses (nothing serves) once the sibling is deactivated the same way.

## price_source_pg_test.go

### `activeProviders`

activeProviders lists the fixture's active providers, the one read the preflight needs from the provider service.

### `TestPriceSourcePreflightAndCutoverPostgres`

TestPriceSourcePreflightAndCutoverPostgres runs PRICE_SOURCE's boot preflight and the offerings-mode selection against the real repositories on a throwaway schema:

1. two routable offerings with no price versions: the preflight names both, so boot refuses PRICE_SOURCE=offerings;
2. a model default sell price, an override on the second offering and a cost version on each (what the offerings backfill writes): ready;
3. the offerings-mode selection serves the admins' first offering (route_position), priced at its resolved sell version with the version ids the database assigned, and the hold lists both sells;
4. a closed cost version makes the preflight refuse again, naming only that offering.

- `require.NoError(t, f.models.SetRoutePositions(ctx, map[uint]*int{f.pm1.ID: intPtr(2), f.pm2.ID: intPtr(1)}))`: The admins' order: the dearer legacy row first.

### `TestResolverReadsSellAndCostInOneStatementPostgres`

TestResolverReadsSellAndCostInOneStatementPostgres: the open sell and cost versions are read by ONE statement (one snapshot at any isolation level, one round trip), so a sell and a cost published together are never paired with the other's old version; and the resolver, which keeps no cache, returns what was published since its last read.

## provider_model_columns_pg_test.go

### `TestStructUpdateLeavesOfferingColumnsAndLifecyclePostgres`

A whole-row Update, as the old admin endpoints and sync do, must not undo what the dedicated methods wrote, even from a stale or altered struct.

### `TestSetActiveWritesOnlyActivePostgres`

SetActive writes active alone: a price another writer committed stays.

### `TestSetUpstreamModelIDWritesOnlyTheUpstreamIDPostgres`

SetUpstreamModelID writes provider_original_model_id alone: the public route, price and activation stay.

### `TestModelKeyLookupOrdersByIDPostgres`

The routing lookup returns rows in id order whatever order the database would otherwise use. The lookup the analytics estimator prices from keeps main's unordered query, so its estimate is the first priced row in the database's own order, as before offerings existed.

- `` require.NoError(t, f.db.Exec(`UPDATE provider_models SET category = 'moved' WHERE id = ?`, f.pm1.ID).Error) ``: Rewriting the first row moves it after the second in heap order.

### `TestUpdateEditableColumnsKeepsConcurrentWritesPostgres`

The old PATCH writes only its own columns. Built from a read taken before a Models-area write, it leaves that write's price, activation and pause alone.

### `TestCatalogUpdateEditableColumnsKeepsLifecyclePostgres`

The old catalog PATCH writes only its own columns, so a stale active flag never undoes a lifecycle change.

### `TestCatalogRefreshFromAStaleStructKeepsRetirementPostgres`

Legacy sync refreshes a catalog from a struct read before a retirement committed. The refresh writes its fields but never active or lifecycle, so the model stays retired and inactive.

### `TestSetMissListedAtNeverMovesBackPostgres`

SetMissListedAt records a miss's listing time and never moves it backwards: a miss from an older listing applied late leaves the newer time. A whole-row Update does not write it.

## search_filter_test.go

### `dryRun`

dryRun builds SQL against the Postgres dialect without a database.

### `TestProviderModelSearchStaysInsideTheOtherFilters`

A search must not escape the other filters. Chaining .Or() onto the query built `(provider AND active AND a OR b OR c OR d) AND deleted_at IS NULL`, so a row matching b, c or d came back inactive and under any provider. (GORM's soft-delete clause wraps the rest in parentheses, which is why deleted rows never leaked and a looser "is there a group" check passes the broken query.)

### `TestProviderModelIDListingIsDistinctAndSkipsDeletedRows`

The bare-id index reads each model id once, over every row state but never a soft-deleted row.
