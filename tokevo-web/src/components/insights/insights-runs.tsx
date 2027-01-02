import { useState } from "react";
import { Badge, Button, Tok } from "@tokevo/ui";
import { ErrorBanner, Panel, formatCount, formatCurrency, formatDate, formatInt } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { economicsService, type WorkloadRun, type WorkloadRuns } from "@/services/economics-service";
import { budgetUse, RUNS_GUIDE, runResult, runStatus } from "./insights-model";

const FIRST = 8;
const ROW = "grid grid-cols-2 gap-x-4 gap-y-1 px-4 py-3 md:grid-cols-[minmax(0,1.7fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,1.6fr)] md:items-center";

export function RunsPanel({ orgId, window }: { orgId: number; window: { start: string; end: string } }) {
  const loaded = useLoaded(() => economicsService.runs(window), [orgId, window.start, window.end]);
  return (
    <Panel title="Factory runs" description="Work started with tokevo run or the GitHub Action. Its cost can also be in the projects above." bodyClassName="p-0" data-testid="week-runs">
      {loaded.error ? <div className="p-4"><ErrorBanner message="The runs could not be loaded." onRetry={loaded.reload} /></div>
        : !loaded.data ? <p role="status" className="p-4 text-sm text-muted-foreground">Loading…</p>
          : loaded.data.total === 0 ? <NoRuns /> : <Runs data={loaded.data} />}
    </Panel>
  );
}

function NoRuns() {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 p-4">
      <p className="min-w-0 text-sm text-muted-foreground">No run started in this week. Give a factory or an agent one budget: <code className="break-words rounded bg-muted px-1.5 py-0.5 text-foreground">tokevo run --budget 5 -- your-command</code></p>
      <Button size="sm" variant="outline" asChild><a href={RUNS_GUIDE} target="_blank" rel="noreferrer">Read the guide</a></Button>
    </div>
  );
}

function Runs({ data }: { data: WorkloadRuns }) {
  const [all, setAll] = useState(false);
  const runs = data.runs ?? [];
  const shown = all ? runs : runs.slice(0, FIRST);
  const used = budgetUse(runs);
  return (
    <>
      <p className="flex items-center gap-3 border-b border-border px-4 py-3 text-sm">
        {used !== null ? <Tok state="watching" level={used} body={false} className="h-8" /> : null}
        <span><span className="font-medium tabular-nums">{formatCount(data.total, "run")}, {formatCurrency(data.cost_usd)}</span>
        {data.stopped > 0 ? <span className="text-muted-foreground"> · {formatInt(data.stopped)} stopped at the budget</span> : null}</span>
      </p>
      <div className={`${ROW} hidden border-b border-border bg-muted/40 text-xs font-medium text-muted-foreground md:grid`} aria-hidden>
        <span>Run</span><span>State</span><span>Cost</span><span>Result</span>
      </div>
      <ul className="divide-y divide-border">{shown.map((run) => <Run key={run.id} run={run} />)}</ul>
      {runs.length > FIRST || data.total > runs.length ? (
        <div className="flex flex-wrap items-center gap-3 border-t border-border px-4 py-3">
          {runs.length > FIRST ? <Button size="sm" variant="outline" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show ${formatInt(runs.length)}`}</Button> : null}
          {data.total > runs.length ? <p className="text-xs text-muted-foreground">The list has the latest {formatInt(runs.length)}. The total counts all of them.</p> : null}
        </div>
      ) : null}
    </>
  );
}

function Run({ run }: { run: WorkloadRun }) {
  const status = runStatus(run);
  const result = runResult(run);
  return (
    <li className={ROW}>
      <span className="col-span-2 min-w-0 md:col-span-1">
        <span className="block truncate text-sm font-medium">{run.repository ? `${run.workload} on ${run.repository}` : run.workload}</span>
        <span className="block truncate text-xs text-muted-foreground">{[formatDate(run.started_at), ...(run.models ?? [])].join(" · ")}</span>
      </span>
      <span className="min-w-0"><Badge variant={status.stopped ? "destructive" : "secondary"}>{status.label}</Badge></span>
      <span className="min-w-0 text-sm tabular-nums">
        <span className="block font-medium">{formatCurrency(run.cost_usd)}{run.budget_usd ? <span className="font-normal text-muted-foreground"> of {formatCurrency(run.budget_usd)}</span> : null}</span>
        <span className="block text-xs text-muted-foreground">{formatCount(run.requests, "request")}</span>
      </span>
      <span className="col-span-2 min-w-0 text-sm md:col-span-1">
        {result === null ? <span className="text-muted-foreground"><span className="md:hidden">No result reported</span><span className="hidden md:inline">—</span></span>
          : <>{result.href ? <a href={result.href} target="_blank" rel="noreferrer" className="block break-words font-medium underline-offset-2 hover:underline">{result.title}</a> : <span className="block break-words font-medium">{result.title}</span>}<span className="block text-xs text-muted-foreground">{result.detail}</span></>}
      </span>
    </li>
  );
}
