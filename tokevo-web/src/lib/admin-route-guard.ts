import { redirect } from "@tanstack/react-router";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";
import { orgPermissionOf, PlatformPermissions, usePlatformRbacStore } from "@/stores/platform-rbac-store";
import { ApiError } from "@tokevo/session/api-client";
import { useAuth } from "@/stores/auth-store";
import { URL_PARAM } from "@/constants";

export interface AccessResult {
  identity: string;
  token: string;
  allowed: boolean;
}

export function accessAfterFailure(previous: AccessResult | null, identity: string, token: string, error: unknown): AccessResult {
  const refused = error instanceof ApiError && (error.status === 401 || error.status === 403);
  return { identity, token, allowed: !refused && previous?.identity === identity && previous.allowed };
}

type GuardLocation = { pathname: string; href?: string };

export function requireSignedInBeforeLoad({ location }: { location?: GuardLocation } = {}): void {
  if (useAuth.getState().isAuthenticated) return;
  const target = location ? (location.href ?? location.pathname) : null;
  if (!target) throw redirect({ to: "/login" as const });
  throw redirect({ href: `/login?${new URLSearchParams({ [URL_PARAM.REDIRECT]: target })}` });
}

export async function requireOrgPermissionBeforeLoad(permission: string, location?: GuardLocation): Promise<void> {
  requireSignedInBeforeLoad({ location });
  await Promise.all([
    useOrganizationStore.getState().fetchOrganizations(),
    usePlatformRbacStore.getState().loadPlatformAccess(),
  ]);
  const { organizations, activeOrganizationId, lastError: organizationsError } = useOrganizationStore.getState();
  const access = usePlatformRbacStore.getState();
  const active = resolveActiveOrganization(organizations, activeOrganizationId);
  if (active && orgPermissionOf(access, permission, active.id)) return;
  if (access.lastError || (!active && organizationsError)) throw new Error("Your permissions could not be loaded.");
  throw redirect({ to: "/", search: { notice: "permission-required" } });
}

export async function requireOrgAdminBeforeLoad(ctx?: { location?: GuardLocation }): Promise<void> {
  return requireOrgPermissionBeforeLoad(PlatformPermissions.OrgAdmin, ctx?.location);
}

export async function requirePeopleBeforeLoad(ctx?: { location?: GuardLocation }): Promise<void> {
  return requireOrgPermissionBeforeLoad(PlatformPermissions.OrgMembersView, ctx?.location);
}

export async function requireCustomerRouteBeforeLoad({ location }: { location: GuardLocation }): Promise<void> {
  const path = location.pathname.replace(/\/+$/, "");
  if (path === "/admin/organization/providers") return;
  if (path === "/admin/organization/mcp") return;
  if (path === "/admin/organization/limits") {
    return requireOrgPermissionBeforeLoad(PlatformPermissions.OrgUsageLimits, location);
  }
  if (["settings", "reports"].some((name) => path === `/admin/organization/${name}`)) {
    return requireOrgAdminBeforeLoad({ location });
  }
  if (path === "/admin/organization/guardrails" || path.startsWith("/admin/organization/guardrails/")) return;
}

export function isPlatformAdminPath(path: string): boolean {
  const normalized = path.replace(/\/+$/, "") || "/";
  return normalized === "/admin" || normalized.startsWith("/admin/platform");
}
