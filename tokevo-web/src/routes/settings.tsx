import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { requireSignedInBeforeLoad } from "@/lib/admin-route-guard";

function SettingsRoot() {
  return (
    <AppShell>
      <Outlet />
    </AppShell>
  );
}

export const Route = createFileRoute("/settings")({
  beforeLoad: requireSignedInBeforeLoad,
  component: SettingsRoot,
});
