import { useEffect, useState } from "react";
import { usageService } from "@/services/admin-service";
import { isDemoModel } from "./setup-model";

const EVERY_MS = 3_000;
const AFTER_FIRST_MS = 15_000;

export interface LatestRequest {
  request: GenerationRow | null;
  failure: GenerationRow | null;
}

const failedRow = (row: GenerationRow) => Boolean(row.error_class) || (row.status ?? 200) >= 400;

export async function hasStarted(): Promise<boolean> {
  const { data } = await usageService.listMyRequests({ limit: 20 });
  return (data ?? []).some((row) => !isDemoModel(row.model) && !failedRow(row));
}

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
        }
      }
      if (!stopped) timer = setTimeout(() => void check(), arrived ? AFTER_FIRST_MS : EVERY_MS);
    };
    void check();
    return () => { stopped = true; clearTimeout(timer); };
  }, [enabled, arrived, opened]);
  return latest;
}
