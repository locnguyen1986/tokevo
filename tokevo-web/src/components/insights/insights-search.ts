import { localDayWindow } from "@tokevo/analytics";

import type { SearchRecord } from "@/lib/search-record";
import type { ProjectWindow } from "@/services/project-service";

export const INSIGHTS_VIEWS = ["overview", "delivery", "efficiency", "people"] as const;
export type InsightsView = (typeof INSIGHTS_VIEWS)[number];

const ACTIVITY_PARAMS = ["scope", "team", "range", "start", "end", "grain", "sort", "session", "model", "key", "member", "filter_team", "client", "q", "theme"];

export function insightsView(search: SearchRecord): InsightsView {
  const asked = INSIGHTS_VIEWS.find((v) => v === search.view);
  if (asked) return asked;
  return ACTIVITY_PARAMS.some((p) => search[p] !== undefined) ? "people" : "overview";
}

export function viewSearch(search: SearchRecord, view: InsightsView): SearchRecord {
  const { session: _session, ...rest } = search;
  return { ...rest, view };
}

export function activitySearch(window: ProjectWindow, extra: SearchRecord = {}): SearchRecord {
  return { view: "people", scope: "org", range: "custom", start: window.start, end: window.end, ...extra };
}

export function reportSearch(window: ProjectWindow, tab: "tokenomics"): SearchRecord {
  return { scope: "org", tab, range: "custom", start: window.start, end: window.end };
}

const DAY_KEEPS = ["scope", "team", "model", "key", "filter_team", "client"];

export function daySearch(search: SearchRecord, date: string, extra: SearchRecord = {}): SearchRecord | null {
  const window = localDayWindow(date);
  if (!window) return null;
  const kept = Object.fromEntries(DAY_KEEPS.flatMap((k) => (search[k] === undefined ? [] : [[k, search[k]]])));
  return { ...kept, ...extra, range: "custom", start: window.start, end: window.end };
}

const ORIGINS = { overview: "/insights", people: "/insights", activities: "/activities" } as const;
export type Origin = keyof typeof ORIGINS;
const CARRIED = ["scope", "team", "range", "start", "end", "grain", "sort", "model", "key", "filter_team", "client", "q", "theme"];
const FROM = "from_";

export function memberSearch(search: SearchRecord, from: Origin): SearchRecord {
  const out: SearchRecord = { from };
  for (const k of CARRIED) if (search[k] !== undefined) out[`${FROM}${k}`] = search[k];
  if (from === "overview") return { from };
  for (const k of ["range", "start", "end"]) if (search[k] !== undefined) out[k] = search[k];
  return out;
}

export function originSearch(search: SearchRecord): SearchRecord {
  return Object.fromEntries(Object.entries(search).filter(([k]) => k === "from" || k.startsWith(FROM)));
}

export function originOf(search: SearchRecord): { to: "/insights" | "/activities"; search: SearchRecord } {
  const from = Object.hasOwn(ORIGINS, String(search.from)) ? (search.from as Origin) : "people";
  if (from === "overview") return { to: "/insights", search: { view: "overview" } };
  const back: SearchRecord = from === "people" ? { view: "people" } : {};
  for (const k of CARRIED) if (search[`${FROM}${k}`] !== undefined) back[k] = search[`${FROM}${k}`];
  return { to: ORIGINS[from], search: back };
}
