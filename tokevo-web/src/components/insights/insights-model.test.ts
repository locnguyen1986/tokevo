import type { ValueReport, ValueResults, Waste } from "@tokevo/analytics";
import { expect, it } from "vitest";
import type { WorkloadRun } from "@/services/economics-service";
import type { ProjectCost, WeekSummary } from "@/services/project-service";
import { changeParts, closedTickets, pullRequests, reportedTwoWays, resultTile, runResult, runStatus, sortProjects, weekHeadline, weekReason, weekSignals } from "./insights-model";

const none: ValueResults = { accepted: 0, reported: 0, pending: 0, rejected: 0, reverted: 0, cost_usd: "0", failed_cost_usd: "0", cost_per_result: null, cost_per_accepted: null };
const report = (kinds: Record<string, Partial<ValueResults> & { count?: number }>) =>
  ({ by_kind: Object.entries(kinds).map(([key, { count = 1, ...r }]) => ({ key, count, results: { ...none, ...r } })) }) as unknown as ValueReport;

it("divides only the linked cost, over the results that stand", () => {
  const r = pullRequests(report({ pr_merged: { accepted: 60, reported: 20, rejected: 3, cost_usd: "900" }, pull_request: { accepted: 6, reported: 4, cost_usd: "130" }, ticket_closed: { reported: 9, cost_usd: "124" } }));
  expect(r).toMatchObject({ count: 86, cost: 1030, rejected: 3 });
  expect(r.each).toBeCloseTo(11.98, 2);
});

it("keeps tickets apart from pull requests", () => {
  const r = closedTickets(report({ pr_merged: { accepted: 5, cost_usd: "50" }, ticket_closed: { accepted: 2, reported: 7, cost_usd: "124" } }));
  expect(r.count).toBe(9);
  expect(r.each).toBeCloseTo(13.78, 2);
});

it("has no unit cost without a standing result, even when money was spent", () => {
  expect(pullRequests(report({ pr_merged: { rejected: 2, reverted: 1, cost_usd: "40" } }))).toMatchObject({ count: 0, cost: 40, each: null });
  expect(pullRequests(report({}))).toMatchObject({ reports: 0, count: 0, cost: 0, each: null });
  expect(pullRequests(report({ pr_merged: { count: 4 } }))).toMatchObject({ reports: 4, count: 0, each: null });
});

const figures = (cost: string, before: string, requests = 10) => ({ cost_usd: cost, previous_cost_usd: before, requests, previous_requests: 8 });
const week = (over: Partial<WeekSummary> = {}): WeekSummary => ({
  start: "2026-12-07T00:00:00Z", end: "2026-12-14T00:00:00Z", total: figures("1404", "1080"), change_usd: "324", explained: null, unassigned: figures("0", "0"),
  grew: [], shrank: [], budgets: [], projects: 4, email_admins: false, email_unusual_days: false, email_configured: true, ...over,
});

it("says what a week cost, whatever came before it", () => {
  expect(weekHeadline(week())).toBe("AI work cost $1,404.00, 30% more than the week before.");
  expect(weekHeadline(week({ total: figures("540", "1080") }))).toContain("50% less");
  expect(weekHeadline(week({ total: figures("100", "100.4") }))).toContain("about the same");
  expect(weekHeadline(week({ total: figures("5", "0") }))).toContain("nothing to compare");
  expect(weekHeadline(week({ total: figures("0", "9", 0) }))).toBe("Nobody sent a request this week.");
});

it("names each part of a change with its own sign", () => {
  expect(weekReason(week({ explained: { requests_usd: "216", models_usd: "-72", other_usd: "0" } }))).toBe("The change: +$216.00 from more requests, -$72.00 from cheaper models.");
  expect(weekReason(week())).toBe("");
});

it("shows at most three things to look at, budgets first", () => {
  const waste = { reasons: [{ key: "failed", requests: 51, cost_usd: "34" }, { key: "repeated", requests: 186, cost_usd: "112" }] } as unknown as Waste;
  const change = { id: "prj_v1", name: "API v1 clean-up", ...figures("281", "64"), change_usd: "217", explained: null };
  const near = { id: "prj_a", name: "Checkout", monthly_budget_usd: "500", month_cost_usd: "430", state: "near" as const };
  const over = { id: "prj_b", name: "Billing", monthly_budget_usd: "100", month_cost_usd: "120", state: "over" as const };
  const all = weekSignals(week({ grew: [change], budgets: [near, over], unassigned: figures("702", "0") }), waste);
  expect(all.map((s) => s.kind)).toEqual(["budget", "project", "waste"]);
  expect(all[0].title).toBe("Billing is over its monthly budget");
  expect(all[1].title).toBe("API v1 clean-up cost $217.00 more");
  expect(weekSignals(week({ grew: [change], budgets: [{ ...over, id: change.id }] }), undefined).map((s) => s.kind)).toEqual(["budget"]);
  expect(all[2]).toMatchObject({ title: "$112.00 went to requests marked “Sent again”", detail: expect.stringContaining("186 requests") });
  expect(weekSignals(week({ unassigned: figures("702", "0") }), undefined).map((s) => s.kind)).toEqual(["unassigned"]);
  expect(weekSignals(week({ grew: [{ ...change, change_usd: "0.4" }] }), undefined)).toEqual([]);
});

it("tells nothing reported from nothing linked", () => {
  expect(resultTile(pullRequests(report({})))).toEqual({ value: "—", hint: "None reported yet" });
  expect(resultTile(pullRequests(report({ pr_merged: { count: 4 } })))).toMatchObject({ value: "—", hint: "Reported, none linked" });
  expect(reportedTwoWays(report({ pr_merged: {}, pull_request: {} }))).toBe(true);
  expect(reportedTwoWays(report({ pr_merged: {} }))).toBe(false);
});

it("sorts projects, and by name where two are equal", () => {
  const row = (name: string, cost: string, before: string, each: string | null) => ({ project: { name }, cost_usd: cost, previous_cost_usd: before, outcomes: { cost_per_pull_request: each } }) as unknown as ProjectCost;
  const rows = [row("Checkout", "674", "554", "13.17"), row("Billing", "309", "322", null), row("Clean-up", "281", "64", "30"), row("Archive", "309", "309", null)];
  const names = (sort: Parameters<typeof sortProjects>[1]) => sortProjects(rows, sort).map((r) => r.project.name);
  expect(names("cost")).toEqual(["Checkout", "Archive", "Billing", "Clean-up"]);
  expect(names("change")[0]).toBe("Clean-up");
  expect(names("pull_request").slice(0, 2)).toEqual(["Clean-up", "Checkout"]);
  expect(names("name")[0]).toBe("Archive");
});

it("labels each part of a change by its direction", () => {
  expect(changeParts(null)).toEqual([]);
  expect(changeParts({ requests_usd: "-40", models_usd: "12", other_usd: "0" }).map((p) => [p.label, p.usd])).toEqual([["Fewer requests", -40], ["Dearer models", 12], ["Everything else", 0]]);
});

it("says how a run ended, and links its result only to a web address", () => {
  const run = (over: Partial<WorkloadRun>) => ({ state: "completed", budget_reached: false, result: null, ...over }) as WorkloadRun;
  expect(runStatus(run({ state: "failed" }))).toEqual({ label: "Failed", stopped: false });
  expect(runStatus(run({ budget_reached: true }))).toEqual({ label: "Stopped at budget", stopped: true });
  expect(runResult(run({}))).toBeNull();
  const result = { kind: "pr_merged", status: "reported", title: "Add search", url: "https://github.com/a/b/pull/1" };
  expect(runResult(run({ result }))).toEqual({ title: "Add search", detail: "Merged pull request, reported", href: result.url });
  expect(runResult(run({ result: { ...result, title: "", url: "javascript:alert(1)" } }))).toEqual({ title: "Merged pull request", detail: "reported", href: null });
});
