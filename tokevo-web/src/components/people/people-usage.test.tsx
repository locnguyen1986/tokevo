import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import type { AnalyticsQuery, AnalyticsSource, BreakdownRow } from "@tokevo/analytics";

import { UsageCell } from "./people-cells";
import { allUserRows } from "./people-data";

const sourceOf = (total: number) => {
  const breakdown = vi.fn(async (_q, _d, page: { limit: number; offset: number }) => ({
    dimension: "user",
    rows: Array.from({ length: Math.max(0, Math.min(page.limit, total - page.offset)) }, (_, i) => ({ key: String(page.offset + i) }) as BreakdownRow),
    total,
    limit: page.limit,
    offset: page.offset,
  }));
  return { breakdown, source: { breakdown } as unknown as AnalyticsSource };
};
const read = (source: AnalyticsSource) => allUserRows(source, {} as AnalyticsQuery, new AbortController().signal);

describe("allUserRows", () => {
  it("reads every page", async () => {
    const { source, breakdown } = sourceOf(450);
    const page = await read(source);
    expect(new Set(page.rows.map((r) => r.key)).size).toBe(450);
    expect(breakdown).toHaveBeenCalledTimes(3);
  });

  it("keeps the server's total when it stops early", async () => {
    const page = await read(sourceOf(5000).source);
    expect(page.rows).toHaveLength(2000);
    expect(page.total).toBe(5000);
  });
});

it("does not present unread usage as zero", () => {
  expect(renderToStaticMarkup(<UsageCell figures={null} unknown />)).toContain("Usage not loaded");
  expect(renderToStaticMarkup(<UsageCell figures={null} />)).toContain("No requests in this period");
});
