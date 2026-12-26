import { createFileRoute, Outlet } from "@tanstack/react-router";

import { AppShell } from "@/components/workspace/app-shell";
import { requireSignedInBeforeLoad } from "@/lib/admin-route-guard";

function ProjectsRoot() {
  return (
    <AppShell contentWidth="wide">
      <Outlet />
    </AppShell>
  );
}

export const Route = createFileRoute("/projects")({
  beforeLoad: requireSignedInBeforeLoad,
  component: ProjectsRoot,
});
