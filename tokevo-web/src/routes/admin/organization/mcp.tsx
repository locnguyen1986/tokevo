import { createFileRoute, redirect } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";
import { McpOrganizationSettings } from "@/components/admin/mcp-organization-settings";
import { McpPage } from "@/components/mcp/mcp-page";
import { OrganizationSettingsTabs } from "@/components/workspace/organization-settings-tabs";
import { mcpConsentRedirect } from "@/lib/mcp-consent-redirect";

function McpSettingsRoute() {
  return (
    <div className="space-y-6">
      <PageHeader as="h1" title="Organization settings" description="Connect AI clients to this organization's read-only Tokevo analytics. Each person's verified identity determines what their client can read." />
      <OrganizationSettingsTabs active="mcp" />
      <McpOrganizationSettings />
      <McpPage />
    </div>
  );
}

export const Route = createFileRoute("/admin/organization/mcp")({
  beforeLoad: ({ location }) => {
    const consent = mcpConsentRedirect(location.searchStr);
    if (consent) throw redirect({ href: consent, replace: true });
  },
  component: McpSettingsRoute,
});
