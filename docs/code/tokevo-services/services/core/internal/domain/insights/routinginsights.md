# tokevo-services/services/core/internal/domain/insights/routinginsights

## service.go

Package routinginsights is the routing quality report for the `tokevo/auto` virtual model: where auto-routed requests went, why, what they cost beside the always-strongest alternative, and how each tier and model fared. It reads the routing record each request carries (token_usage.routing_decision.model_route, written by domain/routing/modelrouter) and the row's own outcome columns; it stores nothing of its own.

### `ErrWindow`

ErrWindow: the report reads the fact table, so its window is bounded like reliability's.

### `Granularity`

Granularity of the report's series.

### `DefaultGranularity`

DefaultGranularity is hourly for windows up to three days, daily beyond.

### `maxModels`

maxModels bounds the by-model table; the rest is folded into Remainder.

### `maxTaskModels`

maxTaskModels bounds the kind-of-work × model rows (12 kinds × 25 models would be 300); the busiest pairs are kept.

### `MaxRecentCorrections`

MaxRecentCorrections bounds the list of corrected follow-ups.

### `Options`

Options shape a report for the surface it is read on.

### `Options.RecentCorrections`

RecentCorrections lists the latest corrected follow-ups one by one. Only surfaces that expose individual requests set it; the platform level stays aggregates.

### `Snapshot`

Snapshot is what the repository reads, before the service derives ratios.

### `Snapshot.ByPreviousTier`

ByPreviousTier, ByPreviousModel: follow-ups with a remembered previous route; RecentCorrections only when Options asked for it.

### `Repository`

Repository reads the routed requests of a scope and window.

### `PriceLookup`

PriceLookup prices the classifier calls; the default is the catalog.

### `Service`

Service assembles the report.

### `NewService`

NewService wires the report over the catalog's prices.

### `Service.Report`

Report reads and derives the routing report.

### `Service.assemble`

- `sort.SliceStable(out.TaskModels, func(i, j int) bool { return out.TaskModels[i].Requests > out.TaskModels[j...`: Busiest pairs first for the cap, then grouped by kind for reading; Share is of the kind's own requests, the question a strength asks.

### `Service.classifierCost`

classifierCost prices the calls at each classifier's catalog rate. One unpriced classifier makes the total unknown rather than understated.

### `addMetrics`

addMetrics folds b's sums into a; percentiles and the confidence mean do not fold, so a remainder row leaves them unset.

### `fullConfidence`

fullConfidence returns all ten buckets, zero-filled, so a histogram has a stable axis.
