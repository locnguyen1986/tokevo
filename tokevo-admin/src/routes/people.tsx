import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { PeopleDirectory } from "@/components/admin/people/people-directory";
import { validatePeopleSearch, type PeopleSearch } from "@/lib/people-filters";

function PeopleRoute() {
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/people" });
  return (
    <PeopleDirectory
      search={search}
      onSearchChange={(next: PeopleSearch) => void navigate({ to: "/people", search: next, replace: true })}
    />
  );
}

export const Route = createFileRoute("/people")({
  validateSearch: validatePeopleSearch,
  component: PeopleRoute,
});
