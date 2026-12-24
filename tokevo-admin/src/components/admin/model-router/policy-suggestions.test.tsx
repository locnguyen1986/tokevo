// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { fakeBackend, installDomShims } from "@/test/dom";
import { PolicySuggestions } from "./policy-suggestions";

beforeAll(installDomShims);
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const suggestion = {
  id: "strength:fast:coding:b/small",
  kind: "strength",
  summary: "In tier fast, let b/small go first for coding",
  evidence: ["12 test cases: b/small passed 11, a/small passed 3"],
  caution: "The change applies to every request of this kind at once.",
  policy: { tiers: [] },
};

const answer = (data: unknown[]) => ({ policy_version: 3, since: "2026-01-01T00:00:00Z", requests: 1200, evaluations: 2, data });

it("shows the evidence and only hands the policy over for review", async () => {
  const sent = fakeBackend(() => answer([suggestion]));
  const onReview = vi.fn();
  render(<PolicySuggestions organizations={[]} onReview={onReview} />);
  await screen.findByText(suggestion.evidence[0]);
  await userEvent.setup().click(screen.getByRole("button", { name: "Review" }));
  expect(onReview).toHaveBeenCalledWith(undefined, suggestion);
  expect(sent.every((r) => r.method === "GET")).toBe(true);
});

it("says how much was read when nothing is supported", async () => {
  fakeBackend(() => answer([]));
  render(<PolicySuggestions organizations={[]} onReview={() => undefined} />);
  expect((await screen.findByText(/No change is supported/)).textContent).toContain("1,200 routed requests");
});
