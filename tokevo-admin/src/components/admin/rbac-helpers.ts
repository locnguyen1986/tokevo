import type {
  RBACPermission,
  RBACRole,
  RBACRoleDetail,
  RBACRoleHierarchyRef,
  ScopeKind,
} from "@/services/rbac-service";

export type RoleTreeNodeData = {
  role: RBACRole;
  depth: number;
  children: RoleTreeNodeData[];
};

export const SCOPE_LABEL: Record<ScopeKind, string> = {
  platform: "Platform",
  org: "Organization",
};

export function groupBy<T, K>(arr: T[], key: (t: T) => K): Map<K, T[]> {
  const out = new Map<K, T[]>();
  for (const item of arr) {
    const k = key(item);
    const list = out.get(k) ?? [];
    list.push(item);
    out.set(k, list);
  }
  return out;
}

export function rolePermissionCounts(role: RBACRole, detail?: RBACRoleDetail) {
  const direct = detail?.direct_permission_ids?.length ?? role.PermissionIDs?.length ?? 0;
  const effective = detail?.effective_permission_ids?.length ?? direct;
  return { direct, inherited: Math.max(effective - direct, 0), effective };
}

export function rolePermissionChips(
  role: RBACRole,
  detail: RBACRoleDetail | undefined,
  permissions: RBACPermission[],
) {
  const byID = new Map(permissions.map((permission) => [permission.ID, permission]));
  const directIDs = detail?.direct_permission_ids ?? role.PermissionIDs ?? [];
  const effectiveIDs = detail?.effective_permission_ids ?? directIDs;
  const direct = new Set(directIDs);
  return effectiveIDs
    .map((id) => {
      const permission = byID.get(id);
      return {
        id,
        name: permission?.Name ?? `permission #${id}`,
        inherited: !direct.has(id),
      };
    })
    .sort((a, b) => a.name.localeCompare(b.name));
}

export function buildRoleTree(
  roles: RBACRole[],
  details: Map<number, RBACRoleDetail>,
): RoleTreeNodeData[] {
  const rolesByID = new Map(roles.map((role) => [role.ID, role]));
  const children = new Map<number, RBACRole[]>();
  const childIDs = new Set<number>();

  for (const role of roles) {
    const detail = details.get(role.ID);
    for (const parent of detail?.inherits_from ?? []) {
      if (!rolesByID.has(parent.role_id)) continue;
      const list = children.get(parent.role_id) ?? [];
      list.push(role);
      children.set(parent.role_id, list);
      childIDs.add(role.ID);
    }
  }

  const roots = roles.filter((role) => !childIDs.has(role.ID));
  const build = (
    role: RBACRole,
    depth: number,
    path: Set<number>,
  ): RoleTreeNodeData => {
    const nextPath = new Set(path);
    nextPath.add(role.ID);
    const nested = (children.get(role.ID) ?? [])
      .filter((child) => !nextPath.has(child.ID))
      .map((child) => build(child, depth + 1, nextPath));
    return { role, depth, children: nested };
  };

  return roots.map((role) => build(role, 0, new Set()));
}

export function refLabel(ref: RBACRoleHierarchyRef): string {
  return ref.display_name || String(ref.role_name);
}

export function viaLabel(via: RBACRoleHierarchyRef[]): string {
  return via.map(refLabel).join(" -> ");
}
