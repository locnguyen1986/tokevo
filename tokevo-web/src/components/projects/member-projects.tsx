import { FolderKanban } from "lucide-react";
import { EmptyState, ErrorBanner, formatCount, formatCurrency } from "@tokevo/analytics";

import { HEADER_CELL, TableShell } from "@/components/people/people-cells";
import { useLoaded } from "@/components/people/people-data";
import { projectService, type ProjectWindow } from "@/services/project-service";

export function MemberProjects({ orgId, window }: { orgId: number; window: ProjectWindow }) {
  const mine = useLoaded(() => projectService.mine(window), [orgId, window.start, window.end]);
  if (mine.error) return <ErrorBanner message={`Could not load your projects: ${mine.error}`} onRetry={mine.reload} />;
  if (!mine.data) return <p role="status" className="text-sm text-muted-foreground">Loading projects…</p>;
  if (!mine.data.length) {
    return (
      <EmptyState
        icon={<FolderKanban className="size-4" aria-hidden />}
        title="None of your requests are in a project"
        description="An administrator creates projects. Start a tool with tokevo launch from a repository, and your requests carry its name."
      />
    );
  }
  const totals = mine.data.some((p) => p.cost_usd !== undefined);
  return (
    <TableShell caption="Projects you worked on">
      <thead className="border-b border-border bg-muted/40">
        <tr>
          <th scope="col" className={HEADER_CELL}>Project</th>
          <th scope="col" className={HEADER_CELL}>Your part</th>
          {totals && <th scope="col" className={HEADER_CELL}>Whole project</th>}
        </tr>
      </thead>
      <tbody>
        {mine.data.map((p) => (
          <tr key={p.id} className="border-b border-border last:border-b-0">
            <td className="p-3 text-sm font-medium">{p.name}</td>
            <td className="p-3 text-sm tabular-nums">{formatCurrency(p.own_cost_usd)}<span className="ml-2 text-xs text-muted-foreground">{formatCount(p.own_requests, "request")}</span></td>
            {totals && <td className="p-3 text-sm tabular-nums">{formatCurrency(p.cost_usd)}<span className="ml-2 text-xs text-muted-foreground">{formatCount(p.requests ?? 0, "request")}</span></td>}
          </tr>
        ))}
      </tbody>
    </TableShell>
  );
}
