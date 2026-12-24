import type * as React from "react";

import { cn } from "../lib/utils";
import { Skeleton } from "./skeleton";

interface StatCardProps extends Omit<React.ComponentProps<"div">, "title"> {
  label: React.ReactNode;
  value: React.ReactNode;
  hint?: React.ReactNode;
  icon?: React.ReactNode;
  tone?: "default" | "primary" | "success" | "warning" | "destructive" | "info";
  loading?: boolean;
}

const TONE: Record<NonNullable<StatCardProps["tone"]>, string> = {
  default: "bg-muted text-muted-foreground",
  primary: "bg-primary/10 text-primary",
  success: "bg-success/10 text-success",
  warning: "bg-warning/10 text-warning",
  destructive: "bg-destructive/10 text-destructive",
  info: "bg-info/10 text-info",
};

function StatCard({
  label,
  value,
  hint,
  icon,
  tone = "default",
  loading = false,
  className,
  ...props
}: StatCardProps) {
  return (
    <div
      data-slot="stat-card"
      className={cn(
        "flex items-start gap-3 rounded-lg border border-border bg-card px-4 py-3.5 text-card-foreground",
        className,
      )}
      {...props}
    >
      {icon != null && (
        <div
          aria-hidden="true"
          className={cn(
            "mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-md [&_svg]:size-4",
            TONE[tone],
          )}
        >
          {icon}
        </div>
      )}
      <div className="min-w-0 flex-1">
        <p className="text-eyebrow text-muted-foreground">{label}</p>
        {loading ? (
          <Skeleton className="mt-1.5 h-7 w-24" data-slot="stat-card-skeleton" />
        ) : (
          <p className="mt-1 truncate text-2xl font-bold tabular-nums leading-7">{value}</p>
        )}
        {hint != null && <p className="mt-1 text-xs text-muted-foreground">{hint}</p>}
      </div>
    </div>
  );
}

export { StatCard, type StatCardProps };
