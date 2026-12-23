export type UsageLimitScopeKind = "platform" | "organization" | "user" | "team" | "agent";
export type UsageLimitAllocation = "shared" | "per_user" | "per_tag";
export type UsageLimitEnforcementMode = "observe" | "block";

export interface UsageLimitAmount {
  requests?: number;
  total_tokens?: number;
  cost_usd?: string | number;
}

export type UsageLimitWindowKind =
  | "fixed"
  | "calendar_month"
  | "calendar_week"
  | "calendar_quarter"
  | "calendar_year"
  | "rolling"
  | "date_range";

export interface UsageLimitPolicy {
  id: number;
  scope_kind: UsageLimitScopeKind;
  scope_id?: number | null;
  organization_id?: number | null;
  allocation: UsageLimitAllocation;
  window_kind?: UsageLimitWindowKind;
  window_seconds: number;
  rolling_days?: number | null;
  starts_at?: string | null;
  ends_at?: string | null;
  time_zone?: string;
  model_ids?: string[];
  model_patterns?: string[];
  alert_thresholds?: number[];
  name?: string | null;
  limit_usd?: string | number | null;
  limit_requests?: number | null;
  limit_total_tokens?: number | null;
  provider?: string | null;
  model?: string | null;
  source?: string | null;
  exclude_org_key?: boolean;
  enabled: boolean;
  enforcement_mode: UsageLimitEnforcementMode;
  description?: string | null;
  tag_match?: string[];
  tag_key?: string | null;
  created_at?: string;
  updated_at?: string;
}

export interface UsageLimitWindow {
  id: number;
  policy_id: number;
  subject_key: string;
  window_start: string;
  window_end: string;
  used_requests: number;
  used_total_tokens: number;
  used_cost_usd: string | number;
  reserved_requests: number;
  reserved_total_tokens: number;
  reserved_cost_usd: string | number;
  extra_cost_usd?: string | number;
  status: string;
  created_at?: string;
  updated_at?: string;
}

export interface UsageLimitDecision {
  policy: UsageLimitPolicy;
  window: UsageLimitWindow;
  subject_key: string;
  would_exceed: boolean;
  remaining: UsageLimitAmount;
  used: UsageLimitAmount;
  reserved: UsageLimitAmount;
  limit: UsageLimitAmount;
  period_start?: string;
  period_end?: string;
  next_release_usd?: string | number | null;
}

export interface UsageLimitStatus {
  allowed: boolean;
  reservation_group_id?: string;
  decisions: UsageLimitDecision[];
  violations?: UsageLimitDecision[];
  retry_after_seconds?: number;
  reset_at?: string;
}

export interface UsageLimitPolicyPayload {
  scope_kind: UsageLimitScopeKind;
  scope_id?: number | null;
  organization_id?: number | null;
  allocation?: UsageLimitAllocation;
  window_kind?: UsageLimitWindowKind;
  window_seconds?: number;
  rolling_days?: number | null;
  starts_at?: string | null;
  ends_at?: string | null;
  time_zone?: string;
  model_ids?: string[];
  model_patterns?: string[];
  alert_thresholds?: number[];
  name?: string | null;
  limit_usd?: string | number | null;
  limit_requests?: number | null;
  limit_total_tokens?: number | null;
  provider?: string | null;
  model?: string | null;
  source?: string | null;
  exclude_org_key?: boolean;
  enabled?: boolean;
  enforcement_mode?: UsageLimitEnforcementMode;
  description?: string | null;
  tag_match?: string[];
  tag_key?: string | null;
}

export type UsageLimitDimension = "usd" | "requests" | "total_tokens";

export interface UsageLimitClampViolation {
  policy_id?: number;
  dimension: UsageLimitDimension;
  requested_limit: string | number;
  requested_window_seconds: number;
  parent_policy_id: number;
  parent_scope_kind: UsageLimitScopeKind;
  parent_limit: string | number;
  parent_window_kind?: UsageLimitWindowKind;
  parent_window_seconds: number;
  windows_differ?: boolean;
}

export interface UsageLimitWriteWarnings {
  children_exceeding?: UsageLimitClampViolation[];
}

export interface UsageLimitWriteResult extends UsageLimitPolicy {
  warnings?: UsageLimitWriteWarnings;
}

export interface EffectiveLimitDimension {
  dimension: UsageLimitDimension;
  limit: string | number;
  window_kind?: UsageLimitWindowKind;
  window_seconds: number;
  source_policy_id: number;
  source_scope_kind: UsageLimitScopeKind;
  source_allocation: UsageLimitAllocation;
  enforcement_mode: UsageLimitEnforcementMode;
}

export interface EffectiveLimitGroup {
  provider?: string | null;
  model?: string | null;
  source?: string | null;
  tag_match?: string[];
  dimensions: EffectiveLimitDimension[];
}

export interface EffectiveLimitsResult {
  scope_kind: UsageLimitScopeKind;
  scope_id?: number | null;
  organization_id?: number | null;
  groups: EffectiveLimitGroup[];
}
