import { useState } from "react";
import { Archive, ArchiveRestore, FolderKanban, Pencil, Plus } from "lucide-react";
import { Badge, Button, toast } from "@tokevo/ui";
import { EmptyState, ErrorBanner, KpiTile, Panel, deltaOf, formatCount, formatCurrency, parseNumber } from "@tokevo/analytics";

import { errorMessage } from "@/components/capture/capture-access";
import { HEADER_CELL, TableShell } from "@/components/people/people-cells";
import { useLoaded } from "@/components/people/people-data";
import { projectService, type Project, type ProjectCost, type ProjectCosts, type ProjectWindow } from "@/services/project-service";
import { ProjectBreakdownSheet } from "./project-breakdown";
import { nameFromTag, sourceName } from "./project-model";
import { BudgetBar, CostWithChange } from "./project-parts";
import { ProjectSheet, formOf, type ProjectForm } from "./project-sheet";

const BLANK: ProjectForm = { name: "", budget: "", sources: [] };

export function ProjectsAdmin({ orgId, window }: { orgId: number; window: ProjectWindow }) {
  const costs = useLoaded(() => projectService.costs(window), [orgId, window.start, window.end]);
  const all = useLoaded(() => projectService.list(), [orgId]);
  const suggestions = useLoaded(() => projectService.suggestions(), [orgId]);
  const [form, setForm] = useState<ProjectForm | null>(null);
  const [opened, setOpened] = useState<Project | null>(null);
  const reload = () => {
    costs.reload();
    all.reload();
    suggestions.reload();
  };
  const setArchived = async (project: Project, archived: boolean) => {
    try {
      await projectService.setArchived(project.id, archived);
      toast.success(archived ? `${project.name} archived` : `${project.name} is back`);
      reload();
    } catch (err) {
      toast.error(errorMessage(err, "The project could not be changed."));
    }
  };
  const archived = (all.data ?? []).filter((p) => p.archived_at);
  const none = all.data?.length === 0;

  return (
    <div className="space-y-6">
      {costs.error || all.error ? <ErrorBanner message={`Could not load the projects: ${costs.error ?? all.error}`} onRetry={reload} /> : null}
      {(costs.loading && !costs.data) || (all.loading && !all.data) ? <p role="status" className="text-sm text-muted-foreground">Loading projects…</p> : null}
      {none ? (
        <div className="space-y-3">
          <EmptyState
            icon={<FolderKanban className="size-4" aria-hidden />}
            title="No projects yet"
            description="Start a coding tool with tokevo launch from a repository. Its requests carry the tag repo:owner/name. Then create a project with that tag."
          />
          <div className="flex justify-center"><Button onClick={() => setForm(BLANK)}><Plus className="size-4" aria-hidden />New project</Button></div>
        </div>
      ) : null}
      {costs.data && all.data && !none ? (
        <>
          <Totals costs={costs.data} />
          <div className="flex justify-end"><Button onClick={() => setForm(BLANK)}><Plus className="size-4" aria-hidden />New project</Button></div>
          <CostTable costs={costs.data} onOpen={setOpened} onEdit={(p) => setForm(formOf(p))} onArchive={(p) => void setArchived(p, true)} />
        </>
      ) : null}
      {suggestions.data?.length ? (
        <Panel title="Repositories without a project" description="Tags that tokevo launch sent in the last 30 days and no project has.">
          <ul className="divide-y divide-border">
            {suggestions.data.map((s) => (
              <li key={s.tag} className="flex flex-wrap items-center justify-between gap-3 py-2">
                <span className="min-w-0 text-sm"><code>{s.tag}</code><span className="ml-2 text-xs text-muted-foreground">{formatCurrency(s.cost_usd)} · {formatCount(s.requests, "request")}</span></span>
                <Button size="sm" variant="outline" aria-label={`Create a project for ${s.tag}`} onClick={() => setForm({ name: nameFromTag(s.tag), budget: "", sources: [{ kind: "tag", value: s.tag }] })}>Create project</Button>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}
      {archived.length ? (
        <Panel title={`Archived projects (${archived.length})`} description="They keep their tags and keys, so these cannot be in another project.">
          <ul className="divide-y divide-border">
            {archived.map((p) => (
              <li key={p.id} className="flex items-center justify-between gap-3 py-2 text-sm">
                {p.name}
                <span className="flex gap-1">
                  <Button size="sm" variant="ghost" aria-label={`Edit ${p.name}`} onClick={() => setForm(formOf(p))}><Pencil className="size-4" aria-hidden /></Button>
                  <Button size="sm" variant="ghost" aria-label={`Unarchive ${p.name}`} onClick={() => void setArchived(p, false)}><ArchiveRestore className="size-4" aria-hidden /></Button>
                </span>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}
      {form ? <ProjectSheet key={form.id ?? form.name} orgId={orgId} initial={form} onClose={() => setForm(null)} onSaved={() => { setForm(null); reload(); }} /> : null}
      {opened ? <ProjectBreakdownSheet project={opened} window={window} onClose={() => setOpened(null)} /> : null}
    </div>
  );
}

function Totals({ costs }: { costs: ProjectCosts }) {
  const change = (f: { cost_usd: string; previous_cost_usd: string }) => deltaOf(parseNumber(f.cost_usd), parseNumber(f.previous_cost_usd));
  return (
    <div className="space-y-2">
      <div className="grid gap-3 sm:grid-cols-2">
        <KpiTile label="Organization" value={formatCurrency(costs.total.cost_usd)} delta={change(costs.total)} hint={formatCount(costs.total.requests, "request")} />
        <KpiTile label="Not in a project" value={formatCurrency(costs.unassigned.cost_usd)} delta={change(costs.unassigned)} hint={formatCount(costs.unassigned.requests, "request")} />
      </div>
      <p className="text-xs text-muted-foreground">A request that matches two projects counts in both, and once in the organization total.</p>
    </div>
  );
}

function CostTable({ costs, onOpen, onEdit, onArchive }: { costs: ProjectCosts; onOpen: (p: Project) => void; onEdit: (p: Project) => void; onArchive: (p: Project) => void }) {
  if (!costs.projects.length) return <p className="text-sm text-muted-foreground">Every project is archived and none had requests in this period.</p>;
  return (
    <TableShell caption="Cost by project">
      <thead className="border-b border-border bg-muted/40">
        <tr>
          <th scope="col" className={HEADER_CELL}>Project</th>
          <th scope="col" className={HEADER_CELL}>Cost</th>
          <th scope="col" className={HEADER_CELL}>Budget this month</th>
          <th scope="col" className={HEADER_CELL}>Outcomes</th>
          <th scope="col" className={HEADER_CELL}><span className="sr-only">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {costs.projects.map((row) => (
          <tr key={row.project.id} className="border-b border-border align-top last:border-b-0">
            <td className="p-3">
              <button type="button" onClick={() => onOpen(row.project)} className="text-left text-sm font-medium underline-offset-2 hover:underline">{row.project.name}</button>
              {row.project.archived_at ? <Badge variant="outline" className="ml-2">Archived</Badge> : null}
              <p className="text-xs text-muted-foreground">{row.project.sources.map(sourceName).join(", ") || "No tag or key yet"}</p>
            </td>
            <td className="p-3">
              <CostWithChange cost={row.cost_usd} previous={row.previous_cost_usd} />
              <p className="text-xs text-muted-foreground">{formatCount(row.requests, "request")}</p>
            </td>
            <td className="p-3">
              {row.project.monthly_budget_usd && row.budget_state !== "none"
                ? <BudgetBar name={row.project.name} spent={row.month_cost_usd} budget={row.project.monthly_budget_usd} state={row.budget_state} />
                : <span className="text-sm text-muted-foreground">None</span>}
            </td>
            <td className="p-3 text-sm text-muted-foreground">{outcomesText(row)}</td>
            <td className="p-3">
              {row.project.archived_at ? null : (
                <span className="flex justify-end gap-1">
                  <Button size="sm" variant="ghost" aria-label={`Edit ${row.project.name}`} onClick={() => onEdit(row.project)}><Pencil className="size-4" aria-hidden /></Button>
                  <Button size="sm" variant="ghost" aria-label={`Archive ${row.project.name}`} onClick={() => onArchive(row.project)}><Archive className="size-4" aria-hidden /></Button>
                </span>
              )}
            </td>
          </tr>
        ))}
      </tbody>
    </TableShell>
  );
}

function outcomesText({ outcomes }: ProjectCost): string {
  const each = (count: number, noun: string, cost: string | null) =>
    count ? `${formatCount(count, noun)}${cost ? ` · ${formatCurrency(cost)} each` : ""}` : "";
  const parts = [
    each(outcomes.merged_pull_requests, "merged pull request", outcomes.cost_per_pull_request),
    each(outcomes.closed_tickets, "closed ticket", outcomes.cost_per_ticket),
  ].filter(Boolean);
  return parts.join(", ") || "None reported";
}
