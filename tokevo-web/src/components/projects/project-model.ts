import { formatCurrency, parseNumber } from "@tokevo/analytics";
import type { Explanation, ProjectSource, ProjectWindow, WeekSummary } from "@/services/project-service";

const BUDGET = /^\d{1,9}(\.\d{1,2})?$/;

export function budgetFrom(text: string): { value: string | null; valid: boolean } {
  const value = text.trim().replace(/^\$/, "").replace(/,/g, "");
  if (!value) return { value: null, valid: true };
  return { value, valid: BUDGET.test(value) && /[1-9]/.test(value) };
}

export function nameFromTag(tag: string): string {
  return tag.slice(tag.lastIndexOf("/") + 1).replace(/^repo:/, "");
}

export function sourceName(source: ProjectSource): string {
  return source.kind === "tag" ? source.value : source.label || `Key ${source.value.slice(0, 8)}`;
}

export function signedCurrency(value: string | number): string {
  const n = parseNumber(value);
  return n > 0 ? `+${formatCurrency(n)}` : formatCurrency(n);
}

export function budgetPercent(spent: string, budget: string): number {
  const limit = parseNumber(budget);
  return limit > 0 ? Math.round((parseNumber(spent) / limit) * 100) : 0;
}

export function explanationText(e: Explanation | null): string {
  if (!e) return "";
  const parts: [string, string][] = [
    [e.requests_usd, parseNumber(e.requests_usd) < 0 ? "from fewer requests" : "from more requests"],
    [e.models_usd, parseNumber(e.models_usd) < 0 ? "from cheaper models" : "from dearer models"],
    [e.other_usd, "from the size of requests, cache use and prices"],
  ];
  return parts.filter(([usd]) => Math.abs(parseNumber(usd)) >= 0.005).map(([usd, why]) => `${signedCurrency(usd)} ${why}`).join(", ");
}

export function weekLabel(start: string, end: string): string {
  const day = (iso: string, offset = 0) =>
    new Date(Date.parse(iso) - offset).toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" });
  return `${day(start)} – ${day(end, 1)}`;
}

const DAY = 86_400_000;

export function weekWindow(week: Pick<WeekSummary, "start" | "end">): ProjectWindow {
  return { start: week.start.slice(0, 10), end: new Date(Date.parse(week.end) - DAY).toISOString().slice(0, 10) };
}
