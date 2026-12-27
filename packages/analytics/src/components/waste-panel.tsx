import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@tokevo/ui";

import { formatCurrency, formatDateTime, formatInt, formatPercent, parseNumber } from "../lib/format";
import { queryKey, useAnalyticsQuery } from "../lib/query";
import { reliabilityAvailable } from "../lib/ranges";
import type { AnalyticsQuery, AnalyticsSource, Waste, WasteReason, WasteRow } from "../types";
import { ErrorBanner, Panel } from "./states";

const REASONS: Record<WasteReason, { label: string; note: string }> = {
  failed: { label: "Failed", note: "The request ended in an error and still had a cost" },
  cancelled: { label: "Stopped", note: "The tool or the person closed the request before the answer was complete" },
  repeated: { label: "Sent again", note: "Same session, model and input size within 10 minutes of an answer. Often a loop" },
  cut_short: { label: "Cut short", note: "The answer reached the output limit" },
};

export const wasteReason = (key: string): string => REASONS[key as WasteReason]?.label ?? key;

export function WastePanel({ source, query, members }: { source: AnalyticsSource; query: AnalyticsQuery; members?: { id: number; name: string }[] }) {
  const read = source.waste;
  const allowed = reliabilityAvailable(query.window);
  const waste = useAnalyticsQuery(read ? queryKey(source.key, "waste", query) : null, (signal) => {
    if (!read) throw new Error("Waste is unavailable");
    return read(query, signal);
  }, { enabled: allowed && Boolean(read), keepPrevious: false });
  if (!read) return null;
  return (
    <Panel title="Spend worth a look" description="Requests that cost money and may have given you nothing. Look at them before you decide: some are normal.">
      {!allowed ? <p className="text-sm text-muted-foreground">Choose a window of 92 days or fewer.</p>
        : waste.error ? <ErrorBanner message="Spend worth a look could not be loaded." onRetry={waste.refetch} />
          : waste.data ? <WasteFigures waste={waste.data} members={members} />
            : <p className="text-sm text-muted-foreground" aria-busy="true">Loading…</p>}
    </Panel>
  );
}

function WasteFigures({ waste, members }: { waste: Waste; members?: { id: number; name: string }[] }) {
  if (waste.requests === 0) return <p className="text-sm text-muted-foreground">No requests in this window.</p>;
  if (waste.waste_requests === 0) return <p className="text-sm" data-testid="waste-none">Nothing stands out in {formatInt(waste.requests)} requests.</p>;
  const who = (id: string) => members?.find((m) => String(m.id) === id)?.name ?? `#${id}`;
  return (
    <div className="space-y-6" data-testid="waste">
      <p className="text-sm">
        <span className="text-2xl font-semibold tabular-nums" data-testid="waste-total">{formatCurrency(waste.waste_usd)}</span>{" "}
        of {formatCurrency(waste.spend_usd)}{waste.share === null ? "" : ` (${formatPercent(waste.share)})`} in {formatInt(waste.waste_requests)} of {formatInt(waste.requests)} requests
      </p>
      <dl className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {waste.reasons.map((row) => (
          <div key={row.key} className="rounded-lg border p-3">
            <dt className="text-sm font-medium">{wasteReason(row.key)}</dt>
            <dd className="text-lg font-semibold tabular-nums">{formatCurrency(row.cost_usd)}</dd>
            <dd className="text-xs text-muted-foreground">{formatInt(row.requests)} requests. {REASONS[row.key as WasteReason]?.note}</dd>
          </div>
        ))}
      </dl>
      <div className="grid gap-6 lg:grid-cols-2">
        <Rows title="By model" rows={waste.by_model} />
        <Rows title="By tool" rows={waste.by_client} />
      </div>
      {waste.sessions.length > 0 && (
        <div>
          <h3 className="mb-2 text-sm font-medium">Sessions behind it</h3>
          <Table data-testid="waste-sessions">
            <TableHeader>
              <TableRow className="text-xs uppercase tracking-wide text-muted-foreground">
                <TableHead>Session</TableHead>
                <TableHead>Person</TableHead>
                <TableHead>Mostly</TableHead>
                <TableHead className="text-right">Requests</TableHead>
                <TableHead className="text-right">Cost</TableHead>
                <TableHead className="text-right">Whole session</TableHead>
                <TableHead>Last</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {waste.sessions.map((s) => (
                <TableRow key={`${s.user_id}:${s.client_session_id}`}>
                  <TableCell className="max-w-[260px] truncate" title={s.client_session_id}>{s.client_name || "Unknown tool"} <span className="font-mono text-xs text-muted-foreground">{s.client_session_id.slice(0, 12)}</span></TableCell>
                  <TableCell>{who(s.user_id)}</TableCell>
                  <TableCell>{wasteReason(s.main_reason)}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatInt(s.waste_requests)}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatCurrency(s.waste_usd)}</TableCell>
                  <TableCell className="text-right tabular-nums">{formatCurrency(s.spend_usd)}</TableCell>
                  <TableCell className="whitespace-nowrap text-muted-foreground">{formatDateTime(s.last_at)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      {!waste.sessions_available && <p className="text-xs text-muted-foreground">Sessions are listed for your own usage and for organization administrators.</p>}
    </div>
  );
}

function Rows({ title, rows }: { title: string; rows: WasteRow[] }) {
  const most = Math.max(...rows.map((r) => parseNumber(r.cost_usd)), 0);
  return (
    <div>
      <h3 className="mb-2 text-sm font-medium">{title}</h3>
      <ul className="space-y-2 text-sm">
        {rows.map((r) => (
          <li key={r.key}>
            <div className="flex justify-between gap-4"><span className="truncate">{r.key || "Unknown"}</span><span className="tabular-nums">{formatCurrency(r.cost_usd)}</span></div>
            <div className="h-1.5 rounded bg-muted" aria-hidden><div className="h-full rounded bg-primary" style={{ width: `${most > 0 ? (parseNumber(r.cost_usd) / most) * 100 : 0}%` }} /></div>
          </li>
        ))}
      </ul>
    </div>
  );
}
