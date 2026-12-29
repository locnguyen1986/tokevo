import { useEffect, useState } from "react";
import { ChevronRight } from "lucide-react";
import { cn } from "../lib/cn";
import { formatCurrency, formatInt, formatRelative } from "../lib/format";
import { TableSkeleton } from "../components/states";
import { formatActive } from "./format";
import { LivePill, initials } from "./sessions-table";
import { matchesPerson } from "./filter-bar";
import { Sparkline } from "./sparkline";
import { STACK_ACTION, STACK_BODY, STACK_CELL, STACK_FIRST, STACK_ROW, STACK_TABLE, STACK_WIDE } from "./stacked";
import type { InsightsMember, InsightsMemberStats, InsightsMembersSort } from "./types";

export interface SilentMember extends InsightsMember {
  team_name?: string;
}

export interface PeopleTableProps {
  members: InsightsMemberStats[] | undefined;
  silent?: SilentMember[];
  workingOn?: boolean;
  onThemeClick?: (theme: string) => void;
  search?: string;
  theme?: string;
  depth: "simple" | "advanced";
  sort: InsightsMembersSort;
  onSortChange?: (sort: InsightsMembersSort) => void;
  onSelect?: (member: InsightsMember) => void;
  onDetails?: (member: InsightsMemberStats) => void;
  loading?: boolean;
  className?: string;
}

export type PeopleTab = "telemetry" | "silent";

const SORTS: { value: InsightsMembersSort; label: string }[] = [
  { value: "active", label: "Active time" },
  { value: "cost", label: "Cost" },
  { value: "prompts", label: "Prompts" },
  { value: "errors", label: "Errors" },
  { value: "last_seen", label: "Last seen" },
];

export function memberDisplayName(m: InsightsMember): string {
  return m.name || m.email || `User ${m.user_id}`;
}

export function changeCell(current: number, previous: number): { text: string; tone: "up" | "down" | "flat" | "new" } {
  if (previous <= 0) return current > 0 ? { text: "new", tone: "new" } : { text: "—", tone: "flat" };
  const ratio = (current - previous) / previous;
  if (Math.abs(ratio) < 0.005) return { text: "±0%", tone: "flat" };
  return { text: `${ratio > 0 ? "▲" : "▼"} ${Math.round(Math.abs(ratio) * 100)}%`, tone: ratio > 0 ? "up" : "down" };
}

export function PeopleSortControl({ sort, onSortChange, depth }: { sort: InsightsMembersSort; onSortChange: (s: InsightsMembersSort) => void; depth: "simple" | "advanced" }) {
  const options = depth === "advanced" ? SORTS : SORTS.filter((s) => s.value === "active" || s.value === "last_seen");
  return (
    <fieldset className="inline-flex overflow-hidden rounded-md border border-border p-0 text-xs">
      <legend className="sr-only">Sort people</legend>
      {options.map((o) => (
        <button key={o.value} type="button" onClick={() => onSortChange(o.value)} aria-pressed={sort === o.value} className={cn("px-2 py-1 border-r border-border last:border-r-0", sort === o.value ? "bg-primary/10 font-semibold text-primary" : "hover:bg-muted/60")}>{o.label}</button>
      ))}
    </fieldset>
  );
}

export function PeopleTabs({ tab, onTabChange, counts, className }: { tab: PeopleTab; onTabChange: (t: PeopleTab) => void; counts: { telemetry: number | undefined; silent: number }; className?: string }) {
  const tabs: { value: PeopleTab; label: string; count: number | undefined }[] = [
    { value: "telemetry", label: "With telemetry", count: counts.telemetry },
    { value: "silent", label: "No telemetry", count: counts.silent },
  ];
  return (
    <fieldset className={cn("inline-flex items-center gap-0.5 rounded-lg border-0 bg-muted/60 p-0.5 text-xs", className)}>
      <legend className="sr-only">People</legend>
      {tabs.map((t) => (
        <button
          key={t.value}
          type="button"
          aria-pressed={tab === t.value}
          data-testid={`insights-people-tab-${t.value}`}
          onClick={() => onTabChange(t.value)}
          className={cn("inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 font-medium transition-colors", tab === t.value ? "bg-background text-foreground shadow-sm" : "text-muted-foreground hover:text-foreground")}
        >
          {t.label}
          <span className={cn("rounded-full px-1.5 font-mono text-[10px] tabular-nums", tab === t.value ? "bg-muted text-foreground" : "bg-muted/80 text-muted-foreground")}>{t.count == null ? "…" : formatInt(t.count)}</span>
        </button>
      ))}
    </fieldset>
  );
}

export function SilentMembersGrid({ silent, total, onSelect, className }: { silent: SilentMember[]; total?: number; onSelect?: (member: InsightsMember) => void; className?: string }) {
  const n = total ?? silent.length;
  return (
    <div className={cn("px-4 py-3", className)} data-testid="insights-people-silent">
      <p className="mb-3 text-xs text-muted-foreground">
        <b className="font-semibold text-foreground">{formatInt(n)} {n === 1 ? "member" : "members"} sent no telemetry</b> in this range — not launched with <code className="rounded border border-border px-1 font-mono text-[10px]">tokevo launch</code>, or opted out. Missing telemetry is missing coverage, never zero work.
      </p>
      {silent.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">{n > 0 ? "Nobody here matches the search." : "Everyone on the roster sent telemetry."}</p>
      ) : (
        <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4" data-testid="insights-people-silent-grid">
          {silent.map((m) => {
            const name = memberDisplayName(m);
            const sub = [m.email && m.email !== name ? m.email : null, m.team_name ?? null].filter(Boolean).join(" · ");
            const inner = (
              <>
                <span className="grid size-7 shrink-0 place-items-center rounded-full border border-dashed border-border bg-muted/40 font-mono text-[10px] font-semibold text-muted-foreground" aria-hidden>{initials(name)}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{name}</span>
                  <span className="block truncate text-[11px] text-muted-foreground">{sub || "No team"}</span>
                </span>
                {onSelect ? <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden /> : null}
              </>
            );
            return (
              <li key={m.user_id} data-testid="insights-people-silent-row">
                {onSelect ? (
                  <button type="button" onClick={() => onSelect(m)} className="flex w-full items-center gap-2.5 rounded-lg border border-border bg-card px-3 py-2 text-left hover:bg-muted/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground">
                    {inner}
                  </button>
                ) : (
                  <div className="flex w-full items-center gap-2.5 rounded-lg border border-border bg-card px-3 py-2">{inner}</div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

export function PeopleTable({ members, silent = [], workingOn, onThemeClick, search, theme, depth, onSelect, onDetails, loading, className, tab: tabProp, onTabChange }: PeopleTableProps & { tab?: PeopleTab; onTabChange?: (t: PeopleTab) => void }) {
  const [tabState, setTabState] = useState<PeopleTab>("telemetry");
  const tab = tabProp ?? tabState;
  const setTab = onTabChange ?? setTabState;
  useEffect(() => {
    if (tab === "silent" && silent.length === 0 && !loading) setTab("telemetry");
  }, [tab, silent.length, loading, setTab]);
  if (loading && !members) return <TableSkeleton rows={6} className={className} />;
  const rows = (members ?? []).filter((m) => matchesPerson(search, m) && (!theme || (m.themes ?? []).includes(theme)));
  const silentRows = silent.filter((m) => matchesPerson(search, m));
  const advanced = depth === "advanced";
  const showWorkingOn = workingOn === true;
  const searching = Boolean(search?.trim()) || Boolean(theme);
  const colSpan = (advanced ? 7 : 4) + (showWorkingOn ? 1 : 0) + (onDetails ? 1 : 0) + 1;
  const showTabs = tabProp === undefined && silent.length > 0;
  if (tab === "silent") {
    return (
      <div className={cn("min-w-0", className)} data-testid="insights-people-table" data-depth={depth} data-tab="silent">
        {showTabs ? <div className="border-b border-border px-4 py-2"><PeopleTabs tab={tab} onTabChange={setTab} counts={{ telemetry: members?.length, silent: silent.length }} /></div> : null}
        <SilentMembersGrid silent={silentRows} total={silent.length} onSelect={onSelect} />
      </div>
    );
  }
  return (
    <div className={cn("min-w-0 overflow-x-auto", className)} data-testid="insights-people-table" data-depth={depth} data-tab="telemetry">
      {showTabs ? <div className="border-b border-border px-4 py-2"><PeopleTabs tab={tab} onTabChange={setTab} counts={{ telemetry: members?.length, silent: silent.length }} /></div> : null}
      <table role="table" className={STACK_TABLE}>
        <thead className="max-md:hidden">
          <tr className="border-b border-border text-left text-[11px] uppercase tracking-wider text-muted-foreground">
            <th className="px-3 py-2 font-semibold">Member</th>
            <th className="px-3 py-2 font-semibold">Daily</th>
            <th className="px-3 py-2 text-right font-semibold">Active</th>
            {advanced && <th className="px-3 py-2 text-right font-semibold">Sessions</th>}
            {advanced && <th className="px-3 py-2 text-right font-semibold">Prompts</th>}
            {advanced && <th className="px-3 py-2 text-right font-semibold">Cost</th>}
            {showWorkingOn && <th className="px-3 py-2 font-semibold">Working on</th>}
            <th className="px-3 py-2 font-semibold">Last seen</th>
            {onDetails && <th className="px-3 py-2" aria-hidden />}
            <th className="px-3 py-2" aria-hidden />
          </tr>
        </thead>
        <tbody role="rowgroup" className={STACK_BODY}>
          {rows.map((m) => {
            const name = memberDisplayName(m);
            const cost = formatCurrency(m.attributed_cost_usd);
            return (
              <tr
                key={m.user_id}
                role="row"
                data-testid="insights-people-row"
                tabIndex={onSelect ? 0 : undefined}
                onClick={onSelect ? () => onSelect(m) : undefined}
                onKeyDown={onSelect ? (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onSelect(m); } } : undefined}
                className={cn("border-b border-border last:border-b-0", STACK_ROW, onSelect && "cursor-pointer hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:outline-none")}
              >
                <td role="cell" className={cn("px-3 py-2.5 align-top max-md:py-1", STACK_FIRST)}>
                  <span className="flex items-center gap-2.5">
                    <span className="relative grid size-7 shrink-0 place-items-center rounded-full bg-muted font-mono text-[10px] font-semibold" aria-hidden>
                      {initials(name)}
                      {m.live && <span className="absolute -bottom-px -right-px size-2.5 rounded-full border-2 border-card bg-[var(--palette-green)]" />}
                    </span>
                    <span className="min-w-0">
                      <span className="block truncate font-medium">{name}</span>
                      <span className="block truncate text-[11px] text-muted-foreground">{m.team_name || (m.team_id == null ? "No team" : "")}{m.live ? <span className="ml-1 font-semibold text-[var(--palette-green)]">· live</span> : null}</span>
                    </span>
                  </span>
                </td>
                <td role="cell" data-label="Daily" className={cn("px-3 py-2.5 align-top", STACK_CELL)}><Sparkline values={m.daily_active_seconds} live={m.live} title={`${name}: active time per day`} /></td>
                <td role="cell" data-label="Active" className={cn("px-3 py-2.5 text-right font-medium align-top", STACK_CELL)}>{formatActive(m.active_seconds)}</td>
                {advanced && <td role="cell" data-label="Sessions" className={cn("px-3 py-2.5 text-right align-top", STACK_CELL)}>{formatInt(m.sessions)}</td>}
                {advanced && <td role="cell" data-label="Prompts" className={cn("px-3 py-2.5 text-right align-top", STACK_CELL)}>{formatInt(m.prompts)}</td>}
                {advanced && <td role="cell" data-label="Cost" className={cn("px-3 py-2.5 text-right whitespace-nowrap align-top", STACK_CELL)} title={m.attribution_overlapping ? "Metered cost, upper bound: some sessions were matched by time window and overlapped on one key" : "Gateway-metered cost of the requests linked to this member's sessions"}><span>{cost}{m.attribution_overlapping ? <span className="ml-0.5 text-[10px] text-muted-foreground">*</span> : null}</span></td>}
                {showWorkingOn && (
                  <td role="cell" className={cn("w-full px-3 py-2.5 text-[13px] leading-relaxed align-top md:min-w-[360px] max-md:py-1", STACK_WIDE)} data-testid="insights-working-on">
                    {m.working_on ? <span className="line-clamp-2" title={m.working_on}>{m.working_on}</span> : <span className="text-muted-foreground">{m.sessions > 0 ? "Not summarised yet" : "—"}</span>}
                    {m.themes && m.themes.length > 0 ? (
                      <span className="mt-1.5 flex flex-wrap gap-1">
                        {m.themes.slice(0, 4).map((t) =>
                          onThemeClick ? (
                            <button key={t} type="button" onClick={(e) => { e.stopPropagation(); onThemeClick(t); }} aria-pressed={theme === t} className={cn("rounded-full border border-border px-2 py-px text-[11px] hover:bg-muted", theme === t ? "border-primary/50 bg-primary/10 font-medium text-primary" : "bg-muted/40 text-foreground/80")} title={`Show everyone working on ${t}`}>{t}</button>
                          ) : (
                            <span key={t} className="rounded-full border border-border bg-muted/40 px-2 py-px text-[11px] text-foreground/80">{t}</span>
                          ),
                        )}
                      </span>
                    ) : null}
                  </td>
                )}
                <td role="cell" data-label="Last seen" className={cn("px-3 py-2.5 text-xs whitespace-nowrap align-top", STACK_CELL)}>{m.live ? <LivePill /> : <span className="text-muted-foreground" title={m.last_seen_at}>{formatRelative(m.last_seen_at)}</span>}</td>
                {onDetails && (
                  <td role="cell" className={cn("px-3 py-2.5 text-right align-top", STACK_ACTION)}>
                    <button
                      type="button"
                      data-testid="insights-people-details"
                      onClick={(e) => { e.stopPropagation(); onDetails(m); }}
                      onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); e.stopPropagation(); onDetails(m); } }}
                      className="rounded-md border border-border px-2 py-1 text-xs font-medium whitespace-nowrap hover:bg-muted/60 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground"
                    >
                      Details
                    </button>
                  </td>
                )}
                <td role="cell" className="px-3 py-2.5 text-muted-foreground align-top max-md:hidden"><ChevronRight className="size-4" aria-hidden /></td>
              </tr>
            );
          })}
          {!loading && rows.length === 0 ? (
            <tr className="max-md:block"><td colSpan={colSpan} className="max-md:block px-3 py-8 text-center text-sm text-muted-foreground">{theme ? `Nobody's summarised work in this range is about “${theme}”.` : searching ? `Nobody with telemetry matches “${search?.trim()}”.` : "No sessions in this range."}</td></tr>
          ) : null}
        </tbody>
      </table>
    </div>
  );
}
