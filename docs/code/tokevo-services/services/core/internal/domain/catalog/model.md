# tokevo-services/services/core/internal/domain/catalog/model

## admission_rate.go

### `ModelKeyRate`

ModelKeyRate is the model-wide rate admission prices a request at when the offering it is routed to carries no legacy price of its own (pricing.DBSource.LookupCatalog): per unit, the highest amount across every active row in rows, whatever its provider's state, its paused state or its model. rows are the rows serving one model key (model_public_id), as FindByModelKey returns them. The lines come out sorted by unit; an empty price when no active row prices anything.

### `PriceLineRefusal`

PriceLineRefusal says why admission refuses a price carrying l, or "" when it can price l: a unit this build cannot price (KnownPriceUnit) or a negative amount. It is the one line check of both the admission ceiling (billingceiling.collapse), which refuses the whole price for such a line, and the billable check (PricesRequiredUnits), so the two never disagree on a rate.

- `return fmt.Sprintf(`: A unit this build cannot price is not zero: ignoring it would silently drop a real charge out of the bound.

### `AdmissionPricing`

AdmissionPricing is the price admission charges a request routed to pm: its legacy price (provider_models.pricing) when that carries any line (LegacyBillable), else keyRate, the model-wide rate of its key (ModelKeyRate).

### `AdmissionBillable`

AdmissionBillable reports whether admission can price every unit it requires of a request routed to pm in the dialect pm serves, at the price it would charge (AdmissionPricing): pm's own legacy price, or the model-wide rate of keyRows (ModelKeyRate), the rows serving pm's key, when pm has none. The dialect is pm's own (DialectPrice): a rate borrowed from another upstream only prices the units, it never chooses them. Nil is not billable.

### `DialectPrice`

DialectPrice is the price pm's dialect is classified at (ServedDialectAt): its own legacy price when that carries any line, else the model-wide rate of the rows of keyRows with pm's upstream id (ProviderOriginalModelID), so an unpriced nova-3 row borrowing its upstream's per-second tariff is a transcription offering, and a per-second tariff of another upstream under the same key never turns a text offering into one. A row with no upstream id has no such evidence.

## bare_model_index.go

### `bareIDIndex`

bareIDIndex maps a bare model id ("gpt-6-astra") to the catalog ids that carry it under exactly one namespace ("openai/gpt-6-astra"), keyed case-insensitively. It is what keeps a bare-id lookup off the database: an id no vendor carries costs no query, and one that exists is read by its indexed model_public_id. Every request with an unknown id without a `/` reaches the bare step, so a pattern scan of provider_models there would be a table scan per uncached miss.

It is built from the ids of ACTIVE provider_models rows, and rebuilt after a catalog write in this process (CatalogVersion) or after ResolutionCacheTTL, the bound another replica's write already has. A stale index is never served: its miss would be cached as a resolution under the new version. The zero value is ready.

### `bareIDIndex.loads`

loads makes concurrent rebuilds one catalog read, which no single request's cancellation can end. Rebuilds are keyed by the catalog version their callers saw, so a request that began after a catalog write never joins a read that began before it.

### `bareIDs`

bareIDs is one build of the index.

### `bareIDs.namespaced`

namespaced maps a lowercase model name to the ids "\<vendor>/\<model>".

### `bareIDs.unnamespaced`

unnamespaced holds the lowercase form of every catalog id without a namespace ("tokevo-1-preview").

### `bareIDs.candidates`

candidates returns the namespaced ids a bare `key` may resolve to. A case variant of a catalog id of its own ("Tokevo-1-Preview") resolves to none: the exact step matches the stored spelling only, and the bare step must not then send that id to another vendor's model.

### `bareIDIndexLoadTimeout`

bareIDIndexLoadTimeout bounds one rebuild. The load runs detached from the request that started it, so this, not that request, decides when it stops.

### `bareIDIndex.lookup`

lookup returns the namespaced ids for `bare`, rebuilding the index first when it is missing or stale. Callers waiting on a rebuild share it and may stop waiting when their own ctx ends. A failed rebuild is returned to all of them and leaves the index as it was, so the next lookup asks again.

- `defer func() {`: singleflight re-panics on its own goroutine, out of reach of the request's recovery middleware: turn a panic into a failure.
- `version := CatalogVersion()`: Read BEFORE the load (it is at least `observed`): a write that lands during it moves the version on, and the next lookup rebuilds.
- `current, done := x.ids, x.built && x.version == version && now.Before(x.expires)`: A rebuild may have finished between the caller's check and this call: use it instead of reading the catalog again.
- `if !x.built || version >= x.version {`: A rebuild that began before a newer one finished never replaces it.

### `familyVendors`

familyVendors are the bare-id families a dialect already pins to a vendor: the Messages handler retries "claude-x" as "anthropic/claude-x" and System One retries "jev-x" as "jev/jev-x" (handlers/inference/modelgate pins the two lists together).

### `BareIDFamilyVendor`

BareIDFamilyVendor returns the vendor a bare id's family pins it to, if any.

### `scopeToFamilyVendor`

scopeToFamilyVendor keeps only the family's own vendor for a pinned bare id. Another vendor's "acme/claude-x" never answers a bare "claude-x": the dialect would choose "anthropic/claude-x", and when that row is missing the Messages handler discovers Anthropic's models rather than serving a different vendor's copy.

### `indexBareIDs`

indexBareIDs groups ids of the form "\<vendor>/\<model>" by lowercase model, and records ids without a namespace. Ids with more than one namespace ("hf/org/deep") or an empty segment are nobody's bare id.

### `SingleModelPublicID`

SingleModelPublicID returns the model_public_id every row carries. ok is false for no rows and for rows of two ids.

## catalog_metrics.go

### `catalogOfferingPaused`

Prometheus series for inbox-mode provider sync. Registered explicitly by bootstrap/runtime/metrics.go, like every other domain collector.

catalogOfferingPaused counts automatic pauses, by reason.

### `catalogOfferingResumed`

catalogOfferingResumed counts automatic resumes of missed-sync pauses.

### `catalogLastOfferingGone`

catalogLastOfferingGone is the alert signal: sync would have paused an offering the provider stopped listing, or resumed one it lists again, and left it as it was because routing would then select a missing or unbillable offering for its model key.

### `catalogLastOfferingAtRisk`

catalogLastOfferingAtRisk is the alertable state: per provider, the offerings its most recent miss-counting sync left running although the provider no longer lists them, or paused although it lists them again, to keep their model key routed to a billable offering.

### `catalogInboxRows`

catalogInboxRows is the size of each Discovery inbox view.

### `CatalogPrometheusCollectors`

CatalogPrometheusCollectors returns the catalog sync collectors for explicit registration by bootstrap.

### `refreshInboxGauge`

refreshInboxGauge recounts the three inbox views. It is best-effort: a failed read is logged and leaves that view's gauge as it was.

## catalog_sync.go

### `CatalogSyncMode`

CatalogSyncMode is what a provider sync writes, set by TOKEVO_CORE_CATALOG_SYNC_MODE and read once at startup.

### `CatalogSyncLegacy`

CatalogSyncLegacy creates models and offerings from what a provider lists, as sync always has. It is the default.

### `CatalogSyncInbox`

CatalogSyncInbox only records what a provider lists in the Discovery inbox; an administrator publishes. See ProviderService.syncToInbox.

### `ParseCatalogSyncMode`

ParseCatalogSyncMode reads the setting trimmed and case-insensitively. Anything but "inbox" is legacy; an unknown value is logged.

### `CatalogTx`

CatalogTx runs fn in one database transaction. fn must use the context it is given, which carries the transaction. The transaction is READ COMMITTED, which the sync's rereads under a lock rely on (linkExisting); an implementation refuses an inherited transaction at another level with ErrCatalogTxIsolation, and reports a lock or statement that ran out of its time budget as ErrCatalogBusy.

### `ErrCatalogBusy`

ErrCatalogBusy is wrapped when a catalog sync transaction gave up waiting for a lock or a statement (its lock_timeout or statement_timeout). The transaction was rolled back; the next sync retries.

### `ErrCatalogTxIsolation`

ErrCatalogTxIsolation is wrapped when CatalogTx.Do is asked to join a transaction that is not READ COMMITTED. Nothing was written.

### `SyncStamps`

SyncStamps records when a provider was last synced, so that overlapping syncs (several replicas, a restart, an admin sync next to the cron) count one missed sync per absence, not one per sync.

### `SyncStamps.ClaimMissCount`

ClaimMissCount stamps the provider's miss-count claim (and its last_synced_at) with the database clock only if the previous claim is unset or at least minGap old, and reports whether it did. Only a sync that qualifies to count misses calls it, and only one that claims counts them. The claim is kept apart from last_synced_at, so a sync that does not qualify never postpones the next count.

### `SyncStamps.Stamp`

Stamp sets last_synced_at to the database clock unconditionally; it leaves the miss-count claim alone.

### `MissedSyncMinGapFallback`

MissedSyncMinGapFallback is the shortest time between two syncs of one provider that may each count a missed sync when the sync interval is not known. With a known interval the gap is half of it (missedSyncMinGap).

### `InboxSync`

InboxSync holds what inbox-mode sync writes through. With Mode legacy (or the zero value) none of it is used.

### `InboxSync.Stamps`

Stamps debounces missed-sync counting per provider.

### `InboxSync.SyncInterval`

SyncInterval is the periodic sync interval (MODEL_SYNC_INTERVAL_MINUTES); zero when unknown.

### `InboxSync.Invalidate`

Invalidate clears the pricing caches after each committed model group that appended a cost, paused or resumed.

### `InboxSync.OfferingProblems`

OfferingProblems answers, in the sync's transaction and with one read of their versions, whether prices come from the offering versions (PRICE_SOURCE=offerings; offerings false otherwise) and, if so, why each of rows cannot be priced from its versions, keyed by row id (none: it can, which is pricesource.Candidate's rule). Under offerings the resume and pause decisions judge it instead of provider_models.pricing. Nil: legacy.

### `InboxSync.Now`

Now and NewPublicID default to time.Now and idgen.

### `InboxSync.missedSyncMinGap`

missedSyncMinGap is half the sync interval, or MissedSyncMinGapFallback when the interval is unknown.

### `ProviderService.CatalogSyncMode`

CatalogSyncMode reports the mode this service syncs in.

### `SyncReasonReported`

SyncReasonReported is the reason recorded on a cost version sync appends.

### `maxDiscoveredUpstreamIDLen`

Column limits of provider_discovered_models, in characters (varchar).

### `PostgresStorableText`

PostgresStorableText reports whether PostgreSQL can store s in a text or varchar column: valid UTF-8 with no NUL byte.

### `maxOfferingDisplayNameLen`

Column limits of provider_models for the free text an exact-match offering copies from a listing entry, in characters (varchar).

### `storableText`

storableText makes listing text fit a varchar(n) column: invalid UTF-8 and NUL bytes dropped (PostgresStorableText), surrounding space trimmed, then cut to at most n characters on a rune boundary.

### `jsonbStorable`

jsonbStorable reports whether PostgreSQL's jsonb can store v: it has no representation for U+0000, which json.Marshal writes as \u0000.

### `boundListingText`

boundListingText makes the text an offering built from a discovered row (OfferingFromDiscovered: sync's exact match, an administrator's map) storable, so one long or malformed entry cannot abort the write: the display name and category are cut to their columns (storableText), the display name falling back to the model's, then the upstream id, when nothing is left, and provider flags or a reasoning config holding a NUL are dropped. The upstream id and model key need nothing: sync skips an id PostgreSQL cannot store or longer than its column, and the key is the model's public id.

### `truncateBytes`

truncateBytes cuts s to at most n bytes, for a log line.

### `discoveredFromListing`

discoveredFromListing turns one listing entry into the discovered row sync stores. The raw payload is the upstream's own description, with its id (and display name and canonical slug, when only the parsed entry has them) so OfferingFromDiscovered can rebuild the entry from it.

- `payload = nil`: CapDiscoveredRaw stores {} for an empty payload.
- `if jsonbStorable(price) {`: The reported price is stored in its own jsonb column, marshalled apart from the sanitized raw payload, so it is validated on its own: a line whose unit or currency holds U+0000, which jsonb cannot store, would fail the provider's whole batch. Such a price is dropped, never partly kept; the row itself, its id, raw payload and limits are still recorded.
- `if key := NormalizeModelKey(provider.Kind, id); key != "" && utf8.RuneCountInString(key) <= maxSuggestedMod...`: A suggestion too long for its column is omitted, never truncated: a cut key could name a different model. No offering's key is that long (provider_models.model_public_id has the same limit), so nothing it could match is lost.

### `ProviderService.syncToInbox`

syncToInbox is a sync of one provider in inbox mode. It:

1. upserts a discovered row for every model listed, setting last_seen_at;
2. links a new, unignored row to the provider's existing offering with the same upstream id, or, when the provider has no offering of the row's model key but a model has that public id, creates an inactive, unpriced, unordered offering for it; a row whose key the provider already offers under another upstream id waits for an explicit map;
3. appends a synced cost version for a mapped row whose reported price differs from the offering's newest synced cost;
4. resets a listed offering's missed-sync count to 0 and resumes a missed-sync pause (never an admin one), on every sync, including a selection, unless the resume would route its model key to an unbillable offering where a billable one was selected (then it alerts instead; see resumeKeepsRoutedBillable), billable meaning at the price admission charges, the model-wide rate of the key for an offering with no legacy price (AdmissionBillable, ModelKeyRate);
5. last, and only when countMisses is set (not for native discovery, whose list is the inventory narrowed by the price feed), the sync is full (no selection), listed at least one model, and claimed the provider's miss count (no other such sync of it in the last missedSyncMinGap; a subset or unqualified sync stamps last_synced_at only and does not count), counts a missed sync for each mapped offering not listed, and for each unmapped offering whose upstream id and model key are both unlisted, pausing it at GoneAfterMissedSyncs only when the offering routing would then select for its model key exists and is billable (otherwise it alerts instead; see pauseKeepsRoutedBillable). A planned miss is dropped when, rechecked under the model's lock, a discovered row shows a newer sync saw the offering after this sync's listing time.

Misses are counted model by model, each in its own transaction; a sync that fails partway keeps the misses it already committed, and the claim keeps a retry within the gap from counting them again.

It never creates a model, an active offering or a sell price, never writes provider_models.pricing or active, and ignores auto-enable. Each model group's writes take the model locks the catalog admin service takes (LockKeyModels: its model and every model serving one of its keys, ascending), so a sync and an admin change to any model sharing a key serialize. It returns the offerings it created.

- `now := listedAt.UTC()`: The listing's time is when its fetch started (ListingStart, read by the caller before fetching), never when the response arrived: a listing produced before a newer one but delayed past it keeps its older time, so the stale-sighting checks under the model lock reject it.
- `log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).`: PostgreSQL text cannot hold a NUL byte or invalid UTF-8, so one such id would fail the provider's whole batch. No offering can forward it either: it is left out, the rest are recorded.
- `log.Warn().Uint("provider_id", provider.ID).Str("provider", provider.DisplayName).`: It cannot be stored, and no offering's upstream id is that long (provider_original_model_id has the same limit), so it is left out rather than failing the provider's whole batch.
- `if err := in.Stamps.Stamp(ctx, provider.ID); err != nil {`: The stamp still records the sync; a claimed one was stamped above.
- `provider.LastSyncedAt = &now`: Only so a caller that returns this provider (registration, the sync endpoint) shows the sync. It is never persisted from here: the database stamp above, on the database clock, is authoritative.
- `if keep := keepUnlisted(provider); keep != nil {`: An offering the admin keeps while unlisted (sync_keep_unlisted_pattern) counts no miss and is never paused for its absence.
- `for _, phase := range []bool{false, true} {`: Listed offerings first (costs, resets, resumes), misses last.

### `ProviderService.linkDiscovered`

linkDiscovered maps each listed row that is neither mapped nor ignored to the unmapped offering of the provider whose stored upstream id, trimmed as the presence rule reads it (an exact stored id first), is the row's exactly. An existing offering is a concrete route to its own upstream id, so a row with a different id is never linked to it, even when both normalize to the same model key: linking would leave inference sending the old id while sync credited the new one's sightings and costs to it. Such a row stays in the inbox for an administrator to map. When the provider has no offering of the row's key, the row gets a new inactive offering of the model whose public id is that key, if such a model exists. Aliases are not considered. It updates discovered in place and returns the new offerings.

- `upstream := strings.TrimSpace(pm.ProviderOriginalModelID)`: Indexed by the trimmed stored id, as the presence rule (offeringListed) reads it; an offering stored exactly as the id wins over one whose stored value only trims to it.
- `continue`: An admin mapped or ignored the row, or remapped or moved the offering, since they were read.
- `continue`: The provider already offers the key under another upstream id: a replacement waits for an explicit mapping.

### `ProviderService.linkExisting`

linkExisting maps the open discovered row d to the existing offering pm, read before any lock, whose upstream id is d's. In one transaction it takes the lock the catalog admin service takes to change pm (the model's row lock, or the model-key lock for an offering with no model), so an admin remap of pm either commits before the link reads pm again or waits for the link to commit. Under the lock it rereads pm and links nothing when pm was deleted or now forwards another upstream id, carries another model key or belongs to another model: the row would name an id pm no longer forwards, and sync would credit its sightings and reported costs to pm. It relies on READ COMMITTED, the database default: the reread is a new statement, so it sees what a remap committed while the link waited for the lock. It reports whether it linked the row.

- `if current.ProviderOriginalModelID != pm.ProviderOriginalModelID || strings.TrimSpace(current.ProviderOrigi...`: The raw stored id must be the one read before the lock (no remap meanwhile) and, trimmed as the presence rule reads it, the row's.

### `sameModel`

sameModel reports whether two offering model ids name the same model, or both none.

### `ProviderService.createExactMatch`

createExactMatch creates the inactive offering of catalog for a discovered row, under the model's lock, and maps the row to it. It returns nil, without error, when the model, reread under the lock, no longer has the public id sync matched (renamed meanwhile), when the provider already offers the model (a concurrent sync or admin got there first) or when a deleted offering still holds the (provider, key) slot.

- `current, err := in.Catalogs.FindByID(ctx, catalog.ID)`: The catalog was read before the lock. A draft renamed since has moved to another public id, so this row no longer matches it exactly; the mapping is left to an administrator.
- `return errDiscoveredTaken`: An admin mapped or ignored the row meanwhile: undo the offering.

### `errDiscoveredTaken`

errDiscoveredTaken rolls back an exact-match offering whose discovered row an admin mapped or ignored while sync was creating it.

### `offeringSync`

offeringSync is what one sync does to one mapped offering.

### `offeringSync.upstream`

upstream and modelKey are the offering's provider_original_model_id and model key the plan was made from; upstream is also the id of the discovered row whose listing the plan used, which planOfferingSync requires to be the same. Applied under the model lock only while the offering still carries both: an admin remap meanwhile makes the listing evidence another upstream id's.

### `offeringSync.reported`

reported is the price the listed row reported; nil when none.

### `offeringSync.miss`

miss counts a missed sync (a full sync did not list the offering).

### `modelGroup`

modelGroup is the offerings of one model a sync touches. The model is ModelCatalogID, or, for an offering with no model row, the model key.

### `modelGroup.only`

only returns the group with only its missed (misses true) or only its listed offerings.

### `planOfferingSync`

planOfferingSync decides, per mapped offering of the provider, whether it was listed (and at what price) or missed, grouped by model in a stable order. countMisses is true only for a full sync that listed at least one model; only then is an offering no row maps to touched, and only to count a miss when the listing does not name it (offeringListed): its stored upstream id exactly, or its model key only for a row with no stored id.

- `if d.UpstreamModelID != strings.TrimSpace(byID[id].ProviderOriginalModelID) {`: The discovered rows and the offerings are two reads. A row is the offering's listing evidence only while both name one upstream id: an admin remap committed between the reads leaves the older read mapping the old id's row to an offering the newer read shows forwarding another id, and that row's price, sighting or absence is not the offering's. The offering then falls to the miss rule below, on its own upstream id and key. The stored id is compared trimmed, as the presence rule (offeringListed) reads it.
- `listedKeys := map[string]bool{}`: An offering no discovered row maps to (one the provider stopped listing before inbox sync first ran, so it never got a row) still misses when the listing does not name it (offeringListed): its stored upstream id exactly, or, for a row with none, its model key. Another entry normalizing to a remapped offering's key does not keep it, as in legacy sync.

### `inboxOutcome`

inboxOutcome counts what a sync changed, for the log line and metrics.

### `inboxOutcome.alerts`

alerts are offerings sync left as they were because pausing or resuming them would have left their model key routed to a missing or unbillable offering (lastOfferingAlert.resume tells which).

### `inboxOutcome.pausedIDs`

pausedIDs and resumedIDs are logged once the transaction commits.

### `lastOfferingAlert.resume`

resume reports a listed offering left paused; otherwise a missed one left running.

### `inboxOutcome.report`

report records the metrics and log lines of committed changes. When the sync counted misses, it also sets the provider's at-risk gauge to the number of offerings it left running or paused because the change would have left their model key routed to a missing or unbillable offering.

### `ProviderService.syncModelGroup`

syncModelGroup applies one model's share of a sync in one transaction, under the model's lock, reading the offerings again inside it so the last-offering check sees what an admin may just have changed. now is this sync's listing time.

- `if err := LockKeyModels(ctx, in.Catalogs, self, func(ctx context.Context) ([]uint, error) {`: Lock order, the catalog admin's (LockKeyModels): the row of the group's model and of every other model with a row serving one of the group's keys, FOR UPDATE in ascending id, before any other lock; then, for a group with no model, the model key's offering rows (LockByModelKey); then the providers of every row serving the keys FOR SHARE (ReadKeyRouting). Inference resolves a key across every listed model serving it, so the pause and resume decisions read that whole candidate set, and an admin write to any of those models (which takes the same locks) cannot change it until this transaction ends.
- `rt, err := ReadKeyRouting(ctx, in.Offerings, in.Catalogs, s.providerRepo, keys)`: The routing of the group's keys, the one candidate set definition the admin guard uses: every row serving each key whatever its model, the listing of their models, and their providers' state locked FOR SHARE in provider-id order, so a provider disable committed before this read is seen and one after it waits for this transaction (a provider update takes no model lock, so the two cannot deadlock). The group's own rows stand for theirs (Adopt), so a pause or resume below is seen by the next decision.
- `var seen []DiscoveredModel`: A sync that started later and listed an offering may have reset its count after this sync planned a miss for it, or appended the price it reported, a newer one than this sync's. Its upsert stamped the discovered rows with its later listing time (an upsert never moves that time backwards), so a row seen after now voids the planned miss and this sync's reported price, read here under the model's lock. The same rule guards a reset and a resume: a listing older than the offering's latest sighting, or than the miss that paused it, must not undo what the newer sync decided. Only the rows naming this group's offerings are read (sightingQuery), never every row of the provider.
- `continue`: Deleted, moved to another model, or remapped to another upstream id or key since the plan was made: its sighting, reported cost and miss were of what it no longer forwards.
- `return in.Offerings.SetMissListedAt(ctx, missed, now)`: Each applied miss records its listing time, so an older listing that names the offering and finishes later does not reset it (staleSighting).
- `var err error`: A model that started serving one of the keys between the read that chose the locks and the reread under them was not locked; the group is rolled back and run again, which locks it in order.
- `NoteCatalogWrite()`: The repository bumped the catalog version inside the transaction, before commit, so a resolution read in between can have cached the old state under the new version. Bump again now that the pause or resume is visible, and clear the pricing caches, as the catalog admin service does after its commits.
- `in.Invalidate()`: Cleared after each committed group that wrote, not once at the end of the sync: a later group's error then cannot leave a committed cost (or pause, or resume) behind stale caches.

### `keyModelsAttempts`

keyModelsAttempts bounds how often a sync group is run again after a model started serving one of its keys while it took its locks (ErrKeyModelsChanged).

### `InboxSync.resumeKeepsPriced`

resumeKeepsPriced is the resume decision: the legacy rule (resumeKeepsRoutedBillable) until PRICE_SOURCE=offerings; then a resume that makes pm routable needs pm priced from its own versions (OfferingProblems, the boot preflight's rule), and provider_models.pricing is not read.

### `InboxSync.pauseKeepsPriced`

pauseKeepsPriced is the pause decision: the legacy rule (pauseKeepsRoutedBillable) until PRICE_SOURCE=offerings; then a pause must leave the key another offering to route to and, when the key had an offering priced from its versions, another priced one: inference routes only to those (pricesource.Candidate, D-6a1), so an unpriced sibling is no replacement. The key's candidates' versions are read in one statement in the sync's transaction.

### `pauseKeepsRoutedBillable`

pauseKeepsRoutedBillable reports whether sync may pause pm for missed syncs: pm serves nothing (not eligible: inactive, paused or on an inactive provider; or not a routing candidate, its model being a draft or retired), or the offering legacy routing would select for its model key without it exists and is billable. Routing selects among the key's whole inference candidate set (KeyRouting.Routed): the eligible rows of every listed model serving the key and of none, not only pm's model's, since legacy sync can attach one key to several models. Inference resolves a request by model key and admission refuses a request on the selected offering when its price misses a unit the request needs, without trying a sibling, so a billable sibling that routing does not select is no replacement.

Billable is judged at the price admission charges (AdmissionBillable): the offering's own legacy price, else the model-wide rate of its key over every active row serving the key, whatever its provider's state, its paused state or its model (KeyRouting.RateRows). Pausing or resuming changes no row's active flag, so the rate is the same before and after.

### `resumeKeepsRoutedBillable`

resumeKeepsRoutedBillable reports whether sync may resume pm, paused for missed syncs and listed again: the offering routing selects for its model key among the key's whole candidate set once pm serves again is billable, or the key had no billable selected offering before, so the resume breaks nothing that worked. Both are judged at the price admission charges, as for pauseKeepsRoutedBillable.

### `sightingQuery`

sightingQuery names the offerings of items, as read under the lock (byID), for ListSightings, with exactly the inputs sightedAfter's presence rule (offeringListed) compares: an offering's trimmed stored upstream id as an upstream id; for one with no stored id, its model key both as an upstream id and as a suggested key. Rows mapped to its id are read too, though only that evidence counts. An item whose offering is gone is left out; the loop skips it too.

### `sightedAfter`

sightedAfter reports whether a discovered row seen after since shows the offering listed, by the one presence rule (offeringListed): its stored upstream id exactly, whatever offering the row is mapped to, or, for an offering with no stored upstream id, its model key (the row's upstream id or suggested key). A newer same-key row of another upstream id, or a row still mapped to it under an old upstream id, is not a sighting.

### `staleSighting`

staleSighting reports whether this sync's listing of pm, at now, is older than what a newer sync already applied: a sighting after now, a missed sync whose listing started after now (LastMissListedAt, stamped when the miss was applied, the first one included), or a pause for missed syncs stamped after now. Such a listing must neither reset the miss count nor resume the offering.

### `syncedCostDiffers`

syncedCostDiffers reports whether reported differs, by the canonical price hash, from the offering's open synced cost (or there is none).

## discovery.go

### `DiscoveredModel`

DiscoveredModel is one upstream model a provider's sync listed. It is never routable: an administrator maps it to an offering or ignores it.

### `DiscoveredModel.Raw`

Raw is the upstream's own description of the model, capped at MaxDiscoveredRawBytes (see CapDiscoveredRaw).

### `DiscoveredModel.SuggestedModelPublicID`

SuggestedModelPublicID is NormalizeModelKey of the upstream id: a suggestion for the admin, never a mapping.

### `DiscoveredModel.ProviderModelID`

ProviderModelID is the offering the row is mapped to, once mapped.

### `DiscoveredModel.AcknowledgedCostVersionID`

AcknowledgedCostVersionID is the synced cost version an admin last decided on, so the same price change is not shown again.

### `InboxView`

InboxView is one of the three Discovery inbox queries.

### `InboxViewNew`

InboxViewNew lists rows that are neither mapped nor ignored.

### `InboxViewPriceChanged`

InboxViewPriceChanged lists mapped rows whose newest synced cost version differs from the cost in effect and is not yet acknowledged.

### `InboxViewGone`

InboxViewGone lists mapped rows whose offering missed two or more full syncs in a row.

### `InboxView.Valid`

Valid reports whether v is one of the three views.

### `GoneAfterMissedSyncs`

GoneAfterMissedSyncs is the missed_syncs count at which a mapped row shows in InboxViewGone.

### `InboxRow`

InboxRow is a discovered row with what the inbox shows next to it. The offering and cost fields are set only for a mapped row.

### `InboxRow.MissedSyncs`

MissedSyncs and PausedAt are the mapped offering's.

### `InboxRow.EffectiveCost`

EffectiveCost is the cost in effect for the mapped offering; nil when it has none.

### `InboxRow.NewestSyncedCost`

NewestSyncedCost is the newest synced cost version of the mapped offering; nil when sync never reported one.

### `DiscoveryRepository`

DiscoveryRepository stores discovered upstream models.

### `DiscoveryRepository.Upsert`

Upsert inserts new rows and, for existing (provider, upstream id) rows, refreshes raw, reported price and limits, the suggestion and last_seen_at. It never changes first_seen_at or an admin's mapping, ignore or acknowledgement. An oversized or invalid raw payload is replaced (CapDiscoveredRaw); it never fails the batch.

### `DiscoveryRepository.ListSightings`

ListSightings returns the provider's rows that are evidence a sync saw one of the offerings q names: a row mapped to one of q.OfferingIDs, a row with one of q.UpstreamIDs, or a row suggesting one of q.ModelKeys. Only ProviderModelID, UpstreamModelID, SuggestedModelPublicID and LastSeenAt are read.

### `DiscoveryRepository.FindByID`

FindByID returns one row; a missing row is a not-found error.

### `DiscoveryRepository.ListView`

ListView returns one inbox view, for one provider or (nil) all.

### `DiscoveryRepository.SetMapped`

SetMapped maps the row only while it is unmapped (an ignored row may be mapped), and reports whether it did, so two concurrent maps of one row never both win. A missing row is a not-found error.

### `DiscoveryRepository.MapIfOpen`

MapIfOpen maps the row only while it is neither mapped nor ignored, and reports whether it did, so sync never overwrites an admin's map or ignore made after it read the row.

### `DiscoveryRepository.UnmapOffering`

UnmapOffering clears the mapping of every row mapped to the offering, so a row for an upstream id the offering no longer forwards shows as new or gone rather than as the offering.

### `DiscoveryRepository.SetIgnored`

SetIgnored marks the row ignored with one conditional UPDATE (WHERE ignored_at IS NULL). It reports false, with no error, when the row was already ignored: the first ignore's timestamp is kept. A missing row is a not-found error.

### `SightingQuery`

SightingQuery names the offerings whose sightings a sync rechecks under a model's lock (DiscoveryRepository.ListSightings): their ids, upstream ids and model keys.

### `SightingQuery.Empty`

Empty reports whether q names no offering.

### `MaxDiscoveredRawBytes`

MaxDiscoveredRawBytes is the largest raw payload a discovered row keeps, measured as PostgreSQL stores jsonb before compression.

### `CapDiscoveredRaw`

CapDiscoveredRaw returns the payload to store for a raw upstream description, given the size PostgreSQL measures for it (storedSize; pass len(raw) when unknown). An empty payload becomes {}. An invalid or oversized one becomes {"invalid_json": true, "bytes": N} or {"truncated": true, "bytes": N}, where N is the original length, and is logged once.

## discovery_build.go

### `chatModelOf`

chatModelOf turns a discovered row back into the upstream listing entry it was stored from, so the attribute extraction sync uses applies to it. An unreadable payload (or a size/validity marker) leaves only the id.

### `OfferingFromDiscovered`

OfferingFromDiscovered builds the offering an administrator maps a discovered row to. The attributes come from the row's raw payload, as sync builds them. The offering is keyed by the model's public id, sends the upstream id upstream, takes its limits from what the provider reported, and starts unpriced: the caller writes the mirrored sell price. The listing text it copies is bounded to its columns (boundListingText), for sync's exact match and an administrator's map alike, so a long or malformed listing entry cannot fail the write. PublicID, Active and the route position are the caller's.

### `CatalogFromDiscovered`

CatalogFromDiscovered prefills a new model's attributes from a discovered row, as sync builds a catalog from the same listing entry. The text it copies is bounded to model_catalogs' columns (boundCatalogText), so a long or malformed listing entry cannot fail the draft's insert. The public id, lifecycle and active flag are the caller's; a display name left empty is the caller's to derive (CreateModel uses the public id).

### `maxCatalogDisplayNameLen`

Column limits of model_catalogs for the free text a draft copies from a listing entry, in characters (varchar).

### `boundCatalogText`

boundCatalogText makes the text a model built from a listing entry copies storable in model_catalogs: the display name (varchar(255)) and family (varchar(128)) cut on a rune boundary (storableText), the text columns (notes, description) cleaned of what PostgreSQL rejects, and the jsonb columns dropped when they hold a NUL (jsonbStorable). A display name that is empty once cleaned is left empty, for the caller to derive its text (CreateModel uses the public id).

## endpoint.go

### `Endpoint`

Endpoint represents a single backend URL for a provider.

### `Endpoint.Weight`

Weight is reserved for future weighted round-robin routing. Currently ignored by routers; all endpoints are treated equally.

### `Endpoint.Healthy`

Healthy indicates endpoint availability. Read-only: set by health checker only.

### `Endpoint.Priority`

Priority is reserved for future priority-based routing (lower = higher priority). Currently ignored by routers.

### `EndpointList`

EndpointList manages multiple endpoints for a provider.

### `ParseEndpoints`

ParseEndpoints builds an EndpointList from the provided string. Supported formats:

- Comma-separated URLs: "http://a:8101/v1, http://b:8101/v1"
- JSON array: [{"url":"http://a:8101/v1"},{"url":"http://b:8101/v1"}]

### `normalizeAndValidateURL`

normalizeAndValidateURL trims, validates, and normalizes a URL. Requires http/https scheme and a host; removes trailing slash.

### `EndpointList.GetHealthy`

GetHealthy returns only healthy endpoints.

### `EndpointList.URLs`

URLs returns the URL strings from the list.

## jev.go

### `JevDefaultBaseURL`

Jev (TypeSafe, https://docs.typesafe.ai) is a "System One" model: it does not generate text. One POST /systemone takes a state plus a map of typed questions (noul, choice, score) and answers each with a probability, a choice or a score. Tokevo forwards that dialect byte-for-byte on POST /v1/systemone (handlers/inference/systemone) to a provider of kind ProviderJev.

What differs from an OpenAI-compatible upstream, and is handled here:

- GET /models answers {"models":[{name, description, release_date}]} — see chat.ModelsResponse for the decoder — and lists only aliases.
- The list carries no pricing or limits. The published list price and the documented context budget are applied as defaults when absent, so a synced Jev model does not land unpriced (the AUTHORITY billing gate refuses to boot on an unpriced servable model).

JevDefaultBaseURL is the API root, with the /v1 suffix the router expects.

### `JevSystemOnePath`

JevSystemOnePath is the dialect suffix appended to the selected endpoint.

### `jevInputMicroUSDPer1K`

jevInputMicroUSDPer1K is the published input price: $42 per billion tokens = $0.042 per million = 42 micro-USD per 1K tokens (docs.typesafe.ai/models, "Current models"). Output tokens are free.

### `jevContextLength`

jevContextLength is the documented per-request budget of 64k tokens covering the state plus every question.

### `JevDefaultPricing`

JevDefaultPricing is the list price applied to a Jev model whose upstream row carries none. Both token classes are declared so the row reads as priced and the free output class is an explicit zero rather than a missing line.

### `ApplyProviderKindDefaults`

ApplyProviderKindDefaults fills in what a provider kind's model listing is known not to carry. It is applied before a sync or preview reads the rows; anything the upstream did state is left alone.

### `applyJevModelDefaults`

- `if _, ok := raw["architecture"]; !ok {`: The catalog reads modalities from architecture; declare text so the image/audio/video capability flags stay false for the right reason.
- `if _, ok := raw["supported_parameters"]; !ok {`: Jev has no sampling parameters at all; an explicit empty list keeps the catalog from advertising temperature/top_p it would not honour.

## key_routing.go

### `KeyRouting`

KeyRouting is what legacy routing reads to select an offering for a request on a model key, and what admission then prices that request at: every row serving each key, whatever its model (Rows), whether each of their models is listed (Listed) and whether their providers are active (Active). It is the one definition of a key's inference candidate set the catalog admin guard, the go-live checklist and inbox sync's automatic pause and resume all judge routing by.

Legacy sync can attach one normalized upstream key to several models when providers report different canonical slugs, and inference resolves a request on the key across all of them (FindActiveByModelKey), so a check that reads one model's offerings alone can miss the offering inference actually selects.

### `KeyRouting.Rows`

Rows are, per model key, every row serving it, whatever its model, in id order (ReadKeyRouting sorts them): the rows FindByModelKey returns, in any order, which admission takes the model-wide rate of the key from (ModelKeyRate).

### `KeyRouting.Active`

Active is keyed by provider id; a provider missing or false makes its rows ineligible.

### `KeyRouting.Listed`

Listed holds the ids of the models among Rows' that are listed (ModelCatalog.Listed): a draft or retired model's rows are not served.

### `RoutingCandidates`

RoutingCandidates are the rows of one key inference can route a request to, provider state aside: the rows FindActiveByModelKey keeps through its catalog check, those whose model is listed or which have no model at all. RoutedOffering then drops the paused, inactive and inactive-provider ones.

### `KeyRouting.Candidates`

Candidates are key's routing candidates (RoutingCandidates).

### `KeyRouting.Candidate`

Candidate reports whether pm is one of its key's routing candidates.

### `KeyRouting.Routed`

Routed is the offering routing selects for key among its candidates (RoutedOffering), leaving out the offering except (0 for none).

### `KeyRouting.RateRows`

RateRows are the rows of key admission takes its model-wide rate from (ModelKeyRate, AdmissionBillable): every row serving it, the row deactivated (0 for none) left out, as after deactivating it.

### `KeyRouting.Adopt`

Adopt makes each row of rows stand for the row with its id in Rows, so a change the caller then makes to one of them (a pause, a resume) is what a later decision on the same snapshot sees.

### `ProviderActiveReader`

ProviderActiveReader reads whether providers are active, locking their rows FOR SHARE for the caller's transaction.

### `ReadKeyRouting`

ReadKeyRouting reads the KeyRouting of keys. Called under the locks of every model serving the keys (LockKeyModels), it reads the providers of every row serving them FOR SHARE, in provider-id order, so a provider disable committed before the read is seen and one after it waits for the transaction; a provider update takes no model lock, so the two cannot deadlock. providers nil reads every provider as inactive.

- `return rt, nil`: An empty ModelPublicIDs filter reads every row.

### `ErrKeyModelsChanged`

ErrKeyModelsChanged reports that a model started serving one of the keys between the read that chose which model locks to take and the reread under them: that model's lock was not taken, and taking it now would be out of order. The caller retries or refuses.

### `ModelsServingKeys`

ModelsServingKeys is the ids, ascending, of the models with a row serving one of keys.

### `LockKeyModels`

LockKeyModels locks (SELECT ... FOR UPDATE) the row of model self (0 for none) and of every model serving returns, in ascending model id order, until the transaction ends. It is the one lock order of every write that reads a key's routing: the catalog admin service's writes and inbox sync's model groups take all their model locks this way before any other lock (an offering row, a provider row), so two of them sharing a key wait for each other instead of deadlocking.

serving is read before the locks and again under them: under READ COMMITTED, which this relies on (the reread is a new statement and sees what committed while it waited), a model that started serving one of the keys meanwhile is a lock this transaction did not take, and ErrKeyModelsChanged is returned rather than taking it out of order. A model deleted meanwhile has no row to lock and serves nothing, so it is skipped; self must exist.

## manual_models.go

### `maxManualModelIDs`

maxManualModelIDs bounds how many ids one provider can name by hand.

### `ManualModelIDs`

ManualModelIDs is the provider's MetadataKeyManualModelIDs value as a list without blanks or repeats.

### `WithManualModels`

WithManualModels adds the ids missing from the provider's own list.

## model_alias.go

### `ModelAlias`

ModelAlias is a second, client-visible name for one catalog model.

ModelPublicID stays the model's identity everywhere that matters — the sync key, pricing, usage rows, rollups, limits and access policies. The alias is a presentation-layer rename: /v1/models lists the alias in place of the original id, and a request naming either spelling resolves to the same provider_models rows. One alias per model, one model per alias.

The first use is Claude Code's `[1m]` window marker: Claude Code sizes its context window from the model id string alone, so a listing that shows `anthropic/claude-opus-5-5[1m]` is what makes a mid-session /model pick keep the 1M window. Sync can never produce that spelling (NormalizeModelKey drops the brackets), which is why it lives in its own table that sync never touches.

### `ModelAlias.Shadowed`

Shadowed is computed by List, never stored: a synced model now carries the alias as its own id, so exact-first resolution sends the alias to that model and /v1/models lists the target under its id instead.

### `ModelAliasRepository`

ModelAliasRepository is the persistence port for ModelAlias. Lookups by alias are on the stored (already normalised) alias; callers pass NormalizeAliasKey(requested).

### `modelExistence`

modelExistence is what the alias service asks about provider models: does a public id name a synced model (Count, on Set), and which of these ids do any rows carry (FindByFilter, for shadowing). ProviderModelRepository satisfies it; tests hand in something smaller.

### `MaxModelAliasLength`

MaxModelAliasLength bounds the stored alias; the column is varchar(160).

### `VirtualAutoModelID`

VirtualAutoModelID is `tokevo/auto`, the auto-routing virtual model (modelrouter.VirtualModelID is defined as this). No alias may take it: the router answers that id before any alias is consulted, and /v1/models appends its own row for it, so such an alias would be dead while a routing policy is enabled, live when it is not, and a second row of the same id in the listing.

### `aliasPattern`

aliasPattern is deliberately wider than slug(): a lowercase model-id shape plus one optional bracketed suffix such as `[1m]`, which is the whole point.

### `NormalizeAliasKey`

NormalizeAliasKey is the matching form of an alias or a requested model string: trimmed and lowercased. The stored alias is already in this form, so `Claude-Opus-5-5[1M]` on the wire finds `claude-opus-5-5[1m]`.

### `ValidateAlias`

ValidateAlias checks the normalised alias shape. It is pure so the admin request validation and the service agree by construction.

### `ModelAliasService`

ModelAliasService owns alias validation, storage and resolution.

### `ModelAliasService.warnedShadowed`

warnedShadowed holds the "model -> alias" pairs already logged as shadowed. AliasesByModel runs on every GET /v1/models, which clients poll; the admin list's `shadowed` flag carries the state after the one warning.

### `ModelAliasService.virtual`

virtual is set by NewVirtualModelService: an alias may not take a virtual model's id (ADR-0005 VM-1). Nil in tests that need no check.

### `newModelAliasServiceWith`

newModelAliasServiceWith is the test seam: any modelExistence will do.

### `ModelAliasService.Set`

Set publishes `alias` for `modelPublicID`, replacing any alias the model already had. The target must be a synced model; the alias must not be a model id of its own (a real id always wins resolution, so such an alias would be dead) and must not already belong to another model.

- `clashCount, err := s.models.Count(ctx, ProviderModelFilter{ModelPublicID: &key})`: Model ids are stored in NormalizeModelKey form (lowercase), so an exact match on the key is the collision check.

### `ModelAliasService.Clear`

Clear removes the alias of `modelPublicID`. Clearing a model that has no alias is a NotFound error so the admin sees the no-op.

### `ModelAliasService.Get`

Get returns the alias record for a model, or a NotFound error.

### `ModelAliasService.List`

List returns every alias, ordered by model id, each marked Shadowed when a synced model has since taken the alias as its id. Set refuses that case up front; a later provider sync is the only way in, and the admin list is where it surfaces.

### `ModelAliasService.AliasesByModel`

AliasesByModel is the listing's view: model_public_id -> alias, without shadowed aliases. Resolution stops at ANY exact-id row (inactive ones too, for API-key callers, and rows under a disabled provider, which are filtered out afterwards with no alias fallback), so an alias some row carries as its id would be served as the wrong model or 404. Leaving it out lists the target under its own id instead.

### `ModelAliasService.shadowed`

shadowed reports which aliases a provider_models row carries as its own model_public_id, active or not, whatever its provider's state: the same rows resolution's exact-id step matches. One query for every alias. Both sides are stored normalised (lowercase), so the IN match is exact.

### `ModelAliasService.Resolve`

Resolve maps a requested model string onto the model id behind it when the string is an alias. It returns ("", false, nil) when it is not one; callers try the exact id FIRST and only ask here on a miss, so a real id always beats an alias of the same spelling.

## model_catalog.go

### `Lifecycle`

Lifecycle is a model's publication state. Only a live model is served and listed. Request paths read ModelCatalog.Active, which SetLifecycle keeps equal to Lifecycle == LifecycleLive.

### `Lifecycle.Valid`

Valid reports whether l is one of the three lifecycle states.

### `CanTransition`

CanTransition reports whether a model may move from one lifecycle state to another: draft to live, live to retired, and retired back to live. Nothing returns to draft, because a model's public id is fixed once it leaves draft.

### `ModelCatalog.OrganizationID`

- `` OrganizationID      uint                `json:"organization_id"` ``: owning org; enforced for tenant isolation

### `ModelCatalog.SupportsImages`

Capabilities (moved from provider_model)

### `ModelCatalog.SupportsInstruct`

- `` SupportsInstruct   bool   `json:"supports_instruct"` ``: Model can use an instruct backup (shows backup dropdown in admin)

### `ModelCatalog.SupportsBrowser`

- `` SupportsBrowser    bool   `json:"supports_browser"` ``: Model supports browser/web browsing functionality

### `ModelCatalog.Lifecycle`

Lifecycle is never written by Update; SetLifecycle changes it. Create writes it when set (legacy sync creates live models), and otherwise takes the column default, draft.

### `ModelCatalog.Listed`

Listed reports whether inference and the /v1/models listing serve the model's offerings: the catalog row exists and is active (a NULL active flag counts as active). SetLifecycle writes active together with the lifecycle, active exactly when live, so a draft or retired model is never listed.

### `ModelCatalogColumnDisplayName`

The columns the old model-catalog PATCH may still write. Active and lifecycle belong to the Models area.

### `ModelCatalogEditableColumns`

ModelCatalogEditableColumns lists every column UpdateEditableColumns accepts.

### `ModelCatalogRepository.Update`

Update writes the catalog's fields but never active, lifecycle or public_id, so a stale struct (legacy sync's refresh) cannot undo a SetLifecycle or a SetPublicID.

### `ModelCatalogRepository.SetPublicID`

SetPublicID writes the model's public id alone: a draft's rename, under the model's row lock. It is the only writer of the column after Create.

### `ModelCatalogRepository.UpdateEditableColumns`

UpdateEditableColumns writes only the named columns of the model, taking their values from catalog; every name must be one of ModelCatalogEditableColumns. Active and lifecycle are never written here, so a stale struct cannot undo a SetLifecycle.

### `ModelCatalogRepository.FindByIDs`

Batch methods for optimization

### `ModelCatalogRepository.SetLifecycle`

SetLifecycle writes lifecycle and active = (l == LifecycleLive) in one statement. It does not check CanTransition; the caller does.

### `ModelCatalogRepository.LockForUpdate`

LockForUpdate locks the model row (SELECT ... FOR UPDATE) for the rest of the caller's transaction, so admin writes to one model and its offerings run one at a time. It fails outside a transaction and reports a missing model as not found.

## model_catalog_service.go

### `ModelCatalogService.UpsertCatalog`

- `if !platformerrors.IsErrorType(err, platformerrors.ErrorTypeNotFound) {`: NotFound is expected for new catalogs - only treat other errors as fatal
- `existing = nil`: Not found - proceed to create new catalog
- `if existing.Status == ModelCatalogStatusUpdated {`: Only skip update if manually edited (status = "updated")
- `if err := s.modelCatalogRepo.Update(ctx, catalog); err != nil {`: Update if status is "init" or "filled"

### `ModelCatalogService.BatchUpsertCatalogs`

BatchUpsertCatalogs performs batch upsertion of model catalogs with pre-fetched existing catalogs. This eliminates N+1 queries by fetching all existing catalogs at once. Returns a map of publicID -> (catalog, wasCreated, error)

- `publicIDs := make([]string, 0, len(models))`: Step 1: Build public IDs for all models
- `continue`: Skip models with invalid IDs
- `existingCatalogs, err := s.FindByPublicIDs(ctx, publicIDs)`: Step 2: Batch fetch existing catalogs (eliminates N+1 queries)
- `now := time.Now().UTC()`: Step 3: Process each model
- `if existing.Status == ModelCatalogStatusUpdated {`: Skip update if manually edited (status = "updated")
- `if err := s.modelCatalogRepo.Update(ctx, catalog); err != nil {`: Update if status is "init" or "filled"

### `markSyncCreatedLive`

markSyncCreatedLive gives a model legacy sync creates the lifecycle that matches what it is: active, so served, so live. A model created inactive stays a draft. Only legacy sync creates models; inbox-mode sync never does.

### `carryOverCatalog`

carryOverCatalog keeps what a sync's rebuild of an existing catalog row must not take from it: its identity, whether an operator disabled it, and a context window the upstream does not report. A provider whose /v1/models lists ids only (Model Router's carries no limits) would otherwise clear the window on every sync, and clients that read it here first fall back to a guess.

- `built.Active = existing.Active`: don't override manually disabled catalogs

### `ModelCatalogService.UpdateEditableColumns`

UpdateEditableColumns writes only the named columns of the model, each one of ModelCatalogEditableColumns.

### `buildModelCatalogFromModel`

- `caps := capabilityFlags(model.Raw)`: Upstream capability hints, e.g. {"vision":true,"function_calling":true}. Read once and reused for the tool/vision/reasoning flags below.
- `inputModalities := extractStringSliceFromMap(model.Raw, "architecture", "input_modalities")`: Extract capabilities (moved from provider_model)

### `capabilityFlags`

capabilityFlags reads the optional `capabilities` object from a provider's /v1/models entry, e.g. {"vision": true, "function_calling": true}.

This is not part of the OpenAI /v1/models schema, but OpenAI-compatible servers (the Tokevo LLM proxy among them) use it to advertise what a model can do. Without it the only capability signals available are OpenRouter-style `architecture.input_modalities` and `supported_parameters`, which such servers do not emit — so every synced model looked capability-less.

A missing or malformed object yields an empty map, so callers can OR against it unconditionally.

### `resolveToolSupport`

resolveToolSupport decides the tool-support flag for a synced catalog row.

Explicit operator intent wins: when the provider row carries the `tool_support` metadata key we honour it verbatim, in either direction, so an operator can still switch tools off for a provider whose upstream advertises them. Only when the key is absent do we fall back to the upstream `capabilities` hint, instead of silently recording the model as tool-less.

## model_llmkey.go

### `NormalizeModelKey`

NormalizeModelKey returns a canonical "\<vendor>/\<model>" key. It tries to infer the underlying vendor from the raw name and provider kind.

Examples:

```text
NormalizeModelKey(ProviderOpenRouter, "anthropic/claude-3.5-sonnet") => "anthropic/claude-3.5-sonnet"
NormalizeModelKey(ProviderAWSBedrock, "anthropic.claude-3-5-sonnet-20240620-v1:0") => "anthropic/claude-3-5-sonnet-20240620-v1"
NormalizeModelKey(ProviderOllama, "llama3:8b-instruct") => "meta/llama3-8b-instruct"
NormalizeModelKey(ProviderVercelAI, "openai:gpt-4o-mini") => "openai/gpt-4o-mini"
NormalizeModelKey(ProviderGoogle, "models/gemini-1.5-flash-001") => "google/gemini-1.5-flash-001"
NormalizeModelKey(ProviderGroq, "mixtral-8x7b-32768") => "mistral/mixtral-8x7b-32768"
```

Additional test cases:

```text
# Aggregator with unknown owner - falls back to provider vendor
NormalizeModelKey(ProviderJan, "aibrix/jan-v1-4b") => "jan/jan-v1-4b"
NormalizeModelKey(ProviderJan, "jan-v1-4b") => "jan/jan-v1-4b"
```

```text
# Aggregator with known vendor - preserves vendor
NormalizeModelKey(ProviderOpenRouter, "meta-llama/Llama-3-8B-Instruct") => "meta/llama-3-8b-instruct"
NormalizeModelKey(ProviderReplicate, "anthropic/claude-3.5-sonnet") => "anthropic/claude-3.5-sonnet"
```

```text
# Version handling
NormalizeModelKey(ProviderReplicate, "owner/model:v1.0") => "vendor/model-v1.0"
```

```text
# Family inference
NormalizeModelKey(ProviderGroq, "llama-3.1-70b-versatile") => "meta/llama-3.1-70b-versatile"
NormalizeModelKey(ProviderCustom, "mixtral-8x7b") => "mistral/mixtral-8x7b"
```

```text
# Special prefixes
NormalizeModelKey(ProviderGoogle, "models/gemini-pro") => "google/gemini-pro"
NormalizeModelKey(ProviderAWSBedrock, "meta.llama3-70b-instruct-v1:0") => "meta/llama3-70b-instruct-v1"
```

```text
# Colon-separated vendor:model pattern
NormalizeModelKey(ProviderVercelAI, "anthropic:claude-3-opus") => "anthropic/claude-3-opus"
NormalizeModelKey(ProviderOllama, "qwen2:7b") => "qwen/qwen2-7b"
```

1. Try cross-provider patterns first (highest priority)

- `if v, m, ok := splitPair(raw, ":"); ok && likelyVendor(v) {`: Pattern: "vendor:model" where vendor is a known vendor
- `if pk == ProviderGoogle && strings.HasPrefix(strings.ToLower(raw), "models/") {`: Pattern: Google's "models/model-name" format
- `if pk == ProviderAWSBedrock {`: Pattern: AWS Bedrock "vendor.model-name:version" format
- `fallbackVendor := ""`: Pattern: "owner/model[:version]" - common for aggregators and repos For aggregators, use provider as fallback vendor for unknown owners
- `}`: values not listed above need no handling here
- `if pk == ProviderOllama && strings.Contains(raw, ":") {`: Pattern: Ollama "family:tag" format
- `return normalizeByProvider(pk, raw)`: 2. Provider-specific defaults (no owner prefix detected)

### `normalizeBedrockModel`

normalizeBedrockModel handles AWS Bedrock's "vendor.model:version" format.

- `return inferFromFamily(raw)`: fallback: infer from family

### `normalizeOllamaModel`

normalizeOllamaModel handles Ollama's "family:tag" format.

### `normalizeByProvider`

normalizeByProvider applies provider-specific normalization rules.

- `return inferFromFamily(raw)`: Groq hosts many families; infer vendor by family prefix
- `r := strings.ToLower(raw)`: Prefer perplexity for their own models (pplx/sonar)
- `return joinKM(getProviderVendorName(pk), slug(raw))`: Aggregators: use provider name as vendor for bare model names
- `return joinKM("jev", slug(raw))`: TypeSafe serves only its own models (jev-latest, jev-preview, jev-1.13.0); the canonical key is jev/\<model>.
- `return inferFromFamily(raw)`: Custom providers: best effort family inference

### `unknownVendor`

unknownVendor is the sentinel vendorFromFamilyPrefix returns when a model's family matches no known vendor.

### `knownVendors`

knownVendors is the single source of truth for all recognized AI model vendors. This prevents duplication and makes it easier to add new vendors.

### `bareFamilyVendors`

bareFamilyVendors name the vendor of a BARE model id by its family, for vendors whose own ids carry no namespace ("deepseek-flash"). They apply only in inferFromFamily: an owner-qualified id ("minimaxai/minimax-m3") keeps the owner it was listed under, so existing catalog ids never move.

### `dottedVendors`

dottedVendors are the vendor prefixes of the "vendor.model" ids Bedrock (and gateways in front of it) list. An explicit list, because a family token with a version dot ("qwen2.5-7b") must never be split as one.

### `parseOwnerModelPair`

parseOwnerModelPair extracts and normalizes owner/model from "owner/model[:version]" format. Returns empty strings if the format doesn't match or if the owner contains spaces. If vendor is unrecognized and fallbackVendor is provided, uses fallback instead.

- `if n, ver, has := splitPair(name, ":"); has && n != "" {`: Handle version tags: "name:version" -> "name-version"
- `if vendor == ownerSlug && !isKnownVendor(vendor) && fallbackVendor != "" {`: If vendor is unrecognized, use fallback

### `slug`

- `return output`: collapse "meta-llama" common HF owner; keep dots/colons until we normalize them out above

### `likelyVendor`

likelyVendor checks if a string is likely a vendor name that appears as a prefix. This is a subset of known vendors commonly used in "vendor:model" patterns.

- `switch v {`: Common vendors that appear as prefixes in aggregator APIs

### `isKnownVendor`

isKnownVendor checks if a string matches any recognized AI model vendor.

### `vendorFromFamilyPrefix`

Maps family hints to real vendors (e.g., "llama3" -> "meta")

### `remapVendorFromFamily`

If owner looks like a family (meta-llama) prefer the brand vendor; else use owner.

- `v := vendorFromFamilyPrefix(model)`: Try infer from model family prefix

### `bedrockRegionPrefixes`

bedrockRegionPrefixes are the cross-region inference-profile prefixes Bedrock puts before "vendor.model" ("us.anthropic.claude-…").

### `dottedVendorModel`

dottedVendorModel reads a "vendor.model" id, the shape Bedrock and gateways in front of it list ("minimax.minimax-m2.5", "anthropic.claude-sonnet-5", "us.anthropic.claude-…:0"), when the part before the first dot is a known vendor. A trailing ":version" is dropped, as normalizeBedrockModel does. Ids whose first dot is part of a version ("gpt-6.2-sol", "qwen2.5-7b") never match: their prefix is no vendor.

### `inferFromFamily`

As a last resort, infer vendor from recognizable family in a bare model name.

- `if base, tag, ok := splitPair(r, ":"); ok {`: Handle name:tag patterns (ollama-like)
- `family := model`: Try to extract first token as family base
- `if !strings.Contains(model, "claude") &&`: OpenAI by family, not by substring: "o1" inside another vendor's id ("deepseek-coder-o1x") is not an OpenAI model, and a Claude id that mentions gpt stays Anthropic's.
- `if vendor == "" || vendor == unknownVendor {`: No vendor could be inferred. Return the bare model id rather than inventing an "unknown/" namespace.

  model_public_id is the client-visible id: it is what /v1/models lists and what a caller must send back in `model`. Prefixing an unrecognized self-hosted model with "unknown/" makes it unaddressable by the only name its upstream advertises — a request for "tokevo-1-preview" would 404 while the catalogue advertised "unknown/tokevo-1-preview". Bare ids are already valid here (the schema seeds tokevo-1-preview with no vendor prefix), so this keeps the id the upstream actually serves.

  Only this path changes. Ids that already carry an owner ("minimaxai/ minimax-m3") go through parseOwnerModelPair, and recognized families still get their brand vendor.

## model_utils.go

### `extractDefaultParameters`

we can reuse these utility functions in both model_catalog and provider_model

### `catalogPublicID`

catalogPublicID builds a public ID for a model catalog

### `detectEmbeddingSupport`

detectEmbeddingSupport checks multiple sources to determine if model supports embeddings

- `outputModalities := extractStringSliceFromMap(raw, "architecture", "output_modalities")`: Check architecture output modalities
- `if modelType, ok := getString(raw, "type"); ok {`: Check model type/category in raw metadata

### `extractFamily`

extractFamily attempts to identify model family from model ID

- `families := []struct {`: Ordered: a more specific family comes before one whose pattern it contains.
- `if idx := strings.Index(modelID, "/"); idx > 0 {`: Fallback to delimiter-based extraction

## native_models.go

### `NativeModelsConfig`

NativeModelsConfig is platform-admin provider configuration. OrganizationID selects the shared discovery pool only; inference still uses the caller's org.

### `NativePriceDocument`

NativePriceDocument is an operator-approved, exact-decimal price feed. Discovery is not a price source. Missing fields never imply free usage.

### `NativePrice.pricing`

- `micro := value.Mul(decimal.NewFromInt(1000))`: USD per million -> micro-USD per thousand, without rounding.

### `PricedNativeModels`

PricedNativeModels intersects the complete upstream inventory and verified pricing by exact ID. No family guessing, alias rewriting or Haiku fallback.

### `ProviderService.syncNativeModels`

Native sync is additive and refreshes prices of active exact-ID routes (in legacy sync mode; inbox mode records the inventory instead). It never re-enables an operator-disabled row, changes an alias, or removes routes because a discovery credential/price feed has a smaller inventory.

- `return s.syncToInbox(ctx, p, listedAt, models, selected, false)`: The verified price feed becomes each row's reported price and, for a mapped row, a synced cost; nothing is published. Absence counts no missed syncs: the list is the inventory narrowed by the price feed, and a model dropped from the feed is still upstream.
- `pm, err := s.providerModelService.UpsertProviderModelWithOptions(ctx, p, catalogs[catalogPublicID(p.Kind, m...`: Upsert preserves Active on existing rows, including manual disables.

## offering_price.go

### `CostSource`

CostSource says where an offering's cost version came from.

### `CostSourceLegacy`

CostSourceLegacy is a cost copied from provider_models.pricing, by the backfill or by a sell-price write before costs are edited separately.

### `CostSourceSynced`

CostSourceSynced is the upstream price native sync reported.

### `CostSourceManual`

CostSourceManual is a cost an administrator set.

### `CostSource.Valid`

Valid reports whether s is one of the three cost sources.

### `CostVersion`

CostVersion is one version of what an offering costs to serve. Versions are append-only: at most one is open (SupersededAt nil) per offering and source. The cost in effect is the open manual version if there is one, otherwise the open synced version, otherwise the open legacy version.

### `CostVersion.CreatedBy`

CreatedBy is the administrator's user id; nil means the system.

### `SellPriceVersion`

SellPriceVersion is one version of what customers pay. A nil ProviderModelID is the model's default; a value is that offering's override. At most one version is open per model and offering-or-default.

### `ErrNoOpenVersion`

ErrNoOpenVersion is wrapped by CloseCost and CloseSell when there is no open version to close, so a caller can answer "nothing to close" (409) rather than a server error.

### `ErrPriceVersionConflict`

ErrPriceVersionConflict is wrapped when another writer changed the same key's versions first (an open version it inserted, or a version it closed, that this write's snapshot did not see). Nothing was written; the caller may retry with a fresh read.

### `ErrPriceVersionIsolation`

ErrPriceVersionIsolation is wrapped when an append or close is asked to run in a caller's transaction that is not READ COMMITTED. Nothing was written: an older snapshot could miss a version another writer appended and closed, and commit an overlapping one.

### `OfferingPriceRepository`

OfferingPriceRepository stores cost and sell-price versions. It writes only these two tables; the caller keeps provider_models.pricing in step.

Every append and close runs at READ COMMITTED: a transaction it starts is, and a caller's transaction at another level is refused with ErrPriceVersionIsolation before anything is written. Lock order, the same for every writer of the two tables: the caller's model and offering row locks; then the parent rows the version references (the model, then the offering), FOR KEY SHARE; then the key's advisory lock. A caller never takes a model or offering row lock after an append or close in the same transaction.

### `OfferingPriceRepository.AppendCost`

AppendCost closes the open version with the same offering and source and inserts v, in the caller's transaction (or its own). A zero EffectiveFrom means now. v may not start before any earlier version of the key starts or ends. It wraps ErrPriceVersionConflict when a concurrent writer of the key wins.

### `OfferingPriceRepository.CloseCost`

CloseCost closes the open version for the offering and source. It wraps ErrNoOpenVersion when there is none. by and reason are not stored on the version (it keeps its creator's); they are logged with the close.

### `OfferingPriceRepository.OpenCosts`

OpenCosts returns the open versions per offering id, at most one per source. Offerings with none are absent.

### `OfferingPriceRepository.CostHistory`

CostHistory returns every version for the offering, newest first.

### `OfferingPriceRepository.AppendSell`

AppendSell closes the open version with the same model and offering-or-default and inserts v, in the caller's transaction (or its own). A zero EffectiveFrom means now.

### `OfferingPriceRepository.CloseSell`

CloseSell closes the open version for the model and offering (nil: the default). It wraps ErrNoOpenVersion when there is none.

### `OfferingPriceRepository.OpenSells`

OpenSells returns the open versions per model id: the default and every override. Models with none are absent.

### `OfferingPriceRepository.SellHistory`

SellHistory returns every version for the model, newest first.

## offering_pricing.go

### `OfferingIdentity`

OfferingIdentity is what the per-request price read returns of an offering beside its open sell and cost versions, from the same statement: the fields routing selects by and the forwarder sends. Under PRICE_SOURCE=offerings they replace a cached row's, so a request is forwarded to the upstream id its price was read with, on any core replica. Found is false when the offering is gone; ProviderActive is false when its provider is inactive or gone.

### `OfferingPricing`

OfferingPricing is an offering's price as the offering price source resolved it for one request (domain/catalog/pricesource): the sell price (the offering's override, else the model default), the cost to serve (manual, else synced, else legacy), the version each came from, and the legacy provider_models.pricing the row was read with.

Authoritative is set when PRICE_SOURCE=offerings: the row's Pricing then already holds Sell (empty when the offering has no sell price), and the charge, the hold and provider_cost_usd come from here. Otherwise (PRICE_SOURCE=shadow) it is computed beside the legacy price and only compared with it.

### `OfferingPricing.Legacy`

Legacy is provider_models.pricing as read, before any replacement.

### `OfferingPricing.Holds`

Holds are the candidates the router may pick for the request this row was selected for, this row included, each with its own sell price and its own token limits: the admission hold is the highest ceiling over them, whatever the serving offering charges. Set on the selected row only.

### `OfferingPricing.Route`

Route is, under PRICE_SOURCE=shadow only, the offering offerings would serve the request from, with its own sell price and token limits: shadow's hold comparison is quoted at it (raised over Holds), while Sell and Cost stay this row's own, the offering legacy served, for the usage comparisons. Nil when offerings would serve no priced offering.

### `OfferingPricing.ProducerChanged`

ProducerChanged is, under PRICE_SOURCE=shadow only, set when the request's fresh read found this offering gone, forwarding to another upstream, or bound to another model or key than the cached row the request is served from: Sell and Cost are then not the versions of what produced the usage, so the settle and cost comparisons count unavailable. The hold (Route, Holds) is unaffected.

### `OfferingHold`

OfferingHold is one candidate the admission hold covers: its sell price (SellPriced false when it has none, which the hold cannot rate) and its own token limits, which bound the request's output on it.

### `RouteOrderSelect`

RouteOrderSelect is the routing policy once prices come from offerings: the candidate the admins ordered first (route_position, lowest first, a missing position after every number).

Candidates tied on position, or all without one, keep the legacy winner: LegacySelect over their LEGACY prices (Offering.Legacy on an annotated row, which PRICE_SOURCE=offerings has repriced at its sell price), in id order. The legacy winner of the whole set is among the tied rows whenever it ties on position, and LegacySelect over a subset that contains it picks it again, so a key nobody ordered routes exactly as it did before, and the choice never depends on the offering prices or on the input order. Shadow and offerings run this same function over the same annotated rows, so shadow's route count predicts exactly what offerings would serve.

candidates are a key's eligible rows; positions of rows of different models sharing one key are compared as they are.

### `positionLess`

positionLess orders route positions: a number before none, lower first.

## pricing_hash.go

### `PricingHash`

PricingHash content-addresses a price-line list: the lines are sorted by unit, amount and currency, an empty currency reads as USD, and the result is the first 8 bytes of the SHA-256 of their JSON, in hex. Order and an omitted USD currency therefore never change it; any change of a price does.

It lives here so that sync can compare a reported price with a stored one without importing billingceiling, which imports this package. billingceiling.PricingVersionOf is "pv1-" + PricingHash and must keep that output byte for byte: every billing attempt records it.

- `return "unmarshalable"`: Unreachable: canonicalPriceLines is a slice of plain structs.

### `canonicalPriceLine`

canonicalPriceLine is the hashed form of one price line. Its field order and JSON names are part of the hash; do not change them.

## provider.go

### `ProviderCustom`

- `ProviderCustom      ProviderKind = "custom"`: for any customer-provided API

### `ProviderOCR`

- `ProviderOCR         ProviderKind = "ocr"`: Document OCR providers (Docling-compatible)

### `ProviderJev`

ProviderJev is TypeSafe's Jev "System One" API (https://docs.typesafe.ai). It is not a chat dialect: one POST /systemone evaluates a state against typed questions and answers with probabilities. See jev.go.

### `ProviderCategory`

ProviderCategory distinguishes between LLM and other provider types (e.g., image generation)

### `ProviderCategoryLLM`

- `ProviderCategoryLLM       ProviderCategory = "llm"`: Default: Language model providers

### `ProviderCategoryDocling`

- `ProviderCategoryDocling   ProviderCategory = "docling"`: Legacy OCR category (Docling)

### `ProviderCategoryEmbedding`

- `ProviderCategoryEmbedding ProviderCategory = "embedding"`: Embedding providers (TEI / OpenAI-compatible)

### `Provider.OrganizationID`

- `` OrganizationID  uint              `json:"organization_id"` ``: owning org; enforced for tenant isolation

### `Provider.Category`

- `` Category        ProviderCategory  `json:"category"` ``: "llm" or "ocr" (defaults to "llm")

### `Provider.BaseURL`

- `` BaseURL         string            `json:"base_url"` ``: e.g., https://api.openai.com/v1

### `Provider.Endpoints`

- `` Endpoints       EndpointList      `json:"endpoints,omitempty"` ``: Optional: multiple endpoints for round robin

### `Provider.EncryptedAPIKey`

- `` EncryptedAPIKey string            `json:"-"` ``: encrypted at rest, decrypted in memory when needed

### `Provider.APIKeyHint`

- `` APIKeyHint      *string           `json:"api_key_hint,omitempty"` ``: last4 or source name, not the secret

### `Provider.IsModerated`

- `` IsModerated     bool              `json:"is_moderated"` ``: whether provider enforces moderation upstream

### `Provider.Metadata`

- `` Metadata        map[string]string `json:"metadata,omitempty"` ``: supports: image_input, file_attachment, description, etc.

### `Provider.UpstreamHeaders`

UpstreamHeaders are extra headers sent with this provider's own key on every upstream call (e.g. anthropic-workspace-id). Canonical names, validated by credentialsource.NormalizeUpstreamHeaders; plain text, not secrets. Never sent with a pooled or organization credential.

### `MetadataKeyImageInput`

Metadata keys for provider capabilities

- `MetadataKeyImageInput       = "image_input"`: JSON string with ImageInputCapability

### `MetadataKeyFileAttachment`

- `MetadataKeyFileAttachment   = "file_attachment"`: JSON string with FileAttachmentCapability

### `MetadataKeyAutoEnableModels`

- `MetadataKeyAutoEnableModels = "auto_enable_new_models"`: "true" to auto-enable new models

### `MetadataKeyToolSupport`

- `MetadataKeyToolSupport      = "tool_support"`: "true" if provider supports tools/tool_choice

### `MetadataKeyEmbeddingModel`

- `MetadataKeyEmbeddingModel   = "model"`: Embedding model id (e.g., "Qwen3-Embedding-8B")

### `MetadataKeyEmbeddingDim`

- `MetadataKeyEmbeddingDim     = "dimension"`: Embedding dimension (e.g., "1536"); used for Matryoshka truncation

### `MetadataKeyProviderTier`

ProviderTier classifies a provider's pricing tier as descriptive metadata; routing ignores it. Values: "budget" (e.g. Groq, DeepInfra), "standard" (e.g. OpenAI, Anthropic), "premium" (e.g. Azure).

### `MetadataKeySyncExcludePattern`

MetadataKeySyncExcludePattern is a regular expression (case-insensitive) over the upstream ids a provider lists: a matching id is skipped by every sync mode. For a gateway that lists effort variants of one model ("claude-opus-5-5-high"), "-(minimal|low|medium|high|xhigh)$" keeps only the base ids. An existing offering of an excluded id reads as no longer listed (legacy sync deactivates it).

### `MetadataKeySyncKeepUnlistedPattern`

MetadataKeySyncKeepUnlistedPattern is a regular expression (case-insensitive) over offerings' upstream ids that sync must never deactivate (legacy) or pause (inbox) for being absent from the provider's listing. For an upstream that serves models it does not list (a gateway's subscription accounts serving a newer model id).

### `MetadataKeyManualModelIDs`

MetadataKeyManualModelIDs names upstream model ids, separated by commas or line breaks, that count as listed by the provider even when its model list leaves them out or it has no model list at all. See ManualModelIDs.

### `ProviderTier`

ProviderTier classifies a provider's pricing tier as descriptive metadata. Routing ignores it: candidate order comes from prices, never from a tier.

### `NormalizeProviderTier`

NormalizeProviderTier maps a raw metadata string to a known tier, defaulting to ProviderTierStandard for empty or unrecognized values.

### `ImageInputCapability`

ImageInputCapability describes how a provider supports image input

### `ImageInputCapability.URL`

- `` URL       bool   `json:"url"` ``: Supports image URLs (https://)

### `ImageInputCapability.Base64`

- `` Base64    bool   `json:"base64"` ``: Supports base64-encoded images

### `ImageInputCapability.Schema`

- `` Schema    string `json:"schema"` ``: Description of the schema/format

### `FileAttachmentCapability`

FileAttachmentCapability describes how a provider supports file attachments

### `FileAttachmentCapability.URL`

- `` URL        bool   `json:"url"` ``: Supports file URLs (https://)

### `FileAttachmentCapability.Base64`

- `` Base64     bool   `json:"base64"` ``: Supports base64-encoded files

### `FileAttachmentCapability.FileUpload`

- `` FileUpload bool   `json:"file_upload"` ``: Supports file upload API (file_id references)

### `FileAttachmentCapability.Schema`

- `` Schema     string `json:"schema"` ``: Description of the schema/format

### `Provider.GetImageInputCapability`

GetImageInputCapability parses and returns the image input capability from metadata

- `if val == "true" || val == "1" {`: Handle simple boolean strings for backward compatibility
- `return &ImageInputCapability{Supported: false}, nil`: If parsing fails, treat as unsupported

### `Provider.GetFileAttachmentCapability`

GetFileAttachmentCapability parses and returns the file attachment capability from metadata

- `if val == "true" || val == "1" {`: Handle simple boolean strings for backward compatibility
- `return &FileAttachmentCapability{Supported: false}, nil`: If parsing fails, treat as unsupported

### `Provider.GetProviderTier`

GetProviderTier returns the provider's pricing tier from metadata, defaulting to ProviderTierStandard when unset or unrecognized.

### `Provider.SupportsTools`

SupportsTools returns true if provider metadata indicates tool support.

### `Provider.GetEndpoints`

GetEndpoints returns configured endpoints with backward-compat fallback to BaseURL. Always returns a non-empty list if BaseURL is set.

### `Provider.SetEndpoints`

SetEndpoints updates endpoints and keeps BaseURL in sync (first endpoint).

### `Provider.HasMultipleEndpoints`

HasMultipleEndpoints reports whether provider has more than one configured endpoint.

### `ProviderFilter`

ProviderFilter defines optional conditions for querying providers.

### `ProviderFilter.Category`

- `Category         *ProviderCategory`: NEW: filter by category ("llm" or "image")

### `AccessibleModels.Catalogs`

Catalogs are the listable catalog rows of ProviderModels, keyed by ProviderModel.ModelCatalogID. A row without a catalog has no entry.

### `ProviderRepository`

ProviderRepository abstracts persistence for provider aggregate roots.

### `ProviderRepository.ActiveForShare`

ActiveForShare reads whether each provider is active and locks the rows (SELECT ... FOR SHARE, in id order) for the rest of the caller's transaction, so a concurrent provider update waits for it. A deleted provider is absent. It fails outside a transaction.

## provider_capabilities.go

### `ProviderCapabilitiesDefaults`

ProviderCapabilitiesDefaults holds the default capabilities for each provider kind

### `defaultCapabilities`

defaultCapabilities is the static map of hardcoded provider capabilities

### `GetDefaultCapabilities`

GetDefaultCapabilities returns the default capabilities for a provider kind

- `return ProviderCapabilitiesDefaults{`: Return empty/unsupported capabilities for unknown providers

### `getHardcodedDefaults`

getHardcodedDefaults returns hardcoded defaults as a fallback

- `"jev": {`: Jev evaluates text only: the state is a string, JSON object or array of text values. No image, audio, video or file input (docs.typesafe.ai/models).

## provider_model.go

### `MicroUSD`

Fields of this type carry swaggertype:"integer": without it swag reads the unexported jevInputMicroUSDPer1K constant (jev.go) as MicroUSD's only enum value, and the spec would reject every real price.

### `knownPriceUnits`

knownPriceUnits is the closed set this build can price. A catalog carrying anything else is refused rather than priced at zero for the part nobody understood (billingceiling, AZ-27).

per_1k_cache_creation_1h_tokens joined the set with the 1h/5m metering split. A replica on an OLDER build still refuses a catalog that carries it, which is why the 1h catalog lines may only be added once every replica runs a build that knows the unit (ee/docs/billing.md).

### `KnownPriceUnit`

KnownPriceUnit reports whether this build can price u. The billing ceiling refuses a price carrying any other unit, and the catalog checks judge a price the same way (PricesRequiredUnits), so both read this one set.

### `VoiceTokenUnits`

VoiceTokenUnits are the per-1K token units the voice dialects add.

### `ReasoningModeOption`

ReasoningModeOption describes a selectable reasoning/auto mode for UI hints.

### `ReasoningConfig`

ReasoningConfig contains all reasoning-related configuration for a model.

### `ReasoningConfig.MaxTokens`

- `` MaxTokens       *int                  `json:"max_tokens,omitempty"` ``: Max tokens for reasoning output

### `ReasoningConfig.PriceMultiplier`

- `` PriceMultiplier *float64              `json:"price_multiplier,omitempty"` ``: Price multiplier vs standard mode

### `PricingSource`

PricingSource says where a provider model's price came from. Native sync rewrites the price of a PricingSourceSynced row only; an administrator's edit switches the row to PricingSourceManual and sync leaves the price alone. Legacy sync does not touch a row that already exists.

### `NormalizePricingSource`

NormalizePricingSource maps an empty or unknown value to PricingSourceSynced.

### `ProviderModel`

ProviderModel describes a specific model under a provider.

### `ProviderModel.OrganizationID`

- `` OrganizationID          uint             `json:"organization_id"` ``: owning org; inherited from provider

### `ProviderModel.ModelPublicID`

- `` ModelPublicID           string           `json:"model_public_id"` ``: Matches model_catalog.PublicID (canonical vendor/model format)

### `ProviderModel.ModelDisplayName`

- `` ModelDisplayName        string           `json:"model_display_name"` ``: User-friendly display name for the model (defaults to ModelPublicID)

### `ProviderModel.ProviderOriginalModelID`

- `` ProviderOriginalModelID string           `json:"provider_original_model_id"` ``: Original model ID from provider API (chat.Model.ID)

### `ProviderModel.Category`

- `` Category                string           `json:"category"` ``: Category for grouping models (e.g., "Chat", "Embedding", "Image")

### `ProviderModel.CategoryOrderNumber`

- `` CategoryOrderNumber     int              `json:"category_order_number"` ``: Order number for sorting categories

### `ProviderModel.ModelOrderNumber`

- `` ModelOrderNumber        int              `json:"model_order_number"` ``: Order number for sorting models within a category

### `ProviderModel.TokenLimits`

- `` TokenLimits             *TokenLimits     `json:"token_limits,omitempty"` ``: override provider top caps

### `ProviderModel.RoutePosition`

The offering fields below are read from the database but never written by Create or Update; only the dedicated ProviderModelRepository methods (SetRoutePositions, Pause, Resume, SetMissedSyncs) write them.

RoutePosition is the admin's order among a model's offerings: lowest first, nil after every number.

### `ProviderModel.PausedAt`

PausedAt and PausedReason are set together. A paused offering takes no new traffic and keeps its Active value, so resuming restores it.

### `ProviderModel.MissedSyncs`

MissedSyncs counts full syncs in a row that did not list the offering.

### `ProviderModel.LastMissListedAt`

LastMissListedAt is the listing time of the last missed sync applied to the offering (SetMissListedAt). A sync whose listing started before it neither resets MissedSyncs nor resumes the offering.

### `ProviderModel.Offering`

Offering is what the offering price source resolved for this row on the inference path (domain/catalog/pricesource): never stored, nil when the price source is legacy or the row was not read for inference.

### `PausedReasonMissedSyncs`

The reasons an offering can be paused.

PausedReasonMissedSyncs is an automatic pause: the provider stopped listing the model. A later sync that lists it again resumes it.

### `PausedReasonAdmin`

PausedReasonAdmin is an administrator's pause; only an administrator resumes it.

### `ValidPausedReason`

ValidPausedReason reports whether reason is one an offering can be paused with.

### `ProviderModel.Eligible`

Eligible reports whether the offering itself may take new traffic: it is active and not paused. Its provider and model have their own checks.

### `ServableRows`

ServableRows keeps the rows whose provider was resolved (in providers) and is active: the provider half of inference's candidate set, applied before any selection so a dead provider's row never wins. Inference (handlers/catalog/models keepServableProviderModels) and bring your own key's list price both use it.

### `ProviderModel.LegacyBillable`

LegacyBillable reports whether the offering has a legacy price of its own: admission prices a request it serves from provider_models.pricing when that carries any line, and from the model-wide rate of its key when it carries none, whatever its catalog sell price. Whether those lines price every unit a request needs is Billable.

### `ProviderModel.Billable`

Billable reports whether the offering's legacy price carries every unit admission requires of a request in the dialect the offering serves (ServedDialect, PricesRequiredUnits).

### `ServedDialect`

ServedDialect is the request shape an offering is served for, which selects the units admission requires of its price.

### `ServedText`

ServedText is a chat, messages or responses request.

### `ServedImages`

ServedImages is an Images API request.

### `ServedTranscription`

ServedTranscription is a duration-billed transcription.

### `ServedRealtime`

ServedRealtime is a Realtime turn or a speech request, which admission prices as a Realtime turn.

### `ServedWebTools`

ServedWebTools is one web search or fetch call. No provider model is classified as one; web search providers are priced elsewhere.

### `ServedDialect.RequiredUnits`

RequiredUnits names, for a message, the units admission requires of a price in the dialect (PricesRequiredUnits).

- `}`: values not listed above need no handling here

### `ProviderModel.ServedDialect`

ServedDialect is ServedDialectAt the offering's own legacy price.

### `ProviderModel.ServedDialectAt`

ServedDialectAt classifies the offering by what it is and, for a model whose id names no dialect, by whether price bills audio by the second. A voice model id (IsVoiceModelID) is a transcription model when it names transcription (\*whisper\*, \*transcribe\*) and a Realtime model otherwise: gpt-realtime-whisper is a transcription-session default that Realtime admission probes for audio seconds (DialectTranscription), not a Realtime turn; a category naming images ("Image Generation", as discovery infers one from an image output modality) or an image model id (dall-e-\*, gpt-image-\*) is an image model; a model whose price carries a duration line (PricesAudioSeconds) is a transcription model, the one unit the transcription endpoint's admission prices whatever the model's id (a Deepgram nova-3 billed per second); anything else is a text model. A price missing a unit therefore cannot move a model out of the dialect that requires it. An offering is judged for that one dialect: a model that also answers another shape is refused by admission there unless its price carries that shape's units as well.

### `PricesAudioSeconds`

PricesAudioSeconds reports whether a price bills audio by the second (per_1k_audio_input_seconds), the unit transcription admission prices (billingceiling DialectTranscription). It is the one rule that marks a model a transcription model by its price, for ServedDialectAt and for the voice listing (IsVoiceModel) alike.

### `imageModelPrefixes`

imageModelPrefixes name OpenAI's image generation models: dall-e-\*, gpt-image-\*.

### `PricesRequiredUnits`

PricesRequiredUnits reports whether a price carries every unit admission requires before it bounds a request of the dialect (billingceiling.missingRequiredUnits), so that no consumed unit is priced at zero by omission:

- text: an input-token rate (prompt or cache) and a completion rate;
- images: per_image or per_request;
- transcription: per_1k_audio_input_seconds;
- realtime: prompt, completion, audio input and audio output rates;
- web tools: per_web_search or per_request.

A per_request line alone therefore prices an image model and no text model. A price carrying a line the ceiling refuses (PriceLineRefusal: a unit this build cannot price, or a negative amount) prices nothing, whatever else it carries: the ceiling refuses the whole price for it.

- `}`: values not listed above need no handling here

### `ProviderModelPreview`

ProviderModelPreview describes a discovered provider model before it is persisted. Admins use this to choose which models should be synced.

### `ProviderModel.Validate`

Validate checks if the ProviderModel has all required fields populated

### `ValidationError`

ValidationError represents a validation error

### `ProviderModelFilter`

ProviderModelFilter defines optional conditions for querying provider models.

### `ProviderModelColumnDisplayName`

The columns the old provider-model PATCH may still write. Pricing, pricing_source, active and the offering columns belong to the Models area.

### `ProviderModelEditableColumns`

ProviderModelEditableColumns lists every column UpdateEditableColumns accepts.

### `ProviderModelRepository`

ProviderModelRepository abstracts persistence for provider models.

The methods below write only the columns they name, so NULL and 0 are written too.

### `ProviderModelRepository.ListActiveModelPublicIDs`

ListActiveModelPublicIDs returns the distinct model_public_id of the active rows.

### `ProviderModelRepository.UpdateEditableColumns`

UpdateEditableColumns writes only the named columns of the row, taking their values from model; every name must be one of ProviderModelEditableColumns. Price and activation are never written here, so a stale struct cannot undo a Models-area write.

### `ProviderModelRepository.SetRoutePositions`

SetRoutePositions sets route_position per offering id; nil writes NULL.

### `ProviderModelRepository.Pause`

Pause sets paused_at and paused_reason (PausedReasonMissedSyncs or PausedReasonAdmin).

### `ProviderModelRepository.Resume`

Resume clears paused_at and paused_reason.

### `ProviderModelRepository.SetActive`

SetActive sets active alone, so a stale struct cannot write back a price another writer committed meanwhile.

### `ProviderModelRepository.SetMissedSyncs`

SetMissedSyncs sets missed_syncs per offering id.

### `ProviderModelRepository.SetMissListedAt`

SetMissListedAt records at, the listing time of a missed sync applied to the offerings ids, as their last_miss_listed_at. It never moves the time backwards.

### `ProviderModelRepository.SetUpstreamModelID`

SetUpstreamModelID sets provider_original_model_id alone: the upstream id an offering forwards, which an administrator replaces when the provider renames the model.

### `ProviderModelRepository.SetModelKey`

SetModelKey sets model_public_id alone on the offerings ids, the key a draft's offerings follow when it is renamed, so a stale struct cannot write back token limits or anything else another writer committed meanwhile. Every id must name a live row.

### `ProviderModelRepository.SetPricingMirror`

SetPricingMirror writes pricing and marks it manual, so native sync leaves it alone.

### `ProviderModelRepository.LockByModelKey`

LockByModelKey locks a model's offerings (SELECT ... FOR UPDATE) for the rest of the caller's transaction. It fails outside a transaction.

### `ProviderModelRepository.HasDeletedOffering`

HasDeletedOffering reports a soft-deleted offering of the provider with this model key; it still holds the (provider, key) unique slot.

## provider_model_service.go

### `ProviderModelService.ListActiveProviderByIDs`

ListActiveProviderByIDs is the /v1/models source: the active provider-model rows under the given providers whose catalog is itself listable. Inference resolution (FindActiveByModelKey) applies the same catalog check.

The row's own active flag is not enough. Deactivating a catalog through PATCH /v1/admin/models/catalogs/\*modelPublicId does not cascade to its rows (only bulk-toggle does), and a soft-deleted catalog leaves its rows behind, so without this check the listing kept advertising both.

### `ProviderModelService.ListActiveProviderByIDsWithCatalogs`

ListActiveProviderByIDsWithCatalogs is ListActiveProviderByIDs plus the listable catalog rows it already read to filter them, keyed by catalog ID. /v1/models publishes their capabilities (vision, tools, modalities) without a second read.

### `dropPaused`

dropPaused drops paused offerings. A paused offering keeps its active flag so that resuming restores it, but takes no new traffic, so every active lookup drops it before the catalog check and the resolution cache. The IncludingInactive lookups keep it.

### `ProviderModelService.dropUnlistedCatalogs`

dropUnlistedCatalogs drops rows whose catalog is inactive or deleted. A row with no catalog has nothing to be inactive and is kept.

### `ProviderModelService.inferenceEligible`

inferenceEligible is the inference eligibility predicate over rows read with Active set: it drops paused rows (dropPaused) and rows whose catalog is not listed (ModelCatalog.Listed: inactive, which every draft and retired model is, or deleted). Every active inference lookup applies it; the caller still drops rows of an inactive provider.

### `ProviderModelService.FindInferenceEligible`

FindInferenceEligible returns every row inference can route to, provider state aside: the active rows that pass inferenceEligible, as every active inference lookup filters them. The billing readiness check counts these rows, so a draft's active offering, which inference hides, neither fails boot nor is deactivated by it.

### `ProviderModelService.filterListedCatalogs`

filterListedCatalogs is dropUnlistedCatalogs returning the listable catalogs too, keyed by ID.

- `catalogs, err := s.modelCatalogRepo.FindByIDs(ctx, catalogIDs)`: A soft-deleted catalog is simply absent from this read.

### `ProviderModelService.FindActiveByModelKey`

FindActiveByModelKey is the inference resolution read: the active rows for a model key whose catalog is itself active and not deleted. It applies the same catalog check as the /v1/models listing, so a model the listing hides is not served by id either.

### `modelKeyOrder`

modelKeyOrder orders a model-key lookup by id, ascending. Routing breaks a tie between equally priced rows by their order, so the order must be the same on every read: the exact-key and the bare-key lookups both use it, the catalog checks sort their candidates the same way (RoutedOffering), and the catalog backfill ranks rows in the same order.

### `ProviderModelService.FindActiveByProviderOriginalModelID`

FindActiveByProviderOriginalModelID is FindActiveByModelKey keyed by the upstream's own model id, with the same catalog check.

### `ProviderModelService.FindByModelKey`

- `return s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{`: No order, as in the legacy lookup: the analytics estimator (pricing.DBSource.resolve) prices at the first priced row in the database's order, so ordering here would change the estimate. Only the routing lookups order by id (modelKeyOrder); the model-wide rate (ModelKeyRate) does not depend on the order.

### `ProviderModelService.FindByBareModelKey`

FindByBareModelKey returns the rows of every catalog id that carries `bare`, an id sent without a vendor namespace, under exactly one: "gpt-6-astra" finds "openai/gpt-6-astra". Clients with a built-in model list send such ids; the Codex app's picker is one. Matching is case-insensitive. Nothing is returned for a namespaced or empty id.

The rows may carry several ids. The caller decides, after its servable provider filter, whether exactly one remains: an ambiguous id is never guessed, and a row no provider can serve must not make it ambiguous.

Like FindActiveByModelKey, only active rows whose catalog is listed count. There is no inactive variant: the bare step serves inference only.

- `rows, err := s.providerModelRepo.FindByFilter(ctx, ProviderModelFilter{`: In id order like the exact-key lookup (modelKeyOrder): routing breaks a tie between equally priced rows by their order, and the catalog checks judge the rows in id order (RoutedOffering), so a bare id must select the offering the checks judged.

### `ProviderModelService.UpsertProviderModelWithOptions`

- `kind := ProviderKind(provider.Kind)`: Generate ModelPublicID using NormalizeModelKey which returns vendor/model format
- `updater, ok := s.providerModelRepo.(interface {`: Legacy sync writes the listed price with native sync's conditional write: only while the row is 'synced' at write time, and never the pricing_source of this read. A listing without price lines writes no price: pm's is then the rate this read saw, which a newer synced rate may already have replaced.
- `if NativeModelsEnabled(provider) && catalog != nil && catalog.Active != nil && !*catalog.Active {`: Native discovery may create a route for a previously known catalog. An operator's catalog disable must win over automatic activation.

### `ProviderModelService.FindByID`

FindByID finds a provider model by its internal ID

### `ProviderModelService.FindByIDs`

FindByIDs finds provider models by their internal IDs

### `ProviderModelService.UpdateEditableColumns`

UpdateEditableColumns validates the row and writes only the named columns, each one of ProviderModelEditableColumns.

### `ProviderModelService.FindCatalogByID`

FindCatalogByID returns a model catalog by ID (used for applying defaults).

### `buildProviderModelFromRaw`

- `category := extractCategoryFromModel(model)`: Extract category and ordering
- `if model.DisplayName == "" && model.ID != "" {`: Log missing critical fields
- `kind := ProviderKind(provider.Kind)`: Generate ModelPublicID using NormalizeModelKey which returns canonical vendor/model format

### `updateProviderModelFromRaw`

- `pm.Kind = ProviderKind(provider.Kind)`: Update Kind field to match provider
- `if catalog == nil || catalog.Status != ModelCatalogStatusUpdated {`: Only update ModelDisplayName if catalog hasn't been manually updated If catalog.Status == "updated", preserve existing ModelDisplayName to respect admin changes

else: preserve existing pm.ModelDisplayName

- `newPricing := extractPricing(model.Raw["pricing"])`: Only update pricing if new data is available (preserve existing pricing)
- `pm.UpdatedAt = time.Now().UTC()`: Don't update Active field - keep existing value for already-synced models

### `microUSDFromUSD`

microUSDFromUSD rounds to the nearest micro-dollar. A positive price never becomes 0, which would mean free.

### `extractTokenLimits`

- `if !hasContextLength && !hasMaxCompletion {`: Return nil only if no token limit data exists at all

### `getModelDisplayName`

getModelDisplayName returns the best available display name for a model

- `if model.CanonicalSlug != "" {`: Fallback to canonical slug or generate unique name

### `extractCategoryFromModel`

extractCategoryFromModel extracts category from provider API with legacy fallback

- `if cat, ok := getString(model.Raw, "category"); ok && cat != "" {`: Priority 1: Use category from provider API if available
- `if topProvider, ok := model.Raw["top_provider"].(map[string]any); ok {`: Priority 2: Check for "top_provider" field (OpenRouter-specific)
- `return inferLegacyCategory(model)`: Priority 3: Legacy fallback - infer from model properties

### `inferLegacyCategory`

inferLegacyCategory infers category from model capabilities when provider doesn't supply it

- `if containsString(extractStringSlice(model.Raw["supported_parameters"]), "include_reasoning") {`: Check for reasoning models
- `if detectEmbeddingSupport(model.ID, model.Raw) {`: Check for embedding models
- `if containsString(outputModalities, "image") {`: Check for image generation models
- `if containsString(inputModalities, "image") && !containsString(outputModalities, "image") {`: Check for vision models (input images but no output)
- `if containsString(inputModalities, "audio") || containsString(outputModalities, "audio") {`: Check for audio models
- `if containsString(inputModalities, "video") || containsString(outputModalities, "video") {`: Check for video models
- `return "legacy"`: Default to legacy for text-based models

### `extractCategoryOrder`

extractCategoryOrder extracts category ordering from provider API

- `if order, ok := floatFromAny(model.Raw["category_order"]); ok {`: Try to get from provider API

### `extractModelOrder`

extractModelOrder extracts model ordering from provider API

- `if order, ok := floatFromAny(model.Raw["model_order"]); ok {`: Try to get from provider API

### `extractReasoningMetadata`

- `if hasReasoningConfig {`: Only set reasoning config if we extracted any data

## provider_service.go

### `AuthServiceKeyMarker`

AuthServiceKeyMarker is the sentinel stored in Provider.EncryptedAPIKey to indicate the real key lives in the external auth service rather than as local ciphertext. It is the contract between the domain (which writes it) and the infra client (which resolves it) — defined here so the domain stays neutral.

### `SystemOrgID`

SystemOrgID scopes provider API keys in the auth service. Provider keys are global (not per-tenant) today, so a single system org is used for every call.

### `ProviderAPIKeyManager`

ProviderAPIKeyManager abstracts provider API key storage and resolution so the domain depends on a port rather than the infra HTTP client (clean-architecture boundary: domain must not import infra).

### `ProviderService.inbox`

inbox is what inbox-mode sync writes through; its Mode picks the sync mode.

### `NewProviderService`

NewProviderService builds a service that syncs in legacy mode.

### `NewProviderServiceWithSync`

NewProviderServiceWithSync builds a service whose sync mode and inbox-mode collaborators come from inbox (wired from TOKEVO_CORE_CATALOG_SYNC_MODE).

### `RegisterProviderInput.Category`

- `Category  ProviderCategory`: "llm" or "ocr"; defaults to "llm"

### `RegisterProviderInput.UpstreamHeaders`

UpstreamHeaders are sent with the provider's own key on every upstream call; see credentialsource.NormalizeUpstreamHeaders for the rules.

### `UpdateProviderInput.UpstreamHeaders`

UpstreamHeaders replaces the whole set when non-nil; an empty map clears it.

### `ProviderService.RegisterProvider`

- `upstreamHeaders, err := normalizeProviderUpstreamHeaders(ctx, input.UpstreamHeaders)`: Validated before the key is stored, so a bad header set orphans nothing.

Allow multiple providers with the same kind.

- `category := defaultProviderCategory(input.Category, kind)`: Default category to LLM if not specified. Auto-detect category for known image/OCR providers.
- `provider.SetEndpoints(endpoints)`: SetEndpoints updates both Endpoints and BaseURL (for backward compat)
- `if key := strings.TrimSpace(input.APIKey); key != "" {`: The key is stored last, after every check, so a refused provider leaves nothing behind in the auth service. A failed Create still leaves a key no provider refers to: the public id is random, so nothing overwrites it.

### `defaultProviderCategory`

defaultProviderCategory is the category a provider gets when none is sent: OCR and web search kinds have their own, everything else is an LLM.

### `ProviderService.ActiveForShare`

ActiveForShare reads whether each provider is active, locking the rows for the caller's transaction (ProviderRepository.ActiveForShare). The catalog admin guard reads its providers' state with it, after the model lock.

### `ProviderService.DeleteProviderByPublicID`

- `if s.providerAPIKeyClient != nil && provider.EncryptedAPIKey != "" {`: Nothing refers to the key once the row is gone. A failure is logged and not returned: the provider is deleted either way.

### `ProviderService.EnsureProvider`

EnsureProvider returns the provider with this name, creating it from input when there is none. An existing row is returned as it is: what an administrator saved, the key above all, is never replaced by a seed.

### `ProviderService.UpdateProvider`

- `var upstreamHeaders map[string]string`: Validated before anything else changes (the key store above all), so a bad header set leaves the provider as it was.
- `provider.SetEndpoints(endpoints)`: Always delegate to SetEndpoints to keep BaseURL in sync
- `if IsWebSearchKind(provider.Kind) {`: Apply default capabilities for missing keys (don't override user-provided values)
- `if input.APIKey != nil {`: The key changes only after every check has passed, so a refused edit leaves the stored key alone. It is not atomic with the Update below: if that fails, the row and the auth service can disagree until the next successful update.
- `filter := ProviderModelFilter{`: Disable all provider models when the provider is disabled to keep routing consistent

### `ProviderService.storeAPIKey`

storeAPIKey puts the key in the auth service and marks the provider as having one there. No client is an error rather than a silently dropped key.

### `ProviderService.ListingStart`

ListingStart is the time a provider's model listing starts, on the clock inbox sync stamps sightings and misses with. A caller reads it BEFORE fetching the listing and passes it to SyncProviderModelsWithOptions or SyncProviderModelsWithSelection as listedAt: a listing's age is when the provider produced it, not when its response arrived, so a delayed older response is never taken for a newer one that already recorded a miss or pause.

### `ProviderService.SyncProviderModelsWithSelection`

SyncProviderModelsWithSelection syncs the provider's listing, fetched from listedAt (ListingStart, read before the fetch).

- `models = ExcludeSyncedModels(provider, models)`: Ids the admin excluded (sync_exclude_pattern) are dropped before any mode sees them: they are neither created nor recorded in the inbox, and an existing offering of one reads as no longer listed.
- `kind := ProviderKind(provider.Kind)`: Snapshot every model_public_id the provider actually has upstream RIGHT NOW, before selection filtering narrows `models` below. Selecting a subset to sync must not be mistaken for those models having been removed upstream — deactivateRemovedProviderModels compares against this full snapshot, not the filtered list.
- `catalogs, createdFlags, err := s.modelCatalogService.BatchUpsertCatalogs(ctx, provider, models)`: Batch upsert catalogs (eliminates N+1 queries).

  createdFlags gates autoEnableNewModels: a provider_model is auto-activated only when its model_catalog row was genuinely new, not when the model is already served by another provider.

  This gate is load-bearing again. It was removed while an external LLM proxy owned model resolution, on the explicit reasoning that provider_models.Active "has no effect on what a caller can actually invoke". That is false now: /v1/models, /v1/chat/completions, /v1/messages and /v1/responses all resolve through provider_models again (ProviderHandler.SelectProviderModelForModelPublicID), so without the gate a sync would silently expose every model an upstream advertises.
- `existingModels, err := s.providerModelService.FindByFilter(ctx, ProviderModelFilter{`: Batch fetch existing provider models to check what already exists
- `existingModelPublicIDs := make(map[string]bool)`: Build a map of existing modelPublicIDs for fast lookup
- `results := make([]*ProviderModel, 0, len(models))`: Process provider models - only insert new ones
- `publicID := catalogPublicID(provider.Kind, model.ID, model.CanonicalSlug)`: Get catalog from batch results
- `modelPublicID := NormalizeModelKey(kind, model.ID)`: Generate ModelPublicID to check if it already exists
- `if existingModelPublicIDs[modelPublicID] {`: Skip if model already exists in provider_models
- `shouldAutoEnable := shouldAutoEnableProviderModel(autoEnableNewModels, createdFlags, publicID)`: Only create new models, and auto-activate one only when its model_catalog row was genuinely new — see the createdFlags note above BatchUpsertCatalogs.
- `if s.inbox.Stamps != nil {`: The sync is recorded in last_synced_at alone. The provider struct was read before the listing, so writing it back would overwrite an operator's edit committed meanwhile, such as turning auto-enable off. Production wires Stamps in every sync mode (ProvideInboxSync); a service built without it (tests) records no sync time.
- `now := time.Now().UTC()`: Only so a caller that returns this provider shows the sync; never persisted from here.

### `ProviderService.deactivateRemovedProviderModels`

deactivateRemovedProviderModels turns off any currently-active provider model the provider's live catalog no longer lists, by its stored upstream id (remoteUpstreamIDs), or by model key (remotePublicIDs) for a row with none (modelsRemovedUpstream) — the model was removed or renamed upstream, as opposed to merely excluded from this sync call's selection (selection is filtered out of both before this runs).

- `missing := withoutKept(modelsRemovedUpstream(activeModels, remotePublicIDs, remoteUpstreamIDs), keepUnliste...`: Offerings the admin keeps while unlisted (sync_keep_unlisted_pattern) are never treated as removed.
- `deactivated := int64(0)`: Each row is deactivated only while it still is what was read: the same row, still active, still under the model key and the upstream id judged missing. One conditional UPDATE per row, so an administrator's remap to a listed upstream id (or key) committed after the read leaves the row running; one still being committed holds the row, and the UPDATE rechecks its condition on the committed row once it gets it (READ COMMITTED; under REPEATABLE READ or SERIALIZABLE it fails with a serialization error instead, writing nothing).

### `shouldAutoEnableProviderModel`

shouldAutoEnableProviderModel decides whether a newly discovered provider_model starts out Active.

Both conditions are required: the sync must have asked for auto-enable, AND the model's model_catalog row must be genuinely new. A model already in the catalog is already served by another provider, so silently activating a second route to it is a routing change nobody requested.

Named rather than inlined because this gate has been deleted once already. It was dropped while an external LLM proxy owned model resolution, on the reasoning that provider_models.Active could not affect what a caller invokes. That reasoning no longer holds — every inference endpoint resolves through provider_models again — so removing it now silently exposes every model an upstream advertises.

### `modelsRemovedUpstream`

modelsRemovedUpstream returns the active provider models the provider no longer advertises, i.e. renamed or deleted upstream. An offering is judged by what it forwards: its stored upstream id (ProviderOriginalModelID), exactly. It is present while that id is listed, so an offering mapped explicitly to a model whose public id differs from the normalized upstream key is still served, including after a switch from inbox back to legacy sync; and it is missing once that id is gone, even when another listing entry normalizes to its model key: the sync's creation loop skips an existing key, so that entry never replaces the upstream id requests are forwarded to. Only a row with no stored upstream id falls back to its model key (remotePublicIDs).

remotePublicIDs must be the provider's FULL upstream catalog, snapshotted before any selection filtering. Passing a selection-narrowed list would read "the operator synced a subset" as "everything else was deleted upstream" and deactivate healthy models.

### `offeringListed`

offeringListed reports whether a provider's listing still names the model an offering forwards to. An offering with a stored upstream id (ProviderOriginalModelID) is listed exactly while that id is (upstreamListed); another entry normalizing to its model key does not keep it, since requests are forwarded to the stored id. Only a row with no stored upstream id falls back to its model key (keyListed). It is the one presence rule of inbox miss counting (planOfferingSync) and legacy removal (modelsRemovedUpstream).

### `normalizeProviderUpstreamHeaders`

normalizeProviderUpstreamHeaders validates a provider's configured upstream headers (credentialsource.NormalizeUpstreamHeaders) as a validation error.

### `validateSyncExcludePattern`

validateSyncExcludePattern refuses a sync_exclude_pattern that is not a valid regular expression, so a typo cannot silently exclude nothing.

### `setDefaultCapabilities`

setDefaultCapabilities sets default capability metadata based on provider kind if not already present in the metadata map

- `defaults := GetDefaultCapabilities(kind)`: Get default capabilities from hardcoded defaults
- `if _, exists := metadata[MetadataKeyImageInput]; !exists {`: Set image_input capability if not already configured
- `if _, exists := metadata[MetadataKeyFileAttachment]; !exists {`: Set file_attachment capability if not already configured

### `ProviderService.DecryptProviderAPIKey`

DecryptProviderAPIKey returns the plaintext API key for the given provider. It resolves the key the same way as the inference read path: auth-service-backed keys (marker) are fetched from the auth service, legacy ciphertext is decrypted locally. Returns empty string when no key is configured. ctx is propagated to the auth-service call so it honors the caller's cancellation/deadline.

- `secret := strings.TrimSpace(config.GetGlobal().ModelProviderSecret)`: Fallback: legacy local decryption when no auth client is wired.

### `ProviderService.FindAllActiveProvidersByCategory`

FindAllActiveProvidersByCategory returns all active providers of a specific category

## reference_price.go

### `ReferencePricingFromProvider`

Where a ReferencePricing suggestion came from.

- `ReferencePricingFromProvider   = "provider"`: the provider's own model list

### `ReferencePricingFromPublicList`

- `ReferencePricingFromPublicList = "public_list"`: TOKEVO_CORE_REFERENCE_PRICES_URL

### `referenceVendors`

referenceVendors maps a provider kind that sells its own models to the vendor prefix public price lists use. A host of other companies' models (Groq, Together, DeepInfra, a custom endpoint) sets its own prices, so nothing is suggested for it.

### `HasReferencePrices`

HasReferencePrices reports whether public list prices apply to this kind.

### `ReferencePrice`

ReferencePrice finds the public list price of an upstream model id. It accepts the exact name, the same name with its version dotted (claude-opus-4-6 for claude-opus-4.6) and the same name without an eight-digit release date. It never falls back to a related model.

### `dottedVersion`

dottedVersion joins neighbouring numeric segments: claude-opus-4-6 becomes claude-opus-4.6.

### `PricingFromUSDPerToken`

PricingFromUSDPerToken builds price lines from USD-per-token strings. It answers false unless both the input and output prices are positive: a missing or zero price is unknown, never free.

### `maxUSDPerToken`

maxUSDPerToken ($10,000 per million) is far above any real price: a larger figure is a price per million tokens in the wrong field, not a price.

### `listedUSDPerToken`

listedUSDPerToken reads a price from a provider's own model list in the OpenRouter format: {"pricing": {"prompt": "0.000003", "completion": ...}}, strings in USD per token. A sync does not read this format, so it is only ever a suggestion. Some lists give `pricing` in another currency and the dollars in `pricing_usd`, which is therefore read first.

### `answersInText`

False only when the provider's list names a model's outputs and text is not one of them, such as a video model whose name does not say so.

### `microUSDPer1K`

microUSDPer1K converts USD per token to micro-USD per 1K tokens. A positive price below one unit becomes one, so it never turns into free.

## resolution_cache.go

The model resolution cache.

Resolving a public model id is a lookup, then an alias lookup on a miss, then a provider read for the servable filter. Every generation request pays that cost, and so does every request for a model the catalog does not have. The catalog is global (providers and provider_models are platform-wide, see provider_model_repository.go), so one process-wide cache can hold the answer for a short TTL.

What is cached is the answer BEFORE routingcost.Select: the servable candidates after alias resolution, or which kind of miss it was. Select still runs per request, because it reads the request's own units.

Invalidation is a process-wide catalog version. Every repository write to providers, provider_models or model_aliases calls NoteCatalogWrite, and an entry cached under an older version is never served. That reaches THIS process only: another replica keeps its entries until the TTL runs out, so a model an admin adds or re-enables can take up to ResolutionCacheTTL to appear there.

### `ResolutionCacheTTL`

ResolutionCacheTTL bounds how long any replica can serve a resolution (found or missing) after the catalog changed somewhere else.

### `resolutionCacheMaxEntries`

resolutionCacheMaxEntries bounds the cache. The key is caller-supplied (any string a client puts in `model`), so without a bound a client could grow it without limit by asking for a fresh name every time.

### `resolutionCacheMaxKeyBytes`

resolutionCacheMaxKeyBytes is the longest lookup string that is cached. No catalog id or alias is near it (aliases are at most MaxModelAliasLength); a longer one is resolved every time and never stored.

### `NoteCatalogWrite`

NoteCatalogWrite invalidates every cached resolution in this process. The model repositories call it after any write to providers, provider_models, model_catalogs or model_aliases.

A write inside a transaction bumps the version when its statement runs, not at commit. A lookup that reads between the two can cache the pre-commit state; the TTL bounds that, exactly as it bounds another replica's copy.

### `CatalogVersion`

CatalogVersion is the current catalog version (see NoteCatalogWrite).

### `ResolutionMiss`

ResolutionMiss says why a resolution found no servable candidate. The two kinds answer different 404 messages, so the cache keeps them apart.

### `ResolutionFound`

ResolutionFound: at least one servable candidate.

### `ResolutionNoModel`

ResolutionNoModel: no provider model carries the id, directly or through an alias.

### `ResolutionNoActiveProvider`

ResolutionNoActiveProvider: provider models carry it, but none has an active parent provider.

### `Resolution`

Resolution is the cached answer for one lookup string. Candidates and Providers are shared between requests and must be treated as read-only.

### `Resolution.Found`

Found reports a resolution with at least one servable candidate.

### `ResolutionCache`

ResolutionCache is the process-wide, short-lived resolution cache. The zero value is not usable; use NewResolutionCache. A nil \*ResolutionCache caches nothing.

### `NewResolutionCache`

NewResolutionCache returns a cache with ResolutionCacheTTL.

### `ResolutionCache.Get`

Get returns the cached resolution for lookup, when one is fresh and was cached under the current catalog version.

### `ResolutionCache.Put`

Put stores a resolution computed while the catalog was at version. The caller reads the version BEFORE its lookups: a write that lands during them moves the version on, and the entry is then never served.

### `ResolutionCache.evictLocked`

evictLocked makes room: expired and stale entries go first; when none is, the whole map is dropped. Clearing is crude, but it is O(n) once per n inserts and never lets a flood of unknown names pin memory.

### `ResolutionCache.Len`

Len is the number of stored entries, fresh or not. For tests.

### `resolutionMemo`

resolutionMemo is one request's resolutions. The model gate resolves before traffic-guard and the dialect handler resolves again after it; the memo makes the second read the first one's answer even if the cache entry expired or was invalidated in between, so the two can never disagree about a request.

### `WithResolutionMemo`

WithResolutionMemo returns ctx carrying a per-request resolution memo. A ctx that already carries one is returned as is.

### `MemoizedResolution`

MemoizedResolution returns the resolution this request already made for lookup, if any.

### `MemoizeResolution`

MemoizeResolution records a resolution on the request's memo, when ctx carries one.

## routed_offering.go

### `LegacySelect`

LegacySelect preserves the pre-experiment routing policy: lowest pricing line, then the Jan provider on ties or absent pricing, then existing order. routingcost.LegacySelect, the selection inference uses, is this function; it lives here so the catalog checks of this package can ask which offering routing picks without importing routingcost.

### `RoutedOffering`

RoutedOffering is the offering legacy routing selects for a request on key among offerings: the eligible ones (active, not paused, on an active provider) serving key, in id order as the inference lookup returns them, through LegacySelect, the pricing the request is admitted at read from their provider_models.pricing. except names an offering left out, as after pausing or deactivating it (0 for none). Nil when no offering serves the key. Admission refuses a request on it unless it is billable for its dialect at the price admission charges it (AdmissionBillable), whatever its siblings price.

## router.go

### `EndpointRouter`

EndpointRouter selects the next endpoint for a request.

Implementations must be safe for concurrent use by multiple goroutines.

### `EndpointRouter.NextEndpoint`

NextEndpoint returns the next endpoint URL for the given provider.

The endpoints slice must not be mutated by the implementation.

Error semantics:

- ErrNoEndpoints: the provided endpoints slice is empty
- ErrNoHealthyEndpoints: none of the endpoints are healthy (may return fallback URL)

Thread-safe: may be called from multiple goroutines concurrently.

## suggested_models.go

### `suggestEveryModelUpTo`

A provider with this few chat models is usually someone's own server: everything it serves was put there on purpose.

### `suggestedFamilies`

The families coding tools use, the most useful first.

### `SuggestModels`

SuggestModels marks the models to start with: every chat model of a short list, otherwise the newest priced model of a few families. It only marks; a person or a command still decides what is added.

### `hasKnownPrice`

hasKnownPrice reports whether a preview has an input and an output price. Zero for both means "not stated" as often as "free".

### `compareNumeric`

compareNumeric orders ids so that a higher version is larger: 4.10 after 4.9.

### `RecommendModels`

Marks every model worth adding and gives the others a reason. A list where nothing has a price is someone's own server, so there a missing price is no reason to leave a model out. A dated or preview id stays when it is the only form of its model.

### `bestKnown`

The last cut for a relay with hundreds of models. The families coding tools use come first. The free places go to the other well-known makers in turns, newest first, so one maker with many sizes does not take them all. A name that adds a word to another listed one is another edition of it, and is left out. With no known name on the list, the first ones are kept.

### `forOneTask`

Models that answer in text but are made for one task. They would surprise someone who picked them for chat or coding.

## ranked_models.go

### `CheapestModels`

One blended price, three parts input to one part output, which is about what coding tools use.

### `StrongestModels`

One model of each strong family first, so that a fallback goes to another provider's model and not to the same one's older version. Then the others by price, and small models last. Price stands for strength only among models of no known family.

### `chainModels`

Leaves out models that answer only one API format (codex and pro models), the demo and anything without a price: a fallback has to serve every request.

## model_check.go

### `ModelUnknown`

Busy, slow or down when it was tested. That says nothing about the key's access, so such a model is still added.

## sync_exclude.go

### `ExcludeSyncedModels`

ExcludeSyncedModels drops the listed models whose upstream id matches the provider's sync_exclude_pattern (MetadataKeySyncExcludePattern). A pattern that no longer compiles (it was validated when saved) excludes nothing and is logged, rather than failing the sync.

### `keepUnlisted`

keepUnlisted returns a predicate over a provider's offerings that sync keeps running while its listing omits them (MetadataKeySyncKeepUnlistedPattern), matched on the upstream id the offering forwards to (its model key when it stores none). Nil when the provider sets no usable pattern.

### `withoutKept`

withoutKept drops the offerings keep reports.

## upstream_model.go

### `UpstreamModelID`

UpstreamModelID is the provider's own model id a forward must carry.

ProviderOriginalModelID is authoritative: it is what the provider listed, and what an administrator mapped a discovered row to. A row created before that column was populated (or built by hand) can have none; forwarding the public id then leaks the vendor namespace this catalog synthesises ("google/gemini-4-carbon-medium") to an upstream that only knows the bare id ("gemini-4-carbon-medium"). For the native Google, Anthropic and OpenAI families — and for a custom provider standing in for them, as the in-cluster CLI proxy is — the fallback strips that namespace. Every other id is returned unchanged, so an aggregator that really does take "owner/model" keeps it.

### `FamilyVendor`

FamilyVendor is the vendor a bare model id's family implies. It lets a namespaced request ("google/gemini-4-x") reach a row stored under the legacy bare spelling ("gemini-4-x") without letting a different vendor's namespace ("acme/gpt-6-x") claim another vendor's model.

### `nativeBareModelKind`

nativeBareModelKind reports whether a provider kind's API takes the bare model id rather than a namespaced one. Only these kinds are candidates for the fallback above; an aggregator kind keeps its public id.

### `stripSyntheticVendor`

stripSyntheticVendor removes a vendor prefix only when the prefix matches the model family the bare name already implies, so a name whose separator is part of the upstream id is left alone.

## virtual_model.go

### `VirtualModel`

VirtualModel is a platform-wide model id that names an ordered chain of catalog models (ADR-0005). A Messages request naming it is served by the first candidate that accepts it; a candidate whose upstream answers a status in FallbackOn before anything reached the client is abandoned and the next one is tried, each as its own admission.

Unlike a ModelAlias, which renames one model, a virtual model is its own id: usage is still recorded under the catalog model that served the request, and the response says which one (X-Tokevo-Routed-Model).

### `VirtualModel.Fuses`

A virtual model with a Judge is a fusion model (ADR-0022): the candidates all answer, and FallbackOn and MaxAttempts are kept but not used, so an administrator can turn it back into a chain.

### `MaxVirtualModelCandidates`

Limits on a virtual model.

### `DefaultVirtualModelFallbackOn`

DefaultVirtualModelFallbackOn is the fallback set when an admin sends none: rate limits, overload and server errors (ADR-0005 VM-4). 502 also stands for a transport failure, which the forwarder reports as 502.

### `allowedVirtualModelFallbackOn`

allowedVirtualModelFallbackOn are the statuses an admin may choose. They are the statuses the forwarder can hand back before the response starts (credential rejections, 404 and 5xx); a 400 is never retried, because the same request would fail the same way on any model.

### `virtualModelIDPattern`

virtualModelIDPattern is a catalog-id shape: lowercase, digits and . _ / -, at least one slash so the id cannot be mistaken for a bare upstream id.

### `NormalizeVirtualModelID`

NormalizeVirtualModelID is the matching form of a virtual model id or a requested model string: trimmed and lowercased.

### `VirtualModelInput`

VirtualModelInput is what an admin sends to create or replace one.

### `VirtualModelRepository`

VirtualModelRepository is the persistence port. Lookups are on the stored, normalised public id.

### `virtualModelCacheTTL`

virtualModelCacheTTL bounds how long another replica serves a virtual model after an admin changed it; a write in this process takes effect at once.

### `VirtualModelService`

VirtualModelService owns validation, storage and the request-path lookup.

### `NewVirtualModelService`

NewVirtualModelService wires the service and registers it with the alias service, so an alias can never take a virtual model's id (VM-1).

### `VirtualModelService.List`

List returns every virtual model, ordered by id.

### `VirtualModelService.Get`

Get returns one virtual model, or a NotFound error.

### `VirtualModelService.Create`

Create validates and stores a new virtual model.

### `VirtualModelService.Update`

Update replaces the virtual model `publicID` with the input. The id itself cannot change; send the same id (or none).

### `VirtualModelService.Delete`

Delete removes a virtual model. Requests naming it stop resolving.

### `VirtualModelService.Lookup`

Lookup is the request path: the ENABLED virtual model a requested model string names, if any. It reads a process-wide snapshot refreshed every virtualModelCacheTTL (and at once after a write here). A failed refresh keeps the last snapshot, so a database blip never turns a virtual model into a 404; with no snapshot at all it answers "not virtual".

### `VirtualModelService.Enabled`

Enabled lists the enabled virtual models, for /v1/models.

### `VirtualModelService.isVirtualID`

isVirtualID reports whether a stored virtual model (enabled or not) has this id. The alias service asks it before publishing an alias.

### `VirtualModelService.current`

- `s.loadedAt = s.now().Add(-virtualModelCacheTTL + 5*time.Second)`: Retry on the next request after a short pause, not on every one.

### `VirtualModelService.validate`

validate checks an input against VM-1 and the limits and returns the record to store. self is the id being updated ("" on create), so an update does not collide with itself.

### `VirtualModel.FallsBackOn`

FallsBackOn reports whether an upstream status abandons a candidate.

## voice_model.go

### `IsVoiceModel`

IsVoiceModel reports whether a provider model serves only the voice surfaces (/v1/realtime, /v1/audio/transcriptions, /v1/audio/speech) and not the text APIs a coding agent calls, so the agent-facing model list leaves it out. Serving by id is unaffected.

Either signal is enough. The price lines are the rule the console's Audio page uses: spoken output (per_1k_audio_output_tokens, a Realtime model) or billing by the second (per_1k_audio_input_seconds, a transcription model). The upstream or public id is checked as well, on every row, so a voice model that is unpriced (synced, not yet priced) or priced on text lines only is not listed either.

### `voiceModelPrefixes`

voiceModelPrefixes and voiceModelMarks name OpenAI's voice-only models: gpt-realtime-\*, gpt-live-transcribe, gpt-transcribe, gpt-4o-\*-transcribe, whisper-1, tts-1, gpt-4o-mini-tts.

### `IsVoiceModelID`

IsVoiceModelID is IsVoiceModel's name rule alone, for rows with no price lines to read (an organization's own-key models).

## web_search_provider.go

### `ProviderCategoryWebSearch`

Web search providers serve POST /v1/web_search and POST /v1/web_fetch (handlers/inference/websearch). They are ordinary provider rows in the ProviderCategoryWebSearch category: base URL and API key are stored as for any provider, and everything else an operator sets in the console lives in the provider's metadata under the keys below. Nothing about them is read from the environment.

### `MetadataWebSearchSupportsSearch`

Metadata keys of a web search provider. Every value is a string, as for all provider metadata.

### `WebSearchMaxResultsLimit`

Bounds of the per-provider limits.

### `ExaSearchModes`

ExaSearchModes are the Exa search types an operator may pick. The mode is part of the provider, not of the request, because it sets the price.

### `WebSearchKinds`

WebSearchKinds are the provider kinds that serve web search, each with the base URL the console prefills.

### `IsWebSearchKind`

IsWebSearchKind reports whether kind is served by a web search adapter.

### `WebCapability`

WebCapability is one of the two things a web search provider can do.

### `WebSearchSettings`

WebSearchSettings is a web search provider's metadata, parsed and checked.

### `WebSearchSettings.Mode`

Mode is the Exa search type; empty for the other kinds.

### `WebSearchSettings.PricePerSearch`

PricePerSearch and PricePerFetch are the price of ONE successful call in micro-USD. Nil means the capability is not priced (it is not supported).

### `WebSearchSettings.Supports`

Supports reports whether the provider offers capability.

### `WebSearchSettings.IsDefault`

IsDefault reports whether the provider answers capability calls that name no provider.

### `WebSearchSettings.PriceLines`

PriceLines is the catalog the credit gate prices one call of capability against: per_web_search for a search, per_request for a fetch. Nil when the capability carries no price.

### `ParseWebSearchSettings`

ParseWebSearchSettings reads and validates a web search provider's metadata. The error names the offending key and never echoes a value that could be a secret (none of these can be, but the habit is cheap).

- `if s.SupportsFetch, err = parseFlag(get(MetadataWebSearchSupportsFetch), kind != ProviderSerper); err != nil {`: Serper's page fetch has no public reference; it is off until an operator turns it on.
- `if kind == ProviderExa && s.MaxResults > 10 {`: Exa bills every result above ten on top of the search price, which the single per-search price cannot express; above ten the price would be a guess.

### `microPerUnitPer1K`

microPerUnitPer1K is how many micro-USD one call costs per USD of the per-thousand price: $1 per 1,000 calls is $0.001 a call, 1,000 micro-USD.

### `parsePricePer1K`

parsePricePer1K turns a USD-per-1,000-calls decimal into the micro-USD price of one call. It must be exact: a price that is not a whole number of micro-USD per call is refused rather than rounded.

### `validateWebSearchProvider`

validateWebSearchProvider holds a provider's kind, category and metadata to the web search rules: a web search kind is always in the web search category, and a web search provider's settings must parse.

### `ProviderService.clearOtherWebSearchDefaults`

clearOtherWebSearchDefaults keeps each default flag on one provider: when p was saved as the default for a capability, every other web search provider loses that flag. Two defaults would make an unnamed call's provider (and so its price) depend on row order.
