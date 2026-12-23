import { createFileRoute } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { InsightsPage } from "@/components/insights/insights-page";

export const Route = createFileRoute("/activities")({
  validateSearch: validateAnalyticsSearch,
  component: ActivitiesRoute,
});

function ActivitiesRoute() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return (
    <AppShell contentWidth="wide">
      <InsightsPage key={`${userId}:${orgId}`} rawSearch={Route.useSearch()} view="activities" />
    </AppShell>
  );
}
