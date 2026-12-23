import { useEffect } from "react";

import { LinkTabs } from "@/components/capture/capture-ui";
import { visibleSettingsTabs } from "@/components/workspace/nav-model";
import { useOrgFeatures, useOrgFeaturesStore } from "@/stores/org-features-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";

/**
 * The General | MCP | … | Guardrails tabs under every Organization
 * settings page. A feature-gated tab (Guardrails) shows only once the active
 * organization's resolved feature map says ON.
 */
export function OrganizationSettingsTabs({ active }: { active: string }) {
  const organizations = useOrganizationStore((s) => s.organizations);
  const activeOrganizationId = useOrganizationStore((s) => s.activeOrganizationId);
  const orgId = resolveActiveOrganization(organizations, activeOrganizationId)?.id;
  const { features } = useOrgFeatures(orgId);
  const load = useOrgFeaturesStore((s) => s.load);
  useEffect(() => {
    if (orgId) void load(orgId);
  }, [orgId, load]);
  return <LinkTabs tabs={visibleSettingsTabs(features)} active={active} label="Organization settings sections" />;
}
