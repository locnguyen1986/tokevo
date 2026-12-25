import { describe, expect, it } from "vitest";
import { budgetFrom, budgetPercent, explanationText, nameFromTag, signedCurrency, sourceName, weekLabel } from "./project-model";

describe("project model", () => {
  it("reads a budget as a decimal string", () => {
    expect(budgetFrom("")).toEqual({ value: null, valid: true });
    expect(budgetFrom(" $1,500.50 ")).toEqual({ value: "1500.50", valid: true });
    for (const bad of ["0", "0.00", "-5", "1.234", "abc", "1e3"]) expect(budgetFrom(bad).valid, bad).toBe(false);
  });

  it("names projects and sources", () => {
    expect(nameFromTag("repo:acme/web")).toBe("web");
    expect(nameFromTag("repo:solo")).toBe("solo");
    expect(sourceName({ kind: "tag", value: "repo:acme/web" })).toBe("repo:acme/web");
    expect(sourceName({ kind: "api_key", value: "6f1c2a7e-0d4b", label: "ci" })).toBe("ci");
    expect(sourceName({ kind: "api_key", value: "6f1c2a7e-0d4b" })).toBe("Key 6f1c2a7e");
  });

  it("says what a change came from, without the parts that round to nothing", () => {
    expect(explanationText(null)).toBe("");
    expect(explanationText({ requests_usd: "-4", models_usd: "20.5", other_usd: "0.001" })).toBe("-$4.00 from fewer requests, +$20.50 from dearer models");
    expect(signedCurrency("0")).toBe("$0.00");
    expect(budgetPercent("430", "500")).toBe(86);
    expect(weekLabel("2026-09-28T00:00:00Z", "2026-10-05T00:00:00Z")).toBe("Sep 28 – Oct 4");
  });
});
