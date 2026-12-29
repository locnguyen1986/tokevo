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
