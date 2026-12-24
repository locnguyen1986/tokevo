# packages/analytics

## vitest.config.ts

Logic-bearing helpers (windows, zero-fill, formatting, view-state round-trips, the query cache) run under node; the few render tests run under jsdom so they can assert on what a tile or a table actually shows.

## vitest.setup.ts

recharts' ResponsiveContainer measures itself with ResizeObserver, which jsdom does not implement. A no-op stub is enough: the render tests assert on legends, empty states and tiles, never on pixel geometry.
