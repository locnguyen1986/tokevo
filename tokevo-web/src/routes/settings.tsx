import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { requireSignedInBeforeLoad } from "@/lib/admin-route-guard";

// /settings now holds only organization pages that could not move: Billing &
// credits (its URL is the payment providers' return address), the caller's
// Budgets & limits and Workload efficiency with its run reports (linked from
// GitHub check runs). Each is a rail destination of its own under
// Organization.
//
// The auth gate is a beforeLoad redirect rather than the old in-component
// effect: an effect renders the page once before bouncing, which flashed
// account settings at signed-out visitors.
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
