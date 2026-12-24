import { fetchJsonWithAuth, fetchJsonWithAuthShared, fetchWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

function buildQueryString(params: Record<string, unknown>): string {
  const query = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== null && value !== "") {
      query.append(key, String(value));
    }
  });
  const queryString = query.toString();
  return queryString ? `?${queryString}` : "";
}

export const userManagementService = {
  getMe: async (): Promise<UserProfile> => {
    return fetchJsonWithAuthShared<UserProfile>(`${TOKEVO_API_BASE_URL}auth/me`);
  },
};

export const apiKeyService = {
  listApiKeys: async (
    includeSystem = false,
    options: { ids?: string[] } = {},
  ): Promise<ListApiKeysResponse> => {
    const params = new URLSearchParams();
    if (includeSystem) params.set("include_system", "true");
    if (options.ids?.length) params.set("ids", options.ids.join(","));
    const query = params.toString();
    return fetchJsonWithAuth<ListApiKeysResponse>(
      `${TOKEVO_API_BASE_URL}auth/api-keys${query ? `?${query}` : ""}`,
    );
  },

  createApiKey: async (
    data: CreateApiKeyRequest,
  ): Promise<CreateApiKeyResponse> => {
    return fetchJsonWithAuth<CreateApiKeyResponse>(
      `${TOKEVO_API_BASE_URL}auth/api-keys`,
      {
        method: "POST",
        body: JSON.stringify(data),
      },
    );
  },

  bindApiKey: async (
    keyId: string,
    organizationId?: number,
  ): Promise<ApiKey> => {
    return fetchJsonWithAuth<ApiKey>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${encodeURIComponent(keyId)}/bind`,
      {
        method: "POST",
        body: JSON.stringify(
          organizationId ? { organization_id: organizationId } : {},
        ),
      },
    );
  },

  deleteApiKey: async (keyId: string): Promise<void> => {
    const response = await fetchWithAuth(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${keyId}`,
      { method: "DELETE" },
    );
    if (!response.ok) {
      const errorJson = await response.json().catch(() => ({}));
      throw new Error(
        (errorJson as { message?: string }).message || "Failed to revoke API key",
      );
    }
  },

  permanentDeleteApiKey: async (keyId: string): Promise<void> => {
    const response = await fetchWithAuth(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${keyId}?permanent=true`,
      { method: "DELETE" },
    );
    if (!response.ok) {
      const errorJson = await response.json().catch(() => ({}));
      throw new Error(
        (errorJson as { message?: string }).message ||
          "Failed to delete API key",
      );
    }
  },

  setAllowedIps: async (keyId: string, allowed: string[]): Promise<ApiKey> =>
    fetchJsonWithAuth<ApiKey>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${encodeURIComponent(keyId)}`,
      { method: "PATCH", body: JSON.stringify({ allowed_ips: allowed }) },
    ),

  setAgent: async (
    keyId: string,
    request: SetApiKeyAgentRequest,
  ): Promise<ApiKey> =>
    fetchJsonWithAuth<ApiKey>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${encodeURIComponent(keyId)}/agent`,
      { method: "PUT", body: JSON.stringify(request) },
    ),

  listAgentAssignments: async (
    scope: "me" | "org",
    options: { includeInactive?: boolean } = {},
  ): Promise<AgentAssignments> =>
    fetchJsonWithAuth<AgentAssignments>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/agents?scope=${scope}${options.includeInactive ? "&include_inactive=true" : ""}`,
    ),
};

export interface AgentAssignmentKey {
  id: string;
  name: string;
  kind: "inference" | "management";
  is_system: boolean;
  status: string;
  own: boolean;
  owner_user_id?: number;
  owner_email?: string;
  owner_name?: string;
  default_team_id?: number;
  agent_revision: number;
}

export interface AgentAssignmentGroup {
  agent_id: string;
  agent_type: AgentType | "";
  label: string;
  linked_keys: number;
  expired_keys: number;
  disabled_keys: number;
  revoked_keys: number;
  linked_owners: number;
  keys: AgentAssignmentKey[];
  keys_omitted: number;
  inactive_keys_omitted: number;
}

export interface AgentHistoricalIdentity {
  agent_id: string;
  agent_type: AgentType | "";
  label: string;
  last_assigned_at: string;
}

export interface AgentAssignments {
  scope: "me" | "org";
  organization_id: number;
  can_view_identities: boolean;
  agents: AgentAssignmentGroup[];
  unassigned: AgentAssignmentGroup;
  historical: AgentHistoricalIdentity[];
  catalog: string[];
}

export const usageService = {

  listMyRequests: async (query: RequestsQuery): Promise<GenerationPage> => {
    const params = new URLSearchParams();
    if (query.startDate) params.set("start_date", query.startDate);
    if (query.endDate) params.set("end_date", query.endDate);
    if (query.model) params.set("model", query.model);
    if (query.provider) params.set("provider", query.provider);
    if (query.status) params.set("status", query.status);
    if (query.apiKeyId) params.set("api_key_id", query.apiKeyId);
    if (query.limit) params.set("limit", String(query.limit));
    if (query.cursor) params.set("cursor", query.cursor);
    return fetchJsonWithAuth<GenerationPage>(
      `${TOKEVO_API_BASE_URL}v1/usage/me/requests?${params.toString()}`,
    );
  },

  getMyKeyUsage: async (
    startDate: string,
    endDate: string,
  ): Promise<KeyUsageSummary[]> => {
    return fetchJsonWithAuth<KeyUsageSummary[]>(
      `${TOKEVO_API_BASE_URL}v1/usage/me/keys?start_date=${startDate}&end_date=${endDate}`,
    );
  },
};

export const usageLimitService = {

  getCurrentStatus: async (params?: {
    budget_team_id?: number;
    provider?: string;
    model?: string;
    source?: string;
  }): Promise<UsageLimitStatus> => {
    const query = params ? buildQueryString(params) : "";
    return fetchJsonWithAuth<UsageLimitStatus>(
      `${TOKEVO_API_BASE_URL}v1/usage/limits/current${query}`,
    );
  },
};

const ADMIN_ACTIVE_ORG = `${TOKEVO_API_BASE_URL}v1/admin/active-org`;

export interface OrgInvite {
  id: string;
  email: string;
  status: string;
  role: "admin" | "billing_admin" | "member";
  expires_at?: string;
  used_at?: string;
  created_at: string;
  team_ids?: number[];
  delivery_status?: "not_configured" | "pending" | "delivered" | "failed";
  delivery_attempts?: number;
  delivery_error?: string;
  delivered_at?: string;
  acceptance_completed_at?: string;
  invite_token?: string;
  accept_url?: string;
}

export interface OrgTeam {
  id: string;
  internal_id: number;
  organization_id: number;
  name: string;
  slug: string;
  description: string;
  owner_id: number | null;
  member_count: number;
  archived: boolean;
  created_at: string;
  parent_id: number | null;
  kind_id: number;
  kind: OrgTeamKind | null;
  depth: number;
  path_ids: number[];
  path_names: string[];
  path_slug: string;
  children_count: number;
  descendant_member_count: number;
  children?: OrgTeam[];
}

export interface OrgTeamKind {
  id: number;
  organization_id: number | null;
  key: string;
  label: string;
  description: string;
  sort_order: number;
  system: boolean;
  archived: boolean;
}

export interface OrgTeamDeleteImpact {
  team_id: number;
  name: string;
  children: { internal_id: number; name: string; slug: string; archived?: boolean }[];
  direct_members: number;
  descendant_members: number;
  attributed_keys_unknown: boolean;
  blocked: boolean;
}

export interface OrgTeamMember {
  id: string;
  team_id: number;
  user_id: number;
  email: string;
  name: string;
  role: "owner" | "admin" | "member";
  joined_at: string;
}

export const organizationTeamsService = {
  list: async (opts: { includeArchived?: boolean } = {}): Promise<{ data: OrgTeam[] }> =>
    fetchJsonWithAuth<{ data: OrgTeam[] }>(`${ADMIN_ACTIVE_ORG}/teams${opts.includeArchived ? "?include_archived=true" : ""}`),

  create: async (
    name: string,
    description = "",
    structure: { parent_id?: number | null; kind_id?: number; owner_user_id?: number } = {},
  ): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(`${ADMIN_ACTIVE_ORG}/teams`, {
      method: "POST",
      body: JSON.stringify({
        name,
        description,
        ...(structure.parent_id ? { parent_id: structure.parent_id } : {}),
        ...(structure.kind_id ? { kind_id: structure.kind_id } : {}),
        ...(structure.owner_user_id ? { owner_user_id: structure.owner_user_id } : {}),
      }),
    }),

  move: async (teamId: number, parentId: number | null): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}/move`, {
      method: "POST",
      body: JSON.stringify({ parent_id: parentId }),
    }),

  archive: async (teamId: number): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}/archive`, { method: "POST" }),

  unarchive: async (teamId: number): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}/unarchive`, { method: "POST" }),

  deleteImpact: async (teamId: number): Promise<OrgTeamDeleteImpact> =>
    fetchJsonWithAuth<OrgTeamDeleteImpact>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}/delete-impact`),

  listKinds: async (): Promise<{ data: OrgTeamKind[] }> =>
    fetchJsonWithAuth<{ data: OrgTeamKind[] }>(`${ADMIN_ACTIVE_ORG}/team-kinds`),

  createKind: async (kind: { key: string; label: string; description?: string; sort_order?: number }): Promise<OrgTeamKind> =>
    fetchJsonWithAuth<OrgTeamKind>(`${ADMIN_ACTIVE_ORG}/team-kinds`, { method: "POST", body: JSON.stringify(kind) }),

  archiveKind: async (kindId: number): Promise<void> => {
    await fetchJsonWithAuth<void>(`${ADMIN_ACTIVE_ORG}/team-kinds/${kindId}`, { method: "DELETE" });
  },

  update: async (
    teamId: number,
    patch: { name?: string; description?: string; kind_id?: number },
  ): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}`, {
      method: "PATCH",
      body: JSON.stringify(patch),
    }),

  remove: async (teamId: number): Promise<void> => {
    await fetchJsonWithAuth<void>(`${ADMIN_ACTIVE_ORG}/teams/${teamId}`, {
      method: "DELETE",
    });
  },

  listMembers: async (teamId: number, opts: { includeDescendants?: boolean } = {}): Promise<{ data: OrgTeamMember[] }> =>
    fetchJsonWithAuth<{ data: OrgTeamMember[] }>(
      `${ADMIN_ACTIVE_ORG}/teams/${teamId}/members${opts.includeDescendants ? "?include_descendants=true" : ""}`,
    ),

  upsertMember: async (
    teamId: number,
    userId: number,
    role: "admin" | "member",
  ): Promise<OrgTeamMember> =>
    fetchJsonWithAuth<OrgTeamMember>(
      `${ADMIN_ACTIVE_ORG}/teams/${teamId}/members/${userId}`,
      { method: "PUT", body: JSON.stringify({ role }) },
    ),

  removeMember: async (teamId: number, userId: number): Promise<void> => {
    await fetchJsonWithAuth<void>(
      `${ADMIN_ACTIVE_ORG}/teams/${teamId}/members/${userId}`,
      { method: "DELETE" },
    );
  },

  transferOwnership: async (teamId: number, userId: number): Promise<OrgTeam> =>
    fetchJsonWithAuth<OrgTeam>(
      `${ADMIN_ACTIVE_ORG}/teams/${teamId}/transfer-ownership`,
      { method: "POST", body: JSON.stringify({ user_id: userId }) },
    ),
};

export interface MemberWriteResult {
  pending: boolean;
  member?: OrganizationMember;
}

function memberWriteResult(body: unknown): MemberWriteResult {
  if (body && typeof body === "object" && (body as { state?: unknown }).state === "pending") {
    return { pending: true, member: (body as { member?: OrganizationMember }).member };
  }
  return { pending: false, member: (body ?? undefined) as OrganizationMember | undefined };
}

export const organizationActiveService = {
  listMembers: async (opts: { includeTeams?: boolean } = {}): Promise<{ data: OrganizationMember[] }> =>
    fetchJsonWithAuth<{ data: OrganizationMember[] }>(
      `${ADMIN_ACTIVE_ORG}/members${opts.includeTeams ? "?include=teams" : ""}`,
    ),

  listSuspendedMembers: async (): Promise<{ data: OrganizationMember[] }> =>
    fetchJsonWithAuth<{ data: OrganizationMember[] }>(`${ADMIN_ACTIVE_ORG}/members/suspended`),

  disableMember: async (userId: string | number): Promise<MemberWriteResult> =>
    memberWriteResult(await fetchJsonWithAuth<unknown>(
      `${ADMIN_ACTIVE_ORG}/members/${encodeURIComponent(String(userId))}/disable`,
      { method: "POST" },
    )),

  enableMember: async (userId: string | number): Promise<MemberWriteResult> =>
    memberWriteResult(await fetchJsonWithAuth<unknown>(
      `${ADMIN_ACTIVE_ORG}/members/${encodeURIComponent(String(userId))}/enable`,
      { method: "POST" },
    )),

  upsertMember: async (
    userId: string | number,
    role: "admin" | "billing_admin" | "member",
  ): Promise<MemberWriteResult> =>
    memberWriteResult(await fetchJsonWithAuth<unknown>(
      `${ADMIN_ACTIVE_ORG}/members/${encodeURIComponent(String(userId))}`,
      { method: "PUT", body: JSON.stringify({ role }) },
    )),

  removeMember: async (userId: string | number): Promise<MemberWriteResult> =>
    memberWriteResult(await fetchJsonWithAuth<unknown>(
      `${ADMIN_ACTIVE_ORG}/members/${encodeURIComponent(String(userId))}`,
      { method: "DELETE" },
    )),

  listInvites: async (): Promise<{ data: OrgInvite[] }> =>
    fetchJsonWithAuth<{ data: OrgInvite[] }>(`${ADMIN_ACTIVE_ORG}/invites`),

  createInvite: async (
    email: string,
    role: "admin" | "billing_admin" | "member",
    teamIds: number[] = [],
  ): Promise<OrgInvite> => {
    const resp = await fetchJsonWithAuth<{ data: OrgInvite }>(
      `${ADMIN_ACTIVE_ORG}/invites`,
      { method: "POST", body: JSON.stringify({ email, role, team_ids: teamIds }) },
    );
    return resp.data;
  },

  updateInviteTeams: async (id: string, teamIds: number[]): Promise<OrgInvite> => {
    const response = await fetchJsonWithAuth<{data: OrgInvite}>(`${ADMIN_ACTIVE_ORG}/invites/${encodeURIComponent(id)}/teams`, {
      method: "PATCH", body: JSON.stringify({team_ids: teamIds}),
    });
    return response.data;
  },
  deliverInvite: async (id: string): Promise<OrgInvite> => {
    const response = await fetchJsonWithAuth<{data: OrgInvite}>(`${ADMIN_ACTIVE_ORG}/invites/${encodeURIComponent(id)}/deliver`, { method: "POST" });
    return response.data;
  },

  revokeInvite: async (id: string): Promise<void> => {
    await fetchJsonWithAuth<void>(
      `${ADMIN_ACTIVE_ORG}/invites/${encodeURIComponent(id)}`,
      { method: "DELETE" },
    );
  },

  getSettings: async (): Promise<{
    allowed_email_domains: string[];
  }> =>
    fetchJsonWithAuth<{
      allowed_email_domains: string[];
    }>(`${ADMIN_ACTIVE_ORG}/settings`),

  backfillMembers: async (): Promise<{ created: number }> =>
    fetchJsonWithAuth<{ created: number }>(`${ADMIN_ACTIVE_ORG}/backfill`, {
      method: "POST",
    }),

  listDomains: async (): Promise<OrganizationDomain[]> => {
    const response = await fetchJsonWithAuth<{ domains: OrganizationDomain[] }>(`${ADMIN_ACTIVE_ORG}/domains`);
    return response.domains ?? [];
  },

  addDomain: async (domain: string): Promise<OrganizationDomain> =>
    fetchJsonWithAuth<OrganizationDomain>(`${ADMIN_ACTIVE_ORG}/domains`, {
      method: "POST",
      body: JSON.stringify({ domain }),
    }),

  verifyDomain: async (id: string): Promise<OrganizationDomain> =>
    fetchJsonWithAuth<OrganizationDomain>(`${ADMIN_ACTIVE_ORG}/domains/${encodeURIComponent(id)}/verify`, {
      method: "POST",
    }),

  setDomainAutoJoin: async (id: string, autoJoin: boolean): Promise<OrganizationDomain> =>
    fetchJsonWithAuth<OrganizationDomain>(`${ADMIN_ACTIVE_ORG}/domains/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify({ auto_join: autoJoin }),
    }),

  removeDomain: async (id: string): Promise<void> => {
    await fetchJsonWithAuth<void>(`${ADMIN_ACTIVE_ORG}/domains/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
  },

  getSSO: async (): Promise<SSOState> => fetchJsonWithAuth<SSOState>(`${ADMIN_ACTIVE_ORG}/sso`),

  saveSSO: async (input: SSOInput): Promise<SSOState> =>
    fetchJsonWithAuth<SSOState>(`${ADMIN_ACTIVE_ORG}/sso`, {
      method: "PUT",
      body: JSON.stringify(input),
    }),

  deleteSSO: async (): Promise<void> => {
    await fetchJsonWithAuth<void>(`${ADMIN_ACTIVE_ORG}/sso`, { method: "DELETE" });
  },
};

export type SSOProtocol = "oidc" | "saml";

export interface SSOServiceProvider {
  redirect_uri: string;
  entity_id: string;
  acs_url: string;
  metadata_url: string;
}

export interface SSOConnection {
  id: string;
  alias: string;
  protocol: SSOProtocol;
  display_name: string;
  metadata_url: string;
  client_id?: string;
  domains: string[];
  enabled: boolean;
  enforced: boolean;
  created_at: string;
  updated_at: string;
}

export interface SSOState {
  connection: SSOConnection | null;
  service_provider: SSOServiceProvider;
}

export interface SSOInput {
  protocol: SSOProtocol;
  display_name: string;
  metadata_url: string;
  client_id?: string;
  client_secret?: string;
  domains: string[];
  enabled: boolean;
  enforced: boolean;
}

export interface OrganizationDomain {
  id: string;
  domain: string;
  status: "pending" | "verified";
  verification_method: "dns_txt" | "legacy";
  auto_join: boolean;
  record_name: string;
  record_value: string;
  verified_at?: string;
  last_checked_at?: string;
  last_check_error?: string;
  failing_since?: string;
  created_at: string;
}
