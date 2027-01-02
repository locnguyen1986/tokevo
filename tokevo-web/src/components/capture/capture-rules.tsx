import { useEffect, useState } from "react";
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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  ToggleGroup,
  ToggleGroupItem,
  toast,
} from "@tokevo/ui";
import { Panel } from "@tokevo/analytics";

import { captureService, type CaptureMode, type CaptureRule, type CaptureRules, type CaptureRulesPreview, type CaptureSettings } from "@/services/capture-service";
import { errorMessage } from "./capture-access";
import { RECORD, SAMPLES, effective, previewSentence, rulesOf, ruleTitle, sameRules, scopeSentence, scopeSize, type ScopeOptions } from "./capture-rules-model";
import { ScopeFields } from "./capture-scope";
import { Pill } from "./capture-ui";
import { useScopeOptions } from "./use-scope-options";

const TONE = { full: "success", metadata_only: "info", off: "muted" } as const;

export function RulesPanel({ orgId, settings, disabled, onSaved }: { orgId: number | undefined; settings: CaptureSettings; disabled: boolean; onSaved: (s: CaptureSettings) => void }) {
  const saved = rulesOf(settings.rules);
  const [draft, setDraft] = useState<CaptureRules>(saved);
  const [editing, setEditing] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const options = useScopeOptions(orgId);
  const dirty = !sameRules(draft, saved);
  const off = disabled || busy || settings.mode === "off";
  const preview = usePreview(draft, settings.mode, settings.mode !== "off" && !disabled);

  const save = async () => {
    setBusy(true);
    try {
      const next = await captureService.updateSettings({ rules: draft });
      setDraft(rulesOf(next.rules));
      onSaved(next);
      toast.success("Capture rules saved");
    } catch (err) {
      toast.error(errorMessage(err, "The rules could not be saved."));
    } finally {
      setBusy(false);
    }
  };
  const put = (rule: CaptureRule) => {
    const items = editing !== null && editing < draft.items.length ? draft.items.map((r, n) => (n === editing ? rule : r)) : [...draft.items, rule];
    setDraft({ ...draft, items });
    setEditing(null);
  };

  return (
    <Panel
      title="Which calls"
      description="Choose calls by API key, model, person, team or tag. What is not recorded here is in no export and does not go to Langfuse."
      actions={<Button size="sm" variant="outline" disabled={off} onClick={() => setEditing(draft.items.length)}>Add rule…</Button>}
    >
      <div className="space-y-4" data-testid="capture-rules">
        {draft.items.length ? (
          <ul className="divide-y divide-border rounded-lg border border-border">
            {draft.items.map((r, n) => (
              <li key={n} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2 text-sm">
                <Pill tone={TONE[effective(r.record, settings.mode)]}>{RECORD.find((x) => x.value === effective(r.record, settings.mode))?.label}</Pill>
                <span className="min-w-0 flex-1 basis-48">
                  {ruleTitle(r, options)}
                  {r.name ? <span className="block text-xs text-muted-foreground">{scopeSentence(r, options)}</span> : null}
                </span>
                <span className="flex gap-1">
                  <Button size="xs" variant="ghost" disabled={off} onClick={() => setEditing(n)}>Edit</Button>
                  <Button size="xs" variant="ghost" className="text-destructive" disabled={off} onClick={() => setDraft({ ...draft, items: draft.items.filter((_, i) => i !== n) })}>Remove</Button>
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <p className="text-sm font-medium">{draft.items.length ? "All other calls" : "All calls"}</p>
          <ToggleGroup type="single" variant="segmented" size="sm" value={effective(draft.rest ?? "full", settings.mode)} disabled={off} onValueChange={(v) => v && setDraft({ ...draft, rest: v as CaptureMode })} aria-label="All other calls">
            {RECORD.filter((r) => r.value !== "full" || settings.mode === "full").map((r) => <ToggleGroupItem key={r.value} value={r.value}>{r.label}</ToggleGroupItem>)}
          </ToggleGroup>
          {draft.rest !== "off" ? (
            <div className="flex items-center gap-2">
              <Label htmlFor="capture-sample" className="text-sm font-normal text-muted-foreground">Sessions to keep</Label>
              <Select value={String(draft.sample_percent)} disabled={off} onValueChange={(v) => setDraft({ ...draft, sample_percent: Number(v) })}>
                <SelectTrigger id="capture-sample" size="sm"><SelectValue /></SelectTrigger>
                <SelectContent>{[...new Set([...SAMPLES, draft.sample_percent])].sort((a, b) => b - a).map((p) => <SelectItem key={p} value={String(p)}>{p === 100 ? "All" : `${p}%`}</SelectItem>)}</SelectContent>
              </Select>
            </div>
          ) : null}
        </div>
        <p className="text-xs text-muted-foreground">
          When two rules match a call, the one that records less applies. A session is kept or left out as a whole by the percentage, and rules are not affected by it.
          {settings.mode === "metadata_only" ? " Tokevo records metadata only now, so no rule can record text." : ""}
        </p>
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg bg-muted/40 px-3 py-2">
          <p role="status" className="min-w-0 flex-1 basis-60 text-sm">{settings.mode === "off" ? "Capture is off, so nothing is recorded." : preview.text}</p>
          {dirty ? (
            <span className="flex gap-2">
              <Button size="sm" variant="ghost" disabled={busy} onClick={() => setDraft(saved)}>Discard</Button>
              <Button size="sm" disabled={off} onClick={() => void save()}>{busy ? "Saving…" : "Save rules"}</Button>
            </span>
          ) : null}
        </div>
      </div>
      <Dialog open={editing !== null} onOpenChange={(v) => !v && setEditing(null)}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
          {editing !== null ? <RuleForm before={draft.items[editing]} mode={settings.mode} options={options} onDone={put} onClose={() => setEditing(null)} /> : null}
        </DialogContent>
      </Dialog>
    </Panel>
  );
}

function usePreview(rules: CaptureRules, mode: CaptureMode, enabled: boolean): { text: string } {
  const key = JSON.stringify([rules, mode]);
  const [answer, setAnswer] = useState<{ key: string; data?: CaptureRulesPreview; error?: string } | null>(null);
  useEffect(() => {
    if (!enabled) return;
    let stale = false;
    const t = setTimeout(() => {
      captureService.previewRules((JSON.parse(key) as [CaptureRules])[0]).then(
        (data) => !stale && setAnswer({ key, data }),
        (err: unknown) => !stale && setAnswer({ key, error: errorMessage(err, "The preview is not available.") }),
      );
    }, 300);
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [key, enabled]);
  if (answer?.key !== key) return { text: "Comparing with the last 7 days…" };
  return { text: answer.data ? previewSentence(answer.data) : (answer.error ?? "") };
}

function RuleForm({ before, mode, options, onDone, onClose }: { before?: CaptureRule; mode: CaptureMode; options: ScopeOptions; onDone: (rule: CaptureRule) => void; onClose: () => void }) {
  const [rule, setRule] = useState<CaptureRule>(before ?? { record: "off" });
  const { name, record, ...scope } = rule;
  return (
    <>
      <DialogHeader>
        <DialogTitle>{before ? "Edit rule" : "Add rule"}</DialogTitle>
        <DialogDescription>Nothing changes until you save the rules.</DialogDescription>
      </DialogHeader>
      <div className="space-y-4">
        <div className="space-y-1.5">
          <p className="text-sm font-medium">What to do</p>
          <ToggleGroup type="single" variant="segmented" size="sm" value={effective(record, mode)} onValueChange={(v) => v && setRule({ ...rule, record: v as CaptureMode })} aria-label="What to do">
            {RECORD.filter((r) => r.value !== "full" || mode === "full").map((r) => <ToggleGroupItem key={r.value} value={r.value}>{r.label}</ToggleGroupItem>)}
          </ToggleGroup>
        </div>
        <div className="space-y-1.5">
          <p className="text-sm font-medium">For which calls</p>
          <ScopeFields value={scope} onChange={(next) => setRule({ ...(name ? { name } : {}), record, ...next })} options={options} empty="Add at least one condition." />
        </div>
        <div className="space-y-1">
          <Label htmlFor="rule-name">Name <span className="font-normal text-muted-foreground">(optional)</span></Label>
          <Input id="rule-name" value={name ?? ""} maxLength={80} onChange={(e) => setRule({ ...rule, name: e.target.value || undefined })} placeholder="Research team" />
        </div>
      </div>
      <DialogFooter>
        <Button variant="ghost" onClick={onClose}>Cancel</Button>
        <Button disabled={!scopeSize(scope)} onClick={() => onDone({ ...rule, name: name?.trim() || undefined })}>{before ? "Update rule" : "Add rule"}</Button>
      </DialogFooter>
    </>
  );
}
