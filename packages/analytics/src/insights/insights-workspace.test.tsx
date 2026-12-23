import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { invalidateAnalytics } from "../lib/query";
import { InsightsWorkspace, type InsightsViewState, useDigest } from "./insights-workspace";
import { TrendChart } from "./trend-chart";
import type { InsightsActivitySeries, InsightsQuery, InsightsSource } from "./types";

// Draws charts at a fixed size: jsdom measures every container as zero.
vi.mock("recharts", async (original) => {
  const actual = await original<typeof import("recharts")>();
  const { cloneElement } = await import("react");
  return { ...actual, ResponsiveContainer: ({ children }: { children: React.ReactElement<{ width: number; height: number }> }) => cloneElement(children, { width: 400, height: 160 }) };
});

beforeEach(() => invalidateAnalytics());
afterEach(() => vi.useRealTimers());

const query = (start: string): InsightsQuery => ({ window: { start, end: "2026-09-10" }, filters: {} });

describe("useDigest", () => {
  it("asks for a new digest once, and for the stored one after a range change", async () => {
    const calls: [string, boolean][] = [];
    const source = {
      key: "digest",
      digest: async (q: InsightsQuery, _tz: number, regenerate: boolean) => {
        calls.push([q.window.start, regenerate]);
        return { headline: q.window.start };
      },
    } as unknown as InsightsSource;
    const { result, rerender } = renderHook(({ q }) => useDigest(source, q, 0, true), { initialProps: { q: query("2026-09-01") } });
    await act(async () => {});
    act(() => result.current.regenerate());
    expect(result.current.regenerating).toBe(true);
    await act(async () => {});
    expect(result.current.regenerating).toBe(false);
    rerender({ q: query("2026-09-05") });
    await act(async () => {});
    expect(calls).toEqual([["2026-09-01", false], ["2026-09-01", true], ["2026-09-05", false]]);
  });

  it("keeps the current text when writing a new one fails", async () => {
    const digest = vi.fn().mockResolvedValueOnce({ headline: "stored" }).mockRejectedValueOnce(new Error("boom"));
    const source = { key: "digest-failure", digest } as unknown as InsightsSource;
    const { result } = renderHook(() => useDigest(source, query("2026-09-01"), 0, true));
    await act(async () => {});
    await act(async () => result.current.regenerate());
    expect(result.current.data).toEqual({ headline: "stored" });
    expect(result.current.error?.message).toBe("boom");
  });
});

describe("TrendChart", () => {
  it("draws the previous period its legend names", () => {
    const at = (date: string, active_seconds: number) => ({ date, active_seconds, sessions: 1, prompts: 1 });
    const series = { current: [at("2026-09-08", 3600), at("2026-09-09", 7200)], previous: [at("2026-09-06", 1800), at("2026-09-07", 900)] } as unknown as InsightsActivitySeries;
    const { container } = render(<TrendChart series={series} />);
    expect(screen.getByText("Previous period")).toBeTruthy();
    expect(container.querySelectorAll(".recharts-line-curve")).toHaveLength(1);
    expect(container.querySelectorAll(".recharts-area-curve")).toHaveLength(1);
  });
});

describe("InsightsWorkspace", () => {
  const summary = { sessions: 1, prompts: 1, active_seconds: 60, live_now: 0, members_with_telemetry: 1, members_in_scope: null, telemetry_coverage: null, members_without_telemetry: [], by_client: [], warnings: [] };
  const state = (over: Partial<InsightsViewState> = {}): InsightsViewState => ({ range: "7d", filters: {}, grain: "hour_weekday", ...over });
  const window = { start: "2026-09-01", end: "2026-09-07" };

  it("names silent members only while no filter narrows the page", async () => {
    const source = {
      key: "silent", title: "Acme", filterKeys: ["model", "teamId", "client"], supportsSessions: true,
      summary: async () => summary, heatmap: async () => ({ grain: "hour_weekday" }),
      members: async () => ({ members: [], warnings: [] }),
    } as unknown as InsightsSource;
    const roster = [{ user_id: 1, name: "Ann", email: "ann@example.test" }, { user_id: 2, name: "Bee", email: "bee@example.test" }];
    const props = { source, window, roster, onStateChange: () => undefined };
    const { rerender } = render(<InsightsWorkspace {...props} state={state()} />);
    await act(async () => {});
    expect(screen.getByText("2 sent no telemetry")).toBeTruthy();
    expect(screen.getByText("1 / 2")).toBeTruthy();
    for (const filters of [{ model: "m" }, { teamId: "5" }, { client: "codex-cli" }, { userId: "1" }, { apiKeyId: "k" }]) {
      rerender(<InsightsWorkspace {...props} state={state({ filters })} />);
      await act(async () => {});
      expect(screen.queryByText(/sent no telemetry/)).toBeNull();
      expect(screen.queryByText("1 / 2")).toBeNull();
      expect(screen.getByText("members matching the filters")).toBeTruthy();
    }
  });

  it("refreshes the heat map in Simple depth and moves a rolling window up to now", async () => {
    vi.useFakeTimers({ now: new Date("2026-09-08T00:10:00Z"), toFake: ["Date"] });
    const heatmap = vi.fn(async (_q: InsightsQuery) => ({ grain: "day", days: [] }));
    const source = { key: "platform", title: "Platform", filterKeys: [], supportsSessions: false, summary: async () => summary, heatmap } as unknown as InsightsSource;
    render(<InsightsWorkspace source={source} window={{ start: "2026-09-07T00:00:00.000Z", end: "2026-09-08T00:00:00.000Z" }} state={state({ range: "24h", grain: "day" })} onStateChange={() => undefined} />);
    await act(async () => {});
    heatmap.mockClear();
    fireEvent.click(screen.getByRole("button", { name: /refresh/i }));
    await act(async () => {});
    expect(heatmap).toHaveBeenCalled();
    expect(heatmap.mock.lastCall?.[0].window.end).toBe("2026-09-08T00:10:00.000Z");
  });
});
