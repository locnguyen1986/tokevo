import { describe, expect, it } from "vitest";

import { captureTimeFormat, clockTime, formatMs, parseRange, personLabel, shortDateTime } from "./capture-model";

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

describe("imported records", () => {
  it("are named by their source, not by a person", () => {
    expect(personLabel({ source: "langfuse", user_id: "" })).toBe("Imported from Langfuse");
    expect(personLabel({ source: "tokevo", user_id: "7" })).toBe("user 7");
  });
  it("can be reached however old they are", () => {
    expect(parseRange("all")).toBe("all");
    expect(parseRange("nonsense")).toBe("24h");
  });
});
