import { createFileRoute } from "@tanstack/react-router";

import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";
import { InsightsDeliveryPage } from "@/components/insights/insights-delivery";
import { InsightsOverviewPage } from "@/components/insights/insights-overview";
import { InsightsPage } from "@/components/insights/insights-page";
import { insightsView } from "@/components/insights/insights-search";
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
  const search = Route.useSearch();
  const view = insightsView(search);
  const key = `${userId}:${orgId}`;
  return (
    <AppShell contentWidth="wide">
      {view === "overview" ? <InsightsOverviewPage key={key} search={search} /> : view === "delivery" ? <InsightsDeliveryPage key={key} search={search} /> : <InsightsPage key={key} rawSearch={search} />}
    </AppShell>
  );
}
