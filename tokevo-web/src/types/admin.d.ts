// Admin Types for User, Provider, Model, and Tool Management

// User Management Types
interface UserProfile {
  id: string;
  email?: string;
  username?: string;
  first_name?: string;
  last_name?: string;
  name?: string;
  picture?: string;
  object: string;
  role?: string;
  is_admin?: boolean;
  has_internal_access?: boolean;
  enabled?: boolean;
  active?: boolean;
  created_at?: string;
  updated_at?: string;
  last_login_at?: string;
  groups?: Group[];
  roles?: string[];
}

interface Group {
  id: string;
  name: string;
  path?: string;
  feature_flags?: string[];
  created_at?: string;
  updated_at?: string;
}

interface OrganizationMember {
  id: string;
  internal_id: number;
  organization_id: number;
  user_id: number;
  role: "admin" | "billing_admin" | "member";
  // Marks the org's single owner. The roster row still carries role "admin" —
  // ownership lives on the organization (owner_id) and in the RBAC owner
  // grant, so it is reported separately. Ownership is transferred from the
  // platform Organizations page, never by editing this row.
  is_owner?: boolean;
  // Populated by the active-org members endpoint (server-side users join) so
  // the org Members page can show people by name/email.
  email?: string;
  name?: string;
  // Set while the member is disabled in this organization;
  // null otherwise. Disabled rows are listed only for the owner and admins.
  disabled_at?: string | null;
  // Only from the suspended-members listing: auth suspended the account
  // platform-wide (every organization), which an org cannot undo.
  suspended?: boolean;
  // The member's last sign-in, listed only for the owner and admins.
  last_login_at?: string;
  // Only with ?include=teams: the member's non-archived team places.
  teams?: OrganizationMemberTeam[];
  // Marks the caller's own row on the active-org roster. Use it to find "me":
  // the auth-store user id is the identity provider's subject (a Keycloak
  // UUID on real logins), never this numeric user_id.
  is_self?: boolean;
  // Owner/admin roster only: "pending" while the member's latest change has
  // not reached the authorization service, "rejected" when it refused it.
  sync_state?: "pending" | "rejected";
  joined_at: string;
  created_at: string;
  updated_at: string;
}

interface OrganizationMemberTeam {
  id: number;
  public_id: string;
  name: string;
  // Root-first, " / "-separated ("Engineering / Research").
  path: string;
}

// API Key Types
interface ApiKey {
  installation_id?: string;
  client_name?: string;
  default_team_id?: number;
  // The team this key's requests attribute to RIGHT NOW, computed by auth on
  // every read: default_team_id when one was chosen, else the team derived
  // from the owner's live membership for a key minted before the team
  // question existed. Absent when unattributed, and on an auth service that
  // predates the field.
  attributed_team_id?: number;
  id: string;
  name: string;
  key?: string;
  prefix?: string;
  suffix?: string;
  source?: string;
  is_system?: boolean;
  // Immutable organization binding; absent legacy/pending states need explicit handling.
  organization_id?: number;
  // Key class: "inference" keys may call the LLM dialects; "management"
  // keys are control-plane only and are refused (403) on inference routes.
  kind?: "inference" | "management";
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
  // Reversible deactivation instant; absent means enabled. Distinct from
  // revoked_at, which is terminal (a revoked key can never be re-enabled).
  disabled_at?: string;
  last_used?: string;
  status?: "active" | "disabled" | "revoked" | "expired";

  // ── The A2b org binding (contract PB-1…PB-12) ──────────────────────────
  //
  // ABSENT on a deployment whose auth service predates A2b. Absence means "this
  // deployment does not report binding state", never "bound" and never
  // "unbound": assuming the first hides a key that cannot serve traffic, and
  // assuming the second puts a migrate button on every key in a deployment that
  // has no bind endpoint.

  // The canonical billing subject (`org_…`) this key spends against. Immutable
  // once set (PB-2). Empty means unbound.
  billing_subject_id?: string;
  // "bound" | "pending_org" | "legacy_unbound" (PB-12). The last two both mean
  // "no payer" and mean OPPOSITE things — "not yet" vs "never, by grandfather".
  binding_state?: ApiKeyBindingState;
  // True for a key with no payer: free models only, excluded from enrolment,
  // and its other properties cannot be changed until it is bound.
  unbound?: boolean;
  // The announced migration deadline, when one is configured.
  binding_required_after?: string;
  // The personal-org provisioning state this key is waiting on. A key whose
  // state is not ACTIVE cannot serve inference at all — not even free models.
  provisioning_state?: string;
  provisioning_intent_id?: string;

  // ── Manual agent classification ──────────────
  //
  // The owner's statement of which tool calls through this key. It is a
  // label for attribution only: it grants nothing and never changes payer,
  // class or team. `agent_type` is absent when unassigned; `agent_label`
  // accompanies only a custom type; `agent_id` is the stable grouping
  // identity analytics filters on. `agent_revision` is reported
  // unconditionally (0 = never classified) because the edit endpoint
  // requires it back as expected_revision. Absent on an auth service that
  // predates the migration — treat "undefined revision" as unsupported.
  agent_type?: AgentType;
  agent_label?: string;
  agent_id?: string;
  agent_revision?: number;
  agent_assigned_at?: string;
}

type AgentType = "claude_code" | "codex" | "opencode" | "custom";

interface CreateApiKeyRequest {
  default_team_id?: number;
  name: string;
  // Optional: pin the key to a specific org the caller belongs to. When
  // omitted, the backend falls back to the caller's active org. Backend
  // validates membership and 403s if the caller is not a member.
  organization_id?: number;
  // Key class; omitted defaults to "inference".
  kind?: "inference" | "management";
  // Optional manual agent classification. Omitted means Unassigned.
  agent_type?: AgentType;
  agent_label?: string;
}

interface SetApiKeyAgentRequest {
  // Empty string clears the assignment (Unassigned).
  agent_type: AgentType | "";
  agent_label?: string;
  // The agent_revision the client read; a stale value is refused (409
  // agent_revision_stale) so two tabs cannot silently overwrite each other.
  expected_revision: number;
}

interface CreateApiKeyResponse extends ApiKey {
  key: string;
}

interface ListApiKeysResponse {
  items: ApiKey[];
}

// Usage Limit Types
/** "agent": one of the organization's agents; scope_id is the
 * agent's backing principal, as `principal_user_id` on the agent list. */
type UsageLimitScopeKind = "platform" | "organization" | "user" | "team" | "agent";
/** "per_tag": agent budgets only, one allowance per value of `tag_key`. */
type UsageLimitAllocation = "shared" | "per_user" | "per_tag";
type UsageLimitEnforcementMode = "observe" | "block";

interface UsageLimitAmount {
  requests?: number;
  total_tokens?: number;
  cost_usd?: string | number;
}

/** Budget period kinds. Calendar kinds and rolling buckets follow
 * the policy's time_zone; fixed windows and date ranges are absolute. */
type UsageLimitWindowKind =
  | "fixed"
  | "calendar_month"
  | "calendar_week"
  | "calendar_quarter"
  | "calendar_year"
  | "rolling"
  | "date_range";

interface UsageLimitPolicy {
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
  /** IANA zone; UTC for every budget written before that schema change. */
  time_zone?: string;
  /** Catalog public ids; with model_patterns, replaces the legacy model filter. */
  model_ids?: string[];
  /** Prefixes with a trailing "*", e.g. "anthropic/claude-opus-*". */
  model_patterns?: string[];
  /** Percentages at which settlement raises an alert. */
  alert_thresholds?: number[];
  name?: string | null;
  limit_usd?: string | number | null;
  limit_requests?: number | null;
  limit_total_tokens?: number | null;
  provider?: string | null;
  model?: string | null;
  source?: string | null;
  /** Leave requests the organization's own provider keys served out (BYOK). */
  exclude_org_key?: boolean;
  enabled: boolean;
  enforcement_mode: UsageLimitEnforcementMode;
  description?: string | null;
  /** Agent budgets: the request must carry every one of these X-Tokevo-Tag labels. */
  tag_match?: string[];
  /** Agent budgets with allocation per_tag: the key before ":" ("user"). */
  tag_key?: string | null;
  created_at?: string;
  updated_at?: string;
}

interface UsageLimitWindow {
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
  /** USD an administrator added to this window only; absent when none. */
  extra_cost_usd?: string | number;
  status: string;
  created_at?: string;
  updated_at?: string;
}

interface UsageLimitDecision {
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

interface UsageLimitStatus {
  allowed: boolean;
  reservation_group_id?: string;
  decisions: UsageLimitDecision[];
  violations?: UsageLimitDecision[];
  retry_after_seconds?: number;
  reset_at?: string;
}

interface UsageLimitPolicyPayload {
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

// Hierarchy (top-down enforcement) types
type UsageLimitDimension = "usd" | "requests" | "total_tokens";

interface UsageLimitClampViolation {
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

interface UsageLimitWriteWarnings {
  children_exceeding?: UsageLimitClampViolation[];
}

// Policy create/update responses keep the policy fields at the top level and
// add optional hierarchy warnings (e.g. descendants a tightened parent caps).
interface UsageLimitWriteResult extends UsageLimitPolicy {
  warnings?: UsageLimitWriteWarnings;
}

interface EffectiveLimitDimension {
  dimension: UsageLimitDimension;
  limit: string | number;
  window_kind?: UsageLimitWindowKind;
  window_seconds: number;
  source_policy_id: number;
  source_scope_kind: UsageLimitScopeKind;
  source_allocation: UsageLimitAllocation;
  enforcement_mode: UsageLimitEnforcementMode;
}

interface EffectiveLimitGroup {
  provider?: string | null;
  model?: string | null;
  source?: string | null;
  /** Agent budgets: the request tags this group's limits require. */
  tag_match?: string[];
  dimensions: EffectiveLimitDimension[];
}

interface EffectiveLimitsResult {
  scope_kind: UsageLimitScopeKind;
  scope_id?: number | null;
  organization_id?: number | null;
  groups: EffectiveLimitGroup[];
}

// ============================================================================
// Usage API v2
// ============================================================================

// One generation (request-grade usage row) from /v1/usage/me/requests or
// /v1/generation. Optional fields are NULL for history that predates the
// request-grade columns, and for paths that cannot measure them.
interface GenerationRow {
  id: number;
  request_id?: string | null;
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
  usage_reported?: boolean;
  finish_reason?: string;
  duration_ms?: number;
  time_to_first_token_ms?: number;
  api_key_id?: string;
  organization_id?: number;
  created_at: string;
  // The billing settlement state of this generation — `settled`, `reserved`,
  // `released`, `unbilled`, … Absent on history that predates billing and on
  // deployments where billing is not enforced. The Spend tab renders it as a
  // state, never as a truthy check.
  billing_status?: string;
}

interface GenerationPage {
  data: GenerationRow[];
  next_cursor?: string;
}

interface RequestsQuery {
  startDate?: string;
  endDate?: string;
  model?: string;
  provider?: string;
  status?: "success" | "error";
  apiKeyId?: string;
  limit?: number;
  cursor?: string;
}

// Per-key aggregate from /v1/usage/me/keys. api_key_id null groups
// unattributed traffic (session requests, pre-attribution history).
interface KeyUsageSummary {
  api_key_id: string | null;
  total_prompt_tokens: number;
  total_completion_tokens: number;
  total_tokens: number;
  request_count: number;
  error_count: number;
  estimated_cost_usd: string | number;
  last_used_at: string;
}
