import { createFileRoute } from "@tanstack/react-router";
import { UsageReportsPage } from "@/components/admin/usage-reports-page";

export const Route = createFileRoute("/admin/organization/reports")({
  component: UsageReportsPage,
});
