import { createFileRoute } from "@tanstack/react-router";

import { PolicyEditorPage } from "@/components/guardrails/policy-editor";

interface EditorSearch {
  preset?: string;
}

export const Route = createFileRoute("/admin/organization/guardrails_/$policyId")({
  validateSearch: (search: Record<string, unknown>): EditorSearch =>
    typeof search.preset === "string" && /^[\w-]{1,64}$/.test(search.preset) ? { preset: search.preset } : {},
  component: PolicyEditorRoute,
});

function PolicyEditorRoute() {
  const { policyId } = Route.useParams();
  const { preset } = Route.useSearch();
  return <PolicyEditorPage key={`${policyId}:${preset ?? ""}`} policyId={policyId} preset={preset} />;
}
