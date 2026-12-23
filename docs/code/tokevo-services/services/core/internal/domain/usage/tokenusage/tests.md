# tokevo-services/services/core/internal/domain/usage/tokenusage: tests

## analytics_cost_test.go

### `TestFinalizeCostToServe_MarginOverPricedRowsOnly`

TestFinalizeCostToServe_MarginOverPricedRowsOnly pins the one rule that keeps the margin honest: it is computed over the requests whose provider cost is KNOWN, and coverage says how much of the window that was.

## analytics_test.go

### `analyticsFakeRepo`

analyticsFakeRepo records the windows it was asked for and answers with canned totals so the service arithmetic can be checked without a database.

### `TestPreviousWindowIsAdjacentAndEqualLength`

- `start := time.Date(2026, 8, 27, 0, 0, 0, 0, time.UTC)`: A seven-day date-only selection: half-open.

### `TestAnalyticsTotalsMoneyIsDecimal`

- `var totals AnalyticsTotals`: A compile-time reminder more than a test: cost stays a decimal so the JSON carries a string, never a float (billing R12 wire rule).

## api_v2_test.go

### `keyDetailFakeRepo`

keyDetailFakeRepo answers the three reads GetMyKeyDetail makes with canned rows so the service's decoration of them can be checked without a database.

### `billingStatusFakeResolver`

billingStatusFakeResolver is the billing_attempts join, canned. A nil err answers from statuses; a non-nil one is the transient outage.

### `TestGetMyKeyDetailAnnotatesBillingStatusLikeItsSiblings`

TestGetMyKeyDetailAnnotatesBillingStatusLikeItsSiblings. GenerationFromRow starts every row at not_billed, and GetMyKeyDetail built its RecentRequests without the billing_attempts join GetMyGeneration and ListMyRequests apply — so GET /v1/usage/me/keys/:apiKeyId reported every charged generation on the key as free while /v1/usage/me/requests showed the same rows as captured.

- `{ID: 3, Model: "gpt-5"},`: pre-C0 row: no execution id, nothing to join
- `want := map[int64]string{1: "captured", 2: BillingStatusNotBilled, 3: BillingStatusNotBilled}`: The same shape ListMyRequests produces for the same rows, so the two surfaces cannot disagree about one generation.

### `TestGetMyKeyDetailServesUnknownWhenTheBillingLookupFails`

TestGetMyKeyDetailServesUnknownWhenTheBillingLookupFails mirrors the sibling rule: the decoration never fails the listing, and a failed join is `unknown`, not the positive claim `not_billed`.

## cache_ttl_test.go

### `TestCostSplitsOneHourWrites`

TestCostSplitsOneHourWrites: a price without a 1h rate costs 1h writes like 5m writes; a price with one uses it for the 1h part only.

### `TestModelPriceMarshalsAsBeforeWithoutAOneHourRate`

TestModelPriceMarshalsAsBeforeWithoutAOneHourRate keeps the estimate-v1 pricing_version hash of every existing price unchanged.

### `cachedPrice`

cachedPrice is a $3/$15 per 1M price with Anthropic-style cache lines (write $3.75, read $0.30) and no 1h rate.

### `ttlBaselinePrices`

ttlBaselinePrices prices one baseline model with a 1h cache-write rate.

### `TestWithRouteBaseline_PricesOneHourWritesAtTheBaselineRate`

TestWithRouteBaseline_PricesOneHourWritesAtTheBaselineRate: the routing report's baseline prices the 1h part of the cache writes at the baseline's 1h rate, as the request's own charge does, rather than understating the baseline by pricing every write as 5m.

## cost_calculator_any_test.go

### `TestEstimateCostPrefersFirstKnownCandidate`

- `got := EstimateCost(prices, []string{"vendor/public-id", "upstream-id"}, Tokens{Prompt: 1000, Completion: 1...`: Public id unknown, upstream id known → priced by the upstream id.

## cost_calculator_test.go

### `perM`

perM converts a published $/1M token rate into the per-token decimal the calculator works in.

### `fixturePrices`

fixturePrices is a stand-in catalog. The calculator has no price table of its own, so every test that needs a known rate names it here.

- `"flat-model": {PromptPrice: perM(5), CompletionPrice: perM(15)},`: No cache lines: cache tokens contribute nothing.
- `"cached-model": {`: Anthropic-style cache lines: write 1.25x prompt, read 0.10x prompt.

### `TestEstimateCost_KnownModel`

- `got := EstimateCost(prices, []string{tt.model}, Tokens{Prompt: tt.promptTokens, Completion: tt.completionTo...`: Call with zero cache tokens — these tests verify prompt+completion math

### `TestEstimateCost_UnknownModelFallback`

- `want := decimal.NewFromInt(9)`: Fallback is $3/$6 per 1M tokens = 3 + 6 = 9

### `TestDefaultLookup_PricesNothingBeforeBootstrap`

TestDefaultLookup_PricesNothingBeforeBootstrap pins the removal of the hardcoded price table: until bootstrap registers the DB catalog, even a well-known model id is unpriced and costs the fallback rate.

### `TestEstimateCost_CacheTokens`

TestEstimateCost_CacheTokens verifies that cache writes and reads are charged at the model's own cache rates.

- `got := EstimateCost(prices, []string{"cached-model"}, Tokens{Prompt: 1_000_000, Completion: 1_000_000, Cach...`: cached-model ($15/$75 per 1M) with cache:

  ```text
  prompt:        1M  × $15.00 = $15.00
  completion:    1M  × $75.00 = $75.00
  cache-create:  1M  × $18.75 = $18.75
  cache-read:    10M ×  $1.50 = $15.00
  total: $123.75
  ```

### `TestEstimateCost_CacheTokens_NoCachePricing`

TestEstimateCost_CacheTokens_NoCachePricing verifies that models without configured cache rates don't accrue cache cost even if cache token counts are reported — matches the legacy ignore behavior.

- `want := decimal.NewFromInt(20)`: 1M × $5 + 1M × $15 = $20. Cache tokens contribute zero (no cache rate set).

### `TestCacheSavings`

TestCacheSavings verifies cache savings are computed only when a model has an explicit cache-read rate, as (prompt_rate − cache_read_rate) × tokens.

### `TestSetDefaultPriceLookup_RoundTrip`

TestSetDefaultPriceLookup_RoundTrip verifies that bootstrap can swap in a DB-backed lookup and that later estimates use it.

- `t.Cleanup(func() { SetDefaultPriceLookup(nil) })`: restore the unpriced default

## model_route_test.go

### `TestGenerationFromRow_ModelRoute`

- `wrapped, _ := json.Marshal(routed)`: The batch path used to store the document as a jsonb string.

## service_test.go

### `TestBuildUsageResponse_CacheSavings`

TestBuildUsageResponse_CacheSavings verifies cache tokens are aggregated and cache savings are attributed per model row and rolled up to the total, while provider rows (which carry no model id) stay at zero.

- `svc := &Service{}`: buildUsageResponse does not touch the repo
- `if !resp.TotalUsage.CacheSavingsUSD.Equal(decimal.NewFromFloat(13.5)) {`: opus saves $13.50 (per the cache-read rate); gpt-4o has no cache rate ⇒ $0.
- `for _, p := range resp.ByProvider {`: Provider rows carry no model id, so per-row savings stays zero.

## service_unattributed_test.go

### `unattributedRepo`

unattributedRepo answers the per-organization query with one real org and the id-0 bucket, exactly the shape the repository's COALESCE produces.

### `TestGetUsageByOrganization_LabelsTheUnattributedBucket`

TestGetUsageByOrganization_LabelsTheUnattributedBucket pins that the id-0 bucket leaves the service named and flagged, and that real organizations are untouched. Before this the bucket was {0, ""} and read as a rendering bug on every dashboard that listed it.
