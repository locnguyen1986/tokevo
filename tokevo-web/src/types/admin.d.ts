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
