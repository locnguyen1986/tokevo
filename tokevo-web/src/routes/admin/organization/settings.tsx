import { createFileRoute } from "@tanstack/react-router";
import { OrganizationSettings } from "@/components/admin/organization-settings";

function OrganizationSettingsRoute() {
  return <OrganizationSettings />;
}

export const Route = createFileRoute("/admin/organization/settings")({
  component: OrganizationSettingsRoute,
});
