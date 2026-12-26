import { expect, it } from "vitest";
import { outcomeLines, type SetupOutcome } from "./finish-panel";

it("reports what was set up, what was left out and why", () => {
  const outcome: SetupOutcome = {
    saved: ["a", "b"], refused: [{ id: "c", message: "no access" }], unchecked: ["b"], problems: [],
    groups: [
      { id: "tokevo/best", change: "added", models: ["a", "b"] },
      { id: "tokevo/fast", change: "kept", models: ["b", "a"] },
      { id: "tokevo/auto", change: "not_possible", models: [], reason: "It needs a classifier." },
    ],
    insights: { writer: "b", writer_change: "added", insights: true, summaries: false },
  };
  expect(outcomeLines(outcome).map((line) => `${line.label}: ${line.text}`)).toEqual([
    "Models: 2 models saved with a price",
    "Not tested: b: busy or slow just now, and still added",
    "Left out: c: no access",
    "tokevo/best: a, then b",
    "tokevo/fast: b, then a (kept as it was)",
    "Insights: On",
    "Insights writer: b",
  ]);
});
