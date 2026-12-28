import { useState, type FormEvent } from "react";
import { Loader2 } from "lucide-react";
import { Button, Input, Label } from "@tokevo/ui";
import { cliCommandOf } from "@tokevo/session/auth-config";
import { useDeploymentStore } from "@tokevo/session/deployment-store";
import { cliCommandService } from "@/services/cli-command-service";
import { FIELD, Problem } from "./setup-ui";

export function CommandName({ command, custom }: { command: string; custom: boolean }) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);

  async function save(event: FormEvent) {
    event.preventDefault();
    setSaving(true);
    setProblem(null);
    try {
      const saved = await cliCommandService.save(draft.trim().toLowerCase());
      useDeploymentStore.setState({ cliCommand: cliCommandOf({ cli_command: saved }) });
      setOpen(false);
    } catch (failure) {
      setProblem(failure instanceof Error ? failure.message : "The name could not be saved. Try again.");
    } finally {
      setSaving(false);
    }
  }

  if (!open) {
    return (
      <p className="text-sm text-muted-foreground">
        People type <code className="font-mono text-foreground">{command}</code>.{" "}
        <button type="button" onClick={() => { setDraft(command); setProblem(null); setOpen(true); }}
          className="min-h-8 cursor-pointer rounded-sm text-foreground underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring">
          {custom ? "Change it" : "Use your own name"}
        </button>
      </p>
    );
  }
  return (
    <form onSubmit={(event) => void save(event)} className="space-y-3">
      <Label htmlFor="command-name">Command name</Label>
      <div className="flex flex-wrap gap-3">
        <Input id="command-name" value={draft} onChange={(event) => { setDraft(event.target.value); setProblem(null); }} maxLength={24} autoFocus
          autoCapitalize="none" autoCorrect="off" spellCheck={false} placeholder="acme" aria-describedby="command-name-hint" className={`${FIELD} w-48 font-mono`} />
        <Button type="submit" size="lg" disabled={saving || !draft.trim()}>{saving ? <Loader2 className="animate-spin" aria-hidden /> : null}Save</Button>
        <Button type="button" size="lg" variant="outline" disabled={saving} onClick={() => setOpen(false)}>Cancel</Button>
      </div>
      <p id="command-name-hint" className="max-w-prose text-sm leading-relaxed text-muted-foreground">
        Everyone who pastes the command from this page gets it: <code className="font-mono">{draft.trim().toLowerCase() || "acme"} launch claude</code>. The name tokevo keeps working.
      </p>
      {problem ? <Problem>{problem}</Problem> : null}
    </form>
  );
}
