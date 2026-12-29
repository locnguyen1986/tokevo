import { useMemo } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { ArrowRight } from "lucide-react";
import { CachePanel, ForecastPanel, KpiTile, Panel, WastePanel, deltaOf, formatCount, formatCurrency, formatPercent, parseNumber, type AnalyticsViewState } from "@tokevo/analytics";

import { useOrgMembers } from "@/components/people/people-data";
import { signedCurrency } from "@/components/projects/project-model";
import { LimitsLink } from "@/components/projects/project-parts";
import type { SearchRecord } from "@/lib/search-record";
import type { WeekSummary } from "@/services/project-service";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { changeParts, weekHeadline } from "./insights-model";
import { reportSearch } from "./insights-search";
import { InsightsWeekPage, ReportTile, Tiles, useWeekReport, type WeekContext } from "./insights-week";

export function InsightsEfficiencyPage({ search }: { search: SearchRecord }) {
  return (
    <InsightsWeekPage view="efficiency" search={search} describe={(name) => `Why the AI cost of ${name} changed, and what is worth a look.`}>
      {(context) => <Efficiency {...context} />}
    </InsightsWeekPage>
  );
}

function Efficiency({ access, orgId, week, window, query, reports }: WeekContext) {
  const advanced = useUIPreferences((s) => s.detailMode) === "advanced";
  const navigate = useNavigate();
  const waste = useWeekReport({ reports, query }, "waste", reports.waste);
  const cache = useWeekReport({ reports, query }, "cache", reports.cache);
  const forecast = useWeekReport({ reports, query }, "forecast", reports.forecast);
  const { canViewDirectory } = access.authority;
  const directory = useOrgMembers(canViewDirectory ? orgId : null, canViewDirectory);
  const members = useMemo(() => directory.data?.map((m) => ({ id: m.user_id, name: m.name || m.email || `#${m.user_id}` })), [directory.data]);
  const openDay = ({ start, end }: Partial<AnalyticsViewState>) => void navigate({ to: "/analytics", search: { scope: "org", range: "custom", start: start ?? window.start, end: end ?? window.end } });
  return (
    <>
      <Tiles>
        <KpiTile label="AI cost" value={formatCurrency(week.total.cost_usd)} delta={deltaOf(parseNumber(week.total.cost_usd), parseNumber(week.total.previous_cost_usd))} hint={formatCount(week.total.requests, "request")} />
        <ReportTile label="Spend worth a look" report={waste} show={(w) => ({ value: formatCurrency(w.waste_usd), hint: `${formatPercent(w.share)} of the cost` })} />
        <ReportTile label="Saved by caching" report={cache} show={(c) => (parseNumber(c.priced_spend_usd) > 0 ? { value: formatCurrency(c.net_savings_usd), hint: `${formatPercent(c.hit_rate)} of input was cached` } : { value: "—", hint: c.requests > 0 ? "No known price" : "No requests with a cost" })} />
        <ReportTile label="This month ends at" report={forecast} show={(f) => (f.forecast_usd === null ? { value: "—", hint: "Needs seven days of use" } : { value: formatCurrency(f.forecast_usd), hint: `${formatCurrency(f.spent_usd)} so far` })} />
      </Tiles>
      <WhatChanged week={week} />
      <WastePanel source={reports} query={query} members={members} />
      <p className="text-sm text-muted-foreground">To stop the next loop early, <LimitsLink>give an agent or a team a limit</LimitsLink>.</p>
      <ForecastPanel source={reports} query={query} onNavigate={openDay} />
      {advanced ? <CachePanel source={reports} query={query} /> : null}
      <p><Link to="/analytics" search={reportSearch(window, "tokenomics")} className="inline-flex items-center gap-1 text-sm font-medium text-primary underline-offset-2 hover:underline">Another period, team or model in Analytics<ArrowRight className="size-3.5" aria-hidden /></Link></p>
    </>
  );
}

function WhatChanged({ week }: { week: WeekSummary }) {
  const parts = changeParts(week.explained);
  const top = Math.max(...parts.map((p) => Math.abs(p.usd)), 0);
  return (
    <Panel title="What changed" description={`${formatCurrency(week.total.previous_cost_usd)} the week before, ${formatCurrency(week.total.cost_usd)} in this one.`} data-testid="week-change">
      <p className="text-[15px] font-medium leading-snug">{weekHeadline(week)}</p>
      {parts.length === 0 ? <p className="mt-1 text-sm text-muted-foreground">A change can be explained when both weeks have requests.</p> : (
        <ul className="mt-3 divide-y divide-border">
          {parts.map((p) => (
            <li key={p.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 py-2.5 sm:grid-cols-[minmax(0,1fr)_12rem_6rem]">
              <span className="min-w-0"><span className="block text-sm font-medium">{p.label}</span><span className="block text-xs text-muted-foreground">{p.id === "requests" ? `${formatCount(week.total.previous_requests, "request")} before, ${formatCount(week.total.requests, "request")} now` : p.detail}</span></span>
              <Diverging usd={p.usd} top={top} />
              <span className="text-right text-sm font-medium tabular-nums">{signedCurrency(p.usd)}</span>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  );
}

function Diverging({ usd, top }: { usd: number; top: number }) {
  const width = `${top > 0 ? (Math.abs(usd) / top) * 50 : 0}%`;
  return (
    <span className="relative hidden h-2 rounded-full bg-muted sm:block" aria-hidden>
      <span className={`absolute inset-y-0 rounded-full ${usd < 0 ? "right-1/2 bg-muted-foreground/60" : "left-1/2 bg-primary"}`} style={{ width }} />
      <span className="absolute inset-y-[-3px] left-1/2 w-px bg-border" />
    </span>
  );
}
