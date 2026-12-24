import { describe, expect, it } from "vitest";
import { DEFAULT_FALLBACK_ON, draftError, draftOf, emptyDraft, moveCandidate } from "./virtual-model-form";

describe("virtual model form", () => {
  it("starts with the default fallback statuses", () => {
    expect(emptyDraft().fallback_on).toEqual(DEFAULT_FALLBACK_ON);
  });

  it("moves candidates and ignores out-of-range moves", () => {
    expect(moveCandidate(["a", "b", "c"], 1, -1)).toEqual(["b", "a", "c"]);
    expect(moveCandidate(["a", "b"], 0, -1)).toEqual(["a", "b"]);
  });

  it("validates a draft", () => {
    const ok = { ...emptyDraft(), id: "acme/high", candidates: ["anthropic/claude-opus-5-5"] };
    expect(draftError(ok, true)).toBeNull();
    expect(draftError({ ...ok, id: "high" }, true)).toContain("namespace");
    expect(draftError({ ...ok, id: "tokevo/auto" }, true)).toContain("auto");
    expect(draftError({ ...ok, candidates: [] }, true)).toContain("candidate");
    expect(draftError({ ...ok, candidates: ["a/x", "a/x"] }, true)).toContain("twice");
    expect(draftError({ ...ok, fallback_on: [] }, true)).toContain("status");
    expect(draftError({ ...ok, id: "" }, false)).toBeNull();
  });

  it("wants a judge and two to four models for fusion", () => {
    const one = { ...emptyDraft(), id: "acme/fused", candidates: ["a/x"] };
    expect(draftError(one, true, true)).toContain("2 to 4");
    const two = { ...one, candidates: ["a/x", "a/y"] };
    expect(draftError(two, true, true)).toContain("judge");
    expect(draftError({ ...two, judge: "a/x" }, true)).toBeNull();
    expect(draftError({ ...two, judge: "a/x", candidates: ["a", "b", "c", "d", "e"] }, true)).toContain("2 to 4");
  });

  it("shows a full-chain limit as 0", () => {
    const draft = draftOf({
      id: "acme/high", display_name: "", description: "", enabled: true,
      candidates: ["a/x", "a/y"], fallback_on: [529], max_attempts: 2, created_at: "", updated_at: "",
    });
    expect(draft.max_attempts).toBe(0);
  });
});
