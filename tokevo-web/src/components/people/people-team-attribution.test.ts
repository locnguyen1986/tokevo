import { describe, expect, it } from "vitest";
import { noUsageAttributedToAnyTeam } from "./people-data";

const base = {
  canViewUsage: true,
  loading: false,
  failed: false,
  teamRequestCounts: [0, 0, 0],
  unattributedRequests: 3504,
  breakdownRows: 4,
  breakdownTotal: 4,
};

describe("noUsageAttributedToAnyTeam", () => {
  it("is true when the organization has traffic and every team is at zero", () => {
    expect(noUsageAttributedToAnyTeam(base)).toBe(true);
  });

  it("is false once any team has a request, however few", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, teamRequestCounts: [0, 1, 0] })).toBe(false);
  });

  it("is false when there is no traffic to attribute", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, unattributedRequests: 0 })).toBe(false);
  });

  it("waits for the usage query rather than accusing a loading page", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, loading: true })).toBe(false);
    expect(noUsageAttributedToAnyTeam({ ...base, failed: true })).toBe(false);
  });

  it("says nothing to a caller who cannot see usage at all", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, canViewUsage: false })).toBe(false);
  });

  it("says nothing when the organization has no teams", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, teamRequestCounts: [] })).toBe(false);
  });

  it("will not make an absolute claim from a truncated breakdown", () => {
    expect(noUsageAttributedToAnyTeam({ ...base, breakdownRows: 200, breakdownTotal: 260 })).toBe(false);
    expect(noUsageAttributedToAnyTeam({ ...base, breakdownRows: 200, breakdownTotal: 200 })).toBe(true);
  });
});
