import { useCallback, useMemo } from "react";
import { Link, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { ArrowLeft, ArrowUpRight } from "lucide-react";
import { Badge, Button, PageHeader } from "@tokevo/ui";
import {
  EmptyState,
  ErrorBanner,
  LivePill,
  InsightsMemberWorkspace,
  type InsightsGrain,
  type InsightsViewState,
  type RangePreset,
  localDayWindow,
  resolveWindow,
  useAnalyticsQuery,
} from "@tokevo/analytics";

import { AppShell } from "@/components/workspace/app-shell";
import { type AnalyticsSearch } from "@/components/analytics/analytics-search";
import { organizationRoleLabels } from "@/components/admin/people-model";
import { useOrgMembers } from "@/components/people/people-data";
import { searchAsStrings, tidySearch } from "@/lib/search-record";
import { memberInsightsSource, orgInsightsSource } from "@/services/insights-service";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { DetailModeToggle } from "@/components/workspace/detail-mode-toggle";
import { useInsightsAccess } from "./insights-access";
import { originOf, originSearch } from "./insights-search";

const RANGES: RangePreset[] = ["today", "week", "24h", "7d", "30d", "90d", "custom"];

function parseState(search: Record<string, string>): InsightsViewState {
  const range = RANGES.includes(search.range as RangePreset) ? (search.range as RangePreset) : "7d";
  return { range, start: search.start, end: search.end, grain: "day" as InsightsGrain, session: search.session, filters: {} };
}

function serializeState(state: InsightsViewState): Record<string, string> {
  const out: Record<string, string> = {};
  if (state.range !== "7d") out.range = state.range;
  if (state.range === "custom") {
    if (state.start) out.start = state.start;
    if (state.end) out.end = state.end;
  }
  if (state.session) out.session = state.session;
  return out;
}

export function InsightsMemberPage() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return (
    <AppShell contentWidth="wide">
      <ScopedMemberInsights key={`${userId}:${orgId}`} />
    </AppShell>
  );
}

function ScopedMemberInsights() {
  const params = useParams({ strict: false }) as { userId?: string };
  const memberId = Number(params.userId ?? 0);
  const rawSearch = useSearch({ strict: false }) as AnalyticsSearch;
  const search = useMemo(() => searchAsStrings(rawSearch), [rawSearch]);
  const navigate = useNavigate();
  const { activeOrg, authority, orgFeatures, identity, ready, featuresKnown, insightsOn, summariesOn } = useInsightsAccess();
  const depth = useUIPreferences((s) => s.detailMode);

  const members = useOrgMembers(authority.canViewDirectory ? activeOrg?.id : null, authority.canViewDirectory);
  const member = members.data?.find((m) => m.user_id === memberId);

  const state = useMemo(() => parseState(search), [search]);
  const window = useMemo(() => resolveWindow(state.range, state.start, state.end), [state.range, state.start, state.end]);
  const onStateChange = useCallback(
    (patch: Partial<InsightsViewState>) => {
      const next: InsightsViewState = { ...state, ...patch, filters: {} };
      void navigate({ to: "/insights/members/$userId", params: { userId: String(memberId) }, search: { ...originSearch(rawSearch), ...tidySearch(serializeState(next)) }, replace: true });
    },
    [state, navigate, memberId, rawSearch],
  );

  const available = ready && authority.canViewInsights && insightsOn && memberId > 0;
  const fallbackName = `Member ${memberId}`;
  const source = useMemo(() => (available ? memberInsightsSource(identity, { id: memberId, name: member?.name || member?.email || fallbackName }) : null), [available, identity, memberId, member?.name, member?.email, fallbackName]);
  const orgSource = useMemo(() => (available ? orgInsightsSource(identity, { orgName: activeOrg?.name }) : null), [available, identity, activeOrg?.name]);
  const firstPage = useAnalyticsQuery(
    source?.sessions ? `${source.key}|insights-name|${JSON.stringify(window)}` : null,
    (signal) => (source?.sessions ? source.sessions({ window, filters: {} }, { limit: 1 }, signal) : Promise.reject(new Error("unavailable"))),
    { scope: source?.key },
  );
  const fromSessions = firstPage.data?.sessions[0];
  const name = member?.name || member?.email || fromSessions?.user_name || fromSessions?.user_email || fallbackName;
  const email = member?.email || fromSessions?.user_email || "";
  const live = firstPage.data?.sessions.some((s) => s.live) ?? false;
  const back = originOf(rawSearch);
  const onDayClick = (date: string) => {
    const window = localDayWindow(date);
    if (window) onStateChange({ range: "custom", ...window, session: undefined });
  };

  return (
    <div className="min-w-0 space-y-6">
      <Button variant="link" size="sm" asChild className="px-0">
        <Link to={back.to} search={back.search}><ArrowLeft className="size-4" aria-hidden />{back.to === "/activities" ? "Back to Activities" : "Back to Insights"}</Link>
      </Button>
      <PageHeader
        as="h1"
        title={<span className="flex flex-wrap items-center gap-2">{name}{live ? <LivePill /> : null}</span>}
        description={[email, fromSessions?.team_name ?? (member?.role ? organizationRoleLabels[member.role] : undefined), activeOrg?.name].filter(Boolean).join(" · ")}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <DetailModeToggle />
            {member?.is_owner ? <Badge variant="secondary">Owner</Badge> : member ? <Badge variant="outline">{organizationRoleLabels[member.role] ?? member.role}</Badge> : null}
            {authority.canViewDirectory ? (
              <Button variant="outline" size="sm" asChild>
                <Link to="/people/members/$userId" params={{ userId: String(memberId) }}>Open in People<ArrowUpRight className="size-3.5" aria-hidden /></Link>
              </Button>
            ) : null}
          </div>
        }
      />
      {authority.rbacUnavailable ? <ErrorBanner message="Could not load your permissions, so Insights is unavailable until they are." onRetry={authority.retry} /> : null}
      {orgFeatures.error ? <ErrorBanner message="Could not check whether Insights is switched on for this organization." onRetry={orgFeatures.reload} /> : null}
      {source ? (
        <InsightsMemberWorkspace source={source} orgSource={orgSource ?? undefined} window={window} state={state} onStateChange={onStateChange} depth={depth} summaries={summariesOn} memberName={name} onDayClick={onDayClick} />
      ) : !ready ? (
        <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : !authority.canViewInsights ? (
        <EmptyState title="Insights is an administrator view" description="A member's coding-tool sessions are available to this organization's owners and administrators." />
      ) : !featuresKnown ? (
        orgFeatures.error ? null : <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : !insightsOn ? (
        <EmptyState title="Insights is switched off for this organization" description="A platform administrator can enable it under the organization's features in the platform console." />
      ) : (
        <EmptyState title="No such member" description="The address does not name a member of this organization." />
      )}
    </div>
  );
}
