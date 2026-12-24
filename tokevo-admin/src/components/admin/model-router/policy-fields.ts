import type { ModelRouterRule, ToolFailureEscalation } from "@/services/model-router-service";

export function parseModels(text: string): string[] {
  return text
    .split(/[\s,]+/)
    .map((m) => m.trim())
    .filter((m) => m !== "");
}

export function parseBounded(text: string, min: number, max: number): number | undefined {
  if (text.trim() === "") return undefined;
  const value = Number(text);
  if (!Number.isFinite(value) || value < min || value > max) return undefined;
  return value;
}

export function pruneStrengths(
  strengths: Record<string, string[]> | undefined,
  models: string[],
  tasks: string[],
): Record<string, string[]> | undefined {
  if (!strengths) return undefined;
  const inTier = new Set(models);
  const named = new Set(tasks);
  const out: Record<string, string[]> = {};
  for (const [model, kinds] of Object.entries(strengths)) {
    if (!inTier.has(model)) continue;
    const kept = [...new Set(kinds.filter((k) => named.has(k)))];
    if (kept.length > 0) out[model] = kept;
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

export function renameTask(
  strengths: Record<string, string[]> | undefined,
  from: string,
  to: string,
): Record<string, string[]> | undefined {
  if (!strengths || from === to) return strengths;
  return Object.fromEntries(Object.entries(strengths).map(([m, kinds]) => [m, kinds.map((k) => (k === from ? to : k))]));
}

export function toggleStrength(
  strengths: Record<string, string[]> | undefined,
  model: string,
  task: string,
): Record<string, string[]> {
  const next = { ...(strengths ?? {}) };
  const kinds = next[model] ?? [];
  next[model] = kinds.includes(task) ? kinds.filter((k) => k !== task) : [...kinds, task];
  if (next[model].length === 0) delete next[model];
  return next;
}

export function strengthHint(models: string[], strengths: Record<string, string[]> | undefined, preferNativeAPI: boolean): string | null {
  const marked = Object.keys(strengths ?? {}).filter((m) => (strengths?.[m] ?? []).length > 0 && models.includes(m));
  if (marked.length === 0) return null;
  if (models.length < 2) return "One candidate: its strengths change nothing.";
  if (!preferNativeAPI && marked.length === 1 && marked[0] === models[0]) {
    return "Only the first model has strengths, and it goes first anyway: they change nothing.";
  }
  return null;
}

export function parseWords(text: string): string[] {
  return [...new Set(text.split(/[\s,]+/).map((w) => w.trim().toLowerCase()).filter((w) => w !== ""))];
}

function renamed(names: string[] | undefined, from: string, to: string): string[] | undefined {
  return names?.map((n) => (n === from ? to : n));
}

export function renameRuleTier(rules: ModelRouterRule[] | undefined, from: string, to: string): ModelRouterRule[] | undefined {
  return rules?.map((r) => ({
    ...r,
    when: { ...r.when, tier: renamed(r.when.tier, from, to) },
    use: r.use.tier === from ? { tier: to } : r.use,
  }));
}

export function renameRuleTask(rules: ModelRouterRule[] | undefined, from: string, to: string): ModelRouterRule[] | undefined {
  return rules?.map((r) => ({ ...r, when: { ...r.when, task: renamed(r.when.task, from, to) } }));
}

export interface FailureFields {
  on: boolean;
  failures: string;
  turns: string;
  share: string;
}

export function failureFields(e: ToolFailureEscalation | null | undefined): FailureFields {
  return {
    on: Boolean(e),
    failures: String(e?.failures ?? 3),
    turns: String(e?.max_turns ?? 5),
    share: String(Math.round((e?.max_spend_share ?? 0.25) * 1000) / 10),
  };
}

export function parseFailureFields(f: FailureFields): ToolFailureEscalation | null | undefined {
  if (!f.on) return null;
  const failures = parseBounded(f.failures, 2, 20);
  const turns = parseBounded(f.turns, 0, 100);
  const share = parseBounded(f.share, 0, 100);
  if (failures === undefined || turns === undefined || share === undefined) return undefined;
  if (!Number.isInteger(failures) || !Number.isInteger(turns)) return undefined;
  return { failures, max_turns: turns, max_spend_share: share / 100 };
}
