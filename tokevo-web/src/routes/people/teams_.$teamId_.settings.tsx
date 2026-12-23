import { createFileRoute } from "@tanstack/react-router";
import { TeamSettingsPage } from "@/components/people/team-settings";
import { requireOrgAdminBeforeLoad } from "@/lib/admin-route-guard";
import { validateSearchRecord } from "@/lib/search-record";

export const Route = createFileRoute("/people/teams_/$teamId_/settings")({
  beforeLoad: requireOrgAdminBeforeLoad,
  validateSearch: validateSearchRecord,
  component: TeamSettingsPage,
});
