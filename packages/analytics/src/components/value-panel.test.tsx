import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { ValueOutcome, ValueReport, ValueResults } from "../types";
import { ValuePanel, costPerResult, kindLabel } from "./value-panel";

const results = (over: Partial<ValueResults> = {}): ValueResults => ({
  accepted: 0, reported: 0, pending: 0, rejected: 0, reverted: 0, cost_usd: "0", failed_cost_usd: "0", cost_per_result: null, cost_per_accepted: null, ...over,
});

const outcome = (over: Partial<ValueOutcome>): ValueOutcome => ({
  id: 1, revision: 2, acceptance_status: "reported", organization_id: 1, kind: "pr_merged", source: "cli", title: "Add export", metrics: {}, attribution: "runs" as ValueOutcome["attribution"],
  attributed_cost_usd: "4", attributed_tokens: 10, attributed_requests: 2, occurred_at: "2026-12-20T00:00:00Z", created_at: "2026-12-20T00:00:00Z", ...over,
});

const report = (r: ValueResults, recent: ValueOutcome[] = []): ValueReport => {
  const totals = { count: 3, attributed: 3, attributed_cost_usd: "12", attributed_tokens: 1, attributed_requests: 1, attributed_share: "0.5", spend_per_outcome: "8", lines_changed: 0, spend_per_kloc: null, results: r, failed_runs: 0 };
  const spend = { request_count: 1, total_prompt_tokens: 1, total_completion_tokens: 1, total_tokens: 2, estimated_cost_usd: "24", active_users: 1, active_keys: 1, active_models: 1 };
  const period = { start_date: "2026-12-01", end_date: "2026-12-31" };
  return {
    period, previous_period: period, spend, previous_spend: spend, outcomes: totals, previous_outcomes: { ...totals, results: results() },
    by_kind: [{ key: "pr_merged", count: 3, attributed_cost_usd: "12", attributed_tokens: 1, lines_changed: 0, cost_per_outcome: "4", cost_per_kloc: null, results: r }],
    by_workload_class: [], by_team: [{ team_id: 5, name: "Platform", results: r }, { team_id: null, name: "", results: results() }], metrics: {}, recent,
  };
};

describe("kindLabel", () => {
  it("labels the documented kinds and humanises the rest", () => {
    expect(kindLabel("pr_merged")).toBe("PR merged");
    expect(kindLabel("ticket_closed")).toBe("Ticket closed");
    expect(kindLabel("design_doc_shipped")).toBe("design doc shipped");
  });
});

describe("costPerResult", () => {
  it("prefers what was accepted and says when nothing was checked", () => {
    expect(costPerResult(results({ accepted: 2, reported: 1, cost_per_accepted: "5", cost_per_result: "4", failed_cost_usd: "2" }))).toEqual({
      label: "Cost per accepted result", value: "5", hint: "2 accepted · $2.00 went to failed work",
    });
    expect(costPerResult(results({ reported: 3, cost_per_result: "4" }))).toMatchObject({ label: "Cost per result", hint: "3 not checked yet" });
    expect(costPerResult(results({ rejected: 1, failed_cost_usd: "3" }))).toMatchObject({ value: null, hint: "$3.00 went to failed work" });
  });
});

describe("ValuePanel", () => {
  it("shows the cost of a result by team, and lets a permitted person decide", async () => {
    const onVerify = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("conflict"));
    const r = results({ accepted: 2, rejected: 1, cost_usd: "12", failed_cost_usd: "2", cost_per_result: "6", cost_per_accepted: "6" });
    const { rerender } = render(<ValuePanel report={report(r, [outcome({}), outcome({ id: 2, title: "Old fix", acceptance_status: "accepted" })])} onVerify={onVerify} />);
    expect(screen.getByTestId("value-kpi-per-result").textContent).toContain("$6.00");
    expect(screen.getByTestId("value-by-team").textContent).toContain("Platform");
    expect(screen.getByTestId("value-by-team").textContent).toContain("No team");
    fireEvent.click(screen.getByRole("button", { name: "Accept Add export" }));
    expect(onVerify).toHaveBeenCalledWith(expect.objectContaining({ id: 1, revision: 2 }), "accepted");
    fireEvent.click(screen.getByRole("button", { name: "Mark Old fix as reverted" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Not saved");
    rerender(<ValuePanel report={report(r, [outcome({})])} />);
    expect(screen.queryByRole("button", { name: "Accept Add export" })).toBeNull();
  });
});
