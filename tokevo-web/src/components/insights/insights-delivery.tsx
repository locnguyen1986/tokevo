import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ArrowRight } from "lucide-react";
import { Button, Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@tokevo/ui";
import { EmptyState, ErrorBanner, KpiTile, Panel, formatCount, formatCurrency, formatDate, formatInt, parseNumber } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { ProjectBreakdownSheet } from "@/components/projects/project-breakdown";
import { sourceName } from "@/components/projects/project-model";
import { BudgetBar, CostWithChange, LimitsLink } from "@/components/projects/project-parts";
import type { SearchRecord } from "@/lib/search-record";
import { economicsService } from "@/services/economics-service";
import { projectService, type ProjectCost, type ProjectCosts } from "@/services/project-service";
import { useUIPreferences } from "@/stores/ui-preferences-store";
import { PROJECT_SORTS, closedTickets, pullRequests, reportedTwoWays, resultTile, sortProjects, type LinkedResults, type ProjectSort } from "./insights-model";
import { RunsPanel } from "./insights-runs";
import { InsightsWeekPage, RESULTS_GUIDE, ReportTile, Tiles, useWeekReport, type WeekContext } from "./insights-week";

const ROW = "grid w-full grid-cols-2 gap-x-4 gap-y-1 px-4 py-3 text-left md:grid-cols-[minmax(0,2fr)_minmax(0,1.6fr)_minmax(0,1.3fr)_minmax(0,1.1fr)] md:items-center";
const SMALL_LABEL = "text-xs text-muted-foreground md:hidden";

export function InsightsDeliveryPage({ search }: { search: SearchRecord }) {
  return (
    <InsightsWeekPage view="delivery" search={search} describe={(name) => `What each project and each result of ${name} cost.`}>
      {(context) => <Delivery {...context} />}
    </InsightsWeekPage>
  );
}

function Delivery({ orgId, week, window, query, reports }: WeekContext) {
  const advanced = useUIPreferences((s) => s.detailMode) === "advanced";
  const costs = useLoaded(() => projectService.costs(window), [orgId, window.start, window.end], week.projects > 0);
  const value = useWeekReport({ reports, query }, "value", reports.value);
  const [opened, setOpened] = useState<ProjectCost | null>(null);
  const budgets = (costs.data?.projects ?? []).filter((p) => p.project.monthly_budget_usd && p.budget_state !== "none" && !p.project.archived_at);
  return (
    <>
      <Tiles>
        <ReportTile label="Merged pull requests" report={value} show={(v) => resultTile(pullRequests(v))} />
        <ReportTile label="Cost of pull requests" report={value} show={(v) => linkedCost(pullRequests(v))} />
        <ReportTile label="Closed tickets" report={value} show={(v) => resultTile(closedTickets(v))} />
        <ReportTile label="Cost of tickets" report={value} show={(v) => linkedCost(closedTickets(v))} />
      </Tiles>

      {week.projects === 0 ? (
        <Panel title="Projects">
          <EmptyState title="No projects yet" description="Give a repository, an application or an API key a name, and see what it costs." />
          <div className="flex justify-center"><Button asChild size="sm"><Link to="/projects">Create a project</Link></Button></div>
        </Panel>
      ) : costs.error ? (
        <ErrorBanner message={`Could not load the projects: ${costs.error}`} onRetry={costs.reload} />
      ) : costs.data ? (
        <Projects costs={costs.data} onOpen={setOpened} />
      ) : <p role="status" className="text-sm text-muted-foreground">Loading projects…</p>}

      <RunsPanel orgId={orgId} window={window} />

      <Panel title="Reported results" description="Only work linked to a result has a cost here. It can be from an earlier week." data-testid="week-results">
        {value.error ? <ErrorBanner message="The results could not be loaded." onRetry={value.refetch} />
          : value.data ? <Results prs={pullRequests(value.data)} tickets={closedTickets(value.data)} twoWays={reportedTwoWays(value.data)} />
            : <p role="status" className="text-sm text-muted-foreground">Loading…</p>}
      </Panel>

      {budgets.length > 0 ? (
        <Panel title="Budgets this month" description="The calendar month so far, in UTC. A project budget never stops a request.">
          <ul className="grid gap-x-8 gap-y-4 md:grid-cols-2">
            {budgets.map((p) => (
              <li key={p.project.id} className="space-y-1">
                <p className="text-sm font-medium">{p.project.name}</p>
                <BudgetBar name={p.project.name} spent={p.month_cost_usd} budget={p.project.monthly_budget_usd!} state={p.budget_state} />
              </li>
            ))}
          </ul>
          <p className="mt-3 text-xs text-muted-foreground"><LimitsLink>Set a usage limit</LimitsLink> to stop requests.</p>
        </Panel>
      ) : null}

      {advanced ? <GitHubEvidencePanel orgId={orgId} /> : null}
      {opened ? <ProjectBreakdownSheet project={opened.project} window={window} summary={<ProjectSummary row={opened} />} onClose={() => setOpened(null)} /> : null}
    </>
  );
}

function linkedCost(r: LinkedResults): { value: string; hint: string } {
  if (r.reports === 0) return { value: "—", hint: "Nothing reported yet" };
  const undone = r.rejected + r.reverted;
  return { value: formatCurrency(r.cost), hint: undone > 0 ? `${formatInt(undone)} rejected or reverted` : "Linked work" };
}

function Projects({ costs, onOpen }: { costs: ProjectCosts; onOpen: (p: ProjectCost) => void }) {
  const [sort, setSort] = useState<ProjectSort>("cost");
  const rows = sortProjects(costs.projects, sort);
  const top = Math.max(...costs.projects.map((p) => parseNumber(p.cost_usd)), parseNumber(costs.unassigned.cost_usd), 0);
  return (
    <Panel
      title="Projects"
      description="A request that matches two projects counts in both."
      bodyClassName="p-0"
      data-testid="week-projects"
      actions={
        <Select value={sort} onValueChange={(v) => setSort(v as ProjectSort)}>
          <SelectTrigger size="sm" className="min-w-44" aria-label="Sort projects"><SelectValue /></SelectTrigger>
          <SelectContent>{PROJECT_SORTS.map((s) => <SelectItem key={s.id} value={s.id}>{s.label}</SelectItem>)}</SelectContent>
        </Select>
      }
    >
      <div className={`${ROW} hidden border-b border-border bg-muted/40 text-xs font-medium text-muted-foreground md:grid`} aria-hidden>
        <span>Project</span><span>Cost</span><span>Pull requests</span><span>Tickets</span>
      </div>
      {rows.length === 0 ? <p className="p-4 text-sm text-muted-foreground">No project had requests in this week.</p> : (
        <ul className="divide-y divide-border">
          {rows.map((p) => (
            <li key={p.project.id}>
              <button type="button" onClick={() => onOpen(p)} className={`${ROW} hover:bg-muted/50 focus-visible:outline focus-visible:outline-2 focus-visible:outline-foreground`}>
                <span className="col-span-2 min-w-0 truncate text-sm font-medium md:col-span-1">{p.project.name}{p.project.archived_at ? <span className="ml-2 text-xs font-normal text-muted-foreground">Archived</span> : null}</span>
                <span className="col-span-2 md:col-span-1"><CostWithChange cost={p.cost_usd} previous={p.previous_cost_usd} /><Bar value={parseNumber(p.cost_usd)} top={top} /></span>
                <ResultCell label="Pull requests" count={p.outcomes.merged_pull_requests} each={p.outcomes.cost_per_pull_request} />
                <ResultCell label="Tickets" count={p.outcomes.closed_tickets} each={p.outcomes.cost_per_ticket} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {costs.unassigned.requests > 0 ? (
        <div className={`${ROW} border-t border-border`}>
          <span className="col-span-2 text-sm text-muted-foreground md:col-span-1">Not in a project</span>
          <span className="col-span-2 md:col-span-1"><CostWithChange cost={costs.unassigned.cost_usd} previous={costs.unassigned.previous_cost_usd} /><Bar value={parseNumber(costs.unassigned.cost_usd)} top={top} /></span>
        </div>
      ) : null}
      <p className="border-t border-border px-4 py-3"><Link to="/projects" className="inline-flex items-center gap-1 text-sm font-medium text-primary underline-offset-2 hover:underline">Create and edit projects<ArrowRight className="size-3.5" aria-hidden /></Link></p>
    </Panel>
  );
}

function Bar({ value, top }: { value: number; top: number }) {
  return <span className="mt-1 block h-1.5 max-w-56 overflow-hidden rounded-full bg-muted" aria-hidden><span className="block h-full rounded-full bg-primary" style={{ width: `${top > 0 ? (value / top) * 100 : 0}%` }} /></span>;
}

function ResultCell({ label, count, each }: { label: string; count: number; each: string | null }) {
  return (
    <span className="min-w-0 text-sm tabular-nums">
      <span className={`${SMALL_LABEL} block`}>{label}</span>
      {count > 0 ? <>{formatInt(count)}{each !== null ? <span className="ml-1.5 text-xs text-muted-foreground">{formatCurrency(each)} each</span> : null}</> : <span className="text-muted-foreground">—</span>}
    </span>
  );
}

function ProjectSummary({ row }: { row: ProjectCost }) {
  const { outcomes, project } = row;
  const each = (count: number, noun: string, cost: string | null) => (count > 0 ? `${formatCount(count, noun)}${cost !== null ? `, ${formatCurrency(cost)} each` : ""}` : "None reported");
  return (
    <div className="space-y-4">
      <KpiTile label="Cost this week" value={formatCurrency(row.cost_usd)} hint={`${formatCurrency(row.previous_cost_usd)} the week before · ${formatCount(row.requests, "request")}`} />
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
        <dt className="text-muted-foreground">Pull requests</dt><dd>{each(outcomes.merged_pull_requests, "merged pull request", outcomes.cost_per_pull_request)}</dd>
        <dt className="text-muted-foreground">Tickets</dt><dd>{each(outcomes.closed_tickets, "closed ticket", outcomes.cost_per_ticket)}</dd>
        <dt className="text-muted-foreground">Tags and keys</dt><dd className="min-w-0 break-words">{project.sources.map(sourceName).join(", ") || "No tag or key yet"}</dd>
      </dl>
      {project.monthly_budget_usd && row.budget_state !== "none" ? <div className="space-y-1"><p className="text-sm text-muted-foreground">Budget this month</p><BudgetBar name={project.name} spent={row.month_cost_usd} budget={project.monthly_budget_usd} state={row.budget_state} /></div> : null}
    </div>
  );
}

function Results({ prs, tickets, twoWays }: { prs: LinkedResults; tickets: LinkedResults; twoWays: boolean }) {
  if (prs.reports + tickets.reports === 0) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">Nothing was reported in this week. Report merged pull requests or closed tickets, and link them to their requests, to see what one costs.</p>
        <Button size="sm" variant="outline" asChild><a href={RESULTS_GUIDE} target="_blank" rel="noreferrer">Read the guide</a></Button>
      </div>
    );
  }
  return (
    <div className="space-y-4">
      <div className="grid gap-6 md:grid-cols-2">
        <ResultList title="Pull requests" r={prs} />
        <ResultList title="Tickets" r={tickets} />
      </div>
      {twoWays ? <p className="text-xs text-muted-foreground">Pull requests came from the GitHub App and from your own reports. One that came both ways counts twice.</p> : null}
    </div>
  );
}

function ResultList({ title, r }: { title: string; r: LinkedResults }) {
  const rows: [string, string][] = [
    ["Accepted", formatInt(r.accepted)], ["Reported, not checked", formatInt(r.reported)], ["Pending", formatInt(r.pending)], ["Rejected or reverted", formatInt(r.rejected + r.reverted)],
    ["Cost of the linked work", formatCurrency(r.cost)], ["Cost of one", r.each === null ? "—" : formatCurrency(r.each)],
  ];
  return (
    <section className="min-w-0">
      <h4 className="mb-1 text-sm font-medium">{title}</h4>
      <dl className="divide-y divide-border">
        {rows.map(([label, figure]) => <div key={label} className="flex justify-between gap-4 py-1.5 text-sm"><dt className="text-muted-foreground">{label}</dt><dd className="font-medium tabular-nums">{figure}</dd></div>)}
      </dl>
    </section>
  );
}

function GitHubEvidencePanel({ orgId }: { orgId: number }) {
  const loaded = useLoaded(() => Promise.all([economicsService.mappings(), economicsService.evidence()]).then(([m, e]) => ({ configured: m.configured && m.data.length > 0, rows: m.organization_id === orgId && e.organization_id === orgId ? e.data : [] })), [orgId]);
  return (
    <Panel title="Recent GitHub pull requests" description="What the GitHub App saw last, not the whole week. A pull request counts when it is merged, its checks passed and nobody reverted it for 14 days." data-testid="week-github">
      {loaded.error ? <ErrorBanner message="Could not load the GitHub evidence." onRetry={loaded.reload} />
        : !loaded.data ? <p role="status" className="text-sm text-muted-foreground">Loading…</p>
          : loaded.data.rows.length === 0 ? <p className="text-sm text-muted-foreground">{loaded.data.configured ? "No pull request with a Tokevo run link yet." : "GitHub is not connected to this organization."} <Link to="/admin/organization/settings" className="text-primary underline underline-offset-2">Open the settings</Link></p>
            : (
              <ul className="divide-y divide-border">
                {loaded.data.rows.slice(0, 20).map((e) => (
                  <li key={`${e.installation_id}:${e.repository}:${e.pr_number}`} className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 py-2 text-sm">
                    <a href={`https://github.com/${e.repository}/pull/${e.pr_number}`} target="_blank" rel="noreferrer" className="min-w-0 break-words font-medium underline-offset-2 hover:underline">{e.repository} #{e.pr_number}</a>
                    <span className="text-xs text-muted-foreground">{[e.reverted_at ? `Reverted ${formatDate(e.reverted_at)}` : e.merged_at ? `Merged ${formatDate(e.merged_at)}` : "Not merged", e.ci_green ? "checks passed" : "checks pending or failing", e.state.replace(/_/g, " ")].join(" · ")}</span>
                  </li>
                ))}
              </ul>
            )}
    </Panel>
  );
}
