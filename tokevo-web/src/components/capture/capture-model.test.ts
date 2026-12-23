import { describe, expect, it } from "vitest";

import { captureTimeFormat, clockTime, formatMs, shortDateTime } from "./capture-model";

describe("formatMs", () => {
  it.each([
    [59_900, "59.9 s"],
    [59_960, "1m 0s"],
    [60_000, "1m 0s"],
    [119_600, "2m 0s"],
    [125_000, "2m 5s"],
  ])("writes %d ms as %s", (ms, text) => expect(formatMs(ms)).toBe(text));
});

describe("captureTimeFormat", () => {
  it("adds the date to every range longer than a day", () => {
    expect(captureTimeFormat("24h")).toBe(clockTime);
    expect(captureTimeFormat("7d")).toBe(shortDateTime);
  });
});
