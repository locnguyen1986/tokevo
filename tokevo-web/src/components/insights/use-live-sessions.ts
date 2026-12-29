import { useEffect } from "react";
import { LIVE_REFRESH_MS, resolveWindow, useAnalyticsQuery, type InsightsSource } from "@tokevo/analytics";

export function useLiveSessions(source: InsightsSource) {
  const window = resolveWindow("7d", undefined, undefined);
  const live = useAnalyticsQuery(
    `${source.key}|insights-live-now|${JSON.stringify(window)}`,
    (signal) => source.sessions!({ window, filters: {} }, { live: true, limit: 50 }, signal),
    { ttlMs: LIVE_REFRESH_MS, scope: source.key },
  );
  const { refetch } = live;
  useEffect(() => {
    const id = setInterval(() => {
      if (document.visibilityState !== "hidden") refetch();
    }, LIVE_REFRESH_MS);
    return () => clearInterval(id);
  }, [refetch]);
  return live;
}
