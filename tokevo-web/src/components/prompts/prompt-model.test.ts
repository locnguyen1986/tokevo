import { describe, expect, it } from "vitest";
import type { BreakdownRow } from "@tokevo/analytics";
import { diffLines, promptNameFrom, usageByVersion, variablesOf } from "./prompt-model";

const row = (key: string, request_count: number, estimated_cost_usd: string) => ({ key, request_count, estimated_cost_usd }) as BreakdownRow;

describe("prompts", () => {
  it("turns what a person types into a valid name", () => {
    expect(promptNameFrom("Support Agent!")).toBe("support-agent-");
    expect(promptNameFrom("--a/b")).toBe("a-b");
    expect(promptNameFrom("x".repeat(60))).toHaveLength(48);
  });
  it("lists each variable once", () => {
    expect(variablesOf("{{a}} {{ b_1 }} {{a}} {{1}} {c}")).toEqual(["a", "b_1"]);
  });
  it("reads only the tags of this prompt", () => {
    const usage = usageByVersion([row("prompt:help@2", 5, "0.25"), row("prompt:help-desk@2", 9, "1"), row("prompt:help@x", 1, "1"), row("team:a", 1, "1")], "help");
    expect([...usage]).toEqual([[2, { requests: 5, cost: 0.25 }]]);
  });
  it("shows what a rollback would change", () => {
    expect(diffLines("a\nb\nc", "a\nc\nd")).toEqual([
      { kind: "same", text: "a" },
      { kind: "removed", text: "b" },
      { kind: "same", text: "c" },
      { kind: "added", text: "d" },
    ]);
    expect(diffLines("x\n".repeat(1001), "x")).toBeNull();
  });
});
