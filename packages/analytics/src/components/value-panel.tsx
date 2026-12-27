import { useState } from "react";
import { Check, ExternalLink, Target, Undo2, X } from "lucide-react";
import {
  Badge,
  Button,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@tokevo/ui";
import type { AcceptanceStatus, AnalyticsSource, ValueGroupRow, ValueOutcome, ValueReport, ValueResults, ValueTeamRow } from "../types";
import { cn } from "../lib/cn";
import {
  formatCurrency,
  formatDate,
  formatInt,
  formatPercent,
  parseNumber,
} from "../lib/format";
import { KpiGrid, KpiTile, deltaOf } from "./kpi-tiles";
import { EmptyState, ErrorBanner, Panel, TableSkeleton } from "./states";

export interface ValuePanelProps {
  report: ValueReport | undefined;
  loading?: boolean;
  error?: Error | null;
  onRetry?: () => void;
  docsHref?: string;
  onInspectExecution?: (id: string) => void;
  onVerify?: AnalyticsSource["verifyOutcome"];
  className?: string;
}

export const KIND_LABELS: Record<string, string> = {
  pr_merged: "PR merged",
  commit: "Commit",
  task_completed: "Task completed",
  ticket_closed: "Ticket closed",
  review_completed: "Review completed",
  deploy: "Deploy",
  custom: "Custom",
};

export function kindLabel(kind: string): string {
  return KIND_LABELS[kind] ?? kind.replace(/_/g, " ");
}

function money(v: string | number | null | undefined): string {
  return v == null ? "—" : formatCurrency(v);
}

function rate(v: string | number | null | undefined): string {
  return v == null ? "—" : formatPercent(parseNumber(v));
}

const STATUS_LABELS: Record<AcceptanceStatus, string> = {
  accepted: "Accepted",
  reported: "Not checked",
  pending: "Pending",
  rejected: "Rejected",
  reverted: "Reverted",
};

export function costPerResult(r: ValueResults | undefined): { label: string; value: string | number | null; hint: string | undefined } {
  if (!r) return { label: "Cost per result", value: null, hint: undefined };
  const failed = parseNumber(r.failed_cost_usd) > 0 ? ` · ${formatCurrency(r.failed_cost_usd)} went to failed work` : "";
  if (r.cost_per_accepted != null) return { label: "Cost per accepted result", value: r.cost_per_accepted, hint: `${formatInt(r.accepted)} accepted${failed}` };
  if (r.cost_per_result != null) return { label: "Cost per result", value: r.cost_per_result, hint: `${formatInt(r.reported)} not checked yet${failed}` };
  return { label: "Cost per result", value: null, hint: failed ? failed.slice(3) : "No result with linked requests yet" };
}

function linesOf(o: ValueOutcome): number {
  return (o.metrics?.loc_added ?? 0) + (o.metrics?.loc_deleted ?? 0);
}

function delta(
  a: string | number | null | undefined,
  b: string | number | null | undefined,
) {
  return a != null && b != null
    ? deltaOf(parseNumber(a), parseNumber(b))
    : undefined;
}

const EXAMPLE = `curl -X POST $TOKEVO_URL/v1/outcomes \\
  -H "Authorization: Bearer $TOKEVO_API_KEY" \\
  -d '{"kind":"pr_merged","external_id":"github:org/repo#42",
       "metrics":{"loc_added":120,"loc_deleted":8},
       "execution_ids":["<execution_id from the response>"]}'`;

export function ValuePanel({
  report,
  loading,
  error,
  onRetry,
  docsHref,
  onInspectExecution,
  onVerify,
  className,
}: ValuePanelProps) {
  if (error && !report) {
    return (
      <ErrorBanner
        message={error.message}
        onRetry={onRetry}
        className={className}
      />
    );
  }
  const o = report?.outcomes;
  const p = report?.previous_outcomes;
  const per = costPerResult(o?.results);
  const before = costPerResult(p?.results);
  const empty = !loading && report && o && o.count === 0;

  return (
    <div className={cn("space-y-4", className)} data-testid="value-panel">
      <KpiGrid>
        <KpiTile
          label="Outcomes"
          value={o ? formatInt(o.count) : "—"}
          hint={
            o ? `${formatInt(o.attributed)} with attributed spend` : undefined
          }
          delta={o && p ? deltaOf(o.count, p.count) : undefined}
          polarity="higher-is-good"
          loading={loading}
          data-testid="value-kpi-outcomes"
        />
        <KpiTile
          label={per.label}
          value={money(per.value)}
          hint={per.hint}
          delta={per.label === before.label ? delta(per.value, before.value) : undefined}
          polarity="lower-is-good"
          loading={loading}
          data-testid="value-kpi-per-result"
        />
        <KpiTile
          label="Spend per KLOC"
          value={money(o?.spend_per_kloc)}
          hint={
            o
              ? o.lines_changed > 0
                ? `${formatInt(o.lines_changed)} lines changed`
                : "no loc_added / loc_deleted reported"
              : undefined
          }
          delta={delta(o?.spend_per_kloc, p?.spend_per_kloc)}
          polarity="lower-is-good"
          loading={loading}
          data-testid="value-kpi-per-kloc"
        />
        <KpiTile
          label="Attributed share"
          value={rate(o?.attributed_share)}
          hint={
            o
              ? `${formatCurrency(o.attributed_cost_usd)} explained by an outcome`
              : undefined
          }
          delta={delta(o?.attributed_share, p?.attributed_share)}
          polarity="higher-is-good"
          loading={loading}
          data-testid="value-kpi-share"
        />
      </KpiGrid>

      {empty ? (
        <Panel title="Value">
          <EmptyState
            icon={<Target className="size-5" aria-hidden />}
            title="No outcomes reported in this window"
            description="Report what your AI spend produced — merged pull requests, closed tickets, completed tasks — and this tab shows what each result cost, failed work included."
          />
          <div className="mx-auto mt-2 max-w-2xl space-y-2">
            <pre className="overflow-x-auto rounded-md border border-border bg-muted/50 p-3 text-xs leading-relaxed text-foreground">
              {EXAMPLE}
            </pre>
            {docsHref && (
              <p className="text-center text-xs text-muted-foreground">
                The{" "}
                <a
                  href={docsHref}
                  target="_blank"
                  rel="noreferrer"
                  className="underline underline-offset-2 hover:text-foreground"
                >
                  reference
                </a>{" "}
                has a GitHub Action that reports every merged PR with its diff
                size.
              </p>
            )}
          </div>
        </Panel>
      ) : (
        <>
          <div
            className={cn(
              "grid gap-4",
              (report?.by_workload_class.length ?? 0) > 0 && "xl:grid-cols-2",
            )}
          >
            <GroupTable
              title="By kind"
              description="Cost per result includes rejected and reverted work, which is a cost and not a result."
              rows={report?.by_kind}
              loading={loading}
              labelOf={kindLabel}
              testId="value-by-kind"
            />
            {(report?.by_workload_class.length ?? 0) > 0 && (
              <GroupTable
                title="By workload class"
                description="The same figures for each workload class that reporters named."
                rows={report?.by_workload_class}
                loading={loading}
                labelOf={(k) => k}
                testId="value-by-class"
              />
            )}
          </div>
          {report && report.by_team.length > 0 && <TeamTable rows={report.by_team} />}
          {(!report || error || report.recent.length > 0) && (
            <RecentTable
              rows={report?.recent}
              onInspectExecution={onInspectExecution}
              onVerify={onVerify}
              loading={loading}
              error={error}
              onRetry={onRetry}
            />
          )}
        </>
      )}
    </div>
  );
}

function GroupTable({
  title,
  description,
  rows,
  loading,
  labelOf,
  testId,
}: {
  title: string;
  description: string;
  rows: ValueGroupRow[] | undefined;
  loading?: boolean;
  labelOf: (key: string) => string;
  testId: string;
}) {
  return (
    <Panel title={title} description={description} bodyClassName="p-0">
      {loading && !rows ? (
        <TableSkeleton rows={4} className="p-3" />
      ) : (
        <Table data-testid={testId}>
          <TableHeader>
            <TableRow className="text-xs uppercase tracking-wide text-muted-foreground">
              <TableHead>Kind</TableHead>
              <TableHead className="text-right">Outcomes</TableHead>
              <TableHead className="text-right">Attributed</TableHead>
              <TableHead className="text-right">Failed</TableHead>
              <TableHead className="text-right">Per result</TableHead>
              <TableHead className="text-right">Lines</TableHead>
              <TableHead className="text-right">Per KLOC</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(rows ?? []).map((r) => (
              <TableRow key={r.key}>
                <TableCell>{labelOf(r.key)}</TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatInt(r.count)}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatCurrency(r.attributed_cost_usd)}
                </TableCell>
                <TableCell className="text-right tabular-nums">{formatInt(r.results.rejected + r.results.reverted)}</TableCell>
                <TableCell className="text-right tabular-nums">{money(r.results.cost_per_accepted ?? r.results.cost_per_result)}</TableCell>
                <TableCell className="text-right tabular-nums">
                  {r.lines_changed > 0 ? formatInt(r.lines_changed) : "—"}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {money(r.cost_per_kloc)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Panel>
  );
}

function TeamTable({ rows }: { rows: ValueTeamRow[] }) {
  return (
    <Panel title="By team" description="The team of the API key or member that reported the outcome." bodyClassName="p-0">
      <Table data-testid="value-by-team">
        <TableHeader>
          <TableRow className="text-xs uppercase tracking-wide text-muted-foreground">
            <TableHead>Team</TableHead>
            <TableHead className="text-right">Accepted</TableHead>
            <TableHead className="text-right">Not checked</TableHead>
            <TableHead className="text-right">Failed</TableHead>
            <TableHead className="text-right">Cost</TableHead>
            <TableHead className="text-right">Per result</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.team_id ?? "none"}>
              <TableCell>{r.team_id === null ? "No team" : r.name || `Team #${r.team_id}`}</TableCell>
              <TableCell className="text-right tabular-nums">{formatInt(r.results.accepted)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatInt(r.results.reported)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatInt(r.results.rejected + r.results.reverted)}</TableCell>
              <TableCell className="text-right tabular-nums">{formatCurrency(r.results.cost_usd)}</TableCell>
              <TableCell className="text-right tabular-nums">{money(r.results.cost_per_accepted ?? r.results.cost_per_result)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Panel>
  );
}

function Acceptance({ outcome, onVerify }: { outcome: ValueOutcome; onVerify?: AnalyticsSource["verifyOutcome"] }) {
  const [state, setState] = useState<"idle" | "saving" | "failed">("idle");
  const name = outcome.title || outcome.external_id || kindLabel(outcome.kind);
  const decide = (status: "accepted" | "rejected" | "reverted") => {
    if (!onVerify) return;
    setState("saving");
    onVerify(outcome, status).then(() => setState("idle"), () => setState("failed"));
  };
  const open = outcome.acceptance_status === "reported" || outcome.acceptance_status === "pending";
  return (
    <div className="flex flex-wrap items-center gap-1">
      <Badge variant={outcome.acceptance_status === "accepted" ? "secondary" : "outline"}>{STATUS_LABELS[outcome.acceptance_status] ?? outcome.acceptance_status}</Badge>
      {onVerify && open && (
        <>
          <Button size="sm" variant="ghost" disabled={state === "saving"} aria-label={`Accept ${name}`} onClick={() => decide("accepted")}><Check className="size-3.5" aria-hidden /></Button>
          <Button size="sm" variant="ghost" disabled={state === "saving"} aria-label={`Reject ${name}`} onClick={() => decide("rejected")}><X className="size-3.5" aria-hidden /></Button>
        </>
      )}
      {onVerify && outcome.acceptance_status === "accepted" && (
        <Button size="sm" variant="ghost" disabled={state === "saving"} aria-label={`Mark ${name} as reverted`} onClick={() => decide("reverted")}><Undo2 className="size-3.5" aria-hidden /></Button>
      )}
      {state === "failed" && <span role="alert" className="text-xs text-destructive">Not saved. Refresh and try again.</span>}
    </div>
  );
}

function RecentTable({
  rows,
  loading,
  error,
  onRetry,
  onInspectExecution,
  onVerify,
}: {
  rows: ValueOutcome[] | undefined;
  loading?: boolean;
  error?: Error | null;
  onRetry?: () => void;
  onInspectExecution?: (id: string) => void;
  onVerify?: AnalyticsSource["verifyOutcome"];
}) {
  return (
    <Panel
      title="Recent outcomes"
      description="The newest reports in the window, with what each one cost."
      bodyClassName="p-0"
    >
      {error && (
        <ErrorBanner message={error.message} onRetry={onRetry} className="m-3" />
      )}
      {loading && !rows ? (
        <TableSkeleton rows={6} className="p-3" />
      ) : (
        <Table data-testid="value-recent">
          <TableHeader>
            <TableRow className="text-xs uppercase tracking-wide text-muted-foreground">
              <TableHead>When</TableHead>
              <TableHead>Kind</TableHead>
              <TableHead>Outcome</TableHead>
              <TableHead>Checked</TableHead>
              <TableHead className="text-right">Lines</TableHead>
              <TableHead className="text-right">Requests</TableHead>
              <TableHead className="text-right">Attributed</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(rows ?? []).map((o) => {
              const lines = linesOf(o);
              return (
                <TableRow key={o.id}>
                  <TableCell className="whitespace-nowrap text-xs text-muted-foreground">
                    {formatDate(o.occurred_at)}
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline">{kindLabel(o.kind)}</Badge>
                    {o.workload_class && (
                      <span className="ml-1.5 text-xs text-muted-foreground">
                        {o.workload_class}
                      </span>
                    )}
                  </TableCell>
                  <TableCell className="max-w-[28rem]">
                    <div className="truncate">
                      {o.url ? (
                        <a
                          href={o.url}
                          target="_blank"
                          rel="noreferrer"
                          className="inline-flex max-w-full items-center gap-1 underline-offset-2 hover:underline"
                        >
                          <span className="truncate">
                            {o.title || o.external_id || kindLabel(o.kind)}
                          </span>
                          <ExternalLink
                            className="size-3 shrink-0 text-muted-foreground"
                            aria-hidden
                          />
                        </a>
                      ) : (
                        <span>
                          {o.title || o.external_id || kindLabel(o.kind)}
                        </span>
                      )}
                    </div>
                    {(o.repo || o.source) && (
                      <div className="truncate text-xs text-muted-foreground">
                        {[o.repo, o.source].filter(Boolean).join(" · ")}
                      </div>
                    )}
                    {o.execution_ids && o.execution_ids.length > 0 && (
                      <details className="mt-2 text-xs">
                        <summary className="cursor-pointer">{o.execution_ids.length} reported execution(s)</summary>
                        <p className="my-2 text-muted-foreground">Linked by the reporting application; not proof of a complete workflow.</p>
                        <ul className="space-y-2">{o.execution_ids.map((id) => <li key={id}>{onInspectExecution ? <button type="button" className="break-all text-left underline underline-offset-4" onClick={() => onInspectExecution(id)} aria-label={`Inspect execution ${id}`}>{id}</button> : <span className="break-all">{id}</span>}</li>)}</ul>
                      </details>
                    )}
                  </TableCell>
                  <TableCell><Acceptance outcome={o} onVerify={onVerify} /></TableCell>
                  <TableCell className="text-right tabular-nums">
                    {lines > 0 ? formatInt(lines) : "—"}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {o.attribution === "none"
                      ? "—"
                      : formatInt(o.attributed_requests)}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {o.attribution === "none" ? (
                      <span
                        className="text-muted-foreground"
                        title="Reported without execution ids or a window"
                      >
                        unattributed
                      </span>
                    ) : (
                      formatCurrency(o.attributed_cost_usd)
                    )}
                  </TableCell>
                </TableRow>
              );
            })}
            {rows && rows.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={7}
                  className="text-center text-muted-foreground"
                >
                  Nothing in this window.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      )}
    </Panel>
  );
}
