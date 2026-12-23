import { fetchJsonWithAuth, fetchJsonWithAuthShared, fetchWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

// Budgets of one organization (/v1/admin/active-org/usage-limits,
// org.usage_limits.manage).

declare const TOKEVO_API_BASE_URL: string;

const API = TOKEVO_API_BASE_URL;

/** Thrown when a write is rejected because a child limit exceeds a parent
 * policy (HTTP 422 limit_exceeds_parent). Carries the per-dimension
 * violations so forms can render inline field errors. */
export class UsageLimitClampError extends Error {
  violations: UsageLimitClampViolation[];

  constructor(violations: UsageLimitClampViolation[]) {
    super("Limit exceeds a parent policy");
    this.name = "UsageLimitClampError";
    this.violations = violations;
  }
}

/** Thrown when a write names models the catalog does not hold (HTTP 422
 * unknown_model). Carries the offending ids and patterns so the model picker
 * can strike them through. */
export class UsageLimitUnknownModelError extends Error {
  models: string[];

  constructor(models: string[], message?: string) {
    super(message || `Not in the model catalog: ${models.join(", ")}`);
    this.name = "UsageLimitUnknownModelError";
    this.models = models;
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
      unknown_models?: string[];
    } = {};
    try {
      parsed = await response.json();
    } catch {
      // fall through to the generic error below
    }
    if (response.status === 422 && parsed.violations?.length) {
      throw new UsageLimitClampError(parsed.violations);
    }
    if (response.status === 422 && parsed.unknown_models?.length) {
      throw new UsageLimitUnknownModelError(
        parsed.unknown_models,
        parsed.message,
      );
    }
    throw new Error(parsed.message || parsed.error || "Request failed");
  }
  const result = (await response.json()) as UsageLimitWriteResult;
  notifyAdminWriteOccurred();
  return result;
}

export interface UsageLimitScopedService {
  /** Scopes this surface may create policies for. */
  allowedScopes: UsageLimitScopeKind[];
  getWorkspace(): Promise<BudgetWorkspace>;
  listPolicies(): Promise<UsageLimitPolicy[]>;
  createPolicy(data: UsageLimitPolicyPayload): Promise<UsageLimitWriteResult>;
  updatePolicy(
    id: number,
    data: Partial<UsageLimitPolicyPayload>,
  ): Promise<UsageLimitWriteResult>;
  deletePolicy(id: number): Promise<void>;
  resetWindow(id: number, note?: string): Promise<UsageLimitWindow>;
  getEffective(
    scopeKind: UsageLimitScopeKind,
    scopeId?: number,
    excludePolicyId?: number,
  ): Promise<EffectiveLimitsResult>;
  /** Alert log, spend breakdown, default zone. */
  getEvents(policyId: number): Promise<BudgetEventsResponse>;
  getBreakdown(policyId: number): Promise<BudgetBreakdown>;
  setBudgetTimeZone(zone: string): Promise<string>;
  /** Add USD to one open window, and the log. */
  extendWindow(id: number, amountUsd: string, note?: string): Promise<UsageLimitWindow>;
  getAdjustments(policyId: number): Promise<BudgetAdjustment[]>;
}

async function postWindowAction(url: string, body: Record<string, unknown>, fallback: string): Promise<UsageLimitWindow> {
  const response = await fetchWithAuth(url, { method: "POST", body: JSON.stringify(body) });
  const parsed = (await response.json().catch(() => ({}))) as UsageLimitWindow & { error?: string; message?: string };
  if (!response.ok) throw new Error(parsed.message || parsed.error || fallback);
  notifyAdminWriteOccurred();
  return parsed;
}

export interface BudgetTarget {
  scope_kind: UsageLimitScopeKind;
  id: number;
  name: string;
}
/** A budget's current period for one subject ("shared" or "user:<id>"), with
 * rolling buckets already summed by the server. */
export interface BudgetPeriod {
  policy_id: number;
  subject_key: string;
  window_id: number;
  period_start: string;
  period_end: string;
  used: UsageLimitAmount;
  reserved: UsageLimitAmount;
  next_release_usd?: string | number | null;
  /** Administrator extension on this window; the period's USD limit is
   * limit_usd + extra_usd. Absent from older servers. */
  extra_usd?: string | number;
}
/** One logged extend or reset of a budget window. */
export interface BudgetAdjustment {
  id: number;
  policy_id: number;
  window_id: number;
  subject_key: string;
  kind: "extend" | "reset";
  amount_usd: string | number;
  note?: string;
  actor_user_id?: number;
  actor_name?: string;
  created_at: string;
}
export interface BudgetWorkspace {
  organization_id: number;
  /** The organization's default zone for new budgets. */
  budget_time_zone?: string;
  policies: UsageLimitPolicy[];
  targets: BudgetTarget[];
  windows: UsageLimitWindow[];
  periods?: BudgetPeriod[];
  inherited: UsageLimitPolicy[];
}
interface BudgetDelivery {
  channel: "email" | "webhook";
  recipient: string;
  status: "sent" | "failed" | "skipped";
  error?: string;
  attempted_at: string;
}
export interface BudgetEvent {
  id: number;
  policy_id: number;
  subject_key: string;
  period_start: string;
  period_end: string;
  kind: "threshold";
  threshold: number;
  dimension: UsageLimitDimension;
  used: string | number;
  limit: string | number;
  occurred_at: string;
  deliveries: BudgetDelivery[];
}
export interface BudgetEventsResponse {
  events: BudgetEvent[];
  email_configured: boolean;
}
export interface BudgetBreakdown {
  policy_id: number;
  period_start: string;
  by_member: {
    user_id: string;
    name: string;
    requests: number;
    spend_usd: string | number;
    /** "agent" when the member is one of the organization's agents (name is then the agent's). */
    principal_kind?: "agent";
  }[];
  by_model: { model: string; requests: number; spend_usd: string | number }[];
}
/** One budget as the member it applies to sees it (GET /v1/usage/limits/mine). */
export interface MyBudget {
  policy: UsageLimitPolicy;
  applies_via: "member" | "team" | "organization" | "platform";
  team?: { id: number; name: string };
  subject_key: string;
  used: UsageLimitAmount;
  reserved: UsageLimitAmount;
  remaining: UsageLimitAmount;
  limit: UsageLimitAmount;
  period_start?: string;
  period_end?: string;
  next_release_usd?: string | number | null;
  your_spend_usd: string | number;
}
export async function getMyBudgets(
  organizationId?: number,
): Promise<{ organization_id: number | null; budgets: MyBudget[] }> {
  const url = new URL(`${API}v1/usage/limits/mine`, window.location.origin);
  if (organizationId)
    url.searchParams.set("organization_id", String(organizationId));
  return fetchJsonWithAuth(url.toString());
}
/** Capture the expected organization once, so delayed submissions fail closed. */
export function organizationBudgetService(
  organizationId: number,
): UsageLimitScopedService {
  const scopedUrl = (path: string) => {
    const url = new URL(`${API}v1/admin/active-org/usage-limits${path}`, window.location.origin);
    url.searchParams.set("expected_organization_id", String(organizationId));
    return url.toString();
  };
  return {
    getWorkspace: async () => {
      // Shared: the analytics budget strip and the limits panel ask
      // for the same workspace when a page mounts both.
      const workspace = await fetchJsonWithAuthShared<BudgetWorkspace>(
        scopedUrl("/workspace"),
      );
      if (workspace.organization_id !== organizationId)
        throw new Error("Organization changed. Reload budgets.");
      return workspace;
    },
    getEvents: (policyId: number) =>
      fetchJsonWithAuth<BudgetEventsResponse>(
        scopedUrl(`/policies/${policyId}/events`),
      ),
    getBreakdown: (policyId: number) =>
      fetchJsonWithAuth<BudgetBreakdown>(
        scopedUrl(`/policies/${policyId}/breakdown`),
      ),
    setBudgetTimeZone: async (zone: string) => {
      const response = await fetchWithAuth(scopedUrl("/settings"), {
        method: "PUT",
        body: JSON.stringify({ budget_time_zone: zone }),
      });
      const parsed = (await response.json().catch(() => ({}))) as {
        budget_time_zone?: string;
        error?: string;
        message?: string;
      };
      if (!response.ok)
        throw new Error(parsed.message || parsed.error || "Time zone could not be saved");
      notifyAdminWriteOccurred();
      return parsed.budget_time_zone ?? zone;
    },
    extendWindow: (id: number, amountUsd: string, note?: string) =>
      postWindowAction(
        scopedUrl(`/windows/${id}/extend`),
        note ? { amount_usd: amountUsd, note } : { amount_usd: amountUsd },
        "The window could not be extended",
      ),
    getAdjustments: async (policyId: number) => {
      const response = await fetchJsonWithAuth<{ adjustments?: BudgetAdjustment[] }>(
        scopedUrl(`/policies/${policyId}/adjustments`),
      );
      return response.adjustments ?? [];
    },
    allowedScopes: ["organization", "team", "user", "agent"],
    listPolicies: async () => {
      const response = await fetchJsonWithAuth<{
        policies: UsageLimitPolicy[];
      }>(scopedUrl("/policies"));
      return response.policies ?? [];
    },
    createPolicy: (data) => writePolicy(scopedUrl("/policies"), "POST", data),
    updatePolicy: (id, data) =>
      writePolicy(scopedUrl(`/policies/${id}`), "PATCH", data),
    deletePolicy: async (id) => {
      await fetchJsonWithAuth<void>(scopedUrl(`/policies/${id}`), {
        method: "DELETE",
      });
      notifyAdminWriteOccurred();
    },
    resetWindow: (id, note) =>
      postWindowAction(scopedUrl(`/windows/${id}/reset`), note ? { note } : {}, "The window could not be reset"),
    getEffective: (scopeKind, scopeId, excludePolicyId) => {
      const params = new URLSearchParams({ scope_kind: scopeKind });
      if (scopeId) params.set("scope_id", String(scopeId));
      if (excludePolicyId)
        params.set("exclude_policy_id", String(excludePolicyId));
      return fetchJsonWithAuth<EffectiveLimitsResult>(
        scopedUrl(`/effective?${params.toString()}`),
      );
    },
  };
}
