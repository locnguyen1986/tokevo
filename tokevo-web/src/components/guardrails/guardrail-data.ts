import { useCallback, useEffect } from "react";

import { useOrgAdminFeatureAccess } from "@/components/capture/capture-access";
import { useLoaded } from "@/components/people/people-data";
import { ORG_FEATURE_GUARDRAILS } from "@/stores/org-features-store";
import { apiKeyService } from "@/services/admin-service";
import { useGuardrailStore } from "@/stores/guardrail-store";
import { collectOrgKeys } from "./guardrail-model";

export type GuardrailAccess = ReturnType<typeof useOrgAdminFeatureAccess> & { orgId: number };

export function useGuardrailAccess() {
  const access = useOrgAdminFeatureAccess(ORG_FEATURE_GUARDRAILS);
  const scope = useGuardrailStore((s) => s.scope);
  useEffect(() => {
    scope(access.orgId);
  }, [access.orgId, scope]);
  return access;
}

type Loader = "loadOverview" | "loadMeta" | "loadBindings" | "loadSettings";

function useScopedLoad(orgId: number, loader: Loader): () => void {
  const scoped = useGuardrailStore((s) => s.orgId === orgId);
  const load = useGuardrailStore((s) => s[loader]);
  useEffect(() => {
    if (scoped) void load(orgId);
  }, [scoped, orgId, load]);
  return useCallback(() => void load(orgId, true), [load, orgId]);
}

export function useGuardrailOverview(orgId: number) {
  const reload = useScopedLoad(orgId, "loadOverview");
  return { ...useGuardrailStore((s) => s.overview), reload };
}

export function useGuardrailMeta(orgId: number) {
  const reload = useScopedLoad(orgId, "loadMeta");
  return { ...useGuardrailStore((s) => s.meta), reload };
}

export function useGuardrailBindings(orgId: number) {
  const reload = useScopedLoad(orgId, "loadBindings");
  return { ...useGuardrailStore((s) => s.bindings), reload };
}

export function useGuardrailSettings(orgId: number) {
  const reload = useScopedLoad(orgId, "loadSettings");
  return { ...useGuardrailStore((s) => s.settings), reload };
}

export function useOrgKeys(orgId: number) {
  return useLoaded(() => apiKeyService.listAgentAssignments("org").then(collectOrgKeys), [orgId]);
}
