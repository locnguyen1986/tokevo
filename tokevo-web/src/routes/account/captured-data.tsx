import { createFileRoute } from "@tanstack/react-router";

import { MyCapturedDataPage } from "@/components/capture/my-captured-data-page";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";

function CapturedDataRoute() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return <MyCapturedDataPage key={`${userId}:${orgId}`} />;
}

export const Route = createFileRoute("/account/captured-data")({
  component: CapturedDataRoute,
});
