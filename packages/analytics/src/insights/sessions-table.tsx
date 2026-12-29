import type React from "react";
import { cn } from "../lib/cn";
import { formatCurrency, formatDateTime, formatDuration, formatInt, formatRelative } from "../lib/format";
import { TableSkeleton } from "../components/states";
import { matchesPerson } from "./filter-bar";
import { STACK_ACTION, STACK_BODY, STACK_CELL, STACK_FIRST, STACK_ROW, STACK_TABLE } from "./stacked";
import type { InsightsLinkQuality, InsightsSession, InsightsSessionSource } from "./types";

export const CLIENT_LABELS: Record<string, string> = {
  "claude-code": "Claude Code",
  "claude-cowork": "Claude Cowork",
  "codex-cli": "Codex CLI",
  "codex-app": "Codex App",
  opencode: "OpenCode",
  copilot: "Copilot CLI",
  droid: "Droid",
  "oh-my-pi": "Oh My Pi",
  pi: "Pi",
  "deepseek-harness": "DeepSeek Harness",
  "jan-agent": "Jan Agent",
  unknown: "Unknown client",
};

export function clientLabel(client: string): string {
  return CLIENT_LABELS[client] ?? client;
}

export function sessionDisplayName(s: Pick<InsightsSession, "user_name" | "user_email" | "user_id">): string {
  return s.user_name || s.user_email || `User ${s.user_id}`;
}

export function shortModel(model: string): string {
  return model.includes("/") ? model.slice(model.lastIndexOf("/") + 1) : model;
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[parts.length - 1][0]).toUpperCase();
}

export const LINK_QUALITY_LABELS: Record<InsightsLinkQuality, string> = {
  request: "metered",
  session: "metered",
  launch: "metered",
  window: "window",
  none: "client-reported",
};

export function linkQualityOf(s: Pick<InsightsSession, "link_quality" | "attribution">): InsightsLinkQuality {
  return s.link_quality ?? s.attribution?.method ?? "none";
}

export function linkQualityExplanation(tier: InsightsLinkQuality, overlapping = false): string {
  switch (tier) {
    case "request":
      return "joined on the upstream request id";
    case "session":
      return "joined on the client session id the agent sent with its requests";
    case "launch":
      return "joined on the launch id from tokevo launch";
    case "window":
      return overlapping
        ? "matched by owner, key and time window; another session on the same key overlapped, so this is an upper bound"
        : "matched by owner, key and time window";
    default:
      return "no metered requests were found";
  }
}

export function costTag(s: Pick<InsightsSession, "link_quality" | "attribution">): string {
  const tier = linkQualityOf(s);
  return tier === "window" && s.attribution.overlapping ? "window*" : LINK_QUALITY_LABELS[tier];
}

export function SourceBadge({ source, className }: { source: InsightsSessionSource | undefined; className?: string }) {
  if (source !== "api") return null;
  return (
    <span
      data-testid="insights-source-badge"
      title="Request-derived: no client telemetry was received for this work, so the session was built from the gateway's metered requests. A new session starts after 30 minutes without a request."
      className={cn("inline-flex items-center rounded border border-dashed border-border px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground", className)}
    >
      request-derived
    </span>
  );
}

export function LivePill({ className, label = "live" }: { className?: string; label?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full bg-[var(--palette-green)]/15 px-2 py-0.5 text-[11px] font-semibold text-foreground", className)}>
      <span className="size-1.5 rounded-full bg-[var(--palette-green)] motion-safe:animate-pulse" aria-hidden />
      {label}
    </span>
  );
}

function LinesBar({ added, removed }: { added: number; removed: number }) {
  const total = added + removed;
  const width = total === 0 ? 0 : Math.max(6, Math.min(72, Math.round(Math.log10(total + 1) * 24)));
  return (
    <span className="inline-flex items-center gap-2">
      <span className="inline-block h-3 w-[72px] overflow-hidden rounded-sm bg-muted" aria-hidden>
        <span className="block h-full rounded-sm bg-primary/60" style={{ width: `${width}px` }} />
      </span>
      <span className="font-mono text-xs text-muted-foreground tabular-nums">+{formatInt(added)} −{formatInt(removed)}</span>
    </span>
  );
}

export interface SessionsTableProps {
  sessions: InsightsSession[] | undefined;
  loading?: boolean;
  selectedId?: string | null;
  onSelect?: (session: InsightsSession) => void;
  onMemberSelect?: (session: InsightsSession) => void;
  hideMember?: boolean;
  search?: string;
  className?: string;
}

export function SessionsTable({ sessions, loading, selectedId, onSelect, onMemberSelect, hideMember, search, className }: SessionsTableProps) {
  if (loading && !sessions) return <TableSkeleton rows={6} className={className} />;
  const rows = (sessions ?? []).filter((s) => matchesPerson(search, { name: s.user_name, email: s.user_email }));
  return (
    <div className={cn("min-w-0 overflow-x-auto", className)} data-testid="insights-sessions-table">
      <table role="table" className={STACK_TABLE}>
        <thead className="max-md:hidden">
          <tr className="border-b border-border text-left text-[11px] uppercase tracking-wider text-muted-foreground">
            {!hideMember && <th className="px-3 py-2 font-semibold">Member</th>}
            <th className="px-3 py-2 font-semibold">Client</th>
            <th className="px-3 py-2 font-semibold">Repository</th>
            <th className="px-3 py-2 font-semibold">Started</th>
            <th className="px-3 py-2 font-semibold">Duration</th>
            <th className="px-3 py-2 text-right font-semibold">Prompts</th>
            <th className="px-3 py-2 text-right font-semibold">API calls</th>
            <th className="px-3 py-2 font-semibold">Lines changed</th>
            <th className="px-3 py-2 text-right font-semibold">Commits</th>
            <th className="px-3 py-2 text-right font-semibold">Cost</th>
            {onSelect && <th className="px-3 py-2" aria-hidden />}
          </tr>
        </thead>
        <tbody role="rowgroup" className={STACK_BODY}>
          {rows.map((s) => {
            const name = sessionDisplayName(s);
            const selected = s.id === selectedId;
            return (
              <tr
                key={s.id}
                role="row"
                data-testid="insights-session-row"
                aria-selected={selected}
                className={cn("border-b border-border last:border-b-0", STACK_ROW, selected && "bg-muted")}
              >
                {!hideMember && (
                  <td role="cell" className={cn("px-3 py-2.5 max-md:py-1", STACK_FIRST)}>
                    <MemberCell name={name} onClick={onMemberSelect ? () => onMemberSelect(s) : undefined}>
                      <span className="relative grid size-6 shrink-0 place-items-center rounded-full bg-muted font-mono text-[10px] font-semibold" aria-hidden>
                        {initials(name)}
                        {s.live && <span className="absolute -bottom-px -right-px size-2 rounded-full border-2 border-card bg-[var(--palette-green)]" />}
                      </span>
                      <span className="min-w-0">
                        <span className="block truncate font-medium">{name}</span>
                        {s.team_name ? <span className="block truncate text-[11px] text-muted-foreground">{s.team_name}</span> : null}
                      </span>
                    </MemberCell>
                  </td>
                )}
                <td role="cell" data-label="Client" className={cn("px-3 py-2.5 whitespace-nowrap", STACK_CELL)}>
                  <span className="min-w-0 max-md:truncate">
                    <span className="rounded border border-border px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground">{clientLabel(s.client)}</span>
                    <SourceBadge source={s.source} className="ml-1.5" />
                    {s.models.length > 0 ? <span className="ml-2 text-xs text-muted-foreground">{s.models.length === 1 ? s.models[0] : `${s.models.length} models`}</span> : null}
                  </span>
                </td>
                <td role="cell" data-label="Repository" className={cn("px-3 py-2.5 whitespace-nowrap text-muted-foreground", STACK_CELL)}>{s.repository || "—"}</td>
                <td role="cell" data-label="Started" className={cn("px-3 py-2.5 whitespace-nowrap", STACK_CELL)} title={formatDateTime(s.started_at)}>{formatRelative(s.started_at)}</td>
                <td role="cell" data-label="Duration" className={cn("px-3 py-2.5 whitespace-nowrap", STACK_CELL)}>
                  <span>{formatDuration(s.duration_seconds * 1000)}{s.live ? <LivePill className="ml-2" /> : null}</span>
                </td>
                <td role="cell" data-label="Prompts" className={cn("px-3 py-2.5 text-right", STACK_CELL)}>{formatInt(s.prompts)}</td>
                <td role="cell" data-label="API calls" className={cn("px-3 py-2.5 text-right", STACK_CELL)}>{formatInt(s.api_requests)}</td>
                <td role="cell" data-label="Lines changed" className={cn("px-3 py-2.5 whitespace-nowrap", STACK_CELL)}><LinesBar added={s.lines_added} removed={s.lines_removed} /></td>
                <td role="cell" data-label="Commits" className={cn("px-3 py-2.5 text-right", STACK_CELL)}>{formatInt(s.commits)}</td>
                <td role="cell" data-label="Cost" className={cn("px-3 py-2.5 text-right whitespace-nowrap", STACK_CELL)} title={attributionTitle(s)}>
                  <span>
                    {linkQualityOf(s) === "none" ? formatCurrency(s.reported_cost_usd) : formatCurrency(meteredCost(s))}
                    <span className="ml-1 text-[10px] text-muted-foreground">{costTag(s)}</span>
                  </span>
                </td>
                {onSelect && (
                  <td role="cell" className={cn("px-3 py-2.5 text-right", STACK_ACTION)}>
                    <button
                      type="button"
                      data-testid="insights-session-details"
                      aria-pressed={selected}
                      onClick={() => onSelect(s)}
                      className={cn("rounded-md border border-border px-2 py-1 text-xs font-medium whitespace-nowrap hover:bg-muted/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground", selected && "bg-foreground text-background hover:bg-foreground")}
                    >
                      {selected ? "Close" : "Details"}
                    </button>
                  </td>
                )}
              </tr>
            );
          })}
          {!loading && rows.length === 0 ? (
            <tr className="max-md:block">
              <td colSpan={(hideMember ? 9 : 10) + (onSelect ? 1 : 0)} className="px-3 py-8 text-center text-sm text-muted-foreground max-md:block">{search?.trim() ? `No sessions on this page match “${search.trim()}”.` : "No sessions in this range."}</td>
            </tr>
          ) : null}
        </tbody>
      </table>
    </div>
  );
}

function MemberCell({ name, onClick, children }: { name: string; onClick?: () => void; children: React.ReactNode }) {
  const cls = "flex items-center gap-2 text-left";
  if (!onClick) return <span className={cls}>{children}</span>;
  return (
    <button type="button" onClick={onClick} title={`Open ${name}'s page`} data-testid="insights-session-member" className={cn(cls, "rounded-md -mx-1 px-1 py-0.5 hover:bg-muted/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground [&_.member-name]:hover:underline")}>
      {children}
    </button>
  );
}

export function meteredCost(s: Pick<InsightsSession, "metered_cost_usd" | "attribution">): string | number {
  return s.metered_cost_usd ?? s.attribution.usage_cost_usd;
}

export function meteredTokens(s: InsightsSession): number {
  if (s.metered_input_tokens == null) return s.attribution.tokens;
  return s.metered_input_tokens + s.metered_output_tokens + s.metered_cache_read_tokens + s.metered_cache_creation_tokens;
}

export function attributionTitle(s: InsightsSession): string {
  const tier = linkQualityOf(s);
  const reported = `Client reported ${formatCurrency(s.reported_cost_usd)}.`;
  if (tier === "none") {
    return `${reported} No metered requests were found for this session, so the client-reported figure is shown.`;
  }
  const requests = s.metered_requests ?? s.attribution.requests;
  return `Metered by the gateway between ${formatDateTime(s.started_at)} and ${formatDateTime(s.last_seen_at)}: ${formatInt(requests)} requests, ${formatInt(meteredTokens(s))} tokens, ${formatCurrency(meteredCost(s))}. Requests were ${linkQualityExplanation(tier, s.attribution.overlapping)}. ${reported}`;
}
