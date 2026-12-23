import { describe, expect, it } from "vitest";
import { formatCurrency, formatWindow } from "./format";
import { matchEffectiveGroup } from "./use-effective-limits";

describe("formatWindow", () => {
  it("names a calendar or rolling period instead of its unused length in seconds", () => {
    expect(formatWindow(18000, "calendar_week")).toBe("calendar week");
    expect(formatWindow(18000, "rolling")).toBe("rolling period");
    expect(formatWindow(18000)).toBe("5 hours");
    expect(formatWindow(86400, "fixed")).toBe("24 hours");
  });
});

it("never shows a small amount as zero", () => {
  expect(formatCurrency("0.00001")).toBe("<$0.0001");
  expect(formatCurrency(0)).toBe("$0.00");
});

it("matches the traffic a policy is about, then the unfiltered group", () => {
  const all = { dimensions: [] };
  const claude = { provider: "Anthropic", dimensions: [] };
  const result = { scope_kind: "platform" as const, groups: [all, claude] };
  expect(matchEffectiveGroup(result, "anthropic", "", "any")).toBe(claude);
  expect(matchEffectiveGroup(result, "openai", "", "any")).toBe(all);
  expect(matchEffectiveGroup(null, "", "", "any")).toBeNull();
});
