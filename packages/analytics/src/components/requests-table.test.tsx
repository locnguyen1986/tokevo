import { act, render, renderHook, screen, fireEvent, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AnalyticsSource, Generation } from "../types";
import { RequestsTable, useRequestsFeed, type RequestsFeed } from "./requests-table";

afterEach(cleanup);

const row: Generation = {
  id: 1, model: "test-model", provider: "test-provider", prompt_tokens: 0,
  completion_tokens: 0, cache_read_tokens: 0, cache_creation_tokens: 0,
  total_tokens: 0, estimated_cost_usd: "0", stream: false, source: "passthrough",
  status: 200, billing_status: "final", created_at: "2026-09-05T00:00:00Z",
};
function feed(generation: Generation): RequestsFeed {
  return { rows: [generation], isLoading: false, isLoadingMore: false,
    hasMore: false, error: null, loadMore: () => {}, reload: () => {} };
}

describe("request usage presence", () => {
  it("shows unknown counts and cost while retaining the real finish reason", () => {
    render(<RequestsTable feed={feed({ ...row, usage_reported: false, finish_reason: "content_filter" })} />);
    expect(screen.getAllByText("Unknown")).toHaveLength(2);
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.getByText("content_filter")).toBeTruthy();
    expect(screen.getAllByText("Unknown")).toHaveLength(5);
    expect(screen.queryByText("0 / 0")).toBeNull();
  });
  it("preserves measured zeroes", () => {
    render(<RequestsTable feed={feed({ ...row, usage_reported: true, finish_reason: "stop" })} />);
    expect(screen.queryByText("Unknown")).toBeNull();
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.queryByText("Unknown")).toBeNull();
    expect(screen.getByText("0 / 0")).toBeTruthy();
  });
  it.each([undefined, null])("treats a missing usage flag (%s) as unknown", (usage_reported) => {
    render(<RequestsTable feed={feed({ ...row, usage_reported, finish_reason: "stop" })} />);
    expect(screen.getAllByText("Unknown")).toHaveLength(2);
    expect(screen.getByTitle("Usage unknown")).toBeTruthy();
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.getAllByText("Unknown")).toHaveLength(5);
    expect(screen.queryByText("0 / 0")).toBeNull();
  });
  it("recognizes legacy missing-usage markers", () => {
    render(<RequestsTable feed={feed({ ...row, finish_reason: "usage_not_reported" })} />);
    expect(screen.getAllByText("Unknown")).toHaveLength(2);
  });
});

describe("fusion answers", () => {
  const part = (id: number, part: string, cost: string): Generation => ({
    ...row, id, model: `${part}-${id}`, usage_reported: true, estimated_cost_usd: cost, fusion: { id: "f1", model: "acme/fused", part, of: 3 },
  });
  const show = (rows: Generation[]) => render(<RequestsTable feed={{ ...feed(row), rows }} />);

  it("adds up what the whole answer cost", () => {
    show([part(3, "judge", "0.5"), part(2, "panel", "0.25"), part(1, "panel", "0.25"), { ...row, id: 9, estimated_cost_usd: "7" }]);
    expect(screen.getByText("fusion judge")).toBeTruthy();
    fireEvent.click(screen.getByText("judge-3"));
    expect(screen.getByText("acme/fused · wrote the reply")).toBeTruthy();
    expect(screen.getByText("$1.00 for 3 requests")).toBeTruthy();
  });
  it("says when some of its requests are missing", () => {
    show([part(1, "panel", "0.25")]);
    fireEvent.click(screen.getByText("panel-1"));
    expect(screen.getByText(/for 1 request; 2 more not loaded or not recorded/)).toBeTruthy();
  });
});

describe("request investigation", () => {
  it.each([undefined, 0, 302])("does not invent success for status %s", (status) => {
    render(<RequestsTable feed={feed({ ...row, status, usage_reported: true })} />);
    expect(screen.queryByText("Success")).toBeNull();
    expect(screen.getByText(status ? `HTTP ${status}` : status === 0 ? "HTTP 0" : "Unknown")).toBeTruthy();
  });
  it("keeps recorded failures distinct from settlement and loads evidence only on expansion", () => {
    const evidence = vi.fn(() => <p>Exact settlement evidence</p>);
    render(<RequestsTable feed={feed({ ...row, status: 429, execution_id: "execution-1", api_key_id: "key-1" })} keyLabel={() => "Build key"} renderEvidence={evidence} />);
    expect(screen.getByText("Build key")).toBeTruthy();
    expect(evidence).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.getByText("execution-1")).toBeTruthy();
    expect(screen.getByText("final")).toBeTruthy();
    expect(screen.getByText("Exact settlement evidence")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Hide request details" }));
    expect(screen.queryByText("Exact settlement evidence")).toBeNull();
  });
});

describe("auto routing", () => {
  it("marks a tokevo/auto request and explains the choice in the detail", () => {
    render(<RequestsTable feed={feed({ ...row, usage_reported: true, model_route: {
      requested: "tokevo/auto", tier: "fast", classified_tier: "fast", reason: "classified", confidence: 0.97, cached: true,
    } })} />);
    expect(screen.getByText("auto")).toBeTruthy();
    expect(screen.getByTitle("tokevo/auto → test-model")).toBeTruthy();
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.getByText("tokevo/auto → fast tier · classified · confidence 0.97 · same turn as an earlier request")).toBeTruthy();
  });
  it("shows nothing extra for a request that named its model", () => {
    render(<RequestsTable feed={feed({ ...row, usage_reported: true })} />);
    expect(screen.queryByText("auto")).toBeNull();
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.queryByText("Auto routing")).toBeNull();
  });
});

it("clears a failed page's error when loading more is retried", async () => {
  const requests = vi.fn().mockResolvedValue({ data: [row], next_cursor: "c2" });
  const source = { key: "feed", requests } as unknown as AnalyticsSource;
  const query = { window: { start: "2026-09-01", end: "2026-09-02" }, filters: {} };
  const { result } = renderHook(() => useRequestsFeed(source, query, "all", true));
  await act(async () => {});
  requests.mockRejectedValueOnce(new Error("boom"));
  await act(async () => result.current.loadMore());
  expect(result.current.error?.message).toBe("boom");
  requests.mockResolvedValueOnce({ data: [{ ...row, id: 2 }] });
  await act(async () => result.current.loadMore());
  expect(result.current.rows).toHaveLength(2);
  expect(result.current.error).toBeNull();
});

describe("fallback", () => {
  it("shows an abandoned attempt as a fallback, not as a failure", () => {
    render(<RequestsTable feed={feed({ ...row, status: 529, error_class: "fallback" })} />);
    expect(screen.getByText("fell back · 529")).toBeTruthy();
  });
  it("names the models an auto-routed answer replaced", () => {
    render(<RequestsTable feed={feed({ ...row, model_route: { requested: "tokevo/auto", tier: "fast", reason: "classified", fallback_from: ["acme/large"] } })} />);
    fireEvent.click(screen.getByText("test-model"));
    expect(screen.getByText(/after acme\/large could not answer/)).toBeTruthy();
  });
});
