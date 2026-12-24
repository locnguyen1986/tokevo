# tokevo-services/services/core/internal/domain/catalog/offeringprice: tests

## preview_test.go

### `promptPrice`

promptPrice prices only prompt tokens: amount micro-USD per 1K.

### `TestPreviewRatesRowsByDecisionAndFallback`

- `{ChosenOfferingID: uptr(5), OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal...`: Attributed through routing_decision to offering 5.
- `{ProviderID: uptr(70), ModelKey: "acme/m-alt", OrganizationID: i64(1), PromptTokens: 1000, Settled: true, R...`: No decision: attributed by provider 70 to offering 6.
- `{ChosenOfferingID: uptr(99), OrganizationID: i64(3), PromptTokens: 1000},`: Neither matches an offering previewed: not counted.
- `{OfferingID: 6, ProviderID: 70, ModelKey: "acme/m-alt", Old: promptPrice(3000), New: promptPrice(3000)},`: Keyed differently from the model's public id.

### `TestPreviewExcludesAmbiguousFallbackRows`

A provider with two offerings of the model at different prices leaves its decision-less rows with no one price: they are counted apart and left out of the totals. Offerings at the same prices stay unambiguous.

- `{ProviderID: uptr(50), OrganizationID: i64(2), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.Requ...`: Provider 50 serves offerings 5 and 6 at different prices.
- `{ProviderID: uptr(70), OrganizationID: i64(1), PromptTokens: 1000, Settled: true, RecordedUSD: decimal.Requ...`: Provider 70 serves offerings 7 and 8 at the same prices.

### `TestPreviewJudgesAmbiguityAcrossUnaffectedSiblings`

An unaffected sibling at another price makes its provider's decision-less rows ambiguous, though only one offering is previewed; its own decision rows are not re-rated.

### `TestPreviewJudgesAmbiguityPerProviderAndKey`

Two offerings of one provider under different routing keys at different prices leave its decision-less rows unambiguous: each row's recorded key names its offering. Only the pair with two prices is ambiguous.

- `if got.Rows != 1 || got.FallbackRows != 1 || got.AmbiguousFallbackRows != 1 ||`: Only the acme/m row re-rates: acme/m-alt is not previewed and acme/m-dup has two prices.

### `TestPreviewCountsRequestsAndListsUnratedUnits`

A per_request price re-rates each row as one request, and a priced unit stored usage cannot reconstruct is listed, not silently rated at zero.

- `{OfferingID: 6, ProviderID: 60, Old: domainmodel.Pricing{Lines: []domainmodel.PriceLine{{Unit: domainmodel....`: Unaffected: its units are not the preview's.

### `TestPreviewExcludesRowsOfASharedProviderName`

A decision-less row the reader marks as recorded under a provider name several providers serving its key share is ambiguous: it is counted as such and left out of every total.

### `TestPreviewLeavesOutVoiceTurns`

Realtime turns and speech requests store text, audio and image tokens summed, so a text rate cannot re-rate them: they are counted in VoiceRows and left out of Rows and every total.

- `{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "realtime", PromptTokens: 5000, CompletionToken...`: Audio-only turns: their tokens are audio, rated at audio rates.

### `TestPreviewLeavesOutUnrateableRows`

A row the rater refuses, here more 1h cache writes than cache writes in all, is counted in UnrateableRows and left out of Rows and every total; the other rows are still re-rated, the preview does not fail.

### `TestPreviewKeepsEstimatesApartFromSettledCharges`

estimated_cost_usd is a charge only on a settled row: a request that bypassed billing keeps a positive analytics estimate with no charge. The preview sums settled rows as charged and the rest as an estimate, never presenting the estimate as a settled charge; both are still re-rated.

- `{ChosenOfferingID: uptr(5), OrganizationID: i64(2), Source: "proxy", PromptTokens: 1000, RecordedUSD: decim...`: Billing bypassed: an estimate, never charged.

### `requireTotals`

requireTotals checks each named total.

### `TestPreviewLeavesOutRowsWithoutReportedUsage`

An upstream failure is recorded with usage_reported = false and no token counts; settlement rates nothing for it. The preview counts such rows in UnreportedRows and leaves them out of Rows and every total, so a window of only failed requests projects no per_request charge at either price. A row from before the column (nil) is re-rated as before.

- `requireTotals(t, map[string][2]decimal.Decimal{`: Each reported row: 1000 prompt tokens plus one request.

### `TestPreviewRatesARowUnderItsBillingDialect`

Settlement rates an Images API request, a transcription and a web tool call on their whole-unit lines only, whatever token counts the row stores. Raising only a token rate of a tariff that carries per_image and per_1k_completion_tokens projects no change for an image row; its per_request line is still re-rated. A text row is rated in full.

- `requireTotals(t, map[string][2]decimal.Decimal{`: Only the per_request line ($0.001) re-rates; per_image is an unrated unit, the tokens are not charged under the dialect.

### `TestPreviewLeavesOutRowsOfAnUnknownDialect`

A row whose source names no billing dialect cannot tell which of its counts settlement charged: it is counted in UnknownDialectRows and left out of Rows and every total.

## resolver_test.go

### `fakePrices`

fakePrices serves open versions from memory and counts reads. The embedded nil interface makes any other call panic.

### `TestEveryResolveReadsTheStore`

TestEveryResolveReadsTheStore: the resolver keeps no cache, so a version another replica publishes is what the very next resolve returns.
