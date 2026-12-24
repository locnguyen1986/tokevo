import { describe, expect, it } from "vitest";
import type { EvalCandidate, EvalRun } from "@/services/evals-service";
import { bestCandidates, costText, percent, previousRun, scoreChange, usd } from "./eval-summary";

const candidate = (over: Partial<EvalCandidate>): EvalCandidate => ({
  model: "a/small",
  passed: 1,
  failed: 0,
  errors: 0,
  unpriced: 0,
  cost_usd: "0.01",
  median_ms: 10,
  ...over,
});

const run = (id: string, created: string, candidates: EvalCandidate[], digest = "d"): EvalRun => ({
  id,
  name: "support",
  set_digest: digest,
  cases: 4,
  candidates,
  created_at: created,
});

describe("eval summary", () => {
  it("compares a run with the last one of the same test set", () => {
    const now = run("c", "2026-12-24T10:00:00Z", [candidate({ passed: 3 }), candidate({ draft: true })]);
    const runs = [
      now,
      run("b", "2026-12-23T10:00:00Z", [candidate({ passed: 2 })]),
      run("a", "2026-12-22T10:00:00Z", [candidate({ passed: 4 })]),
      run("x", "2026-12-24T09:00:00Z", [candidate({ passed: 4 })], "other"),
    ];
    const previous = previousRun(runs, now);
    expect(previous?.id).toBe("b");
    expect(scoreChange(now, now.candidates[0], previous)).toBe(0.25);
    expect(scoreChange(now, now.candidates[1], previous)).toBeUndefined();
  });

  it("marks the cheapest of the best", () => {
    const at = "2026-12-24T10:00:00Z";
    const dear = candidate({ model: "a/large", passed: 3, cost_usd: "0.2" });
    const cheap = candidate({ model: "a/mid", passed: 3, cost_usd: "0.1" });
    expect(bestCandidates(run("r", at, [candidate({}), dear, cheap]))).toEqual([2]);
    expect(bestCandidates(run("r", at, [dear, { ...cheap, unpriced: 1 }]))).toEqual([0, 1]);
    expect(bestCandidates(run("r", at, [candidate({ passed: 0 })]))).toEqual([]);
  });

  it("writes small amounts and unknown prices plainly", () => {
    expect([usd("0"), usd("0.000022"), usd("0.1234567"), usd("12.5"), usd(undefined)]).toEqual([
      "$0", "$0.000022", "$0.1235", "$12.50", "unknown",
    ]);
    expect(costText(candidate({ unpriced: 2 }))).toBe("$0.0100 + 2 unpriced");
    expect([percent(1), percent(0.6667)]).toEqual(["100%", "66.7%"]);
  });
});
