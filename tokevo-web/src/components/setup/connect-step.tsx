import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { Check, Copy, Loader2 } from "lucide-react";
import { Button, toast } from "@tokevo/ui";
import { apiKeyService } from "@/services/admin-service";
import { apiOrigin } from "@/lib/api-origin";
import { useCliCommand } from "@/lib/cli-command";
import { CommandName } from "./command-name";
import { TOOLS, agentPrompt, defaultTool, envSnippet, launchCommand, toolWarning, type ToolId } from "./setup-model";
import { Choice, Note, Problem, Step } from "./setup-ui";

const isWindows = () => typeof navigator !== "undefined" && /win/i.test(navigator.platform || navigator.userAgent);

export function ConnectStep({ modelIds, connected, organizationId, canName }: { modelIds: string[]; connected: boolean; organizationId: number; canName: boolean }) {
  const [picked, setPicked] = useState<ToolId | null>(null);
  const [windows, setWindows] = useState(isWindows);
  const [key, setKey] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const { command, custom } = useCliCommand();
  const ready = modelIds.length > 0;
  const tool = picked ?? defaultTool(modelIds);
  const endpoint = apiOrigin().replace(/\/$/, "");
  const launches = tool === "claude" || tool === "codex" || tool === "opencode";
  const warning = toolWarning(tool, modelIds);

  const text = launches
    ? launchCommand({ tool, cli: command, commandName: custom, webOrigin: window.location.origin, endpoint, windows })
    : tool === "agent" ? agentPrompt(window.location.origin) : envSnippet(endpoint, key ?? "YOUR_API_KEY");
  const hint = launches
    ? "Paste into a terminal. It installs the Tokevo CLI, asks you to approve once in the browser, then opens the tool. No key to copy."
    : tool === "agent"
      ? "Paste into any coding agent. It connects the project and proves one request."
      : key ? "Copy it now: the key is shown only this once." : "Works with any OpenAI SDK. Create a key to fill it in.";

  async function createKey() {
    setCreating(true);
    setProblem(null);
    try {
      setKey((await apiKeyService.createApiKey({ name: "Setup page", organization_id: organizationId })).key);
    } catch (failure) {
      setProblem(failure instanceof Error ? failure.message : "Could not create a key. Try again.");
    } finally {
      setCreating(false);
    }
  }

  return (
    <Step id="connect" title="Connect a tool you already use" state={connected ? "Connected" : ready ? "About 1 minute" : "Add a model first"}>
      <div role="group" aria-label="Tool" className="flex flex-wrap gap-2">
        {TOOLS.map((option) => <Choice key={option.id} on={option.id === tool} title={option.label} onClick={() => setPicked(option.id)} />)}
      </div>
      {warning ? <p role="status" className="max-w-prose rounded-md border border-warning/50 bg-warning/10 p-3 text-sm leading-relaxed">{warning}</p> : null}
      <div className="space-y-4 dark rounded-xl border bg-card p-5 text-card-foreground">
        {launches ? (
          <div role="group" aria-label="Operating system" className="flex gap-4 text-sm">
            {[{ on: !windows, label: "macOS or Linux", set: false }, { on: windows, label: "Windows", set: true }].map((os) => (
              <button key={os.label} type="button" aria-pressed={os.on} onClick={() => setWindows(os.set)}
                className={`min-h-8 cursor-pointer rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring ${os.on ? "font-semibold underline underline-offset-4" : "text-muted-foreground hover:text-foreground"}`}>
                {os.label}
              </button>
            ))}
          </div>
        ) : null}
        <pre tabIndex={0} aria-label="What to paste" data-testid="setup-command" className="whitespace-pre-wrap break-words font-mono text-sm leading-relaxed outline-none [overflow-wrap:anywhere] focus-visible:ring-2 focus-visible:ring-ring">{text}</pre>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
          {tool === "code" && !key ? (
            <Button size="lg" disabled={!ready || creating} onClick={() => void createKey()}>
              {creating ? <Loader2 className="animate-spin" aria-hidden /> : null}Create a key
            </Button>
          ) : <CopyText key={text} text={text} disabled={!ready} />}
          <p className="min-w-0 flex-1 basis-60 text-sm leading-relaxed text-muted-foreground">{ready ? hint : "This works as soon as there is a model."}</p>
        </div>
      </div>
      {launches && canName ? <CommandName command={command} custom={custom !== null} /> : null}
      {problem ? <Problem>{problem}</Problem> : null}
      <Note>Other clients, SDK examples and manual steps are in the <Link to="/cli" className="underline underline-offset-4">setup guide</Link>.</Note>
    </Step>
  );
}

function CopyText({ text, disabled }: { text: string; disabled: boolean }) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      toast.error("The browser refused to copy. Select the text and copy it yourself.");
    }
  }
  return (
    <Button size="lg" disabled={disabled} onClick={() => void copy()}>
      {copied ? <Check aria-hidden /> : <Copy aria-hidden />}{copied ? "Copied" : "Copy"}
    </Button>
  );
}
