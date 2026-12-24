import { createFileRoute } from "@tanstack/react-router";

import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";
import { InsightsPage } from "@/components/insights/insights-page";
import { AppShell } from "@/components/workspace/app-shell";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";

export const Route = createFileRoute("/insights")({
  validateSearch: validateAnalyticsSearch,
  component: InsightsRoute,
});

function InsightsRoute() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return (
    <AppShell contentWidth="wide">
      <InsightsPage key={`${userId}:${orgId}`} rawSearch={Route.useSearch()} />
    </AppShell>
  );
}
