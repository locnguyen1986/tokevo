import { useState } from "react";
import { Button, Input, Progress, toast } from "@tokevo/ui";
import { Panel } from "@tokevo/analytics";

import { captureService, type CaptureOverview } from "@/services/capture-service";
import { errorMessage } from "./capture-access";
import { formatBytes } from "./capture-model";
import { Pill } from "./capture-ui";

const GB = 1024 ** 3;

export function StoragePanel({ overview, disabled, onSaved }: { overview: CaptureOverview; disabled: boolean; onSaved: () => void }) {
  const s = overview.storage ?? { used_bytes: 0, limit_bytes: 0, state: "ok" };
  const own = overview.settings.storage_limit_bytes ?? 0;
  const before = own ? String(Math.round((own / GB) * 100) / 100) : "";
  const [limit, setLimit] = useState(before);
  const [busy, setBusy] = useState(false);
  const n = limit.trim() === "" ? 0 : Number(limit);
  const valid = Number.isFinite(n) && n >= 0 && n <= 1_000_000;
  const byOperator = s.limit_bytes > 0 && s.limit_bytes !== own;
  const percent = s.limit_bytes ? Math.min(100, (s.used_bytes / s.limit_bytes) * 100) : 0;
  const save = async () => {
    setBusy(true);
    try {
      await captureService.updateSettings({ storage_limit_bytes: Math.round(n * GB) });
      toast.success(n ? `Storage limit: ${limit.trim()} GB` : "No storage limit of your own");
      onSaved();
    } catch (err) {
      toast.error(errorMessage(err, "The limit could not be saved."));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Panel
      title="Storage"
      actions={s.state === "ok" ? undefined : <Pill tone={s.state === "full" ? "destructive" : "warning"}>{s.state === "full" ? "Full" : "Almost full"}</Pill>}
    >
      <div className="space-y-3" data-testid="capture-storage">
        <div className="space-y-1.5">
          <p className="text-sm tabular-nums"><b>{formatBytes(s.used_bytes)}</b>{s.limit_bytes ? ` of ${formatBytes(s.limit_bytes)}` : " used, no limit"}</p>
          {s.limit_bytes ? <Progress value={percent} aria-label="Storage used" /> : null}
        </div>
        {s.state === "full" ? <p role="status" className="text-xs text-destructive">New calls are recorded as figures without text. Requests still work. Purge data, shorten the retention or raise the limit.</p> : null}
        {s.state === "near" ? <p role="status" className="text-xs text-warning">When it is full, new calls are recorded as figures without text. Requests still work.</p> : null}
        <div className="flex flex-wrap items-center gap-2">
          <label htmlFor="storage-limit" className="text-sm">Your limit</label>
          <Input id="storage-limit" type="number" min={0} step="any" value={limit} placeholder="None" disabled={disabled || busy} aria-invalid={!valid} onChange={(e) => setLimit(e.target.value)} className="w-24" />
          <span className="text-sm text-muted-foreground">GB</span>
          {limit.trim() !== before && valid ? <Button size="xs" disabled={disabled || busy} onClick={() => void save()}>Save</Button> : null}
        </div>
        <p className="text-xs text-muted-foreground">{byOperator ? `The platform allows ${formatBytes(s.limit_bytes)}. ` : ""}Measured about once a minute. Exports are not counted.</p>
      </div>
    </Panel>
  );
}
