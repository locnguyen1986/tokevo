import { expect, it } from "vitest";
import type { SearchRecord } from "@/lib/search-record";
import { activitySearch, insightsView, viewSearch } from "./insights-search";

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
