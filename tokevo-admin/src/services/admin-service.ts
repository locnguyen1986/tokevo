import {
  ApiError,
  fetchJsonWithAuth,
  fetchJsonWithAuthShared,
  fetchWithAuth,
} from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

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

  listUsers: async (params?: {
    limit?: number;
    offset?: number;
    search?: string;
    enabled?: boolean;
    ids?: number[];
  }): Promise<ListResponse<UserProfile>> => {
    const { ids, ...rest } = params ?? {};
    const baseQuery = Object.keys(rest).length ? buildQueryString(rest) : "";
    let query = baseQuery;
    if (ids && ids.length > 0) {
      const sep = query.startsWith("?") ? "&" : "?";
      query = `${query}${sep}ids=${ids.join(",")}`;
    }
    return fetchJsonWithAuth<ListResponse<UserProfile>>(
      `${TOKEVO_API_BASE_URL}v1/admin/users${query}`,
    );
  },

  getUser: async (userId: string): Promise<UserProfile> => {
    return fetchJsonWithAuth<UserProfile>(
      `${TOKEVO_API_BASE_URL}v1/admin/users/${userId}`,
    );
  },

  deactivateUser: async (userId: string): Promise<void> => {
    return fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/users/${userId}/deactivate`,
      { method: "POST" },
    );
  },

  activateUser: async (userId: string): Promise<void> => {
    return fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/users/${userId}/activate`,
      { method: "POST" },
    );
  },

  assignAdminRole: async (userId: string): Promise<void> => {
    type RBACRole = { ID: number; Name: string; ScopeKind: string };
    const rolesResp = await fetchJsonWithAuth<{ data: RBACRole[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/rbac/roles?scope_kind=platform`,
    );
    const role = rolesResp?.data?.find(
      (r) => r.Name === "admin" && r.ScopeKind === "platform",
    );
    if (!role) {
      throw new Error(
        "platform admin role not found in the RBAC catalog — ensure the tokevo-auth RBAC catalog seed has been applied",
      );
    }
    const principalId = Number.parseInt(userId, 10);
    if (!Number.isFinite(principalId) || principalId <= 0) {
      throw new Error(`invalid user id: ${userId}`);
    }
    await fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/rbac/assignments`,
      {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          principal_kind: "user",
          principal_id: principalId,
          role_id: role.ID,
          scope_kind: "platform",
          reason: "people page: make platform admin",
        }),
      },
    );
    notifyAdminWriteOccurred();
  },

  revokeAdminRole: async (userId: string): Promise<void> => {
    const principalId = Number.parseInt(userId, 10);
    if (!Number.isFinite(principalId) || principalId <= 0) {
      throw new Error(`invalid user id: ${userId}`);
    }
    type RBACAssignment = {
      ID: number;
      ScopeKind: string;
      RoleName: string;
    };
    const resp = await fetchJsonWithAuth<{ data: RBACAssignment[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/rbac/principals/user/${principalId}/assignments`,
    );
    const assignment = resp?.data?.find(
      (a) => a.ScopeKind === "platform" && a.RoleName === "admin",
    );
    if (!assignment) {
      throw new Error("user is not a platform admin");
    }
    await fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/rbac/assignments/${assignment.ID}` +
        `?principal_kind=user&principal_id=${principalId}`,
      { method: "DELETE" },
    );
    notifyAdminWriteOccurred();
  },

  impersonateUser: async (
    email: string,
  ): Promise<{
    access_token: string;
    expires_in: number;
    token_type: string;
    user: {
      id: string;
      email?: string;
      name?: string;
      username?: string;
      picture?: string;
    };
  }> => {
    return fetchJsonWithAuth(
      `${TOKEVO_API_BASE_URL}v1/admin/users/impersonate`,
      {
        method: "POST",
        body: JSON.stringify({ email }),
      },
    );
  },
};

export const providerManagementService = {
  listProviders: async (params?: {
    limit?: number;
    offset?: number;
    kind?: string;
    active?: boolean;
  }): Promise<ListResponse<Provider>> => {
    const query = params ? buildQueryString(params) : "";
    const response = await fetchJsonWithAuth<Provider[] | ListResponse<Provider>>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers${query}`,
    );
    if (Array.isArray(response)) {
      return { data: response, total: response.length };
    }
    return response;
  },

  createProvider: async (data: {
    name: string;
    vendor: string;
    category?: string;
    base_url?: string;
    url?: string;
    endpoints?: Endpoint[];
    api_key?: string;
    metadata?: Record<string, string>;
    upstream_headers?: Record<string, string>;
    active?: boolean;
    auto_enable_new_models?: boolean;
    selected_model_ids?: string[];
  }): Promise<Provider> => {
    return fetchJsonWithAuth<Provider>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers`,
      {
        method: "POST",
        body: JSON.stringify(data),
      },
    );
  },

  previewProviderModels: async (data: {
    name: string;
    vendor: string;
    category?: string;
    base_url?: string;
    url?: string;
    endpoints?: Endpoint[];
    api_key?: string;
    metadata?: Record<string, string>;
    upstream_headers?: Record<string, string>;
    active?: boolean;
  }): Promise<ListResponse<ProviderModelPreview>> => {
    return fetchJsonWithAuth<ListResponse<ProviderModelPreview>>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers/preview-models`,
      {
        method: "POST",
        body: JSON.stringify(data),
      },
    );
  },

  previewExistingProviderModels: async (
    publicId: string,
  ): Promise<ListResponse<ProviderModelPreview>> => {
    return fetchJsonWithAuth<ListResponse<ProviderModelPreview>>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers/${publicId}/models/preview`,
      { method: "POST" },
    );
  },

  updateProvider: async (
    publicId: string,
    data: Partial<Provider> & { url?: string; api_key?: string },
  ): Promise<Provider> => {
    return fetchJsonWithAuth<Provider>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers/${publicId}`,
      {
        method: "PATCH",
        body: JSON.stringify(data),
      },
    );
  },

  deleteProvider: async (publicId: string): Promise<void> => {
    return fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers/${publicId}`,
      { method: "DELETE" },
    );
  },

  syncProviderModels: async (
    publicId: string,
    options:
      | boolean
      | {
          auto_enable_new_models?: boolean;
          selected_model_ids?: string[];
        } = false,
  ): Promise<SyncProviderResponse> => {
    const payload =
      typeof options === "boolean"
        ? { auto_enable_new_models: options }
        : options;
    return fetchJsonWithAuth<SyncProviderResponse>(
      `${TOKEVO_API_BASE_URL}v1/admin/providers/${publicId}/sync`,
      {
        method: "POST",
        body: JSON.stringify(payload),
      },
    );
  },
};

export const modelAliasService = {
  listModelAliases: async (): Promise<ModelAlias[]> => {
    const response = await fetchJsonWithAuth<{ data: ModelAlias[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/aliases`,
    );
    return response.data ?? [];
  },

  setModelAlias: async (
    modelPublicId: string,
    alias: string,
  ): Promise<ModelAlias> => {
    const saved = await fetchJsonWithAuth<ModelAlias>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/aliases/${modelPublicId}`,
      { method: "PUT", body: JSON.stringify({ alias }) },
    );
    notifyAdminWriteOccurred();
    return saved;
  },

  clearModelAlias: async (modelPublicId: string): Promise<void> => {
    await fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/aliases/${modelPublicId}`,
      { method: "DELETE" },
    );
    notifyAdminWriteOccurred();
  },
};

export const providerModelService = {
  listProviderModels: async (params?: {
    limit?: number;
    offset?: number;
    provider_id?: string;
    model_key?: string;
    search?: string;
    active?: boolean;
    supports_images?: boolean;
  }): Promise<ListResponse<ProviderModel>> => {
    const query = params ? buildQueryString(params) : "";
    return fetchJsonWithAuth<ListResponse<ProviderModel>>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/provider-models${query}`,
    );
  },

  updateProviderModel: async (
    publicId: string,
    data: Omit<Partial<ProviderModel>, "pricing" | "pricing_source" | "active">,
  ): Promise<ProviderModel> => {
    return fetchJsonWithAuth<ProviderModel>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/provider-models/${publicId}`,
      {
        method: "PATCH",
        body: JSON.stringify(data),
      },
    );
  },
};

export const modelCatalogService = {
  listModelCatalogs: async (params?: {
    limit?: number;
    offset?: number;
    family?: string;
    status?: string;
    is_moderated?: boolean;
    active?: boolean;
    supports_embeddings?: boolean;
    supports_images?: boolean;
    supports_reasoning?: boolean;
    supports_audio?: boolean;
    supports_video?: boolean;
    supports_tools?: boolean;
    supports_browser?: boolean;
    experimental?: boolean;
  }): Promise<ListResponse<ModelCatalog>> => {
    const query = params ? buildQueryString(params) : "";
    return fetchJsonWithAuth<ListResponse<ModelCatalog>>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/catalogs${query}`,
    );
  },

  getModelCatalog: async (publicId: string): Promise<ModelCatalog> => {
    return fetchJsonWithAuth<ModelCatalog>(`${TOKEVO_API_BASE_URL}v1/admin/models/catalogs/${publicId}`);
  },

  updateModelCatalog: async (
    publicId: string,
    data: Omit<Partial<ModelCatalog>, "active">,
  ): Promise<ModelCatalog> => {
    return fetchJsonWithAuth<ModelCatalog>(
      `${TOKEVO_API_BASE_URL}v1/admin/models/catalogs/${publicId}`,
      {
        method: "PATCH",
        body: JSON.stringify(data),
      },
    );
  },
};

export class GoLiveRefusedError extends ApiError {
  blocks: string[];
  warnings: string[];

  constructor(message: string, code: string, blocks: string[], warnings: string[]) {
    super(409, message, code);
    this.name = "GoLiveRefusedError";
    this.blocks = blocks;
    this.warnings = warnings;
  }
}

const MANAGE = () => `${TOKEVO_API_BASE_URL}v1/admin/models/manage`;

function send<T>(url: string, method: string, body?: unknown): Promise<T> {
  return fetchJsonWithAuth<T>(url, {
    method,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export const catalogAdminService = {
  listModels: async (params?: {
    lifecycle?: CatalogLifecycle;
    q?: string;
    provider_id?: number;
  }): Promise<CatalogModelList> =>
    fetchJsonWithAuth<CatalogModelList>(`${MANAGE()}/models${buildQueryString(params ?? {})}`),

  createModel: async (data: CreateCatalogModelRequest): Promise<CatalogModel> =>
    send<CatalogModel>(`${MANAGE()}/models`, "POST", data),

  getModel: async (modelId: number): Promise<CatalogModelDetail> =>
    fetchJsonWithAuth<CatalogModelDetail>(`${MANAGE()}/models/${modelId}`),

  updateModel: async (modelId: number, data: UpdateCatalogModelRequest): Promise<CatalogModel> =>
    send<CatalogModel>(`${MANAGE()}/models/${modelId}`, "PATCH", data),

  changeLifecycle: async (
    modelId: number,
    to: "live" | "retired",
    reason: string,
  ): Promise<CatalogLifecycleResult> => {
    const response = await fetchWithAuth(`${MANAGE()}/models/${modelId}/lifecycle`, {
      method: "POST",
      body: JSON.stringify({ to, reason }),
    });
    const text = await response.text();
    let body: Record<string, unknown> = {};
    try {
      body = text ? (JSON.parse(text) as Record<string, unknown>) : {};
    } catch {
      body = {};
    }
    if (response.ok) return body as unknown as CatalogLifecycleResult;
    const message = String(body.message || body.error || text || "Unknown error");
    const code = String(body.code ?? "");
    if (response.status === 409 && Array.isArray(body.blocks)) {
      const warnings = Array.isArray(body.warnings) ? body.warnings.map(String) : [];
      throw new GoLiveRefusedError(message, code, body.blocks.map(String), warnings);
    }
    throw new ApiError(response.status, message, code);
  },

  mapOffering: async (
    modelId: number,
    data: { discovered_model_id: number; active: boolean; reason: string; offering_id?: number },
  ): Promise<CatalogOffering> => send<CatalogOffering>(`${MANAGE()}/models/${modelId}/offerings`, "POST", data),

  updateOffering: async (offeringId: number, data: UpdateCatalogOfferingRequest): Promise<CatalogOffering> =>
    send<CatalogOffering>(`${MANAGE()}/offerings/${offeringId}`, "PATCH", data),

  reorderOfferings: async (
    modelId: number,
    offeringIds: number[],
    reason: string,
  ): Promise<CatalogReorderResult> =>
    send<CatalogReorderResult>(`${MANAGE()}/models/${modelId}/offering-order`, "PUT", {
      offering_ids: offeringIds,
      reason,
    }),

  listSellPrices: async (modelId: number): Promise<CatalogSellPriceHistory> =>
    fetchJsonWithAuth<CatalogSellPriceHistory>(`${MANAGE()}/models/${modelId}/prices`),

  appendSellPrice: async (
    modelId: number,
    data: {
      offering_id?: number;
      price: CatalogPricing;
      reason: string;
      expected_open_version_id?: number;
      expected_upstream_model_id?: string;
    },
  ): Promise<CatalogSellPriceVersion> =>
    send<CatalogSellPriceVersion>(`${MANAGE()}/models/${modelId}/prices`, "POST", data),

  previewSellPrice: async (
    modelId: number,
    data: { offering_id?: number; price: CatalogPricing },
  ): Promise<CatalogPricePreview> =>
    send<CatalogPricePreview>(`${MANAGE()}/models/${modelId}/prices/preview`, "POST", data),

  closeSellOverride: async (
    offeringId: number,
    data: { expected_open_version_id: number; reason: string },
  ): Promise<CatalogOffering> =>
    send<CatalogOffering>(`${MANAGE()}/offerings/${offeringId}/sell-override`, "DELETE", data),

  setUnlinkedOfferingPrice: async (
    offeringId: number,
    data: {
      expected_price: CatalogPricing;
      expected_upstream_model_id?: string;
      price: CatalogPricing;
      reason: string;
    },
  ): Promise<CatalogOffering> =>
    send<CatalogOffering>(`${MANAGE()}/offerings/${offeringId}/price`, "PUT", data),

  listCosts: async (offeringId: number): Promise<{ data: CatalogCostVersion[] }> =>
    fetchJsonWithAuth<{ data: CatalogCostVersion[] }>(`${MANAGE()}/offerings/${offeringId}/costs`),

  appendManualCost: async (
    offeringId: number,
    data: { price: CatalogPricing; reason: string },
  ): Promise<CatalogCostVersion> =>
    send<CatalogCostVersion>(`${MANAGE()}/offerings/${offeringId}/costs`, "POST", data),

  revertCostToSynced: async (offeringId: number, reason: string): Promise<CatalogOffering> =>
    send<CatalogOffering>(`${MANAGE()}/offerings/${offeringId}/costs/manual`, "DELETE", { reason }),

  listDiscovery: async (params: {
    view: CatalogDiscoveryView;
    provider_id?: number;
  }): Promise<{ data: CatalogDiscoveredModel[] }> =>
    fetchJsonWithAuth<{ data: CatalogDiscoveredModel[] }>(`${MANAGE()}/discovery${buildQueryString(params)}`),

  ignoreDiscovered: async (discoveredId: number, reason: string): Promise<CatalogDiscoveredModel> =>
    send<CatalogDiscoveredModel>(`${MANAGE()}/discovery/${discoveredId}/ignore`, "POST", { reason }),

  decideCost: async (
    discoveredId: number,
    accept: boolean,
    reason: string,
    seen: SeenCostVersions,
  ): Promise<CatalogDiscoveredModel> =>
    send<CatalogDiscoveredModel>(`${MANAGE()}/discovery/${discoveredId}/cost-decision`, "POST", {
      accept,
      reason,
      ...seen,
    } satisfies CatalogCostDecisionRequest),
};

export const adminService = {
  checkIsAdmin: async (): Promise<boolean> => {
    try {
      const profile = await userManagementService.getMe();
      return profile.is_admin === true;
    } catch (err) {
      if (err instanceof ApiError && (err.status === 401 || err.status === 403)) return false;
      throw err;
    }
  },
};

export const usageLimitService = {
  listPolicies: async (): Promise<UsageLimitPolicy[]> => {
    const response = await fetchJsonWithAuth<{ policies: UsageLimitPolicy[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/usage-limits/policies`,
    );
    return response.policies ?? [];
  },

  createPolicy: async (
    data: UsageLimitPolicyPayload,
  ): Promise<UsageLimitPolicy> => {
    const policy = await fetchJsonWithAuth<UsageLimitPolicy>(
      `${TOKEVO_API_BASE_URL}v1/admin/usage-limits/policies`,
      {
        method: "POST",
        body: JSON.stringify(data),
      },
    );
    notifyAdminWriteOccurred();
    return policy;
  },

  updatePolicy: async (
    id: number,
    data: Partial<UsageLimitPolicyPayload>,
  ): Promise<UsageLimitPolicy> => {
    const policy = await fetchJsonWithAuth<UsageLimitPolicy>(
      `${TOKEVO_API_BASE_URL}v1/admin/usage-limits/policies/${id}`,
      {
        method: "PATCH",
        body: JSON.stringify(data),
      },
    );
    notifyAdminWriteOccurred();
    return policy;
  },

  deletePolicy: async (id: number): Promise<void> => {
    await fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}v1/admin/usage-limits/policies/${id}`,
      { method: "DELETE" },
    );
    notifyAdminWriteOccurred();
  },

  resetWindow: async (id: number): Promise<UsageLimitWindow> => {
    const window = await fetchJsonWithAuth<UsageLimitWindow>(
      `${TOKEVO_API_BASE_URL}v1/admin/usage-limits/windows/${id}/reset`,
      { method: "POST" },
    );
    notifyAdminWriteOccurred();
    return window;
  },

  getCurrentStatus: async (params?: {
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

export interface InviteRequest {
  id: string;
  email: string;
  status: "pending" | "approved" | "rejected" | "used" | "expired";
  invite_token?: string;
  invite_url?: string;
  requested_at: string;
  reviewed_at?: string;
  reviewed_by?: string;
  expires_at?: string;
  used_at?: string;
  notes?: string;
  created_at: string;
  updated_at: string;
}

export interface InviteListResponse {
  invites: InviteRequest[];
  total: number;
}

export const inviteManagementService = {
  listInvites: async (params?: {
    limit?: number;
    offset?: number;
    search?: string;
    status?: string;
  }): Promise<InviteListResponse> => {
    const query = params ? buildQueryString(params) : "";
    return fetchJsonWithAuth<InviteListResponse>(
      `${TOKEVO_API_BASE_URL}auth/admin/invites${query}`,
    );
  },

  approveInvite: async (id: string, notes?: string): Promise<InviteRequest> => {
    return fetchJsonWithAuth<InviteRequest>(
      `${TOKEVO_API_BASE_URL}auth/admin/invites/${id}/approve`,
      {
        method: "POST",
        body: JSON.stringify({ notes }),
      },
    );
  },

  rejectInvite: async (id: string, notes?: string): Promise<InviteRequest> => {
    return fetchJsonWithAuth<InviteRequest>(
      `${TOKEVO_API_BASE_URL}auth/admin/invites/${id}/reject`,
      {
        method: "POST",
        body: JSON.stringify({ notes }),
      },
    );
  },

  deleteInvite: async (id: string): Promise<void> => {
    return fetchJsonWithAuth<void>(
      `${TOKEVO_API_BASE_URL}auth/admin/invites/${id}`,
      { method: "DELETE" },
    );
  },

  countPending: async (): Promise<{ count: number }> => {
    return fetchJsonWithAuth<{ count: number }>(
      `${TOKEVO_API_BASE_URL}auth/admin/invites/pending-count`,
    );
  },
};

export interface DomainMapping {
  id: number;
  source_domain: string;
  target_domain: string;
  created_by_user_id: number | null;
  created_at: string;
  updated_at: string;
}

export const domainMappingService = {
  listMappings: async (): Promise<DomainMapping[]> => {
    const res = await fetchJsonWithAuth<{ data: DomainMapping[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/domain-mappings`,
    );
    return res.data;
  },

  createMapping: async (data: {
    source_domain: string;
    target_domain: string;
  }): Promise<DomainMapping> => {
    return fetchJsonWithAuth<DomainMapping>(
      `${TOKEVO_API_BASE_URL}v1/admin/domain-mappings`,
      {
        method: "POST",
        body: JSON.stringify(data),
      },
    );
  },

  deleteMapping: async (id: number): Promise<{ message: string }> => {
    return fetchJsonWithAuth<{ message: string }>(
      `${TOKEVO_API_BASE_URL}v1/admin/domain-mappings/${id}`,
      { method: "DELETE" },
    );
  },
};

const ADMIN_ACTIVE_ORG = `${TOKEVO_API_BASE_URL}v1/admin/active-org`;

export const organizationActiveService = {
  listMembers: async (): Promise<{ data: OrganizationMember[] }> =>
    fetchJsonWithAuth<{ data: OrganizationMember[] }>(
      `${ADMIN_ACTIVE_ORG}/members`,
    ),

  removeMember: async (userId: string | number): Promise<void> => {
    await fetchJsonWithAuth<void>(
      `${ADMIN_ACTIVE_ORG}/members/${encodeURIComponent(String(userId))}`,
      { method: "DELETE" },
    );
  },

  getSettings: async (): Promise<{
    allowed_email_domains: string[];
  }> =>
    fetchJsonWithAuth<{
      allowed_email_domains: string[];
    }>(`${ADMIN_ACTIVE_ORG}/settings`),

  updateSettings: async (settings: {
    allowed_email_domains?: string[];
  }): Promise<{
    allowed_email_domains: string[];
  }> =>
    fetchJsonWithAuth<{
      allowed_email_domains: string[];
    }>(`${ADMIN_ACTIVE_ORG}/settings`, {
      method: "PUT",
      body: JSON.stringify(settings),
    }),
};

const ADMIN_ORGS = `${TOKEVO_API_BASE_URL}v1/admin/organizations`;

export interface PlatformOrganization {
  id: number;
  public_id: string;
  name: string;
  slug: string;
  is_default: boolean;
  archived: boolean;
  archived_at?: string;
  enabled_features: Record<string, boolean>;
  internal_model: string;
  owner_id?: number;
  created_at: string;
  updated_at: string;
}

export interface ImpersonationSession {
  access_token: string;
  expires_in: number;
  token_type: string;
  user: {
    id: string;
    email?: string;
    name?: string;
    username?: string;
    picture?: string;
  };
  organization_id?: number;
}

export type OrganizationTemplate = "full_workspace" | "api_only";

export const platformOrganizationsService = {
  list: async (
    includeArchived = true,
  ): Promise<{ data: PlatformOrganization[] }> =>
    fetchJsonWithAuth<{ data: PlatformOrganization[] }>(
      `${ADMIN_ORGS}?include_archived=${includeArchived}`,
    ),

  create: async (
    name: string,
    template: OrganizationTemplate = "full_workspace",
    ownerEmail?: string,
  ): Promise<{ data: PlatformOrganization }> =>
    fetchJsonWithAuth<{ data: PlatformOrganization }>(ADMIN_ORGS, {
      method: "POST",
      body: JSON.stringify({
        name,
        template,
        ...(ownerEmail ? { owner_email: ownerEmail } : {}),
      }),
    }),

  setOwner: async (
    id: number,
    email: string,
  ): Promise<{ data: { user_id: number; role: string } }> =>
    fetchJsonWithAuth<{ data: { user_id: number; role: string } }>(
      `${ADMIN_ORGS}/${id}/owner`,
      { method: "POST", body: JSON.stringify({ email }) },
    ),

  impersonateOwner: async (id: number): Promise<ImpersonationSession> =>
    fetchJsonWithAuth<ImpersonationSession>(
      `${ADMIN_ORGS}/${id}/impersonate-owner`,
      { method: "POST" },
    ),

  updateFeatures: async (
    id: number,
    features: Record<string, boolean>,
  ): Promise<{ data: { features: Record<string, boolean> } }> =>
    fetchJsonWithAuth<{ data: { features: Record<string, boolean> } }>(
      `${ADMIN_ORGS}/${id}/features`,
      { method: "PATCH", body: JSON.stringify({ features }) },
    ),

  updateInternalModel: async (
    id: number,
    internalModel: string,
  ): Promise<{ data: { internal_model: string } }> =>
    fetchJsonWithAuth<{ data: { internal_model: string } }>(
      `${ADMIN_ORGS}/${id}/internal-model`,
      { method: "PATCH", body: JSON.stringify({ internal_model: internalModel }) },
    ),

  updateName: async (
    id: number,
    name: string,
  ): Promise<{ data: PlatformOrganization }> =>
    fetchJsonWithAuth<{ data: PlatformOrganization }>(`${ADMIN_ORGS}/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ name }),
    }),

  addAdmin: async (
    id: number,
    email: string,
  ): Promise<{ data: OrganizationMember }> =>
    fetchJsonWithAuth<{ data: OrganizationMember }>(
      `${ADMIN_ORGS}/${id}/admins`,
      { method: "POST", body: JSON.stringify({ email }) },
    ),

  archive: async (id: number): Promise<{ data: PlatformOrganization }> =>
    fetchJsonWithAuth<{ data: PlatformOrganization }>(
      `${ADMIN_ORGS}/${id}/archive`,
      { method: "POST" },
    ),

  unarchive: async (id: number): Promise<{ data: PlatformOrganization }> =>
    fetchJsonWithAuth<{ data: PlatformOrganization }>(
      `${ADMIN_ORGS}/${id}/unarchive`,
      { method: "POST" },
    ),
};


export type ClaudePoolCredentialOrder = "pool_first" | "provider_first";

export interface ClaudePoolSettings {
  organization_id: number;
  enabled: boolean;
  credential_order: ClaudePoolCredentialOrder;
  platform_enabled: boolean;
}

export interface ClaudePoolUsage {
  requests: number;
  tokens: number;
  cost_usd: string;
}

export interface ClaudePoolCredential {
  id: number;
  alias: string;
  shared: boolean;
  token_hint: string;
  token_type: "setup_token" | "api_key";
  status: "active" | "paused" | "revoked" | "invalid";
  user_id?: number;
  created_by: number;
  account_fingerprint?: string;
  rate_limited_until?: string | null;
  util_5h?: number | null;
  util_7d?: number | null;
  util_reset_at?: string | null;
  last_used_at?: string | null;
  created_at: string;
  today?: ClaudePoolUsage;
}

export const claudePoolService = {
  getSettings: async (orgId: number): Promise<{ data: ClaudePoolSettings }> =>
    fetchJsonWithAuth<{ data: ClaudePoolSettings }>(`${ADMIN_ORGS}/${orgId}/claude-pool`),

  updateSettings: async (
    orgId: number,
    body: { enabled: boolean; credential_order?: ClaudePoolCredentialOrder },
  ): Promise<{ data: ClaudePoolSettings }> =>
    fetchJsonWithAuth<{ data: ClaudePoolSettings }>(`${ADMIN_ORGS}/${orgId}/claude-pool`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),

  listCredentials: async (orgId: number): Promise<{ data: ClaudePoolCredential[] }> =>
    fetchJsonWithAuth<{ data: ClaudePoolCredential[] }>(`${ADMIN_ORGS}/${orgId}/claude-pool/credentials`),

  addCredential: async (
    orgId: number,
    body: { token: string; alias?: string; user_id?: number },
  ): Promise<{ data: ClaudePoolCredential }> =>
    fetchJsonWithAuth<{ data: ClaudePoolCredential }>(`${ADMIN_ORGS}/${orgId}/claude-pool/credentials`, {
      method: "POST",
      body: JSON.stringify(body),
    }),

  setCredentialStatus: async (
    orgId: number,
    credentialId: number,
    action: "pause" | "resume" | "revoke",
  ): Promise<{ data: ClaudePoolCredential }> =>
    fetchJsonWithAuth<{ data: ClaudePoolCredential }>(
      `${ADMIN_ORGS}/${orgId}/claude-pool/credentials/${credentialId}/${action}`,
      { method: "POST" },
    ),
};
