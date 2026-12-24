import { useMemo, useState } from "react";
import { useNavigate, useParams } from "@tanstack/react-router";
import { Pencil, RotateCcw, Trash2 } from "lucide-react";
import {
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
  Input,
  Label,
  PageHeader,
  SectionCard,
  Switch,
  Textarea,
  toast,
} from "@tokevo/ui";
import { ErrorBanner, formatCurrency, formatInt, formatRelative } from "@tokevo/analytics";

import { CodeBlock } from "@/components/common/code-block";
import { errorMessage } from "@/components/capture/capture-access";
import { useLoaded } from "@/components/people/people-data";
import { periodWindow } from "@/components/people/period-bar";
import { apiUrl } from "@/lib/api-origin";
import { cn } from "@/lib/utils";
import { useOrgUsageAuthority } from "@/lib/usage-authority";
import { orgAnalyticsSource } from "@/services/analytics-service";
import { promptService, type Prompt, type PromptVersion } from "@/services/prompt-service";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { diffLines, fetchExample, usageByVersion, type VersionUsage } from "./prompt-model";
import { VariableHint } from "./prompts-page";

export function PromptDetailPage() {
  const { name } = useParams({ from: "/prompts/$name" });
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return <PromptDetail key={`${userId}:${orgId}:${name}`} name={name} orgId={orgId} userId={userId} />;
}

function PromptDetail({ name, orgId, userId }: { name: string; orgId: number | null; userId?: string }) {
  const navigate = useNavigate();
  const history = useLoaded(() => promptService.history(name), [orgId, name], Boolean(orgId));
  const authority = useOrgUsageAuthority(orgId);
  const usage = useVersionUsage(name, orgId, userId, authority.canViewOrgUsage);
  const [selected, setSelected] = useState<number | null>(null);
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [busy, setBusy] = useState(false);

  const change = async (run: () => Promise<Prompt | void>, done: (p: Prompt | void) => void, failed: string) => {
    setBusy(true);
    try {
      done(await run());
    } catch (err) {
      toast.error(errorMessage(err, failed));
    } finally {
      setBusy(false);
    }
  };

  if (history.error) return <ErrorBanner message={`Could not load ${name}: ${history.error}`} onRetry={history.reload} />;
  if (!history.data) return <p role="status" className="text-sm text-muted-foreground">Loading {name}…</p>;
  const { prompt, data: versions } = history.data;
  const live = versions.find((v) => v.live);
  const shown = versions.find((v) => v.version === selected) ?? live ?? versions[0];

  const makeLive = (v: PromptVersion) =>
    void change(() => promptService.setLive(name, v.version), () => {
      toast.success(`v${v.version} is live`);
      history.reload();
    }, "The live version could not be changed.");

  return (
    <div className="min-w-0 space-y-6">
      <PageHeader
        as="h1"
        title={<span className="font-mono">{prompt.name}</span>}
        description={prompt.description || undefined}
        actions={authority.canAdminister ? (
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" onClick={() => setDeleting(true)}><Trash2 className="size-4" aria-hidden />Delete</Button>
            <Button onClick={() => setEditing(true)} disabled={editing}><Pencil className="size-4" aria-hidden />New version</Button>
          </div>
        ) : null}
      />
      <div className="grid items-start gap-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
        <SectionCard title="Versions" description={authority.canViewOrgUsage ? "Requests and cost of the last 30 days, counted by tag." : undefined}>
          <ol className="space-y-1">
            {versions.map((v) => (
              <li key={v.version}>
                <button
                  type="button"
                  aria-current={v.version === shown.version ? "true" : undefined}
                  onClick={() => { setSelected(v.version); setEditing(false); }}
                  className={cn("w-full rounded-md p-2 text-left text-sm hover:bg-muted", v.version === shown.version && "bg-muted")}
                >
                  <span className="flex items-center gap-2 font-medium tabular-nums">
                    v{v.version}
                    {v.live ? <Badge variant="outline" className="border-primary/30 bg-primary/10 text-primary">Live</Badge> : null}
                  </span>
                  <span className="block text-xs text-muted-foreground" title={v.created_at}>{[v.note, v.created_by, formatRelative(v.created_at)].filter(Boolean).join(" · ")}</span>
                  <UsageLine usage={usage?.get(v.version)} known={usage !== null} />
                </button>
              </li>
            ))}
          </ol>
        </SectionCard>
        {editing ? (
          <VersionEditor
            base={shown}
            busy={busy}
            onCancel={() => setEditing(false)}
            onSave={(text, note, goLive) => void change(() => promptService.addVersion(name, { text, note, live: goLive }), (p) => {
              if (!p) return;
              toast.success(p.live_version === p.latest_version ? `v${p.latest_version} is live` : `Saved v${p.latest_version}`);
              setSelected(p.latest_version);
              setEditing(false);
              history.reload();
            }, "The version could not be saved.")}
          />
        ) : (
          <div className="min-w-0 space-y-6">
            <VersionView version={shown} live={live} actions={authority.canAdminister && !shown.live ? (
              <Button size="sm" onClick={() => makeLive(shown)} disabled={busy}>
                <RotateCcw className="size-4" aria-hidden />{shown.version < prompt.live_version ? `Roll back to v${shown.version}` : `Make v${shown.version} live`}
              </Button>
            ) : null} />
            <SectionCard title="Use it" description="Your application reads the live version, fills in the variables and sends the text with its own model request.">
              <div className="space-y-3">
                <CodeBlock>{fetchExample(apiUrl("v1/prompts"), prompt.name)}</CodeBlock>
                <p className="text-sm text-muted-foreground">Send the <code>tag</code> of the answer in the <code>X-Tokevo-Tag</code> header of the model request, and Analytics shows what each version costs.</p>
              </div>
            </SectionCard>
          </div>
        )}
      </div>
      <AlertDialog open={deleting} onOpenChange={setDeleting}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete {prompt.name}?</AlertDialogTitle>
            <AlertDialogDescription>All its versions go too. An application that still asks for it gets a 404.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              disabled={busy}
              onClick={(e) => {
                e.preventDefault();
                void change(() => promptService.remove(name), () => {
                  toast.success(`Deleted ${name}`);
                  void navigate({ to: "/prompts" });
                }, "The prompt could not be deleted.");
              }}
            >
              Delete
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function useVersionUsage(name: string, orgId: number | null, userId: string | undefined, allowed: boolean): Map<number, VersionUsage> | null {
  const rows = useLoaded(() => {
    const source = orgAnalyticsSource({ userId: userId ?? "anonymous", organizationId: orgId }, { admin: true });
    return source.breakdown({ window: periodWindow({ range: "30d" }), filters: {} }, "tag", { sort: "cost", limit: 200 });
  }, [orgId, userId], allowed && Boolean(orgId));
  return useMemo(() => (rows.data ? usageByVersion(rows.data.rows, name) : null), [rows.data, name]);
}

function UsageLine({ usage, known }: { usage?: VersionUsage; known: boolean }) {
  if (!known) return null;
  return (
    <span className="block text-xs tabular-nums text-muted-foreground">
      {usage ? `${formatInt(usage.requests)} ${usage.requests === 1 ? "request" : "requests"} · ${formatCurrency(usage.cost)}` : "No tagged requests"}
    </span>
  );
}

function VersionView({ version, live, actions }: { version: PromptVersion; live?: PromptVersion; actions: React.ReactNode }) {
  const [comparing, setComparing] = useState(false);
  const lines = comparing && live && !version.live ? diffLines(live.text, version.text) : null;
  return (
    <SectionCard
      title={`Version ${version.version}`}
      description={version.variables.length ? `Variables: ${version.variables.join(", ")}` : "No variables"}
      actions={
        <div className="flex flex-wrap justify-end gap-2">
          {live && !version.live ? <Button size="sm" variant="outline" aria-pressed={comparing} onClick={() => setComparing(!comparing)}>{comparing ? "Show the text" : `Compare with v${live.version}`}</Button> : null}
          {actions}
        </div>
      }
    >
      {comparing && live && !version.live && !lines ? <p className="mb-3 text-sm text-muted-foreground">These versions are too long to compare here.</p> : null}
      <pre className="max-h-[32rem] overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/40 p-3 font-mono text-sm">
        {lines ? lines.map((line, i) => (
          <span key={i} className={cn("block", line.kind === "added" && "bg-success/15", line.kind === "removed" && "bg-destructive/10 line-through")}>
            {line.kind === "added" ? "+ " : line.kind === "removed" ? "- " : "  "}{line.text}
          </span>
        )) : version.text}
      </pre>
    </SectionCard>
  );
}

function VersionEditor({ base, busy, onCancel, onSave }: { base: PromptVersion; busy: boolean; onCancel: () => void; onSave: (text: string, note: string, live: boolean) => void }) {
  const [text, setText] = useState(base.text);
  const [note, setNote] = useState("");
  const [live, setLive] = useState(false);
  return (
    <SectionCard title="New version" description={`Starts from v${base.version}. A saved version never changes.`}>
      <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); onSave(text, note, live); }}>
        <div className="space-y-1.5">
          <Label htmlFor="version-text">Text</Label>
          <Textarea id="version-text" value={text} onChange={(e) => setText(e.target.value)} rows={16} className="font-mono text-sm" autoFocus />
          <VariableHint text={text} />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="version-note">What changed (optional)</Label>
          <Input id="version-note" value={note} onChange={(e) => setNote(e.target.value)} maxLength={200} />
        </div>
        <div className="flex items-center gap-2">
          <Switch id="version-live" checked={live} onCheckedChange={setLive} />
          <Label htmlFor="version-live">Make it live at once</Label>
        </div>
        <div className="flex gap-2">
          <Button type="submit" disabled={busy || !text.trim() || text === base.text}>{busy ? "Saving…" : "Save version"}</Button>
          <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>
        </div>
      </form>
    </SectionCard>
  );
}
