import type { CaptureMode, CaptureRule, CaptureRules, CaptureRulesPreview, CaptureScope } from "@/services/capture-service";
import { formatBytes } from "./capture-model";

export type ScopeField = "api_key_ids" | "models" | "user_ids" | "team_ids" | "tags";

export const SCOPE_FIELDS: { id: ScopeField; label: string; one: string }[] = [
  { id: "api_key_ids", label: "API keys", one: "API key" },
  { id: "models", label: "Models", one: "model" },
  { id: "user_ids", label: "People and agents", one: "person or agent" },
  { id: "team_ids", label: "Teams", one: "team" },
  { id: "tags", label: "Tags", one: "tag" },
];

export interface ScopeOption {
  value: string;
  label: string;
  hint?: string;
}

export type ScopeOptions = Partial<Record<ScopeField, ScopeOption[]>>;

export const RECORD: { value: CaptureMode; label: string; verb: string }[] = [
  { value: "full", label: "Record in full", verb: "Record in full" },
  { value: "metadata_only", label: "Figures only", verb: "Record figures only for" },
  { value: "off", label: "Do not record", verb: "Do not record" },
];

export const SAMPLES = [100, 50, 25, 10, 5, 1];

export function valuesOf(scope: CaptureScope, field: ScopeField): string[] {
  return (scope[field] ?? []).map(String);
}

export function withValues(scope: CaptureScope, field: ScopeField, values: string[]): CaptureScope {
  const next = { ...scope };
  if (!values.length) delete next[field];
  else if (field === "team_ids") next.team_ids = values.map(Number);
  else next[field] = values;
  return next;
}

export function scopeSize(scope: CaptureScope | undefined): number {
  return SCOPE_FIELDS.reduce((n, f) => n + (scope?.[f.id]?.length ?? 0), 0);
}

export function labelOf(options: ScopeOptions, field: ScopeField, value: string): string {
  return options[field]?.find((o) => o.value === value)?.label ?? (field === "team_ids" ? `Team ${value}` : value);
}

export function scopeSentence(scope: CaptureScope, options: ScopeOptions): string {
  return SCOPE_FIELDS.filter((f) => scope[f.id]?.length)
    .map((f) => {
      const all = valuesOf(scope, f.id).map((v) => labelOf(options, f.id, v));
      const shown = all.slice(0, 3).join(" or ");
      return `${f.one} ${shown}${all.length > 3 ? ` or ${all.length - 3} more` : ""}`;
    })
    .join(", and ");
}

export function rulesOf(rules: CaptureRules | undefined): CaptureRules {
  return { items: rules?.items ?? [], rest: rules?.rest || "full", sample_percent: rules?.sample_percent || 100 };
}

export function sameRules(a: CaptureRules, b: CaptureRules): boolean {
  return JSON.stringify(rulesOf(a)) === JSON.stringify(rulesOf(b));
}

export function effective(record: CaptureMode, mode: CaptureMode): CaptureMode {
  return record === "full" && mode === "metadata_only" ? "metadata_only" : record;
}

export function previewSentence(p: CaptureRulesPreview): string {
  const n = (v: number) => v.toLocaleString("en-US");
  if (!p.calls) return `No calls in the last ${p.days} days to compare with.`;
  const parts = [`${n(p.full)} in full`, `${n(p.figures)} as figures`, `${n(p.not_recorded)} not recorded`];
  const size = p.bytes_known && p.approx_bytes > 0 ? ` About ${formatBytes(p.approx_bytes)} for those ${p.days} days.` : "";
  return `Of ${n(p.calls)} calls in the last ${p.days} days: ${parts.join(", ")}.${size}`;
}

export function ruleTitle(rule: CaptureRule, options: ScopeOptions): string {
  const sentence = scopeSentence(rule, options);
  return rule.name || sentence.charAt(0).toUpperCase() + sentence.slice(1);
}
