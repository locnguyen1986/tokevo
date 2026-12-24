# packages/analytics/src/components: tests

## costs-panel.test.tsx

### `CostsPanel`

- `expect(screen.getAllByText("$12.50")).toHaveLength(2);`: The usage cost, and 12.50 / 1M tokens × 1M = $12.50 per 1M tokens.
- `expect(screen.queryByText("Previous period")).toBeNull();`: Simple has no previous-period rows.

## series-chart.test.tsx

### `SeriesChart`

- `const series: Series = {`: Two groups whose decimal costs sum to the bucket's total exactly in decimal but not in binary floating point.

## workspace-costs.test.tsx

### `Costs tab data`

The Costs tab is visible in Simple and Advanced alike, and it is fed by the summary and reliability queries. Those queries are gated on the active tab (the Requests, Value and Tools tabs do not need them), so the gate must name "costs" — otherwise the tab renders its empty states with no request made.
