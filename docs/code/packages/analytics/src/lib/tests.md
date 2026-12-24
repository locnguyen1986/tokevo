# packages/analytics/src/lib: tests

## query.test.tsx

### `InvalidateOnMount`

- `useEffect(() => {`: Mirrors the routes that drop the cache when their identity memo is created.

### `useAnalyticsQuery`

- `expect(fetcher).toHaveBeenCalledTimes(2);`: The child's first request started before the parent's effect and was aborted.
- `pending.resolve("abandoned answer");`: Resolving queues settlement ahead of the microtask scheduled by cleanup.

## ranges.test.ts

### `windowForPreset`

- `expect(windowForPreset("24h", new Date("2026-09-02T10:30:41.873Z"))).toEqual(windowForPreset("24h", now));`: Seconds and milliseconds never reach the window (they would re-key every query).

### `customWindow`

- `expect(resolveWindow("custom", start, end, new Date("2026-09-08T02:00:00.000Z"))).toEqual({ start, end });`: A bucket is preserved when it lies in the past relative to now; a window that reaches past now is refused like any other future end.

### `buckets and zero-fill`

- `expect(bucketSequence(day, "5min")).toHaveLength(288);`: 24h of 5-minute buckets: the bucket starting exactly at the end is excluded, mirroring the server's half-open window.

## ranges_presets.test.ts

### `calendar presets`

Today and This week are explicit UTC calendar windows; a custom window is refused when it reaches into the future, is reversed, or is too long.

- `expect(customWindow("2026-09-13T00:00:00Z", "2027-01-01T00:00:00Z", tuesday)).toBeNull();`: The precise-instant form (activity drilldowns) obeys the same bound.

## state.test.ts

### `view state ↔ search params`

- `expect(serializeViewState({ ...DEFAULT_VIEW_STATE, range: "7d", start: "2026-08-01", end: "2026-08-31" }))....`: Custom bounds are dropped when the range is a preset.

### `auto-routing URL`

- `expect(withReport.route).toBeUndefined();`: No request listing on this surface, so nothing to narrow.

### `default lens`

- `expect(serializeViewState(state).metric).toBeUndefined();`: The default stays out of the URL; an explicit requests view is kept.
