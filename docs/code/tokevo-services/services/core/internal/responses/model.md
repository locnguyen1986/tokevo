# tokevo-services/services/core/internal/responses/model

## catalog_admin.go

The responses of the catalog admin area, /v1/admin/models/manage. Ids are numeric. Money in a preview is a decimal string in USD; prices are the Pricing shape, in micro-USD.

### `BuildCatalogModelList`

BuildCatalogModelList converts the model list.

### `BuildCatalogOfferingResponse`

BuildCatalogOfferingResponse converts an offering view.

### `BuildCatalogOfferingResponses`

BuildCatalogOfferingResponses converts offering views in order.

### `BuildSellPriceVersionResponse`

BuildSellPriceVersionResponse converts a sell-price version.

### `BuildSellPriceHistoryResponse`

BuildSellPriceHistoryResponse converts a sell-price history; overrides are ordered by offering id.

### `BuildCostVersionResponse`

BuildCostVersionResponse converts a cost version.

### `BuildCostHistoryResponse`

BuildCostHistoryResponse converts a cost history.

### `BuildDiscoveredModelResponse`

BuildDiscoveredModelResponse converts a discovered row.

### `BuildDiscoveryListResponse`

BuildDiscoveryListResponse converts an inbox view.

## model.go

### `getModelDisplayName`

getModelDisplayName returns ModelDisplayName if set, otherwise falls back to ModelPublicID

It fills two response keys with the same name: `model_display_name`, which this API has always published, and `display_name`, the key OpenAI-compatible gateways use. Clients that discover models from /v1/models — the Claude Code model picker among them — read `display_name` and otherwise fall back to formatting the raw id, so the alias is what makes a discovered catalog readable. Additive: nothing is removed and no existing client changes.

### `catalogOf`

catalogOf is pm's catalog row from catalogs, or nil.

### `BuildModelResponseListWithProvider`

- `sort.Slice(items, func(i, j int) bool {`: Sort by category_order_number (ASC), then model_order_number (ASC) Treat 0 values as undefined and put them at the end
- `if catI == 0 && catJ == 0 {`: If both category order numbers are 0, treat as undefined - compare by model order
- `if modelI == 0 && modelJ == 0 {`: If both model orders are also 0, keep original order (stable)
- `if modelI == 0 {`: Put 0 model order at the end
- `if catI == 0 {`: Put category order 0 at the end
- `if catI != catJ {`: Normal comparison: category first, then model order
- `if modelI == 0 {`: Within same category, put model order 0 at the end

### `BuildModelResponseList`

- `sort.Slice(items, func(i, j int) bool {`: Sort by category_order_number (ASC), then model_order_number (ASC) Treat 0 values as undefined and put them at the end
- `if catI == 0 && catJ == 0 {`: If both category order numbers are 0, treat as undefined - compare by model order
- `if modelI == 0 && modelJ == 0 {`: If both model orders are also 0, keep original order (stable)
- `if modelI == 0 {`: Put 0 model order at the end
- `if catI == 0 {`: Put category order 0 at the end
- `if catI != catJ {`: Normal comparison: category first, then model order
- `if modelI == 0 {`: Within same category, put model order 0 at the end

### `BuildProviderModelResponse`

- `var family *string`: Get capabilities from model catalog (canonical source)

## model_metadata.go

The metadata a caller choosing a model needs, on the list they already fetch.

/v1/models answered with ids, display names and sort orders and nothing a developer could budget or size a prompt with, although the catalog holds per-model pricing, context length and completion caps behind the admin console. Someone arriving from a gateway that publishes those on its model list had to ask an administrator or guess. Every field here is ADDITIVE and omitted when unknown, so the OpenAI shape and every existing client stay as they were.

Prices are decimal strings, never floats — the catalog stores integer micro-USD per thousand tokens and the strings are derived by integer arithmetic, so what a caller reads is what accounting charges. Two units are offered because two audiences read them: per token, the convention other model gateways publish and code multiplies; and per million tokens, the unit the admin console prices in and a human compares.

### `ModelMetadata`

ModelMetadata is the additive block both list shapes embed.

MaxInputTokens repeats ContextLength under the name Anthropic's model list and Claude Desktop's gateway discovery read: Cowork offers a model's 1M context only when max_input_tokens is at least 1,000,000 (or supports_1m is set), and lists every model as 200k without it. Set it wherever ContextLength is set (WithInputWindow).

### `ModelMetadata.WithInputWindow`

WithInputWindow returns md with MaxInputTokens mirroring ContextLength.

### `buildModelMetadata`

buildModelMetadata reads limits, pricing and reasoning from the provider model and the capability flags from its catalog row; catalog may be nil.

### `buildArchitecture`

buildArchitecture publishes the catalog's declared modalities as written. When no input list was declared, the Vision, Audio and Video Support flags stand in for one: text plus each modality a ticked box implies. A declared list also gains a modality its flag implies, but never `text` — a catalog declaring ["audio"] is a model that takes no text prompt. The block is omitted when the catalog says nothing, so a row nobody filled in is "unknown", not a text-only declaration a client would enforce.

### `buildPricing`

- `out.AudioInputSecond = perTokenUSD(line.Amount)`: Micro-USD per thousand seconds is the same scale as per thousand tokens, so the per-token conversion gives USD per second.
- `}`: units without a published price field (e.g. the 1h cache write)

### `perTokenUSD`

perTokenUSD converts micro-USD per thousand tokens to USD per token: micro / 1e6 (to USD) / 1e3 (to one token) = micro / 1e9.

### `perMillionUSD`

perMillionUSD converts micro-USD per thousand tokens to USD per million tokens: micro \* 1e3 (to a million) / 1e6 (to USD) = micro / 1e3.

### `perUnitUSD`

perUnitUSD converts micro-USD to USD.

### `decimalString`

decimalString renders value / 10^scale exactly, with trailing zeros trimmed and at least one digit either side of the point.
