import { describe, expect, it } from "vitest";

import { legacyRedirect } from "./legacy-redirects";

describe("legacyRedirect", () => {
  it.each([
    ["/usage", "", "", "/analytics?scope=org"],
    ["/usage/provider/openai", "", "", "/analytics?scope=org"],
    ["/leaderboard/42", "", "", "/analytics?scope=org&tab=leaderboard&metric=cost&sort=cost&by=user"],
    ["/dashboard/", "", "", "/account"],
    ["/settings/api-keys", "?team=t1", "create-key", "/account/api-keys?team=t1#create-key"],
    ["/admin/organization/teams", "", "create-team", "/people/teams#create-team"],
    ["/admin/organization/members", "", "invite", "/people/members?invite=1"],
    ["/admin/organization/members", "", "", "/people/members"],
    ["/settings/activity", "?api_key_id=k1", "", "/analytics?scope=me&key=k1"],
    ["/settings/integrations/mcp", "?client_id=c&state=0012", "", "/mcp/authorize?client_id=c&state=0012"],
    ["/settings/integrations/mcp", "?tab=tokens", "", "/admin/organization/mcp?tab=tokens"],
  ])("sends %s%s to its new address", (path, search, hash, target) => {
    expect(legacyRedirect(path, search, hash)).toBe(target);
  });

  it("leaves every current page and unknown address alone", () => {
    for (const path of ["/", "/analytics", "/settings/usage", "/settings/billing", "/people/teams", "/constructor", "/admin/platform", "/usages"]) {
      expect(legacyRedirect(path), path).toBeNull();
    }
  });

  it("never points at another moved address", () => {
    for (const path of ["/admin", "/people", "/settings", "/dashboard/usage", "/admin/organization/general"]) {
      const target = legacyRedirect(path);
      expect(legacyRedirect((target ?? "").split("?")[0]), path).toBeNull();
    }
  });
});
