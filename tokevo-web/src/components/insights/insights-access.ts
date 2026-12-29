import { useEffect, useLayoutEffect, useMemo } from "react";
import { invalidateAnalytics } from "@tokevo/analytics";

import { useOrgUsageAuthority } from "@/lib/usage-authority";
import { useAuth } from "@/stores/auth-store";
import { ORG_FEATURE_DATA_CAPTURE, ORG_FEATURE_INSIGHTS, ORG_FEATURE_INSIGHTS_PROMPT_SUMMARIES, orgFeatureOn, useOrgFeatures } from "@/stores/org-features-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";

let readFor: string | undefined;

export function useInsightsAccess() {
  const organizations = useOrganizationStore((s) => s.organizations);
  const organizationsLoaded = useOrganizationStore((s) => s.organizationsLoaded);
  const activeOrganizationId = useOrganizationStore((s) => s.activeOrganizationId);
  const fetchOrganizations = useOrganizationStore((s) => s.fetchOrganizations);
  useEffect(() => {
    void fetchOrganizations();
  }, [fetchOrganizations]);
  const activeOrg = resolveActiveOrganization(organizations, activeOrganizationId);
  const user = useAuth((s) => s.user);
  const authority = useOrgUsageAuthority(activeOrg?.id);
  const orgFeatures = useOrgFeatures(activeOrg?.id);
  const identity = useMemo(() => ({ userId: user?.id ?? "anonymous", organizationId: activeOrg?.id ?? null }), [user?.id, activeOrg?.id]);
  useLayoutEffect(() => {
    const now = `${identity.userId}:${identity.organizationId ?? 0}`;
    if (now !== readFor) invalidateAnalytics();
    readFor = now;
  }, [identity]);
  return {
    activeOrg,
    authority,
    orgFeatures,
    identity,
    ready: organizationsLoaded && authority.rbacReady,
    featuresKnown: orgFeatures.features !== undefined,
    insightsOn: orgFeatureOn(orgFeatures.features, ORG_FEATURE_INSIGHTS),
    summariesOn: orgFeatureOn(orgFeatures.features, ORG_FEATURE_INSIGHTS_PROMPT_SUMMARIES),
    captureOn: orgFeatureOn(orgFeatures.features, ORG_FEATURE_DATA_CAPTURE) && authority.canViewInsights,
  };
}

export type InsightsAccess = ReturnType<typeof useInsightsAccess>;
