import { describe, expect, it } from "vitest";
import {
  homeScope,
  investigationSearch,
} from "./home-model";

describe("Home investigation links", () => {
  it.each([
    [false, true, "org"],
    [false, false, "me"],
    [true, true, "me"],
    [true, false, "me"],
  ] as const)("chooses scope for personal=%s, permitted=%s", (personal, permitted, expected) => {
    expect(homeScope(personal, permitted)).toBe(expected);
  });
  it("pins the current organization, scope, range and cost ranking", () => {
    expect(
      investigationSearch(42, "org", "30d", {
        org: 99,
        scope: "me",
        range: "7d",
        tab: "requests",
      }),
    ).toEqual({
      org: 42,
      scope: "org",
      range: "30d",
      metric: "cost",
      sort: "cost",
      tab: "requests",
    });
  });
});
