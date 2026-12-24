import { create } from "zustand";

import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

interface OrgFeatures {
  organizationId: number;
  features: Record<string, boolean>;
}

interface OrgFeaturesState {
  byOrg: Record<string, OrgFeatures | undefined>;
  loading: Record<string, boolean>;
  errors: Record<string, string | undefined>;
  load: (orgId: number | null | undefined, force?: boolean) => Promise<void>;
  prefetchActive: () => Promise<number | null>;
  reset: () => void;
}

const key = (orgId: number | null | undefined) => String(orgId ?? 0);
const ORG_FEATURES_URL = () => `${TOKEVO_API_BASE_URL}v1/me/org-features`;

let pendingActive: Promise<number | null> | null = null;
let generation = 0;

export const useOrgFeaturesStore = create<OrgFeaturesState>()((set, get) => ({
  byOrg: {},
  loading: {},
  errors: {},
  load: async (orgId, force = false) => {
    if (!orgId) return;
    const k = key(orgId);
    if (!force && pendingActive) await pendingActive;
    if (!force && (get().byOrg[k] || get().loading[k])) return;
    const started = generation;
    set((s) => ({ loading: { ...s.loading, [k]: true } }));
    try {
      const res = await fetchJsonWithAuth<{ organization_id: number; features: Record<string, boolean> }>(
        ORG_FEATURES_URL(),
      );
      if (started !== generation) return;
      set((s) => ({
        byOrg: { ...s.byOrg, [k]: { organizationId: res.organization_id, features: res.features ?? {} } },
        loading: { ...s.loading, [k]: false },
        errors: { ...s.errors, [k]: undefined },
      }));
    } catch (e) {
      if (started !== generation) return;
      set((s) => ({
        loading: { ...s.loading, [k]: false },
        errors: { ...s.errors, [k]: e instanceof Error ? e.message : String(e) },
      }));
    }
  },
  prefetchActive: () => {
    if (pendingActive) return pendingActive;
    const started = generation;
    const request = (async () => {
      try {
        const res = await fetchJsonWithAuth<{ organization_id: number; features: Record<string, boolean> }>(ORG_FEATURES_URL());
        if (started !== generation || !res.organization_id) return null;
        const k = key(res.organization_id);
        if (!get().byOrg[k]) {
          set((s) => ({
            byOrg: { ...s.byOrg, [k]: { organizationId: res.organization_id, features: res.features ?? {} } },
            errors: { ...s.errors, [k]: undefined },
          }));
        }
        return res.organization_id;
      } catch {
        return null;
      }
    })();
    pendingActive = request;
    void request.finally(() => {
      if (pendingActive === request) pendingActive = null;
    });
    return request;
  },
  reset: () => {
    generation += 1;
    pendingActive = null;
    set({ byOrg: {}, loading: {}, errors: {} });
  },
}));

export function useOrgFeatures(orgId: number | null | undefined): {
  features: Record<string, boolean> | undefined;
  loading: boolean;
  error: string | undefined;
  reload: () => void;
} {
  const k = key(orgId);
  const entry = useOrgFeaturesStore((s) => s.byOrg[k]);
  const loading = useOrgFeaturesStore((s) => Boolean(s.loading[k]));
  const error = useOrgFeaturesStore((s) => s.errors[k]);
  const load = useOrgFeaturesStore((s) => s.load);
  return {
    features: entry?.features,
    loading,
    error,
    reload: () => void load(orgId, true),
  };
}

export function orgFeatureOn(features: Record<string, boolean> | undefined, feature: string): boolean {
  return features?.[feature] === true;
}

export const ORG_FEATURE_INSIGHTS = "insights";
export const ORG_FEATURE_INSIGHTS_PROMPT_SUMMARIES = "insights_prompt_summaries";
export const ORG_FEATURE_BYOK = "byok";
export const ORG_FEATURE_DATA_CAPTURE = "data_capture";
export const ORG_FEATURE_GUARDRAILS = "guardrails";
