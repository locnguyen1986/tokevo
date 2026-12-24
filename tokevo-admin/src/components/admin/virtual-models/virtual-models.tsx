import { useCallback, useEffect, useState } from "react";
import { ArrowDown, ArrowUp, GitBranch, Loader2, Pencil, Plus, RefreshCw, Trash2, X } from "lucide-react";
import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  PageHeader,
  SectionCard,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from "@tokevo/ui";
import { ApiError } from "@tokevo/session/api-client";
import { fetchAllPages } from "@/lib/fetch-all-pages";
import { providerModelService } from "@/services/admin-service";
import { virtualModelsService, type VirtualModel, type VirtualModelInput } from "@/services/virtual-models-service";
import { ALLOWED_FALLBACK_ON, MAX_CANDIDATES, MAX_PANEL, draftError, draftOf, emptyDraft, moveCandidate } from "./virtual-model-form";

function errorMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.message && err.message !== "Unknown error") return err.message;
  return fallback;
}

async function loadModelIds(): Promise<string[]> {
  const rows = await fetchAllPages(
    (offset, limit) => providerModelService.listProviderModels({ limit, offset }),
    { limit: 100, maxPages: 50 },
  );
  return [...new Set(rows.map((pm) => pm.model_public_id))].sort();
}

function fetchPage(): Promise<[VirtualModel[], string[]]> {
  return Promise.all([virtualModelsService.list(), loadModelIds().catch(() => [] as string[])]);
}

function ChainSummary({ vm }: { vm: VirtualModel }) {
  return (
    <div className="space-y-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        {vm.enabled ? <Badge>Serving</Badge> : <Badge variant="secondary">Off</Badge>}
        {vm.judge ? (
          <Badge variant="outline">fusion: {vm.candidates.length} answers and a judge, {vm.candidates.length + 1} priced requests</Badge>
        ) : (
          <>
            <Badge variant="outline">
              {vm.max_attempts} of {vm.candidates.length} {vm.candidates.length === 1 ? "candidate" : "candidates"} per request
            </Badge>
            <Badge variant="outline">falls back on {vm.fallback_on.join(", ")}</Badge>
          </>
        )}
      </div>
      <ol className="flex flex-wrap items-center gap-1.5 font-mono text-xs">
        {vm.candidates.map((c, i) => (
          <li key={c} className="flex items-center gap-1.5">
            {i > 0 && <span className="text-muted-foreground">{vm.judge ? "+" : "→"}</span>}
            <span className="rounded border px-1.5 py-0.5">{c}</span>
          </li>
        ))}
        {vm.judge && (
          <li className="flex items-center gap-1.5">
            <span className="text-muted-foreground">→ judge</span>
            <span className="rounded border border-primary px-1.5 py-0.5">{vm.judge}</span>
          </li>
        )}
      </ol>
      {vm.description && <p className="text-xs text-muted-foreground">{vm.description}</p>}
    </div>
  );
}

interface EditorProps {
  open: boolean;
  creating: boolean;
  initial: VirtualModelInput;
  modelIds: string[];
  onClose: () => void;
  onSaved: () => void;
}

function VirtualModelEditor({ open, creating, initial, modelIds, onClose, onSaved }: EditorProps) {
  const [draft, setDraft] = useState<VirtualModelInput>(initial);
  const [picked, setPicked] = useState("");
  const [saving, setSaving] = useState(false);
  const [fuses, setFuses] = useState(initial.judge !== "");

  const most = fuses ? MAX_PANEL : MAX_CANDIDATES;
  const error = draftError(draft, creating, fuses);
  const addCandidate = (id: string) => {
    const value = id.trim();
    if (!value || draft.candidates.includes(value) || draft.candidates.length >= most) return;
    setDraft({ ...draft, candidates: [...draft.candidates, value] });
    setPicked("");
  };
  const toggleStatus = (status: number, on: boolean) =>
    setDraft({
      ...draft,
      fallback_on: on ? [...draft.fallback_on, status].sort((a, b) => a - b) : draft.fallback_on.filter((s) => s !== status),
    });

  const save = async () => {
    if (error) return;
    setSaving(true);
    try {
      const input = { ...draft, id: (draft.id ?? "").trim().toLowerCase() };
      if (creating) await virtualModelsService.create(input);
      else await virtualModelsService.update(initial.id ?? "", input);
      toast.success(`${input.id} saved`);
      onSaved();
    } catch (err) {
      toast.error(errorMessage(err, "The virtual model could not be saved."));
    } finally {
      setSaving(false);
    }
  };

  const available = modelIds.filter((m) => !draft.candidates.includes(m));
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{creating ? "New virtual model" : `Edit ${initial.id}`}</DialogTitle>
          <DialogDescription>
            {fuses
              ? "Clients call the id. Every model below answers; the judge compares the answers and writes the reply."
              : "Clients call the id. Candidates are tried in order; one that answers a chosen status before the response starts is skipped for the next."}
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 max-h-[65vh] overflow-y-auto pr-1">
          <div className="grid gap-2">
            <label className="text-sm font-medium" htmlFor="vm-id">Model id</label>
            <Input
              id="vm-id"
              value={draft.id ?? ""}
              disabled={!creating}
              placeholder="acme/high"
              className="font-mono"
              onChange={(e) => setDraft({ ...draft, id: e.target.value })}
            />
          </div>
          <div className="grid gap-2 sm:grid-cols-2">
            <div className="grid gap-2">
              <label className="text-sm font-medium" htmlFor="vm-name">Display name</label>
              <Input id="vm-name" value={draft.display_name} placeholder="Acme High"
                onChange={(e) => setDraft({ ...draft, display_name: e.target.value })} />
            </div>
            {!fuses && <div className="grid gap-2">
              <label className="text-sm font-medium" htmlFor="vm-max">Max attempts</label>
              <Input id="vm-max" type="number" min={0} max={MAX_CANDIDATES} value={draft.max_attempts}
                onChange={(e) => setDraft({ ...draft, max_attempts: Number(e.target.value) || 0 })} />
              <p className="text-xs text-muted-foreground">0 tries every servable candidate.</p>
            </div>}
          </div>
          <div className="grid gap-2">
            <label className="text-sm font-medium" htmlFor="vm-desc">Description</label>
            <Input id="vm-desc" value={draft.description} placeholder="Frontier models for priority customers"
              onChange={(e) => setDraft({ ...draft, description: e.target.value })} />
          </div>

          <div className="grid gap-1">
            <label className="flex items-center gap-2 text-sm font-medium">
              <Checkbox checked={fuses} onCheckedChange={(v: boolean | "indeterminate") => {
                setFuses(v === true);
                if (v !== true) setDraft({ ...draft, judge: "" });
              }} />
              Fusion: every model answers, a judge writes the reply
            </label>
            <p className="text-xs text-muted-foreground">
              For hard questions where a better answer is worth more money and time. Each answer and the judge&apos;s reply
              is its own priced request.
            </p>
          </div>

          <div className="grid gap-2">
            <span className="text-sm font-medium">{fuses ? "Models that answer" : "Candidates, in fallback order"}</span>
            <ol className="space-y-1.5">
              {draft.candidates.map((c, i) => (
                <li key={c} className="flex items-center gap-2 rounded-md border px-2 py-1">
                  <span className="w-5 text-xs text-muted-foreground">{i + 1}</span>
                  <span className="flex-1 truncate font-mono text-xs">{c}</span>
                  {!fuses && <Button type="button" size="icon" variant="ghost" aria-label={`Move ${c} up`} disabled={i === 0}
                    onClick={() => setDraft({ ...draft, candidates: moveCandidate(draft.candidates, i, -1) })}>
                    <ArrowUp className="h-4 w-4" />
                  </Button>}
                  {!fuses && <Button type="button" size="icon" variant="ghost" aria-label={`Move ${c} down`}
                    disabled={i === draft.candidates.length - 1}
                    onClick={() => setDraft({ ...draft, candidates: moveCandidate(draft.candidates, i, 1) })}>
                    <ArrowDown className="h-4 w-4" />
                  </Button>}
                  <Button type="button" size="icon" variant="ghost" aria-label={`Remove ${c}`}
                    onClick={() => setDraft({ ...draft, candidates: draft.candidates.filter((x) => x !== c) })}>
                    <X className="h-4 w-4" />
                  </Button>
                </li>
              ))}
            </ol>
            {draft.candidates.length < most && (
              <div className="flex gap-2">
                {available.length > 0 ? (
                  <Select value={picked} onValueChange={setPicked}>
                    <SelectTrigger className="flex-1 font-mono text-xs">
                      <SelectValue placeholder="Choose a catalog model" />
                    </SelectTrigger>
                    <SelectContent>
                      {available.map((m) => (
                        <SelectItem key={m} value={m} className="font-mono text-xs">{m}</SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                ) : (
                  <Input value={picked} placeholder="anthropic/claude-opus-5-5" className="flex-1 font-mono text-xs"
                    onChange={(e) => setPicked(e.target.value)} />
                )}
                <Button type="button" variant="outline" disabled={!picked} onClick={() => addCandidate(picked)}>
                  <Plus className="mr-1 h-4 w-4" /> Add
                </Button>
              </div>
            )}
            <p className="text-xs text-muted-foreground">
              Every candidate must accept the request's API: a Claude Code chain needs models served over Anthropic
              Messages. The listing advertises the smallest context window among the candidates.
            </p>
          </div>

          {fuses && (
            <div className="grid gap-2">
              <label className="text-sm font-medium" htmlFor="vm-judge">Judge</label>
              {modelIds.length > 0 ? (
                <Select value={draft.judge} onValueChange={(judge: string) => setDraft({ ...draft, judge })}>
                  <SelectTrigger id="vm-judge" className="font-mono text-xs">
                    <SelectValue placeholder="Choose the model that writes the reply" />
                  </SelectTrigger>
                  <SelectContent>
                    {modelIds.map((m) => (
                      <SelectItem key={m} value={m} className="font-mono text-xs">{m}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : (
                <Input id="vm-judge" value={draft.judge} className="font-mono text-xs"
                  onChange={(e) => setDraft({ ...draft, judge: e.target.value.trim() })} />
              )}
              <p className="text-xs text-muted-foreground">
                It reads the conversation and all answers, so it needs the largest context window. It may be one of the
                models above.
              </p>
            </div>
          )}

          {!fuses && <div className="grid gap-2">
            <span className="text-sm font-medium">Fall back when the upstream answers</span>
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-3">
              {ALLOWED_FALLBACK_ON.map(({ status, label }) => (
                <label key={status} className="flex items-center gap-2 text-sm">
                  <Checkbox checked={draft.fallback_on.includes(status)}
                    onCheckedChange={(v: boolean | "indeterminate") => toggleStatus(status, v === true)} />
                  {label}
                </label>
              ))}
            </div>
            <p className="text-xs text-muted-foreground">
              A 400 is never retried: the same request would fail on any model. Pooled Claude accounts rotate before a
              candidate is skipped.
            </p>
          </div>}

          <label className="flex items-center gap-2 text-sm">
            <Checkbox checked={draft.enabled} onCheckedChange={(v: boolean | "indeterminate") => setDraft({ ...draft, enabled: v === true })} />
            Serving: requests that name this id are answered
          </label>
          {error && <p className="text-sm text-destructive">{error}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose} disabled={saving}>Cancel</Button>
          <Button onClick={() => void save()} disabled={saving || error !== null}>
            {saving && <Loader2 className="mr-2 h-4 w-4 animate-spin" />}
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function VirtualModels() {
  const [list, setList] = useState<VirtualModel[] | null>(null);
  const [modelIds, setModelIds] = useState<string[]>([]);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [editing, setEditing] = useState<{ creating: boolean; initial: VirtualModelInput } | null>(null);
  const [deleting, setDeleting] = useState<VirtualModel | null>(null);

  const apply = useCallback((rows: VirtualModel[], ids: string[]) => {
    setLoadError(null);
    setList(rows);
    setModelIds(ids);
  }, []);
  const fail = useCallback((err: unknown) => setLoadError(errorMessage(err, "Virtual models could not be loaded.")), []);
  const load = useCallback(() => {
    fetchPage().then(([rows, ids]) => apply(rows, ids), fail);
  }, [apply, fail]);
  useEffect(() => {
    let active = true;
    fetchPage().then(
      ([rows, ids]) => active && apply(rows, ids),
      (err: unknown) => active && fail(err),
    );
    return () => {
      active = false;
    };
  }, [apply, fail]);

  const remove = async (vm: VirtualModel) => {
    try {
      await virtualModelsService.remove(vm.id);
      toast.success(`${vm.id} deleted`);
      setDeleting(null);
      load();
    } catch (err) {
      toast.error(errorMessage(err, "The virtual model could not be deleted."));
    }
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Virtual models"
        description="A stable model id, such as acme/high, that names a chain of catalog models, or several that answer together. Change it without changing what clients call."
        actions={
          <div className="flex gap-2">
            <Button variant="outline" onClick={() => void load()}>
              <RefreshCw className="mr-2 h-4 w-4" /> Refresh
            </Button>
            <Button onClick={() => setEditing({ creating: true, initial: emptyDraft() })}>
              <Plus className="mr-2 h-4 w-4" /> New virtual model
            </Button>
          </div>
        }
      />
      <Alert>
        <GitBranch className="h-4 w-4" />
        <AlertDescription>
          <p>
            A candidate that answers a chosen status before the response starts is skipped for the next one, in the same
            request, on Messages, Chat Completions and Responses. Each attempt is admitted and priced as its own model; a
            skipped one is recorded as a failed request and never charged. A Responses request that continues a stored
            conversation stays on the first servable candidate. Answers carry{" "}
            <code className="font-mono">X-Tokevo-Routed-Model</code> and{" "}
            <code className="font-mono">X-Tokevo-Fallback-Attempts</code>.
          </p>
          <p>
            With fusion, every model answers and a judge writes the reply. One answer costs several requests; Usage shows
            each of them and their sum.
          </p>
        </AlertDescription>
      </Alert>

      {loadError && <p className="text-sm text-destructive">{loadError}</p>}
      {list === null && !loadError && <p className="text-sm text-muted-foreground">Loading…</p>}
      {list?.length === 0 && (
        <p className="text-sm text-muted-foreground">No virtual models yet. Clients can only call catalog model ids.</p>
      )}
      {list?.map((vm) => (
        <SectionCard
          key={vm.id}
          title={<span className="font-mono">{vm.id}</span>}
          description={vm.display_name || undefined}
          actions={
            <div className="flex gap-2">
              <Button size="sm" variant="outline" onClick={() => setEditing({ creating: false, initial: draftOf(vm) })}>
                <Pencil className="mr-2 h-4 w-4" /> Edit
              </Button>
              <Button size="sm" variant="ghost" className="text-destructive" onClick={() => setDeleting(vm)}>
                <Trash2 className="mr-2 h-4 w-4" /> Delete
              </Button>
            </div>
          }
        >
          <ChainSummary vm={vm} />
        </SectionCard>
      ))}

      {editing && (
        <VirtualModelEditor
          key={editing.initial.id || "new"}
          open
          creating={editing.creating}
          initial={editing.initial}
          modelIds={modelIds}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            load();
          }}
        />
      )}
      <AlertDialog open={deleting !== null} onOpenChange={(o) => !o && setDeleting(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {deleting?.id}?</AlertDialogTitle>
            <AlertDialogDescription>
              Requests that name it start answering 404 at once on this server, and within 30 seconds everywhere.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => deleting && void remove(deleting)}>Delete</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
