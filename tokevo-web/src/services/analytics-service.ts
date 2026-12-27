import {
  type AnalyticsFilters,
  type AnalyticsSource,
  type BreakdownDimension,
  type FilterKey,
  createHttpAnalyticsSource,
} from "@tokevo/analytics";

import { ApiError, fetchJsonWithAuth, fetchWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const VALUE_DOCS =
  "https://github.com/locnguyen1986/tokevo/blob/main/tokevo-services/docs/reference/value-outcomes.md";
async function fetchBlobWithAuth(
  url: string,
  init?: RequestInit,
): Promise<Blob> {
  const res = await fetchWithAuth(url, { ...init });
  if (!res.ok) {
    throw new Error(`Export failed (${res.status})`);
  }
  return res.blob();
}

const API = TOKEVO_API_BASE_URL;

async function verifyOutcome(outcome: { id: number; revision: number }, status: "accepted" | "rejected" | "reverted"): Promise<void> {
  await fetchJsonWithAuth(`${API}v1/outcomes/${outcome.id}/verify`, {
    method: "POST",
    body: JSON.stringify({ expected_revision: outcome.revision, status, rubric_version: "manual-v1", reason: "Decided in Analytics" }),
  });
}

type KeyLabeler = (id: string) => string | undefined;

export interface AnalyticsIdentity {
  userId: string | number;
  organizationId?: number | null;
}

function identityKey(identity: AnalyticsIdentity): string {
  return `u${identity.userId}:o${identity.organizationId ?? 0}`;
}

function pinCacheKey(pinned: AnalyticsFilters): string {
  const parts = Object.entries(pinned)
    .filter(([, v]) => v !== undefined && v !== "")
    .map(([k, v]) => `${k}=${v}`)
    .sort();
  return parts.length ? `:${parts.join("&")}` : "";
}

export function meAnalyticsSource(
  identity: AnalyticsIdentity,
  keyLabel?: KeyLabeler,
  opts: { pinned?: AnalyticsFilters; agentLabel?: (id: string) => string | undefined } = {},
): AnalyticsSource {
  const pinned = opts.pinned ?? {};
  const pinKey = pinCacheKey(pinned);
  return createHttpAnalyticsSource({
    key: `me:${identityKey(identity)}${pinKey}`,
    title: "My usage",
    description: identity.organizationId
      ? "Your requests in the selected organization, across your API keys."
      : "Your requests across all organizations and API keys.",
    pinnedFilters: {
      ...(identity.organizationId ? { organizationId: String(identity.organizationId) } : {}),
      ...pinned,
    },
    base: `${API}v1/usage/me/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions: ["workload_class", "tag", "model", "provider", "api_key", "agent"],
    filterKeys: ["model", "provider", "apiKeyId", "agentId", "tag"],
    supportsRequests: true,
    labelFor: (dimension, key) => {
      if (dimension === "api_key") return keyLabel?.(key);
      if (dimension === "agent") return opts.agentLabel?.(key);
      return undefined;
    },
  });
}

export function pinnedOrgAnalyticsSource(
  identity: AnalyticsIdentity,
  pinned: AnalyticsFilters,
  opts: { admin: boolean; title: string; description?: string; agentLabel?: (id: string) => string | undefined; keyLabel?: KeyLabeler; includeDescendants?: boolean },
): AnalyticsSource {
  const pinKey = pinCacheKey(pinned) + (opts.includeDescendants ? ":subtree" : "");
  const pinnedKeys = new Set(Object.keys(pinned));
  const dimensions: BreakdownDimension[] = (["workload_class", "tag", "model", "provider", "api_key", "user", "team", "agent"] as BreakdownDimension[])
    .filter((d) => !(d === "user" && pinnedKeys.has("userId")) && !(d === "team" && pinnedKeys.has("teamId")) && !(d === "agent" && pinnedKeys.has("agentId")));
  const filterKeys: FilterKey[] = (["model", "provider", "apiKeyId", "userId", "teamId", "agentId", "tag"] as FilterKey[]).filter((k) => !pinnedKeys.has(k));
  return createHttpAnalyticsSource({
    key: `${opts.admin ? "org-admin" : "org-member"}:${identityKey(identity)}${pinKey}`,
    title: opts.title,
    description: opts.description,
    base: opts.admin
      ? `${API}v1/admin/active-org/usage/analytics`
      : `${API}v1/usage/active-org/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions,
    filterKeys,
    supportsRequests: opts.admin,
    supportsCostToServe: opts.admin,
    pinnedFilters: pinned,
    extraParams: opts.includeDescendants ? { include_descendants: "true" } : undefined,
    labelFor: (dimension, key) => {
      if (dimension === "api_key") return opts.keyLabel?.(key);
      if (dimension === "agent") return opts.agentLabel?.(key);
      return undefined;
    },
  });
}

export interface AnalyticsTeamRef {
  id: number;
  name: string;
}

export function pinnedTeamAnalyticsSource(
  identity: AnalyticsIdentity,
  team: AnalyticsTeamRef,
  pinned: AnalyticsFilters,
  opts: { title: string; description?: string },
): AnalyticsSource {
  const pinnedKeys = new Set(Object.keys(pinned));
  const dimensions: BreakdownDimension[] = (["workload_class", "tag", "model", "provider", "api_key", "user", "agent"] as BreakdownDimension[])
    .filter((d) => !(d === "user" && pinnedKeys.has("userId")) && !(d === "agent" && pinnedKeys.has("agentId")));
  const filterKeys: FilterKey[] = (["model", "provider", "apiKeyId", "userId", "agentId", "tag"] as FilterKey[]).filter((k) => !pinnedKeys.has(k));
  return createHttpAnalyticsSource({
    key: `team:${team.id}:${identityKey(identity)}${pinCacheKey(pinned)}`,
    title: opts.title,
    description: opts.description,
    base: `${API}v1/usage/teams/${team.id}/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions,
    filterKeys,
    supportsRequests: false,
    pinnedFilters: pinned,
  });
}

export function teamAnalyticsSource(
  identity: AnalyticsIdentity,
  team: AnalyticsTeamRef,
  opts: { admin: boolean; includeDescendants?: boolean },
): AnalyticsSource {
  const extraParams = opts.includeDescendants ? { include_descendants: "true" } : undefined;
  const subtreeKey = opts.includeDescendants ? ":subtree" : "";
  if (opts.admin) {
    return createHttpAnalyticsSource({
      key: `org-team:${team.id}${subtreeKey}:${identityKey(identity)}`,
      title: team.name,
      description: `Spend and requests attributed to ${team.name}.`,
      base: `${API}v1/admin/active-org/usage/analytics`,
      fetchJson: fetchJsonWithAuth,
      valueDocsHref: VALUE_DOCS,
      fetchBlob: fetchBlobWithAuth,
      dimensions: ["workload_class", "tag", "model", "provider", "api_key", "user", "agent"],
      filterKeys: ["model", "provider", "apiKeyId", "userId", "agentId", "tag"],
      supportsRequests: true,
      supportsCostToServe: true,
      pinnedFilters: { teamId: String(team.id) },
      extraParams,
    });
  }
  return createHttpAnalyticsSource({
    key: `team:${team.id}${subtreeKey}:${identityKey(identity)}`,
    title: team.name,
    description: `Spend and requests attributed to ${team.name}.`,
    base: `${API}v1/usage/teams/${team.id}/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions: ["workload_class", "tag", "model", "provider", "api_key", "user", "agent"],
    filterKeys: ["model", "provider", "apiKeyId", "userId", "agentId", "tag"],
    supportsRequests: false,
    extraParams,
  });
}

export function orgAnalyticsSource(
  identity: AnalyticsIdentity,
  opts: { admin: boolean; verify?: boolean; orgName?: string; agentLabel?: (id: string) => string | undefined; keyLabel?: KeyLabeler },
): AnalyticsSource {
  const title = opts.orgName ?? "Organization";
  return createHttpAnalyticsSource({
    key: `${opts.admin ? "org-admin" : "org-member"}:${identityKey(identity)}`,
    title,
    description: `Spend and requests across ${title}, by team, member, key, agent and model.`,
    base: opts.admin
      ? `${API}v1/admin/active-org/usage/analytics`
      : `${API}v1/usage/active-org/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions: [
      "workload_class",
      "tag",
      "model",
      "provider",
      "api_key",
      "user",
      "team",
      "agent",
    ],
    filterKeys: ["model", "provider", "apiKeyId", "userId", "teamId", "agentId", "tag"],
    supportsRequests: opts.admin,
    supportsCostToServe: opts.admin,
    verifyOutcome: opts.admin && opts.verify ? verifyOutcome : undefined,
    labelFor: (dimension, key) => {
      if (dimension === "api_key") return opts.keyLabel?.(key);
      if (dimension === "agent") return opts.agentLabel?.(key);
      return undefined;
    },
  });
}

export interface MyTeam {
  id: number;
  public_id: string;
  organization_id: number;
  name: string;
  slug: string;
  role: string;
  parent_id?: number | null;
  kind_key?: string;
  kind_label?: string;
  depth?: number;
  path_names?: string[];
  path_slug?: string;
}

export function teamPathLabel(team: { name: string; path_names?: string[] }): string {
  return team.path_names && team.path_names.length > 1 ? team.path_names.join(" / ") : team.name;
}

export const analyticsTeamsService = {
  myTeams: async (organizationId?: number): Promise<MyTeam[]> => {
    const res = await fetchJsonWithAuth<{ data: MyTeam[] }>(
      organizationId
        ? `${API}v1/usage/me/teams?organization_id=${organizationId}`
        : `${API}v1/usage/me/teams`,
    );
    return res.data ?? [];
  },
};

export async function orgMemberAnalyticsAvailable(): Promise<boolean> {
  try {
    const today = new Date().toISOString().slice(0, 10);
    await fetchJsonWithAuth(
      `${API}v1/usage/active-org/analytics/summary?start_date=${today}&end_date=${today}`,
    );
    return true;
  } catch (error) {
    if (error instanceof ApiError && error.status === 403) return false;
    throw error;
  }
}
