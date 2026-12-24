# tokevo-services/services/core/internal/domain/catalog/model: tests

## admission_rate_test.go

### `TestModelKeyRateAndAdmissionBillable`

The model-wide rate is the per-unit maximum over the active rows of the key, whatever their provider or paused state; inactive rows do not count. An offering with a price of its own is admitted at it, one with none at the rate.

## bare_model_index_test.go

### `TestBareIDIndexBlocksCaseVariantsOfUnnamespacedIDs`

A case variant of a catalog id of its own never reaches another vendor's model: the exact step matches only the stored spelling, so the bare step must answer nothing for it.

### `TestBareIDIndexRebuildsAreKeyedByCatalogVersion`

A request that saw a catalog write never joins a rebuild that began before it, and that older rebuild, finishing late, never replaces the newer index.

- `return []string{"openai/gpt-6-astra"}, nil`: read before the write
- `NoteCatalogWrite()`: "openai/gpt-7" lands while the first read is in flight

### `TestBareIDIndexLoadsOncePerVersionAndTTL`

- `for _, bare := range []string{"", "  ", "openai/gpt-6-astra"} {`: Namespaced and empty ids never need the index.

### `TestBareIDIndexRebuildIsSharedAndOutlivesACancelledWaiter`

A rebuild belongs to no single request: a waiter that gives up returns its own ctx error, the load carries on under its own deadline, and callers that arrive meanwhile share it instead of loading again.

### `TestBareIDIndexScopesPinnedFamiliesToTheirVendor`

The dialect families keep only their own vendor; other bare ids keep every vendor, and the caller decides ambiguity.

## billable_units_test.go

### `TestPricesRequiredUnits`

A price is billable only when it carries every unit admission requires of the requests the offering serves, never because it carries some line, and the dialect is the offering's own, never read off its price.

- `"text: required units and an unknown one":   {ServedText, lines(Per1KPromptTokens, Per1KCompletionTokens, "...`: The ceiling refuses a whole price that carries a unit this build cannot price, so the required units beside it price nothing.

### `TestBillableJudgesTheServedDialect`

An offering is judged for the dialect it serves: a text model priced per_image only is not billable, an image model priced per_request only is.

- `voice := &ProviderModel{ProviderOriginalModelID: "gpt-realtime", Pricing: Pricing{Lines: []PriceLine{`: A realtime model priced on text lines alone is refused by realtime admission, so it is not billable either.
- `seconds := Pricing{Lines: []PriceLine{{Unit: Per1KAudioInputSeconds, Amount: 1, Currency: "USD"}}}`: Realtime Whisper is admitted as a transcription (audio seconds), so a seconds rate alone makes it billable and the Realtime token set does not.

### `TestServedDialectAt_DurationPriceIsTranscription`

TestServedDialectAt_DurationPriceIsTranscription: a model whose id names no dialect (nova-3) is a transcription model when its price bills audio seconds, the unit the transcription endpoint admits it on, and the voice listing reads the same rule; a text price keeps it text.

### `TestAdmissionBillable_DialectIsTheOfferingsOwn`

TestAdmissionBillable_DialectIsTheOfferingsOwn: the dialect is decided by the offering itself, its own price or, when it has none, the rows of its own upstream id; the key's combined rate only prices the units. An unpriced nova-3 next to a per-second nova-3 row of another provider is a transcription offering and billable; an unpriced chat-x under a key where only nova-3 carries a per-second rate stays text and unpriced.

- `noIDPriced := &ProviderModel{ID: 4, Active: true, ProviderID: 4, ModelPublicID: "speech", Pricing: seconds}`: Two rows with no upstream id share no upstream evidence: an empty id is not "the same upstream", so the per-second row's tariff does not make the unpriced one transcription.

## catalog_sync_test.go

### `idsOnly`

idsOnly is the shape of an upstream /v1/models entry that carries no limits — Model Router's lists id, object, owned_by and created, nothing else.

### `catalogsByPublicID`

catalogsByPublicID answers the two calls a catalog sync makes; every other repository method is the embedded nil interface and would panic.

### `TestPlanOfferingSyncIgnoresARowNamingAnotherUpstreamID`

The discovered rows and the offerings are read separately. When an admin remap from m-v1 to m-v2 commits between the reads, the older read still maps the m-v1 row to the offering the newer read shows forwarding m-v2: that row's listing is not the offering's evidence. m-v1's reported price is not planned for it, and m-v1's absence is no miss of an offering whose own id, m-v2, is listed.

- `remapped := &ProviderModel{ID: 8, ProviderOriginalModelID: "gpt-4o-2024-05-13", ModelPublicID: "gpt-4o"}`: A remapped offering no discovered row maps to misses once its stored upstream id is gone, although another listed entry normalizes to its model key; a row with no stored id still falls back to that key (offeringListed, the legacy rule).
- `fresh := []DiscoveredModel{{ID: 2, UpstreamModelID: "m-v2", ProviderModelID: &id, ReportedPrice: price}}`: A row naming the offering's own id is its evidence, as before.

## discovery_build_test.go

### `TestCatalogFromDiscoveredBoundsTheListingText`

A draft prefilled from a discovered row copies the listing text bounded to model_catalogs' columns: a 256-character display name is cut to 255 characters on a rune boundary, the family to 128, NUL bytes and invalid UTF-8 are dropped from the text columns, and a name with nothing storable left is empty, for CreateModel to derive.

- `raw, err = json.Marshal(map[string]any{"id": "acme/blank", "display_name": "\x00 "})`: A name with nothing storable left is left for the caller to derive.
- `b := &ModelCatalog{Family: strings.Repeat("f", 200), Extras: map[string]any{"x": "a\x00"}}`: The family is bounded to its varchar(128).

## jev_test.go

### `TestApplyProviderKindDefaults_JevFillsPricingAndLimitsOnly`

- `if out[0].Raw["description"] != "upstream text" {`: Nothing upstream stated is overwritten.
- `pricing, ok := out[0].Raw["pricing"].(Pricing)`: The gaps are filled with the published figures.
- `if _, touched := in[0].Raw["pricing"]; touched {`: The input slice is not mutated.
- `pm := buildProviderModelFromRaw(&Provider{ID: 1, Kind: ProviderJev}, nil, out[0])`: The whole row round-trips through the provider-model builder as priced.

## listing_catalog_test.go

### `listingCatalogRepo`

listingCatalogRepo answers FindByIDs. A catalog missing from the map is what a soft-deleted one looks like: the read skips it.

### `TestListActiveProviderByIDs_HidesRowsOfInactiveOrDeletedCatalogs`

/v1/models reads ListActiveProviderByIDs. A row whose catalog was switched off through PATCH (which does not cascade) or soft-deleted must not be listed.

### `TestListActiveProviderByIDsWithCatalogs_ReturnsListedCatalogs`

The WithCatalogs read hands back exactly the listable catalogs it filtered by, so /v1/models can publish their capabilities without a second read.

## model_alias_test.go

### `fakeModels`

fakeModels answers Count with the number of known ids matching the filter.

### `fakeModels.FindByFilter`

FindByFilter returns one row per known id in the filter's ModelPublicIDs, whatever its active state, which is how the repository answers it.

### `TestValidateAlias`

- `{"tokevo/auto", false},`: the auto-routing virtual model

### `TestModelAliasService_ListMarksAliasesShadowedByAModelID`

A provider sync can later add a model whose id is an existing alias; Set cannot see that coming, so List is where it surfaces for the admin.

### `TestModelAliasService_AliasesByModelDropsShadowedAliases`

The listing drops a shadowed alias: resolution stops at any exact-id row, inactive ones included, so listing the alias would name the wrong model.

- `svc := newModelAliasServiceWith(repo, fakeModels{ids: []string{"acme/model", "acme/other", "acme/synced-lat...`: acme/synced-later exists only as an (inactive) provider_models row.

### `TestModelAliasService_ShadowedAliasIsWarnedOnce`

AliasesByModel runs on every GET /v1/models. A shadowed alias is warned about once, not on every poll; the admin list's flag carries it after that.

## model_catalog_capabilities_test.go

### `upstreamModel`

upstreamModel builds a chat.Model whose Raw payload mirrors what a provider's GET /v1/models actually returns.

### `TestCapabilityFlags_FromUpstreamCapabilitiesObject`

TestCapabilityFlags_FromUpstreamCapabilitiesObject covers the regression that motivated this file: a provider advertising {"capabilities":{"vision":true,"function_calling":true}} was synced with every supports_\* flag false, because the only signals read were the OpenRouter-style architecture.input_modalities / supported_parameters, which such servers never emit. supports_tools was additionally never assigned at all, so it took Go's zero value and overrode the column's `default:true`.

### `TestCapabilityFlags_MissingOrMalformed`

- `if got["vision"] {`: Must be safe to index without a nil-map panic.

### `TestResolveToolSupport`

TestResolveToolSupport pins the precedence rule: explicit provider metadata wins in either direction; the upstream hint is only a fallback when the key is absent. Without that, setting tool_support=false to deliberately disable tools would be silently overridden by the upstream advertisement.

### `TestBuildCatalog_ToolsNoLongerDefaultFalse`

TestBuildCatalog_ToolsNoLongerDefaultFalse is the end-to-end shape of the bug: the exact upstream payload from the Tokevo LLM proxy, with a provider whose metadata says tool_support=true, must produce supports_tools=true and supports_images=true — and must list tools/tool_choice as supported params.

### `TestBuildCatalog_NoSignalsUnchanged`

A provider that says nothing and an upstream that advertises nothing must stay exactly as before this change — no capability inflation.

## model_llmkey_test.go

### `TestNormalizeModelKey_BareSelfHostedIDStaysAddressable`

TestNormalizeModelKey_BareSelfHostedIDStaysAddressable is the regression guard for the relay-backed self-hosted catalogue. A custom provider that advertises a bare model id whose family matches no known vendor used to be rewritten to "unknown/\<id>", which made it unreachable: /v1/models advertised "unknown/tokevo-1-preview" while a caller could only ask for the id the upstream actually serves.

### `TestNormalizeModelKey_RecognizedVendorsUnchanged`

TestNormalizeModelKey_RecognizedVendorsUnchanged pins the behavior the fix must NOT alter: an id that already carries an owner keeps it, and a recognized family still gets its brand vendor. These are the shapes every existing provider_models row in a deployed database was built from.

### `TestNormalizeModelKey_EmptyInput`

TestNormalizeModelKey_EmptyInput keeps the existing empty-string contract.

## model_llmkey_vendor_test.go

### `TestNormalizeModelKeyCustomGatewayIDs`

Ids a gateway in front of several vendors (CLIProxyAPI, Bedrock Mantle) lists on a custom provider: each gets one canonical "vendor/model" key.

- `"minimax.minimax-m2.5":         "minimax/minimax-m2.5",`: dotted "vendor.model" (Bedrock style)
- `"deepseek-flash":  "deepseek/deepseek-flash",`: family inference for vendors that used to stay bare

### `TestNormalizeModelKeyO1IsAFamilyNotASubstring`

"o1" inside another vendor's id is no OpenAI model any more.

## offering_pricing_test.go

### `TestRouteOrderSelect`

TestRouteOrderSelect pins the rule: the admins' order picks the offering, a missing position comes after every number, and ties fall back to the legacy selection in the candidates' own (id) order.

## offering_test.go

### `TestCapDiscoveredRaw`

- `` require.JSONEq(t, `{"truncated":true,"bytes":10}`, string(CapDiscoveredRaw(1, "m", small, MaxDiscoveredRawB... ``: Short text that PostgreSQL stores larger than the cap is capped too.

## pricing_hash_test.go

### `TestPricingHashMatchesPricingVersionOf`

The golden values were produced by billingceiling.PricingVersionOf before the canonical-lines hash moved into domain/catalog/model. A pricing version is recorded on every billing attempt, so the move must not change one byte.

- `reordered := []domainmodel.PriceLine{lines[3], lines[2], {Unit: domainmodel.Per1KPromptTokens, Amount: 3000...`: Order and an omitted USD currency do not change the hash.

## provider_key_test.go

### `keyStore`

keyStore records what reached the auth service.

## provider_model_service_test.go

### `pausedLookupRepo`

pausedLookupRepo serves a fixed set of offerings and applies the parts of ProviderModelFilter the lookups use. The embedded nil interface makes any other call panic.

### `TestActiveLookupsDropPausedOfferings`

A paused offering takes no new traffic, so every active lookup drops it.

### `TestInactiveLookupsKeepPausedOfferings`

The IncludingInactive lookups deliberately see rows that cannot take new traffic, paused ones included.

### `storageOrderRepo`

storageOrderRepo returns rows in storage order, as PostgreSQL does for a query with no ORDER BY, and in id order only when the lookup asks for it.

### `TestFindByModelKeyKeepsStorageOrder`

The analytics estimator prices at the first priced row FindByModelKey returns, so that lookup keeps main's unordered query: the rows come back in the database's order, never re-sorted by id.

### `TestBareAndExactKeyLookupsBreakTiesInTheGuardsOrder`

Two offerings of "acme/m" tie on the lowest price; only the lower id, 1, prices every unit text admission requires. The catalog checks judge the tie in id order (RoutedOffering) and so does inference on the exact key. A bare "m" must select the same offering however the rows are stored, not the incomplete 2 stored first.

## provider_service_inbox_test.go

In-memory fakes for inbox-mode sync. Each embeds its interface, so a method the sync must not call panics.

### `inboxDiscovery.ignoreOnMap`

ignoreOnMap ignores that upstream row just before sync maps it, as an admin acting between sync's read and its write would.

### `inboxDiscovery.listed`

listed counts ListByProvider calls; sightings records each ListSightings query.

### `inboxDiscovery.ListSightings`

- `out = append(out, DiscoveredModel{ProviderID: d.ProviderID, ProviderModelID: d.ProviderModelID,`: Only the columns the repository selects.

### `inboxOfferings.onKeyLock`

onKeyLock, when set, runs once inside the first LockByModelKey call, as a write committed just before sync took the lock would.

### `inboxCatalogs.onLock`

onLock, when set, runs once inside the first LockForUpdate call, as a write committed just before sync took the lock would.

### `inboxCatalogs.lockErr`

lockErr fails LockForUpdate of the given model, as a failing group.

### `inboxStamps`

inboxStamps claims like the database: by the gap since the last claim, on a clock the test moves. last is every sync's stamp, counted the claims'.

### `inboxTx.afterCommit`

afterCommit, when set, runs after each successful fn: the commit.

### `newInboxFixture`

newInboxFixture has one live model, acme/alpha (id 1), and two active providers: the one syncing (id 1, kind custom) and another (id 2).

### `legacyPrice`

legacyPrice is the legacy price fixture offerings carry, so each is billable.

### `inboxFixture.offering`

offering adds an offering of the fixture's model on provider, with a legacy price.

### `inboxFixture.sync`

sync runs a full sync an hour after the previous one.

### `TestInboxSyncPublishesNothing`

- `require.Len(t, f.prices.costs, 1)`: The only cost is the synced one for the mapped row; no sell price exists (the fake would panic on AppendSell).

### `TestInboxSyncLinksOnlyTheExactUpstreamID`

A listed row links only to the offering whose upstream id is its own. A row with another upstream id that normalizes to the same key is a replacement: it stays in the inbox, unmapped, and no offering is created for it, whatever order the rows come in.

### `TestInboxSyncLinksTheExactStoredIDOverAPaddedOne`

Two offerings' stored ids trim to the listed id, one stored exactly as it: auto-link maps the row to the exact one, whatever order they were read in.

### `TestInboxSyncLeavesAReplacementUpstreamIDForExplicitMapping`

The provider replaced the upstream id of its only offering of a key: the replacement is not linked to the old offering, which keeps missing.

- `replacement := "ACME/ALPHA-V1"`: The replacement normalizes to the old offering's key.
- `created := f.sync(t, listing(replacement, "other"))`: On the first inbox sync the replacement is never linked to the old offering.
- `f.sync(t, listing("alpha-v1", "other"))`: Once the old id has its own row, the replacement's sightings never count for it: it misses.

### `TestInboxSyncSkipsAnExactMatchRenamedBeforeTheLock`

A draft renamed after sync read the catalog but before it took the lock is not given an offering under its old public id.

### `TestInboxSyncDropsAMissANewerSyncSaw`

A newer sync that listed the offering after this sync planned a miss voids the miss: the count it reset is not incremented from zero.

- `f.catalogs.onLock = func(*inboxCatalogs) {`: Between this sync's plan and its write, a newer sync lists the model, stamping the row with its later listing time and resetting the count.

### `TestReviewInboxNewerSameKeyReplacementDoesNotCancelMiss`

A newer sighting of another upstream id normalizing to a remapped offering's model key does not cancel the offering's planned miss: the freshness check accepts the evidence presence does (offeringListed), the stored upstream id exactly. A newer sighting of that exact id still does.

- `f.sync(t, listing("other", "acme/alpha"))`: No row maps to pm; "acme/alpha" normalizes to its key but is another upstream id, so pm misses and the entry waits in the inbox.
- `f.catalogs.onLock = func(*inboxCatalogs) {`: A newer sync sights the same-key replacement before this sync writes.

### `TestSightingQueryNamesThePresenceRulesInputs`

sightingQuery asks for exactly what offeringListed compares: the trimmed stored upstream id; with no stored id, the raw model key as an upstream id and as a suggested key. Every row the rule counts is read.

### `TestSightedAfterUsesThePresenceRule`

sightedAfter counts a newer row only by offeringListed's rule: the stored upstream id exactly, a row mapped to the offering included; the model key only for an offering with no stored upstream id.

### `TestInboxSyncStaleSightingKeepsANewerMissAndPause`

A sync that listed the offering but stalled before its write, while a newer full sync that omitted it recorded the second miss and paused it, neither resumes it nor clears the count.

- `f.catalogs.onLock = func(*inboxCatalogs) {`: Between this sync's listing and its lock, the newer sync applies the second miss and pauses the offering at its later listing time.
- `past := time.Now().UTC().Add(-time.Minute)`: A sighting newer than the pause resumes it.

### `TestInboxSyncStaleSightingLeavesTheCountToANewerSighting`

A sighting older than the offering's latest one leaves the miss count to the newer sync that saw it.

### `TestInboxSyncDropsAPriceANewerSyncReported`

A newer sync that listed the offering at another price after this sync read its listing wins: this sync's older price is not appended after it.

- `f.catalogs.onLock = func(*inboxCatalogs) {`: Between this sync's listing and its lock, a newer sync lists the offering at 2 and appends that price.

### `TestInboxSyncSkipsAnOfferingRemappedBeforeTheLock`

An admin remap of the offering to another upstream id between this sync's plan and its lock voids the plan: the old id's reported price is not stored as the new id's synced cost, and its sighting neither resets the miss count nor resumes a sync pause.

### `TestInboxSyncNeedsABillableReplacementToPause`

An eligible sibling with no legacy price is admitted at the model-wide rate of its key (AdmissionBillable, ModelKeyRate), which a paused row still feeds: with the missed offering's complete price in that rate, the sibling is billable and the pause goes through. With the missed offering priced for prompts only, the rate is incomplete, the sibling no replacement, and the offering is kept running with an alert.

### `TestInboxSyncNeedsEveryRequiredUnitPricedToPause`

A sibling priced for prompts only is no replacement either: text admission refuses a request whose catalog has no completion-token rate.

### `TestInboxSyncCountsMissesOnlyOnAFullNonEmptySync`

- `f.sync(t, nil)`: An empty list counts nothing.
- `selected := []string{"other"}`: A selected subset counts nothing.
- `f.sync(t, listing("other"))`: A failed list fetch never reaches sync, so it counts nothing either; a full, non-empty list that omits the model counts one miss.

### `TestInboxSyncInvalidatesAfterACommittedCostWhenALaterGroupFails`

A group that appended a synced cost clears the pricing caches once it commits, so a later group's error, which fails the sync, cannot leave the committed cost behind stale caches.

- `f.catalogs.lockErr = map[uint]error{beta.ID: errors.New("lock failed")}`: alpha's listed group appends a cost and commits; beta's miss group, processed after every listed group, fails.

### `TestInboxSyncInvalidatesRoutingAfterAPauseOrResumeCommits`

A committed pause or resume advances the catalog version and clears the pricing caches after commit, so a resolution cached between the repository's in-transaction bump and the commit is not reused.

### `TestInboxSyncResumesAnOfferingStoredWithSurroundingSpaces`

A discovered row matches its offering by the trimmed stored upstream id, as offeringListed reads it: an offering stored as " m0 " whose row "m0" is listed again gets its count reset and its missed-syncs pause resumed.

- `row.ProviderModelID = &id`: an admin mapped the listing to the offering

### `TestInboxSyncNeverPausesTheLastEligibleOffering`

- `f.offering(f.other, "acme/alpha", false)`: The other provider's offering is inactive: not eligible.
- `f.offerings.rows[2].Active = true`: An inactive provider makes the other offering ineligible too.
- `f.other.Active = true`: With another eligible offering it pauses.

### `TestInboxSyncNativeFeedBecomesReportedPriceAndSyncedCost`

- `f.offerings.rows[pm.ID].Active = true`: A model dropped from the price feed is still upstream: native sync counts no missed syncs, however often it runs.

### `TestLegacySyncCreatesLiveModels`

Legacy sync creates the catalogs it serves as live models.

### `counterValue`

counterValue reads a counter without prometheus/testutil, which is not a module dependency.

### `TestInboxSyncCountsOneMissPerGap`

Overlapping full syncs (replicas, a restart, an admin sync next to the cron) count one missed sync per gap, not one per sync.

- `for i := 0; i < 3; i++ {`: Three more syncs within half the interval: no more misses, no pause.
- `f.stamps.clock = f.stamps.clock.Add(time.Minute)`: An unclaimed sync still resets a listed offering's count.

### `TestInboxSubsetSyncsDoNotSuppressMissCounting`

A selected-subset sync just before each full sync does not postpone the full sync's miss count: only a qualifying sync claims it, so the missing offering still reaches the pause threshold.

### `TestInboxSelectionSyncResetsListedCounts`

A selected-subset sync resets the counts of the models it lists.

### `TestInboxSyncKeepsAnAdminIgnore`

Sync never maps a row an admin ignored after sync read it.

### `TestInboxSyncSetsTheAtRiskGauge`

The at-risk gauge holds, per provider, the last eligible offerings the latest miss-counting sync left running.

### `TestInboxSyncCountsMissesForAnOfferingWithNoDiscoveredRow`

An offering the provider stopped listing before inbox sync first ran has no discovered row, yet a counted full sync still counts its misses and pauses it once a same-key offering can serve; a native (uncounted) sync never does.

- `_, err := f.s.SyncProviderModelsWithOptions(context.Background(), f.provider, f.s.ListingStart(), listing("...`: Within the debounce gap a second sync counts nothing.
- `kept := f.offering(f.provider, "", true)`: An unmapped offering with no stored upstream id falls back to its model key, which is listed, so it is not missed. One forwarding a stored upstream id that is gone is missed although an entry normalizing to its model key is listed: requests go to the stored id (offeringListed, the legacy rule).

### `TestInboxSyncKeepsTheLastOfferingOfEachModelKey`

The only offering of one model key is never paused for missed syncs just because the same model has an eligible offering under another key: inference resolves by key.

- `f.offering(f.other, "acme/alpha", true)`: A same-key offering lets it pause.

### `TestInboxSyncPausesOnlyWhenTheNextRoutedOfferingIsBillable`

A missed offering is paused only when the offering routing would then select for its key (RoutedOffering) is billable. With the cheapest complete offering gone, routing selects the next cheapest, priced for prompts only, and admission refuses its text requests without trying the dearer complete third one: no pause, and the at-risk gauge counts it.

- `f.offerings.rows[next.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 9, Currenc...`: Priced above the complete backup, the prompt-only offering is not selected: the pause goes through.

### `TestInboxSyncPausesAMissedOfferingThatServesNothing`

An offering that serves nothing (here inactive) is no routing candidate (RoutedOffering selects among eligible offerings only), so pausing it cannot change what routing selects: a lone inactive offering missed GoneAfterMissedSyncs times is paused, without the routed-replacement check and without an alert.

### `TestInboxSyncResumesOnlyWhenTheRoutedOfferingStaysBillable`

A listed offering paused for missed syncs is resumed only when routing then still selects a billable offering for its key. Cheaper and priced for prompts only, it would take the selection from a complete sibling: it stays paused, with an alert. On a key with no billable selected offering before, it resumes.

- `f.offerings.rows[sibling.ID].Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 3, Curr...`: The sibling loses its completion rate: the key had no billable selected offering, so the resume breaks nothing and goes through.

### `TestInboxSyncSkipsALinkWhenTheRawStoredIDChangedBeforeTheLock`

The locked reread compares the raw stored id with the one read before the lock: a remap that changed it, even to a value that trims to the same id, leaves the row for the next sync rather than linking on a stale read.

### `TestInboxSyncSkipsALinkToAnOfferingRemappedBeforeTheLock`

Sync links a listed row to the offering forwarding its upstream id under the model's lock, rereading the offering there: an admin remap committed between sync's read and the lock moved the offering to another upstream id, so the row is left unmapped rather than credited to it.

- `f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha"`: Unchanged under the lock, the row links.

### `TestInboxSyncSkipsALinkToAnOfferingMovedBeforeTheLock`

The upstream id alone does not decide the link: an offering that, read again under the model's lock, still forwards the row's upstream id but now carries another model key, or belongs to another model, is not linked.

### `TestInboxSyncLinksAModelLessOfferingUnderTheKeyLock`

An offering with no model is linked under the model-key lock the admin service takes for it (LockByModelKey), rereading it there: a remap committed before that lock is seen, and the row is left unmapped.

- `f.offerings.rows[pm.ID].ProviderOriginalModelID = "acme/alpha"`: Unchanged under the lock, the row links.

### `TestInboxSyncOlderSightingKeepsANewerFirstMiss`

An older listing that names the offering finishes after a newer full sync that omitted it applied the offering's first miss: the newer sync runs to completion while the older one waits for the model lock. The miss recorded its listing time (LastMissListedAt), so the older sighting does not reset it, and the next miss pauses the offering.

- `older := clock.Add(time.Hour)`: The older sync lists acme/alpha at older; before it takes the model lock, the newer sync lists only "other" at newer and applies the miss.
- `clock = newer.Add(time.Hour)`: The next full sync omits it again: the second consecutive miss pauses.
- `clock = clock.Add(time.Hour)`: A listing newer than the last miss resets and resumes it.

### `TestInboxSyncDelayedOlderListingKeepsNewerMissesAndPause`

A provider produces a listing naming the offering but its response is delayed; meanwhile another replica fetches two newer listings that omit it, recording a miss and then the pause. The delayed response is processed last, on a later clock, yet it is as old as its fetch's start (ListingStart, read before the fetch): it neither resets the newer misses nor resumes the pause.

- `delayedListedAt := f.s.ListingStart()`: the delayed fetch starts here
- `clock = clock.Add(time.Minute)`: The delayed response arrives now, after both.

### `TestInboxSyncRequiresTheListingStart`

A sync without its listing's start time is refused before it writes.

### `TestInboxSyncSkipsIDsPostgresCannotStore`

Ids PostgreSQL cannot store, with a NUL byte or invalid UTF-8, are left out one by one; the valid ids of the listing are still recorded.

### `TestInboxSyncDropsAReportedPriceJSONBCannotStore`

A reported price is validated apart from the raw payload: a pricing line whose unit holds U+0000 is dropped (jsonb cannot store it), while the listed model, with a valid id, is still recorded with its raw payload, and the other models of the listing keep their prices.

### `TestInboxSyncStaleSightingQueryIsScopedToTheGroup`

The stale-sighting recheck reads only the rows naming the group's offerings (ListSightings), never every discovery row of the provider once per model group: a sync reads the provider's rows once, before planning, and each group's query names only that group's offering ids, upstream ids and keys.

### `inboxFixture.fallbackKey`

fallbackKey sets up the bot's key for N1: an eligible unpriced offering on the other provider, and an active row of another model on a disabled provider serving the same key with rate, the model-wide rate admission charges the unpriced offering (ModelKeyRate). It returns the unpriced offering and the disabled-provider row.

### `TestInboxSyncResumeJudgesTheModelKeyFallbackRate`

Resume is judged at the price admission charges (AdmissionBillable): the key is served by an unpriced offering billed at the complete model-wide rate a disabled-provider row of another model supplies. Resuming the prompt-only offering would make it the routed winner (a priced offering beats an unpriced one), unbillable on its own price: it stays paused with an alert. With the rate incomplete the key had no billable routed offering, so it resumes.

- `source.Pricing = Pricing{Lines: []PriceLine{{Unit: Per1KPromptTokens, Amount: 5, Currency: "USD"}}}`: Without a completion rate anywhere on the key, nothing billable was routed before: the resume breaks nothing and goes through.

### `TestInboxSyncPauseJudgesTheModelKeyFallbackRate`

The miss pause is judged the same way: with the missed offering gone, routing selects the unpriced offering, billed at the model-wide rate (AdmissionBillable). Complete, the pause goes through; prompt-only, the offering is left running with an alert.

### `TestInboxSyncBoundsTheExactMatchListingText`

An exact-match offering copies its display name and category from the listing entry: cut to their columns on a rune boundary (storableText), NUL bytes and invalid UTF-8 dropped, and provider flags holding a NUL dropped, so a long or malformed entry no longer aborts the sync.

- `require.Empty(t, storableText("\x00 \xff", maxOfferingDisplayNameLen))`: A name with nothing storable left falls back to the model's.

### `inboxFixture.sharedKeyModel`

sharedKeyModel adds a second live model, acme/alpha-alt (id 2), and an offering of it on a third provider serving the fixture model's key "acme/alpha" at price, as legacy sync leaves two catalogs of one key.

### `TestInboxSyncPauseChecksEveryCatalogServingTheKey`

The bot's scenario: the missed offering costs 1, its billable sibling of the same model 9, and another listed catalog's prompt-only offering of the same key 5. Inference would select the 5-rate offering, which admission refuses for text, so the automatic pause is skipped with an alert; before, sync read only its own catalog's offerings and paused. Sync locks both models, in ascending id. With the other catalog retired, its offering is no candidate and the pause goes through.

### `TestInboxSyncResumeChecksEveryCatalogServingTheKey`

The same candidate set judges a resume: resuming a cheap prompt-only offering would take the key from another catalog's billable one.

### `TestInboxSyncRetriesAGroupWhenAModelJoinsTheKey`

A model that starts serving the group's key while sync takes its locks is a lock it did not take: the group is run again, locking it in order, and its offering then counts in the decision.

### `TestInboxSyncPausesAMissedOfferingOfARetiredModel`

A retired model's offering is no routing candidate (inference hides its catalog), so pausing it for missed syncs changes no routing: the lone offering is paused at GoneAfterMissedSyncs without an alert, as an inactive one is.

### `inboxFixture.offeringsRule`

offeringsRule makes the fixture's sync run under PRICE_SOURCE=offerings, with problems naming the offerings that cannot be priced from their versions.

### `TestInboxSyncUnderOfferingsDoesNotPauseOntoAnUnpricedSibling`

TestInboxSyncUnderOfferingsDoesNotPauseOntoAnUnpricedSibling: the missed offering is the key's only one priced from its versions; its eligible sibling has no cost version, so inference would not route to it (D-6a1). Sync alerts instead of pausing. Once the sibling is priced, the pause goes through.

### `TestInboxSyncUnderOfferingsPausesAnUnpricedOfferingBesideAnUnpricedSibling`

TestInboxSyncUnderOfferingsPausesAnUnpricedOfferingBesideAnUnpricedSibling: pausing an offering that is not priced changes no priced route, so the rule above does not hold it back while the key keeps an offering.

### `TestInboxSyncUnderOfferingsResumesOnlyAPricedOffering`

TestInboxSyncUnderOfferingsResumesOnlyAPricedOffering: once prices come from offerings, a resume that makes an offering routable needs it priced from its own versions; its legacy price, billable here, does not count.

### `TestInboxSyncUnderOfferingsPausesWithoutReadingTheLegacyColumn`

TestInboxSyncUnderOfferingsPausesWithoutReadingTheLegacyColumn: the sibling's legacy price prices prompts only, which the legacy rule takes for no billable replacement; under offerings it is priced from its versions, so the missed offering is paused. The last routable offering still is not.

## provider_service_test.go

### `TestShouldAutoEnableProviderModel`

TestShouldAutoEnableProviderModel is the regression guard for the auto-enable gate. It was deleted once, while an external LLM proxy owned model resolution and provider_models.Active genuinely could not affect routing. Every inference endpoint resolves through provider_models again, so dropping it now would let a single provider sync silently expose every model an upstream advertises.

### `TestModelsRemovedUpstream`

TestModelsRemovedUpstream covers the other half of the same safety net: a provider_model whose upstream model was renamed or deleted must be deactivated, or it stays Active and keeps being selected for real inference traffic.

- `nil,`: defensive: repositories can hand back a nil element
- `t.Run("an empty snapshot marks every active model as removed", func(t *testing.T) {`: The dangerous case the caller's snapshot ordering protects against: if a selection-narrowed list were passed instead of the full upstream catalog, every unselected model would look deleted.
- `t.Run("a listed upstream id keeps an explicitly mapped offering", func(t *testing.T) {`: An explicit mapping routes under a public id that differs from the normalized upstream key; its exact upstream id being listed keeps it.
- `t.Run("a missing stored upstream id is removed although its key is listed", func(t *testing.T) {`: A remapped offering forwards its stored upstream id. Once that id is gone it is missing, even though another listed entry normalizes to its model key: the creation loop skips the existing key, so nothing would ever replace the id requests are forwarded to.

## provider_upstream_headers_test.go

### `TestProviderUpstreamHeadersAreValidatedBeforeAnythingIsStored`

- `_, err := s.RegisterProvider(ctx, RegisterProviderInput{Name: "Anthropic", Vendor: "anthropic",`: The repository and key store are nil: reaching them would panic, so a clean validation error proves nothing was written first.

## reference_price_test.go

### `TestReferencePriceMatchesOnlyTheNamedModel`

- `{ProviderOpenAI, "gpt-4o-2024-11-20", 0},`: A dated or smaller sibling can cost something else: no suggestion.
- `{ProviderGroq, "llama-3.3-70b", 0},`: Hosts set their own prices for other companies' models.

## resolution_cache_test.go

### `TestResolutionCacheTTLIsWithinTheAgreedWindow`

- `if ResolutionCacheTTL < 30*time.Second || ResolutionCacheTTL > 60*time.Second {`: The agreed window is 30-60 s. Longer hides an admin's change on other replicas for longer; the admin copy promises about half a minute.

### `TestPutRefusesAResolutionReadBeforeAWrite`

- `NoteCatalogWrite()`: a write lands while the lookup runs

### `TestResolutionCacheIsBounded`

- `c.Put("x", false, CatalogVersion(), Resolution{Miss: ResolutionNoModel})`: Overwriting a stored key never evicts.

### `TestResolutionMemoIsPerRequest`

- `MemoizeResolution(context.Background(), "a", false, found(1))`: no memo: a no-op
- `NoteCatalogWrite()`: the memo is the request's answer, whatever the cache does

## sync_exclude_test.go

### `TestExcludeSyncedModelsDropsEffortVariants`

- `if len(ExcludeSyncedModels(&Provider{}, in)) != 4 {`: No pattern, or one that no longer compiles: nothing is excluded.

### `TestModelsRemovedUpstreamSparesKeptOfferings`

Legacy sync never deactivates a kept offering the listing omits.

## upstream_model_test.go

### `TestUpstreamModelID_PrefersTheProviderOriginalID`

The provider's own id is authoritative, whatever it looks like.

- `pm.ProviderOriginalModelID = "antigravity/gemini-4-carbon-medium"`: An explicitly configured namespaced upstream id is kept as written.

### `TestUpstreamModelID_StripsSyntheticVendorForBareIDProviders`

A row with no provider id must not send the vendor namespace this catalog synthesises upstream: a custom provider standing in for the native APIs only knows the bare id.

- `{"openrouter keeps namespace", ProviderOpenRouter, "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-...`: Aggregators keep the owner/model id: their API takes it.
- `{"unknown owner on custom", ProviderCustom, "acme/gemini-4", "acme/gemini-4"},`: A slash that is not a synthetic vendor stays put, even on a bare-id kind.

## virtual_model_test.go

### `catalogModels`

catalogModels answers Count for a fixed set of catalog ids.

### `TestVirtualModelIDMustNotCollide`

- `_, err := s.Create(ctx, VirtualModelInput{PublicID: "acme/low", Candidates: []string{"acme/high"}})`: A virtual model cannot be a candidate of another one.

### `TestLookupServesEnabledModelsFromACachedSnapshot`

- `repo.fail = true`: A failed refresh keeps the last snapshot.

## voice_model_test.go

### `TestIsVoiceModel`

- `priced("openai/gpt-live-transcribe"), priced("openai/gpt-realtime-whisper"), priced("openai/gpt-4o-realtime...`: Unpriced voice models are named by their upstream id.
- `{ModelPublicID: "acme/voice", ProviderOriginalModelID: "gpt-realtime-2.1"},`: A renamed public id: the upstream id still says what it is.
- `priced("openai/gpt-5.6-sol", Per1KPromptTokens, Per1KCompletionTokens, Per1KImageInputTokens),`: Image input alone does not make a model voice-only.
