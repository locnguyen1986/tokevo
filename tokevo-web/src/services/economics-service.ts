import { fetchJsonWithAuth, fetchWithAuth } from "@tokevo/session/api-client";
import type { Experiment, WorkloadComparison } from "@tokevo/analytics";
declare const TOKEVO_API_BASE_URL: string;
export interface GitHubMapping {
  installation_id: number;
  organization_id: number;
  reporter_ns: string;
  required_checks: string[];
}
export interface GitHubEvidence {
  installation_id: number;
  repository: string;
  pr_number: number;
  state: string;
  head_sha: string;
  ci_green: boolean;
  merged_at: string | null;
  reverted_at: string | null;
  refreshed_at: string | null;
  outcome_id: number | null;
}
const base = `${TOKEVO_API_BASE_URL}v1/`;
export interface RunReport {
  schema_version: string;
  run: {
    id: string;
    organization_id: number;
    workload: string;
    acceptance: string;
    state: string;
  };
  executions: number;
  tokens: number;
  costs_by_basis: Record<string, string>;
  supplier_estimate_usd: string;
  priced_executions: number;
  outcome_status: string | null;
  provider_children: {
    execution_id: string;
    child_seq: number;
    provider: string;
    model: string;
    evidence_kind: string;
    outcome: string;
    billable: boolean;
    rated_actual: string | null;
  }[];
  children_truncated: boolean;
}
export interface WorkloadRun {
  id: string;
  workload: string;
  state: string;
  started_at: string;
  budget_usd?: string | null;
  cost_usd: string;
  requests: number;
  budget_reached: boolean;
  models: string[] | null;
  repository?: string;
  result: { kind: string; status: string; title?: string; url?: string } | null;
}
export interface WorkloadRuns {
  runs: WorkloadRun[] | null;
  total: number;
  cost_usd: string;
  stopped: number;
}
export const economicsService = {
  runs: (window: { start: string; end: string }) =>
    fetchJsonWithAuth<WorkloadRuns>(
      `${base}admin/active-org/workload-runs?${new URLSearchParams({ start_date: window.start, end_date: window.end, limit: "100" })}`,
    ),
  run: (id: string) =>
    fetchJsonWithAuth<RunReport>(
      `${base}workload-runs/${encodeURIComponent(id)}`,
    ),

  declareExperiment: (
    data: Pick<
      Experiment,
      "external_id" | "baseline" | "candidate" | "basis" | "slo_ms"
    >,
  ) =>
    fetchJsonWithAuth<Experiment>(`${base}workload-experiments`, {
      method: "POST",
      body: JSON.stringify(data),
    }),
  compare: (id: string) =>
    fetchJsonWithAuth<WorkloadComparison>(
      `${base}workload-experiments/${encodeURIComponent(id)}`,
    ),
  promote: (id: string) =>
    fetchJsonWithAuth<WorkloadComparison>(
      `${base}workload-experiments/${encodeURIComponent(id)}/promote`,
      { method: "POST" },
    ),

  mappings: () =>
    fetchJsonWithAuth<{
      organization_id: number;
      configured: boolean;
      data: GitHubMapping[];
    }>(`${base}integrations/github`),
  evidence: () =>
    fetchJsonWithAuth<{ organization_id: number; data: GitHubEvidence[] }>(
      `${base}integrations/github/evidence`,
    ),
  map: async (mapping: Omit<GitHubMapping, "organization_id">) => {
    const response = await fetchWithAuth(`${base}integrations/github`, {
      method: "POST",
      body: JSON.stringify(mapping),
    });
    if (!response.ok)
      throw new Error(
        "Could not approve the installation. Check its operator approval and reporter settings.",
      );
  },
};
