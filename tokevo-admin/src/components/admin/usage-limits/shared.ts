import { amountNumber, formatCount, formatCurrency, parseOptionalInteger, positiveIntegerString } from "@tokevo/analytics/limits";
import type { ComponentType } from "react";
import { Bot, Building2, User } from "lucide-react";
import { userManagementService } from "@/services/admin-service";
import { peopleService, type OrgOption } from "@/services/people-service";

// Shared helpers for the usage-limit management page.
// Extracted from the original usage-limits-management.tsx so the form,
// table, and windows panel can be composed per surface.

export type ScopeTargetOption = {
  value: string;
  label: string;
  description?: string;
  searchText: string;
};

export type ScopeLabelMap = Map<string, string>;

export type ScopeTargetLoader = (
  scopeKind: UsageLimitScopeKind,
  query: string,
) => Promise<ScopeTargetOption[]>;

export const scopeKindLabels: Record<UsageLimitScopeKind, string> = {
  platform: "Platform",
  organization: "Organization",
  user: "User",
  team: "Team",
  agent: "Agent",
};

export function scopeLabelKey(
  scopeKind: UsageLimitScopeKind,
  scopeID: string | number | null | undefined,
): string | null {
  const id = positiveIntegerString(scopeID);
  return id ? `${scopeKind}:${id}` : null;
}

export function policyScope(
  policy: UsageLimitPolicy,
  scopeLabels?: ScopeLabelMap,
): string {
  if (policy.scope_kind === "platform") return "Platform";
  const key = scopeLabelKey(policy.scope_kind, policy.scope_id);
  const label = key ? scopeLabels?.get(key) : undefined;
  if (label) return label;
  return `${scopeKindLabels[policy.scope_kind]} ${policy.scope_id ?? ""}`.trim();
}

export function filterLabel(policy: UsageLimitPolicy): string {
  const parts = [policy.provider, policy.model, policy.source].filter(Boolean);
  return parts.length ? parts.join(" / ") : "All traffic";
}

export function limitLabel(policy: UsageLimitPolicy): string {
  const parts = [];
  if (policy.limit_usd !== undefined && policy.limit_usd !== null) {
    parts.push(formatCurrency(policy.limit_usd));
  }
  if (policy.limit_requests !== undefined && policy.limit_requests !== null) {
    parts.push(`${formatCount(policy.limit_requests)} req`);
  }
  if (
    policy.limit_total_tokens !== undefined &&
    policy.limit_total_tokens !== null
  ) {
    parts.push(`${formatCount(policy.limit_total_tokens)} tok`);
  }
  return parts.join(" / ");
}

export function decisionProgress(decision?: UsageLimitDecision): {
  label: string;
  percent: number;
  used: string;
  limit: string;
} {
  if (!decision) {
    return { label: "No window", percent: 0, used: "-", limit: "-" };
  }
  const costLimit = amountNumber(decision.limit.cost_usd);
  if (costLimit > 0) {
    const used =
      amountNumber(decision.used.cost_usd) +
      amountNumber(decision.reserved.cost_usd);
    return {
      label: "Cost",
      percent: Math.min(100, (used / costLimit) * 100),
      used: formatCurrency(used),
      limit: formatCurrency(costLimit),
    };
  }
  const tokenLimit = decision.limit.total_tokens ?? 0;
  if (tokenLimit > 0) {
    const used =
      (decision.used.total_tokens ?? 0) + (decision.reserved.total_tokens ?? 0);
    return {
      label: "Tokens",
      percent: Math.min(100, (used / tokenLimit) * 100),
      used: formatCount(used),
      limit: formatCount(tokenLimit),
    };
  }
  const requestLimit = decision.limit.requests ?? 0;
  if (requestLimit > 0) {
    const used =
      (decision.used.requests ?? 0) + (decision.reserved.requests ?? 0);
    return {
      label: "Requests",
      percent: Math.min(100, (used / requestLimit) * 100),
      used: formatCount(used),
      limit: formatCount(requestLimit),
    };
  }
  return { label: "No limit", percent: 0, used: "-", limit: "-" };
}

// ---------------------------------------------------------------------------
// Scope target options + loaders
// ---------------------------------------------------------------------------

export function scopeTargetPlaceholder(scopeKind: UsageLimitScopeKind): string {
  switch (scopeKind) {
    case "organization":
      return "Search organizations by ID";
    case "user":
      return "Search users by ID, name, email";
    default:
      return "Not needed";
  }
}

function normalizeSearch(value: string): string {
  return value.trim().toLowerCase();
}

export function filterScopeTargetOptions(
  options: ScopeTargetOption[],
  query: string,
): ScopeTargetOption[] {
  const normalized = normalizeSearch(query);
  if (!normalized) return options;
  return options.filter((option) => option.searchText.includes(normalized));
}

function compareScopeTargetOptions(
  a: ScopeTargetOption,
  b: ScopeTargetOption,
): number {
  return a.label.localeCompare(b.label);
}

export function makeScopeTargetOption(
  value: string | number | null | undefined,
  label: string,
  parts: Array<string | number | null | undefined> = [],
): ScopeTargetOption | null {
  const numericValue = positiveIntegerString(value);
  if (!numericValue) return null;
  const description = parts
    .map((part) => (part === null || part === undefined ? "" : String(part)))
    .map((part) => part.trim())
    .filter(Boolean)
    .join(" / ");
  const searchable = [numericValue, label, description]
    .filter(Boolean)
    .join(" ")
    .toLowerCase();
  return {
    value: numericValue,
    label: label || `#${numericValue}`,
    description,
    searchText: searchable,
  };
}

export function userTargetOption(user: UserProfile): ScopeTargetOption | null {
  const nameParts = [user.first_name, user.last_name]
    .map((part) => part?.trim() ?? "")
    .filter(Boolean)
    .join(" ");
  const label =
    user.email?.trim() ||
    user.name?.trim() ||
    nameParts ||
    user.username?.trim() ||
    `User ${user.id}`;
  return makeScopeTargetOption(user.id, label, [
    `ID ${user.id}`,
    user.name,
    nameParts,
    user.email,
    user.username,
  ]);
}

async function loadUserTargetOptions(
  query: string,
): Promise<ScopeTargetOption[]> {
  const trimmedQuery = query.trim();
  const userPages = await Promise.all([
    userManagementService.listUsers({
      limit: 25,
      offset: 0,
      search: trimmedQuery || undefined,
    }),
    ...(positiveIntegerString(trimmedQuery)
      ? [
          userManagementService.listUsers({
            ids: [Number(trimmedQuery)],
          }),
        ]
      : []),
  ]);
  const usersByID = new Map<string, UserProfile>();
  for (const page of userPages) {
    for (const user of page.data ?? []) {
      usersByID.set(user.id, user);
    }
  }
  return filterScopeTargetOptions(
    Array.from(usersByID.values())
      .map(userTargetOption)
      .filter((option): option is ScopeTargetOption => option != null)
      .sort(compareScopeTargetOptions),
    query,
  );
}

export function organizationTargetOption(
  org: OrgOption,
): ScopeTargetOption | null {
  return makeScopeTargetOption(org.id, org.archived ? `${org.name} (archived)` : org.name, [
    `ID ${org.id}`,
    org.slug,
    org.public_id,
  ]);
}

// The server searches names, slugs and public ids; a numeric query also finds
// the organization with that id.
async function loadOrganizationTargetOptions(
  query: string,
): Promise<ScopeTargetOption[]> {
  const id = positiveIntegerString(query);
  const [found, all] = await Promise.all([
    peopleService.searchOrganizations(query, 25),
    id ? peopleService.searchOrganizations("", 0) : [],
  ]);
  const byID = all.filter((org) => String(org.id) === id);
  return [...byID, ...found.filter((org) => String(org.id) !== id)]
    .map(organizationTargetOption)
    .filter((option): option is ScopeTargetOption => option != null);
}

/** Platform administrators pick any organization or any user. */
export const loadPlatformScopeTargets: ScopeTargetLoader = async (
  scopeKind,
  query,
) => {
  switch (scopeKind) {
    case "organization":
      return loadOrganizationTargetOptions(query);
    case "user":
      return loadUserTargetOptions(query);
    default:
      return [];
  }
};

// ---------------------------------------------------------------------------
// Templates
// ---------------------------------------------------------------------------

export type UsageLimitTemplate = {
  id: string;
  label: string;
  badge: string;
  icon: ComponentType<{ className?: string }>;
  scopeKinds: PolicyScopeKind[];
  values: Partial<PolicyFormValuesShape>;
};

/** The scopes this console creates policies for; agents belong to an organization's own budgets. */
export type PolicyScopeKind = Exclude<UsageLimitScopeKind, "agent">;

/** Mirror of the zod form values; declared here to avoid a cycle with
 * policy-form-schema.ts. */
export type PolicyFormValuesShape = {
  scope_kind: PolicyScopeKind;
  scope_id: string;
  allocation: Exclude<UsageLimitAllocation, "per_tag">;
  window_seconds: string;
  limit_usd: string;
  limit_requests: string;
  limit_total_tokens: string;
  provider: string;
  model: string;
  source: "any" | "proxy" | "otlp";
  enabled: boolean;
  enforcement_mode: UsageLimitEnforcementMode;
  description: string;
};

export const defaultFormValues: PolicyFormValuesShape = {
  scope_kind: "platform",
  scope_id: "",
  allocation: "shared",
  window_seconds: "18000",
  limit_usd: "",
  limit_requests: "",
  limit_total_tokens: "",
  provider: "",
  model: "",
  source: "any",
  enabled: true,
  enforcement_mode: "observe",
  description: "",
};

export const usageLimitTemplates: UsageLimitTemplate[] = [
  {
    id: "platform-budget",
    label: "Platform budget",
    badge: "All traffic",
    icon: Building2,
    scopeKinds: ["platform"],
    values: {
      scope_kind: "platform",
      allocation: "shared",
      limit_usd: "250",
      description: "Platform 5-hour shared budget",
    },
  },
  {
    id: "anthropic-session",
    label: "Claude-style session",
    badge: "Anthropic",
    icon: Bot,
    scopeKinds: ["platform", "organization", "user"],
    values: {
      scope_kind: "user",
      allocation: "per_user",
      limit_usd: "25",
      limit_requests: "45",
      provider: "anthropic",
      description: "Anthropic 5-hour per-user session",
    },
  },
  {
    id: "user-override",
    label: "User override",
    badge: "Individual",
    icon: User,
    scopeKinds: ["platform", "organization", "user"],
    values: {
      scope_kind: "user",
      allocation: "per_user",
      limit_usd: "10",
      description: "User 5-hour override",
    },
  },
];

/** Templates whose target scope a surface may create policies for. */
export function templatesForScopes(
  allowedScopes: PolicyScopeKind[],
): UsageLimitTemplate[] {
  return usageLimitTemplates.filter((template) =>
    allowedScopes.includes(
      template.values.scope_kind ?? "platform",
    ),
  );
}

export function formPreviewPolicy(
  form: PolicyFormValuesShape,
): UsageLimitPolicy {
  return {
    id: 0,
    scope_kind: form.scope_kind,
    scope_id:
      form.scope_kind === "platform"
        ? null
        : (parseOptionalInteger(form.scope_id) ?? null),
    allocation: form.allocation,
    window_seconds: parseOptionalInteger(form.window_seconds) ?? 18000,
    limit_usd: form.limit_usd.trim() || null,
    limit_requests: parseOptionalInteger(form.limit_requests) ?? null,
    limit_total_tokens: parseOptionalInteger(form.limit_total_tokens) ?? null,
    provider: form.provider.trim() || null,
    model: form.model.trim() || null,
    source: form.source === "any" ? null : form.source,
    enabled: form.enabled,
    enforcement_mode: form.enforcement_mode,
    description: form.description.trim() || null,
  };
}

export function toPayload(
  form: PolicyFormValuesShape,
): UsageLimitPolicyPayload {
  const scopeID =
    form.scope_kind === "platform"
      ? undefined
      : parseOptionalInteger(form.scope_id);
  const limitUsd = form.limit_usd.trim() || undefined;
  return {
    scope_kind: form.scope_kind,
    scope_id: scopeID,
    allocation: form.allocation,
    window_seconds: parseOptionalInteger(form.window_seconds) ?? 18000,
    limit_usd: limitUsd,
    limit_requests: parseOptionalInteger(form.limit_requests),
    limit_total_tokens: parseOptionalInteger(form.limit_total_tokens),
    provider: form.provider.trim() || undefined,
    model: form.model.trim() || undefined,
    source: form.source === "any" ? undefined : form.source,
    enabled: form.enabled,
    enforcement_mode: form.enforcement_mode,
    description: form.description.trim() || undefined,
  };
}
