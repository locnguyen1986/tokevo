import { useMemo, useState, type ReactNode } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { ArrowRight, Radio } from "lucide-react";
import { Button, PageHeader } from "@tokevo/ui";
import {
  BarList,
  DigestPanel,
  EmptyState,
  ErrorBanner,
  KpiTile,
  LIVE_REFRESH_MS,
  LivePill,
  LiveNowStrip,
  Panel,
  ReconciliationPanel,
  SummaryStateNote,
  deltaOf,
  formatCount,
  formatCurrency,
  formatInt,
  formatPercent,
  parseNumber,
  queryKey,
  useAnalyticsQuery,
  useDigest,
  type AnalyticsQuery,
  type InsightsSession,
} from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { ProjectBreakdownSheet } from "@/components/projects/project-breakdown";
import { signedCurrency, weekLabel, weekWindow } from "@/components/projects/project-model";
import { Movers, WeekBudgets, WeekEmails } from "@/components/projects/week-parts";
import { DetailModeToggle } from "@/components/workspace/detail-mode-toggle";
import type { SearchRecord } from "@/lib/search-record";
import { orgAnalyticsSource } from "@/services/analytics-service";
import { orgInsightsSource } from "@/services/insights-service";
import { projectService, type Project, type ProjectCosts, type WeekSummary } from "@/services/project-service";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { useInsightsAccess, type InsightsAccess } from "./insights-access";
import { pullRequests, weekHeadline, weekReason, weekSignals, type Signal } from "./insights-model";
import { activitySearch, reportSearch } from "./insights-search";
import { InsightsViewTabs } from "./insights-tabs";
import { useLiveSessions } from "./use-live-sessions";

const RESULTS_GUIDE = "https://github.com/locnguyen1986/tokevo/blob/main/tokevo-services/docs/reference/value-outcomes.md";
const SHOWN_PROJECTS = 5;

export function InsightsOverviewPage({ search }: { search: SearchRecord }) {
  const access = useInsightsAccess();
  const { activeOrg, authority } = access;
  return (
    <div className="min-w-0 space-y-6">
      <PageHeader
        as="h1"
        title="Insights"
        description={`What the AI work of ${activeOrg?.name ?? "your organization"} cost last week, and what it was for.`}
        actions={<DetailModeToggle />}
      />
      <InsightsViewTabs active="overview" search={search} captureOn={access.captureOn} />
      {authority.rbacUnavailable ? <ErrorBanner message="Could not load your permissions, so Insights is unavailable until they are." onRetry={authority.retry} /> : null}
      {!access.ready || !activeOrg ? (
        authority.rbacUnavailable ? null : <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : authority.canAdminister ? (
        <Week access={access} orgId={activeOrg.id} />
      ) : (
        <EmptyState title="Insights is an administrator view" description="Costs, results and activity are available to this organization's owners and administrators. Your own projects are on the Projects page." />
      )}
    </div>
  );
}

function Week({ access, orgId }: { access: InsightsAccess; orgId: number }) {
  const week = useLoaded(() => projectService.week(), [orgId]);
  if (week.error) return <ErrorBanner message={`Could not load the week: ${week.error}`} onRetry={week.reload} />;
  if (!week.data) return <p role="status" className="text-sm text-muted-foreground">Loading the week…</p>;
  return <Overview access={access} orgId={orgId} week={week.data} />;
}

function Overview({ access, orgId, week }: { access: InsightsAccess; orgId: number; week: WeekSummary }) {
  const { identity, activeOrg, insightsOn, summariesOn } = access;
  const advanced = useUIPreferences((s) => s.detailMode) === "advanced";
  const navigate = useNavigate();
  const window = useMemo(() => weekWindow(week), [week]);
  const query = useMemo<AnalyticsQuery>(() => ({ window, filters: {} }), [window]);
  const reports = useMemo(() => orgAnalyticsSource(identity, { admin: true }), [identity]);
  const sessions = useMemo(() => orgInsightsSource(identity, { orgName: activeOrg?.name }), [identity, activeOrg?.name]);
  const costs = useLoaded(() => projectService.costs(window), [orgId, window.start, window.end], week.projects > 0);
  const value = useAnalyticsQuery(queryKey(reports.key, "value", query), (signal) => reports.value!(query, signal));
  const waste = useAnalyticsQuery(queryKey(reports.key, "waste", query), (signal) => reports.waste!(query, signal));
  const activity = useAnalyticsQuery(insightsOn ? `${sessions.key}|insights-week|${JSON.stringify(query)}` : null, (signal) => sessions.summary(query, 0, signal), { scope: sessions.key });
  const wholeDays = useMemo(() => ({ window: { start: `${window.start}T00:00:00Z`, end: `${window.end}T23:59:59Z` }, filters: {} }), [window]);
  const digest = useDigest(sessions, wholeDays, 0, insightsOn && summariesOn);
  const [opened, setOpened] = useState<Project | null>(null);
  const openProject = (id: string) => {
    const row = costs.data?.projects.find((p) => p.project.id === id);
    if (row) setOpened(row.project);
    else void navigate({ to: "/projects" });
  };
  const results = value.data ? pullRequests(value.data) : undefined;
  const signals = weekSignals(week, waste.data);

  return (
    <div className="space-y-6" data-testid="insights-week">
      <p className="text-sm text-muted-foreground"><span className="font-medium text-foreground">{weekLabel(week.start, week.end)}</span> · last full week, Monday to Sunday in UTC</p>
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        <TileLink label="See what changed" to="/analytics" search={reportSearch(window, "tokenomics")}>
          <KpiTile label="AI cost" value={formatCurrency(week.total.cost_usd)} delta={deltaOf(parseNumber(week.total.cost_usd), parseNumber(week.total.previous_cost_usd))} hint={formatCount(week.total.requests, "request")} />
        </TileLink>
        <TileLink label="See the results" to="/analytics" search={reportSearch(window, "value")}>
          <KpiTile
            label="Merged pull requests"
            value={value.error ? "—" : results ? (results.count > 0 ? formatInt(results.count) : "—") : "—"}
            hint={value.error ? "Could not be loaded" : results ? (results.each !== null ? `${formatCurrency(results.each)} each, from linked work` : results.reports > 0 ? "Reported, but not linked to requests" : "None reported yet") : undefined}
            loading={value.isLoading}
          />
        </TileLink>
        <TileLink label="See the requests worth a look" to="/analytics" search={reportSearch(window, "tokenomics")}>
          <KpiTile label="Spend worth a look" value={waste.data ? formatCurrency(waste.data.waste_usd) : "—"} hint={waste.error ? "Could not be loaded" : waste.data ? `${formatPercent(waste.data.share)} of the cost` : undefined} loading={waste.isLoading} />
        </TileLink>
        {insightsOn ? (
          <TileLink label="See who was active" to="/insights" search={activitySearch(window)}>
            <KpiTile label="Active people" value={activity.data ? formatInt(activity.data.members_with_telemetry) : "—"} hint={activity.error ? "Could not be loaded" : activity.data ? formatCount(activity.data.sessions, "session") : undefined} loading={activity.isLoading} />
          </TileLink>
        ) : (
          <KpiTile label="Active people" value="—" hint="Needs Insights switched on" />
        )}
      </div>

      <div className="grid gap-4 lg:grid-cols-2 lg:items-start">
        <Panel title="What it cost" data-testid="week-cost">
          <div className="space-y-4">
            <div className="space-y-1">
              <p className="text-[15px] font-medium leading-snug">{weekHeadline(week)}</p>
              {weekReason(week) ? <p className="text-sm text-muted-foreground">{weekReason(week)}</p> : null}
            </div>
            {week.projects > 0 ? <ProjectBars costs={costs} onOpen={setOpened} /> : null}
          </div>
        </Panel>
        {insightsOn && summariesOn ? (
          <DigestPanel title="What it was for" digest={digest.data} loading={digest.isLoading} fetching={digest.isFetching} error={digest.error} compact onThemeClick={(theme) => void navigate({ to: "/insights", search: activitySearch(window, { theme }) })} />
        ) : (
          <Panel title="What it was for">
            {!access.featuresKnown ? <p role="status" className="text-sm text-muted-foreground">Checking what is switched on…</p> : insightsOn ? <SummaryStateNote state="disabled" /> : <InsightsOff />}
          </Panel>
        )}
      </div>

      <Panel title="Worth a look" description="Where to look first. These do not score people." data-testid="week-signals">
        {signals.length > 0 ? (
          <ul className="divide-y divide-border">
            {signals.map((s) => <SignalRow key={s.kind} signal={s} search={reportSearch(window, "tokenomics")} onOpen={openProject} />)}
          </ul>
        ) : <p className="text-sm text-muted-foreground">{waste.error ? "The requests worth a look could not be loaded. Nothing else stands out." : waste.isLoading ? "Loading…" : "Nothing stands out in this week."}</p>}
      </Panel>

      {insightsOn ? <LiveNow access={access} /> : null}
      <NextSteps projects={week.projects} reported={results ? results.reports > 0 : undefined} />

      <WeekBudgets week={week} />
      {advanced && week.projects > 0 ? (
        <div className="grid gap-4 lg:grid-cols-2">
          <Movers title="Grew most" rows={week.grew} empty="No project cost more than the week before." />
          <Movers title="Shrank most" rows={week.shrank} empty="No project cost less than the week before." />
        </div>
      ) : null}
      {advanced && insightsOn ? <ReconciliationPanel counts={activity.data?.reconciliation} loading={activity.isLoading} error={!!activity.error} /> : null}
      <WeekEmails week={week} />
      <details className="text-sm text-muted-foreground">
        <summary className="cursor-pointer font-medium text-foreground">How these figures are made</summary>
        <ul className="mt-2 list-disc space-y-1 pl-5">
          <li>Every figure covers the same week, Monday to Sunday in UTC. “Live now” is the exception.</li>
          <li>Cost is what Tokevo metered. It is not a charge to your wallet.</li>
          <li>A pull request costs what was spent on the requests linked to it, rejected and reverted work included. That work can be from an earlier week.</li>
          <li>A request that matches two projects counts in both, and once in the total.</li>
          <li>What the work was for is written by AI from session summaries, and it can be wrong. It is not linked to projects.</li>
        </ul>
      </details>
      {opened ? <ProjectBreakdownSheet project={opened} window={window} onClose={() => setOpened(null)} /> : null}
    </div>
  );
}

function TileLink({ label, to, search, children }: { label: string; to: "/analytics" | "/insights"; search: SearchRecord; children: ReactNode }) {
  return (
    <Link to={to} search={search} title={label} className="group block min-w-0 rounded-xl *:h-full hover:*:bg-muted/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground">
      {children}
    </Link>
  );
}

function ProjectBars({ costs, onOpen }: { costs: { data: ProjectCosts | null; error: string | null; reload: () => void }; onOpen: (p: Project) => void }) {
  if (costs.error) return <ErrorBanner message={`Could not load the projects: ${costs.error}`} onRetry={costs.reload} />;
  if (!costs.data) return <p role="status" className="text-sm text-muted-foreground">Loading projects…</p>;
  const rows = [...costs.data.projects].sort((a, b) => parseNumber(b.cost_usd) - parseNumber(a.cost_usd));
  const loose = parseNumber(costs.data.unassigned.cost_usd);
  const change = (now: string, before: string) => signedCurrency(parseNumber(now) - parseNumber(before));
  return (
    <div className="space-y-3">
      <BarList
        columns={2}
        emptyText="No project had requests in this week."
        rows={[
          ...rows.slice(0, SHOWN_PROJECTS).map((r) => ({ key: r.project.id, label: r.project.name, value: parseNumber(r.cost_usd), figures: [formatCurrency(r.cost_usd), change(r.cost_usd, r.previous_cost_usd)], onClick: () => onOpen(r.project) })),
          ...(loose > 0 ? [{ key: "none", label: "Not in a project", value: loose, figures: [formatCurrency(loose), change(costs.data.unassigned.cost_usd, costs.data.unassigned.previous_cost_usd)] }] : []),
        ]}
      />
      <Link to="/projects" className="inline-flex items-center gap-1 text-sm font-medium text-primary underline-offset-2 hover:underline">{rows.length > SHOWN_PROJECTS ? `All ${rows.length} projects` : "All projects"}<ArrowRight className="size-3.5" aria-hidden /></Link>
    </div>
  );
}

function SignalRow({ signal, search, onOpen }: { signal: Signal; search: SearchRecord; onOpen: (id: string) => void }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
      <div className="min-w-0">
        <p className="text-sm font-medium">{signal.title}</p>
        <p className="text-xs text-muted-foreground">{signal.detail}</p>
      </div>
      {"id" in signal ? (
        <Button size="sm" variant="outline" aria-label={`Look at: ${signal.title}`} onClick={() => onOpen(signal.id)}>Look</Button>
      ) : (
        <Button size="sm" variant="outline" asChild>
          {signal.kind === "waste" ? <Link to="/analytics" search={search} aria-label={`Look at: ${signal.title}`}>Look</Link> : <Link to="/projects" aria-label={`Look at: ${signal.title}`}>Look</Link>}
        </Button>
      )}
    </li>
  );
}

function LiveNow({ access }: { access: InsightsAccess }) {
  const { identity, activeOrg } = access;
  const source = useMemo(() => orgInsightsSource(identity, { orgName: activeOrg?.name }), [identity, activeOrg?.name]);
  const live = useLiveSessions(source);
  const navigate = useNavigate();
  const openSession = (s: InsightsSession) => void navigate({ to: "/insights", search: { view: "people", scope: "org", range: "today", session: s.id } });
  const openMember = (s: InsightsSession) => void navigate({ to: "/insights/members/$userId", params: { userId: String(s.user_id) } });
  return (
    <section aria-labelledby="week-live" className="space-y-3">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h2 id="week-live" className="flex items-center gap-2 text-sm font-semibold">
          <Radio className="size-4 text-[var(--palette-green)]" aria-hidden />Live now
          {live.data ? <LivePill label={formatCount(live.data.total, "session")} /> : null}
        </h2>
        <span className="text-xs text-muted-foreground">Seen in the last 5 min · refreshes every {LIVE_REFRESH_MS / 1000} s</span>
      </div>
      {live.error && !live.data ? <ErrorBanner message="Could not load the live sessions." onRetry={live.refetch} /> : live.data ? <LiveNowStrip sessions={live.data.sessions.slice(0, 8)} onSelect={openSession} onMemberSelect={openMember} /> : <div className="h-14 animate-pulse rounded-lg bg-muted" aria-hidden />}
    </section>
  );
}

function InsightsOff() {
  return (
    <div className="rounded-lg border border-dashed border-border p-3 text-sm" role="status">
      <p className="font-medium">Insights is switched off for this organization</p>
      <p className="mt-0.5 text-xs text-muted-foreground">Switched on, it shows who was active, and with prompt summaries, what teams worked on. A platform administrator can enable it under the organization's features in the platform console. Costs and results on this page do not need it.</p>
    </div>
  );
}

function NextSteps({ projects, reported }: { projects: number; reported: boolean | undefined }) {
  const steps = [
    projects === 0 ? { key: "projects", title: "See the cost of each project", body: "Give a repository, an application or an API key a name.", action: <Link to="/projects">Create a project</Link> } : null,
    reported === false ? { key: "results", title: "See the cost of each pull request", body: "Report merged pull requests or closed tickets, and link them to their requests.", action: <a href={RESULTS_GUIDE} target="_blank" rel="noreferrer">Read the guide</a> } : null,
  ].filter((s) => s !== null);
  if (steps.length === 0) return null;
  return (
    <Panel title="See more on this page" data-testid="week-next-steps">
      <ul className="divide-y divide-border">
        {steps.map((s) => (
          <li key={s.key} className="flex flex-wrap items-center justify-between gap-3 py-2.5 first:pt-0 last:pb-0">
            <div className="min-w-0">
              <p className="text-sm font-medium">{s.title}</p>
              <p className="text-xs text-muted-foreground">{s.body}</p>
            </div>
            <Button size="sm" variant="outline" asChild>{s.action}</Button>
          </li>
        ))}
      </ul>
    </Panel>
  );
}
