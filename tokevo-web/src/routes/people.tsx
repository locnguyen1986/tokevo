import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { requirePeopleBeforeLoad } from "@/lib/admin-route-guard";

function PeopleRoot() {
  return (
    <AppShell contentWidth="wide">
      <Outlet />
    </AppShell>
  );
}

export const Route = createFileRoute("/people")({
  beforeLoad: requirePeopleBeforeLoad,
  component: PeopleRoot,
});
