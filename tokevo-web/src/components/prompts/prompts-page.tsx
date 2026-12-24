import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "@tanstack/react-router";
import { FileText, Plus } from "lucide-react";
import {
  Badge,
  Button,
  Input,
  Label,
  PageHeader,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  Textarea,
  toast,
} from "@tokevo/ui";
import { EmptyState, ErrorBanner, formatRelative } from "@tokevo/analytics";

import { errorMessage } from "@/components/capture/capture-access";
import { HEADER_CELL, TableShell } from "@/components/people/people-cells";
import { useLoaded } from "@/components/people/people-data";
import { promptService } from "@/services/prompt-service";
import { useAuth } from "@/stores/auth-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { PlatformPermissions, useOrgPermission } from "@/stores/platform-rbac-store";
import { promptNameFrom, variablesOf } from "./prompt-model";

export function PromptsPage() {
  const userId = useAuth((s) => s.user?.id);
  const orgId = useOrganizationStore((s) => s.activeOrganizationId);
  return <Prompts key={`${userId}:${orgId}`} orgId={orgId} />;
}

function Prompts({ orgId }: { orgId: number | null }) {
  const prompts = useLoaded(() => promptService.list(), [orgId], Boolean(orgId));
  const canEdit = useOrgPermission(PlatformPermissions.OrgAdmin, orgId);
  const [creating, setCreating] = useState(false);
  const create = canEdit ? (
    <Button onClick={() => setCreating(true)}><Plus className="size-4" aria-hidden />New prompt</Button>
  ) : null;

  return (
    <div className="min-w-0 space-y-6">
      <PageHeader
        as="h1"
        title="Prompts"
        description="Prompts your applications read by name. Change the live version, or go back to an older one, without a new release of the application."
        actions={prompts.data?.length ? create : null}
      />
      {prompts.error ? <ErrorBanner message={`Could not load the prompts: ${prompts.error}`} onRetry={prompts.reload} /> : null}
      {prompts.loading && !prompts.data ? <p role="status" className="text-sm text-muted-foreground">Loading prompts…</p> : null}
      {prompts.data?.length === 0 ? (
        <div className="space-y-3">
          <EmptyState
            icon={<FileText className="size-4" aria-hidden />}
            title="No prompts yet"
            description={canEdit ? "Save the first one, then let your application ask for it by name." : "An administrator of your organization creates them."}
          />
          <div className="flex justify-center">{create}</div>
        </div>
      ) : null}
      {prompts.data?.length ? (
        <TableShell caption="Prompts with their live version">
          <thead className="border-b border-border bg-muted/40">
            <tr>
              <th scope="col" className={HEADER_CELL}>Prompt</th>
              <th scope="col" className={HEADER_CELL}>Live</th>
              <th scope="col" className={HEADER_CELL}>Changed</th>
            </tr>
          </thead>
          <tbody>
            {prompts.data.map((p) => (
              <tr key={p.name} className="border-b border-border last:border-b-0">
                <td className="p-3">
                  <Link to="/prompts/$name" params={{ name: p.name }} className="font-mono text-sm font-medium underline-offset-2 hover:underline">{p.name}</Link>
                  {p.description ? <p className="text-xs text-muted-foreground">{p.description}</p> : null}
                </td>
                <td className="p-3">
                  <span className="flex flex-wrap items-center gap-1.5">
                    <Badge variant="outline" className="tabular-nums">v{p.live_version}</Badge>
                    {p.live_version < p.latest_version ? <span className="text-xs text-muted-foreground">v{p.latest_version} is newer</span> : null}
                  </span>
                </td>
                <td className="p-3 text-sm text-muted-foreground" title={p.updated_at}>{formatRelative(p.updated_at)}</td>
              </tr>
            ))}
          </tbody>
        </TableShell>
      ) : null}
      {canEdit ? <CreatePromptSheet open={creating} onOpenChange={setCreating} /> : null}
    </div>
  );
}

function CreatePromptSheet({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [text, setText] = useState("");
  const [saving, setSaving] = useState(false);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    try {
      const saved = await promptService.create({ name, description, text });
      toast.success(`${saved.name} is live`);
      void navigate({ to: "/prompts/$name", params: { name: saved.name } });
    } catch (err) {
      toast.error(errorMessage(err, "The prompt could not be created."));
      setSaving(false);
    }
  };

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>New prompt</SheetTitle>
          <SheetDescription>The text becomes version 1 and is live at once.</SheetDescription>
        </SheetHeader>
        <form onSubmit={(e) => void submit(e)} className="space-y-4 px-4 pb-6">
          <div className="space-y-1.5">
            <Label htmlFor="prompt-name">Name</Label>
            <Input id="prompt-name" value={name} onChange={(e) => setName(promptNameFrom(e.target.value))} placeholder="support-agent" className="font-mono" required autoFocus />
            <p className="text-xs text-muted-foreground">Your application asks for this name. It cannot be changed later.</p>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="prompt-description">Description (optional)</Label>
            <Input id="prompt-description" value={description} onChange={(e) => setDescription(e.target.value)} maxLength={300} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="prompt-text">Text</Label>
            <Textarea id="prompt-text" value={text} onChange={(e) => setText(e.target.value)} rows={14} className="font-mono text-sm" placeholder="You help the customers of {{company}}." required />
            <VariableHint text={text} />
          </div>
          <Button type="submit" disabled={saving || !name || !text.trim()}>{saving ? "Saving…" : "Create prompt"}</Button>
        </form>
      </SheetContent>
    </Sheet>
  );
}

export function VariableHint({ text }: { text: string }) {
  const names = variablesOf(text);
  return (
    <p className="text-xs text-muted-foreground">
      {names.length ? <>Your application fills in {names.map((n, i) => <span key={n}>{i ? ", " : ""}<code>{n}</code></span>)}.</> : <>Write <code>{"{{name}}"}</code> where your application fills something in.</>}
    </p>
  );
}
