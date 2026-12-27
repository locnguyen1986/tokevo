import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { AnalyticsQuery, AnalyticsSource, SpendForecast } from "../types";
import { ForecastPanel } from "./forecast-panel";

const base: SpendForecast = { month: "2026-06-01T00:00:00Z", spent_usd: "1420", forecast_usd: "2300", low_usd: "2150", high_usd: "2490", basis_days: 28, unusual_days: [] };
const query = { window: { start: "2026-06-01", end: "2026-06-08" }, filters: {} } as AnalyticsQuery;
const show = (key: string, over: Partial<SpendForecast>, onNavigate = vi.fn()) => {
  render(<ForecastPanel query={query} onNavigate={onNavigate} source={{ key, forecast: vi.fn().mockResolvedValue({ ...base, ...over }) } as unknown as AnalyticsSource} />);
  return onNavigate;
};

describe("ForecastPanel", () => {
  it("says what the month ends at, and the range", async () => {
    show("a", {});
    const text = (await screen.findByTestId("spend-forecast")).textContent;
    expect(text).toContain("At this pace, June ends at $2,300.00");
    expect(text).toContain("$1,420.00 so far. Between $2,150.00 and $2,490.00");
    expect(text).not.toContain("Unusual");
  });

  it("gives no forecast from a few days", async () => {
    show("b", { forecast_usd: null, low_usd: null, high_usd: null, basis_days: 3 });
    const text = (await screen.findByTestId("spend-forecast")).textContent;
    expect(text).toContain("June so far: $1,420.00");
    expect(text).toContain("needs seven complete days");
  });

  it("opens an unusual day", async () => {
    const onNavigate = show("c", { unusual_days: [{ day: "2026-06-16T00:00:00Z", cost_usd: "180", usual_usd: "42" }] });
    fireEvent.click(await screen.findByRole("button", { name: /See what caused Jun 16/ }));
    expect(onNavigate).toHaveBeenCalledWith({ range: "custom", start: "2026-06-16", end: "2026-06-16", granularity: undefined, tab: "overview" });
  });
});
