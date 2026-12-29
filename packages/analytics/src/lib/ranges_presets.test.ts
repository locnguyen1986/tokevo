import { describe, expect, it } from "vitest";
import { RANGE_PRESETS, customWindow, lastFullWeek, localDayWindow, resolveWindow, windowForPreset } from "./ranges";

describe("calendar presets", () => {
  const tuesday = new Date("2026-09-15T10:30:00Z");
  it("offers Today and This week first", () => {
    expect(RANGE_PRESETS.slice(0, 2).map((p) => p.value)).toEqual(["today", "week"]);
  });
  it("today is the current UTC day", () => {
    expect(windowForPreset("today", tuesday)).toEqual({ start: "2026-09-15", end: "2026-09-15" });
  });
  it("this week runs from Monday through today, UTC", () => {
    expect(windowForPreset("week", tuesday)).toEqual({ start: "2026-09-14", end: "2026-09-15" });
    const sunday = new Date("2026-09-20T02:00:00Z");
    expect(windowForPreset("week", sunday)).toEqual({ start: "2026-09-14", end: "2026-09-20" });
    const monday = new Date("2026-09-14T23:59:00Z");
    expect(windowForPreset("week", monday)).toEqual({ start: "2026-09-14", end: "2026-09-14" });
  });
  it("refuses future, reversed, empty and over-long custom windows", () => {
    expect(customWindow("2026-09-10", "2026-09-16", tuesday)).toBeNull();
    expect(customWindow("2026-09-12", "2026-09-10", tuesday)).toBeNull();
    expect(customWindow("", "2026-09-10", tuesday)).toBeNull();
    expect(customWindow("2025-01-01", "2026-09-15", tuesday)).toBeNull();
    expect(customWindow("2026-09-01", "2026-09-15", tuesday)).toEqual({ start: "2026-09-01", end: "2026-09-15" });
    expect(customWindow("2026-09-13T00:00:00Z", "2027-01-01T00:00:00Z", tuesday)).toBeNull();
    expect(customWindow("2026-09-14T00:00:00Z", "2026-09-15T06:00:00Z", tuesday)).toEqual({ start: "2026-09-14T00:00:00Z", end: "2026-09-15T06:00:00Z" });
    expect(resolveWindow("custom", "2026-09-10", "2026-09-16", tuesday)).toEqual(windowForPreset("7d", tuesday));
  });
});

describe("whole weeks and days", () => {
  it("ends the last full week on the Sunday before today, also on a Sunday and a Monday", () => {
    for (const [now, start, end] of [["2026-12-14T00:00:00Z", "2026-12-07", "2026-12-13"], ["2026-12-20T23:59:00Z", "2026-12-07", "2026-12-13"], ["2027-01-05T12:00:00Z", "2026-12-28", "2027-01-03"]]) {
      expect(lastFullWeek(new Date(now)), now).toEqual({ start, end });
    }
  });

  it("covers one day of the reader, and stops at now", () => {
    const now = new Date(2026, 11, 16, 14, 30);
    expect(localDayWindow("2026-12-10", now)).toEqual({ start: new Date(2026, 11, 10).toISOString(), end: new Date(2026, 11, 11).toISOString() });
    const today = localDayWindow("2026-12-16", now)!;
    expect(today.end).toBe(now.toISOString());
    expect(customWindow(today.start, today.end, now)).toEqual(today);
    expect(localDayWindow("2026-12-17", now)).toBeNull();
  });
});
