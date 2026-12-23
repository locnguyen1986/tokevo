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

// ============================================================================
// User Management
// ============================================================================

export const userManagementService = {
  getMe: async (): Promise<UserProfile> => {
    // Shared: several components ask at boot; one request answers them.
    return fetchJsonWithAuthShared<UserProfile>(`${TOKEVO_API_BASE_URL}auth/me`);
  },
};

// ============================================================================
// API Key Management
// ============================================================================

export const apiKeyService = {
  // Without ids: the caller's inventory (system keys only when asked). With
  // ids: just the named keys, system keys included — so a page that needs a
  // few key NAMES never downloads the whole inventory (a production account can
  // hold thousands of expired CLI keys). At most 200 ids per request.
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

  // POST /auth/api-keys/{id}/bind — the A2b migration path for a key that has
  // no payer.
  //
  // The organization is OPTIONAL here and required by the backend only when it
  // cannot resolve one: omitting it binds to the caller's active org, which is
  // the binding the service would resolve for them anyway. It refuses to guess
  // when that is ambiguous (400 `organization_required`) rather than picking
  // one, because the binding is permanent and decides who pays.
  bindApiKey: async (
    keyId: string,
    organizationId?: number,
  ): Promise<ApiKey> => {
    return fetchJsonWithAuth<ApiKey>(
      // ESCAPED, not interpolated. A key id is server-issued, but building a
      // URL by concatenation makes that an assumption rather than a property —
      // and this one names an endpoint that changes who pays for a key.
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

  // PUT /auth/api-keys/{id}/agent — the classification-only edit (auth
  // the schema). Owner-only on the server; it changes nothing but the
  // agent columns, and the new assignment applies to requests admitted after
  // the write. The server compares expected_revision and answers 409
  // agent_revision_stale when another client changed it first.
  setAgent: async (
    keyId: string,
    request: SetApiKeyAgentRequest,
  ): Promise<ApiKey> =>
    fetchJsonWithAuth<ApiKey>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/${encodeURIComponent(keyId)}/agent`,
      { method: "PUT", body: JSON.stringify(request) },
    ),

  // GET /auth/api-keys/agents — the sanitized key→agent projection the Agents
  // page joins to usage. scope=me is the caller's own keys; scope=org needs
  // organization usage authority and names foreign keys/owners only when the
  // caller holds org.admin (can_view_identities). No secrets travel.
  //
  // The default answer lists each group's ACTIVE keys (capped); pass
  // includeInactive to also receive the expired, disabled and revoked keys the
  // caller may see (capped separately). Counts are complete either way.
  listAgentAssignments: async (
    scope: "me" | "org",
    options: { includeInactive?: boolean } = {},
  ): Promise<AgentAssignments> =>
    fetchJsonWithAuth<AgentAssignments>(
      `${TOKEVO_API_BASE_URL}auth/api-keys/agents?scope=${scope}${options.includeInactive ? "&include_inactive=true" : ""}`,
    ),
};

// AgentAssignments is the wire shape of GET /auth/api-keys/agents.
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
  // Empty for the Unassigned group.
  agent_id: string;
  agent_type: AgentType | "";
  label: string;
  // Current facts, distinct from historical usage attribution. linked_keys
  // counts ACTIVE keys (able to call); expired, disabled and revoked keys are
  // counted separately, so the four sum to the whole assignment.
  linked_keys: number;
  expired_keys: number;
  disabled_keys: number;
  revoked_keys: number;
  // Distinct owners of the active keys.
  linked_owners: number;
  // The keys the caller may see: active first (at most 100, by name), then —
  // only when requested with includeInactive — inactive ones (at most 100,
  // most recently revoked / disabled / expired first).
  keys: AgentAssignmentKey[];
  // Active visible keys the cap left out.
  keys_omitted: number;
  // Inactive visible keys not in `keys`: all of them unless includeInactive.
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
  // Identities that were assigned in the organization at some point but
  // have no current key: a retired agent whose usage rows still exist.
  historical: AgentHistoricalIdentity[];
  catalog: string[];
}

// ============================================================================
// Usage Service
// ============================================================================

export const usageService = {

  // Recent generations, cursor-paginated (newest first).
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

  // Per-key aggregates for the caller's traffic.
  getMyKeyUsage: async (
    startDate: string,
    endDate: string,
  ): Promise<KeyUsageSummary[]> => {
    return fetchJsonWithAuth<KeyUsageSummary[]>(
      `${TOKEVO_API_BASE_URL}v1/usage/me/keys?start_date=${startDate}&end_date=${endDate}`,
    );
  },
};
// The platform-wide usage service was removed with the cross-org /usage
// pages. Those answered across every organization — the Platform side of the
// wall — and the same surface ships in the tokevo-admin console. This
// application reads usage only through the org-scoped services in
// usage-limits-service.ts.

// ============================================================================
// Usage Limit Service
// ============================================================================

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

// ============================================================================
// Organization Admin — active-org member & settings management.
//
// Targets /v1/admin/active-org/* (org.admin at org scope), which operates on
// the caller's ACTIVE organization. This is the ONLY member/settings surface:
// the platform-scoped singleton /v1/admin/organization/* that used to sit
// beside it was retired with the Platform -> Organization wall, because it let
// a platform grant read and write one org's internals. A platform operator
// reaches an org's members by impersonating its owner.
// ============================================================================

const ADMIN_ACTIVE_ORG = `${TOKEVO_API_BASE_URL}v1/admin/active-org`;

// OrgInvite is an outstanding or consumed invitation into the active org.
export interface OrgInvite {
  id: string;
  email: string;
  status: string;
  // Org invite vocabulary, closed by auth's invite_requests CHECK:
  // admin | billing_admin | member. manager was retired there.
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
  // Manual sharing fallback, present only on creation. Listings omit it.
  invite_token?: string;
  accept_url?: string;
}

// Teams — an organization's grouping of its own members. Backed by
// /v1/admin/active-org/teams;
// gated on org.admin at org scope like the rest of this surface.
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
  // Structure. parent_id null is a top-level team; depth is the
  // number of ancestors; path_* run from the root to this team inclusive.
  // descendant_member_count is distinct people on this team or beneath it.
  parent_id: number | null;
  kind_id: number;
  kind: OrgTeamKind | null;
  depth: number;
  path_ids: number[];
  path_names: string[];
  path_slug: string;
  children_count: number;
  descendant_member_count: number;
  /** Present only on the tree view. */
  children?: OrgTeam[];
}

// A table-driven team label. System kinds have no
// organization_id and cannot be edited; an organization adds its own.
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
  /** Archived sub-teams are listed too: they block a delete like live ones. */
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
  // TEAM roster, closed by core's team_members CHECK. No
  // billing_admin: spend delegation is an ORGANIZATION concern, and the team
  // CHECK does not admit it.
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

  /** Re-parent a team and its whole subtree; null makes it top-level. */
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

  // include_descendants lists the rosters of the team AND every team beneath
  // it; each row's team_id says which team the person came through.
  listMembers: async (teamId: number, opts: { includeDescendants?: boolean } = {}): Promise<{ data: OrgTeamMember[] }> =>
    fetchJsonWithAuth<{ data: OrgTeamMember[] }>(
      `${ADMIN_ACTIVE_ORG}/teams/${teamId}/members${opts.includeDescendants ? "?include_descendants=true" : ""}`,
    ),

  // Owner is not assignable here — the backend refuses it. Ownership moves
  // through transferOwnership so core's owner_id and auth's owner assignment
  // change together.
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

/** A People write's outcome: applied, or committed but not yet applied by auth. */
export interface MemberWriteResult {
  pending: boolean;
  member?: OrganizationMember;
}

/** Normalizes a People write's body: 202 {"state":"pending", member?} or the row (or nothing, 204). */
function memberWriteResult(body: unknown): MemberWriteResult {
  if (body && typeof body === "object" && (body as { state?: unknown }).state === "pending") {
    return { pending: true, member: (body as { member?: OrganizationMember }).member };
  }
  return { pending: false, member: (body ?? undefined) as OrganizationMember | undefined };
}

export const organizationActiveService = {
  // The owner and admins also get the members disabled in this organization
  // (disabled_at set); pickers that offer people for new grants drop them
  // with activeMembersOnly. includeTeams adds each member's team places.
  listMembers: async (opts: { includeTeams?: boolean } = {}): Promise<{ data: OrganizationMember[] }> =>
    fetchJsonWithAuth<{ data: OrganizationMember[] }>(
      `${ADMIN_ACTIVE_ORG}/members${opts.includeTeams ? "?include=teams" : ""}`,
    ),

  // Members whose ACCOUNT the platform suspended (every organization). The
  // roster leaves them out; administrators see them read-only (org.admin).
  listSuspendedMembers: async (): Promise<{ data: OrganizationMember[] }> =>
    fetchJsonWithAuth<{ data: OrganizationMember[] }>(`${ADMIN_ACTIVE_ORG}/members/suspended`),

  // People settings writes. Core decides who may act on whom
  // (owner_required, self_member_mutation) and answers 200/204 once auth
  // applied the change, 202 {"state":"pending"} when auth did not acknowledge
  // it in time (committed; delivered later — the roster marks the row
  // sync_state "pending"), 409 with auth's code (last_team_owner) when auth
  // refused it.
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

  // ── Invitations ────────────────────────────────────────────────────────
  // The org's front door. Gated on org.admin at org scope like the rest of
  // this surface, so a platform admin with no standing here is refused.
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

  // Verified domains (/v1/admin/active-org/domains): proof by DNS TXT record
  // before email auto-join trusts a domain.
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

  // Enterprise single sign-on (/v1/admin/active-org/sso): the organization's
  // own OIDC or SAML provider, limited to its verified domains.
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

// What the organization registers at its identity provider.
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

// The client secret is write-only: blank on an edit keeps the stored one.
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

// One email domain an organization claims. `pending` until a DNS TXT record
// named record_name with value record_value proves control; only a `verified`
// domain with auto_join on enrolls people who sign in with it.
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
