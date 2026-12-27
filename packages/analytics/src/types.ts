export type Granularity = "5min" | "hour" | "day";
export type RangePreset = "today" | "week" | "24h" | "7d" | "30d" | "90d" | "custom";
export type Metric = "requests" | "tokens" | "cost";
export type BreakdownDimension =
  | "model"
  | "provider"
  | "api_key"
  | "user"
  | "team"
  | "organization"
  | "workload_class"
  | "agent"
  | "tag";
export type BreakdownSort = "tokens" | "cost" | "requests";
export type OutcomeFilter = "all" | "success" | "error";
export type WorkspaceTab = "overview" | "costs" | "breakdown" | "reliability" | "requests" | "value" | "tools" | "routing" | "leaderboard" | "tokenomics" | "policies";

export interface AnalyticsFilters {
  model?: string;
  provider?: string;
  apiKeyId?: string;
  userId?: string;
  teamId?: string;
  organizationId?: string;
  agentId?: string;
  client?: string;
  tag?: string;
}
export type FilterKey = keyof AnalyticsFilters;

export interface DateWindow {
  start: string;
  end: string;
}

export interface AnalyticsQuery {
  window: DateWindow;
  filters: AnalyticsFilters;
}

export interface Period {
  start_date: string;
  end_date: string;
}

export interface Totals {
  request_count: number;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  estimated_cost_usd: string | number;
  active_users: number;
  active_agents?: number;
  active_keys: number;
  active_models: number;
}

export interface Summary {
  period: Period;
  previous_period: Period;
  current: Totals;
  previous: Totals;
}

export interface SeriesPoint {
  bucket_time: string;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  estimated_cost_usd: string | number;
}

export interface GroupedSeriesPoint extends SeriesPoint {
  key: string;
}

export interface Series {
  granularity: Granularity;
  group_by?: BreakdownDimension;
  points: SeriesPoint[];
  groups?: GroupedSeriesPoint[];
}

export interface BreakdownRow {
  key: string;
  label: string;
  request_count: number;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  estimated_cost_usd: string | number;
  last_active_at: string;
  principal_kind?: PrincipalKind;
}

export type PrincipalKind = "agent";

export interface BreakdownPage {
  dimension: BreakdownDimension;
  rows: BreakdownRow[];
  total: number;
  limit: number;
  offset: number;
}

export interface ErrorClassCount {
  error_class: string;
  count: number;
}

export interface Reliability {
  request_count: number;
  error_count: number;
  error_rate: number;
  stream_count: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  avg_duration_ms: number | null;
  p50_duration_ms: number | null;
  p95_duration_ms: number | null;
  p99_duration_ms: number | null;
  avg_ttft_ms: number | null;
  p95_ttft_ms: number | null;
  errors: ErrorClassCount[];
}

export interface ReliabilityPoint {
  bucket_time: string;
  request_count: number;
  error_count: number;
  avg_duration_ms: number | null;
  p95_duration_ms: number | null;
  avg_ttft_ms: number | null;
}

export interface ReliabilitySeries {
  granularity: Granularity;
  points: ReliabilityPoint[];
}

export interface Generation {
  id: number;
  request_id?: string | null;
  execution_id?: string | null;
  billing_status?: string;
  model: string;
  provider: string;
  routing_target?: string;
  prompt_tokens: number;
  completion_tokens: number;
  cache_read_tokens: number;
  cache_creation_tokens: number;
  total_tokens: number;
  estimated_cost_usd: string | number;
  stream: boolean;
  source: string;
  status?: number;
  upstream_status?: number;
  error_class?: string;
  usage_reported?: boolean | null;
  finish_reason?: string;
  duration_ms?: number;
  time_to_first_token_ms?: number;
  api_key_id?: string;
  organization_id?: number;
  agent_type?: string;
  agent_id?: string;
  agent_revision?: number;
  tags?: string[];
  model_route?: ModelRouteSummary;
  fusion?: FusionSummary;
  created_at: string;
}

export interface FusionSummary {
  id: string;
  model: string;
  part: "panel" | "judge" | string;
  of: number;
}

export interface ModelRouteSummary {
  requested: string;
  tier: string;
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
    | "rule"
    | string;
  confidence?: number;
  cached?: boolean;
  baseline_model?: string;
  baseline_cost_usd?: string;
  task?: string;
  picked_by?: "strength" | "native_api" | string;
  correction?: boolean;
  previous_model?: string;
  previous_tier?: string;
  sticky?: boolean;
  tool_failures?: number;
  escalation_held?: "max_turns" | "max_spend_share" | "spend_unknown" | string;
  fallback_from?: string[];
  rule?: string;
  rule_mode?: "canary" | "on" | string;
  rule_trials?: { rule: string; outcome: string; model?: string; cost_usd?: string }[];
}

export interface GenerationPage {
  data: Generation[];
  next_cursor?: string;
}

export interface BreakdownOptions {
  sort?: BreakdownSort;
  limit?: number;
  offset?: number;
}

export interface RequestsOptions {
  status?: Exclude<OutcomeFilter, "all">;
  limit?: number;
  cursor?: string;
  route?: RouteFilter;
}

export interface RouteFilter {
  routed?: boolean;
  tier?: string;
  reason?: string;
}

export interface CostToServeRow {
  model: string;
  provider: string;
  request_count: number;
  priced_requests: number;
  estimated_cost_usd: string | number;
  provider_cost_usd: string | number;
  margin_usd: string | number;
  margin_pct: number | null;
}

export interface CostToServe {
  usage_estimate_usd?: string;
  committed_charge_usd?: string;
  not_billed_usd?: string;
  unknown_basis_usd?: string;
  provider_estimate_usd?: string;

  request_count: number;
  priced_requests: number;
  coverage: number;
  estimated_cost_usd: string | number;
  priced_estimated_cost_usd: string | number;
  provider_cost_usd: string | number;
  margin_usd: string | number;
  margin_pct: number | null;
  by_model: CostToServeRow[];
  model_count?: number;
  remainder?: CostToServeRow;
}

export interface AnalyticsSource {
  key: string;
  title: string;
  description?: string;
  dimensions: BreakdownDimension[];
  filterKeys: FilterKey[];
  supportsRequests: boolean;
  supportsValue: boolean;
  valueDocsHref?: string;
  summary(query: AnalyticsQuery, signal?: AbortSignal): Promise<Summary>;
  series(
    query: AnalyticsQuery,
    granularity: Granularity,
    groupBy?: BreakdownDimension,
    top?: number,
    signal?: AbortSignal,
  ): Promise<Series>;
  breakdown(
    query: AnalyticsQuery,
    by: BreakdownDimension,
    options?: BreakdownOptions,
    signal?: AbortSignal,
  ): Promise<BreakdownPage>;
  reliability(query: AnalyticsQuery, signal?: AbortSignal): Promise<Reliability>;
  value?(query: AnalyticsQuery, signal?: AbortSignal): Promise<ValueReport>;
  verifyOutcome?(outcome: ValueOutcome, status: "accepted" | "rejected" | "reverted"): Promise<void>;
  waste?(query: AnalyticsQuery, signal?: AbortSignal): Promise<Waste>;
  forecast?(query: AnalyticsQuery, signal?: AbortSignal): Promise<SpendForecast>;
  cache?(query: AnalyticsQuery, signal?: AbortSignal): Promise<CacheReport>;
  tools?(query: AnalyticsQuery, signal?: AbortSignal): Promise<ToolReport>;
  routing?(query: AnalyticsQuery, granularity?: RoutingGranularity, signal?: AbortSignal): Promise<RoutingReport>;
  costToServe?(query: AnalyticsQuery, signal?: AbortSignal): Promise<CostToServe>;
  exportFocus?(query: AnalyticsQuery, format: "csv" | "json", signal?: AbortSignal): Promise<Blob>;
  reliabilitySeries(
    query: AnalyticsQuery,
    granularity: Granularity,
    signal?: AbortSignal,
  ): Promise<ReliabilitySeries>;
  requests?(
    query: AnalyticsQuery,
    options?: RequestsOptions,
    signal?: AbortSignal,
  ): Promise<GenerationPage>;
  labelFor?(dimension: BreakdownDimension, key: string): string | undefined;
}

export type WasteReason = "failed" | "cancelled" | "repeated" | "cut_short";

export interface WasteRow {
  key: string;
  requests: number;
  cost_usd: string | number;
}

export interface WasteSession {
  client_session_id: string;
  client_name: string;
  user_id: string;
  waste_requests: number;
  main_reason: string;
  waste_usd: string | number;
  spend_usd: string | number;
  last_at: string;
}

export interface Waste {
  period: Period;
  spend_usd: string | number;
  requests: number;
  waste_usd: string | number;
  waste_requests: number;
  share: number | null;
  reasons: WasteRow[];
  by_model: WasteRow[];
  by_client: WasteRow[];
  sessions_available: boolean;
  sessions: WasteSession[];
}

export interface SpendForecast {
  month: string;
  spent_usd: string | number;
  forecast_usd: string | number | null;
  low_usd: string | number | null;
  high_usd: string | number | null;
  basis_days: number;
  unusual_days: { day: string; cost_usd: string | number; usual_usd: string | number }[];
}

export interface CacheFigures {
  requests: number;
  input_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  hit_rate: number | null;
  spend_usd: string | number;
  priced_spend_usd: string | number;
  saved_on_reads_usd: string | number;
  extra_on_writes_usd: string | number;
  net_savings_usd: string | number;
}

export interface CacheRow extends CacheFigures {
  key: string;
  note: string;
}

export interface CacheReport extends CacheFigures {
  period: Period;
  by_model: CacheRow[];
  by_client: CacheRow[];
}

export interface AnalyticsViewState {
  range: RangePreset;
  start?: string;
  end?: string;
  granularity?: Granularity;
  metric: Metric;
  groupBy?: BreakdownDimension;
  tab: WorkspaceTab;
  by?: BreakdownDimension;
  sort: BreakdownSort;
  outcome: OutcomeFilter;
  filters: AnalyticsFilters;
  route?: RouteFilter;
}

export interface ValueOutcome {
  id: number;
  organization_id: number;
  team_id?: number;
  user_id?: number;
  api_key_id?: string;
  kind: string;
  source: string;
  external_id?: string;
  repo?: string;
  ref?: string;
  title?: string;
  url?: string;
  workload_class?: string;
  metrics: Record<string, number>;
  execution_ids?: string[];
  window_start?: string;
  window_end?: string;
  attribution: "none" | "executions" | "window";
  attributed_cost_usd: string | number;
  attributed_tokens: number;
  attributed_requests: number;
  revision: number;
  acceptance_status: AcceptanceStatus;
  occurred_at: string;
  created_at: string;
}

export type AcceptanceStatus = "accepted" | "reported" | "pending" | "rejected" | "reverted";

export interface ValueResults {
  accepted: number;
  reported: number;
  pending: number;
  rejected: number;
  reverted: number;
  cost_usd: string | number;
  failed_cost_usd: string | number;
  cost_per_result: string | number | null;
  cost_per_accepted: string | number | null;
}

export interface ValueTeamRow {
  team_id: number | null;
  name: string;
  results: ValueResults;
}

export interface ValueGroupRow {
  key: string;
  count: number;
  attributed_cost_usd: string | number;
  attributed_tokens: number;
  lines_changed: number;
  cost_per_outcome: string | number | null;
  cost_per_kloc: string | number | null;
  results: ValueResults;
}

export interface ValueTotals {
  count: number;
  attributed: number;
  attributed_cost_usd: string | number;
  attributed_tokens: number;
  attributed_requests: number;
  attributed_share: string | number | null;
  spend_per_outcome: string | number | null;
  lines_changed: number;
  spend_per_kloc: string | number | null;
  results: ValueResults;
  failed_runs: number;
}

export interface ValueReport {
  period: Period;
  previous_period: Period;
  spend: Summary["current"];
  previous_spend: Summary["current"];
  outcomes: ValueTotals;
  previous_outcomes: ValueTotals;
  by_kind: ValueGroupRow[];
  by_workload_class: ValueGroupRow[];
  by_team: ValueTeamRow[];
  metrics: Record<string, number>;
  recent: ValueOutcome[];
}

export interface ToolRow {
  client: string;
  requests: number;
  active_owners: number;
  active_keys: number;
  tokens: number;
  usage_cost_usd: string;
  settled_usage_cost_usd: string;
  known_status: number;
  failed: number;
  throttled: number;
  known_usage: number;
  mean_latency_ms: number | null;
  p95_latency_ms: number | null;
  request_share: number | null;
  owner_adoption: number | null;
  token_share: number | null;
  cost_share: number | null;
  error_rate: number | null;
  requests_per_minute: number;
  cost_per_request: string | null;
}
export interface ToolActivity {
  client: string;
  logs: number;
  metric_samples: number;
  spans: number;
  reported_tool_executions: number;
  failed_tool_executions: number;
}
export interface ToolReport {
  period: Period;
  totals: ToolRow;
  tools: ToolRow[];
  activity: ToolActivity[];
  attribution_coverage: number | null;
  telemetry_available: boolean;
  warnings: string[];
}

export type RoutingGranularity = "hour" | "day";

export interface RoutingMetrics {
  requests: number;
  tokens: number;
  spend_usd: string | number;
  baseline_requests: number;
  baseline_spend_usd: string | number;
  baseline_cost_usd: string | number;
  errors: number;
  truncated: number;
  cached: number;
  escalated: number;
  fallbacks: number;
  task_applied: number;
  p50_latency_ms: number | null;
  p95_latency_ms: number | null;
  p50_ttft_ms: number | null;
  avg_confidence: number | null;
  share: number | null;
  cost_per_request: string | number | null;
  savings_usd: string | number;
  savings_pct: number | null;
  error_rate: number | null;
  truncation_rate: number | null;
}

export interface RoutingClassifier {
  calls: number;
  input_tokens: number;
  p50_ms: number | null;
  p95_ms: number | null;
  cost_usd: string | number | null;
  fallback_rate: number | null;
  cached_share: number | null;
  escalated_share: number | null;
}

export interface RoutingTotals extends RoutingMetrics {
  all_requests: number;
  routed_share: number | null;
  classifier: RoutingClassifier;
  sessions: RoutingSessions;
  tool_failures?: RoutingToolFailures;
}

export interface RoutingToolFailures {
  escalated: number;
  escalated_spend_usd: string | number;
  spend_share: number | null;
  held: number;
}

export interface RoutingSessions {
  follow_ups: number;
  corrections: number;
  correction_rate: number | null;
  remembered: number;
  escalated: number;
  sticky: number;
  sticky_share: number | null;
}

export interface RoutingCorrectionRow {
  tier?: string;
  rank?: number;
  model?: string;
  follow_ups: number;
  corrections: number;
  correction_rate: number | null;
}

export interface RoutingCorrectionEvent {
  at: string;
  request_id?: string;
  previous_model?: string;
  previous_tier?: string;
  model: string;
  tier: string;
  task?: string;
  probability?: number;
  escalated: boolean;
}

export interface RoutingTierRow extends RoutingMetrics {
  tier: string;
  rank: number;
}

export interface RoutingModelRow extends RoutingMetrics {
  model: string;
}

export interface RoutingTaskRow extends RoutingMetrics {
  task: string;
}

export interface RoutingTaskModelRow extends RoutingMetrics {
  task: string;
  model: string;
}

export interface RoutingCount {
  key: string;
  requests: number;
  share: number | null;
}

export interface RoutingConfidenceBucket {
  lower: number;
  requests: number;
}

export interface RoutingRejection {
  model: string;
  tier: string;
  reason: string;
  requests: number;
}

export interface RoutingRuleRow {
  rule: string;
  outcome: "on" | "canary" | "shadow" | "control" | string;
  requests: number;
  spend_usd: string;
  errors: number;
  priced_requests: number;
  priced_spend_usd: string;
  rule_cost_usd: string;
  cost_per_request: string | null;
  error_rate: number | null;
}

export interface RoutingPolicyVersion {
  scope: string;
  version: number;
  first_seen: string;
  last_seen: string;
  requests: number;
}

export interface RoutingSeriesPoint {
  bucket: string;
  tier: string;
  requests: number;
  spend_usd: string | number;
  baseline_cost_usd: string | number;
  baseline_spend_usd: string | number;
}

export interface RoutingReport {
  period: Period;
  granularity: RoutingGranularity;
  totals: RoutingTotals;
  series: RoutingSeriesPoint[];
  by_tier: RoutingTierRow[];
  by_model: RoutingModelRow[];
  model_remainder?: RoutingModelRow;
  reasons: RoutingCount[];
  confidence: RoutingConfidenceBucket[];
  rejections: RoutingRejection[];
  classifiers: { classifier: string; calls: number; input_tokens: number }[];
  policies: RoutingPolicyVersion[];
  by_rule?: RoutingRuleRow[];
  by_task: RoutingTaskRow[];
  task_models: RoutingTaskModelRow[];
  picked_by: RoutingCount[];
  by_previous_tier: RoutingCorrectionRow[];
  by_previous_model: RoutingCorrectionRow[];
  recent_corrections: RoutingCorrectionEvent[] | null;
}
