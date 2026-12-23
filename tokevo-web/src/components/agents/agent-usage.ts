import type { AnalyticsSource } from "@tokevo/analytics";
import type { ManagedAgent } from "@/services/agent-service";
import { pinnedOrgAnalyticsSource, pinnedTeamAnalyticsSource, type AnalyticsIdentity } from "@/services/analytics-service";

export function agentUsageSource(identity: AnalyticsIdentity, agent: Pick<ManagedAgent, "name" | "principal_user_id" | "team_id">, reach: "org" | "team" | null, teamName?: string): AnalyticsSource | null {
  const pinned = { userId: String(agent.principal_user_id) };
  const description = `Requests made with ${agent.name}'s keys.`;
  if (reach === "org") return pinnedOrgAnalyticsSource(identity, pinned, { admin: true, title: agent.name, description });
  if (reach === "team" && agent.team_id) return pinnedTeamAnalyticsSource(identity, { id: agent.team_id, name: teamName ?? `Team ${agent.team_id}` }, pinned, { title: agent.name, description });
  return null;
}
