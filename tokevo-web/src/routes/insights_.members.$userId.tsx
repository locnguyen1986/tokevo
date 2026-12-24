import { createFileRoute } from "@tanstack/react-router";
import { InsightsMemberPage } from "@/components/insights/insights-member-page";
import { validateAnalyticsSearch } from "@/components/analytics/analytics-search";

export const Route = createFileRoute("/insights_/members/$userId")({
  validateSearch: validateAnalyticsSearch,
  component: InsightsMemberPage,
});
