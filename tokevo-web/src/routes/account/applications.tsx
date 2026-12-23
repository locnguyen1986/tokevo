import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";

import { MyApplicationConsent } from "@/components/admin/applications-settings";

function AccountApplicationsRoute() {
  return (
    <div className="space-y-6">
      <PageHeader
        as="h1"
        title="Connected applications"
        description="Choose which applications may read Tokevo as you in this organization, and withdraw that at any time."
      />
      <MyApplicationConsent />
    </div>
  );
}

export const Route = createFileRoute("/account/applications")({
  component: AccountApplicationsRoute,
});
