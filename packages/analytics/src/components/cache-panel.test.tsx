import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { AnalyticsQuery, AnalyticsSource, CacheFigures, CacheReport } from "../types";
import { CachePanel } from "./cache-panel";

const figures = (over: Partial<CacheFigures> = {}): CacheFigures => ({
  requests: 10, input_tokens: 1000, cache_read_tokens: 800, cache_write_tokens: 100, hit_rate: 0.8,
  spend_usd: "20", priced_spend_usd: "20", saved_on_reads_usd: "9", extra_on_writes_usd: "2", net_savings_usd: "7", ...over,
});
const query = { window: { start: "2026-12-01", end: "2026-12-08" }, filters: {} } as AnalyticsQuery;
const show = (key: string, report: Partial<CacheReport>) =>
  render(<CachePanel query={query} source={{ key, cache: vi.fn().mockResolvedValue({ period: { start_date: "", end_date: "" }, ...figures(), by_model: [], by_client: [], ...report }) } as unknown as AnalyticsSource} />);

describe("CachePanel", () => {
  it("shows the savings after the cost of writing, and which tool to look at", async () => {
    show("a", { by_client: [{ key: "writer", note: "costs_more", ...figures({ net_savings_usd: "-1" }) }] });
    const text = (await screen.findByTestId("cache-savings")).textContent;
    for (const part of ["$7.00", "$9.00", "$2.00", "80.0%", "Costs more than it saves"]) expect(text).toContain(part);
    expect(screen.queryByTestId("cache-unpriced")).toBeNull();
  });

  it("says which spend has no known price instead of calling it zero", async () => {
    show("b", { priced_spend_usd: "0", net_savings_usd: "0", by_model: [{ key: "old", note: "", ...figures({ priced_spend_usd: "0", net_savings_usd: "0" }) }] });
    expect((await screen.findByTestId("cache-unpriced")).textContent).toContain("$20.00 of $20.00");
    expect(screen.getByText("Not priced")).toBeTruthy();
    expect(screen.getAllByText("—").length).toBe(3);
  });
});
