import { useState, type ReactNode } from "react";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@tokevo/ui";
import { ErrorBanner, formatCount } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { projectService, type BreakdownRow, type Project, type ProjectWindow } from "@/services/project-service";
import { CostWithChange } from "./project-parts";

export function ProjectBreakdownSheet({ project, window, summary, onClose }: { project: Project; window: ProjectWindow; summary?: ReactNode; onClose: () => void }) {
  const [openedFrom] = useState(() => document.activeElement);
  const split = useLoaded(() => projectService.breakdown(project.id, window), [project.id, window.start, window.end]);
  return (
    <Sheet open onOpenChange={(open) => { if (!open) onClose(); }}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-lg" onCloseAutoFocus={(e) => { e.preventDefault(); if (openedFrom instanceof HTMLElement) openedFrom.focus(); }}>
        <SheetHeader>
          <SheetTitle>{project.name}</SheetTitle>
          <SheetDescription>Cost in the chosen period by model and by the team of the API key, with the change against the period before.</SheetDescription>
        </SheetHeader>
        <div className="space-y-6 px-4 pb-6">
          {summary}
          {split.error ? <ErrorBanner message={`Could not load the cost: ${split.error}`} onRetry={split.reload} /> : null}
          {split.loading && !split.data ? <p role="status" className="text-sm text-muted-foreground">Loading cost…</p> : null}
          {split.data ? <><Split title="Models" rows={split.data.models} /><Split title="Teams" rows={split.data.teams} unnamed="No team" /></> : null}
        </div>
      </SheetContent>
    </Sheet>
  );
}

function Split({ title, rows, unnamed = "" }: { title: string; rows: BreakdownRow[]; unnamed?: string }) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-semibold">{title}</h3>
      {rows.length === 0 ? <p className="text-sm text-muted-foreground">No requests in either period.</p> : (
        <ul className="divide-y divide-border">
          {rows.map((r, i) => (
            <li key={`${r.name}:${i}`} className="flex items-baseline justify-between gap-3 py-2">
              <span className="min-w-0 truncate text-sm">{r.name || unnamed}<span className="ml-2 text-xs text-muted-foreground">{formatCount(r.requests, "request")}</span></span>
              <CostWithChange cost={r.cost_usd} previous={r.previous_cost_usd} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
