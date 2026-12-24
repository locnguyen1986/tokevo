// @vitest-environment jsdom
import { useState } from "react";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { ModelRouterRule } from "@/services/model-router-service";
import { PolicyRules, RuleSummary } from "./policy-rules";

afterEach(cleanup);

let latest: ModelRouterRule[] = [];

function Harness({ initial = [] }: { initial?: ModelRouterRule[] }) {
  const [rules, setRules] = useState(initial);
  latest = rules;
  return <PolicyRules rules={rules} tiers={["fast", "frontier"]} tasks={["coding"]} teams={[{ id: 7, name: "Search" }]} onChange={setRules} />;
}

describe("PolicyRules", () => {
  it("starts a rule in shadow and builds its conditions", () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", { name: "Rule" }));
    expect(latest).toEqual([{ name: "rule-1", mode: "shadow", when: {}, use: { tier: "fast" } }]);
    expect(screen.getByText("Matches every request.")).toBeTruthy();

    fireEvent.change(screen.getByLabelText(/^Tags/), { target: { value: "Job:Nightly, job:*" } });
    fireEvent.change(screen.getByLabelText("Rule 1 at most tokens"), { target: { value: "4000" } });
    fireEvent.click(within(screen.getByRole("group", { name: "Difficulty" })).getByText("fast"));
    fireEvent.click(within(screen.getByRole("group", { name: "Team" })).getByText("Search"));
    expect(latest[0].when).toEqual({ tag: ["job:nightly", "job:*"], max_input_tokens: 4000, tier: ["fast"], team: [7] });
    expect(screen.getByText(/team Search, tag job:nightly or job:\*, at most 4000 input tokens, difficulty fast/)).toBeTruthy();

    fireEvent.change(screen.getByLabelText(/^Tags/), { target: { value: "" } });
    expect(latest[0].when.tag).toBeUndefined();
  });

  it("orders and removes rules", () => {
    const rule = (name: string): ModelRouterRule => ({ name, mode: "on", when: {}, use: { tier: "fast" } });
    render(<Harness initial={[rule("a"), rule("b")]} />);
    fireEvent.click(screen.getByRole("button", { name: "Move Rule 2 up" }));
    expect(latest.map((r) => r.name)).toEqual(["b", "a"]);
    fireEvent.click(screen.getByRole("button", { name: "Remove Rule 1" }));
    expect(latest.map((r) => r.name)).toEqual(["a"]);
  });
});

describe("RuleSummary", () => {
  it("says what each rule matches and where it sends the request", () => {
    render(<RuleSummary rules={[{ name: "tools", mode: "canary", percent: 10, when: { tools: true, api: ["messages"] }, use: { models: ["a/b", "c/d"] } }]} />);
    const text = screen.getByTestId("policy-rules").textContent;
    expect(text).toContain("canary 10%");
    expect(text).toContain("Messages, with tools → a/b → c/d");
  });
});
