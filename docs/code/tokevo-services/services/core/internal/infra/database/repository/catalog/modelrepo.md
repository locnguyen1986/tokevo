# tokevo-services/services/core/internal/infra/database/repository/catalog/modelrepo

## discovery_repository.go

### `DiscoveryRepository`

DiscoveryRepository stores what providers' syncs listed, with plain GORM on the transaction-aware handle.

### `DiscoveryRepository.Upsert`

Upsert writes one statement for the batch. A later row with the same (provider, upstream id) wins, because one INSERT ... ON CONFLICT cannot touch a row twice. A stored row is updated only by a sighting at least as recent as its last_seen_at: a sync that listed earlier but writes later (another replica, a stalled request) never moves last_seen_at backwards or replaces a newer listing's payload and price, which the stale-miss and stale-price checks rely on.

- `slices.SortFunc(batch, func(a, b *dbschema.ProviderDiscoveredModel) int {`: One lock order for every batch: the statement locks the rows it updates in the order of its VALUES, so two syncs listing the same ids in different orders would otherwise each lock one row and wait for the other's (a deadlock).

### `DiscoveryRepository.capRaw`

capRaw replaces oversized or invalid raw payloads with a marker. The size that counts is the one the column check measures, the uncompressed jsonb size, which can exceed the text length; PostgreSQL measures it for every payload in one query. A NUL escape is valid JSON that jsonb cannot store and would fail that one query, and so the whole batch; it is replaced first (replaceNULEscapes).

### `replaceNULEscapes`

replaceNULEscapes rewrites every \u0000 escape inside a JSON string of raw, valid JSON, as \ufffd (the replacement character, same length). PostgreSQL's jsonb has no representation for U+0000. An escaped backslash followed by the text u0000 is left alone. raw is returned as is when it has no such escape.

- `if out != nil {`: Any other escape, \" and \\ included, is copied whole.

### `sightingColumns`

sightingColumns are the columns a stale-sighting check reads; the raw payload and reported price are not decoded.

### `DiscoveryRepository.ListSightings`

ListSightings reads only the provider's rows that name an offering of q: mapped to one of its ids, with one of its upstream ids, or suggesting one of its model keys, and only the columns sightedAfter needs.

### `nonEmptyUints`

nonEmptyUints and nonEmptyStrings keep an IN list valid when empty: no id is 0 and no stored id or key is empty, so the placeholder matches nothing.

### `inboxScan`

inboxScan is one row of the inbox query: the discovered row, its offering's sync state, the cost in force before sync (eff_\*), the newest synced cost (syn_\*) and the price-changed view's fallback baselines.

### `inboxScan.AckPrice`

AckPrice is the acknowledged cost version's price; PrevPrice the synced version before the newest. They are the price-changed view's baselines when the offering has no manual or legacy cost.

### `inboxQuery`

inboxQuery joins each discovered row to its live offering; the cost in force before sync (eff: open manual, else open legacy, else, only when the offering has neither, open synced); the newest synced cost version (syn); the acknowledged version's price (ack) and the synced version before syn (prev).

### `DiscoveryRepository.ListView`

ListView runs one inbox view. "Price changed" lists a mapped row whose newest synced version is unacknowledged and prices differently, by domainmodel.PricingHash (the hash sync uses), from a baseline: the manual or legacy cost in force when there is one (so a synced cost on a backfilled offering still shows); else the acknowledged version; else the synced version before it.

### `inboxScan.priceChanged`

priceChanged reports whether the row's newest synced cost prices differently from its baseline (see ListView). With no baseline (the only synced version, never acknowledged, on an offering with no other cost) there is nothing to compare, so no change.

### `DiscoveryRepository.SetMapped`

SetMapped is one conditional UPDATE: a concurrent map of the same row blocks on the row lock and then finds it mapped.

### `DiscoveryRepository.MapIfOpen`

MapIfOpen is one conditional UPDATE, so an admin's map or ignore that lands after sync read the row is never overwritten.

### `DiscoveryRepository.UnmapOffering`

UnmapOffering is one UPDATE; it may match no row.

### `DiscoveryRepository.SetIgnored`

SetIgnored is one conditional UPDATE, so a concurrent ignore of the same row waits for the first's row lock and then matches nothing: zero rows on a row that exists is an ignore already done (false), never a second timestamp.

## model_alias_repository.go

### `ModelAliasGormRepository`

ModelAliasGormRepository persists model aliases. Aliases are platform-wide, like the provider models they rename; there is no organization filter.

### `uniqueViolationCode`

uniqueViolationCode is Postgres SQLSTATE unique_violation.

### `ModelAliasGormRepository.Upsert`

Upsert inserts the alias or replaces the alias of a model that already has one; updated_at moves on replace. The alias UNIQUE constraint still guards two models claiming one alias — the service checks first, this is the backstop.

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).
- `var pgErr *pgconn.PgError`: Only a unique violation is a collision (another model already holds this alias); a lost connection or a timeout is an internal failure, not a 409 the admin would read as "pick another name".

### `ModelAliasGormRepository.Delete`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

## model_catalog_repository.go

### `ModelCatalogGormRepository`

Model catalogs are platform-wide, not org-scoped — same as providers/ provider_models (see provider_repository.go). This repository intentionally never filters by organization_id.

### `ModelCatalogGormRepository.Create`

- `defer domainmodel.NoteCatalogWrite()`: A catalog's active flag and deletion decide whether its models resolve (domainmodel.ResolutionCache), so every write bumps the catalog version.
- `if catalog.Lifecycle.Valid() {`: Only Create writes an explicit lifecycle; Update never does, so a stale read cannot undo a SetLifecycle.

### `ModelCatalogGormRepository.Update`

Update writes the catalog's non-zero fields except active, lifecycle and public_id. Legacy sync refreshes a catalog from a struct it read earlier; were active written, a retirement committed in between would be undone with active=true beside lifecycle=retired, and were public_id written, a draft's rename committed in between would be undone while its offerings stay on the new id. SetLifecycle (and BatchUpdateActive) and SetPublicID are the writers of those columns.

- `defer domainmodel.NoteCatalogWrite()`: A catalog's active flag and deletion decide whether its models resolve (domainmodel.ResolutionCache), so every write bumps the catalog version.

### `ModelCatalogGormRepository.SetPublicID`

SetPublicID writes the model's public id alone.

### `ModelCatalogGormRepository.UpdateEditableColumns`

UpdateEditableColumns writes only the named columns, so the active flag a stale read carries never undoes a SetLifecycle.

### `ModelCatalogGormRepository.DeleteByID`

- `defer domainmodel.NoteCatalogWrite()`: A catalog's active flag and deletion decide whether its models resolve (domainmodel.ResolutionCache), so every write bumps the catalog version.

### `ModelCatalogGormRepository.BatchUpdateActive`

- `defer domainmodel.NoteCatalogWrite()`: A catalog's active flag and deletion decide whether its models resolve (domainmodel.ResolutionCache), so every write bumps the catalog version.

### `ModelCatalogGormRepository.SetLifecycle`

SetLifecycle writes lifecycle and active = (l == live) in one statement, so request paths that read active never see the two disagree. It is the only writer of lifecycle.

### `ModelCatalogGormRepository.LockForUpdate`

LockForUpdate locks one model row until the caller's transaction ends. It is the single lock every catalog admin write takes, whatever key its offerings carry.

## offering_price_repository.go

### `OfferingPriceRepository`

OfferingPriceRepository stores the append-only cost and sell-price versions with plain GORM on the transaction-aware handle.

An append closes the open version with the same key and inserts the new one in one transaction: the caller's, or its own (READ COMMITTED, bounded by a 5 s lock_timeout). Every append and close of a key takes, in order:

1. the parent rows the key's versions reference, FOR KEY SHARE: the model (sell prices), then the offering (costs, and a sell override). The insert's foreign key check takes this same lock anyway; taking it first means a writer that must wait for a parent row lock held by inbox sync or the catalog admin (LockByModelKey, LockForUpdate) waits before it holds the key's lock, so it cannot deadlock with that holder writing the same key. It blocks only a FOR UPDATE, a delete or a key change of the parent until the writer's transaction ends.
2. the key's transaction-scoped advisory lock (versionKey.lock), which blocks only other appends and closes of the same key until the writer's transaction ends.

Under the locks it reads every version of the key and refuses a start before any earlier version starts or ends, then closes by id the one open version it read.

That relies on READ COMMITTED, where each statement after the lock sees what the previous lock holder committed. An older snapshot (REPEATABLE READ, SERIALIZABLE) can miss a version another writer appended and closed, and commit an overlapping version that neither the one-open unique index nor the per-row interval CHECK catches. So a caller's transaction at another level is refused (ErrPriceVersionIsolation) before anything is written. A unique violation or serialization failure that still occurs comes back as ErrPriceVersionConflict, and nothing is written. The interval CHECK of the schema refuses any version that would end before it starts.

### `openPricesSQL`

openPricesSQL reads the open sell versions of a set of models, the open cost versions of a set of offerings and those offerings' identity (the fields routing selects by and the forwarder sends, with their provider's state) in ONE statement: every statement reads one snapshot at any isolation level, so a sell and a cost published together are never paired with the other's old version, nor a price with the upstream id it did not belong to, with no transaction of its own and one round trip.

### `openPriceRow`

openPriceRow is one row of openPricesSQL.

### `openPriceRow.ModelPublicID`

The identity columns, set on an 'offering' row only.

### `OfferingPriceRepository.OpenPrices`

OpenPrices reads the open sell versions of modelCatalogIDs, the open cost versions of providerModelIDs and those offerings' identity (domainmodel.OfferingIdentity; an offering that is gone has none) in ONE statement (openPricesSQL), so they come from one snapshot whatever the isolation level: a publication committed while it runs cannot pair a new sell with an old cost or the reverse, nor a new price with an old upstream id. Inference reads every request's prices and identity through it, with no cache, so every core replica charges the versions open when the request is priced and forwards to the upstream id read with them. It takes no lock and writes nothing; inside a caller's transaction it reads in that transaction.

- `models, offerings := pq.Array(int64IDs(modelCatalogIDs)), pq.Array(int64IDs(providerModelIDs))`: Each list is ONE array parameter: an IN list binds one parameter per id and a large catalog passes Postgres' 65,535 bind parameter limit. An empty array matches nothing.

### `versionKey`

versionKey is one key of a version table: every version of one offering and source, or of one model and offering-or-default. At most one of a key's versions is open.

### `versionKey.lock`

lock names the key's advisory lock.

### `versionKey.parents`

parents are the rows the key's versions reference, in lock order (model before offering); lockAndRead locks them FOR KEY SHARE before the advisory lock.

### `parentRow`

parentRow is one row a version's foreign key references.

### `sellKey`

sellKey is the platform-wide key for a model and an offering, or the model default when providerModelID is nil (0 in the lock name, as in the unique index).

### `versionState`

versionState is what an append or close needs of a key's versions: the open one, if any, and the latest instant any version starts or ends.

### `OfferingPriceRepository.inTx`

inTx runs fn in the caller's transaction when it is READ COMMITTED (another level is refused with ErrPriceVersionIsolation before fn runs), or in its own READ COMMITTED transaction with a 5 s lock_timeout, so a writer blocked on a lock fails instead of hanging. A caller's transaction keeps the caller's timeouts.

### `OfferingPriceRepository.lockAndRead`

lockAndRead takes the key's locks in the repository's order and reads the key's state. First the parent rows FOR KEY SHARE (the lock the insert's foreign key check takes; a parent row already deleted is simply absent, and the insert then fails on the key), then the advisory lock (pg_advisory_xact_lock on a hash of the key's name), which blocks only other appends and closes of a key with the same hash. Both are held until this transaction ends. Rows of the version table are not locked by the read.

### `OfferingPriceRepository.closeVersion`

closeVersion closes the open version id that lockAndRead returned, and only it, at the instant at. A version another writer closed meanwhile is a conflict, never a reason to close a different one.

### `OfferingPriceRepository.closeOpen`

closeOpen closes the key's open version now, by the same rules as an append: never before any version of the key starts or ends.

### `versionWriteError`

versionWriteError types a write failure: a unique violation (another open version of the key) or a serialization failure (a version this snapshot read was changed) is ErrPriceVersionConflict; anything else is a database error.

### `logClose`

logClose starts the structured line a close writes: a version keeps its creator and reason, so who closed it and why are recorded here.

## provider_model_repository.go

The writers below set only the columns they name, with UpdateColumns on a map, so NULL and 0 are written; a struct Updates would skip them. Each one changes what a model id resolves to, so each notes a catalog write.

### `ProviderModelGormRepository`

Provider models are platform-wide, not org-scoped — same as their parent Provider (see provider_repository.go). This repository intentionally never filters by organization_id.

### `ProviderModelGormRepository.applyFilter`

- `sql = sql.Where(field.Or(cond1, cond2, cond3, cond4))`: One parenthesised group. Chaining .Or() onto the query made it `... AND active AND a OR b OR c OR d`, so a row matching b, c or d escaped every other filter (active, provider, catalog).

### `ProviderModelGormRepository.Create`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.Update`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.UpdateEditableColumns`

UpdateEditableColumns writes only the named columns, so the fields a stale read carries for price, price source, activation and the offering columns are never written.

### `editableColumnUUIDs`

editableColumnUUIDs are the error ids of one updateSelectedColumns caller.

### `updateSelectedColumns`

updateSelectedColumns writes the named columns of one live row from values, a schema struct, plus updated_at. Selecting the columns makes GORM write them even when zero, and leaves every other column alone. A name outside allowed is refused before anything is written.

### `ProviderModelGormRepository.UpdateDiscovered`

UpdateDiscovered never writes Active or upstream identity. A concurrent admin disable/alias edit must not be overwritten by a stale discovery snapshot. It writes the price only while the row's pricing_source is 'synced', so a manual price survives sync.

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.UpdateListed`

UpdateListed is legacy sync's write of a listed row (a provider without native discovery). It writes the row as before, except the price and pricing_source: the price goes through the same conditional write as UpdateDiscovered, and the source is never written from sync's read. priced says whether the listing carried a price: without one the row's price is the stale one sync read, so the price is not written at all.

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.writeSyncedPrice`

writeSyncedPrice is sync's one price write. The price moves only while the row is still 'synced' at write time, so an admin edit that landed after sync read the row keeps its price.

### `ProviderModelGormRepository.DeleteByID`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.ListActiveModelPublicIDs`

ListActiveModelPublicIDs returns every distinct model_public_id of an ACTIVE row (soft-deleted rows excluded). The bare-id index is its only reader: an inactive or retired row can serve nothing, so it must neither answer a bare id nor block one. A retired bare "deepseek-flash" row would otherwise stop a request for "deepseek-flash" reaching the canonical "deepseek/deepseek-flash" that replaced it.

### `ProviderModelGormRepository.BatchUpdateActive`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.BatchUpdateModelDisplayName`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderModelGormRepository.SetRoutePositions`

SetRoutePositions sets route_position per offering, in id order so two concurrent reorders lock rows in the same order. nil writes NULL.

### `ProviderModelGormRepository.Pause`

Pause sets paused_at and paused_reason together.

### `ProviderModelGormRepository.Resume`

Resume writes NULL to paused_at and paused_reason.

### `ProviderModelGormRepository.SetActive`

SetActive writes active and nothing else.

### `ProviderModelGormRepository.SetUpstreamModelID`

SetUpstreamModelID sets provider_original_model_id alone.

### `ProviderModelGormRepository.SetModelKey`

SetModelKey sets model_public_id alone on the offerings ids, in one UPDATE ... WHERE id IN (ids). A soft-deleted or missing id is a not-found error, so a caller never re-keys fewer rows than it read.

- `var pgErr *pgconn.PgError`: Another offering of one of their providers already carries the key, a soft-deleted one included: the admin's to resolve, so a conflict.

### `ProviderModelGormRepository.SetMissedSyncs`

SetMissedSyncs sets missed_syncs per offering, in id order.

### `ProviderModelGormRepository.SetMissListedAt`

SetMissListedAt sets last_miss_listed_at to at on the offerings ids, unless it is already later: a miss applied late, from an older listing, never moves it backwards.

### `ProviderModelGormRepository.SetPricingMirror`

SetPricingMirror writes pricing and pricing_source = 'manual', so native sync no longer rewrites the price.

### `ProviderModelGormRepository.LockByModelKey`

LockByModelKey locks every offering of the model key, in id order, until the caller's transaction ends. Outside a transaction the lock would be released at once, so that is refused.

### `ProviderModelGormRepository.HasDeletedOffering`

HasDeletedOffering looks past soft deletion: the unique key on (provider_id, model_public_id) still counts a deleted row.

### `ProviderModelGormRepository.updateColumns`

updateColumns writes the named columns of one live offering and reports a missing one as not found.

## provider_repository.go

### `ProviderGormRepository`

Providers are platform-wide, not org-scoped — the schema's own comment confirms org-scoping this table never shipped as a real feature. This repository intentionally never filters by organization_id.

### `ProviderGormRepository.applyFilter`

- `sql = sql.Where(field.Or(cond1, cond2, cond3))`: One parenthesised group; see ProviderModelGormRepository.applyFilter.

### `ProviderGormRepository.Create`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).
- `model := dbschema.NewSchemaProvider(provider)`: Providers are platform-wide (see admin_provider_route.go — /v1/admin/providers is platform-scoped). NewSchemaProvider's orgIDToPtr already maps the domain's OrganizationID == 0 sentinel to a NULL organization_id column, so no org needs to be resolved here.

### `ProviderGormRepository.Update`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).
- `_, err := p.WithContext(ctx).Where(p.ID.Eq(model.ID)).`: Updates skips zero values unless the column is selected, and an empty key, hint, metadata or header set is how each of them is cleared. last_synced_at is left out: model sync owns it (provider_sync_stamps.go).

### `ProviderGormRepository.DeleteByID`

- `defer domainmodel.NoteCatalogWrite()`: Any write can change what a model id resolves to (domainmodel.ResolutionCache).

### `ProviderGormRepository.ActiveForShare`

ActiveForShare reads whether each provider is active, locking the rows FOR SHARE in id order until the caller's transaction ends, so a provider update (UPDATE providers, as disabling one does) waits for the caller's decision or, committed first, is what the read sees. A deleted provider is absent. Catalog callers take it after the model lock. Outside a transaction the lock would be released at once, so that is refused.

## provider_sync_stamps.go

### `ProviderSyncStamps`

ProviderSyncStamps writes providers.last_synced_at, the time of the last sync of any kind, and providers.misses_counted_at, the time of the last sync that claimed the miss count, with the database clock, so replicas with skewed clocks agree on the gap between syncs. misses_counted_at is written only here, by raw SQL; it is not on the GORM schema, so no provider write can clear it.

### `ProviderSyncStamps.ClaimMissCount`

ClaimMissCount is one conditional UPDATE on misses_counted_at: of two overlapping qualifying syncs, only the first to run it is stamped. A subset or otherwise unqualified sync never touches misses_counted_at, so it cannot postpone the next count.

### `ProviderSyncStamps.Stamp`

Stamp records a sync in last_synced_at alone.

## virtual_model_repository.go

### `VirtualModelGormRepository`

VirtualModelGormRepository persists virtual models (ADR-0005). The table is created by migration 000004; nothing here is auto-migrated.
