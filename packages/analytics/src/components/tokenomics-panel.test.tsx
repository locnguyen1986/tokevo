import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { parseViewState } from "../lib/state";
import type { AnalyticsQuery, AnalyticsSource } from "../types";
import { SpendQualityTiles, TokenomicsPanel } from "./tokenomics-panel";

const results = (over = {}) => ({ accepted: 4, reported: 0, pending: 0, rejected: 1, reverted: 0, cost_usd: "20", failed_cost_usd: "4", cost_per_result: "5", cost_per_accepted: "5", ...over });
const query = { window: { start: "2026-06-01", end: "2026-06-08" }, filters: {} } as AnalyticsQuery;
const source = (key: string, over = {}) => ({
  key,
  summary: vi.fn().mockResolvedValue({ current: { estimated_cost_usd: "120", request_count: 300 }, previous: { estimated_cost_usd: "100", request_count: 280 } }),
  forecast: vi.fn().mockResolvedValue({ month: "2026-06-01T00:00:00Z", spent_usd: "120", forecast_usd: "500", low_usd: null, high_usd: null, basis_days: 9, unusual_days: [] }),
  waste: vi.fn().mockResolvedValue({ spend_usd: "120", requests: 300, waste_usd: "12", waste_requests: 9, share: 0.1, reasons: [], by_model: [], by_client: [], sessions_available: false, sessions: [] }),
  cache: vi.fn().mockResolvedValue({ requests: 300, input_tokens: 10, cache_read_tokens: 6, cache_write_tokens: 1, hit_rate: 0.6, spend_usd: "120", priced_spend_usd: "120", saved_on_reads_usd: "40", extra_on_writes_usd: "3", net_savings_usd: "37", by_model: [], by_client: [] }),
  value: vi.fn().mockResolvedValue({ outcomes: { results: results() }, previous_outcomes: { results: results({ cost_per_accepted: "10" }) } }),
  ...over,
}) as unknown as AnalyticsSource;

describe("Tokenomics", () => {
  it("puts the five figures first and reads each once", async () => {
    const s = source("t1");
    render(<TokenomicsPanel source={s} query={query} onNavigate={vi.fn()} showValue />);
    const tiles = await screen.findByTestId("analytics-kpis");
    await waitFor(() => {
      for (const part of ["Spend+20.0%$120.00", "This month ends at$500.00", "Spend worth a look$12.00", "Saved by caching$37.00", "Cost per accepted result-50.0%$5.00"]) {
        expect(tiles.textContent?.replace("−", "-")).toContain(part);
      }
    });
    for (const read of [s.summary, s.forecast, s.waste, s.cache, s.value]) expect(read).toHaveBeenCalledTimes(1);
  });

  it("says when a figure cannot be loaded or has no known price", async () => {
    const s = source("t2", { waste: vi.fn().mockRejectedValue(new Error("down")), cache: vi.fn().mockResolvedValue({ requests: 3, priced_spend_usd: "0", hit_rate: 0 }) });
    render(<SpendQualityTiles source={s} query={query} />);
    expect(await screen.findByText("Could not be loaded")).toBeTruthy();
    expect(await screen.findByText("No known price to compare with")).toBeTruthy();
  });

  it("opens old links to the Efficiency tab", () => {
    expect(parseViewState({ tab: "efficiency" }).tab).toBe("tokenomics");
  });
});
