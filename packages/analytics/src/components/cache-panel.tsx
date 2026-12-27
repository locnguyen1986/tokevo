import {
  Badge,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@tokevo/ui";

import { formatCompact, formatCurrency, formatInt, formatPercent, parseNumber } from "../lib/format";
import { queryKey, useAnalyticsQuery } from "../lib/query";
import { reliabilityAvailable } from "../lib/ranges";
import type { AnalyticsQuery, AnalyticsSource, CacheReport, CacheRow } from "../types";
import { ErrorBanner, Panel } from "./states";

const NOTES: Record<string, string> = {
  costs_more: "Costs more than it saves",
  hardly_used: "Hardly uses the cache",
};

export function CachePanel({ source, query }: { source: AnalyticsSource; query: AnalyticsQuery }) {
  const read = source.cache;
  const allowed = reliabilityAvailable(query.window);
  const cache = useAnalyticsQuery(read ? queryKey(source.key, "cache", query) : null, (signal) => {
    if (!read) throw new Error("Cache savings are unavailable");
    return read(query, signal);
  }, { enabled: allowed && Boolean(read), keepPrevious: false });
  if (!read) return null;
  return (
    <Panel title="Cache savings" description="What reading from the prompt cache saved, less what writing to it cost extra, at the price each request was recorded with.">
      {!allowed ? <p className="text-sm text-muted-foreground">Choose a window of 92 days or fewer.</p>
        : cache.error ? <ErrorBanner message="Cache savings could not be loaded." onRetry={cache.refetch} />
          : cache.data ? <CacheFigures report={cache.data} />
            : <p className="text-sm text-muted-foreground" aria-busy="true">Loading…</p>}
    </Panel>
  );
}

function CacheFigures({ report }: { report: CacheReport }) {
  if (report.requests === 0) return <p className="text-sm text-muted-foreground">No requests with a cost in this window.</p>;
  const unpriced = parseNumber(report.spend_usd) - parseNumber(report.priced_spend_usd);
  const priced = parseNumber(report.priced_spend_usd) > 0;
  const figures = [
    ["Net savings", priced ? formatCurrency(report.net_savings_usd) : "—"],
    ["Saved on reads", priced ? formatCurrency(report.saved_on_reads_usd) : "—"],
    ["Extra cost of writes", priced ? formatCurrency(report.extra_on_writes_usd) : "—"],
    ["Input read from cache", formatPercent(report.hit_rate)],
  ];
  return (
    <div className="space-y-6" data-testid="cache-savings">
      <dl className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {figures.map(([label, value]) => (
          <div key={label} className="rounded-lg border p-3">
            <dt className="text-sm text-muted-foreground">{label}</dt>
            <dd className="text-lg font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      {unpriced > 0.005 && (
        <p className="text-xs text-muted-foreground" data-testid="cache-unpriced">
          {formatCurrency(unpriced)} of {formatCurrency(report.spend_usd)} is not in the savings, because its price is not known any more or was only an estimate.
        </p>
      )}
      <div className="grid gap-6 lg:grid-cols-2">
        <CacheTable title="By tool" rows={report.by_client} />
        <CacheTable title="By model" rows={report.by_model} />
      </div>
    </div>
  );
}

function CacheTable({ title, rows }: { title: string; rows: CacheRow[] }) {
  return (
    <div className="min-w-0">
      <h3 className="mb-2 text-sm font-medium">{title}</h3>
      <Table>
        <TableHeader>
          <TableRow className="text-xs uppercase tracking-wide text-muted-foreground">
            <TableHead>Name</TableHead>
            <TableHead className="text-right">Requests</TableHead>
            <TableHead className="text-right">Input</TableHead>
            <TableHead className="text-right">From cache</TableHead>
            <TableHead className="text-right">Net savings</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.key}>
              <TableCell>{r.key || "Unknown"} {NOTES[r.note] && <Badge variant="outline">{NOTES[r.note]}</Badge>}</TableCell>
              <TableCell className="text-right tabular-nums">{formatInt(r.requests)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatCompact(r.input_tokens)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatPercent(r.hit_rate)}</TableCell>
              <TableCell className="text-right tabular-nums">{parseNumber(r.priced_spend_usd) > 0 ? formatCurrency(r.net_savings_usd) : "Not priced"}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}
