import { Button } from "@tokevo/ui";

import { formatCurrency, formatDate, parseNumber } from "../lib/format";
import { queryKey, useAnalyticsQuery } from "../lib/query";
import type { AnalyticsQuery, AnalyticsSource, AnalyticsViewState, SpendForecast } from "../types";
import { ErrorBanner, Panel } from "./states";

export function ForecastPanel({ source, query, onNavigate }: { source: AnalyticsSource; query: AnalyticsQuery; onNavigate: (patch: Partial<AnalyticsViewState>) => void }) {
  const read = source.forecast;
  const forecast = useAnalyticsQuery(read ? queryKey(source.key, "forecast", query) : null, (signal) => {
    if (!read) throw new Error("The forecast is unavailable");
    return read(query, signal);
  }, { enabled: Boolean(read), keepPrevious: false });
  if (!read) return null;
  return (
    <Panel title="This month" description="The whole calendar month in UTC, whatever window is chosen above. The filters apply.">
      {forecast.error ? <ErrorBanner message="The forecast could not be loaded." onRetry={forecast.refetch} />
        : forecast.data ? <Forecast forecast={forecast.data} onNavigate={onNavigate} />
          : <p className="text-sm text-muted-foreground" aria-busy="true">Loading…</p>}
    </Panel>
  );
}

function Forecast({ forecast: f, onNavigate }: { forecast: SpendForecast; onNavigate: (patch: Partial<AnalyticsViewState>) => void }) {
  const month = new Date(f.month).toLocaleDateString("en-US", { month: "long", timeZone: "UTC" });
  const range = f.low_usd !== null && f.high_usd !== null && parseNumber(f.high_usd) - parseNumber(f.low_usd) >= 0.01;
  return (
    <div className="space-y-4" data-testid="spend-forecast">
      <div>
        <p className="text-lg font-semibold tabular-nums">
          {f.forecast_usd === null ? `${month} so far: ${formatCurrency(f.spent_usd)}` : `At this pace, ${month} ends at ${formatCurrency(f.forecast_usd)}`}
        </p>
        <p className="text-sm text-muted-foreground">
          {f.forecast_usd === null
            ? "A forecast needs seven complete days of use."
            : <>{formatCurrency(f.spent_usd)} so far. {range ? `Between ${formatCurrency(f.low_usd)} and ${formatCurrency(f.high_usd)}, if the rest runs like the cheapest or the dearest of the last weeks. ` : ""}Made from the same weekdays of the last {f.basis_days} days.</>}
        </p>
      </div>
      {f.unusual_days.length > 0 && (
        <div>
          <h3 className="mb-1 text-sm font-medium">Unusual days in the last four weeks</h3>
          <ul className="divide-y divide-border">
            {f.unusual_days.map((d) => {
              const day = d.day.slice(0, 10);
              return (
                <li key={day} className="flex flex-wrap items-center justify-between gap-3 py-2 text-sm">
                  <span><span className="font-medium">{formatDate(d.day)}</span> cost {formatCurrency(d.cost_usd)}. A usual day costs {formatCurrency(d.usual_usd)}.</span>
                  <Button variant="outline" size="sm" aria-label={`See what caused ${formatDate(d.day)}`} onClick={() => onNavigate({ range: "custom", start: day, end: day, granularity: undefined, tab: "overview" })}>See what caused it</Button>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </div>
  );
}
