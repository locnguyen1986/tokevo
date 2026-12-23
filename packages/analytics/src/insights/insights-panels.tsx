import { useState } from "react";
import { ErrorBanner, Panel } from "../components/states";
import { formatCurrency, formatInt } from "../lib/format";
import { BarList } from "./bars";
import { formatActive } from "./format";
import type { InsightsMemberStats, InsightsTeamStat } from "./types";

// Advanced-depth panels. Every list is one series in one hue; the figures on
// the right carry the values, the bar carries the first.

export function ByTeamPanel({ teams, loading, error, onRetry, onTeamClick, depth }: { teams: InsightsTeamStat[] | undefined; loading?: boolean; error?: boolean; onRetry?: () => void; onTeamClick?: (team: InsightsTeamStat) => void; depth: "simple" | "advanced" }) {
  const rows = (teams ?? []).map((t) => ({
    key: t.team_id == null ? "none" : String(t.team_id),
    label: t.team_name || "No team",
    hint: `${formatInt(t.members_with_telemetry)} ${t.members_with_telemetry === 1 ? "member" : "members"}`,
    value: t.active_seconds,
    figures: depth === "advanced" ? [formatActive(t.active_seconds), formatCurrency(t.attributed_cost_usd)] : [formatActive(t.active_seconds)],
    onClick: onTeamClick && t.team_id != null ? () => onTeamClick(t) : undefined,
  }));
  return (
    <Panel title="By team" description={depth === "advanced" ? "Active hours · metered cost · members with telemetry" : "Active hours · members with telemetry"} data-testid="insights-by-team">
      {error && !teams ? <ErrorBanner message="Could not load the teams." onRetry={onRetry} /> : loading && !teams ? <div className="h-28 animate-pulse rounded-md bg-muted" aria-hidden /> : <BarList rows={rows} columns={depth === "advanced" ? 2 : 1} />}
    </Panel>
  );
}

/** How many people By member lists before "Show all". */
const BY_MEMBER_ROWS = 10;

/**
 * Active time per person, most active first — By team's bars one level down.
 * It reads the People table's rows (no extra request); a row opens the person
 * in the side panel.
 */
export function ByMemberPanel({ members, loading, onMemberClick, depth }: { members: InsightsMemberStats[] | undefined; loading?: boolean; onMemberClick?: (member: InsightsMemberStats) => void; depth: "simple" | "advanced" }) {
  const [all, setAll] = useState(false);
  const ranked = [...(members ?? [])].sort((a, b) => b.active_seconds - a.active_seconds || a.user_id - b.user_id);
  const shown = all ? ranked : ranked.slice(0, BY_MEMBER_ROWS);
  const rows = shown.map((m) => ({
    key: String(m.user_id),
    label: m.name || m.email || `User ${m.user_id}`,
    hint: m.team_name || "No team",
    value: m.active_seconds,
    figures: depth === "advanced" ? [formatActive(m.active_seconds), formatCurrency(m.attributed_cost_usd)] : [formatActive(m.active_seconds)],
    onClick: onMemberClick ? () => onMemberClick(m) : undefined,
  }));
  return (
    <Panel title="By member" description={depth === "advanced" ? "Active hours · metered cost · most active first" : "Active hours · most active first"} data-testid="insights-by-member">
      {loading && !members ? (
        <div className="h-28 animate-pulse rounded-md bg-muted" aria-hidden />
      ) : (
        <>
          <BarList rows={rows} columns={depth === "advanced" ? 2 : 1} emptyText="Nobody sent telemetry in this range." />
          {ranked.length > BY_MEMBER_ROWS ? (
            <button type="button" onClick={() => setAll((v) => !v)} className="mt-2 text-xs font-medium text-primary hover:underline" data-testid="insights-by-member-toggle">
              {all ? "Show the top 10" : `Show all ${formatInt(ranked.length)}`}
            </button>
          ) : null}
        </>
      )}
    </Panel>
  );
}
