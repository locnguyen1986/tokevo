import { useMemo } from "react";

import { useOrgKeys } from "@/components/guardrails/guardrail-data";
import { useLoaded, useOrgAgentDirectory, useOrgMembers, useTeamsDirectory } from "@/components/people/people-data";
import { captureService } from "@/services/capture-service";
import type { ScopeOptions } from "./capture-rules-model";

export function useScopeOptions(orgId: number | undefined): ScopeOptions {
  const keys = useOrgKeys(orgId ?? 0);
  const members = useOrgMembers(orgId);
  const agents = useOrgAgentDirectory(orgId);
  const teams = useTeamsDirectory(orgId);
  const seen = useLoaded(() => captureService.previewRules({ items: [], sample_percent: 100 }), [orgId], Boolean(orgId));
  return useMemo(
    () => ({
      api_key_ids: (keys.data ?? []).map((k) => ({ value: k.id, label: k.name, hint: k.ownerEmail })),
      models: (seen.data?.models ?? []).map((m) => ({ value: m, label: m })),
      user_ids: [
        ...(members.data ?? []).map((m) => ({ value: String(m.user_id), label: m.name || m.email || `Person ${m.user_id}`, hint: m.name ? m.email : undefined })),
        ...[...agents].map(([id, a]) => ({ value: id, label: a.name, hint: "Agent" })),
      ],
      team_ids: (teams.data ?? []).map((t) => ({ value: String(t.internal_id), label: t.name })),
    }),
    [keys.data, members.data, agents, teams.data, seen.data],
  );
}
