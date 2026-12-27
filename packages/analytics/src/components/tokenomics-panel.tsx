import type { ReactNode } from "react";
import { Button } from "@tokevo/ui";

import { formatCurrency, formatInt, formatPercent, parseNumber } from "../lib/format";
import { queryKey, useAnalyticsQuery } from "../lib/query";
import { MAX_RELIABILITY_DAYS, reliabilityAvailable } from "../lib/ranges";
import type { AnalyticsQuery, AnalyticsSource, AnalyticsViewState } from "../types";
import { CachePanel } from "./cache-panel";
import { ForecastPanel } from "./forecast-panel";
import { KpiGrid, KpiTile, deltaOf } from "./kpi-tiles";
import { Panel } from "./states";
import { costPerResult } from "./value-panel";
import { WastePanel } from "./waste-panel";

interface TokenomicsProps {
  source: AnalyticsSource;
  query: AnalyticsQuery;
}

function useFigure<T>(source: AnalyticsSource, name: string, query: AnalyticsQuery, read: ((query: AnalyticsQuery, signal?: AbortSignal) => Promise<T>) | undefined, enabled = true) {
  return useAnalyticsQuery(read && enabled ? queryKey(source.key, name, query) : null, (signal) => {
    if (!read) throw new Error(`${name} is unavailable`);
    return read(query, signal);
  }, { enabled: Boolean(read) && enabled, keepPrevious: false });
}

function Figure<T>({ label, result, missing, show }: {
  label: string;
  result: { data?: T; error: Error | null };
  missing?: string;
  show: (data: T) => { label?: string; value: ReactNode; hint: ReactNode; delta?: ReturnType<typeof deltaOf>; lowerIsGood?: boolean };
}) {
  if (missing) return <KpiTile label={label} value="—" hint={missing} />;
  if (result.error) return <KpiTile label={label} value="—" hint="Could not be loaded" />;
  if (result.data === undefined) return <KpiTile label={label} value="—" loading />;
  const { label: shown, value, hint, delta, lowerIsGood } = show(result.data);
  return <KpiTile label={shown ?? label} value={value} hint={hint} delta={delta} polarity={lowerIsGood ? "lower-is-good" : "neutral"} />;
}

export function SpendQualityTiles({ source, query }: TokenomicsProps) {
  const allowed = reliabilityAvailable(query.window);
  const missing = allowed ? undefined : `Windows ≤ ${MAX_RELIABILITY_DAYS} days`;
  const waste = useFigure(source, "waste", query, source.waste, allowed);
  const cache = useFigure(source, "cache", query, source.cache, allowed);
  const value = useFigure(source, "value", query, source.value);
  return (
    <>
      {source.waste && <Figure label="Spend worth a look" result={waste} missing={missing} show={(w) => ({ value: formatCurrency(w.waste_usd), hint: `${formatPercent(w.share)} of the spend` })} />}
      {source.cache && <Figure label="Saved by caching" result={cache} missing={missing} show={(c) => parseNumber(c.priced_spend_usd) > 0
        ? { value: formatCurrency(c.net_savings_usd), hint: `${formatPercent(c.hit_rate)} of input was cached` }
        : { value: "—", hint: c.requests > 0 ? "No known price to compare with" : "No requests with a cost" }} />}
      {source.value && <Figure label="Cost per result" result={value} show={(v) => {
        const now = costPerResult(v.outcomes.results);
        const before = costPerResult(v.previous_outcomes.results);
        return {
          label: now.label, value: now.value === null ? "—" : formatCurrency(now.value), hint: now.hint, lowerIsGood: true,
          delta: now.value !== null && before.value !== null && now.label === before.label ? deltaOf(parseNumber(now.value), parseNumber(before.value)) : undefined,
        };
      }} />}
    </>
  );
}

export function TokenomicsPanel({ source, query, members, onNavigate, showValue }: TokenomicsProps & {
  members?: { id: number; name: string }[];
  onNavigate: (patch: Partial<AnalyticsViewState>) => void;
  showValue: boolean;
}) {
  const summary = useFigure(source, "summary", query, source.summary);
  const forecast = useFigure(source, "forecast", query, source.forecast);
  return (
    <div className="space-y-6" data-testid="analytics-tokenomics">
      <KpiGrid className="md:grid-cols-3 xl:grid-cols-5">
        <Figure label="Spend" result={summary} show={({ current, previous }) => ({
          value: formatCurrency(current.estimated_cost_usd), hint: `${formatInt(current.request_count)} requests`,
          delta: deltaOf(parseNumber(current.estimated_cost_usd), parseNumber(previous.estimated_cost_usd)),
        })} />
        {source.forecast && <Figure label="This month ends at" result={forecast} show={(f) => ({
          value: f.forecast_usd === null ? "—" : formatCurrency(f.forecast_usd),
          hint: f.forecast_usd === null ? "Needs seven complete days of use" : `${formatCurrency(f.spent_usd)} so far`,
        })} />}
        <SpendQualityTiles source={source} query={query} />
      </KpiGrid>
      <ForecastPanel source={source} query={query} onNavigate={onNavigate} />
      <WastePanel source={source} query={query} members={members} />
      <CachePanel source={source} query={query} />
      <Panel title="Where to go from here" description="These figures show where to look. They do not score people.">
        <div className="flex flex-wrap gap-3">
          {showValue && <Button variant="outline" onClick={() => onNavigate({ tab: "value" })}>See the results</Button>}
          <Button variant="outline" onClick={() => onNavigate({ tab: "costs" })}>See cost per request and per token</Button>
          <Button variant="outline" onClick={() => onNavigate({ tab: "reliability" })}>See errors and latency</Button>
        </div>
      </Panel>
    </div>
  );
}
