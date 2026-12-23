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
  AdminFlags: "admin.feature_flags.manage",
  // Org-scoped management permissions. An organization's own
  // admins hold these for their org; the admin surfaces accept either the
  // platform admin.* permission or the matching org.* permission.
  OrgModels: "org.models.manage",
  // Bring your own key (owner and admin): the
  // organization's provider keys, their model mappings, routing and
  // templates. Internal prices stay on org.models.manage.
  OrgProvidersManage: "org.providers.manage",
  // Agents on service accounts: create and manage the
  // organization's agents and their keys. Owner and Admin; a team's owners and
  // admins manage that team's agents (team.admin). The Agents page follows the
  // server's per-agent can_manage rather than this flag.
  OrgAgentsManage: "org.agents.manage",
  // Usage-limit delegation.
  OrgUsageLimits: "org.usage_limits.manage",
  // Billing (seeded to org owner and admin). The wallet read is gated on view; every purchase is a
  // `manage` write.
  OrgBillingView: "org.billing.view",
  OrgBillingManage: "org.billing.manage",
} as const;

interface PlatformRbacState {
  role: PlatformRole | null;
  permissions: Set<string>;
  // scopedPermissions keeps the snapshot's buckets INTACT, keyed as the RBAC
  // engine keys them ("platform:", "org:5"). The flattened `permissions` set
  // above is right for nav visibility, where the backend re-authorizes every
  // call — and wrong for a control that claims a capability in a SPECIFIC
  // organization, because a grant held in org A would light the button up in
  // org B.
  scopedPermissions: Record<string, Set<string>>;
  isLoading: boolean;
  lastCheckedAt: number | null;
  lastError: string | null;
  loadPlatformAccess: (force?: boolean) => Promise<void>;
  /** Reads the permissions again behind an open page, which keeps them when that fails. */
  revalidate: () => Promise<void>;
  hasPermission: (name: string) => boolean;
  reset: () => void;
}

const CACHE_TTL_MS = 60_000;
let accessGeneration = 0;
let pendingAccess: Promise<void> | null = null;

// Role names the RBAC engine assigns at platform/org scope, ranked so the
// strongest one the caller holds wins. "owner" collapses onto "admin": the
// app only distinguishes admin and member.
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

// Flatten every granted permission across all scope buckets into one set.
// The admin section nav gates on permission names only (never on the scope
// they were granted at), and the backend re-authorizes each call per scope.
function permissionsFromSnapshot(snapshot: RBACSnapshot): Set<string> {
  const out = new Set<string>();
  for (const bucket of Object.values(snapshot.permissions ?? {})) {
    for (const [name, granted] of Object.entries(bucket ?? {})) {
      if (granted) out.add(name);
    }
  }
  return out;
}

// Keep the buckets as the engine sent them, for the checks that must not
// flatten. Bucket keys are "<kind>:<id>" — "platform:", "org:5".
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
          // Not an answer, so the next caller asks again.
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
    // A read already on its way may have started before the change.
    await pendingAccess;
    const generation = accessGeneration;
    try {
      const snapshot = await rbacService.myPermissions();
      if (generation === accessGeneration) set(stateFromSnapshot(snapshot));
    } catch {
      // The page keeps what it knew. The next route check reads again.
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

/**
 * useOrgPermission checks a permission IN ONE ORGANIZATION, and fails closed.
 *
 * The store's `permissions` set is flattened across every scope, which is
 * unsuitable for organization navigation or controls: a grant held in org A
 * would enable the purchase button in org B, where the gateway then refuses
 * the write.
 *
 * It answers false until the snapshot has loaded, which is the conservative
 * direction for a WRITE control: a button that appears a moment late is a much
 * smaller problem than one that promises something the backend will refuse.
 *
 * Platform standing never grants tenant-internal authority. Only the named
 * organization bucket can satisfy this check.
 */
export function useOrgPermission(
  name: string,
  organizationId: number | null | undefined,
): boolean {
  return usePlatformRbacStore((s) => orgPermissionOf(s, name, organizationId));
}

/**
 * orgPermissionOf is the rule `useOrgPermission` applies, as a plain function.
 *
 * It is exported so a test exercises THE SHIPPED SELECTOR rather than a copy of
 * it. A test that reimplements the rule passes just as happily against a
 * regression to the flattened set — it is testing itself.
 */
export function orgPermissionOf(
  state: Pick<PlatformRbacState, "scopedPermissions">,
  name: string,
  organizationId: number | null | undefined,
): boolean {
  if (organizationId === null || organizationId === undefined) return false;
  return state.scopedPermissions[`org:${organizationId}`]?.has(name) ?? false;
}
