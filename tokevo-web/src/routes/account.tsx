import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AccountNav } from "@/components/account/account-nav";
import { AppShell } from "@/components/workspace/app-shell";
import { requireSignedInBeforeLoad } from "@/lib/admin-route-guard";

function AccountRoot() {
  return (
    <AppShell>
      <div className="space-y-6">
        <AccountNav />
        <Outlet />
      </div>
    </AppShell>
  );
}

export const Route = createFileRoute("/account")({
  beforeLoad: requireSignedInBeforeLoad,
  component: AccountRoot,
});
