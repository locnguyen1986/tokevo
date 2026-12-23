import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { AnalyticsQuery, AnalyticsSource, BreakdownPage, BreakdownRow } from "@tokevo/analytics";
import { isAgentRow, parseNumber } from "@tokevo/analytics";
import {
  organizationActiveService,
  organizationTeamsService,
  type OrgTeam,
  type OrgTeamKind,
  type OrgTeamMember,
} from "@/services/admin-service";
import { analyticsTeamsService, type MyTeam } from "@/services/analytics-service";
import { agentService, type ManagedAgent } from "@/services/agent-service";
import { agentsByPrincipal } from "@/components/agents/managed-agents-model";

export interface Loaded<T> {
  data: T | null;
  loading: boolean;
  error: string | null;
  reload: () => void;
}

function errorText(e: unknown): string {
  if (e && typeof e === "object" && "message" in e) {
    const m = (e as { message?: unknown }).message;
    if (typeof m === "string" && m.trim()) return m;
  }
  return e instanceof Error ? e.message : "Something went wrong";
}

export function useLoaded<T>(load: () => Promise<T>, deps: unknown[], enabled = true): Loaded<T> {
  const [state, setState] = useState<{ data: T | null; loading: boolean; error: string | null }>({ data: null, loading: enabled, error: null });
  const [attempt, setAttempt] = useState(0);
  const generation = useRef(0);
  useEffect(() => {
    if (!enabled) return;
    const gen = ++generation.current;
    setState((s) => ({ ...s, loading: true, error: null }));
    load()
      .then((data) => {
        if (gen === generation.current) setState({ data, loading: false, error: null });
      })
      .catch((e: unknown) => {
        if (gen === generation.current) setState((s) => ({ ...s, loading: false, error: errorText(e) }));
      });
    return () => {
      generation.current++;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, attempt, enabled]);
  const reload = useCallback(() => setAttempt((n) => n + 1), []);
  return { ...state, reload };
}

export function useTeamsDirectory(orgId: number | null | undefined): Loaded<OrgTeam[]> {
  return useLoaded(() => organizationTeamsService.list().then((r) => (r.data ?? []).filter((t) => !t.archived)), [orgId], Boolean(orgId));
}

export function useTeamKinds(orgId: number | null | undefined): Loaded<OrgTeamKind[]> {
  return useLoaded(() => organizationTeamsService.listKinds().then((r) => (r.data ?? []).filter((k) => !k.archived)), [orgId], Boolean(orgId));
}

export function useOrgMembers(orgId: number | null | undefined, enabled = true): Loaded<OrganizationMember[]> {
  return useLoaded(() => organizationActiveService.listMembers().then((r) => r.data ?? []), [orgId], Boolean(orgId) && enabled);
}

export function useOrgAgentDirectory(orgId: number | null | undefined, enabled = true): Map<string, ManagedAgent> {
  const loaded = useLoaded(() => agentService.list(), [orgId], Boolean(orgId) && enabled);
  return useMemo(() => agentsByPrincipal(loaded.data, orgId), [loaded.data, orgId]);
}

export function useMyTeams(orgId: number | null | undefined): Loaded<MyTeam[]> {
  return useLoaded(() => analyticsTeamsService.myTeams().then((teams) => teams.filter((t) => t.organization_id === orgId)), [orgId], Boolean(orgId));
}

export function useTeamRoster(teamId: number | null, orgId: number | null | undefined, includeDescendants = false): Loaded<OrgTeamMember[]> {
  return useLoaded(() => organizationTeamsService.listMembers(teamId as number, { includeDescendants }).then((r) => r.data ?? []), [teamId, orgId, includeDescendants], teamId !== null && Boolean(orgId));
}

interface TeamRosters {
  byTeam: Record<number, Loaded<OrgTeamMember[]>>;
  invalidate: (teamId: number) => void;
}

export function useTeamRosters(teamIds: number[], orgId: number | null | undefined): TeamRosters {
  const [rosters, setRosters] = useState<Record<number, { data: OrgTeamMember[] | null; loading: boolean; error: string | null }>>({});
  const requested = useRef(new Set<number>());
  const wantedKey = teamIds.join(",");
  const [generation, setGeneration] = useState(0);
  const load = useCallback((teamId: number) => {
    setRosters((prev) => ({ ...prev, [teamId]: { data: prev[teamId]?.data ?? null, loading: true, error: null } }));
    organizationTeamsService
      .listMembers(teamId)
      .then((r) => setRosters((prev) => ({ ...prev, [teamId]: { data: r.data ?? [], loading: false, error: null } })))
      .catch((e: unknown) => setRosters((prev) => ({ ...prev, [teamId]: { data: prev[teamId]?.data ?? null, loading: false, error: errorText(e) } })));
  }, []);
  const invalidate = useCallback((teamId: number) => {
    requested.current.delete(teamId);
    setGeneration((g) => g + 1);
  }, []);
  useEffect(() => {
    for (const id of teamIds) {
      if (!requested.current.has(id)) {
        requested.current.add(id);
        load(id);
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [wantedKey, generation, load]);
  useEffect(() => {
    requested.current = new Set();
    setRosters({});
  }, [orgId]);
  const byTeam: Record<number, Loaded<OrgTeamMember[]>> = {};
  for (const id of teamIds) {
    const r = rosters[id] ?? { data: null, loading: true, error: null };
    byTeam[id] = { ...r, reload: () => load(id) };
  }
  return { byTeam, invalidate };
}

export function compareMembersByName(a: Pick<OrganizationMember, "name" | "email" | "user_id">, b: Pick<OrganizationMember, "name" | "email" | "user_id">): number {
  const la = (a.name || a.email || "").trim();
  const lb = (b.name || b.email || "").trim();
  if (!la || !lb) {
    if (la) return -1;
    if (lb) return 1;
    return a.user_id - b.user_id;
  }
  return la.localeCompare(lb, undefined, { sensitivity: "base" }) || a.user_id - b.user_id;
}

export function noUsageAttributedToAnyTeam(input: {
  canViewUsage: boolean;
  loading: boolean;
  failed: boolean;
  teamRequestCounts: number[];
  unattributedRequests: number;
  breakdownRows: number;
  breakdownTotal: number;
}): boolean {
  const { canViewUsage, loading, failed, teamRequestCounts, unattributedRequests } = input;
  if (!canViewUsage || loading || failed) return false;
  if (teamRequestCounts.length === 0 || unattributedRequests <= 0) return false;
  if (input.breakdownTotal > input.breakdownRows) return false;
  return teamRequestCounts.every((requests) => requests === 0);
}

export interface UsageFigures {
  requests: number;
  tokens: number;
  cost: number;
  lastActiveAt?: string;
}

export function figuresFrom(row: BreakdownRow | undefined): UsageFigures | null {
  if (!row) return null;
  return { requests: row.request_count, tokens: row.total_tokens, cost: parseNumber(row.estimated_cost_usd), lastActiveAt: row.last_active_at };
}

const USER_ROWS_LIMIT = 2000;

export async function allUserRows(source: AnalyticsSource, query: AnalyticsQuery, signal: AbortSignal): Promise<BreakdownPage> {
  const limit = 200;
  const first = await source.breakdown(query, "user", { sort: "cost", limit, offset: 0 }, signal);
  const rows = [...first.rows];
  for (let offset = limit; offset < Math.min(first.total, USER_ROWS_LIMIT); offset += limit) {
    const next = await source.breakdown(query, "user", { sort: "cost", limit, offset }, signal);
    rows.push(...next.rows);
    if (next.rows.length < limit) break;
  }
  return { ...first, rows };
}

export function indexBreakdown(page: BreakdownPage | undefined): Map<string, BreakdownRow> {
  const out = new Map<string, BreakdownRow>();
  for (const row of page?.rows ?? []) out.set(row.key, row);
  return out;
}

export function shareOf(part: number, whole: number): number | null {
  return whole > 0 ? part / whole : null;
}

export function usageInsight(figures: UsageFigures | null, share: number | null, scopeLabel: string): string {
  if (!figures) return "Usage not loaded";
  if (figures.requests === 0) return "No requests in this period";
  const parts: string[] = [];
  if (share !== null) parts.push(`${(share * 100).toFixed(share >= 0.1 ? 0 : 1)}% of ${scopeLabel} cost`);
  parts.push(`${formatUnitCost(figures)} per request`);
  return parts.join(" · ");
}

export function formatUnitCost(figures: UsageFigures): string {
  if (figures.requests === 0) return "—";
  const unit = figures.cost / figures.requests;
  return unit < 0.01 ? `$${unit.toFixed(4)}` : `$${unit.toFixed(2)}`;
}

export interface AgentEntry {
  kind: "agent";
  key: string;
  name: string;
  agentId?: string;
  row: BreakdownRow;
}

export function agentEntries(usageByUser: Map<string, BreakdownRow>, memberIds: Set<string>, agents?: Map<string, ManagedAgent>): AgentEntry[] {
  const out: AgentEntry[] = [];
  for (const [key, row] of usageByUser) {
    if (memberIds.has(key)) continue;
    const agent = agents?.get(key);
    if (!agent && !isAgentRow(row)) continue;
    out.push({ kind: "agent", key, name: agent?.name || row.label || `Agent ${key}`, agentId: agent?.id, row });
  }
  return out.sort((a, b) => parseNumber(b.row.estimated_cost_usd) - parseNumber(a.row.estimated_cost_usd) || a.name.localeCompare(b.name));
}
