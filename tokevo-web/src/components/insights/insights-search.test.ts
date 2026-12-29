import { expect, it } from "vitest";
import type { SearchRecord } from "@/lib/search-record";
import { activitySearch, daySearch, insightsView, memberSearch, originOf, originSearch, viewSearch } from "./insights-search";

it("opens the team's activity for an address from before the views", () => {
  const addresses: SearchRecord[] = [{ scope: "org" }, { scope: "team", team: 3, grain: "member_hour" }, { scope: "org", filter_team: 3, client: "claude-code", q: "james" }, { scope: "me", session: "abc" }, { range: "90d", member: 7 }];
  for (const search of addresses) {
    expect(insightsView(search)).toBe("people");
  }
});

it("opens the overview without filters, and ignores a view it does not know", () => {
  expect(insightsView({})).toBe("overview");
  expect(insightsView({ view: "nonsense" })).toBe("overview");
  expect(insightsView({ view: "nonsense", scope: "org" })).toBe("people");
});

it("keeps the filters between views and closes the open session", () => {
  expect(viewSearch({ scope: "team", team: 3, range: "30d", session: "abc" }, "people")).toEqual({ scope: "team", team: 3, range: "30d", view: "people" });
});

it("opens a view by name, whatever filters are left from another one", () => {
  expect(insightsView({ view: "overview", scope: "team", team: 3 })).toBe("overview");
  expect(insightsView(activitySearch({ start: "2026-12-07", end: "2026-12-13" }, { theme: "Checkout" }))).toBe("people");
});

it("comes back from a person to the filters it left", () => {
  const filters: SearchRecord = { view: "people", scope: "team", team: 3, range: "custom", start: "2026-12-07", end: "2026-12-13", client: "codex", q: "mara", session: "abc" };
  const member = memberSearch(filters, "people");
  expect(member).toMatchObject({ from: "people", range: "custom", start: "2026-12-07" });
  const later = { ...originSearch(member), range: "90d" };
  expect(originOf(later)).toEqual({ to: "/insights", search: { view: "people", scope: "team", team: 3, range: "custom", start: "2026-12-07", end: "2026-12-13", client: "codex", q: "mara" } });
  expect(originOf(memberSearch({ scope: "org" }, "activities"))).toEqual({ to: "/activities", search: { scope: "org" } });
  expect(originOf(memberSearch({}, "overview"))).toEqual({ to: "/insights", search: { view: "overview" } });
  expect(originOf({ from: "https://evil.example", range: "7d" })).toEqual({ to: "/insights", search: { view: "people" } });
  expect(originOf({ from: "constructor" }).to).toBe("/insights");
});

it("opens a whole local day with the filters of the page, and never a day to come", () => {
  const day = daySearch({ scope: "org", client: "codex", theme: "Checkout", range: "30d" }, "2026-12-10")!;
  expect(day).toMatchObject({ scope: "org", client: "codex", range: "custom" });
  expect(day.theme).toBeUndefined();
  expect(new Date(String(day.start)).getHours()).toBe(0);
  expect(new Date(String(day.start)).getDate()).toBe(10);
  expect(new Date(String(day.end)).getDate()).toBe(11);
  expect(daySearch({}, "2999-01-01")).toBeNull();
  expect(daySearch({}, "nonsense")).toBeNull();
});
