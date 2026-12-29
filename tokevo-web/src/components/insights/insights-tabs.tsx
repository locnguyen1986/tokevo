import { Link } from "@tanstack/react-router";

import { TAB_ACTIVE, TAB_LINK, TAB_LIST } from "@/components/capture/capture-ui";
import { cn } from "@/lib/utils";
import type { SearchRecord } from "@/lib/search-record";
import { viewSearch, type InsightsView } from "./insights-search";

const TABS: { id: InsightsView; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "delivery", label: "Delivery" },
  { id: "efficiency", label: "Efficiency" },
  { id: "people", label: "Team activity" },
];

export function InsightsViewTabs({ active, search, captureOn }: { active: InsightsView; search: SearchRecord; captureOn: boolean }) {
  return (
    <nav aria-label="Insights sections" className={TAB_LIST}>
      {TABS.map((t) => (
        <Link key={t.id} to="/insights" search={viewSearch(search, t.id)} aria-current={t.id === active ? "page" : undefined} className={cn(TAB_LINK, t.id === active && TAB_ACTIVE)}>
          {t.label}
        </Link>
      ))}
      {captureOn ? <Link to="/insights/captures" className={TAB_LINK}>Captured data</Link> : null}
    </nav>
  );
}
