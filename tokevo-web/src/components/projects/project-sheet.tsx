import { useState, type FormEvent } from "react";
import { X } from "lucide-react";
import {
  Badge,
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  toast,
} from "@tokevo/ui";

import { errorMessage } from "@/components/capture/capture-access";
import { TagInput } from "@/components/capture/capture-ui";
import { useOrgKeys } from "@/components/guardrails/guardrail-data";
import { projectService, type Project, type ProjectSource } from "@/services/project-service";
import { budgetFrom, sourceName } from "./project-model";
import { LimitsLink } from "./project-parts";

export interface ProjectForm {
  id?: string;
  name: string;
  budget: string;
  sources: ProjectSource[];
}

export function formOf(project: Project): ProjectForm {
  return { id: project.id, name: project.name, budget: project.monthly_budget_usd ?? "", sources: project.sources };
}

export function ProjectSheet({ orgId, initial, onClose, onSaved }: { orgId: number; initial: ProjectForm; onClose: () => void; onSaved: () => void }) {
  const keys = useOrgKeys(orgId);
  const [name, setName] = useState(initial.name);
  const [budget, setBudget] = useState(initial.budget);
  const [tags, setTags] = useState(initial.sources.filter((s) => s.kind === "tag").map((s) => s.value));
  const [apiKeys, setApiKeys] = useState(initial.sources.filter((s) => s.kind === "api_key"));
  const [saving, setSaving] = useState(false);
  const amount = budgetFrom(budget);
  const free = (keys.data ?? []).filter((k) => !apiKeys.some((s) => s.value === k.id));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setSaving(true);
    const draft = {
      name: name.trim(),
      monthly_budget_usd: amount.value,
      sources: [...tags.map((value): ProjectSource => ({ kind: "tag", value })), ...apiKeys],
    };
    try {
      const saved = initial.id ? await projectService.update(initial.id, draft) : await projectService.create(draft);
      toast.success(initial.id ? `${saved.name} saved` : `${saved.name} created`);
      onSaved();
    } catch (err) {
      toast.error(errorMessage(err, "The project could not be saved."));
      setSaving(false);
    }
  };

  return (
    <Sheet open onOpenChange={(open) => { if (!open) onClose(); }}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{initial.id ? "Edit project" : "New project"}</SheetTitle>
          <SheetDescription>A project adds up the requests that carry one of its tags or use one of its API keys, past ones included.</SheetDescription>
        </SheetHeader>
        <form onSubmit={(e) => void submit(e)} className="space-y-5 px-4 pb-6">
          <div className="space-y-1.5">
            <Label htmlFor="project-name">Name</Label>
            <Input id="project-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Web shop" maxLength={80} required autoFocus />
          </div>
          <div className="space-y-1.5">
            <p className="text-sm font-medium">Tags</p>
            <TagInput value={tags} onChange={setTags} placeholder="repo:acme/web" ariaLabel="Project tags" />
            <p className="text-xs text-muted-foreground">Press Enter after each tag. A repository is the tag <code>repo:owner/name</code>, which <code>tokevo launch</code> sends by itself.</p>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="project-key">API keys</Label>
            {apiKeys.length ? (
              <ul className="flex flex-wrap gap-1.5">
                {apiKeys.map((s) => (
                  <li key={s.value}>
                    <Badge variant="secondary">
                      {sourceName(s)}
                      <button type="button" aria-label={`Remove ${sourceName(s)}`} onClick={() => setApiKeys(apiKeys.filter((k) => k !== s))}><X className="size-3" aria-hidden /></button>
                    </Badge>
                  </li>
                ))}
              </ul>
            ) : null}
            <Select
              value=""
              disabled={!free.length}
              onValueChange={(id) => {
                const key = free.find((k) => k.id === id);
                if (key) setApiKeys([...apiKeys, { kind: "api_key", value: key.id, label: key.name }]);
              }}
            >
              <SelectTrigger id="project-key" className="w-full">
                <SelectValue placeholder={keys.error ? "The keys could not be loaded" : keys.loading ? "Loading keys…" : free.length ? "Add a key" : "No other keys"} />
              </SelectTrigger>
              <SelectContent>
                {free.map((k) => <SelectItem key={k.id} value={k.id}>{k.name}{k.ownerEmail ? ` · ${k.ownerEmail}` : ""}</SelectItem>)}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="project-budget">Monthly budget in USD (optional)</Label>
            <Input id="project-budget" value={budget} onChange={(e) => setBudget(e.target.value)} inputMode="decimal" placeholder="500" aria-invalid={!amount.valid} />
            <p className="text-xs text-muted-foreground">
              {amount.valid ? <>Shown beside the cost. It never stops a request; a <LimitsLink>usage limit</LimitsLink> does.</> : "Write an amount above 0, with at most two decimals."}
            </p>
          </div>
          <Button type="submit" disabled={saving || !name.trim() || !amount.valid}>{saving ? "Saving…" : initial.id ? "Save project" : "Create project"}</Button>
        </form>
      </SheetContent>
    </Sheet>
  );
}
