import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export interface EvalCandidate {
  model: string;
  draft?: boolean;
  passed: number;
  failed: number;
  errors: number;
  unpriced: number;
  cost_usd: string;
  median_ms: number;
}

export interface EvalOutcome {
  status: "pass" | "fail" | "error";
  model?: string;
  cost_usd?: string;
  duration_ms: number;
  reason?: string;
}

export interface EvalCaseResult {
  case: string;
  tier?: string;
  task?: string;
  outcomes: EvalOutcome[];
}

export interface EvalRun {
  id: string;
  name: string;
  set_digest: string;
  policy_version?: number;
  judge_model?: string;
  judge_cost_usd?: string;
  cases: number;
  candidates: EvalCandidate[];
  results?: EvalCaseResult[];
  created_at: string;
}

const BASE = () => `${TOKEVO_API_BASE_URL}v1/admin/models/evals`;

export const evalsService = {
  list: async (): Promise<EvalRun[]> => {
    const res = await fetchJsonWithAuth<{ data?: EvalRun[] }>(`${BASE()}?limit=200`);
    return res.data ?? [];
  },
  get: (id: string) => fetchJsonWithAuth<EvalRun>(`${BASE()}/${encodeURIComponent(id)}`),
  remove: (id: string) => fetchJsonWithAuth<void>(`${BASE()}/${encodeURIComponent(id)}`, { method: "DELETE" }),
};
