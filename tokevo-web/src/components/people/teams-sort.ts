import type { BreakdownRow } from "@tokevo/analytics";
import type { OrgTeam } from "@/services/admin-service";
import { type UsageFigures, figuresFrom } from "./people-data";

export type TeamSortKey = "usage" | "name" | "tokens" | "unit";
export type SortDirection = "asc" | "desc";

export interface TeamSort {
  key: TeamSortKey;
  direction: SortDirection;
}

const USAGE_KEYS: TeamSortKey[] = ["usage", "tokens", "unit"];
const ADVANCED_KEYS: TeamSortKey[] = ["tokens", "unit"];

export const DEFAULT_SORT: TeamSort = { key: "usage", direction: "desc" };
export const NO_USAGE_SORT: TeamSort = { key: "name", direction: "asc" };

export function initialDirection(key: TeamSortKey): SortDirection {
  return key === "name" ? "asc" : "desc";
}

function isUsageKey(key: TeamSortKey): boolean {
  return USAGE_KEYS.includes(key);
}

export function effectiveSort(requested: TeamSort, { canViewUsage, advanced }: { canViewUsage: boolean; advanced: boolean }): TeamSort {
  if (isUsageKey(requested.key) && !canViewUsage) return NO_USAGE_SORT;
  if (ADVANCED_KEYS.includes(requested.key) && !advanced) return canViewUsage ? DEFAULT_SORT : NO_USAGE_SORT;
  return requested;
}

export function readSort(search: Record<string, string | undefined>): TeamSort {
  const key = search.sort;
  const dir = search.dir;
  const valid: TeamSortKey[] = ["usage", "name", "tokens", "unit"];
  if (!key || !valid.includes(key as TeamSortKey)) return DEFAULT_SORT;
  const k = key as TeamSortKey;
  return { key: k, direction: dir === "asc" || dir === "desc" ? dir : initialDirection(k) };
}

export function sortSearch(sort: TeamSort): { sort?: string; dir?: string } {
  if (sort.key === DEFAULT_SORT.key && sort.direction === DEFAULT_SORT.direction) {
    return { sort: undefined, dir: undefined };
  }
  return {
    sort: sort.key,
    dir: sort.direction === initialDirection(sort.key) ? undefined : sort.direction,
  };
}

export function nextSort(current: TeamSort, key: TeamSortKey): TeamSort {
  if (current.key !== key) return { key, direction: initialDirection(key) };
  return { key, direction: current.direction === "asc" ? "desc" : "asc" };
}

export function unitCostOf(figures: UsageFigures | null): number | null {
  if (!figures || figures.requests <= 0) return null;
  return figures.cost / figures.requests;
}

function valueOf(key: TeamSortKey, figures: UsageFigures | null): number | null {
  switch (key) {
    case "usage":
      return figures ? figures.cost : null;
    case "tokens":
      return figures ? figures.tokens : null;
    case "unit":
      return unitCostOf(figures);
    case "name":
      return null;
  }
}

export function sortTeams(teams: OrgTeam[], sort: TeamSort, usageByTeam: Map<string, BreakdownRow>): OrgTeam[] {
  const byName = (a: OrgTeam, b: OrgTeam) => a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
  const figures = new Map<number, UsageFigures | null>();
  for (const t of teams) figures.set(t.internal_id, figuresFrom(usageByTeam.get(String(t.internal_id))));

  return [...teams].sort((a, b) => {
    if (sort.key === "name") {
      const cmp = byName(a, b);
      return sort.direction === "asc" ? cmp : -cmp;
    }
    const av = valueOf(sort.key, figures.get(a.internal_id) ?? null);
    const bv = valueOf(sort.key, figures.get(b.internal_id) ?? null);
    if (av === null && bv === null) return byName(a, b);
    if (av === null) return 1;
    if (bv === null) return -1;
    if (av === bv) return byName(a, b);
    return sort.direction === "asc" ? av - bv : bv - av;
  });
}
