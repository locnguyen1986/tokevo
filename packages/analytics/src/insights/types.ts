import type { DateWindow, FilterKey } from "../types";

export type InsightsGrain = "hour_weekday" | "member_hour" | "day";

export type InsightsSessionSource = "otel" | "api" | "mixed";

export type InsightsLinkQuality = "request" | "session" | "launch" | "window" | "none";

export interface InsightsAttribution {
  method: InsightsLinkQuality;
  requests: number;
  tokens: number;
  usage_cost_usd: string;
  overlapping: boolean;
}

export interface InsightsSession {
  id: string;
  user_id: number;
  user_name: string;
  user_email: string;
  team_id: number | null;
  team_name?: string;
  api_key_id?: string;
  client: string;
  session_ref: string;
  started_at: string;
  last_seen_at: string;
  live: boolean;
  duration_seconds: number;
  start_type?: string;
  terminal_type?: string;
  entrypoint?: string;
  app_version?: string;
  repository?: string;
  models: string[];
  prompts: number;
  api_requests: number;
  api_errors: number;
  tool_results: number;
  tool_decisions: number;
  lines_added: number;
  lines_removed: number;
  commits: number;
  pull_requests: number;
  reported_input_tokens: number;
  reported_output_tokens: number;
  reported_cache_read_tokens: number;
  reported_cache_creation_tokens: number;
  reported_cost_usd: string;
  active_seconds: number;
  events: number;
  source: InsightsSessionSource;
  link_quality: InsightsLinkQuality;
  launch_id?: string | null;
  metered_requests: number;
  metered_input_tokens: number;
  metered_output_tokens: number;
  metered_cache_read_tokens: number;
  metered_cache_creation_tokens: number;
  metered_cost_usd: string | number;
  attribution: InsightsAttribution;
}

export interface InsightsPage {
  period: { start_date: string; end_date: string };
  sessions: InsightsSession[];
  total: number;
  next_offset: number | null;
  warnings: string[];
}

export interface InsightsMember {
  user_id: number;
  name: string;
  email: string;
}

export interface InsightsSummary extends InsightsSummaryExtras {
  reconciliation?: InsightsReconciliation;
  period: { start_date: string; end_date: string };
  generated_at: string;
  sessions: number;
  live_now: number;
  prompts: number;
  api_requests: number;
  active_seconds: number;
  lines_added: number;
  lines_removed: number;
  commits: number;
  pull_requests: number;
  members_with_telemetry: number;
  members_in_scope: number | null;
  telemetry_coverage: number | null;
  by_client: { client: string; sessions: number }[];
  members_without_telemetry: InsightsMember[];
  warnings: string[];
}

export interface InsightsReconciliation {
  usage_sessions: number;
  usage_without_telemetry: number;
  telemetry_sessions: number;
  telemetry_without_usage: number;
}

export interface InsightsCell {
  weekday?: number;
  hour: number;
  date?: string;
  sessions: number;
  active_minutes: number;
  share: number;
}

export interface InsightsMemberRow extends InsightsMember {
  cells: InsightsCell[];
  total_active_minutes: number;
  sessions: number;
  has_telemetry: boolean;
}

export interface InsightsHeatmap {
  period: { start_date: string; end_date: string };
  grain: InsightsGrain;
  tz_offset_minutes: number;
  cells?: InsightsCell[];
  members?: InsightsMemberRow[];
  max_active_minutes: number;
  total_sessions: number;
  warnings: string[];
}

export interface InsightsTimelineBucket {
  minute: string;
  prompts: number;
  api_requests: number;
  api_errors: number;
  tool_results: number;
  events: number;
}

export interface InsightsTimeline {
  session: InsightsSession;
  buckets: InsightsTimelineBucket[];
  warnings: string[];
}

export interface InsightsListOptions {
  live?: boolean;
  limit?: number;
  offset?: number;
  sort?: "last_seen" | "started" | "prompts" | "duration" | "cost";
}

export interface InsightsQuery {
  window: DateWindow;
  filters: Partial<Record<FilterKey, string | undefined>>;
}

export interface InsightsSource {
  key: string;
  title: string;
  description?: string;
  filterKeys: FilterKey[];
  supportsSessions: boolean;
  summary(query: InsightsQuery, tzOffset: number, signal?: AbortSignal): Promise<InsightsSummary>;
  heatmap(query: InsightsQuery, grain: InsightsGrain, tzOffset: number, signal?: AbortSignal): Promise<InsightsHeatmap>;
  sessions?(query: InsightsQuery, options: InsightsListOptions, signal?: AbortSignal): Promise<InsightsPage>;
  timeline?(id: string, signal?: AbortSignal): Promise<InsightsTimeline>;
  members?(query: InsightsQuery, sort: InsightsMembersSort, tzOffset: number, signal?: AbortSignal): Promise<InsightsMembersPage>;
  series?(query: InsightsQuery, tzOffset: number, signal?: AbortSignal): Promise<InsightsActivitySeries>;
  insights?(query: InsightsQuery, signal?: AbortSignal): Promise<InsightsInsights>;
  sessionSummary?(id: string, signal?: AbortSignal): Promise<InsightsSessionSummary>;
  digest?(query: InsightsQuery, tzOffset: number, regenerate?: boolean, signal?: AbortSignal): Promise<InsightsDigest>;
}

export interface InsightsMemberStats extends InsightsMember {
  team_id: number | null;
  team_name?: string;
  live: boolean;
  last_seen_at: string;
  sessions: number;
  prompts: number;
  api_requests: number;
  api_errors: number;
  active_seconds: number;
  wall_seconds: number;
  lines_added: number;
  lines_removed: number;
  commits: number;
  pull_requests: number;
  reported_cost_usd: string;
  attributed_cost_usd: string;
  attribution_overlapping: boolean;
  models: string[];
  working_on?: string;
  themes?: string[];
  daily_active_seconds: number[];
  previous_active_seconds: number;
}

export interface InsightsMembersPage {
  period: { start_date: string; end_date: string };
  tz_offset_minutes: number;
  members: InsightsMemberStats[];
  sort: InsightsMembersSort;
  warnings: string[];
}

export type InsightsMembersSort = "active" | "cost" | "prompts" | "last_seen" | "errors" | "sessions";

export interface InsightsSeriesPoint {
  date: string;
  active_seconds: number;
  sessions: number;
  prompts: number;
}

export interface InsightsActivitySeries {
  period: { start_date: string; end_date: string };
  previous_period: { start_date: string; end_date: string };
  tz_offset_minutes: number;
  current: InsightsSeriesPoint[];
  previous: InsightsSeriesPoint[];
  warnings: string[];
}

export interface InsightsSummaryTotals {
  sessions: number;
  prompts: number;
  api_requests: number;
  api_errors: number;
  active_seconds: number;
  lines_added: number;
  lines_removed: number;
  commits: number;
  pull_requests: number;
  members_with_telemetry: number;
  reported_cost_usd: string;
  attributed_cost_usd: string;
}

export interface InsightsReportedTokens {
  input: number;
  output: number;
  cache_read: number;
  cache_creation: number;
}

export interface InsightsSummaryExtras {
  api_errors?: number;
  reported_cost_usd?: string;
  attributed_cost_usd?: string;
  reported_tokens?: InsightsReportedTokens;
  previous?: InsightsSummaryTotals | null;
}

export interface InsightsTeamStat {
  team_id: number | null;
  team_name: string;
  path?: string[];
  kind?: string;
  members_with_telemetry: number;
  sessions: number;
  active_seconds: number;
  prompts: number;
  attributed_cost_usd: string;
}

export interface InsightsKeyCount {
  key: string;
  count: number;
}

export interface InsightsBucket {
  label: string;
  sessions: number;
}

export interface InsightsReliability {
  api_errors: number;
  retries_exhausted: number;
  refusals: number;
  compactions: number;
  subagents_completed: number;
  skill_activations: number;
}

export interface InsightsInsights {
  period: { start_date: string; end_date: string };
  reported_tokens: InsightsReportedTokens;
  by_team: InsightsTeamStat[];
  by_model: InsightsKeyCount[];
  by_tool: InsightsKeyCount[];
  reliability: InsightsReliability;
  length_distribution: InsightsBucket[];
  prompts_distribution: InsightsBucket[];
  warnings: string[];
}

export interface InsightsRequestSummary {
  at: string;
  summary: string;
  tools?: Record<string, number>;
  outcome?: string;
}

export interface InsightsSessionSummary {
  session_id: string;
  organization_id: number;
  user_id: number;
  summary: string;
  themes: string[];
  requests: InsightsRequestSummary[];
  prompts_covered: number;
  prompts_pending: number;
  model: string;
  generated_at: string;
  warnings: string[];
}

export interface InsightsTheme {
  label: string;
  sessions: number;
}

export type InsightsDayStatus = "final" | "live" | "unsummarised" | "pending" | "failed";

export interface InsightsDayPerson {
  name: string;
  team?: string;
  sessions: number;
  active_seconds: number;
}

export interface InsightsDayLine {
  date: string;
  headline?: string;
  summary: string;
  bullets?: string[];
  themes?: string[];
  status?: InsightsDayStatus;
  sessions: number;
  summarised_sessions?: number;
  people?: number;
  prompts: number;
  commits: number;
  pull_requests?: number;
  lines_added?: number;
  lines_removed?: number;
  active_seconds?: number;
  top_people?: InsightsDayPerson[];
  teams?: string[];
  model?: string;
  generated_at?: string;
}

export interface InsightsHighlight {
  title: string;
  detail: string;
  who: string[];
  days: string[];
}

export type InsightsDigestScope = "org" | "member" | "team";

export interface InsightsDigest {
  organization_id: number;
  scope_kind: InsightsDigestScope;
  scope_id: number;
  period: { start_date: string; end_date: string };
  tz_offset_minutes?: number;
  headline?: string;
  highlights?: InsightsHighlight[];
  summary: string;
  themes: InsightsTheme[];
  by_day: InsightsDayLine[];
  sessions: number;
  prompts: number;
  summarised_sessions: number;
  model: string;
  generated_at: string;
  fresh: boolean;
  stale?: boolean;
  error?: string;
  warnings: string[];
}

export type InsightsSummaryState = "unavailable" | "disabled" | "pending" | "no_prompts";

export class InsightsSummaryError extends Error {
  readonly state: InsightsSummaryState;
  constructor(state: InsightsSummaryState, message: string) {
    super(message);
    this.state = state;
    this.name = "InsightsSummaryError";
  }
}
