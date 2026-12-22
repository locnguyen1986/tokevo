import { useEffect, useState } from "react";
import { usageService } from "@/services/admin-service";
import { isDemoModel } from "./setup-model";

const EVERY_MS = 3_000;
const AFTER_FIRST_MS = 15_000;

export interface LatestRequest {
  /** The caller's newest answered request, once there is one. */
  request: GenerationRow | null;
  /** A newer request that failed, so a wrong key or model is not silent. */
  failure: GenerationRow | null;
}

const failedRow = (row: GenerationRow) => Boolean(row.error_class) || (row.status ?? 200) >= 400;

/** Whether the caller has made a request yet, beyond the demo's own. */
export async function hasStarted(): Promise<boolean> {
  const { data } = await usageService.listMyRequests({ limit: 20 });
  return (data ?? []).some((row) => !isDemoModel(row.model) && !failedRow(row));
}

/**
 * Follows the caller's own newest requests while the page is visible. A demo
 * request made before the page opened (`tokevo up` proves itself with one) is
 * not the team's first request.
 */
export function useLatestRequest(enabled: boolean): LatestRequest {
  const [latest, setLatest] = useState<LatestRequest>({ request: null, failure: null });
  const [opened] = useState(() => Date.now());
  const arrived = latest.request !== null;
  useEffect(() => {
    if (!enabled) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;
    const check = async () => {
      if (document.visibilityState === "visible") {
        try {
          const { data } = await usageService.listMyRequests({ limit: 5 });
          if (stopped) return;
          const rows = (data ?? []).filter((row) => !isDemoModel(row.model) || Date.parse(row.created_at) > opened);
          const request = rows.find((row) => !failedRow(row)) ?? null;
          setLatest({ request, failure: rows[0] && failedRow(rows[0]) ? rows[0] : null });
        } catch {
          // The next check tries again; the page works without this panel.
        }
      }
      if (!stopped) timer = setTimeout(() => void check(), arrived ? AFTER_FIRST_MS : EVERY_MS);
    };
    void check();
    return () => { stopped = true; clearTimeout(timer); };
  }, [enabled, arrived, opened]);
  return latest;
}
