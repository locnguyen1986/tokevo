import { createFileRoute } from "@tanstack/react-router";
import { PersonPage } from "@/components/admin/people/person-page";

export const Route = createFileRoute("/people_/$userId")({
  component: PersonRoute,
});

function PersonRoute() {
  const { userId } = Route.useParams();
  return <PersonPage userId={userId} />;
}
