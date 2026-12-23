import { createFileRoute } from "@tanstack/react-router";
import { BudgetDetailPage } from "@/components/admin/usage-limits/budget-detail";
import { requireOrgPermissionBeforeLoad } from "@/lib/admin-route-guard";
import { PlatformPermissions } from "@/stores/platform-rbac-store";

export const Route = createFileRoute("/admin/organization/limits_/$policyId")({
  beforeLoad: ({ location }) => requireOrgPermissionBeforeLoad(PlatformPermissions.OrgUsageLimits, location),
  component: BudgetDetailRoute,
});

function BudgetDetailRoute() {
  const { policyId } = Route.useParams();
  return <BudgetDetailPage policyId={Number(policyId)} />;
}
