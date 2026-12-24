import { describeAllowedIps } from "@/components/profile/allowed-ips";
import type { BreakdownRow, ToolReport } from "@tokevo/analytics";
import { clientLabel, parseNumber } from "@tokevo/analytics";
import { ApiError } from "@tokevo/session/api-client";
import type { AgentCaptureMode, AgentEvent, ListAgentsResponse, ManagedAgent } from "@/services/agent-service";
import type { CaptureMode } from "@/services/capture-service";
import type { OrgTeam } from "@/services/admin-service";

export function isManagedAgentId(id: string): boolean {
  return /^sa_[0-9a-f]{8,}$/.test(id);
}

const AGENT_NAME_PATTERN = /^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$/;

export function agentNameError(raw: string): string | null {
  const name = raw.trim().toLowerCase();
  if (name.length < 3 || name.length > 40) return "Use 3 to 40 characters.";
  if (!AGENT_NAME_PATTERN.test(name) || name.includes("--")) {
    return "Use lowercase letters, numbers and single dashes, starting and ending with a letter or number.";
  }
  return null;
}

export const KEY_EXPIRY_OPTIONS = [
  { days: 30, label: "In 30 days" },
  { days: 90, label: "In 90 days" },
  { days: 365, label: "In 1 year" },
] as const;

export function agentErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case "name_taken":
        return "An agent with this name already exists in this organization. Pick another name.";
      case "invalid_name":
        return "Use 3 to 40 lowercase letters, numbers or dashes for the name.";
      case "invalid_description":
        return "Keep the purpose to 280 characters or fewer.";
      case "team_not_in_organization":
        return "That team is not in this organization. Pick another team.";
      case "permission_denied":
        return "Only organization owners and admins, or the owning team's owners and admins, can change this agent.";
      case "agent_unavailable":
        return "This agent is disabled. Enable it before creating a key.";
      case "revision_stale":
        return "Someone else changed this agent. Reload to see the latest version, then try again.";
      case "key_limit":
        return "This agent already holds 10 active keys. Revoke one before creating another.";
      case "issuance_rate":
        return "Too many keys were created in the last minute. Wait a moment and try again.";
      case "agent_not_found":
        return "This agent no longer exists in this organization.";
      case "invalid_expiry":
        return "Choose an expiry between 1 day and 1 year.";
      case "invalid_capture_mode":
        return "Choose Follow organization, Metadata only or Off for data capture.";
    }
    if (error.status === 403) return "You do not have access to agents in this organization.";
    if (error.message) return error.message;
  }
  return error instanceof Error && error.message ? error.message : "The request failed. Try again.";
}

export interface AgentAccess {
  canCreate: boolean;
  canManageOrg: boolean;
  teamIds: number[];
}

const NO_AGENT_ACCESS: AgentAccess = { canCreate: false, canManageOrg: false, teamIds: [] };

export function agentAccess(list: Pick<ListAgentsResponse, "can_manage" | "can_manage_org_agents" | "manageable_team_ids"> | null | undefined): AgentAccess {
  if (!list) return NO_AGENT_ACCESS;
  return { canCreate: list.can_manage, canManageOrg: list.can_manage_org_agents, teamIds: list.manageable_team_ids ?? [] };
}

export function ownerChoices(teams: OrgTeam[] | null | undefined, access: AgentAccess): { org: boolean; teams: OrgTeam[] } {
  const all = teams ?? [];
  return {
    org: access.canManageOrg,
    teams: access.canManageOrg ? all : all.filter((t) => access.teamIds.includes(t.internal_id)),
  };
}

export function usageReach(agent: Pick<ManagedAgent, "team_id">, orgUsage: boolean, teamIds: number[]): "org" | "team" | null {
  if (orgUsage) return "org";
  if (agent.team_id && teamIds.includes(agent.team_id)) return "team";
  return null;
}

export function managedByLabel(agent: Pick<ManagedAgent, "team_id">, ownerName: string): string {
  return agent.team_id
    ? `${ownerName}'s owners and admins, and organization owners and admins`
    : "Organization owners and admins";
}

interface AgentFilters {
  q: string;
  owner: string;
  status: string;
  capture?: string;
}

export function filterAgents(agents: ManagedAgent[], f: AgentFilters): ManagedAgent[] {
  const q = f.q.trim().toLowerCase();
  const capture = f.capture ?? "all";
  return agents.filter((a) => {
    if (q && !a.name.includes(q) && !a.description.toLowerCase().includes(q)) return false;
    if (f.owner === "org" && a.team_id) return false;
    if (f.owner !== "all" && f.owner !== "org" && String(a.team_id ?? "") !== f.owner) return false;
    if (f.status !== "all" && a.status !== f.status) return false;
    if (capture === "lowered" && agentCaptureMode(a) === "inherit") return false;
    if (capture !== "all" && capture !== "lowered" && agentCaptureMode(a) !== capture) return false;
    return true;
  });
}

export function agentCaptureMode(agent: Pick<ManagedAgent, "capture_mode">): AgentCaptureMode {
  return agent.capture_mode === "off" || agent.capture_mode === "metadata_only" ? agent.capture_mode : "inherit";
}

export const AGENT_CAPTURE_LABEL: Record<AgentCaptureMode, string> = {
  inherit: "Follow organization",
  metadata_only: "Metadata only",
  off: "Off",
};

export const AGENT_CAPTURE_OPTIONS: { value: AgentCaptureMode; hint: string }[] = [
  { value: "inherit", hint: "Recorded the way the organization's data capture is set." },
  { value: "metadata_only", hint: "Model, tokens, cost, timing, status and tags. No prompts or responses are stored." },
  { value: "off", hint: "Nothing about this agent's requests is recorded. Usage and billing still count." },
];

export function effectiveCapture(agentMode: AgentCaptureMode, orgMode: CaptureMode | null): CaptureMode {
  if (!orgMode || orgMode === "off" || agentMode === "off") return "off";
  if (agentMode === "metadata_only") return "metadata_only";
  return orgMode;
}

const CAPTURE_RANK: Record<CaptureMode, number> = { off: 0, metadata_only: 1, full: 2 };

export function capturesLessThanOrg(agentMode: AgentCaptureMode, orgMode: CaptureMode): boolean {
  return CAPTURE_RANK[effectiveCapture(agentMode, orgMode)] < CAPTURE_RANK[orgMode];
}

export function lowersCapture(from: AgentCaptureMode, to: AgentCaptureMode): boolean {
  const rank: Record<AgentCaptureMode, number> = { inherit: 2, metadata_only: 1, off: 0 };
  return rank[to] < rank[from];
}

interface AgentFigures {
  requests: number;
  tokens: number;
  cost: number;
  lastActiveAt?: string;
}

export function usageByAgent(agents: ManagedAgent[], rows: BreakdownRow[] | undefined): Map<string, AgentFigures> {
  const out = new Map<string, AgentFigures>();
  if (!rows) return out;
  const byPrincipal = new Map(rows.map((r) => [r.key, r]));
  for (const a of agents) {
    const row = byPrincipal.get(String(a.principal_user_id));
    out.set(a.id, row
      ? { requests: row.request_count, tokens: row.total_tokens, cost: parseNumber(row.estimated_cost_usd), lastActiveAt: row.last_active_at || undefined }
      : { requests: 0, tokens: 0, cost: 0 });
  }
  return out;
}

export function agentsByPrincipal(list: Pick<ListAgentsResponse, "organization_id" | "agents"> | null | undefined, orgId: number | null | undefined): Map<string, ManagedAgent> {
  const out = new Map<string, ManagedAgent>();
  if (!list || !orgId || list.organization_id !== orgId) return out;
  for (const a of list.agents) out.set(String(a.principal_user_id), a);
  return out;
}

export function sumFigures(figures: Iterable<AgentFigures>): AgentFigures {
  const total: AgentFigures = { requests: 0, tokens: 0, cost: 0 };
  for (const f of figures) {
    total.requests += f.requests;
    total.tokens += f.tokens;
    total.cost += f.cost;
  }
  return total;
}

export function ownerLabel(agent: Pick<ManagedAgent, "team_id">, teams: OrgTeam[] | null | undefined): string {
  if (!agent.team_id) return "Organization";
  const team = teams?.find((t) => t.internal_id === agent.team_id);
  if (!team) return `Team ${agent.team_id}`;
  return team.path_names?.length ? team.path_names.join(" / ") : team.name;
}

interface ClientSeen {
  client: string;
  label: string;
  requests: number;
  share: number;
}

export function clientsSeen(report: Pick<ToolReport, "tools" | "totals"> | null | undefined): ClientSeen[] {
  if (!report) return [];
  const total = report.totals.requests || report.tools.reduce((n, t) => n + t.requests, 0);
  return report.tools
    .filter((t) => t.requests > 0)
    .map((t) => ({ client: t.client, label: clientLabel(t.client), requests: t.requests, share: total > 0 ? t.requests / total : 0 }))
    .sort((a, b) => b.requests - a.requests || a.label.localeCompare(b.label));
}

export function expiringSoon(expiresAt: string, now = Date.now(), days = 14): boolean {
  const t = new Date(expiresAt).getTime();
  return Number.isFinite(t) && t > now && t - now <= days * 86_400_000;
}

export function describeAgentEvent(e: AgentEvent): string {
  const who = e.actor_name || "Someone";
  const d = (e.detail ?? {}) as Record<string, unknown>;
  const keyName = typeof d.key_name === "string" ? d.key_name : "";
  switch (e.action) {
    case "service_account.created":
      return `${who} created the agent${typeof d.first_key === "string" && d.first_key ? ` and key ${d.first_key}` : ""}.`;
    case "service_account.updated":
      return `${who} changed the agent's details.`;
    case "service_account.capture_mode_changed": {
      const label = (v: unknown) => AGENT_CAPTURE_LABEL[agentCaptureMode({ capture_mode: v as AgentCaptureMode })];
      return `${who} changed data capture from ${label(d.from)} to ${label(d.to)}.`;
    }
    case "service_account.disabled":
      return `${who} disabled the agent. Its keys stopped working.`;
    case "service_account.enabled":
      return `${who} enabled the agent.`;
    case "service_account.deleted":
      return `${who} deleted the agent and revoked its keys.`;
    case "service_account.key_created":
      return `${who} created key ${keyName || "(unnamed)"}.`;
    case "service_account.key_ips_changed":
      return `${who} changed where key ${keyName || "(unnamed)"} may be used: ${describeAllowedIps(Array.isArray(d.allowed_ips) ? d.allowed_ips.map(String) : []).toLowerCase()}.`;
    case "service_account.key_revoked":
      return `${who} revoked key ${keyName || "(unnamed)"}.`;
    case "service_account.mcp_token_created":
      return `${who} created MCP token ${typeof d.token_name === "string" && d.token_name ? d.token_name : "(unnamed)"}.`;
    case "service_account.mcp_token_revoked":
      return `${who} revoked MCP token ${typeof d.token_name === "string" && d.token_name ? d.token_name : "(unnamed)"}.`;
    default:
      return `${who}: ${e.action}`;
  }
}

export function currentAgent(written: ManagedAgent | null, fetched: ManagedAgent | null): ManagedAgent | null {
  return written && (!fetched || written.updated_at > fetched.updated_at) ? written : fetched;
}
