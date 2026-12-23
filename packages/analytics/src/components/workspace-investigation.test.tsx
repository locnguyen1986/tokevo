import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { AnalyticsWorkspace } from "./workspace";
import { createHttpAnalyticsSource } from "../source";
import { invalidateAnalytics } from "../lib/query";
import { DEFAULT_VIEW_STATE } from "../lib/state";
import type { AnalyticsViewState } from "../types";
import { FilterChips } from "./filter-chips";

beforeEach(() => invalidateAnalytics());

it("opens request investigations without depending on overview services", async () => {
  const read = vi.fn(async (url: string) => {
    if (url.includes("/requests?")) return { data: [{ id: 1, execution_id: "execution-1", model: "test-model", status: 200, billing_status: "pending", created_at: "2026-09-08T00:00:00Z" }] };
    throw new Error("Overview unavailable");
  });
  const source = createHttpAnalyticsSource({ key: "request-test:org42", title: "Test", base: "/analytics", fetchJson: read as never, dimensions: ["model"], filterKeys: ["model"], supportsRequests: true });
  render(<AnalyticsWorkspace source={source} state={{ ...DEFAULT_VIEW_STATE, tab: "requests" }} now={() => new Date("2026-09-08T00:00:00Z")} onStateChange={vi.fn()} requestTools={<p>Execution lookup</p>} renderRequestEvidence={() => <p>Host supplied evidence</p>} />);
  await screen.findByText("test-model");
  expect(screen.getByText("Execution lookup")).toBeTruthy();
  expect(screen.queryByText("Host supplied evidence")).toBeNull();
  expect(screen.queryByTestId("kpi-requests")).toBeNull();
  expect(read.mock.calls.every(([url]) => url.includes("/requests?"))).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Show request details" }));
  expect(screen.getByText("Host supplied evidence")).toBeTruthy();
});

it("keeps existing hosts compatible when they supply no evidence extensions", async () => {
  const source = createHttpAnalyticsSource({ key: "platform-requests", title: "Platform", base: "/analytics", fetchJson: vi.fn().mockResolvedValue({ data: [] }), dimensions: ["model"], filterKeys: ["model"], supportsRequests: true });
  render(<AnalyticsWorkspace source={source} state={{ ...DEFAULT_VIEW_STATE, tab: "requests" }} onStateChange={vi.fn()} />);
  await screen.findByText("No requests match");
  expect(screen.queryByText("Execution lookup")).toBeNull();
});

it("moves a rolling window up to now on refresh", async () => {
  const read = vi.fn(async (_url: string) => ({ data: [] }));
  const source = createHttpAnalyticsSource({ key: "rolling:org1", title: "T", base: "/analytics", fetchJson: read as never, dimensions: ["model"], filterKeys: ["model"], supportsRequests: true });
  let clock = new Date("2026-09-08T00:00:00Z");
  const now = () => clock;
  render(<AnalyticsWorkspace source={source} state={{ ...DEFAULT_VIEW_STATE, tab: "requests", range: "24h" }} now={now} onStateChange={vi.fn()} />);
  await screen.findByText("No requests match");
  clock = new Date("2026-09-08T00:10:00Z");
  fireEvent.click(screen.getByRole("button", { name: /refresh/i }));
  await waitFor(() => expect(decodeURIComponent(read.mock.lastCall?.[0] ?? "")).toContain("2026-09-08T00:10:00.000Z"));
});

it("starts a breakdown at its first page after its dimension changed on another tab", async () => {
  const read = vi.fn(async (url: string) => {
    if (!url.includes("/breakdown")) throw new Error("not under test");
    return { rows: Array.from({ length: 25 }, (_, i) => ({ key: `k${i}`, request_count: 1, total_tokens: 1, estimated_cost_usd: "1" })), total: 60, limit: 25, offset: 0 };
  });
  const source = createHttpAnalyticsSource({ key: "paging:org1", title: "T", base: "/analytics", fetchJson: read as never, dimensions: ["model", "provider"], filterKeys: ["model"], supportsRequests: false });
  const view = (over: Partial<AnalyticsViewState>) => <AnalyticsWorkspace source={source} state={{ ...DEFAULT_VIEW_STATE, ...over }} now={now} onStateChange={vi.fn()} />;
  const now = () => new Date("2026-09-08T00:00:00Z");
  const { rerender } = render(view({ tab: "breakdown", by: "model" }));
  await waitFor(() => expect(screen.getAllByRole("row").length).toBeGreaterThan(5));
  fireEvent.click(screen.getByRole("button", { name: /next/i }));
  await waitFor(() => expect(read.mock.calls.some(([url]) => url.includes("offset=25"))).toBe(true));
  rerender(view({ tab: "overview", by: "provider" }));
  await act(async () => {});
  read.mockClear();
  rerender(view({ tab: "breakdown", by: "provider" }));
  await act(async () => {});
  const pages = read.mock.calls.map(([url]) => url).filter((url) => url.includes("limit=25"));
  expect(pages).toHaveLength(1);
  expect(pages[0]).not.toContain("offset=25");
});

it("shows a removable chip for every active filter, the agent included", () => {
  const onRemove = vi.fn();
  render(<FilterChips filters={{ agentId: "codex" }} labelFor={(_k, v) => v} onRemove={onRemove} onClear={vi.fn()} />);
  fireEvent.click(screen.getByRole("button", { name: "Remove Agent filter" }));
  expect(onRemove).toHaveBeenCalledWith("agentId");
});
