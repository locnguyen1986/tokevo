import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";
import { ApplicationsSettings } from "@/components/admin/applications-settings";
import { OrganizationSettingsTabs } from "@/components/workspace/organization-settings-tabs";

function ApplicationsRoute() {
  return (
    <div className="space-y-6">
      <PageHeader as="h1" title="Organization settings" description="Applications that use Tokevo for sign-in and organization membership." />
      <OrganizationSettingsTabs active="applications" />
      <ApplicationsSettings />
    </div>
  );
}

export const Route = createFileRoute("/admin/organization/applications")({
  component: ApplicationsRoute,
});
