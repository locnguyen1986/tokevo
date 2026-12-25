import { useEffect, useRef, useState } from "react";
import { Link } from "@tanstack/react-router";
import { Button, toast } from "@tokevo/ui";
import { ErrorBanner, Panel, formatInt } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { captureService, type CaptureImport, type CaptureImportState, type CaptureOverview } from "@/services/capture-service";
import { errorMessage } from "./capture-access";
import { ImportDialog } from "./capture-import-dialog";
import { clockTime, shortDateTime, type Tone } from "./capture-model";
import { Pill } from "./capture-ui";

const POLL_MS = 2000;
const SHOWN = 3;

const STATE: Record<CaptureImportState, { label: string; tone: Tone }> = {
  running: { label: "Running", tone: "info" },
  done: { label: "Finished", tone: "success" },
  failed: { label: "Failed", tone: "destructive" },
  cancelled: { label: "Cancelled", tone: "muted" },
  interrupted: { label: "Interrupted", tone: "warning" },
};

export function importResult(i: CaptureImport): string[] {
  const calls = (n: number) => `${formatInt(n)} ${n === 1 ? "call" : "calls"}`;
  const out = [`${calls(i.imported)} imported`];
  if (i.already_stored) out.push(`${calls(i.already_stored)} already here`);
  if (i.skipped_retention) out.push(`${calls(i.skipped_retention)} past retention`);
  if (i.skipped_unreadable) out.push(`${calls(i.skipped_unreadable)} not readable`);
  if (i.content_too_large) out.push(`${calls(i.content_too_large)} too large, read without their text`);
  return out;
}

export function ImportPanel({ orgId, overview, disabled, onFinished }: { orgId: number | undefined; overview: CaptureOverview; disabled: boolean; onFinished: () => void }) {
  const [open, setOpen] = useState(false);
  const imports = useLoaded(() => captureService.listImports(), [orgId], Boolean(orgId) && !disabled);
  const running = imports.data?.some((i) => i.state === "running") ?? false;
  const wasRunning = useRef(false);
  const { reload } = imports;

  useEffect(() => {
    if (!running) return;
    const t = setInterval(reload, POLL_MS);
    return () => clearInterval(t);
  }, [running, reload]);
  useEffect(() => {
    if (wasRunning.current && !running) onFinished();
    wasRunning.current = running;
  }, [running, onFinished]);

  const off = overview.settings.mode === "off";
  return (
    <Panel title="Import from Langfuse" description="Bring model calls recorded in Langfuse into captured data, as history you can read, search and export.">
      <div className="space-y-3">
        {imports.error ? <ErrorBanner message={`Could not load the imports: ${imports.error}`} onRetry={reload} /> : null}
        {(imports.data ?? []).slice(0, SHOWN).map((i) => <ImportCard key={i.id} item={i} onChanged={reload} />)}
        <Button variant="outline" size="sm" onClick={() => setOpen(true)} disabled={disabled || off || running}>Import from Langfuse…</Button>
        {off ? <p className="text-xs text-muted-foreground">Turn capture on first. The import follows the same mode, redaction and retention.</p> : null}
      </div>
      <ImportDialog open={open} onOpenChange={setOpen} onStarted={reload} />
    </Panel>
  );
}

export function ImportCard({ item: i, onChanged }: { item: CaptureImport; onChanged: () => void }) {
  const [busy, setBusy] = useState(false);
  const cancel = async () => {
    setBusy(true);
    try {
      await captureService.cancelImport(i.id);
      toast.success("Import cancelled. Calls already imported stay.");
    } catch (err) {
      toast.error(errorMessage(err, "The import could not be cancelled."));
    } finally {
      setBusy(false);
      onChanged();
    }
  };
  const state = STATE[i.state];
  return (
    <div className="space-y-1.5 rounded-lg border border-border px-3 py-2.5" data-testid="capture-import">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 truncate text-sm font-medium" title={i.base_url}>{i.base_url.replace(/^https?:\/\//, "")}</span>
        <Pill tone={state.tone}>{state.label}</Pill>
      </div>
      <p className="text-xs text-muted-foreground">{shortDateTime(i.read_from)} to {shortDateTime(i.to)}</p>
      <p className="text-xs" role={i.state === "running" ? "status" : undefined}>{importResult(i).join(" · ")}</p>
      {i.state === "running" && i.waiting_until ? <p className="text-xs text-muted-foreground">Langfuse asked Tokevo to wait until {clockTime(i.waiting_until)}.</p> : null}
      {i.limit_reached ? <p className="text-xs text-warning">Stopped at the limit for one import. Start another one for the same range to go on.</p> : null}
      {i.error ? <p className="text-xs text-destructive">{i.error}</p> : null}
      {i.state === "running" ? (
        <Button variant="outline" size="xs" onClick={() => void cancel()} disabled={busy}>{busy ? "Cancelling…" : "Cancel import"}</Button>
      ) : i.imported > 0 ? (
        <Link to="/insights/captures" search={{ client: "langfuse", range: "all" }} className="text-xs text-primary hover:underline">See the imported calls</Link>
      ) : null}
    </div>
  );
}
