import { PlatformPermissions, useOrgPermission, usePlatformRbacStore } from "@/stores/platform-rbac-store";

export function useOrgUsageAuthority(orgId: number | null | undefined) {
  const canViewOrgUsage = useOrgPermission(PlatformPermissions.OrgUsageLimits, orgId);
  const canAdminister = useOrgPermission(PlatformPermissions.OrgAdmin, orgId);
  const canViewDirectory = useOrgPermission(PlatformPermissions.OrgMembersView, orgId);
  const checked = usePlatformRbacStore((s) => s.lastCheckedAt !== null);
  const error = usePlatformRbacStore((s) => s.lastError);
  const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  return {
    canViewOrgUsage,
    canAdminister,
    canViewInsights: canAdminister,
    canViewDirectory,
    rbacReady: checked && error === null,
    rbacUnavailable: error !== null,
    retry: () => void loadPlatformAccess(true),
  };
}
