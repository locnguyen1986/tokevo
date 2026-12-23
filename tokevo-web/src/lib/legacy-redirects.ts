import { mcpConsentRedirect } from "@/lib/mcp-consent-redirect";

const ORG_ANALYTICS = "/analytics?scope=org";
const ORG_LEADERBOARD = "/analytics?scope=org&tab=leaderboard&metric=cost&sort=cost&by=user";

// Every address this app has moved, in one place. A target without a query
// keeps the visitor's own query and hash.
const MOVED: Record<string, string> = {
  "/admin": "/",
  "/admin/organization": "/",
  "/admin/organization/activity": ORG_ANALYTICS,
  "/admin/organization/analytics": ORG_ANALYTICS,
  "/admin/organization/api-keys": "/account/api-keys",
  "/admin/organization/general": "/admin/organization/settings",
  "/admin/organization/members": "/people/members",
  "/admin/organization/overview": "/",
  "/admin/organization/people": "/people/members",
  "/admin/organization/teams": "/people/teams",
  "/admin/organization/usage": ORG_ANALYTICS,
  "/dashboard": "/account",
  "/dashboard/api-keys": "/account/api-keys",
  "/dashboard/usage": "/settings/usage",
  "/leaderboard": ORG_LEADERBOARD,
  "/organization-usage": ORG_ANALYTICS,
  "/people": "/people/members",
  "/people/invitations": "/people/members?invite=1",
  "/profile": "/account",
  "/settings": "/account",
  "/settings/api-keys": "/account/api-keys",
  "/settings/integrations/mcp": "/admin/organization/mcp",
  "/settings/preferences": "/account/preferences",
  "/settings/privacy": "/account/preferences",
  "/usage": ORG_ANALYTICS,
  "/usage/cost": ORG_ANALYTICS,
  "/usage/leaderboard": ORG_LEADERBOARD,
  "/usage/limits": "/settings/usage",
  "/usage/models": ORG_ANALYTICS,
  "/usage/users": ORG_ANALYTICS,
};

/** Where an old address lands today, or null for an address that has not moved. */
export function legacyRedirect(pathname: string, search = "", hash = ""): string | null {
  const path = pathname.replace(/\/+$/, "") || "/";
  const query = search && !search.startsWith("?") ? `?${search}` : search;
  const fragment = hash && !hash.startsWith("#") ? `#${hash}` : hash;

  if (path === "/settings/integrations/mcp") {
    const consent = mcpConsentRedirect(query);
    if (consent) return consent;
  }
  if (path === "/admin/organization/members" && fragment === "#invite") return "/people/members?invite=1";
  if (path === "/settings/activity") {
    const target = new URLSearchParams({ scope: "me" });
    const key = new URLSearchParams(query).get("api_key_id");
    if (key) target.set("key", key);
    return `/analytics?${target}`;
  }
  if (path.startsWith("/leaderboard/")) return ORG_LEADERBOARD;
  if (path.startsWith("/usage/provider/")) return ORG_ANALYTICS;

  const target = Object.hasOwn(MOVED, path) ? MOVED[path] : undefined;
  if (!target) return null;
  return target.includes("?") ? target : target + query + fragment;
}
