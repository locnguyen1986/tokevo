import { createFileRoute } from "@tanstack/react-router";

import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";
import { InsightsDeliveryPage } from "@/components/insights/insights-delivery";
import { InsightsEfficiencyPage } from "@/components/insights/insights-efficiency";
import { InsightsOverviewPage } from "@/components/insights/insights-overview";
import { InsightsPage } from "@/components/insights/insights-page";
import { insightsView } from "@/components/insights/insights-search";
import { AppShell } from "@/components/workspace/app-shell";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";

const WEEK_TABS = { overview: InsightsOverviewPage, delivery: InsightsDeliveryPage, efficiency: InsightsEfficiencyPage };

export const Route = createFileRoute("/insights")({
  validateSearch: validateAnalyticsSearch,
  component: InsightsRoute,
});

function InsightsRoute() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  const search = Route.useSearch();
  const view = insightsView(search);
  const WeekTab = view === "people" ? null : WEEK_TABS[view];
  const key = `${userId}:${orgId}`;
  return (
    <AppShell contentWidth="wide">
      {WeekTab ? <WeekTab key={`${view}:${key}`} search={search} /> : <InsightsPage key={key} rawSearch={search} />}
    </AppShell>
  );
}
