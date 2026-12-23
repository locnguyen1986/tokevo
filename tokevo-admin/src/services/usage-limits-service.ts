import type { PolicyScopeKind } from "@/components/admin/usage-limits/shared";
import { fetchJsonWithAuth, fetchWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

declare const TOKEVO_API_BASE_URL: string;

const API = TOKEVO_API_BASE_URL;

export class UsageLimitClampError extends Error {
  violations: UsageLimitClampViolation[];

  constructor(violations: UsageLimitClampViolation[]) {
    super("Limit exceeds a parent policy");
    this.name = "UsageLimitClampError";
    this.violations = violations;
  }
}

async function writePolicy(
  url: string,
  method: "POST" | "PATCH",
  body: unknown,
): Promise<UsageLimitWriteResult> {
  const response = await fetchWithAuth(url, {
    method,
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    let parsed: {
      error?: string;
      message?: string;
      violations?: UsageLimitClampViolation[];
    } = {};
    try {
      parsed = await response.json();
    } catch {
    }
    if (response.status === 422 && parsed.violations?.length) {
      throw new UsageLimitClampError(parsed.violations);
    }
    throw new Error(parsed.message || parsed.error || "Request failed");
  }
  const result = (await response.json()) as UsageLimitWriteResult;
  notifyAdminWriteOccurred();
  return result;
}

export interface UsageLimitScopedService {
  allowedScopes: PolicyScopeKind[];
  listPolicies(): Promise<UsageLimitPolicy[]>;
  createPolicy(data: UsageLimitPolicyPayload): Promise<UsageLimitWriteResult>;
  updatePolicy(
    id: number,
    data: Partial<UsageLimitPolicyPayload>,
  ): Promise<UsageLimitWriteResult>;
  deletePolicy(id: number): Promise<void>;
  resetWindow(id: number): Promise<UsageLimitWindow>;
  getEffective(
    scopeKind: UsageLimitScopeKind,
    scopeId?: number,
  ): Promise<EffectiveLimitsResult>;
}

function makeScopedService(
  base: string,
  allowedScopes: PolicyScopeKind[],
): UsageLimitScopedService {
  return {
    allowedScopes,
    listPolicies: async () => {
      const response = await fetchJsonWithAuth<{
        policies: UsageLimitPolicy[];
      }>(`${base}/policies`);
      return response.policies ?? [];
    },
    createPolicy: (data) => writePolicy(`${base}/policies`, "POST", data),
    updatePolicy: (id, data) =>
      writePolicy(`${base}/policies/${id}`, "PATCH", data),
    deletePolicy: async (id) => {
      await fetchJsonWithAuth<void>(`${base}/policies/${id}`, {
        method: "DELETE",
      });
      notifyAdminWriteOccurred();
    },
    resetWindow: async (id) => {
      const window = await fetchJsonWithAuth<UsageLimitWindow>(
        `${base}/windows/${id}/reset`,
        { method: "POST" },
      );
      notifyAdminWriteOccurred();
      return window;
    },
    getEffective: (scopeKind, scopeId) => {
      const params = new URLSearchParams({ scope_kind: scopeKind });
      if (scopeId) params.set("scope_id", String(scopeId));
      return fetchJsonWithAuth<EffectiveLimitsResult>(
        `${base}/effective?${params.toString()}`,
      );
    },
  };
}

export const platformUsageLimitService = makeScopedService(
  `${API}v1/admin/usage-limits`,
  ["platform", "organization", "user"],
);

export interface ScopedUsageService {
  getUsage(startDate: string, endDate: string): Promise<PlatformUsageResponse>;
  getTrends(
    startDate: string,
    endDate: string,
    granularity?: "minutes" | "hours" | "days",
  ): Promise<PlatformDailyTrend[]>;
  getMembers(
    startDate: string,
    endDate: string,
    limit?: number,
    offset?: number,
  ): Promise<AllUsersUsageResponse>;
}

function makeScopedUsageService(base: string): ScopedUsageService {
  return {
    getUsage: (startDate, endDate) =>
      fetchJsonWithAuth<PlatformUsageResponse>(
        `${base}?start_date=${startDate}&end_date=${endDate}`,
      ),
    getTrends: (startDate, endDate, granularity = "days") =>
      fetchJsonWithAuth<PlatformDailyTrend[]>(
        `${base}/trends/daily?start_date=${startDate}&end_date=${endDate}&granularity=${granularity}`,
      ),
    getMembers: (startDate, endDate, limit = 50, offset = 0) =>
      fetchJsonWithAuth<AllUsersUsageResponse>(
        `${base}/members?start_date=${startDate}&end_date=${endDate}&limit=${limit}&offset=${offset}`,
      ),
  };
}

export function platformOrgUsageService(
  orgId: number | string,
): ScopedUsageService {
  return makeScopedUsageService(`${API}v1/usage/organizations/${orgId}`);
}
