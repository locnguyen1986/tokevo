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
  is_owner?: boolean;
  email?: string;
  name?: string;
  disabled_at?: string | null;
  suspended?: boolean;
  last_login_at?: string;
  teams?: OrganizationMemberTeam[];
  is_self?: boolean;
  sync_state?: "pending" | "rejected";
  joined_at: string;
  created_at: string;
  updated_at: string;
}

interface OrganizationMemberTeam {
  id: number;
  public_id: string;
  name: string;
  path: string;
}

interface ApiKey {
  installation_id?: string;
  client_name?: string;
  default_team_id?: number;
  attributed_team_id?: number;
  id: string;
  name: string;
  key?: string;
  prefix?: string;
  suffix?: string;
  source?: string;
  is_system?: boolean;
  organization_id?: number;
  kind?: "inference" | "management";
  created_at: string;
  expires_at?: string;
  revoked_at?: string;
  disabled_at?: string;
  last_used?: string;
  status?: "active" | "disabled" | "revoked" | "expired";

  billing_subject_id?: string;
  binding_state?: ApiKeyBindingState;
  unbound?: boolean;
  binding_required_after?: string;
  provisioning_state?: string;
  provisioning_intent_id?: string;

  agent_type?: AgentType;
  agent_label?: string;
  agent_id?: string;
  agent_revision?: number;
  agent_assigned_at?: string;
  allowed_ips?: string[];
}

type AgentType = "claude_code" | "codex" | "opencode" | "custom";

interface CreateApiKeyRequest {
  default_team_id?: number;
  name: string;
  organization_id?: number;
  kind?: "inference" | "management";
  agent_type?: AgentType;
  agent_label?: string;
}

interface SetApiKeyAgentRequest {
  agent_type: AgentType | "";
  agent_label?: string;
  expected_revision: number;
}

interface CreateApiKeyResponse extends ApiKey {
  key: string;
}

interface ListApiKeysResponse {
  items: ApiKey[];
  caller_ip?: string;
}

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
