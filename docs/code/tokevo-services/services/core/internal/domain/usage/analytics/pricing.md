# tokevo-services/services/core/internal/domain/usage/analytics/pricing

## catalog.go

The full catalog read, for admission

Rate collapses a model's pricing into four token prices, which is everything an analytics cost figure needs. It is NOT everything a CEILING needs, and the gap is not a rounding error:

- per_image and per_request lines are absent from Rate entirely, so an image model — which typically carries NO token line at all — would be priced at zero. A zero ceiling is refused as unboundable (AZ-27), so every image request would 422; if it were instead admitted, every image would be free.
- per_web_search and per_internal_reasoning are likewise absent, so a request that consumes them would be bounded below its real cost, and the difference would be platform loss on every request until AZ-29's breaker took the route offline.
- token LIMITS are not on Rate at all, and they are what AZ-27's clamp clamps to.

So admission reads the catalog rows' own content. This file is that read, with the same in-process cache DBSource already uses for Rate, because the read is on the pre-flight path of every request.

### `Catalog`

Catalog is a model's full priced shape.

### `Catalog.Lines`

Lines are the raw price lines, so the ceiling calculator can decide which units a request consumes rather than being handed a pre-collapsed answer.

### `Catalog.MaxCompletionTokens`

MaxCompletionTokens and ContextLength are the provider limits AZ-27 clamps to. Zero means the catalog declares none.

### `Catalog.Priced`

Priced reports whether the catalog carries any line at all.

### `CatalogSource`

CatalogSource resolves a model key to its full priced shape.

THREE OUTCOMES, NOT TWO, and the third is the one admission cannot do without. "This model is not priced" and "I could not read the price catalog" produce the same absence and mean opposite things: the first is AZ-27's 422 (the caller's request cannot be safely priced, and no retry will change that), the second is a retryable 503. Collapsing them answered a non-retryable "your request is invalid" for a database outage — and cached that answer, so the outage outlived itself.

### `DBSource.LookupCatalog`

LookupCatalog implements CatalogSource over the provider-model rows.

WHEN SEVERAL ACTIVE ROWS PRICE ONE MODEL, EVERY FIGURE IS THE MAXIMUM ACROSS THEM, and that is the only correct resolution for a ceiling. FindByModelKey returns one row per provider serving the model, and at admission the serving provider is not always known yet — the Responses streaming path gates before it has resolved one at all. Picking the first row would produce a bound that is wrong whenever the request lands on a dearer provider, and "wrong" here means rated_actual exceeds authorized_amount, the excess is platform loss, and AZ-29 trips the breaker. The maximum bounds every candidate.

The token LIMITS take the maximum too, and that direction is right for the same reason: a larger declared max_completion_tokens is a weaker clamp, so taking the maximum keeps the clamp valid for the provider that permits the most output. A minimum would clamp the request below what the serving provider would actually accept, silently truncating a generation the customer asked for.

- `return Catalog{}, false, nil`: No lookup wired. Not an error: a build with no catalog source genuinely prices nothing, and admission's 422 is the right answer.
- `return Catalog{}, false, err`: A READ FAILURE IS NOT CACHED. Caching it would make a momentary database blip answer 503 for the whole TTL, and — before the error return existed — answer a non-retryable 422 for that long.
- `if d.gen.Load() == gen {`: The generation fence (DBSource.gen): a price read before an invalidation answers this lookup but is not cached after it.

### `DBSource.resolveCatalog`

- `rows, err := d.rows(context.Background(), model)`: Background context, matching Lookup: this is a short read on a sync hot path and the cache keeps it off almost every request.
- `out.Lines = domainmodel.ModelKeyRate(rows).Lines`: The lines are the model-wide rate of the key, the one definition the catalog admin's routed-offering guard and price preview judge an unpriced offering by (domainmodel.ModelKeyRate). billingceiling canonicalises (sorts) the lines before hashing them in any case.

## db_source.go

### `ProviderModelLookup`

ProviderModelLookup is the narrow read surface DBSource needs from model.ProviderModelService. Defined here so the analytics/pricing package doesn't take a dependency on the full service surface.

### `DBSource`

DBSource resolves model pricing by reading provider_model.Pricing JSONB. It is the only price source: there is no hardcoded table behind it. A model with no active priced row is unpriced, and Lookup answers (tokenusage.FallbackPrice, false) with basis fallback_estimate.

Lookups are cached in-process for cacheTTL to keep the hot RecordUsage path off the DB. Admin edits go through the existing PATCH endpoint; the cache is per-process and self-expires within cacheTTL — acceptable for an observability surface that doesn't need read-after-write consistency.

### `DBSource.catalogMu`

The full-catalog cache is separate from the Rate cache, and separate is right: the two are read by different callers on different paths (analytics costing versus admission ceilings), so one entry evicting the other would make each path's miss rate depend on the other's traffic.

### `DBSource.overlay`

overlay, when set, reprices the rows a lookup read before they are judged (SetRowOverlay).

### `DBSource.gen`

gen counts invalidations. A lookup reads it before its database read and stores its result only if no invalidation came in between, so a lookup that read the old price cannot refill a cache an invalidation has just cleared. Invalidate bumps it before clearing, and each fill checks it under the lock of the cache it fills.

### `RowOverlay`

RowOverlay returns copies of rows priced from another source. With PRICE_SOURCE=offerings it gives each row its offering sell price (pricesource.Overlay), so the admission catalog and the analytics estimate stop reading provider_models.pricing.

### `DBSource.SetRowOverlay`

SetRowOverlay installs the overlay every later lookup applies (nil removes it) and drops both caches, which hold figures of the old source.

### `DBSource.rows`

rows reads every row serving a model key, repriced by the overlay when one is set.

### `NewDBSource`

NewDBSource constructs a DBSource reading `service`. A nil service prices nothing. Pass cacheTTL=0 to use a 5-minute default; a non-zero positive value is honored verbatim. Tests pass tiny values to exercise expiry.

### `DBSource.Lookup`

Lookup implements tokenusage.PriceLookup.

### `DBSource.LookupWithBasis`

- `return rate, found, basis`: A READ FAILURE IS NOT CACHED, as in LookupCatalog. Caching it would estimate every model at the fallback rate for the whole TTL after a momentary database blip.

### `DBSource.Invalidate`

Invalidate clears the in-process cache. Called by admin handlers after a pricing edit lands so the new rate takes effect immediately for the current process (other replicas pick it up at their next TTL flush).

- `d.catalogMu.Lock()`: The catalog cache is dropped by the SAME call, because it is the one that feeds admission ceilings: an admin price edit that took effect for the dashboard but not for the ceiling would leave core authorizing at a rate it no longer charges, and the difference would be platform loss on every request until the TTL expired.

### `DBSource.resolve`

- `return tokenusage.FallbackPrice, false, "fallback_estimate", nil`: No lookup wired: a build with no catalog prices nothing.
- `rows, err := d.rows(context.Background(), model)`: Background context — we're inside a sync hot path. A short read shouldn't need a deadline distinct from the parent request's. If this becomes observably slow we'll plumb the request context down.
- `return tokenusage.FallbackPrice, false, "fallback_estimate", nil`: No active row, or every row had empty pricing.

### `OnPricingUpdated`

OnPricingUpdated is a package-level callback invoked by admin handlers (e.g. ProviderModelHandler.UpdateProviderModel) after a pricing write lands. It clears the in-process DBSource cache so the next lookup sees the new rate immediately instead of waiting for the 5-minute TTL to expire. SetCacheInvalidator registers it; it stays nil while none is registered.

### `SetCacheInvalidator`

SetCacheInvalidator replaces the registered callback with fn (none when fn is nil). The argument should be a closure that calls DBSource.Invalidate on the live instance, so the current process picks up admin-edited rates without waiting for the cache TTL to expire.

## pricing.go

Package pricing is the canonical Go-side lookup for per-token model pricing. Prices come from one place: the provider_models.pricing catalog, read through DBSource. There is no hardcoded price table; a model the catalog does not price is estimated at tokenusage.FallbackPrice, and billing refuses to charge at it.

## readiness.go

### `ModelEnumerator`

ModelEnumerator is the narrow read surface the readiness check needs. Declared here rather than taking model.ProviderModelService so the check can be driven with a fixture.

### `ModelEnumerator.FindInferenceEligible`

FindInferenceEligible returns the rows inference can route to, provider state aside: active, not paused, and of a listed (active, live) catalog or of none, by the predicate every inference lookup applies (model.ProviderModelService.FindInferenceEligible).

### `ModelEnumerator.FindByModelKey`

FindByModelKey returns every row serving a model key, the rows admission takes the key's model-wide rate from (DBSource.LookupCatalog, domainmodel.ModelKeyRate): paused ones and those of any model included.

### `ProviderEnumerator`

ProviderEnumerator resolves which providers are actually serving.

### `ModelDeactivator`

ModelDeactivator is the one write DeactivateUnpriced needs.

### `UnpricedRow`

UnpricedRow names one servable provider-model row with no usable rate.

### `ReadinessReport`

ReadinessReport is what the boot check found.

NOTE THE TWO DIFFERENT UNITS. Checked and UnpricedRows count provider-model ROWS; Unpriced counts distinct model IDs. They differ whenever two rows expose the same model id through different providers, so a message that prints len(Unpriced) "of" Checked is comparing unlike things and can read as "1 of 2" when two rows are broken.

### `ReadinessReport.Checked`

Checked is the number of servable provider-model rows examined.

### `ReadinessReport.UnpricedRows`

UnpricedRows is how many of those rows had no usable rate. Always ≥ len(Unpriced), and larger when one model id is unpriced under two providers.

### `ReadinessReport.Unpriced`

Unpriced names the servable models whose catalog row yields no usable rate, so every request routed to them would be costed at the $3/$6 fallback. Sorted, for a stable message.

### `ReadinessReport.ToDeactivate`

ToDeactivate are the unpriced rows themselves, what DeactivateUnpriced clears.

### `ReadinessReport.Ready`

Ready reports whether every servable model is priced.

### `ReadinessReport.CatalogMissing`

CatalogMissing reports that no servable row is priced at all. That is a price catalog that was never seeded, not a gap in one, and deactivating every model would hide the whole router and lose the record of which models were enabled.

### `CheckReadiness`

CheckReadiness enumerates the models that could actually be served and reports which of them have no usable catalog price.

"SERVABLE" MIRRORS THE ROUTING PREDICATE: an ACTIVE provider-model under an ACTIVE provider, for every principal. API-key requests used to resolve inactive rows too (SelectProviderModelForModelPublicIDIncludingInactive), and this check then had to count inactive rows as servable. The inference handlers now resolve active rows only, so an inactive row cannot be reached and is not counted.

The rows are the ones inference can route to (FindInferenceEligible): an active offering that is paused, or whose model is a draft, retired or deactivated, is hidden from inference, so it is neither counted nor deactivated here. A draft's offering activated ahead of its launch keeps its staged activation, and a deployment whose only active rows are such offerings boots.

The provider filter stays for the same reason: an inactive or missing provider cannot serve, and flagging its models would fail boot on catalog rows nobody can spend money through.

A row is priced when admission can bound a request routed to it (domainmodel.AdmissionBillable): the price admission charges it, its own legacy price or, when it has none, the model-wide rate of its key (domainmodel.ModelKeyRate) over every active row serving the key, paused ones included, carries every unit the offering's dialect requires (domainmodel.DialectPrice: its id, then its own price or, when it has none, the rate of the rows with its upstream id, never another upstream's tariff under the key): a per_image line prices an image offering, a duration line a transcription one, prompt and completion a text one. Readiness and admission thus judge one predicate: an image-only tariff admission accepts is not deactivated at boot. A paused priced offering is no routing candidate, but its unpriced eligible sibling borrows its rate, so that sibling is priced and boot neither fails nor deactivates it.

THE KEY RATE IS THE ONE LEFT AFTER THE DEACTIVATIONS, in two phases. First every servable row with a price of its own is judged on that tariff alone; one admission cannot price (an incomplete or invalid tariff, such as a unit this build cannot price) is unpriced and leaves its key's rate. Then every servable empty-price row is judged against the key's rows that remain. An empty-price row is never a donor, so the verdicts do not depend on row order. A prompt-only and a completion-only row whose lines would together price an unpriced sibling are both unpriced themselves, and so is the sibling; CatalogMissing then sees every row unpriced before anything is changed, rather than a later boot finding a catalog this one emptied.

- `return report, nil`: No provider is serving, so no request can reach one and no cost can be mispriced. Reporting ready is correct rather than lenient.
- `off := projectedOff{byRow: map[*domainmodel.ProviderModel]bool{}, byID: map[uint]bool{}}`: off holds the rows this report deactivates; a key's rate is taken from its other rows only. Phase 1 judges every priced row on its own tariff; phase 2 judges every empty-price row against the donors phase 1 left. An empty-price row carries no line, so it is never a donor and phase 2's verdicts do not depend on one another or on row order.

### `DeactivateUnpriced`

DeactivateUnpriced clears the active flag on the report's ToDeactivate rows, so a billing-enabled boot takes an unpriced model out of service instead of refusing to start. An inactive row is neither listed in /v1/models nor resolved by any inference route.

Admission is still the backstop for a row that loses its price under a running process: the credit gate finds no rate and refuses a credit-authorized request 422 not_safely_billable (AZ-27) before any hold or provider contact.

An empty ID list writes nothing. The repository skips an empty IDs filter, so passing one through would deactivate every provider model.

### `modelKeyRows`

modelKeyRows are the rows serving pm's key, which admission takes the model-wide rate from (domainmodel.AdmissionBillable), read once per key, and only for a row with no legacy price of its own: admission charges a priced row its own price and classifies it by that price, which the key's rows do not change.

### `projectedOff`

projectedOff is the set of rows a readiness report deactivates, by row and by database id: a key's rows are read separately from the eligible ones, so the same row arrives as another value carrying its id.

### `projectedOff.remaining`

remaining are the rows of a key that stay after the deactivations.
