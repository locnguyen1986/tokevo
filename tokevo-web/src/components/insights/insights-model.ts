import { formatCount, formatCurrency, formatInt, formatPercent, parseNumber, wasteReason, type ValueReport, type Waste } from "@tokevo/analytics";

import { explanationText } from "@/components/projects/project-model";
import type { WorkloadRun } from "@/services/economics-service";
import type { Explanation, ProjectCost, WeekSummary } from "@/services/project-service";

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

export function resultTile(r: LinkedResults): { value: string; hint: string } {
  if (r.count > 0) return { value: formatInt(r.count), hint: `${formatCurrency(r.each)} each` };
  return { value: "—", hint: r.reports > 0 ? "Reported, none linked" : "None reported yet" };
}

const FLAT = 0.01;

export function weekHeadline(week: WeekSummary): string {
  const now = parseNumber(week.total.cost_usd);
  const before = parseNumber(week.total.previous_cost_usd);
  if (week.total.requests === 0) return "Nobody sent a request this week.";
  if (before <= 0) return `AI work cost ${formatCurrency(now)}, with nothing to compare in the week before.`;
  const change = (now - before) / before;
  if (Math.abs(change) < FLAT) return `AI work cost ${formatCurrency(now)}, about the same as the week before.`;
  return `AI work cost ${formatCurrency(now)}, ${formatPercent(Math.abs(change), 0)} ${change > 0 ? "more" : "less"} than the week before.`;
}

export function weekReason(week: WeekSummary): string {
  const text = explanationText(week.explained);
  return text ? `The change: ${text}.` : "";
}

export type Signal =
  | { kind: "budget"; id: string; title: string; detail: string }
  | { kind: "project"; id: string; title: string; detail: string }
  | { kind: "waste"; title: string; detail: string }
  | { kind: "unassigned"; title: string; detail: string };

const MOVED_USD = 1;
const UNASSIGNED_SHARE = 0.2;
const SHOWN = 3;

export function weekSignals(week: WeekSummary, waste: Waste | undefined): Signal[] {
  const out: Signal[] = [];
  const budget = week.budgets.find((b) => b.state === "over") ?? week.budgets[0];
  if (budget) {
    out.push({ kind: "budget", id: budget.id, title: `${budget.name} is ${budget.state === "over" ? "over" : "near"} its monthly budget`, detail: `${formatCurrency(budget.month_cost_usd)} of ${formatCurrency(budget.monthly_budget_usd)} this month. A project budget does not stop requests.` });
  }
  const grew = week.grew.find((p) => p.id !== budget?.id);
  if (grew && parseNumber(grew.change_usd) >= MOVED_USD) {
    out.push({ kind: "project", id: grew.id, title: `${grew.name} cost ${formatCurrency(grew.change_usd)} more`, detail: `${formatCurrency(grew.cost_usd)} this week, ${formatCurrency(grew.previous_cost_usd)} the week before.` });
  }
  const reason = [...(waste?.reasons ?? [])].sort((a, b) => parseNumber(b.cost_usd) - parseNumber(a.cost_usd))[0];
  if (reason && parseNumber(reason.cost_usd) >= 0.01) {
    out.push({ kind: "waste", title: `${formatCurrency(reason.cost_usd)} went to requests marked “${wasteReason(reason.key)}”`, detail: `${formatCount(reason.requests, "request")}. Look at them before you decide: some are normal.` });
  }
  const total = parseNumber(week.total.cost_usd);
  const loose = total > 0 ? parseNumber(week.unassigned.cost_usd) / total : 0;
  if (week.projects > 0 && loose >= UNASSIGNED_SHARE) {
    out.push({ kind: "unassigned", title: `${formatPercent(loose, 0)} of the cost is in no project`, detail: `${formatCurrency(week.unassigned.cost_usd)}. Add its tags or keys to a project.` });
  }
  return out.slice(0, SHOWN);
}

export function reportedTwoWays(report: ValueReport): boolean {
  return PULL_REQUESTS.every((kind) => report.by_kind.some((k) => k.key === kind && k.count > 0));
}

export type ProjectSort = "cost" | "change" | "name" | "pull_request";
export const PROJECT_SORTS: { id: ProjectSort; label: string }[] = [
  { id: "cost", label: "Highest cost" },
  { id: "change", label: "Largest increase" },
  { id: "pull_request", label: "Dearest pull request" },
  { id: "name", label: "Name" },
];

export function sortProjects(rows: ProjectCost[], sort: ProjectSort): ProjectCost[] {
  const of = (p: ProjectCost) => sort === "change" ? parseNumber(p.cost_usd) - parseNumber(p.previous_cost_usd) : sort === "pull_request" ? parseNumber(p.outcomes.cost_per_pull_request) : parseNumber(p.cost_usd);
  return [...rows].sort((a, b) => (sort === "name" ? 0 : of(b) - of(a)) || a.project.name.localeCompare(b.project.name));
}

export interface ChangePart { id: "requests" | "models" | "other"; label: string; detail: string; usd: number }

export function changeParts(e: Explanation | null): ChangePart[] {
  if (!e) return [];
  const requests = parseNumber(e.requests_usd);
  const models = parseNumber(e.models_usd);
  return [
    { id: "requests", label: requests < 0 ? "Fewer requests" : "More requests", detail: "", usd: requests },
    { id: "models", label: models < 0 ? "Cheaper models" : "Dearer models", detail: "The same number of requests, on other models", usd: models },
    { id: "other", label: "Everything else", detail: "The size of requests, cache use and prices", usd: parseNumber(e.other_usd) },
  ];
}

export const RUNS_GUIDE = "https://github.com/locnguyen1986/tokevo/blob/main/tokevo-cli/docs/run-command.md";

export function budgetUse(runs: WorkloadRun[]): number | null {
  const open = runs.filter((r) => r.state === "running" && !r.budget_reached && Number(r.budget_usd) > 0);
  return open.length ? Math.max(...open.map((r) => Number(r.cost_usd) / Number(r.budget_usd))) : null;
}

export function runStatus(run: WorkloadRun): { label: string; stopped: boolean } {
  if (run.budget_reached) return { label: "Stopped at budget", stopped: true };
  return { label: { running: "Not closed", completed: "Completed", failed: "Failed" }[run.state] ?? run.state, stopped: false };
}

const RESULT_KINDS: Record<string, string> = { pr_merged: "Merged pull request", pull_request: "Pull request", ticket_closed: "Closed ticket" };

export function runResult(run: WorkloadRun): { title: string; detail: string; href: string | null } | null {
  if (!run.result) return null;
  const kind = RESULT_KINDS[run.result.kind] ?? run.result.kind.replace(/_/g, " ");
  const title = run.result.title?.trim();
  return { title: title || kind, detail: [title ? kind : "", run.result.status].filter(Boolean).join(", "), href: /^https?:\/\//i.test(run.result.url ?? "") ? run.result.url! : null };
}
