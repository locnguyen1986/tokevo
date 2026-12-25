import { useState, type FormEvent } from "react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  ToggleGroup,
  ToggleGroupItem,
  toast,
} from "@tokevo/ui";
import { formatInt } from "@tokevo/analytics";

import { captureService, type CaptureImportPreview, type LangfuseImportInput } from "@/services/capture-service";
import { errorMessage } from "./capture-access";
import { shortDateTime } from "./capture-model";

type KeyKind = "public_key" | "project_id";

export function importInput(form: { address: string; kind: KeyKind; id: string; secret: string; from: string; to: string }): LangfuseImportInput {
  const start = new Date(`${form.from}T00:00:00`);
  const end = new Date(`${form.to}T00:00:00`);
  end.setDate(end.getDate() + 1);
  return { base_url: form.address.trim(), [form.kind]: form.id.trim(), secret_key: form.secret.trim(), from: start.toISOString(), to: end.toISOString() };
}

export function previewWarnings(p: CaptureImportPreview): string[] {
  const out: string[] = [];
  if (p.expired > 0 || !p.expired_complete) {
    out.push(`${p.expired > 0 ? `${p.expired_complete ? "" : "More than "}${formatInt(p.expired)} older calls are` : "Older calls may be"} left out: this organization keeps captured data for ${p.retention_days} days, so they would be deleted at once.`);
  }
  if (p.mode === "metadata_only") out.push("Capture is set to metadata only, so prompts and answers are not imported.");
  if (!p.redact && p.mode === "full") out.push("Redaction is off, so secrets inside prompts and answers are stored as they are.");
  if (!p.count_complete || p.count > p.max_records) out.push(`One import stores at most ${formatInt(p.max_records)} calls. Start another one for the same range to go on.`);
  return out;
}

interface FormProps {
  onOpenChange: (open: boolean) => void;
  onStarted: () => void;
}

export function ImportDialog({ open, ...props }: FormProps & { open: boolean }) {
  return (
    <Dialog open={open} onOpenChange={props.onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <ImportForm {...props} />
      </DialogContent>
    </Dialog>
  );
}

function ImportForm({ onOpenChange, onStarted }: FormProps) {
  const [address, setAddress] = useState("https://cloud.langfuse.com");
  const [kind, setKind] = useState<KeyKind>("public_key");
  const [id, setId] = useState("");
  const [secret, setSecret] = useState("");
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [preview, setPreview] = useState<{ input: LangfuseImportInput; answer: CaptureImportPreview } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const datesOk = !from || !to || from <= to;
  const ready = Boolean(address.trim() && id.trim() && secret.trim() && from && to) && datesOk;

  const attempt = async (run: () => Promise<void>, fallback: string) => {
    setBusy(true);
    setError(null);
    try {
      await run();
    } catch (err) {
      setError(errorMessage(err, fallback));
    } finally {
      setBusy(false);
    }
  };
  const check = (e: FormEvent) => {
    e.preventDefault();
    if (!ready || busy) return;
    void attempt(async () => {
      const input = importInput({ address, kind, id, secret, from, to });
      setPreview({ input, answer: await captureService.previewImport(input) });
    }, "Langfuse could not be read.");
  };
  const start = (input: LangfuseImportInput) =>
    attempt(async () => {
      await captureService.createImport(input);
      toast.success("Import started");
      onOpenChange(false);
      onStarted();
    }, "The import could not be started.");

  return (
    <>
      <DialogHeader>
        <DialogTitle>Import from Langfuse</DialogTitle>
        <DialogDescription>
          {preview ? "Check what will be imported." : "Tokevo reads the model calls of one Langfuse project and adds them to captured data. Nothing in Langfuse changes."}
        </DialogDescription>
      </DialogHeader>
      {preview ? (
        <Review answer={preview.answer} />
      ) : (
        <form id="langfuse-import" onSubmit={check} className="space-y-3">
          <div className="space-y-1">
            <Label htmlFor="import-address">Langfuse address</Label>
            <Input id="import-address" type="url" value={address} onChange={(e) => setAddress(e.target.value)} autoComplete="off" spellCheck={false} />
            <p className="text-xs text-muted-foreground">Langfuse Cloud, or self-hosted Langfuse 4 or later at a public https address. For the US region use https://us.cloud.langfuse.com.</p>
          </div>
          <div className="space-y-1.5">
            <ToggleGroup type="single" variant="segmented" size="sm" value={kind} onValueChange={(v) => v && setKind(v as KeyKind)} aria-label="Sign in to Langfuse with">
              <ToggleGroupItem value="public_key">Public key</ToggleGroupItem>
              <ToggleGroupItem value="project_id">Project ID</ToggleGroupItem>
            </ToggleGroup>
            <Input value={id} onChange={(e) => setId(e.target.value)} aria-label={kind === "public_key" ? "Public key" : "Project ID"} placeholder={kind === "public_key" ? "pk-lf-…" : "Project ID"} autoComplete="off" spellCheck={false} />
          </div>
          <div className="space-y-1">
            <Label htmlFor="import-secret">Secret key</Label>
            <Input id="import-secret" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder="sk-lf-…" autoComplete="new-password" />
            <p className="text-xs text-muted-foreground">Kept only in the server&rsquo;s memory while the import runs, and never saved. If Tokevo restarts, the import stops and you start it again.</p>
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div className="space-y-1">
              <Label htmlFor="import-from">From</Label>
              <Input id="import-from" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
            </div>
            <div className="space-y-1">
              <Label htmlFor="import-to">To</Label>
              <Input id="import-to" type="date" value={to} onChange={(e) => setTo(e.target.value)} />
            </div>
          </div>
          {!datesOk ? <p className="text-xs text-destructive">The start must be on or before the end.</p> : null}
        </form>
      )}
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
      <DialogFooter>
        {preview ? (
          <>
            <Button variant="ghost" onClick={() => { setPreview(null); setError(null); }} disabled={busy}>Back</Button>
            <Button onClick={() => void start(preview.input)} disabled={busy || (preview.answer.count === 0 && preview.answer.count_complete)}>{busy ? "Starting…" : "Start import"}</Button>
          </>
        ) : (
          <>
            <Button variant="ghost" onClick={() => onOpenChange(false)}>Close</Button>
            <Button type="submit" form="langfuse-import" disabled={!ready || busy}>{busy ? "Counting…" : "Preview"}</Button>
          </>
        )}
      </DialogFooter>
    </>
  );
}

function Review({ answer }: { answer: CaptureImportPreview }) {
  const warnings = previewWarnings(answer);
  return (
    <div className="space-y-3 text-sm">
      <p>
        <b className="tabular-nums">{answer.count_complete ? "" : "More than "}{formatInt(answer.count)}</b> model calls from {shortDateTime(answer.read_from)} to {shortDateTime(answer.to)}.
      </p>
      {warnings.length ? (
        <ul className="list-disc space-y-1 rounded-lg border border-warning/30 bg-warning/10 py-2 pr-3 pl-7 text-xs">
          {warnings.map((w) => <li key={w}>{w}</li>)}
        </ul>
      ) : null}
      <p className="text-xs text-muted-foreground">
        Calls imported before are skipped. Langfuse users stay labels and are not matched to people here. The cost Langfuse reported is shown on each record and never counts in your usage, limits or bills. The import shares your Langfuse API rate limit.
      </p>
    </div>
  );
}
