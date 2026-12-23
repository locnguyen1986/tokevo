import { GitHubEconomics } from "./github-economics";
import { PageHeader } from "@tokevo/ui";

import { useState } from "react";
import { SSOSection } from "@/components/admin/sso-section";
import { VerifiedDomainsSection } from "@/components/admin/verified-domains-section";
import { OrganizationSettingsTabs } from "@/components/workspace/organization-settings-tabs";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";

export function OrganizationSettings() {
  const organizationKey = useOrganizationStore(
    (state) => String(resolveActiveOrganization(state.organizations, state.activeOrganizationId)?.id ?? ""),
  );
  const [domainsVersion, setDomainsVersion] = useState(0);
  return (
    <div className="space-y-6">
      <PageHeader
        as="h1"
        title="Organization settings"
        description="Manage member enrollment, integrations and how this organization connects AI clients."
      />
      <OrganizationSettingsTabs active="general" />
      <VerifiedDomainsSection key={`domains-${organizationKey}`} onChanged={() => setDomainsVersion((v) => v + 1)} />
      <SSOSection key={`sso-${organizationKey}`} domainsVersion={domainsVersion} />
      <GitHubEconomics />
    </div>
  );
}
