import { useCallback, useMemo, type ReactNode } from "react";
import { useLocation, useNavigate } from "@tanstack/react-router";
import {
  AnalyticsWorkspace,
  type AnalyticsSource,
  type AnalyticsViewState,
  parseViewState,
  serializeViewState,
} from "@tokevo/analytics";
import { searchAsStrings, tidySearch, type SearchRecord } from "@/lib/search-record";

export function UrlAnalyticsWorkspace({ source, header, preserve = [], depth }: {
  source: AnalyticsSource;
  header?: ReactNode;
  preserve?: string[];
  depth?: "simple" | "advanced";
}) {
  const location = useLocation();
  const navigate = useNavigate();
  const search = useMemo(() => searchAsStrings(location.search as SearchRecord), [location.search]);
  const state = useMemo(() => parseViewState(search), [search]);
  const onStateChange = useCallback((patch: Partial<AnalyticsViewState>) => {
    const nextState: AnalyticsViewState = { ...state, ...patch, filters: patch.filters ?? state.filters };
    const next: Record<string, string> = { ...serializeViewState(nextState) };
    for (const key of preserve) {
      if (search[key]) next[key] = search[key];
    }
    void navigate({ to: location.pathname, search: tidySearch(next), replace: true });
  }, [state, preserve, search, navigate, location.pathname]);
  return <AnalyticsWorkspace source={source} state={state} onStateChange={onStateChange} header={header} depth={depth} />;
}
