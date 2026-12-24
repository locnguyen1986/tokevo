import { decodeJWT } from "@tokevo/session/oauth";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { useOrgFeaturesStore } from "@/stores/org-features-store";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";

const WORKSPACE_PREFIXES = ["/analytics", "/insights", "/activities", "/people", "/agents", "/settings", "/account", "/admin/organization"];

const EXPIRY_MARGIN_MS = 2 * 60 * 1000;

export function wantsWorkspacePrefetch(pathname: string): boolean {
  const path = pathname.replace(/\/+$/, "") || "/";
  return path === "/" || WORKSPACE_PREFIXES.some((prefix) => path === prefix || path.startsWith(`${prefix}/`));
}

function freshToken(token: string, now: number): boolean {
  try {
    const exp = decodeJWT(token).exp;
    return typeof exp === "number" && exp * 1000 - now > EXPIRY_MARGIN_MS;
  } catch {
    return false;
  }
}

export function prefetchSignedInWorkspace(pathname: string, now: number = Date.now()): boolean {
  const auth = useAuth.getState();
  if (!useAuth.persist.hasHydrated() || !auth.isAuthenticated || !auth.accessToken || !auth.user) return false;
  if (!wantsWorkspacePrefetch(pathname) || !freshToken(auth.accessToken, now)) return false;
  void useOrganizationStore.getState().fetchOrganizations();
  void usePlatformRbacStore.getState().loadPlatformAccess();
  void useOrgFeaturesStore.getState().prefetchActive();
  return true;
}
