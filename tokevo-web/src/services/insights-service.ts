import { createHttpInsightsSource, type InsightsSource } from "@tokevo/analytics";

import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import type { AnalyticsIdentity, AnalyticsTeamRef } from "@/services/analytics-service";

declare const TOKEVO_API_BASE_URL: string;

const API = TOKEVO_API_BASE_URL;

function identityKey(identity: AnalyticsIdentity): string {
  return `u${identity.userId}:o${identity.organizationId ?? 0}`;
}

export function myInsightsSource(identity: AnalyticsIdentity): InsightsSource {
  const source = createHttpInsightsSource({
    key: `insights:my:${identityKey(identity)}`,
    title: "Your sessions",
    description: "Your coding-tool sessions launched through Tokevo.",
    base: `${API}v1/usage/me/analytics`,
    fetchJson: fetchJsonWithAuth,
    filterKeys: ["model", "apiKeyId", "client"],
    supportsSessions: true,
  });
  const { members: _members, series: _series, insights: _insights, digest, ...mounted } = source;
  return { ...mounted, digest: digest ? (query, tzOffset, _regenerate, signal) => digest(query, tzOffset, false, signal) : undefined };
}

export function teamInsightsSource(identity: AnalyticsIdentity, team: AnalyticsTeamRef, opts: { admin: boolean; includeDescendants?: boolean } = { admin: true }): InsightsSource {
  return createHttpInsightsSource({
    key: `insights:org-team:${team.id}${opts.includeDescendants ? ":subtree" : ""}:${identityKey(identity)}`,
    extraParams: opts.includeDescendants ? { include_descendants: "true" } : undefined,
    title: team.name,
    description: `Sessions of ${team.name}'s members.`,
    base: `${API}v1/admin/active-org/usage/analytics`,
    fetchJson: fetchJsonWithAuth,
    filterKeys: ["model", "apiKeyId", "userId", "client"],
    supportsSessions: true,
    pinnedFilters: { teamId: String(team.id) },
  });
}

export function orgInsightsSource(identity: AnalyticsIdentity, opts: { admin?: boolean; orgName?: string } = {}): InsightsSource {
  const title = opts.orgName ?? "Organization";
  return createHttpInsightsSource({
    key: `insights:org-admin:${identityKey(identity)}`,
    title,
    description: `Who is coding through Tokevo across ${title}, and when.`,
    base: `${API}v1/admin/active-org/usage/analytics`,
    fetchJson: fetchJsonWithAuth,
    filterKeys: ["model", "apiKeyId", "userId", "teamId", "client"],
    supportsSessions: true,
  });
}

export function memberInsightsSource(identity: AnalyticsIdentity, member: { id: number; name: string }, _opts: { admin: boolean } = { admin: true }): InsightsSource {
  return createHttpInsightsSource({
    key: `insights:org-admin:member:${member.id}:${identityKey(identity)}`,
    title: member.name,
    description: `${member.name}'s coding-tool sessions.`,
    base: `${API}v1/admin/active-org/usage/analytics`,
    fetchJson: fetchJsonWithAuth,
    filterKeys: ["model", "apiKeyId"],
    supportsSessions: true,
    pinnedFilters: { userId: String(member.id) },
  });
}
