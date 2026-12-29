# packages/analytics/src/lib

## cn.ts

### `cn`

Class composition — the same helper every @tokevo/ui component uses.

## colors.ts

Every colour is a design-system token. Series identity is fixed per metric (requests are always chart-1, completion tokens always chart-2, …) so the same thing reads the same across tiles, charts and legends, and dark mode follows the token rather than a hex value.

### `GROUP_COLORS`

Identity palette for grouped series and breakdown swatches (8 + "other").

### `CHART_CHROME`

Chrome shared by every chart: grid, axis and cursor come from the theme.

## format.ts

Formatting for the analytics surfaces. One module, so every tile, table and tooltip agrees on how a number, a dollar amount or a duration reads.

### `parseNumber`

Parses the API's decimal-string money (or a number) into a finite number.

### `formatInt`

Full-precision integer with grouping, for tables and tooltips.

### `formatCount`

A grouped integer with its noun agreed in number: "1 request", "12 requests".

### `formatCurrency`

Dollars with precision that follows the magnitude: sub-cent spend shows four decimals (a single cheap request is real money, not "$0.00"), whole dollars show two.

### `formatCurrencyCompact`

Compact dollars for axes: "$1.2K", "$0.004".

### `formatPercent`

0\.1234 → "12.3%". Rates are 0..1 on the wire.

### `Delta.ratio`

Relative change as a fraction (0.25 = +25%); null when there is no baseline.

### `computeDelta`

Relative change from the previous window; "new" when nothing came before.

### `tokensPerRequest`

Average tokens per request; 0 when nothing was requested.

### `share`

Share of a part in a whole, 0..1; 0 when the whole is empty.

### `formatDateTime`

"Aug 24, 2026 09:05:07" in the viewer's locale/zone.

### `formatDate`

"Aug 24" or "Aug 24, 2026" when the year differs from now.

### `formatRelative`

Relative "3h ago" for last-active columns.

### `shortModelName`

Shortens "anthropic/claude-sonnet-4-5-20250929" for tight cells; full name goes in title.

### `agentIdentityLabel`

Built-in agent identities read as their product names; a custom identity is opaque until auth's assignment projection names it (workspace redesign, the schema).

### `shortId`

"a3f1c5d2…5c6d" for a UUID no name was found for.

## query.ts

### `Entry`

One module-level cache, in-flight de-duplication and a short TTL make tab hops instant. Only same-scope filter changes may keep the previous answer.

### `Entry.discardReason`

Why the entry left the cache; "invalidate" marks its answer as not fresh.

### `Subscription`

Every mounted, enabled hook registers here, so invalidation reaches the subscriber even when its entry already settled, failed or expired.

### `invalidateAnalytics`

Drops cached answers and cancels obsolete work, optionally under a source's prefix. Every still-mounted subscriber under the prefix refetches; its earlier answer is reported stale, never as fresh, until the new one lands. A parent that invalidates on identity change should do so in a layout effect: it then runs before its children subscribe, so their first request is not started only to be aborted and repeated.

### `queryKey`

Stable key for a query; the original prefix remains usable for invalidation.

### `namespaceFromKey`

Only recognize the canonical queryKey shape when the first delimiter is the namespace boundary. Raw composite keys are annotated by callers with scope; guessing from a later delimiter could leak data across opaque namespaces.

### `pruneSettled`

Prune lazily on access/settlement, with no timers or unbounded metadata map. Active requests are not eviction candidates; abandonment removes them as soon as the final subscriber leaves, even if the fetcher ignores abort.

### `load`

- `cache.delete(key);`: A fetcher may resolve before the scheduled final-subscriber abort. Do not let abandoned work become a reusable settled cache answer.

### `unsubscribe`

- `entry.abortScheduled = true;`: React StrictMode temporarily tears down and recreates effects in one task. Give a same-key remount a chance to rejoin before aborting truly abandoned work.

### `QueryResult.isLoading`

True only while there is no data to show at all.

### `QueryResult.isFetching`

True while any fetch is running, including background refreshes.

### `QueryResult.isStale`

True when the data shown belongs to a previous key (a filter just changed).

### `QueryOptions.scope`

Identity/organization/pinned-source namespace for keys not made by queryKey.

### `QueryState.source`

The entry `data` came from; its later invalidation makes `data` stale.

### `QueryState.invalidated`

Set when an invalidation reached this subscriber after `data` arrived.

### `useAnalyticsQuery`

Subscribes to one cached query. `key` null disables it. The fetcher should forward its AbortSignal; only invalidation or the final departing subscriber cancels pending work. An unannotated opaque key cannot keep another key's data.

- `const subscription: Subscription = {`: Registered before load so no invalidation can fall between the two.
- `if (reason === "invalidate") setState((prev) => (prev.invalidated && prev.error === null ? prev : { ...prev...`: Whatever this subscriber holds predates the invalidation: report it stale and drop its error, then resubscribe to a new request.
- `const keep = keepPrevious && prev.key === cacheKey;`: Only this key's own earlier answer survives its failure: another key's data would be shown as the answer to this one.
- `notify((key) => key === cacheKey, "refetch");`: Co-subscribers of the replaced entry follow it to the new request.
- `const invalidated = state.invalidated === true || state.source?.discardReason === "invalidate";`: An answer whose entry was invalidated (even before this hook subscribed, e.g. read during render) is never presented as fresh.

## ranges.ts

Windows, buckets and the zero-fill that makes a time-series honest: a gap in the rollups is a bucket with nothing in it, and a chart that skips it lies about the shape of the traffic.

### `MAX_RELIABILITY_DAYS`

The reliability endpoints read the raw fact table with percentile sorts, so the server bounds their window (tokenusage.MaxReliabilitySpan). The client checks the same bound and skips the request past it, showing the aggregate tiles and an explanation instead of an error.

### `windowForPreset`

The window a preset means right now. The 24-hour preset is a rolling datetime window; day presets are whole calendar days (UTC) ending today, counting today — "7 days" is seven days, not eight.

- `const end = Math.floor(now.getTime() / 60_000) * 60_000;`: Floored to the minute: the window is part of every query key, so a millisecond-fresh `now` on each render would re-key — and refetch — every panel on every render.
- `const sinceMonday = (today.getUTCDay() + 6) % 7;`: ISO week: Monday through today, UTC. Sunday is day 0 and belongs to the week that began six days earlier.

### `customWindow`

Validates a custom `YYYY-MM-DD` pair; null when unusable. Reversed and over-long windows are refused, and so is a window ending after today (UTC): usage is historical, and a future bound would silently read as "through now" while claiming otherwise.

- `const instant = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,3})?Z$/;`: Activity drilldowns preserve a precise UTC bucket instead of silently falling back to seven days. The date picker still supplies whole dates.
- `return Number.isFinite(s) && Number.isFinite(e) && e > s && e <= now.getTime() && e - s <= MAX_CUSTOM_DAYS ...`: A drilldown that reaches past now would silently read as "through now".

### `resolveWindow`

Resolves view state into the window the API is asked for.

### `windowBounds`

Absolute bounds of a window: date-only bounds span whole UTC days.

### `windowDays`

Whole days a window covers (fractional for datetime windows).

### `reliabilityAvailable`

Whether a window is short enough for the reliability endpoints.

### `defaultGranularity`

Mirrors the server's default: ≤2 days → 5min, ≤14 days → hour, else day.

### `granularitiesFor`

Granularities worth offering for a window. Five-minute buckets stay legible up to a week (~2k points); hours up to 90 days; days always.

### `bucketStart`

Floors a time to its bucket start (UTC days for the day granularity).

### `bucketSequence`

Every bucket the window overlaps, in order — from the bucket containing the start up to but excluding a bucket starting exactly at the end, which is the server's half-open rule (a bucket that begins at the window end belongs to the next window). A day bucket ending at 23:59:59 is still included because its midnight start is strictly before that end. Bounded by a cap so a misconfigured window cannot allocate without end.

### `fillSeries`

Merges API points onto the full bucket sequence, zero-filling the gaps.

- `byBucket.set(t, {`: Two API rows can land in one client bucket (a day series across a zone boundary); sum rather than overwrite.

### `formatBucketLabel`

Axis/tooltip label for a bucket, sized to the window.

### `describeWindow`

Human description of a window for headers: "Aug 18 – Aug 24, 2026".

### `localDayWindow`

The days of the calendar, the heat map and the daily chart are the reader's own, so a day is opened by its two instants and not by its date, which would be a day in UTC. The end stops at now, because a window may not end in the future.

### `lastFullWeek`

The same week as the weekly summary of core: Monday to Sunday in UTC.

## routing.ts

The `tokevo/auto` routing vocabulary (core domain/routing/modelrouter), read as sentence fragments. One place, so the request detail and the routing report say the same thing about the same decision.

### `ROUTE_REASON_LABEL`

Why a request was served from its tier (Decision.Reason).

### `ROUTE_REASON_SHORT`

The same reasons as short labels, for lists and charts.

### `ROUTE_REJECTION_LABEL`

Why a candidate model was passed over (Rejection.Reason).

### `ROUTE_PICKED_BY_LABEL`

Why a model other than the tier's first servable one served (Decision.PickedBy).

### `taskLabel`

A kind of work for display; "" is a request with none named.

## state.ts

View state lives in the URL so a view is a link: a filtered, drilled-in picture can be pasted to a colleague and opens the same way. These helpers parse a search-params record tolerantly (garbage falls back to defaults) and serialise back omitting defaults, so the common URL stays short.

### `DEFAULT_VIEW_STATE`

Cost is the default lens: what an administrator asks first is "what did this spend", so charts, breakdowns and leaderboards open on usage cost and rank by it. Requests and tokens stay one click away.

### `FILTER_PARAM`

URL parameter names for filters (short, stable, human-readable).

### `ROUTE_REASONS`

Tier names are the administrator's: any short label; reasons are the router's vocabulary.

- `const ROUTE_REASONS = Object.keys(ROUTE_REASON_LABEL);`: The router's reasons, from the one vocabulary the labels are written for.

### `parseViewState`

Parses a search record (TanStack Router, URLSearchParams entries, …) into view state.

### `serializeViewState`

Serialises view state to search params, omitting defaults and empties.

### `conformViewState`

Makes a state valid for a source: drops filters and dimensions the surface does not honour, and the requests tab when it has none. Switching from an org view to the personal one must not carry a team filter along.

- `const route = source.supportsRequests ? state.route : undefined;`: The routing narrowing belongs to the request listing; a surface without one has nothing to narrow.

### `DIMENSION_LABELS`

Human labels for the dimension vocabulary.

### `DIMENSION_FILTER`

The filter a dimension's row drills into.

- `export const DIMENSION_FILTER: Partial<Record<BreakdownDimension, FilterKey>> = {`: A dimension without a filter key (workload class lives only on the fact table, and the rollup-backed totals cannot be narrowed by it) is shown in breakdowns and splits but is not clickable into a filter.
- `agent: "agentId",`: Agent identities are stable keys, so a row drills into the agent filter (the server answers it from the fact table within the reliability window).
- `tag: "tag",`: Tags are the caller's own labels, so a row filters to one (fact table, like the agent filter). "none" filters to untagged traffic.
