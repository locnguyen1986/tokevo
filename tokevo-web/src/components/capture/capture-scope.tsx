import { useState } from "react";
import { Plus, X } from "lucide-react";
import { Button, Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, Popover, PopoverContent, PopoverTrigger } from "@tokevo/ui";

import type { CaptureScope } from "@/services/capture-service";
import { normalizeTag } from "./capture-model";
import { SCOPE_FIELDS, labelOf, valuesOf, withValues, type ScopeField, type ScopeOptions } from "./capture-rules-model";

const TYPED: Partial<Record<ScopeField, string>> = { models: "Type a model, or claude-* for all that start so", tags: "Type a tag" };

function typedValue(field: ScopeField, raw: string): string {
  if (!TYPED[field]) return "";
  return field === "tags" ? normalizeTag(raw) : raw.trim();
}

function Picker({ field, value, options, onChange, disabled }: { field: (typeof SCOPE_FIELDS)[number]; value: string[]; options: ScopeOptions; onChange: (next: string[]) => void; disabled?: boolean }) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const list = (options[field.id] ?? []).filter((o) => !value.includes(o.value));
  const typed = typedValue(field.id, query);
  const canType = Boolean(typed) && !value.includes(typed) && !list.some((o) => o.value === typed);
  const add = (v: string) => {
    onChange([...value, v]);
    setQuery("");
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button type="button" variant="ghost" size="xs" disabled={disabled} aria-label={`Add ${field.one}`}><Plus aria-hidden /> Add</Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-0">
        <Command>
          <CommandInput value={query} onValueChange={setQuery} placeholder={TYPED[field.id] ?? `Find a ${field.one}`} aria-label={`Find a ${field.one}`} />
          <CommandList>
            <CommandEmpty>{TYPED[field.id] ?? "Nothing found."}</CommandEmpty>
            <CommandGroup>
              {canType ? <CommandItem value={typed} onSelect={() => add(typed)}>Use &ldquo;{typed}&rdquo;</CommandItem> : null}
              {list.map((o) => (
                <CommandItem key={o.value} value={`${o.label} ${o.hint ?? ""} ${o.value}`} onSelect={() => add(o.value)}>
                  <span className="min-w-0 flex-1 truncate">{o.label}</span>
                  {o.hint ? <span className="max-w-32 truncate text-xs text-muted-foreground">{o.hint}</span> : null}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

export function ScopeFields({ value, onChange, options, fields, empty, disabled }: {
  value: CaptureScope;
  onChange: (next: CaptureScope) => void;
  options: ScopeOptions;
  fields?: ScopeField[];
  empty: string;
  disabled?: boolean;
}) {
  const rows = SCOPE_FIELDS.filter((f) => !fields || fields.includes(f.id));
  const chosen = rows.filter((f) => valuesOf(value, f.id).length).length;
  return (
    <div className="space-y-1.5">
      <dl className="divide-y divide-border rounded-lg border border-border">
        {rows.map((f) => {
          const values = valuesOf(value, f.id);
          return (
            <div key={f.id} className="flex items-start gap-3 px-3 py-1.5">
              <dt className="w-32 shrink-0 pt-1 text-xs text-muted-foreground">{f.label}</dt>
              <dd className="flex min-w-0 flex-1 flex-wrap items-center gap-1">
                {values.map((v) => (
                  <span key={v} className="inline-flex max-w-full items-center gap-1 rounded border border-border bg-muted px-1.5 py-0.5 text-xs">
                    <span className="truncate">{labelOf(options, f.id, v)}</span>
                    <button type="button" disabled={disabled} aria-label={`Remove ${labelOf(options, f.id, v)}`} className="cursor-pointer text-muted-foreground hover:text-foreground" onClick={() => onChange(withValues(value, f.id, values.filter((x) => x !== v)))}>
                      <X className="size-3" aria-hidden />
                    </button>
                  </span>
                ))}
                <Picker field={f} value={values} options={options} disabled={disabled} onChange={(next) => onChange(withValues(value, f.id, next))} />
              </dd>
            </div>
          );
        })}
      </dl>
      <p className="text-xs text-muted-foreground">{chosen === 0 ? empty : chosen === 1 ? "A call matches when it has one of these." : "A call matches when it has one of each row."}</p>
    </div>
  );
}
