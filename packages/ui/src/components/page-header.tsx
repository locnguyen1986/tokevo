import type * as React from "react";

import { cn } from "../lib/utils";

interface PageHeaderProps extends Omit<React.ComponentProps<"div">, "title"> {
  title: React.ReactNode;
  description?: React.ReactNode;
  icon?: React.ReactNode;
  actions?: React.ReactNode;
  as?: "h1" | "h2" | "h3";
}

const TITLE_CLASSES_BY_LEVEL: Record<"h1" | "h2" | "h3", string> = {
  h1: "text-base font-semibold",
  h2: "text-2xl font-bold tracking-tight",
  h3: "text-lg font-semibold",
};

function PageHeader({
  title,
  description,
  icon,
  actions,
  as: Heading = "h2",
  className,
  ...props
}: PageHeaderProps) {
  return (
    <div
      data-slot="page-header"
      className={cn(
        "flex flex-wrap items-start justify-between gap-3",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-start gap-3">
        {icon != null && (
          <div
            aria-hidden="true"
            className="mt-1 shrink-0 text-muted-foreground [&_svg]:size-6"
          >
            {icon}
          </div>
        )}
        <div className="min-w-0">
          <Heading className={TITLE_CLASSES_BY_LEVEL[Heading]}>{title}</Heading>
          {description != null && (
            <p className="mt-1 text-muted-foreground">{description}</p>
          )}
        </div>
      </div>
      {actions != null && <div className="shrink-0">{actions}</div>}
    </div>
  );
}

export { PageHeader, type PageHeaderProps };
