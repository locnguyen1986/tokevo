import { beforeEach, describe, expect, it, vi } from "vitest";
const { fetchOrganizations, loadPlatformAccess, state } = vi.hoisted(() => ({
  fetchOrganizations: vi.fn(), loadPlatformAccess: vi.fn(),
  state: { active: 7 as number | null, scopedPermissions: {} as Record<string, Set<string>>, signedIn: true, accessError: null as string | null, organizationsError: null as string | null },
}));
vi.mock("@/stores/auth-store", () => ({ useAuth: { getState: () => ({ isAuthenticated: state.signedIn }) } }));
vi.mock("@/stores/organization-store", () => ({
  resolveActiveOrganization: () => state.active === null ? undefined : { id: state.active },
  useOrganizationStore: { getState: () => ({ fetchOrganizations, organizations: [], activeOrganizationId: state.active, lastError: state.organizationsError }) },
}));
vi.mock("@/stores/platform-rbac-store", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/stores/platform-rbac-store")>();
  return { ...actual, usePlatformRbacStore: { getState: () => ({ loadPlatformAccess, scopedPermissions: state.scopedPermissions, lastError: state.accessError }) } };
});
vi.mock("@tanstack/react-router", () => ({ redirect: (opts: unknown) => ({ __redirect: true, opts }) }));
import { ApiError } from "./api-client";
import { accessAfterFailure, requireOrgAdminBeforeLoad, requireCustomerRouteBeforeLoad, requireSignedInBeforeLoad } from "./admin-route-guard";
beforeEach(() => { state.active = 7; state.scopedPermissions = {}; state.signedIn = true; state.accessError = null; state.organizationsError = null; fetchOrganizations.mockResolvedValue(undefined); loadPlatformAccess.mockResolvedValue(undefined); });
const visit = (pathname: string) => requireCustomerRouteBeforeLoad({ location: { pathname } });
describe("organization route permissions", () => {
  it("allows directory reads without management permission", async () => {
    state.scopedPermissions = { "org:7": new Set(["org.members.view"]) };
    await expect(visit("/admin/organization/members")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/teams")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/settings")).rejects.toMatchObject({ opts: { to: "/" } });
  });
  it("accepts org.admin independent of role name", async () => {
    state.scopedPermissions = { "org:7": new Set(["org.admin"]) };
    await expect(requireOrgAdminBeforeLoad()).resolves.toBeUndefined();
  });
  it("rejects another org and platform authority", async () => {
    state.scopedPermissions = { "org:8": new Set(["org.admin"]), "platform:": new Set(["org.admin"]) };
    await expect(requireOrgAdminBeforeLoad()).rejects.toMatchObject({ opts: { to: "/" } });
  });
  it("allows delegated budgets without granting people or settings", async () => {
    state.scopedPermissions = { "org:7": new Set(["org.usage_limits.manage"]) };
    await expect(visit("/admin/organization/limits")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/members")).rejects.toMatchObject({ opts: { to: "/" } });
    await expect(visit("/admin/organization/settings")).rejects.toMatchObject({ opts: { to: "/" } });
  });
  it("lets every member reach Providers, which degrades to a read-only view", async () => {
    await expect(visit("/admin/organization/providers")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/providers/")).resolves.toBeUndefined();
  });
  it("keeps old personal-key and Home bookmarks reachable for members", async () => {
    await expect(visit("/admin/organization/api-keys")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/overview")).resolves.toBeUndefined();
  });
  it("gates the organization configuration pages on org.admin", async () => {
    state.scopedPermissions = { "org:7": new Set(["org.members.view", "org.usage_limits.manage"]) };
    for (const page of ["general", "settings", "reports"]) {
      await expect(visit(`/admin/organization/${page}`)).rejects.toMatchObject({ opts: { to: "/" } });
    }
    state.scopedPermissions = { "org:7": new Set(["org.admin"]) };
    await expect(visit("/admin/organization/general")).resolves.toBeUndefined();
    await expect(visit("/admin/organization/reports")).resolves.toBeUndefined();
  });
  it("leaves guardrails to its in-page gate, like data capture", async () => {
    // The page fails closed on org.admin of the active organization and the
    // feature switch; a cold deep link must not be bounced before the
    // permission store has loaded.
    state.scopedPermissions = {};
    for (const path of ["/admin/organization/guardrails", "/admin/organization/guardrails/grd_1", "/admin/organization/guardrails/new"]) {
      await expect(visit(path)).resolves.toBeUndefined();
    }
  });
  it("leaves paths that are not pages to the router's not-found, for every caller", async () => {
    // No permissions at all: a page that does not exist must not turn into a
    // permission notice, and an admin must not see a different answer.
    loadPlatformAccess.mockClear();
    for (const path of ["/admin/platform", "/admin/platform/organizations", "/admin/members", "/admin/models/providers", "/admin/organization/nope"]) {
      await expect(visit(path)).resolves.toBeUndefined();
    }
    // …and no permission snapshot is even loaded for them.
    expect(loadPlatformAccess).not.toHaveBeenCalled();
  });
  it("sends a signed-out visitor to sign in instead of a permission notice", async () => {
    state.signedIn = false;
    loadPlatformAccess.mockClear();
    for (const path of ["/admin/organization/settings", "/admin/organization/limits", "/admin/organization/members"]) {
      await expect(visit(path)).rejects.toMatchObject({ opts: { href: `/login?redirect=${encodeURIComponent(path)}` } });
    }
    // The router's href keeps the query, so a deep link survives sign-in whole.
    await expect(requireCustomerRouteBeforeLoad({ location: { pathname: "/admin/organization/limits", href: "/admin/organization/limits?tag=a&x=1" } }))
      .rejects.toMatchObject({ opts: { href: `/login?redirect=${encodeURIComponent("/admin/organization/limits?tag=a&x=1")}` } });
    await expect(requireOrgAdminBeforeLoad({ location: { pathname: "/people/teams/t1/settings", href: "/people/teams/t1/settings" } }))
      .rejects.toMatchObject({ opts: { href: `/login?redirect=${encodeURIComponent("/people/teams/t1/settings")}` } });
    await expect(requireOrgAdminBeforeLoad()).rejects.toMatchObject({ opts: { to: "/login" } });
    expect(loadPlatformAccess).not.toHaveBeenCalled();
  });
  it("keeps the page a signed-out visitor asked for on routes without a permission", () => {
    expect(() => requireSignedInBeforeLoad({ location: { pathname: "/settings/runs/r1", href: "/settings/runs/r1?tab=cost" } })).not.toThrow();
    state.signedIn = false;
    expect(() => requireSignedInBeforeLoad({ location: { pathname: "/settings/runs/r1", href: "/settings/runs/r1?tab=cost" } }))
      .toThrow(expect.objectContaining({ opts: { href: `/login?redirect=${encodeURIComponent("/settings/runs/r1?tab=cost")}` } }));
  });
  it("reports a permission read that failed as a failure, not as a refusal", async () => {
    state.accessError = "boom";
    await expect(requireOrgAdminBeforeLoad()).rejects.toThrow("could not be loaded");
    state.accessError = null;
    state.active = null;
    state.organizationsError = "boom";
    await expect(requireOrgAdminBeforeLoad()).rejects.toThrow("could not be loaded");
  });
  it("fails closed without an active organization or a permission snapshot", async () => {
    await expect(requireOrgAdminBeforeLoad()).rejects.toMatchObject({ opts: { to: "/" } });
    state.active = null;
    await expect(requireOrgAdminBeforeLoad()).rejects.toMatchObject({ opts: { to: "/" } });
  });
});
describe("accessAfterFailure", () => {
  const before = { identity: "7", token: "old", allowed: true };
  it("keeps the page of the same person when the account could not be read", () => {
    for (const error of [new TypeError("offline"), new ApiError(502, "bad gateway")]) {
      expect(accessAfterFailure(before, "7", "new", error)).toEqual({ identity: "7", token: "new", allowed: true });
    }
  });
  it("refuses on 401 and 403, for another person, and without an earlier answer", () => {
    expect(accessAfterFailure(before, "7", "new", new ApiError(401, "expired")).allowed).toBe(false);
    expect(accessAfterFailure(before, "7", "new", new ApiError(403, "disabled")).allowed).toBe(false);
    expect(accessAfterFailure(before, "8", "new", new TypeError("offline")).allowed).toBe(false);
    expect(accessAfterFailure(null, "7", "new", new TypeError("offline")).allowed).toBe(false);
  });
});
describe("isPlatformAdminPath", () => {
  it("matches the cross-org platform area", async () => {
    const { isPlatformAdminPath } = await import("./admin-route-guard");
    for (const path of [
      "/admin",
      "/admin/",
      "/admin/platform",
      "/admin/platform/organizations",
      "/admin/platform/members/people",
      "/admin/platform/members/access-control",
      "/admin/platform/models/providers",
    ]) {
      expect(isPlatformAdminPath(path), path).toBe(true);
    }
  });

  it("does not match org-scoped or unrelated paths", async () => {
    const { isPlatformAdminPath } = await import("./admin-route-guard");
    for (const path of [
      "/admin/organization",
      "/admin/organization/members",
      "/admin/organization/general",
      "/admin/organization/teams",
      "/usage",
      "/settings",
      "/organizations/create",
      "/",
    ]) {
      expect(isPlatformAdminPath(path), path).toBe(false);
    }
  });

  it("does not match a path that merely starts with the same letters", async () => {
    const { isPlatformAdminPath } = await import("./admin-route-guard");
    expect(isPlatformAdminPath("/administration")).toBe(false);
    expect(isPlatformAdminPath("/admin-tools")).toBe(false);
  });
});
