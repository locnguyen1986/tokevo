import { X } from "lucide-react";
import { Button } from "@tokevo/ui";
import type { AnalyticsFilters, FilterKey } from "../types";
import { FILTER_LABELS } from "../lib/state";
import { cn } from "../lib/cn";

export interface FilterChipsProps {
  filters: AnalyticsFilters;
  /** Resolves a value to its display name (an API key's name, a member's email). */
  labelFor: (key: FilterKey, value: string) => string;
  onRemove: (key: FilterKey) => void;
  onClear: () => void;
  className?: string;
}

// Keyed by every filter, so a new filter key does not compile until it has a
// place here: a filter without a chip narrows the page with nothing saying so.
const POSITION: Record<FilterKey, number> = {
  organizationId: 0,
  teamId: 1,
  userId: 2,
  agentId: 3,
  apiKeyId: 4,
  model: 5,
  provider: 6,
  client: 7,
  tag: 8,
};
const ORDER = (Object.keys(POSITION) as FilterKey[]).sort((a, b) => POSITION[a] - POSITION[b]);

/** The active filters as removable chips; renders nothing when there are none. */
export function FilterChips({ filters, labelFor, onRemove, onClear, className }: FilterChipsProps) {
  const active = ORDER.filter((k) => filters[k]);
  if (active.length === 0) return null;
  return (
    <div className={cn("flex flex-wrap items-center gap-2", className)} data-testid="analytics-filters">
      <span className="text-xs text-muted-foreground">Filtered by</span>
      {active.map((key) => {
        const value = filters[key] as string;
        const resolved = labelFor(key, value);
        const label = key === "userId" && resolved === `Member #${value}`
          ? `Name unavailable (#${value})`
          : resolved;
        return (
          <span
            key={key}
            className="inline-flex max-w-full items-center gap-1 rounded-full border border-border bg-muted/60 pl-2.5 pr-1 py-0.5 text-xs"
          >
            <span className="text-muted-foreground">{FILTER_LABELS[key]}</span>
            <span className="max-w-[220px] truncate font-medium" title={label === value ? value : `${label} (ID: ${value})`}>
              {label}
            </span>
            <button
              type="button"
              onClick={() => onRemove(key)}
              className="ml-0.5 flex size-4 items-center justify-center rounded-full text-muted-foreground hover:bg-muted hover:text-foreground"
              aria-label={`Remove ${FILTER_LABELS[key]} filter`}
            >
              <X className="size-3" aria-hidden />
            </button>
          </span>
        );
      })}
      {active.length > 1 && (
        <Button variant="ghost" size="xs" onClick={onClear}>
          Clear all
        </Button>
      )}
    </div>
  );
}
