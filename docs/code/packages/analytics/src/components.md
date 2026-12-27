# packages/analytics/src/components

## breakdown-panel.tsx

### `BreakdownTableProps.compact`

Compact form for the overview cards: fewer columns, no paging.

### `BreakdownTable`

The scope grouped by one dimension, with each row's share of the whole.

- `const showKey =`: The raw key is worth a second line only when it says something the name does not: a model's full id, a key's UUID. Member, team and organization ids are internal numbers.

### `BreakdownDonutProps.top`

Slices past this rank fold into "Other"; Donut's own default is 8.

### `BreakdownDonut`

The same page as a share donut, with the window total in the middle.

## cache-panel.tsx

### `CachePanel`

A row without a known price says "Not priced", because zero would read as "caching saved nothing".

## chart-tooltip.tsx

recharts' own tooltip styling is inline hex; this renders the tooltip on the design system instead. Passed as `content={<ChartTooltipContent … />}`; recharts injects active/payload/label at render time.

### `ChartTooltipContentProps.valueFormatter`

Formats one series value; receives the dataKey so a mixed chart can pick a formatter.

### `ChartTooltipContentProps.showTotal`

Adds a summed "Total" row when several series are shown.

### `ChartTooltipContentProps.hideZero`

Hides zero-valued series rows (grouped stacks get noisy otherwise).

### `ChartTooltipContent`

- `const key = String(p.dataKey ?? p.name ?? "");`: Series keys are unique within one chart; recharts hands each series' dataKey (or name for pies) through the payload.

## cost-to-serve-panel.tsx

Cost to serve beside the price charged, and the margin between them.

The platform charges the model's catalog price; the provider charged it by the serving provider model's price lines. This panel is the only place both figures sit together, so it says plainly how much of the window it can price: the margin is computed over PRICED requests only, and a low coverage means "we do not know", not "we are making money on those".

### `CostToServePanelProps.unavailable`

True when the window is too wide for the fact-table query (same rule as reliability).

## costs-panel.tsx

The Costs tab: what was spent, what it bought in tokens, and what can and cannot be measured. Every figure here is a recorded usage cost — the price charged for requests — and is labelled as distinct from wallet debits and settlement. Cache savings, forecasts and ROI have no documented baseline in this deployment, so they are stated as not established rather than shown.

### `CostsPanelProps.reliabilityAvailable`

Whether reliability (and so cache tokens) is available for this window.

### `CostsPanelProps.depth`

Advanced adds the previous-period comparison rows.

## donut.tsx

### `DonutProps.top`

Slices past this rank fold into "Other".

### `DonutProps.centerLabel`

Centre text: usually the total.

### `Donut`

Share of a whole, top-N plus "Other", coloured by the group palette.

- `if (key !== OTHER_KEY) onSliceClick(key);`: "Other" is a synthetic fold of the tail, not a row; there is nothing to drill into.

## export-focus-button.tsx

Export the current window as a FOCUS 1.2 CSV — the FinOps Foundation's open cost-and-usage shape that FinOps tooling ingests for cloud bills. The button fetches with the app's credentials and hands the browser a file; a plain link could not carry the bearer token.

## filter-chips.tsx

### `FilterChipsProps.labelFor`

Resolves a value to its display name (an API key's name, a member's email).

### `POSITION`

Keyed by every filter, so a new filter key does not compile until it has a place here: a filter without a chip narrows the page with nothing saying so.

### `FilterChips`

The active filters as removable chips; renders nothing when there are none.

## forecast-panel.tsx

### `ForecastPanel`

It ignores the window on purpose, so it says so. An unusual day opens the Overview for that day, where the models, people and keys behind it are.

## kpi-tiles.tsx

### `DeltaPolarity`

Which direction of change is good news for this figure.

### `KpiTileProps.hint`

Secondary line under the value: "vs 1.2K previous", a unit, a breakdown.

### `KpiTileProps.spark`

Points for the mini sparkline (already ordered in time).

### `KpiTile`

One figure with its change against the previous window and a sparkline.

- `hasSpark && !loading && "pb-9",`: Reserve the strip the sparkline paints in, so the hint never sits on it.

### `deltaOf`

Convenience: a delta from two raw numbers.

## leaderboard-panel.tsx

### `LeaderboardPanel`

- `return <LeaderboardBody key={queryKey(props.source.key, props.query, props.metric, props.dimension)} {...pr...`: A changed filter or sort must never retain a page offset or another member's rows.

## principal-badge.tsx

### `isAgentRow`

True when a member row's principal is one of the organization's agents.

### `AgentBadge`

Marks an organization's agent (a service account) wherever members are listed, so its usage never reads as a person's.

## reliability-panel.tsx

### `ReliabilityPanel`

Outcomes, latency percentiles, cache traffic and the error classes seen.

- `avg: p?.avg_duration_ms ?? null,`: Latency is measured, not counted: an empty bucket is a gap, not zero.

## requests-table.tsx

### `fusionCostLabel`

The parts of a fusion answer are recorded within seconds of each other, so they are nearly always among the loaded rows. When some are not, or were refused before anything was recorded, the label says how many.

### `useRequestsFeed`

Cursor-paginated feed of raw generations. The first page reloads whenever the query changes; "load more" appends the next cursor. Kept outside the shared cache on purpose — a feed of the newest rows should be fresh.

- `const routeKey = JSON.stringify(route ?? null);`: The route narrowing is compared by value: the view re-parses it from the URL, so its identity changes where its content does not.

### `modelRouteLabel`

modelRouteLabel reads an auto-routing decision as one line: what was asked, the tier, and why.

### `RequestsTableProps.keyLabel`

Names an API key id; falls back to a shortened id.

### `RequestsTableProps.showOrganization`

Shows the organization column (platform view).

### `RequestsTable`

Newest-first generations with an expandable per-row detail.

### `TagPills`

The request's own tags, up to two inline; the rest are counted and listed in the title and the expanded details.

## routing-panel.tsx

### `RoutingPanelProps.window`

The window the report covers, for the series' bucket labels.

### `RoutingPanelProps.onOpenRequests`

Opens the request listing narrowed to a tier or a reason. Absent where the surface has no listing (member and platform views): rows then do not link.

### `RoutingPanel`

The `tokevo/auto` routing quality report: how much traffic the router decides, what it saved against always using the strongest tier, how healthy the classifier is, and how each tier and model fared.

### `TierMixChart`

- `const rows = useMemo(() => {`: Every bucket of the window, empty ones included, so a quiet hour reads as a gap rather than two busy hours drawn side by side.

## routing-rules.tsx

### `RoutingRules`

RoutingRules is hidden when no rule met a request, and for a server that does not send `by_rule` yet.

## routing-sessions.tsx

### `RoutingSessions`

Follow-up turns: how often one corrected the answer before it, charged to the route that gave that answer, and how often a long conversation was kept on its model for the prompt cache. A high correction rate after a cheap tier is the clearest sign the router sends that tier work it cannot do.

## routing-task-matrix.tsx

### `RoutingTaskMatrix`

Kind of work × served model: how many requests of each kind each model took and how they fared. It is the evidence a tier's strengths should rest on — "is Fable better at front-end work than Astra here?" — so each cell carries the error and truncation rates beside the count, and its shade is the model's share of that kind's requests.

- `const tasks = [...named.slice(0, MAX_TASKS - 1), ...report.by_task.filter((t) => t.task === "")];`: Named kinds first, busiest first; the requests with none at the bottom.

## series-chart.tsx

### `SeriesChartProps.groupBy`

Set when the series carries groups; names the legend.

### `SeriesChart`

The main activity chart. Ungrouped it shows the metric over time (tokens split into prompt/completion); grouped it stacks the top groups of a dimension with the remainder folded into "Other" so the stack still sums to the true total. Buckets are zero-filled from the window, never from the data, so a quiet hour is a visible gap rather than a missing point.

- `const totals = new Map<string, number>();`: Rank groups by their metric over the whole window; that order is the stack order and the palette assignment.
- `let anyOther = false;`: "Other" is whatever the top groups do not account for. Cost arrives as decimal strings summed in floating point, so a residue below a millionth of the bucket is rounding, not a group.
- `const end = Math.min(time + step - 1, Date.now());`: The current bucket has not ended yet, and a window may not reach past now.

## states.tsx

### `Panel`

A dashboard panel: card surface, optional header row, padded body.

### `TableSkeleton`

Rows of skeleton lines standing in for a table (up to twelve).

## tag-filter.tsx

### `TAG_OPTIONS`

How many of the window's tags the picker offers before free text.

### `TAG_SHAPE`

The ingest shape (usagemeta.NormalizeTag): lower-cased and trimmed, then at most 64 characters of [a-z0-9._:/@-] starting with a letter or digit.

### `normalizeTag`

A typed tag in the form usage records store it, or null when it is not a tag.

### `TagFilterProps.query`

The page's query; the picker lists tags for its window and other filters, never its own tag.

### `TagFilter`

Narrows the workspace to one X-Tokevo-Tag label. The options are the window's tags (a `by=tag` breakdown under every other filter), so a person picks a tag that has traffic; anything else can be typed in.

## tokenomics-panel.tsx

### `SpendQualityTiles`

Three figures that need no other panel, so the weekly summary shows the same ones for its week. The keys of the queries match those of the panels below, so a figure and its panel share one request. A figure that fails says so and leaves the others alone.

## tool-panel.tsx

### `clientLabel`

Tool insights group every client outside the shared vocabulary as Unknown.

## toolbar.tsx

### `RangeToolbarProps.filters`

Rendered after the window description: filters that narrow the whole page (the tag picker).

### `RangeToolbarProps.trailing`

Rendered in the right-hand group, before Refresh: export and the like.

### `RangeToolbar`

Range presets, a custom-window popover, the bucket size and a refresh.

## waste-panel.tsx

### `WastePanel`

Says "worth a look" and not "wasted", because the server only knows that a request failed, was stopped, looks repeated or was cut off. Members are named by the host, because the read returns only ids.

## value-panel.tsx

The Value tab: the window's metered spend read against the outcomes the customer's tooling reported — what the tokens BOUGHT. The cost of a result covers linked work only and includes failed work ([ADR-0032](../../../../adr/0032-failed-work-is-part-of-the-cost-of-a-result.md)); spend per KLOC divides the whole bill (the same figure as the summary tile).

### `costPerResult`

One figure for the tile. Accepted results win; otherwise the hint says that nobody checked them. The delta is shown only when both windows have the same kind of figure.

### `ValuePanelProps.docsHref`

Where "how do I report an outcome" points.

### `ValuePanelProps.onInspectExecution`

The host decides whether this audience can investigate executions.

### `KIND_LABELS`

Human labels for the documented kinds; anything else is shown as typed.

### `money`

A ratio from the wire: null stays "—", never "$0.00".

### `ValuePanel`

- `{(!report || error || report.recent.length > 0) && (`: Aggregate-only views return no single outcomes.

## workspace.tsx

### `AnalyticsWorkspaceProps.header`

Rendered above the toolbar: the app's scope switcher / entity picker.

### `AnalyticsWorkspaceProps.requestTools`

App-provided investigation tools; reads keep the app's identity boundary.

### `AnalyticsWorkspaceProps.onOpenMember`

Opens a member; kind is "agent" when the principal is one of the organization's agents.

### `AnalyticsWorkspaceProps.showOrganizationColumn`

Platform view: show which organization a raw request belongs to.

### `AnalyticsWorkspaceProps.depth`

Information depth. "simple" is the summary: four tiles, the activity chart and the Overview / Costs / Reliability / Requests tabs. "advanced" (the default, for compatibility) adds previous-period comparison, the active-entity and p95 tiles, provider pricing, the split-by control and the Breakdown and Value tabs. Depth never changes what the surface authorises — an unavailable figure stays unavailable in either.

### `AnalyticsWorkspaceProps.now`

Injectable clock for deterministic windows in tests.

### `DEFAULT_NOW`

A stable default clock. A `now = () => new Date()` default PARAMETER is a new function on every render, which would make the window memo recompute, re-key every query and refetch the whole page in a loop.

### `useLabelRegistry`

Remembers every key→label pair the server has told us about (breakdown rows carry emails and names), so chips, legends and drilled headers can name a member or team without another request.

### `FILTER_DIMENSION`

Filters with a breakdown dimension behind them, which is where a chip learns its display name. A key absent here (the Insights-only `client`) has no breakdown: its chip shows the raw value and nothing is queried for it.

### `SERVER_LABELLED`

Dimensions the server labels (a member's email, a team's or organization's name).

### `FilterLabelLearner`

Learns the name behind an active filter the registry has not seen — a deep link straight into `?member=7` arrives before any breakdown row could have named member 7. One row of the filtered breakdown is exactly that entity, so a single tiny request fills the chip. Renders nothing.

### `SIMPLE_TABS`

The whole analytics view for one source: toolbar, filters, KPI tiles, the main series chart, and the overview / breakdown / reliability / requests tabs. State is owned by the app (usually the URL); the workspace only asks for changes.

- `const SIMPLE_TABS = new Set<WorkspaceTab>(["overview", "costs", "reliability", "requests"]);`: The tabs Simple shows; every other tab is investigation detail (Advanced).

### `AnalyticsWorkspace`

- `return <WorkspaceBody key={props.source.key} {...props} />;`: Keyed by the source: switching source — another level, another team, and (because the apps fold the principal and active org into the key) another identity — REMOUNTS everything below. No hook state, no keep-previous-data, no request feed, no learned label survives, so a sign-in or an impersonation can never briefly show the last principal's figures while the new ones load. The cache is keyed the same way; the apps clear it on identity change as well.

### `WorkspaceBody`

- `if (simple && !SIMPLE_TABS.has(next.tab)) next.tab = "overview";`: Simple keeps Overview, Costs, Tokenomics, Reliability and Requests; a URL that names an investigation tab lands on Overview until Advanced is switched on.
- `const unlabelled = SERVER_LABELLED.filter((key) => {`: Filters whose display name the page cannot derive locally and has not learned from a breakdown yet.
- `const tagBlocked = Boolean(view.filters.tag) && !reliabilityAvailable(window);`: A tag filter is answered from the fact table (no rollup carries tags), so past the reliability bound every figure would be a 400: skip the reads and say why instead.
- `const relAvailable = reliabilityAvailable(window);`: Reliability reads the raw fact table, so it is bounded to a shorter window than the rollup-backed aggregates; past that the request is skipped and the tiles/panel explain the limit rather than erroring.
- `const costToServeFn = source.costToServe;`: Cost to serve reads the fact table like reliability and shares its window rule; it exists only on surfaces with administrative standing.
- `const breakdownList = queryKey(source.key, "breakdown", query, activeBy, sort);`: The page belongs to one ranked list: any other window, filter, dimension or order, wherever it was changed, starts at its first page.
- `const routingFn = source.routing;`: The routing report reads the fact table too, under the same window rule.
- `const entityDim: BreakdownDimension | null = source.dimensions.includes("user")`: The sixth tile counts the entities the surface can drill into: keys on the personal view, members everywhere else (a distinct count is an aggregate, so the platform level shows it without naming anyone).
