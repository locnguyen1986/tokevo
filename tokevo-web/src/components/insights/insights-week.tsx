import { useMemo, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";
import { EmptyState, ErrorBanner, KpiTile, queryKey, useAnalyticsQuery, type AnalyticsQuery, type AnalyticsSource, type KpiTileProps } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { weekLabel, weekWindow } from "@/components/projects/project-model";
import { DetailModeToggle } from "@/components/workspace/detail-mode-toggle";
import type { SearchRecord } from "@/lib/search-record";
import { orgAnalyticsSource } from "@/services/analytics-service";
import { projectService, type ProjectWindow, type WeekSummary } from "@/services/project-service";
import { useInsightsAccess, type InsightsAccess } from "./insights-access";
import type { InsightsView } from "./insights-search";
import { InsightsViewTabs } from "./insights-tabs";

export const RESULTS_GUIDE = "https://github.com/locnguyen1986/tokevo/blob/main/tokevo-services/docs/reference/value-outcomes.md";

export interface WeekContext {
  access: InsightsAccess;
  orgId: number;
  week: WeekSummary;
  window: ProjectWindow;
  query: AnalyticsQuery;
  reports: AnalyticsSource;
}

export function InsightsWeekPage({ view, search, describe, children }: { view: InsightsView; search: SearchRecord; describe: (organization: string) => string; children: (context: WeekContext) => ReactNode }) {
  const access = useInsightsAccess();
  const { activeOrg, authority } = access;
  return (
    <div className="min-w-0 space-y-6">
      <PageHeader as="h1" title="Insights" description={describe(activeOrg?.name ?? "your organization")} actions={<DetailModeToggle />} />
      <InsightsViewTabs active={view} search={search} captureOn={access.captureOn} />
      {authority.rbacUnavailable ? <ErrorBanner message="Could not load your permissions, so Insights is unavailable until they are." onRetry={authority.retry} /> : null}
      {!access.ready || !activeOrg ? (
        authority.rbacUnavailable ? null : <p role="status" className="text-sm text-muted-foreground">Checking access…</p>
      ) : authority.canAdminister ? (
        <Week access={access} orgId={activeOrg.id}>{children}</Week>
      ) : (
        <EmptyState title="Insights is an administrator view" description="Costs, results and activity are available to this organization's owners and administrators. Your own projects are on the Projects page." />
      )}
    </div>
  );
}

function Week({ access, orgId, children }: { access: InsightsAccess; orgId: number; children: (context: WeekContext) => ReactNode }) {
  const loaded = useLoaded(() => projectService.week(), [orgId]);
  const week = loaded.data;
  const window = useMemo(() => (week ? weekWindow(week) : null), [week]);
  const reports = useMemo(() => orgAnalyticsSource(access.identity, { admin: true }), [access.identity]);
  const query = useMemo<AnalyticsQuery | null>(() => (window ? { window, filters: {} } : null), [window]);
  if (loaded.error) return <ErrorBanner message={`Could not load the week: ${loaded.error}`} onRetry={loaded.reload} />;
  if (!week || !window || !query) return <p role="status" className="text-sm text-muted-foreground">Loading the week…</p>;
  return (
    <div className="space-y-6" data-testid="insights-week">
      <p className="text-sm text-muted-foreground"><span className="font-medium text-foreground">{weekLabel(week.start, week.end)}</span> · last full week, Monday to Sunday in UTC</p>
      {children({ access, orgId, week, window, query, reports })}
    </div>
  );
}

export function useWeekReport<T>({ reports, query }: Pick<WeekContext, "reports" | "query">, name: "value" | "waste" | "cache" | "forecast", read: ((query: AnalyticsQuery, signal?: AbortSignal) => Promise<T>) | undefined) {
  return useAnalyticsQuery(queryKey(reports.key, name, query), (signal) => {
    if (!read) throw new Error(`${name} is unavailable`);
    return read(query, signal);
  });
}

interface Report<T> { data?: T; error: Error | null; isLoading: boolean }

export function ReportTile<T>({ label, report, show, to, search, title }: { label: string; report: Report<T>; show: (data: T) => Pick<KpiTileProps, "value" | "hint" | "delta" | "polarity">; to?: "/analytics" | "/insights"; search?: SearchRecord; title?: string }) {
  const tile = report.data !== undefined
    ? <KpiTile label={label} {...show(report.data)} />
    : <KpiTile label={label} value="—" hint={report.error ? "Could not be loaded" : undefined} loading={report.isLoading} />;
  return to ? <TileLink to={to} search={search ?? {}} title={title ?? label}>{tile}</TileLink> : tile;
}

export function TileLink({ title, to, search, children }: { title: string; to: "/analytics" | "/insights"; search: SearchRecord; children: ReactNode }) {
  return (
    <Link to={to} search={search} title={title} className="block min-w-0 rounded-xl *:h-full hover:*:bg-muted/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground">
      {children}
    </Link>
  );
}

export function Tiles({ children }: { children: ReactNode }) {
  return <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">{children}</div>;
}
