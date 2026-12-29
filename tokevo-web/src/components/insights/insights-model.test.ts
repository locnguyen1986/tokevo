import type { ValueReport, ValueResults } from "@tokevo/analytics";
import { expect, it } from "vitest";
import { closedTickets, pullRequests } from "./insights-model";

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
