import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Evals } from "@/components/admin/evals/evals";

function EvalsRoute() {
  const { run } = Route.useSearch();
  const navigate = useNavigate();
  return <Evals runId={run} onOpen={(id) => void navigate({ to: "/models/evals", search: id ? { run: id } : {} })} />;
}

export const Route = createFileRoute("/models/evals")({
  component: EvalsRoute,
  validateSearch: (search: Record<string, unknown>): { run?: string } =>
    typeof search.run === "string" ? { run: search.run } : {},
});
