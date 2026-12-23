import { createFileRoute } from "@tanstack/react-router";
import { TeamDetailPage } from "@/components/people/team-detail";
import { validateSearchRecord } from "@/lib/search-record";

export const Route = createFileRoute("/people/teams_/$teamId")({
  validateSearch: validateSearchRecord,
  component: TeamDetailPage,
});
