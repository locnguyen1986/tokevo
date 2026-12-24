# tokevo-services/services/core/internal/domain/catalog/routingcost

## decision.go

### `FusionPart`

FusionPart says which fusion answer a request belongs to (ADR-0022). It travels in the request's context to WithRequest, so every handler records it without knowing about fusion. Of is the number of requests that were planned, so a report can tell when some are missing.

### `Decision.ModelRoute`

ModelRoute is the `tokevo/auto` decision (domain/routing/modelrouter) when the request named the virtual model: which catalog model served it and why. Absent on every other request.

### `Detached`

Detached returns ctx without the request's routing record, for lookups that resolve models the request will not be dispatched to — the auto router's candidate checks. Resolution records its provider choice on the context's decision; checking a candidate must not overwrite the record of the model actually served.

### `WithApprovedModels`

WithApprovedModels is set only by a server-approved workload experiment.

### `WithRequest`

WithRequest captures an explicitly assumed profile, never a token usage claim. Tokenizer-independent input length is a conservative proxy for comparison.

### `LegacySelect`

LegacySelect preserves the pre-experiment routing policy: lowest pricing line, then the Jan provider on ties or absent pricing, then existing order. The policy is model.LegacySelect, kept there so the catalog's routed-offering checks (model.RoutedOffering) apply the very same selection.

### `Select`

Select records complete USD quotes; only approved workloads apply the ranking.

## quote.go

Package routingcost compares rates only after converting them to request costs.

### `Calculate`

Calculate preserves unknown rates and explicit zero prices. The caller owns unit estimates; output limits are ceilings and must not be passed as forecasts.
