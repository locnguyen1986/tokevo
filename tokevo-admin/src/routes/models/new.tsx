import { createFileRoute } from "@tanstack/react-router";
import { NewModel } from "@/components/admin/models/new-model";

export const Route = createFileRoute("/models/new")({
  validateSearch: (search: Record<string, unknown>): { discovered?: number; suggested?: string } => {
    const discovered = Number(search.discovered);
    return {
      discovered: Number.isSafeInteger(discovered) && discovered > 0 ? discovered : undefined,
      suggested: typeof search.suggested === "string" && search.suggested !== "" ? search.suggested : undefined,
    };
  },
  component: NewModelRoute,
});

function NewModelRoute() {
  const { discovered, suggested } = Route.useSearch();
  return <NewModel discoveredId={discovered} suggestedId={suggested} />;
}
