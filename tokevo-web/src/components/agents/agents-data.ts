import { useCallback, useEffect, useRef, useState } from "react";
import type { BreakdownPage, BreakdownRow } from "@tokevo/analytics";
import { agentIdentityLabel } from "@tokevo/analytics";
import { type AgentAssignmentGroup, type AgentAssignments, apiKeyService } from "@/services/admin-service";
import { type UsageFigures, figuresFrom } from "@/components/people/people-data";

interface AgentsLoaded {
  data: AgentAssignments | null;
  loading: boolean;
  error: string | null;
  status: number | null;
  reload: () => void;
}

function errorText(e: unknown): string {
  if (e && typeof e === "object" && "message" in e) {
    const m = (e as { message?: unknown }).message;
    if (typeof m === "string" && m.trim()) return m;
  }
  return e instanceof Error ? e.message : "Something went wrong";
}

export function useAgentAssignments(scope: "me" | "org", orgId: number | null | undefined, enabled = true, includeInactive = false): AgentsLoaded {
  const [state, setState] = useState<{ data: AgentAssignments | null; loading: boolean; error: string | null; status: number | null }>({ data: null, loading: enabled, error: null, status: null });
  const [attempt, setAttempt] = useState(0);
  const generation = useRef(0);
  useEffect(() => {
    if (!enabled || !orgId) return;
    const gen = ++generation.current;
    setState((s) => ({ ...s, loading: true, error: null, status: null }));
    apiKeyService
      .listAgentAssignments(scope, { includeInactive })
      .then((data) => {
        if (gen === generation.current) setState({ data, loading: false, error: null, status: null });
      })
      .catch((e: unknown) => {
        if (gen !== generation.current) return;
        const status = e && typeof e === "object" && "status" in e ? Number((e as { status?: unknown }).status) : null;
        setState({ data: null, loading: false, error: errorText(e), status: Number.isFinite(status) ? status : null });
      });
    return () => {
      generation.current++;
    };
  }, [scope, orgId, enabled, includeInactive, attempt]);
  const reload = useCallback(() => setAttempt((n) => n + 1), []);
  return { ...state, reload };
}

export function inactiveKeyCount(group: Pick<AgentAssignmentGroup, "expired_keys" | "disabled_keys" | "revoked_keys"> | null | undefined): number {
  return group ? group.expired_keys + group.disabled_keys + group.revoked_keys : 0;
}

export function inactiveKeySummary(group: Pick<AgentAssignmentGroup, "expired_keys" | "disabled_keys" | "revoked_keys"> | null | undefined, formatCount: (n: number) => string = String): string {
  if (!group) return "";
  const parts: string[] = [];
  if (group.expired_keys) parts.push(`${formatCount(group.expired_keys)} expired`);
  if (group.disabled_keys) parts.push(`${formatCount(group.disabled_keys)} disabled`);
  if (group.revoked_keys) parts.push(`${formatCount(group.revoked_keys)} revoked`);
  return parts.join(" · ");
}

export function agentLabelFrom(assignments: AgentAssignments | null): (id: string) => string | undefined {
  const labels = new Map<string, string>();
  for (const g of assignments?.agents ?? []) labels.set(g.agent_id, g.label);
  for (const h of assignments?.historical ?? []) if (!labels.has(h.agent_id)) labels.set(h.agent_id, h.label);
  return (id) => (id === "none" ? "Unassigned" : labels.get(id) ?? agentIdentityLabel(id));
}

interface AgentRow {
  agentId: string;
  agentType: string;
  label: string;
  linkedKeys: number;
  expiredKeys: number;
  disabledKeys: number;
  revokedKeys: number;
  linkedOwners: number;
  figures: UsageFigures | null;
  hasCalls: boolean;
  retired: boolean;
  group?: AgentAssignmentGroup;
}

export function buildAgentRows(page: BreakdownPage | undefined, assignments: AgentAssignments | null, usageLoading: boolean): AgentRow[] {
  const usage = new Map<string, BreakdownRow>();
  for (const row of page?.rows ?? []) usage.set(row.key, row);
  const labelFor = agentLabelFrom(assignments);
  const rows: AgentRow[] = [];
  const seen = new Set<string>();
  const zero: UsageFigures = { requests: 0, tokens: 0, cost: 0 };
  for (const g of assignments?.agents ?? []) {
    seen.add(g.agent_id);
    const row = usage.get(g.agent_id);
    const figures = figuresFrom(row) ?? (usageLoading ? null : zero);
    rows.push({ agentId: g.agent_id, agentType: g.agent_type, label: g.label, linkedKeys: g.linked_keys, expiredKeys: g.expired_keys, disabledKeys: g.disabled_keys, revokedKeys: g.revoked_keys, linkedOwners: g.linked_owners, figures, hasCalls: (row?.request_count ?? 0) > 0, retired: false, group: g });
  }
  for (const row of page?.rows ?? []) {
    if (row.key === "none" || seen.has(row.key)) continue;
    seen.add(row.key);
    rows.push({ agentId: row.key, agentType: row.key.startsWith("custom:") ? "custom" : row.key, label: labelFor(row.key) ?? agentIdentityLabel(row.key), linkedKeys: 0, expiredKeys: 0, disabledKeys: 0, revokedKeys: 0, linkedOwners: 0, figures: figuresFrom(row), hasCalls: row.request_count > 0, retired: true });
  }
  rows.sort((a, b) => (b.figures?.cost ?? 0) - (a.figures?.cost ?? 0) || a.label.localeCompare(b.label));
  const unassignedRow = usage.get("none");
  const unassigned = assignments?.unassigned;
  rows.push({
    agentId: "none",
    agentType: "",
    label: "Unassigned",
    linkedKeys: unassigned?.linked_keys ?? 0,
    expiredKeys: unassigned?.expired_keys ?? 0,
    disabledKeys: unassigned?.disabled_keys ?? 0,
    revokedKeys: unassigned?.revoked_keys ?? 0,
    linkedOwners: unassigned?.linked_owners ?? 0,
    figures: figuresFrom(unassignedRow) ?? (usageLoading ? null : zero),
    hasCalls: (unassignedRow?.request_count ?? 0) > 0,
    retired: false,
    group: unassigned,
  });
  return rows;
}

export function sumRows(rows: AgentRow[]): UsageFigures {
  return rows.reduce<UsageFigures>((acc, r) => ({ requests: acc.requests + (r.figures?.requests ?? 0), tokens: acc.tokens + (r.figures?.tokens ?? 0), cost: acc.cost + (r.figures?.cost ?? 0) }), { requests: 0, tokens: 0, cost: 0 });
}
