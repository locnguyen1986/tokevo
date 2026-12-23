import { beforeEach, describe, expect, it, vi } from "vitest";

const myPermissions = vi.fn();
vi.mock("@/services/rbac-service", () => ({
  rbacService: {
    myPermissions: () => myPermissions(),
  },
}));

import {
  PlatformPermissions,
  orgPermissionOf,
  usePlatformRbacStore,
} from "./platform-rbac-store";

function snapshot(
  role: string | null,
  permissions: string[],
  scopeKind: "platform" | "org" = "org",
) {
  return {
    user_id: 1,
    is_api_key: false,
    assignments: role
      ? [{ ScopeKind: scopeKind, ScopeID: 1, RoleName: role }]
      : [],
    permissions: {
      [`${scopeKind}:1`]: Object.fromEntries(permissions.map((p) => [p, true])),
    },
    loaded_at: "2026-01-01T00:00:00Z",
    version: 1,
  };
}

beforeEach(() => {
  myPermissions.mockReset();
  usePlatformRbacStore.getState().reset();
});

describe("PlatformPermissions constants", () => {
  it("exposes the org-scoped management permissions as org.*.manage", () => {
    expect(PlatformPermissions.OrgModels).toBe("org.models.manage");
  });

  it("keeps the matching platform admin.* permissions", () => {
    expect(PlatformPermissions.AdminModels).toBe("admin.models.manage");
  });

  it("carries no team-scoped permission after the team tier was removed", () => {
    for (const value of Object.values(PlatformPermissions)) {
      expect(value).not.toMatch(/team/);
    }
  });
});

describe("usePlatformRbacStore.loadPlatformAccess", () => {
  it("populates role + permissions from the RBAC snapshot", async () => {
    myPermissions.mockResolvedValue(
      snapshot("admin", ["org.models.manage", "admin.users.manage"]),
    );

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    const state = usePlatformRbacStore.getState();
    expect(state.role).toBe("admin");
    expect(state.hasPermission("org.models.manage")).toBe(true);
    expect(state.hasPermission("admin.users.manage")).toBe(true);
    expect(state.hasPermission("org.billing.manage")).toBe(false);
    expect(state.lastError).toBeNull();
  });

  it("maps an org owner onto the admin role", async () => {
    myPermissions.mockResolvedValue(snapshot("owner", []));

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    expect(usePlatformRbacStore.getState().role).toBe("admin");
  });

  it("keeps the strongest role when several are assigned", async () => {
    myPermissions.mockResolvedValue({
      ...snapshot("member", []),
      assignments: [
        { ScopeKind: "org", ScopeID: 1, RoleName: "member" },
        { ScopeKind: "platform", ScopeID: null, RoleName: "admin" },
      ],
    });

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    expect(usePlatformRbacStore.getState().role).toBe("admin");
  });

  it("ignores the retired manager role rather than ranking it", async () => {
    myPermissions.mockResolvedValue({
      ...snapshot("member", []),
      assignments: [
        { ScopeKind: "platform", ScopeID: null, RoleName: "manager" },
      ],
    });

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    expect(usePlatformRbacStore.getState().role).toBeNull();
  });

  it("clears role + records the error when the request fails", async () => {
    myPermissions.mockRejectedValue(new Error("boom"));

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    const state = usePlatformRbacStore.getState();
    expect(state.role).toBeNull();
    expect(state.permissions.size).toBe(0);
    expect(state.lastError).toBe("boom");
  });

  it("asks again after a failed read instead of caching the empty answer", async () => {
    myPermissions.mockRejectedValueOnce(new Error("boom")).mockResolvedValueOnce(snapshot("admin", ["org.admin"]));

    await usePlatformRbacStore.getState().loadPlatformAccess();
    await usePlatformRbacStore.getState().loadPlatformAccess();

    expect(usePlatformRbacStore.getState()).toMatchObject({ role: "admin", lastError: null });
  });

  it("caches within the TTL: a second non-forced call does not refetch", async () => {
    myPermissions.mockResolvedValue(snapshot("member", []));

    await usePlatformRbacStore.getState().loadPlatformAccess(true);
    await usePlatformRbacStore.getState().loadPlatformAccess();

    expect(myPermissions).toHaveBeenCalledTimes(1);
  });

  it("force=true refetches even within the TTL", async () => {
    myPermissions.mockResolvedValue(snapshot("admin", []));

    await usePlatformRbacStore.getState().loadPlatformAccess(true);
    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    expect(myPermissions).toHaveBeenCalledTimes(2);
  });

  it("tolerates a snapshot with no permission buckets", async () => {
    myPermissions.mockResolvedValue({
      user_id: 1,
      is_api_key: false,
      assignments: [{ ScopeKind: "org", ScopeID: 1, RoleName: "member" }],
      loaded_at: "2026-01-01T00:00:00Z",
      version: 1,
    });

    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    const state = usePlatformRbacStore.getState();
    expect(state.role).toBe("member");
    expect(state.permissions.size).toBe(0);
  });
});

describe("scopedPermissions", () => {
  function orgHas(name: string, orgId: number | null): boolean {
    return orgPermissionOf(usePlatformRbacStore.getState(), name, orgId);
  }

  it("keeps each organization's grants apart", async () => {
    myPermissions.mockResolvedValue({
      user_id: 1,
      is_api_key: false,
      assignments: [],
      permissions: {
        "org:1": { "org.billing.manage": true },
        "org:2": { "org.billing.view": true },
      },
      loaded_at: "2026-01-01T00:00:00Z",
      version: 1,
    });
    await usePlatformRbacStore.getState().loadPlatformAccess();

    expect(orgHas("org.billing.manage", 1)).toBe(true);
    expect(orgHas("org.billing.manage", 2)).toBe(false);
    expect(usePlatformRbacStore.getState().permissions.has("org.billing.manage")).toBe(true);
  });

  it("does not count a platform grant as tenant authority", async () => {
    myPermissions.mockResolvedValue({
      user_id: 1,
      is_api_key: false,
      assignments: [],
      permissions: { "platform:": { "org.billing.manage": true } },
      loaded_at: "2026-01-01T00:00:00Z",
      version: 1,
    });
    await usePlatformRbacStore.getState().loadPlatformAccess();

    expect(orgHas("org.billing.manage", 99)).toBe(false);
  });

  it("fails closed before the snapshot has loaded", () => {
    expect(orgHas("org.billing.manage", 1)).toBe(false);
    expect(orgHas("org.billing.manage", null)).toBe(false);
  });

  it("is cleared when a load fails", async () => {
    myPermissions.mockResolvedValueOnce({
      user_id: 1,
      is_api_key: false,
      assignments: [],
      permissions: { "org:1": { "org.billing.manage": true } },
      loaded_at: "2026-01-01T00:00:00Z",
      version: 1,
    });
    await usePlatformRbacStore.getState().loadPlatformAccess();
    expect(orgHas("org.billing.manage", 1)).toBe(true);

    myPermissions.mockRejectedValueOnce(new Error("boom"));
    await usePlatformRbacStore.getState().loadPlatformAccess(true);
    expect(orgHas("org.billing.manage", 1)).toBe(false);
  });
});

describe("usePlatformRbacStore.reset", () => {
  it("returns the store to its empty state", async () => {
    myPermissions.mockResolvedValue(snapshot("admin", ["org.models.manage"]));
    await usePlatformRbacStore.getState().loadPlatformAccess(true);

    usePlatformRbacStore.getState().reset();

    const state = usePlatformRbacStore.getState();
    expect(state.role).toBeNull();
    expect(state.permissions.size).toBe(0);
    expect(state.lastCheckedAt).toBeNull();
  });
});


describe("permission request lifecycle", () => {
  it("waits for the same in-flight snapshot for concurrent route loaders", async () => {
    let resolve!: (value: ReturnType<typeof snapshot>) => void;
    myPermissions.mockReturnValue(new Promise((r) => { resolve = r; }));
    const first = usePlatformRbacStore.getState().loadPlatformAccess();
    let done = false;
    const second = usePlatformRbacStore.getState().loadPlatformAccess().then(() => { done = true; });
    await Promise.resolve();
    expect(done).toBe(false);
    resolve(snapshot("admin", ["org.admin"]));
    await Promise.all([first, second]);
    expect(myPermissions).toHaveBeenCalledTimes(1);
    expect(orgPermissionOf(usePlatformRbacStore.getState(), "org.admin", 1)).toBe(true);
  });
  it("revalidates after a running read, and keeps the permissions when it cannot", async () => {
    myPermissions.mockResolvedValueOnce(snapshot("admin", ["org.admin"])).mockResolvedValueOnce(snapshot("member", ["org.view"]));
    const running = usePlatformRbacStore.getState().loadPlatformAccess();
    await usePlatformRbacStore.getState().revalidate();
    await running;
    expect(usePlatformRbacStore.getState().role).toBe("member");
    myPermissions.mockRejectedValueOnce(new Error("offline"));
    await usePlatformRbacStore.getState().revalidate();
    expect(usePlatformRbacStore.getState()).toMatchObject({ role: "member", lastCheckedAt: null, lastError: null });
    expect(orgPermissionOf(usePlatformRbacStore.getState(), "org.view", 1)).toBe(true);
  });
  it("discards an old identity's late snapshot after reset", async () => {
    let resolve!: (value: ReturnType<typeof snapshot>) => void;
    myPermissions.mockReturnValueOnce(new Promise((r) => { resolve = r; }));
    const old = usePlatformRbacStore.getState().loadPlatformAccess();
    usePlatformRbacStore.getState().reset();
    myPermissions.mockResolvedValueOnce(snapshot("member", []));
    await usePlatformRbacStore.getState().loadPlatformAccess();
    resolve(snapshot("admin", ["org.admin"]));
    await old;
    expect(orgPermissionOf(usePlatformRbacStore.getState(), "org.admin", 1)).toBe(false);
    expect(usePlatformRbacStore.getState().role).toBe("member");
  });
});
