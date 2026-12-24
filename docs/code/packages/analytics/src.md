# packages/analytics/src

## index.ts

Insights: coding-tool sessions reconstructed from nonbilling client telemetry.

## source.ts

### `FetchJson`

The app's authenticated JSON fetcher — both frontends expose one with this shape.

### `HttpAnalyticsSourceOptions.base`

Absolute or origin-relative base of the surface, e.g. `${API}v1/usage/me/analytics`.

### `HttpAnalyticsSourceOptions.fetchBlob`

Authenticated fetch returning the raw body; enables the FOCUS export.

### `HttpAnalyticsSourceOptions.supportsValue`

Serve the value view. Every core analytics surface does; default true.

### `HttpAnalyticsSourceOptions.supportsCostToServe`

The surface serves GET …/cost-to-serve (platform and organization-admin surfaces).

### `HttpAnalyticsSourceOptions.pinnedFilters`

Filters applied to every query and hidden from the UI. This is how a narrower level rides a wider surface: an org admin's view of one team is the org surface pinned to team_id, so the team is the scope rather than a removable chip.

### `HttpAnalyticsSourceOptions.extraParams`

Fixed query parameters outside the filter vocabulary, sent with every request — `include_descendants=true` widens a pinned team to the team and every team beneath it. Part of the cache key by the caller.

### `analyticsParams`

Builds the query string every analytics endpoint shares.

- `for (const key of allowed) {`: Only the filters the surface honours travel; the server refuses the others with a 400, so dropping them here is what keeps a stale URL from breaking the page when the caller switches to a narrower level.
- `for (const [key, value] of Object.entries(pinned) as [FilterKey, string | undefined][]) {`: Pinned filters win over anything the view carries for the same key.

### `narrowFilters`

Drops filters a source does not honour so a query is valid for it.

## types.ts

Wire types for the usage analytics API (core: handlers/usage/usage/handler_analytics.go) and the kit's own vocabulary. Field names mirror the JSON exactly; money arrives as a decimal string and is parsed at the edge (see lib/format).

Value: spend against reported outcomes

Auto routing: the tokevo/auto routing quality report

### `RangePreset`

"today" is the current UTC calendar day; "week" is the current UTC week from Monday through today. Both are explicit calendar windows (not rolling), so "This week" on a Tuesday is two days, and a comparison period of equal length is a partial window — the UI says so.

### `BreakdownDimension`

- `| "agent"`: The API key's manual agent classification as recorded at request time. Row keys are stable agent identities (claude_code | codex | opencode | custom:\<hex>) or "none"; labels come from auth's assignment projection, never from the usage fact.
- `| "tag";`: Caller X-Tokevo-Tag labels. A request with two tags counts under both, so tag rows do not sum to the total; "none" is untagged traffic.

### `AnalyticsFilters`

Filters a query may carry; which ones a surface honours is per source.

### `AnalyticsFilters.agentId`

Stable agent identity, or "none" for usage recorded without an assignment.

### `AnalyticsFilters.client`

Coding-tool client name as the telemetry records it (Insights only): "claude-code", "codex-cli", …

### `AnalyticsFilters.tag`

One caller X-Tokevo-Tag label, or "none" for untagged traffic. Request tags only: a data capture default tag is never on the usage record. Answered from the fact table, so windows ≤ 92 days.

### `DateWindow`

A closed window; either bound is `YYYY-MM-DD` or RFC 3339, as the API accepts.

### `Totals.active_users`

People with usage in the window; an organization's agents are counted in active_agents.

### `Totals.active_agents`

Agents (service accounts) with usage; absent from an older server.

### `BreakdownRow.principal_kind`

"agent" on a member row whose principal is one of the organization's agents; absent for people.

### `PrincipalKind`

What kind of principal a member row is: only agents are marked.

### `Generation`

One raw generation (a token_usage row minus internal bookkeeping).

### `Generation.agent_type`

The key's agent classification as admitted for this request (may differ from the key's current one).

### `Generation.tags`

The request's own X-Tokevo-Tag labels, sorted; absent when untagged.

### `Generation.model_route`

Present when the request named the `tokevo/auto` virtual model: `model` is then the model the router chose.

### `ModelRouteSummary`

Why `tokevo/auto` sent a request to the model it did (routing_decision.model_route).

### `ModelRouteSummary.baseline_model`

The always-strongest-tier alternative and the same tokens priced at it.

### `ModelRouteSummary.task`

The kind of work the classifier named, and why a model other than the tier's first served.

### `ModelRouteSummary.correction`

The request corrected the previous turn's answer, which `previous_model` gave.

### `ModelRouteSummary.sticky`

Kept on the previous turn's model for its prompt cache.

### `RequestsOptions.route`

Narrow to auto-routed requests by their routing record.

### `RouteFilter`

Narrows the request listing to `tokevo/auto` requests; tier or reason implies routed.

### `CostToServeRow`

One scope level, as the workspace sees it: where its analytics API lives and what that surface honours. The kit never decides authorisation — the server does — but it will not offer a control the surface would refuse.

- `export interface CostToServeRow {`: Cost to serve beside the price charged, over a scope and window (fact table).

### `CostToServe.coverage`

priced_requests / request_count, 0..1.

### `AnalyticsSource.key`

Stable cache namespace, e.g. "me", "org:12", "team:3", "platform".

### `AnalyticsSource.supportsValue`

Whether the surface serves the value view (spend against reported outcomes).

### `AnalyticsSource.valueDocsHref`

Where the Value tab's "how do I report an outcome" link points.

### `AnalyticsSource.value`

The value view: the window's spend read against the outcomes reported in this scope.

### `AnalyticsSource.routing`

The `tokevo/auto` routing quality report for the scope and window.

### `AnalyticsSource.costToServe`

Present only on surfaces whose caller has administrative standing: the platform pays its providers, so what it paid is not a member's figure.

### `AnalyticsSource.exportFocus`

The surface's usage for the window as a FOCUS 1.2 dataset (FinOps Open Cost and Usage Specification), for download. Present when the app supplied an authenticated blob fetcher.

### `AnalyticsSource.labelFor`

Resolves a display name for a breakdown key the server could not label (API keys are auth's, so core returns them unnamed). Undefined falls back to the key itself.

### `AnalyticsViewState`

Everything the workspace needs to render one view; the app keeps it in the URL.

### `AnalyticsViewState.start`

Custom window bounds (YYYY-MM-DD), used when range is "custom".

### `AnalyticsViewState.route`

The requests tab's auto-routing narrowing (not a filter chip: the aggregates cannot honour it).

### `ValueOutcome`

One reported business outcome and the spend attributed to it.

### `ValueGroupRow`

One row of the value view's by-kind / by-workload-class tables.

### `ValueTotals.attributed_share`

Attributed cost ÷ the window's spend; null when there was no spend.

### `ValueTotals.spend_per_outcome`

The window's whole spend ÷ outcomes; null when there were none.

### `ValueReport`

GET {surface}/analytics/value.

### `ToolRow`

Routed inference and client-reported activity are intentionally separate.

### `RoutingMetrics`

Figures every group of auto-routed requests carries (core routinginsights.Metrics).

### `RoutingMetrics.baseline_requests`

Requests whose baseline cost is known; savings compare them with it.

### `RoutingMetrics.task_applied`

Requests whose kind of work was confident enough to order the tier.

### `RoutingClassifier.cost_usd`

Null when a classifier in the window has no catalog price.

### `RoutingTotals.all_requests`

Every request in the scope and window, routed or not.

### `RoutingSessions`

Follow-up turns: corrections of the answer before, and long conversations kept on their model.

### `RoutingSessions.follow_ups`

Turns the correction question was asked on (each counted once).

### `RoutingSessions.remembered`

Follow-ups whose previous turn's route was remembered.

### `RoutingSessions.escalated`

Corrections started above the tier of the answer they corrected (each turn once).

### `RoutingSessions.sticky`

Requests kept on the previous turn's model.

### `RoutingCorrectionRow`

Follow-ups after one previous route: a tier (with its rank) or a model.

### `RoutingCorrectionEvent`

One follow-up that corrected the previous answer.

### `RoutingTaskRow`

One kind of work ("" = none named).

### `RoutingTaskModelRow`

One kind of work served by one model; `share` is of the kind's own requests.

### `RoutingReport.picked_by`

Why a model other than its tier's first served: "", strength, native_api.

### `RoutingReport.by_previous_tier`

Follow-ups and corrections by the route that answered the turn before.

### `RoutingReport.recent_corrections`

The latest corrected follow-ups; null on surfaces that list no requests.
