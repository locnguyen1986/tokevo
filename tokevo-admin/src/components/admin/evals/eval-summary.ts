import type { EvalCandidate, EvalRun } from "@/services/evals-service";

export const candidateName = (c: EvalCandidate) => (c.draft ? `${c.model} (draft policy)` : c.model);

export const scoreOf = (run: EvalRun, c: EvalCandidate) => (run.cases > 0 ? c.passed / run.cases : 0);

export const percent = (share: number) => `${(share * 100).toFixed(1).replace(/\.0$/, "")}%`;

export function usd(amount: string | undefined): string {
  if (amount === undefined) return "unknown";
  const value = Number(amount);
  if (!Number.isFinite(value)) return "unknown";
  if (value === 0) return "$0";
  return value < 0.01 ? `$${value.toFixed(6).replace(/0+$/, "")}` : `$${value.toFixed(value < 1 ? 4 : 2)}`;
}

export function costText(c: EvalCandidate): string {
  if (c.unpriced === 0) return usd(c.cost_usd);
  return `${usd(c.cost_usd)} + ${c.unpriced} unpriced`;
}

export function previousRun(runs: EvalRun[], run: EvalRun): EvalRun | undefined {
  return runs
    .filter((r) => r.set_digest === run.set_digest && r.created_at < run.created_at)
    .sort((a, b) => b.created_at.localeCompare(a.created_at))[0];
}

export function scoreChange(run: EvalRun, c: EvalCandidate, previous: EvalRun | undefined): number | undefined {
  const before = previous?.candidates.find((p) => p.model === c.model && Boolean(p.draft) === Boolean(c.draft));
  if (!previous || !before) return undefined;
  return scoreOf(run, c) - scoreOf(previous, before);
}

export function bestCandidates(run: EvalRun): number[] {
  const complete = run.candidates.map((c, i) => ({ i, passed: c.passed, cost: Number(c.cost_usd), priced: c.unpriced === 0 }));
  const top = Math.max(0, ...complete.map((c) => c.passed));
  if (top === 0) return [];
  const leaders = complete.filter((c) => c.passed === top);
  if (leaders.some((c) => !c.priced)) return leaders.map((c) => c.i);
  const cheapest = Math.min(...leaders.map((c) => c.cost));
  return leaders.filter((c) => c.cost === cheapest).map((c) => c.i);
}
