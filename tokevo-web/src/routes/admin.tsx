import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { requireCustomerRouteBeforeLoad } from "@/lib/admin-route-guard";

function AdminRoot() {
  return (
    <AppShell>
      <Outlet />
    </AppShell>
  );
}

export const Route = createFileRoute("/admin")({
  beforeLoad: requireCustomerRouteBeforeLoad,
  component: AdminRoot,
});
