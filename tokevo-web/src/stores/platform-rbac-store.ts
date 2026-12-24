import { create } from "zustand";
import { rbacService, type RBACSnapshot } from "@/services/rbac-service";

type PlatformRole = "admin" | "member";

export const PlatformPermissions = {
  OrgOutcomesReport: "org.outcomes.report",
  OrgOutcomesVerify: "org.outcomes.verify",
  OrgAdmin: "org.admin",
  OrgMembersView: "org.members.view",
  OrgMembersInvite: "org.members.invite",
  OrgView: "platform.organization.view",
  MembersInvite: "platform.members.invite",
  MembersView: "platform.members.view",
  MembersManageRoles: "platform.members.manage_roles",
  AdminUsers: "admin.users.manage",
  AdminInvites: "admin.invites.manage",
  AdminWorkspace: "admin.workspace.manage",
  AdminModels: "admin.models.manage",
  AdminSettings: "admin.settings.manage",
  OrgModels: "org.models.manage",
  OrgProvidersManage: "org.providers.manage",
  OrgAgentsManage: "org.agents.manage",
  OrgUsageLimits: "org.usage_limits.manage",
  OrgBillingView: "org.billing.view",
  OrgBillingManage: "org.billing.manage",
} as const;

interface PlatformRbacState {
  role: PlatformRole | null;
  permissions: Set<string>;
  scopedPermissions: Record<string, Set<string>>;
  isLoading: boolean;
  lastCheckedAt: number | null;
  lastError: string | null;
  loadPlatformAccess: (force?: boolean) => Promise<void>;
  revalidate: () => Promise<void>;
  hasPermission: (name: string) => boolean;
  reset: () => void;
}

const CACHE_TTL_MS = 60_000;
let accessGeneration = 0;
let pendingAccess: Promise<void> | null = null;

const ROLE_RANK: Record<string, number> = {
  owner: 3,
  admin: 3,
  member: 1,
};

function roleFromSnapshot(snapshot: RBACSnapshot): PlatformRole | null {
  let best: PlatformRole | null = null;
  let bestRank = 0;
  for (const assignment of snapshot.assignments ?? []) {
    if (assignment.ScopeKind !== "platform" && assignment.ScopeKind !== "org") {
      continue;
    }
    const name = String(assignment.RoleName ?? "").toLowerCase();
    const rank = ROLE_RANK[name] ?? 0;
    if (rank <= bestRank) continue;
    bestRank = rank;
    best = rank === 1 ? "member" : "admin";
  }
  return best;
}

function permissionsFromSnapshot(snapshot: RBACSnapshot): Set<string> {
  const out = new Set<string>();
  for (const bucket of Object.values(snapshot.permissions ?? {})) {
    for (const [name, granted] of Object.entries(bucket ?? {})) {
      if (granted) out.add(name);
    }
  }
  return out;
}

function scopedFromSnapshot(
  snapshot: RBACSnapshot,
): Record<string, Set<string>> {
  const out: Record<string, Set<string>> = {};
  for (const [scope, bucket] of Object.entries(snapshot.permissions ?? {})) {
    const granted = new Set<string>();
    for (const [name, ok] of Object.entries(bucket ?? {})) {
      if (ok) granted.add(name);
    }
    out[scope] = granted;
  }
  return out;
}

function stateFromSnapshot(snapshot: RBACSnapshot) {
  return {
    role: roleFromSnapshot(snapshot),
    permissions: permissionsFromSnapshot(snapshot),
    scopedPermissions: scopedFromSnapshot(snapshot),
    lastCheckedAt: Date.now(),
    lastError: null,
  };
}

export const usePlatformRbacStore = create<PlatformRbacState>((set, get) => ({
  role: null,
  permissions: new Set<string>(),
  scopedPermissions: {},
  isLoading: false,
  lastCheckedAt: null,
  lastError: null,
  async loadPlatformAccess(force = false) {
    if (pendingAccess) return pendingAccess;
    const { lastCheckedAt } = get();
    if (!force && lastCheckedAt && Date.now() - lastCheckedAt < CACHE_TTL_MS)
      return;
    const generation = accessGeneration;
    set({ isLoading: true, lastError: null });
    const request = (async () => {
      try {
        const snapshot = await rbacService.myPermissions();
        if (generation !== accessGeneration) return;
        set({ ...stateFromSnapshot(snapshot), isLoading: false });
      } catch (err) {
        if (generation !== accessGeneration) return;
        set({
          role: null,
          permissions: new Set<string>(),
          scopedPermissions: {},
          isLoading: false,
          lastCheckedAt: null,
          lastError: err instanceof Error ? err.message : String(err),
        });
      }
    })();
    pendingAccess = request;
    try {
      await request;
    } finally {
      if (pendingAccess === request) pendingAccess = null;
    }
  },
  async revalidate() {
    await pendingAccess;
    const generation = accessGeneration;
    try {
      const snapshot = await rbacService.myPermissions();
      if (generation === accessGeneration) set(stateFromSnapshot(snapshot));
    } catch {
      if (generation === accessGeneration) set({ lastCheckedAt: null });
    }
  },
  hasPermission(name: string) {
    return get().permissions.has(name);
  },
  reset() {
    accessGeneration += 1;
    pendingAccess = null;
    set({
      role: null,
      permissions: new Set<string>(),
      scopedPermissions: {},
      isLoading: false,
      lastCheckedAt: null,
      lastError: null,
    });
  },
}));

export function useOrgPermission(
  name: string,
  organizationId: number | null | undefined,
): boolean {
  return usePlatformRbacStore((s) => orgPermissionOf(s, name, organizationId));
}

export function orgPermissionOf(
  state: Pick<PlatformRbacState, "scopedPermissions">,
  name: string,
  organizationId: number | null | undefined,
): boolean {
  if (organizationId === null || organizationId === undefined) return false;
  return state.scopedPermissions[`org:${organizationId}`]?.has(name) ?? false;
}
