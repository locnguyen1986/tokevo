# tokevo-services/services/core/internal/responses/model: tests

## model_metadata_test.go

### `catalogModel`

- `{Unit: domainmodel.Per1KPromptTokens, Amount: 2000, Currency: "USD"},`: $2 per million prompt tokens is 2000 micro-USD per thousand.
- `{Unit: domainmodel.Per1KCompletionTokens, Amount: 12000, Currency: "USD"},`: $12 per million completion tokens.
- `{Unit: domainmodel.Per1KCacheReadTokens, Amount: 200, Currency: "USD"},`: $0.20 per million cache reads: 200 micro per thousand.

### `TestBuildModelResponseList_CarriesPricingAndLimits`

TestBuildModelResponseList_CarriesPricingAndLimits pins the additive block: prices as exact decimal strings in both units, the token limits, and the capabilities — and that the OpenAI fields are untouched.

- `if m.Pricing.Prompt != "0.000002" || m.Pricing.Completion != "0.000012" || m.Pricing.InputCacheRead != "0.0...`: Per token: 2000 micro per 1K = $0.000002 per token.
- `withProvider := BuildModelResponseListWithProvider([]*domainmodel.ProviderModel{pm}, providers, nil)`: The provider-annotated shape carries the same block.

### `TestBuildModelResponseList_OmitsWhatItDoesNotKnow`

TestBuildModelResponseList_OmitsWhatItDoesNotKnow pins that a model with no price lines, no limits and no flags serializes exactly as before: no pricing, context_length, max_completion_tokens or capabilities keys at all.

### `TestBuildPricing_DuplicateUnitLastWinsAndFirstCurrencyKept`

The catalog is free-form: two lines may name one unit, and lines may carry different currencies. The rule is pinned so an operator editing pricing can predict the response — the LAST line for a unit wins, and the response's currency is the FIRST non-empty one, upper-cased.

### `TestBuildModelResponseList_PublishesDisplayNameUnderBothKeys`

TestBuildModelResponseList_PublishesDisplayNameUnderBothKeys pins the alias OpenAI-compatible discovery clients need. The Claude Code model picker reads `display_name` off /v1/models and otherwise formats the raw id, so a catalog that only published `model_display_name` rendered as ids. Both keys carry the same value, including the fallback to the public id.

- `bare := catalogModel()`: No display name stored: both keys fall back to the public id rather than leaving the picker to invent a label.

### `TestOneMillionContextIsPublishedAsMaxInputTokens`

- `if keys["max_input_tokens"] != float64(1000000) || keys["context_length"] != float64(1000000) {`: Claude Desktop's gateway discovery treats max_input_tokens >= 1e6 as 1M.

### `TestBuildModelResponseList_PublishesCatalogCapabilities`

TestBuildModelResponseList_PublishesCatalogCapabilities pins that the catalog's Capabilities checkboxes reach the list: vision, tools and reasoning as flags, and the input modalities with the flag-implied ones merged in, so a client configuring per-model modalities can allow images.

### `TestBuildArchitecture`

- `{"unfilled", domainmodel.ModelCatalog{}, nil},`: Prod catalogs were never filled in; that must stay "unknown", not become a text-only declaration clients enforce.
- `{"declared audio only", domainmodel.ModelCatalog{Architecture: domainmodel.Architecture{InputModalities: []...`: Declared lists are published as written: no `text` added to a speech or image-only model, and the stored order kept.

## provider_model_response_test.go

### `TestProviderModelResponseCarriesTheOfferingID`

The legacy provider-model response carries the numeric offering id the Models area's routes take, so the console can price an offering with no model through PUT /v1/admin/models/manage/offerings/:offeringId/price.

### `TestProviderModelResponseCarriesTheUpstreamModelKey`

upstream_model_key is the key of the upstream id the offering forwards to, under its provider's kind: the offering's own key until it is remapped to another upstream id, then that id's key, which the pricing script prices it from.
