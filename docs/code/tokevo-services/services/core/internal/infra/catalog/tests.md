# tokevo-services/services/core/internal/infra/catalog: tests

## bare_key_order_pg_test.go

### `TestBareKeyLookupBreaksTiesInTheGuardsOrderPostgres`

Two rows with no model serve "acme/tie" at the same lowest price; only the lower id prices every unit text admission requires. Moving that row's key away and back moves its tuple after the other's, so a query with no ORDER BY returns the incomplete row first. The catalog checks judge the tie in id order (domainmodel.KeyRouting, RoutedOffering), and both inference lookups, on the exact key and on the bare "tie", must return the rows in that order so routing selects the offering the checks judged.

- `` require.NoError(t, db.Exec(`UPDATE provider_models SET model_public_id = 'acme/tie-moved' WHERE id = ?`, co... ``: Two updates of an indexed column (no HOT update), so the row's heap tuple and its index entries both move after the other row's.

## discovery_ignore_pg_test.go

### `countingAudit`

countingAudit counts the catalog admin's audit entries per action.

### `ignoreFixture`

ignoreFixture is a catalog admin with an audit counter and one discovered row on a fresh schema.

### `TestIgnoreDiscoveredIsIdempotentUnderConcurrencyPostgres`

A second ignore of a discovered row is a successful no-op that writes no audit entry and keeps the first timestamp, also when it runs while the first is in flight: it waits for the first's row lock, and its conditional UPDATE (WHERE ignored_at IS NULL) then matches nothing. It used to decide from an unlocked read taken before the wait, overwrite the timestamp and audit a second ignore.

- `first := f.db.WithContext(ctx).Begin()`: The first ignore, in flight: its UPDATE holds the row lock.
- `d, err := f.svc.IgnoreDiscovered(ctx, "1", f.discovered, "again")`: A sequential repeat: still a no-op.

### `pausingDiscovery`

pausingDiscovery holds the catalog admin's transaction right after its ignore UPDATE, until released.

### `TestIgnoreDiscoveredAndTheSyncMappingClaimInterleavePostgres`

An ignore and sync's mapping claim (MapIfOpen) of the same row interleave: the claim waits for the ignore's row lock and then finds the row ignored, so it maps nothing; the ignore is audited once.

- `deadline := time.Now().Add(30 * time.Second)`: The claim waits on the row lock the ignore's transaction holds.

## draft_rename_collision_pg_test.go

### `draftWithOffering`

draftWithOffering creates a draft model publicID and one offering of it under providerID keyed key.

### `TestDraftRenameRefusesTwoOfferingsOfOneProviderPostgres`

Legacy sync linked two upstream ids of one provider, keyed differently, to one draft. A rename would give both (provider_id, new id), which ux_provider_model_public_id refuses: the rename is a 409 naming both offerings and writes nothing.

### `TestDraftRenameOntoADeletedOfferingsKeyIsAConflictPostgres`

A soft-deleted offering still holds its (provider_id, model_public_id) in ux_provider_model_public_id, and the name checks read live rows only: a rename onto its key is the unique violation itself, answered as a 409, not a 500.

## golive_provider_lock_pg_test.go

### `hookedAdminProviders`

hookedAdminProviders is dbProviders that runs hook once, with the caller's transaction context, around the locked provider read: before it when before is set, else right after it.

### `goLiveRace`

goLiveRace is a draft model ready to go live: a complete default sell price and one active offering on an active provider, its only eligible offering.

### `goLiveRace.disableRecordingPID`

disableRecordingPID disables the provider in a transaction of its own and stores the backend running it in pid before its UPDATE.

### `TestGoLiveSeesAProviderDisabledBeforeItsReadPostgres`

A provider disable committed after go-live took the model lock but before it read the providers is seen: the model has no eligible offering left and stays a draft.

### `TestGoLiveHoldsOffAConcurrentProviderDisablePostgres`

A provider disable that starts while go-live decides, right after its provider read, waits for the go-live transaction: the checklist is decided on a provider state no disable has overtaken. The disabling backend is blocked by go-live's backend (pg_blocking_pids). Without the FOR SHARE read the disable commits first and the model goes live on a provider that is already disabled.

## legacy_deactivate_pg_test.go

### `legacyRemoval`

legacyRemoval is a legacy-mode sync service and a custom provider with one active offering, gone, of key acme/old-key forwarding upstream id old-id.

### `TestLegacySyncDoesNotDeactivateAnOfferingRemappedAfterItsReadPostgres`

Legacy sync reads gone with upstream id old-id, which the listing omits, while an administrator's remap of gone to the listed replacement new-id holds the row. The deactivation is conditional on the upstream id the sync judged missing: it waits for the remap's row lock, then finds the row no longer forwarding old-id and leaves it running. A key-wide update would disable the remapped offering although new-id is listed.

### `TestLegacySyncDeactivatesARemappedOfferingWhoseUpstreamIDIsGoneAlthoughItsKeyIsListedPostgres`

The offering of key acme/old-key forwards upstream id old-id, which the listing no longer has, while another listing entry normalizes to its key. The creation loop skips that existing key, so nothing replaces old-id: presence is judged on the stored upstream id alone, and the sync turns the offering off instead of leaving requests forwarded to a missing model.

## link_remap_pg_test.go

### `hookedOfferings`

hookedOfferings runs afterProviderRead once, right after inbox sync reads the provider's offerings and before it links discovered rows to them: the window an admin remap can commit in.

### `hookedDiscovery`

hookedDiscovery runs afterList once, right after inbox sync reads the provider's discovered rows and before it reads the provider's offerings: the window in which an admin remap leaves the two reads naming different upstream ids for one offering.

### `pidCatalogs`

pidCatalogs records the backend PID of the transaction that takes a model lock, just before it takes it: the link's backend, for a test that checks that this backend, not just any, waits for a lock.

### `linkRace`

linkRace is one offering, forwarding m-v1, of a model on an active custom provider, with two open discovered rows: m-v1, which sync will link to the offering, and m-v2, the id an admin remaps the offering to.

### `newLinkRace`

- `` require.NoError(t, db.Exec(`UPDATE provider_discovered_models SET provider_model_id = NULL WHERE id = ?`, r... ``: The offering predates discovery: its row is open, for sync to link.

### `linkRace.listing`

listing lists m-v1 with a reported price, m-v2 without one.

### `linkRace.requireOnlyTheRemap`

requireOnlyTheRemap checks the offering forwards m-v2, only the m-v2 row maps to it, and no synced cost was appended to it.

### `TestInboxLinkSkipsAnOfferingRemappedAfterTheReadPostgres`

An admin remap commits after inbox sync read the provider's offerings and before it links the m-v1 row to the offering that then forwarded m-v1. The link rereads the offering under the model's lock and skips it, so the remapped offering keeps exactly one row, m-v2's, and a later sync that lists m-v1 with a price appends no cost to it.

### `TestInboxLinkWaitsForAnInFlightRemapPostgres`

An admin remap holds the model's lock, uncommitted, when inbox sync links the m-v1 row: the link waits for the lock (the link transaction's backend blocked by the remap's, per pg_blocking_pids) instead of reading the offering's old upstream id from the remap's uncommitted state, and once the remap commits it sees m-v2 and skips the row.

- `admin := r.db.Begin()`: The remap's writes, as RemapDiscovered makes them, in a transaction the test commits once the link is seen waiting.
- `waiterDone := make(chan struct{})`: An unrelated backend waits for an advisory lock the remap's backend also holds, so a check for any backend the remap blocks would pass without the link waiting. It waits on another lock than the model row: a second waiter on that row would queue ahead of the link and become the link's blocker instead of the remap.
- `r.offerings.afterProviderRead = func() {`: It runs on the sync's goroutine, so it reports with t.Errorf.
- `linkPID := r.locks.pid.Load()`: Only the link's own backend, blocked by the remap's backend, counts; the unrelated waiter does not.

### `TestInboxSyncDropsARowRemappedBetweenTheReadsPostgres`

The offering forwards m-v1 and the m-v1 row maps to it. An admin remap to m-v2 commits after inbox sync read the discovered rows and before it read the offerings, so sync's older read still maps the m-v1 row to an offering its newer read shows forwarding m-v2. The plan drops that row's evidence: m-v1's reported price is not appended as the offering's synced cost (the locked recheck alone would pass, the offering still forwarding m-v2), and a full sync that lists m-v2 but not m-v1 counts no miss for it.

- `` require.NoError(t, r.db.Exec(`UPDATE provider_discovered_models SET provider_model_id = ? WHERE id = ?`, r.... ``: The offering's m-v1 row is mapped, as MapDiscovered left it.

## readiness_paused_rate_pg_test.go

### `TestReadinessPricesAnEligibleRowAtThePausedRowsRatePostgres`

The bot's readiness scenario on PostgreSQL: a live model key with a priced offering A and an unpriced one B on active providers. The routed guard lets A be paused because admission charges B the key's model-wide rate, A's price included. On restart the billing readiness check, over the real eligibility read, must judge B at that same rate: ready, nothing to deactivate, rather than a catalog it reads as never priced.

### `TestReadinessAcceptsAnImageOnlyTariffPostgres`

An image offering priced per image only, as the go-live guard and Images admission accept it, read back from PostgreSQL by the boot readiness check: priced in its own dialect (domainmodel.AdmissionBillable), so an AUTHORITY boot neither deactivates it nor, as the only priced offering, refuses to start.

## register_provider_pg_test.go

### `TestRegisterProviderAutoEnableThroughTheHandlerPostgres`

RegisterProvider, through the admin handler, syncs the new provider's listing: with no auto_enable_new_models the offering it discovers arrives inactive (the default), and an explicit true or false is honoured.

## routed_fallback_pg_test.go

### `dbProviders`

dbProviders reads providers from the test schema once it exists.

### `TestRoutedGuardJudgesTheModelKeyFallbackRatePostgres`

The bot's B1 scenario on PostgreSQL: a live text model whose only routable offering is unpriced, so admission prices it at the model-wide rate of its key, which an active offering on a disabled provider supplies. A prompt-only override on that offering would leave the rate without a completion rate and every text request refused: refused 409, nothing written. An override that keeps the rate complete is allowed.

## routed_shared_key_pg_test.go

### `sharedKey`

sharedKey is two live models whose offerings serve one key, "acme/m", as legacy sync leaves them when providers report different canonical slugs: model one has the cheapest billable offering (1 per unit) and an expensive billable one (9), model two a middle-priced offering with only a prompt rate (5).

### `TestRoutedGuardChecksEveryModelServingASharedKeyPostgres`

The bot's scenario on real repositories: pausing the cheapest offering would send text requests to the other model's prompt-only offering, which admission refuses, so the pause is refused and nothing is written.

### `TestRoutedGuardSerializesWritesToModelsSharingAKeyPostgres`

A write to one model serializes with a write to another model serving the same key: the pause of model one's cheapest offering waits for model two's row lock, held by a transaction that activates model two's prompt-only offering, and once that commits the pause sees it and is refused. Without the second lock the pause would read the offering still inactive, pass, and both would commit, routing the key to an offering admission refuses. The wait is observed in pg_stat_activity, not timed.

- `deadline := time.Now().Add(30 * time.Second)`: The pause must block on model two's row lock, held by other.

### `holdModelLock`

holdModelLock begins a transaction on db that locks model id FOR UPDATE and returns it with its backend PID.

### `waitBlockedBy`

waitBlockedBy waits, up to 30 s, until some backend waits for a lock held by pid (pg_blocking_pids), failing when done delivers first: the write under test finished without waiting for the lock.

### `unlinkedKey`

unlinkedKey is a live model "acme/u" with a prompt-only offering of the key at 5 (inactive unless promptActive), and an offering of the same key with no catalog link, complete at 1: inference routes the unlinked one, the key's only billable route.

### `TestRoutedGuardProtectsAnOfferingWithNoModelPostgres`

Pausing or deactivating an offering with no catalog link that is its key's only billable route would route the key to the live model's prompt-only offering, which admission refuses for text: both are refused and nothing is written.

### `TestRoutedGuardSerializesAnUnlinkedPauseWithTheKeysModelPostgres`

The pause of the unlinked offering takes the lock of the model serving its key before the model-key lock. The model's offering starts complete at 9, a billable alternative, so the pause alone is allowed; a transaction holding the model's lock cuts that offering to a prompt-only price. The pause waits for it and, once it commits, sees the prompt-only price and is refused. Without the model lock the pause reads the complete price, passes, and both commit, routing the key to an offering admission refuses.

### `TestGoLiveChecksEveryCatalogServingTheKeyPostgres`

Going live judges what inference would select among every row serving the key: retired model one, with only its billable 9-rate offering serving, competes with live model two's prompt-only 5-rate offering of the same key, which routing selects and admission refuses for text, so the go-live is blocked naming it.

### `TestRoutedGuardProtectsAFallbackRateFromANonLiveModelPostgres`

Model one is retired, so its offerings are no routing candidates, but its active complete rows still set the key's model-wide rate, which admission charges model two's unpriced offering, the one routing selects. Its cheaper row can go (the dearer one keeps the rate complete); a prompt-only override on the dearer one, or deactivating it, would leave the routed offering unbillable, so both are refused and nothing is written.

### `TestRetiringChecksTheRoutesThatSurviveOnOtherCatalogsPostgres`

Retiring model one leaves model two's prompt-only offering serving the key alone, which admission refuses for text: the retirement is refused naming it and the model stays live. With that offering inactive the key has nothing else serving it and is withdrawn with the model.

### `TestRenamingADraftKeepsTheRoutesOfItsOldKeyBillablePostgres`

Model one is a draft, so its offerings are no routing candidates, but its active complete rows set the model-wide rate of "acme/m", which admission charges model two's unpriced offering, the one routing selects. Renaming the draft moves them to the new id and out of that rate, so the rename is refused naming the routed offering and neither the model nor its offerings change. With the routed offering priced on its own the rename goes through.

## service_pg_test.go

### `newCatalogAdmin`

newCatalogAdmin is a catalog admin service on a fresh schema.

### `newCatalogAdminWith`

newCatalogAdminWith is newCatalogAdmin with the given provider reader.

### `newCatalogAdminWrapped`

newCatalogAdminWrapped is newCatalogAdminWith whose service writes through wrap(repos) when wrap is set, to hook a repository call; the returned repos are the unwrapped ones.

### `TestConcurrentPausesKeepOneEligibleOfferingPostgres`

Two admins concurrently pause the last two eligible offerings of one model key on a live model. Only the model row lock serializes them: exactly one pause succeeds and the other is refused as the last eligible offering.

- `var ids []uint`: One model, two billable offerings of one key on two providers.
- `resume := false`: Resume both for the next round.

### `TestConcurrentMapsOfOneDiscoveredRowPostgres`

Two admins concurrently map one discovered row to two different models. They take different model locks, so only the conditional claim of the row decides: exactly one map succeeds, the other is a conflict and leaves no offering behind.

### `TestRemapUnmapsTheOldUpstreamRowPostgres`

Remapping an offering to a new upstream id unmaps the row of the old id in the same transaction, so it shows as new or gone rather than as the offering; a refused remap leaves the old mapping in place.

- `` require.NoError(t, db.Exec(`UPDATE provider_discovered_models SET provider_model_id = ? WHERE id = ?`, pm.I... ``: A refused remap (the new row is already mapped) changes nothing.

### `priceOnFirstRead`

priceOnFirstRead commits commit on its own connection during the guard's first locked provider read, after the before snapshot's offerings were read.

### `TestSellPriceWriteIgnoresAConcurrentPriceOnAnotherKeyPostgres`

A price-only UPDATE committed on another key's offering, on another connection, after the guard's first read is not the price write's doing: the override on the target key is checked for that key only and succeeds, although the other key's routed offering went prompt-only meanwhile.

### `TestMapDiscoveredBoundsALongDisplayNamePostgres`

A discovered row whose display name is longer than provider_models' varchar(255) still maps: the name is bounded to 255 characters on a rune boundary instead of failing the insert.

### `TestCreateModelFromDiscoveredBoundsALongDisplayNamePostgres`

A draft created from a discovered row whose display name is longer than model_catalogs' varchar(255), with no display name override, still inserts: the prefilled name is bounded to 255 characters on a rune boundary.

### `beforeRekey`

beforeRekey runs hook once, on its own connection, just before the rename re-keys the offerings: after the rename read them, before it writes.

### `TestDraftRenameKeepsAConcurrentTokenLimitEditPostgres`

A legacy provider-model PATCH takes no model lock, so it can commit new token limits between a draft rename's read of its offerings and its write. The rename writes the key alone (SetModelKey), so the new limits survive alongside the new key.

## stale_sell_close_pg_test.go

### `overriddenOffering`

overriddenOffering is a live model "acme/o" with one active offering, a default sell price of 100 and an override of 300 on the offering.

### `textPrice`

textPrice charges amount per 1K prompt and per 1K completion tokens.

### `overriddenOffering.promptAmount`

promptAmount is the offering's stored prompt rate.

### `overriddenOffering.openOverride`

openOverride is the id of the offering's open override, 0 when none.

### `TestCloseSellOverrideRefusesAStaleConfirmationPostgres`

A removal confirmed on override 300 after another administrator replaced it with 310 is refused as stale and the offering keeps billing 310; one confirmed on 310 removes it, and the offering returns to the default.

### `TestCloseSellOverrideChecksTheVersionUnderTheModelLockPostgres`

The check runs under the model lock: a transaction holding it replaces the override (300 to 310) while the removal, confirmed on 300, waits for the lock. Once it commits the removal reads 310 and is refused. A check read before the lock would see 300, pass, and close 310.

## stale_sync_rename_pg_test.go

### `TestLegacyRefreshCannotRestoreARenamedDraftsIDPostgres`

Legacy sync reads a filled draft by its public id, an admin renames the draft, and the sync then refreshes the row from the struct it read, by numeric id, as UpsertCatalog does. The refresh never writes public_id, so the committed rename stands beside the offerings it re-keyed; the refreshed columns are still written.

## sync_inbox_pg_test.go

### `newInboxSyncPG`

newInboxSyncPG is an inbox-mode sync service on db's real repositories.

### `TestInboxSyncRecordsAListingWithAReportedPriceJSONBCannotStorePostgres`

A listing whose one entry reports a price with U+0000 in a unit: the reported price, marshalled into its own jsonb column apart from the sanitized raw payload, would make PostgreSQL reject the whole batch, so sync drops that price alone. Both models are recorded, the valid one with its price.

### `cheapProvider`

cheapProvider is the provider of the shared key's cheap offering.

### `syncCheap`

syncCheap runs a full inbox sync of the cheap offering's provider listing another model, so cheap (missed once already) misses its second sync.

### `TestInboxSyncPauseChecksEveryCatalogServingTheKeyPostgres`

The bot's scenario on real repositories: cheap (1 per unit) misses its second sync; model one's billable sibling costs 9, but model two's prompt-only offering of the same key (5) is what inference would select without cheap, so sync leaves cheap running instead of pausing it.

### `TestInboxSyncSerializesWithAWriteToAnotherModelOfTheKeyPostgres`

Sync's group takes the lock of every model serving the key, ascending, before deciding: it waits for a transaction holding model two's lock that activates model two's prompt-only offering, and once that commits it sees the offering and leaves cheap running. Without the second lock sync reads the offering still inactive, pauses cheap (routing to the 9-rate sibling) and both commit, routing the key to an offering admission refuses.

### `TestInboxSyncDelayedOlderListingDoesNotResumePostgres`

On real repositories: a listing naming cheap is fetched first but its response is processed after a newer listing that omits cheap paused it (its second miss). The delayed listing carries its fetch's start time (ListingStart, read before the fetch), so under the model lock it is older than the pause and neither resumes cheap nor resets its misses, although it is processed last.

### `TestInboxSyncNewerSightingByThePresenceRulePostgres`

The case on real repositories: a sync that plans cheap's second miss waits for model one's lock; meanwhile a newer listing records a row for cheap. Under the lock the freshness check reads the sightings (ListSightings) with exactly the presence rule's inputs (offeringListed): the trimmed stored upstream id, or, with no stored id, the raw model key as an upstream id or as a suggested key. A valid newer sighting voids the planned miss (missed_syncs stays 1); a same-key row of another upstream id is no sighting of a stored id (it records 2).

- `stored    string`: cheap's provider_original_model_id
- `key       string`: cheap's model_public_id
- `upstream  string`: the newer row's upstream_model_id
- `suggested *string`: the newer row's suggested_model_public_id
- `` require.NoError(t, k.db.Exec(`INSERT INTO provider_discovered_models ``: The newer listing's row, seen after the delayed sync's start.

### `TestInboxSyncLinksAndResumesAPausedOfferingStoredWithSpacesPostgres`

An offering stored with spaces around its upstream id (" m0 ") that sync paused for two misses before any discovered row was mapped to it: the first full listing that names "m0" again links the new row to it (by the trimmed stored id, as the presence rule reads it), resets its misses and resumes the pause. The unpadded offering behaves the same.

## sync_provider_lock_pg_test.go

### `hookedProviders`

hookedProviders runs aroundActiveRead once, with the sync's transaction context, when inbox sync reads its siblings' provider state under the model lock: before the read when before is set, else right after it, before the pause decision.

### `providerRace`

providerRace is one model key, acme/race, served by two active, billable offerings: gone, the cheaper, on the provider being synced, missed once already, and backup on a second provider. A sync that misses gone again may pause it only while backup's provider is active.

### `providerRace.syncWithoutGone`

syncWithoutGone runs a full sync of the synced provider that lists another model, so gone misses its second sync.

### `providerRace.disableBackup`

disableBackup disables the backup provider through the provider update path an administrator uses (it also deactivates the provider's offerings).

### `providerRace.disableBackupRecordingPID`

disableBackupRecordingPID is disableBackup in a transaction of its own, so the backend that runs its UPDATE is known: it stores that backend's PID in pid before the update.

### `TestInboxPauseSeesAProviderDisabledBeforeItsReadPostgres`

The backup provider is disabled after the sync planned its misses and took the model lock but before it read the providers: the read, under the lock, sees the disable, routing would have no offering left for the key, and the sync leaves gone running instead of pausing it.

### `TestInboxPauseHoldsOffAConcurrentProviderDisablePostgres`

The backup provider is disabled while the sync decides, right after it read the providers: the provider update must wait for the sync's transaction (its FOR SHARE read blocks the UPDATE), so the pause is decided on a provider state no disable has overtaken. Without the lock the disable commits first and the sync pauses gone on the stale state that backup still serves the key.

- `` if err := tx.Exec(`SELECT pg_advisory_xact_lock(667)`).Error; err != nil { ``: An unrelated backend waits for an advisory lock the sync's backend holds, so a check for any backend the sync blocks would pass without the disable waiting. It waits on another lock than the provider row: a second waiter on that row would queue ahead of the disable and become its blocker instead.
- `pid := disablePID.Load()`: Only the disabling backend, blocked by the sync's backend, counts; the unrelated waiter does not.
- `require.True(t, r.gonePaused(t))`: Decided while backup's provider was active, the pause was safe then; the disable, ordered after it, is the administrator's own change.

## sync_tx_pg_test.go

### `syncTxDB`

syncTxDB opens a pool on a throwaway schema holding one table, rows, with row 1. extra is appended to the DSN as connection parameters.

### `TestSyncTxOwnedTransactionIsReadCommittedPostgres`

a transaction Do starts is READ COMMITTED even when the server's default is REPEATABLE READ, and carries the lock budget.

### `TestSyncTxRefusesInheritedNonReadCommittedPostgres`

Do refuses to join an outer transaction that is not READ COMMITTED, before fn writes anything, and joins a READ COMMITTED one.

### `TestSyncTxBlockedWriterFailsBusyAndRollsBackPostgres`

a write blocked behind another transaction's row lock fails after the lock_timeout with ErrCatalogBusy, and the rollback undoes what the transaction wrote before it blocked.

## unit_of_work_pg_test.go

### `TestUnitOfWorkOwnedTransactionIsReadCommittedPostgres`

F1: the catalog admin's price writes rely on READ COMMITTED, so a transaction the unit of work starts is READ COMMITTED even when the server's default is REPEATABLE READ, with the same lock budget as an inbox sync transaction.

### `TestUnitOfWorkRefusesInheritedNonReadCommittedPostgres`

F1: the unit of work refuses to join an outer transaction that is not READ COMMITTED, before fn runs, and joins a READ COMMITTED one.

### `TestUnitOfWorkBlockedWriteFailsAsConflictPostgres`

Lock budget: an admin write blocked behind another transaction's row lock fails after the lock_timeout with a typed conflict (HTTP 409, retry), not a hang or a 500, and the rollback undoes what it wrote before it blocked.

## unknown_unit_pg_test.go

### `TestRoutedGuardRefusesAReplacementPricedWithAnUnknownUnitPostgres`

Legacy discovery stored a price that carries both text rates and a unit this build cannot price. The billing ceiling refuses that whole price, so pausing the cheaper valid offering, which would route the key to it, is refused and nothing is written.

- `var stored int64`: The stored price kept the unknown unit.

## unlinked_price_pg_test.go

### `longKey`

longKey is a routing name longer than a model id (64 characters), which the offerings backfill leaves unlinked.

### `longKeyOffering`

longKeyOffering is an active offering of longKey with no model, priced 4 per prompt and completion token: the key's only route.

### `TestSetUnlinkedOfferingPriceOnALongKeyPostgres`

An unlinked offering of a routing name too long for a model id stays editable: its price is written (manual, with a matching legacy cost before cutover); a write over a price other than the one read is the stale-version 409; and a prompt-only price that leaves the key's only route unbillable is refused.

### `TestSetUnlinkedOfferingPriceChecksThePriceUnderTheLockPostgres`

The price check runs under the key's offering-row lock: a transaction holding that row reprices it (4 to 5) while a write read at 4 waits. Once it commits the write reads 5 and is refused as stale, so the other administrator's price is not overwritten unseen. A check read before the lock would see 4, pass, and overwrite 5.

## upstream_guard_pg_test.go

### `TestOverrideConditionalOnTheUpstreamIDRefusesARemapCommittedWhileItWaitedPostgres`

The pricing script read offering "o" forwarding upstream id o and priced it from that model; an administrator's remap (the model lock, then the offering's upstream id, as MapDiscovered takes them) commits while the script's override waits on the model lock. Under the lock the override finds the offering forwarding o-remapped, not the o it was priced for, and is refused 409 with nothing written: the override 300 stays open and the offering keeps billing 300. Unconditional, the write landed on the remapped offering.
