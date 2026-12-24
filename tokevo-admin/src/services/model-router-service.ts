import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export interface ModelRouterTier {
  name: string;
  description: string;
  models: string[];
  strengths?: Record<string, string[]>;
}

export interface ModelRouterTask {
  name: string;
  description: string;
}

export interface ModelRouterRuleWhen {
  team?: number[];
  tag?: string[];
  api?: string[];
  tools?: boolean;
  min_input_tokens?: number;
  max_input_tokens?: number;
  tier?: string[];
  task?: string[];
}

export interface ModelRouterRule {
  name: string;
  mode: "shadow" | "canary" | "on";
  percent?: number;
  when: ModelRouterRuleWhen;
  use: { tier?: string; models?: string[] };
}

export interface ToolFailureEscalation {
  failures: number;
  max_turns: number;
  max_spend_share: number;
}

export interface ModelRouterPolicyInput {
  enabled: boolean;
  classifier_model: string;
  min_confidence?: number;
  classifier_timeout_ms?: number;
  fallback_tier?: string;
  tiers: ModelRouterTier[];
  tasks?: ModelRouterTask[];
  task_min_confidence?: number;
  prefer_native_api?: boolean;
  escalate_on_correction?: boolean;
  escalate_on_tool_failures?: ToolFailureEscalation | null;
  sticky_min_context_tokens?: number;
  rules?: ModelRouterRule[];
}

export interface ModelRouterPolicy
  extends Required<
    Omit<
      ModelRouterPolicyInput,
      "fallback_tier" | "tasks" | "task_min_confidence" | "prefer_native_api" | "escalate_on_correction" | "escalate_on_tool_failures" | "sticky_min_context_tokens" | "rules"
    >
  > {
  tasks: ModelRouterTask[];
  task_min_confidence: number;
  prefer_native_api: boolean;
  escalate_on_correction: boolean;
  escalate_on_tool_failures?: ToolFailureEscalation | null;
  sticky_min_context_tokens: number;
  rules: ModelRouterRule[];
  scope: "platform" | "organization";
  organization_id?: number;
  organization_name?: string;
  fallback_tier?: string;
  version: number;
  updated_by?: number;
  created_at: string;
  updated_at: string;
}

export interface ModelRouterDefaults {
  virtual_model: string;
  classifier_model: string;
  min_confidence: number;
  classifier_timeout_ms: number;
  tiers: ModelRouterTier[];
  tasks: ModelRouterTask[];
  task_min_confidence: number;
  escalate_on_correction: boolean;
  escalate_on_tool_failures?: ToolFailureEscalation | null;
  sticky_min_context_tokens: number;
}

export interface ModelRouterPolicyList {
  defaults: ModelRouterDefaults;
  platform: ModelRouterPolicy | null;
  organizations: ModelRouterPolicy[];
}

export interface ModelRouterRejection {
  model: string;
  tier: string;
  reason: "unavailable" | "not_generative" | "access_policy" | "context_window" | "other_provider";
}

export interface ModelRouterDecision {
  requested: string;
  model: string;
  tier: string;
  tier_rank: number;
  classified_tier?: string;
  reason:
    | "classified"
    | "low_confidence_escalated"
    | "classifier_failed"
    | "no_request_text"
    | "classifier_skipped"
    | "continuation"
    | "correction_escalated"
    | "tool_failures_escalated"
    | "rule";
  confidence?: number;
  probabilities?: Record<string, number>;
  task?: string;
  task_confidence?: number;
  task_applied?: boolean;
  picked_by?: "strength" | "native_api";
  correction?: boolean;
  correction_probability?: number;
  previous_model?: string;
  previous_tier?: string;
  previous_tier_rank?: number;
  sticky?: boolean;
  tool_failures?: number;
  escalation_held?: "max_turns" | "max_spend_share" | "spend_unknown";
  classifier: string;
  classifier_version?: string;
  classifier_latency_ms?: number;
  classifier_input_tokens?: number;
  classifier_error?: string;
  cached?: boolean;
  policy_scope: string;
  policy_version: number;
  access_policy_observed?: boolean;
  context_window_ignored?: boolean;
  continuation_unpinned?: boolean;
  rejected?: ModelRouterRejection[];
  baseline_model?: string;
  rule?: string;
  rule_mode?: ModelRouterRule["mode"];
  rule_trials?: { rule: string; outcome: "shadow" | "control"; model?: string; tier?: string }[];
}

export interface ModelRouterPreview {
  decision: ModelRouterDecision | null;
  error?: string;
}

export interface ModelRouterSuggestion {
  id: string;
  kind: "strength" | "try_cheaper" | "start_canary" | "back_to_shadow" | "reorder";
  summary: string;
  evidence: string[];
  caution?: string;
  policy: ModelRouterPolicy;
}

export interface ModelRouterSuggestions {
  policy_version: number;
  since: string;
  requests: number;
  evaluations: number;
  data: ModelRouterSuggestion[];
}

const BASE = () => `${TOKEVO_API_BASE_URL}v1/admin/models/router`;

export const modelRouterService = {
  list: async (): Promise<ModelRouterPolicyList> =>
    fetchJsonWithAuth<ModelRouterPolicyList>(BASE()),

  suggestions: async (organizationId?: number): Promise<ModelRouterSuggestions> =>
    fetchJsonWithAuth<ModelRouterSuggestions>(
      `${BASE()}/suggestions${organizationId === undefined ? "" : `?organization_id=${organizationId}`}`,
    ),

  savePlatform: async (policy: ModelRouterPolicyInput): Promise<ModelRouterPolicy> =>
    fetchJsonWithAuth<ModelRouterPolicy>(`${BASE()}/platform`, {
      method: "PUT",
      body: JSON.stringify(policy),
    }),

  saveOrganization: async (
    organizationId: number,
    policy: ModelRouterPolicyInput,
  ): Promise<ModelRouterPolicy> =>
    fetchJsonWithAuth<ModelRouterPolicy>(`${BASE()}/organizations/${organizationId}`, {
      method: "PUT",
      body: JSON.stringify(policy),
    }),

  deleteOrganization: async (organizationId: number): Promise<void> =>
    fetchJsonWithAuth<void>(`${BASE()}/organizations/${organizationId}`, { method: "DELETE" }),

  preview: async (body: {
    organization_id?: number;
    prompt: string;
    earlier_prompts?: string[];
    policy?: ModelRouterPolicyInput;
    dialect?: "chat" | "messages" | "responses";
    previous_model?: string;
    context_tokens?: number;
    tags?: string[];
    tools?: boolean;
    tool_failures?: number;
  }): Promise<ModelRouterPreview> =>
    fetchJsonWithAuth<ModelRouterPreview>(`${BASE()}/preview`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
};

export function policyInput(p: ModelRouterPolicy): ModelRouterPolicyInput {
  return {
    enabled: p.enabled,
    classifier_model: p.classifier_model,
    min_confidence: p.min_confidence,
    classifier_timeout_ms: p.classifier_timeout_ms,
    fallback_tier: p.fallback_tier ?? "",
    tiers: p.tiers.map(copyTier),
    tasks: (p.tasks ?? []).map((t) => ({ ...t })),
    task_min_confidence: p.task_min_confidence,
    prefer_native_api: p.prefer_native_api,
    escalate_on_correction: p.escalate_on_correction ?? false,
    escalate_on_tool_failures: p.escalate_on_tool_failures ?? null,
    sticky_min_context_tokens: p.sticky_min_context_tokens ?? 0,
    rules: structuredClone(p.rules ?? []),
  };
}

function copyTier(t: ModelRouterTier): ModelRouterTier {
  const out: ModelRouterTier = { name: t.name, description: t.description, models: [...t.models] };
  if (t.strengths) out.strengths = Object.fromEntries(Object.entries(t.strengths).map(([m, ks]) => [m, [...ks]]));
  return out;
}

export function draftFromDefaults(d: ModelRouterDefaults): ModelRouterPolicyInput {
  return {
    enabled: false,
    classifier_model: d.classifier_model,
    min_confidence: d.min_confidence,
    classifier_timeout_ms: d.classifier_timeout_ms,
    fallback_tier: "",
    tiers: d.tiers.map(copyTier),
    tasks: (d.tasks ?? []).map((t) => ({ ...t })),
    task_min_confidence: d.task_min_confidence,
    prefer_native_api: true,
    escalate_on_correction: d.escalate_on_correction ?? true,
    escalate_on_tool_failures: d.escalate_on_tool_failures ?? null,
    sticky_min_context_tokens: d.sticky_min_context_tokens ?? 20000,
    rules: [],
  };
}
