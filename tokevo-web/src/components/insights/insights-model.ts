import { parseNumber, type ValueReport } from "@tokevo/analytics";

export interface LinkedResults {
  reports: number;
  count: number;
  cost: number;
  each: number | null;
  accepted: number;
  reported: number;
  pending: number;
  rejected: number;
  reverted: number;
}

const PULL_REQUESTS = ["pr_merged", "pull_request"];

function linked(report: ValueReport, kinds: string[]): LinkedResults {
  const out: LinkedResults = { reports: 0, count: 0, cost: 0, each: null, accepted: 0, reported: 0, pending: 0, rejected: 0, reverted: 0 };
  for (const { key, count, results: r } of report.by_kind) {
    if (!kinds.includes(key)) continue;
    out.reports += count;
    out.count += r.accepted + (key === "pull_request" ? 0 : r.reported);
    out.cost += parseNumber(r.cost_usd);
    out.accepted += r.accepted;
    out.reported += r.reported;
    out.pending += r.pending;
    out.rejected += r.rejected;
    out.reverted += r.reverted;
  }
  out.each = out.count > 0 ? out.cost / out.count : null;
  return out;
}

export const pullRequests = (report: ValueReport) => linked(report, PULL_REQUESTS);
export const closedTickets = (report: ValueReport) => linked(report, ["ticket_closed"]);
