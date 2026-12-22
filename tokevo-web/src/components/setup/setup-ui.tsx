import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

/** One section of the setup page: a heading, its state on the right, and the content. */
export function Step({ id, title, state, children }: { id: string; title: string; state: string; children: ReactNode }) {
  return (
    <section aria-labelledby={`setup-${id}`} data-testid={`setup-${id}`} className="space-y-4 border-t py-7">
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
        <h2 id={`setup-${id}`} className="text-xl font-semibold tracking-tight">{title}</h2>
        <span className="text-sm text-muted-foreground">{state}</span>
      </div>
      {children}
    </section>
  );
}

export function Note({ children }: { children: ReactNode }) {
  return <p className="max-w-prose text-sm leading-relaxed text-muted-foreground">{children}</p>;
}

export function Problem({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="max-w-prose break-words rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm leading-relaxed text-destructive">
      {children}
    </p>
  );
}

/** One option of a pressed-button group. */
export function Choice({ on, onClick, disabled, title, sub }: { on: boolean; onClick: () => void; disabled?: boolean; title: string; sub?: string }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "min-h-11 cursor-pointer rounded-md border px-4 py-2 text-left text-sm font-medium outline-none transition-colors focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:cursor-not-allowed disabled:opacity-50",
        on ? "border-foreground bg-foreground text-background" : "bg-card hover:border-foreground/40",
      )}
    >
      <span className="block">{title}</span>
      {sub ? <span className={cn("mt-0.5 block text-xs font-normal", on ? "text-background/80" : "text-muted-foreground")}>{sub}</span> : null}
    </button>
  );
}

export const FIELD = "h-11 bg-card text-base md:text-sm";
