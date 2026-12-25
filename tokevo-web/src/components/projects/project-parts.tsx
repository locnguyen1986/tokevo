import type { ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { Badge, Progress } from "@tokevo/ui";
import { deltaOf, formatCurrency, formatDelta, parseNumber } from "@tokevo/analytics";

import { LinkTabs } from "@/components/capture/capture-ui";
import type { BudgetState } from "@/services/project-service";
import { budgetPercent } from "./project-model";

export function ProjectsTabs({ active }: { active: "projects" | "week" }) {
  return (
    <LinkTabs
      active={active}
      label="Projects sections"
      tabs={[{ id: "projects", label: "Projects", to: "/projects" }, { id: "week", label: "Weekly summary", to: "/projects/week" }]}
    />
  );
}

export function CostWithChange({ cost, previous }: { cost: string; previous: string }) {
  return (
    <span className="tabular-nums">
      <span className="text-sm font-medium">{formatCurrency(cost)}</span>
      <span className="ml-2 text-xs text-muted-foreground" title={`${formatCurrency(previous)} in the period before`}>
        {formatDelta(deltaOf(parseNumber(cost), parseNumber(previous)))}
      </span>
    </span>
  );
}

export function BudgetBar({ name, spent, budget, state }: { name: string; spent: string; budget: string; state: BudgetState }) {
  const percent = budgetPercent(spent, budget);
  return (
    <div className="min-w-40 space-y-1">
      <Progress value={Math.min(percent, 100)} aria-label={`${name}: ${percent}% of the monthly budget`} />
      <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground tabular-nums">
        <span>{formatCurrency(spent)} of {formatCurrency(budget)}</span>
        {state === "over" ? <Badge variant="destructive">Over budget</Badge> : null}
        {state === "near" ? <Badge variant="outline">Near budget</Badge> : null}
      </div>
    </div>
  );
}

export function LimitsLink({ children }: { children: ReactNode }) {
  return <Link to="/admin/organization/limits" className="text-primary underline-offset-2 hover:underline">{children}</Link>;
}
