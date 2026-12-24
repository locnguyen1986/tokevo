import { createFileRoute } from "@tanstack/react-router";

import { AnalyticsPage } from "@/components/analytics/analytics-page";
import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";
import { AppShell } from "@/components/workspace/app-shell";
import { requireSignedInBeforeLoad } from "@/lib/admin-route-guard";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";

function AnalyticsRoute() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return (
    <AppShell contentWidth="wide">
      <AnalyticsPage key={`${userId}:${orgId}`} rawSearch={Route.useSearch()} />
    </AppShell>
  );
}

export const Route = createFileRoute("/analytics")({
  validateSearch: validateAnalyticsSearch,
  beforeLoad: requireSignedInBeforeLoad,
  component: AnalyticsRoute,
});
