import { describe, expect, it } from "vitest";
import { describeAllowedIps, parseAllowedIps } from "./allowed-ips";

describe("parseAllowedIps", () => {
  it("takes lines, commas and spaces, once each", () => {
    expect(parseAllowedIps(" 203.0.113.9\n10.0.0.0/8, 2001:db8::/32 203.0.113.9\n\n")).toEqual(["203.0.113.9", "10.0.0.0/8", "2001:db8::/32"]);
    expect(parseAllowedIps("  \n")).toEqual([]);
  });
});

describe("describeAllowedIps", () => {
  it("names a few and counts the rest", () => {
    expect(describeAllowedIps(undefined)).toBe("Any address");
    expect(describeAllowedIps([])).toBe("Any address");
    expect(describeAllowedIps(["a", "b", "c"])).toBe("a, b, c");
    expect(describeAllowedIps(["a", "b", "c", "d"])).toBe("a, b and 2 more");
  });
});
