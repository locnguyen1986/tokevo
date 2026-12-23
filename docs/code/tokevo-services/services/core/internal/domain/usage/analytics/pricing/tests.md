# tokevo-services/services/core/internal/domain/usage/analytics/pricing: tests

## cache_ttl_test.go

### `TestPriceOf_OneHourCacheWriteLine`

TestPriceOf_OneHourCacheWriteLine: a per_1k_cache_creation_1h_tokens line reaches the estimate rate, and its absence leaves the rate nil so 1h writes are estimated at the cache-creation rate.

### `TestDBSource_OneHourRateReachesTheAnalyticsEstimate`

TestDBSource_OneHourRateReachesTheAnalyticsEstimate: the 1h rate survives LookupWithBasis, the path tokenusage.ResolvePriceWithBasis prices the usage row's estimate through, and EstimateCost, the path the not-billed response estimate takes. Before, LookupWithBasis dropped it and every 1h write was estimated at the 5m rate even with a 1h line.

- `want := decimal.RequireFromString("0.05235")`: 1000 in, 500 out, 8000 writes of which 5000 are 1h, 2000 reads: 0.003 + 0.0075 + 3000x0.00000375 + 5000x0.000006 + 0.0006

## db_source_test.go

### `TestDBSource_LookupRoundTrip`

- `wantPrompt := decimal.NewFromFloat(0.000015)`: 15000 µUSD per 1K = 0.000015 USD per token

### `TestDBSource_MissIsUnpriced`

TestDBSource_MissIsUnpriced: no hardcoded table stands behind the catalog, so a well-known model with no catalog row is unpriced.

### `TestDBSource_NilServicePricesNothing`

TestDBSource_NilServicePricesNothing: a build with no catalog wired answers unpriced instead of panicking.

### `TestDBSource_ReadFailureIsNotCached`

TestDBSource_ReadFailureIsNotCached: a failed catalog read estimates at the fallback rate for that call only. Caching it would misprice every model for the whole TTL after a momentary blip.

### `TestDBSource_CachedInputWithoutALineCarriesThePromptRate`

TestDBSource_CachedInputWithoutALineCarriesThePromptRate keeps the estimate in step with a billed charge: no cache line means the prompt rate, a zero line means free.

### `TestDBSource_InactiveRowsAreSkipped`

- `if !got.PromptPrice.Equal(tokenusage.FallbackPrice.PromptPrice) {`: Inactive row ignored, so the model is unpriced: tokenusage.FallbackPrice.

### `TestSetCacheInvalidatorReplacesTheCallback`

A second registration replaces the first.

### `TestOnPricingUpdatedNilWithNothingRegistered`

With nothing registered OnPricingUpdated stays nil, so callers' nil checks keep working.

## generation_fence_test.go

### `gatedLookup`

gatedLookup serves the current price, and on demand holds one read after it has taken the price: reading is closed when it has, and the read returns only once release is closed. The price is guarded by mu.

### `TestALookupReadBeforeAnInvalidationDoesNotRefillTheCache`

TestALookupReadBeforeAnInvalidationDoesNotRefillTheCache covers both caches: a lookup that read the old price, then saw an invalidation (a price write committed and cleared the cache) before it stored its result, must not store it; the next lookup reads the new price. The interleaving is forced with channels, bounded at 30 s.

- `lookup.set(5000)`: The price write commits and invalidates while the lookup holds the old price.

## overlay_test.go

### `TestRowOverlayRepricesTheCatalogAndTheEstimate`

TestRowOverlayRepricesTheCatalogAndTheEstimate: with PRICE_SOURCE=offerings the admission catalog (LookupCatalog) and the analytics estimate (LookupWithBasis) read the rows' sell prices through the overlay, not provider_models.pricing.

## pricing_test.go

### `TestLookupUnknownUsesFallback`

TestLookupUnknownUsesFallback: with no catalog there is no other price to find, so an unknown model costs the fallback rate.

## readiness_test.go

### `fakeModels`

fakeModels returns its rows as they are, inactive and paused ones too, so a test sees that the check itself skips what inference cannot route.

### `fakeModels.FindByModelKey`

FindByModelKey returns every row of key, inactive and paused ones too, as the repository does.

### `unpricedInactiveRow`

unpricedInactiveRow is a row no inference route resolves, for any principal.

### `TestCheckReadiness_JudgesTheOfferingsAdmissionDialect`

TestCheckReadiness_JudgesTheOfferingsAdmissionDialect: a row is priced when admission can bound a request in the dialect the offering serves (domainmodel.AdmissionBillable), never by a text-token test alone. An image offering priced per image, as the go-live guard and Images admission accept it, and a transcription priced per audio second stay in service; a cache-only text price, which leaves the generation unpriced, and an empty one do not.

### `TestCheckReadiness_TranscriptionPricedPerSecondWhateverItsID`

TestCheckReadiness_TranscriptionPricedPerSecondWhateverItsID: an offering whose id names no voice model (a Deepgram nova-3) and whose price bills audio seconds only is what the transcription endpoint admits, so boot keeps it in service, also when it borrows that rate from a sibling of its key. A text offering with no token price is still unpriced: a per_request line alone does not bound a text request.

- `{ID: 2, PublicID: "nova-3-b", ProviderID: 1, ProviderOriginalModelID: "nova-3",`: Unpriced itself; admission charges it the key's per-second rate.

### `TestCheckReadiness_AnotherUpstreamsPerSecondRateDoesNotPriceText`

TestCheckReadiness_AnotherUpstreamsPerSecondRateDoesNotPriceText: under one key, an unpriced nova-3 row borrowing its own upstream's per-second rate is ready, while an unpriced chat-x row whose key rate carries only nova-3's per-second line is a text offering with no token price and is deactivated: another upstream's tariff never chooses the dialect.

### `TestCheckReadiness_FlagsOnlyServableModels`

TestCheckReadiness_FlagsOnlyServableModels. A model under a disabled provider cannot be reached, so no request can be mispriced through it, and flagging it is the kind of false positive that gets a boot gate switched off.

- `unpriced(2, "some-disabled-model"),`: Under provider 2, which is NOT active.

### `TestCheckReadiness_IgnoresInactiveProviderModels`

TestCheckReadiness_IgnoresInactiveProviderModels. Routing resolves active rows only, for API keys as well as sessions, so an unpriced inactive row cannot be reached and must not be reported (or deactivated again).

It used to be the opposite: API-key requests resolved through SelectProviderModelForModelPublicIDIncludingInactive, and this check had to count inactive rows. If that lookup ever comes back to an inference route, this test and the Active filter must go with it.

### `TestCheckReadiness_IgnoresPausedRows`

TestCheckReadiness_IgnoresPausedRows. A paused offering keeps its active flag but takes no traffic, so it is not counted.

### `TestCheckReadiness_PausedPriceCountsInTheKeyRate`

TestCheckReadiness_PausedPriceCountsInTheKeyRate. A priced offering A is paused while its unpriced sibling B stays eligible: A is no routing candidate, but admission charges B the model-wide rate of the key, A's price included (AdmissionPricing, ModelKeyRate), so B is priced and boot neither refuses nor deactivates it. An inactive row lends nothing.

### `TestCheckReadiness_SurfacesKeyRateFailures`

TestCheckReadiness_SurfacesKeyRateFailures. A failed read of a key's rows is an error, never a ready report.

### `TestCheckReadiness_CountsRowsAndModelsSeparately`

TestCheckReadiness_CountsRowsAndModelsSeparately. Two broken rows behind one model id: reporting only the deduplicated count would understate the repair as "1 of 2".

### `TestCheckReadiness_NoActiveProviderIsReady`

TestCheckReadiness_NoActiveProviderIsReady. With nothing serving, no request can reach a provider and no cost can be mispriced. Reporting ready is correct rather than lenient — and failing here would block a fresh deployment that has not configured a provider yet.

### `TestCheckReadiness_SurfacesLookupFailures`

TestCheckReadiness_SurfacesLookupFailures. A check that could not read the catalog must not report ready: "I could not tell" and "everything is fine" are different answers, and only one of them may let a billing-enabled process boot.

### `TestCheckReadiness_DeduplicatesByModelName`

TestCheckReadiness_DeduplicatesByModelName. One model exposed through several providers should be reported once; a list that repeated it would make a single missing price look like several.

### `TestCheckReadiness_JudgesTheKeyRateLeftAfterItsDeactivations`

TestCheckReadiness_JudgesTheKeyRateLeftAfterItsDeactivations: a prompt-only and a completion-only row are each unpriced, and their unpriced sibling, which would borrow their lines, is unpriced too once they are deactivated. Without another priced model that is a missing catalog, refused before anything changes.

- `rows := []*domainmodel.ProviderModel{`: The borrower is read first, so a single pass would judge it while the partial rows still count in the key rate.

### `TestCheckReadiness_AnInvalidTariffIsNoDonorInAnyOrder`

TestCheckReadiness_AnInvalidTariffIsNoDonorInAnyOrder: under one key, a complete tariff, a tariff carrying a unit this build cannot price and an empty-price borrower. The invalid tariff is unpriced on its own and is no donor, so the borrower is priced from the complete tariff alone: the rows stay active, deactivated and active ([true,false,true]) whichever order the rows are read in.

### `TestCheckReadiness_ListsTheRowsToDeactivate`

TestCheckReadiness_ListsTheRowsToDeactivate. The inactive row is already out of service, and the priced row is fine.

### `TestReadinessReport_CatalogMissing`

TestReadinessReport_CatalogMissing separates "no price anywhere" from a gap.

### `TestDeactivateUnpriced_TargetsOnlyTheReportedRows`

TestDeactivateUnpriced_TargetsOnlyTheReportedRows pins the filter. The repository drops an empty IDs filter, so a write without the ids would deactivate every provider model.

### `TestDeactivateUnpriced_WritesNothingWithoutIDs`

TestDeactivateUnpriced_WritesNothingWithoutIDs is the guard against the empty-filter write that would switch every model off.
