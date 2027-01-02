import { useEffect, useState, type FormEvent } from "react";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  ToggleGroup,
  ToggleGroupItem,
  toast,
} from "@tokevo/ui";
import { ErrorBanner, Panel, formatInt, formatRelative } from "@tokevo/analytics";

import { useLoaded } from "@/components/people/people-data";
import { captureService, type CaptureOverview, type CaptureScope, type LangfuseContent, type LangfusePeople, type LangfuseSync } from "@/services/capture-service";
import { errorMessage } from "./capture-access";
import { PAST, syncInput, syncState, syncSummary, type KeyKind } from "./capture-langfuse-model";
import { clockTime } from "./capture-model";
import { ScopeFields } from "./capture-scope";
import { Choice, Pill } from "./capture-ui";
import { useScopeOptions } from "./use-scope-options";

const POLL_MS = 5000;

export function LangfuseSyncPanel({ orgId, overview, disabled }: { orgId: number | undefined; overview: CaptureOverview; disabled: boolean }) {
  const sync = useLoaded(() => captureService.getLangfuseSync(), [orgId], Boolean(orgId) && !disabled);
  const [open, setOpen] = useState(false);
  const [leaving, setLeaving] = useState(false);
  const [busy, setBusy] = useState(false);
  const { reload } = sync;
  const s = sync.data ?? null;
  const live = s?.state === "on";
  useEffect(() => {
    if (!live) return;
    const t = setInterval(reload, POLL_MS);
    return () => clearInterval(t);
  }, [live, reload]);

  const act = async (run: () => Promise<unknown>, done: string, fallback: string) => {
    setBusy(true);
    try {
      await run();
      toast.success(done);
    } catch (err) {
      toast.error(errorMessage(err, fallback));
    } finally {
      setBusy(false);
      setLeaving(false);
      reload();
    }
  };
  const off = overview.settings.mode === "off";
  const canStore = overview.cipher_available;
  const state = s ? syncState(s) : null;
  return (
    <Panel
      title="Sync to Langfuse"
      description={s ? syncSummary(s) : "Send every captured call to a Langfuse project, for research and analytics. Records also stay in your destination."}
      actions={state ? <Pill tone={state.tone}>{state.label}</Pill> : undefined}
    >
      <div className="space-y-3" data-testid="langfuse-sync">
        {sync.error ? <ErrorBanner message={`Could not load the Langfuse sync: ${sync.error}`} onRetry={reload} /> : null}
        {s ? (
          <>
            <dl className="grid grid-cols-4 gap-2 text-xs text-muted-foreground">
              {([["Today", s.sent_today], ["Sent", s.sent], ["Waiting", s.waiting], ["Failed", s.failed]] as const).map(([label, n]) => (
                <div key={label}>
                  <dt>{label}</dt>
                  <dd className="text-base font-semibold text-foreground tabular-nums">{formatInt(n)}</dd>
                </div>
              ))}
            </dl>
            <p className="text-xs text-muted-foreground">
              Project {s.project_name || "unnamed"}{s.last_sent_at ? ` · last sent ${formatRelative(s.last_sent_at)}` : ""}
            </p>
            {s.error ? <p role="status" className="text-xs text-warning">{s.error}{s.retry_at ? ` Next try at ${clockTime(s.retry_at)}.` : ""}</p> : null}
            {s.failed ? (
              <p className="text-xs text-destructive">
                {s.failed_error}{" "}
                <button type="button" className="cursor-pointer font-medium text-primary hover:underline disabled:opacity-50" disabled={busy} onClick={() => void act(captureService.retryLangfuse, "Trying the failed calls again", "The failed calls could not be sent again.")}>Try again</button>
              </p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" size="sm" disabled={busy} onClick={() => void act(() => captureService.setLangfuseState(live ? "paused" : "on"), live ? "Sync paused. New calls wait." : "Sync is on again", "The sync could not be changed.")}>{live ? "Pause" : "Resume"}</Button>
              <Button variant="outline" size="sm" disabled={busy} onClick={() => setOpen(true)}>Change…</Button>
              <Button variant="ghost" size="sm" className="text-destructive" disabled={busy} onClick={() => setLeaving(true)}>Disconnect</Button>
            </div>
          </>
        ) : (
          <Button variant="outline" size="sm" disabled={disabled || off || !canStore || sync.loading} onClick={() => setOpen(true)}>Connect Langfuse…</Button>
        )}
        {off ? <p className="text-xs text-muted-foreground">Turn capture on first. Only captured calls are sent.</p> : null}
        {!off && !canStore && !s ? <p className="text-xs text-muted-foreground">Unavailable: the deployment has no secret cipher.</p> : null}
        {s?.content === "full" && overview.settings.mode === "metadata_only" ? (
          <p className="text-xs text-warning">Tokevo records metadata only, so no prompts and answers reach Langfuse. Choose Full under &ldquo;What is recorded&rdquo; to send them.</p>
        ) : null}
      </div>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {open ? <ConnectForm orgId={orgId} before={s} mode={overview.settings.mode} onDone={() => { setOpen(false); reload(); }} onClose={() => setOpen(false)} /> : null}
        </DialogContent>
      </Dialog>
      <AlertDialog open={leaving} onOpenChange={setLeaving}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Disconnect Langfuse?</AlertDialogTitle>
            <AlertDialogDescription>Tokevo stops sending and deletes the stored key. Calls already sent stay in Langfuse.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction disabled={busy} onClick={(e) => { e.preventDefault(); void act(captureService.disconnectLangfuse, "Langfuse disconnected", "Langfuse could not be disconnected."); }}>Disconnect</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}

function ConnectForm({ orgId, before, mode, onDone, onClose }: { orgId: number | undefined; before: LangfuseSync | null; mode: string; onDone: () => void; onClose: () => void }) {
  const [address, setAddress] = useState(before?.base_url ?? "https://cloud.langfuse.com");
  const [kind, setKind] = useState<KeyKind>(before?.project_id ? "project_id" : "public_key");
  const [id, setId] = useState(before?.project_id || before?.public_key || "");
  const [secret, setSecret] = useState("");
  const [content, setContent] = useState<LangfuseContent>(before?.content ?? "full");
  const [people, setPeople] = useState<LangfusePeople>(before?.people ?? "names");
  const [scope, setScope] = useState<CaptureScope>(before?.scope ?? {});
  const options = useScopeOptions(orgId);
  const [past, setPast] = useState<string>("0");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const same = Boolean(before) && address.trim() === before?.base_url && id.trim() === (before?.project_id || before?.public_key);
  const ready = Boolean(address.trim() && id.trim() && (secret.trim() || same));

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!ready || busy) return;
    setBusy(true);
    setError(null);
    try {
      const s = await captureService.connectLangfuse(syncInput({ address, kind, id, secret, content, people, scope, past }));
      toast.success(`Syncing to ${s.project_name || "Langfuse"}`);
      onDone();
    } catch (err) {
      setError(errorMessage(err, "Langfuse could not be connected."));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <DialogHeader>
        <DialogTitle>{before ? "Change the Langfuse sync" : "Sync to Langfuse"}</DialogTitle>
        <DialogDescription>Each captured call becomes a generation in one Langfuse project.</DialogDescription>
      </DialogHeader>
      <form id="langfuse-sync" onSubmit={(e) => void save(e)} className="space-y-4">
        <div className="space-y-1">
          <Label htmlFor="sync-address">Langfuse address</Label>
          <Input id="sync-address" type="url" value={address} onChange={(e) => setAddress(e.target.value)} autoComplete="off" spellCheck={false} />
          <p className="text-xs text-muted-foreground">Langfuse Cloud, or self-hosted Langfuse 3.22 or later. For the US region use https://us.cloud.langfuse.com.</p>
        </div>
        <div className="space-y-1.5">
          <ToggleGroup type="single" variant="segmented" size="sm" value={kind} onValueChange={(v) => v && setKind(v as KeyKind)} aria-label="Sign in to Langfuse with">
            <ToggleGroupItem value="public_key">Public key</ToggleGroupItem>
            <ToggleGroupItem value="project_id">Project ID</ToggleGroupItem>
          </ToggleGroup>
          <Input value={id} onChange={(e) => setId(e.target.value)} aria-label={kind === "public_key" ? "Public key" : "Project ID"} placeholder={kind === "public_key" ? "pk-lf-…" : "Project ID"} autoComplete="off" spellCheck={false} />
        </div>
        <div className="space-y-1">
          <Label htmlFor="sync-secret">Secret key</Label>
          <Input id="sync-secret" type="password" value={secret} onChange={(e) => setSecret(e.target.value)} placeholder={same ? "Stored · leave empty to keep" : "sk-lf-…"} autoComplete="new-password" />
          <p className="text-xs text-muted-foreground">Encrypted in the database and never shown again.</p>
        </div>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">What to send</p>
          <div role="radiogroup" aria-label="What to send" className="grid grid-cols-2 gap-2">
            <Choice active={content === "full"} onClick={() => setContent("full")} title="Everything" body="Prompts, answers, tools, images, tokens, cost, tags and errors" />
            <Choice active={content === "figures"} onClick={() => setContent("figures")} title="Figures only" body="Model, tokens, cost, time, tags and errors. No text" />
          </div>
          {content === "full" && mode === "metadata_only" ? <p className="text-xs text-warning">Tokevo records metadata only now, so there is no text to send until you choose Full under &ldquo;What is recorded&rdquo;.</p> : null}
        </div>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">People appear as</p>
          <ToggleGroup type="single" variant="segmented" size="sm" value={people} onValueChange={(v) => v && setPeople(v as LangfusePeople)} aria-label="People appear as">
            <ToggleGroupItem value="names">Name and email</ToggleGroupItem>
            <ToggleGroupItem value="codes">A code</ToggleGroupItem>
          </ToggleGroup>
        </div>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">Which calls</p>
          <ScopeFields value={scope} onChange={setScope} options={options} empty="Every recorded call. Add a condition to send fewer." />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="sync-past">Start</Label>
          <Select value={past} onValueChange={setPast}>
            <SelectTrigger id="sync-past"><SelectValue /></SelectTrigger>
            <SelectContent>{PAST.map((p) => <SelectItem key={p.value} value={p.value}>{p.label}</SelectItem>)}</SelectContent>
          </Select>
          <p className="text-xs text-muted-foreground">Calls that were sent before are not sent again.</p>
        </div>
        <p className="rounded-lg border border-warning/30 bg-warning/10 px-3 py-2 text-xs">What reaches Langfuse is kept there, by its rules. A purge or the retention in Tokevo does not delete it there. Members see on their Captured data page that their calls are sent.</p>
      </form>
      {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
      <DialogFooter>
        <Button variant="ghost" onClick={onClose}>Close</Button>
        <Button type="submit" form="langfuse-sync" disabled={!ready || busy}>{busy ? "Testing…" : before ? "Test and save" : "Test and turn on"}</Button>
      </DialogFooter>
    </>
  );
}
