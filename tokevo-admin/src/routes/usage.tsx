import { useCallback, useLayoutEffect, useMemo } from "react";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";
import {
  AnalyticsWorkspace,
  type AnalyticsViewState,
  invalidateAnalytics,
  parseViewState,
  serializeViewState,
} from "@tokevo/analytics";

import { platformAnalyticsSource } from "@/services/analytics-service";
import { useAuth } from "@/stores/auth-store";

type AnalyticsSearch = Record<string, string | number>;

function validateSearch(search: Record<string, unknown>): AnalyticsSearch {
  const out: AnalyticsSearch = {};
  for (const [k, v] of Object.entries(search)) {
    if (typeof v === "string" && v.trim() !== "") out[k] = v;
    else if (typeof v === "number" && Number.isFinite(v)) out[k] = v;
  }
  return out;
}

function PlatformAnalyticsPage() {
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/usage" });
  const state = useMemo(() => parseViewState(search), [search]);
  const userId = useAuth((s) => s.user?.id ?? "anonymous");
  const source = useMemo(() => platformAnalyticsSource({ userId }), [userId]);
  useLayoutEffect(() => {
    invalidateAnalytics();
  }, [userId]);

  const onStateChange = useCallback(
    (patch: Partial<AnalyticsViewState>) => {
      const next: AnalyticsViewState = { ...state, ...patch, filters: patch.filters ?? state.filters };
      const search: AnalyticsSearch = {};
      for (const [k, v] of Object.entries(serializeViewState(next))) search[k] = /^\d+$/.test(v) ? Number(v) : v;
      void navigate({ to: "/usage", search, replace: true });
    },
    [state, navigate],
  );

  return (
    <div className="space-y-6">
      <PageHeader
        title="Usage analytics"
        description="Requests, tokens, spend, latency and outcomes across every organization. Drill into an organization, a model or a member from any breakdown."
      />
      <AnalyticsWorkspace source={source} state={state} onStateChange={onStateChange} />
    </div>
  );
}

export const Route = createFileRoute("/usage")({
  validateSearch,
  component: PlatformAnalyticsPage,
});
