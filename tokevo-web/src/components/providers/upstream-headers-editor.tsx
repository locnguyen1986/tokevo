import { Plus, X } from "lucide-react";
import { Button, Input, Label } from "@tokevo/ui";

import { MAX_UPSTREAM_HEADERS, upstreamHeadersError, type UpstreamHeaderRow } from "./upstream-headers";

interface Props {
  rows: UpstreamHeaderRow[];
  onChange: (rows: UpstreamHeaderRow[]) => void;
  disabled?: boolean;
  /** Shown under the rows when they are valid. */
  hint?: string;
}

/**
 * Extra headers sent with this key on every request to the provider, such as
 * Anthropic's anthropic-workspace-id. Configuration, not secrets: values are
 * shown. The key and auth headers are set by Tokevo and cannot be listed.
 */
export function UpstreamHeadersEditor({ rows, onChange, disabled, hint }: Props) {
  const error = upstreamHeadersError(rows);
  const update = (index: number, patch: Partial<UpstreamHeaderRow>) => onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));

  return (
    <div className="space-y-1.5" data-testid="byok-upstream-headers">
      <div className="flex items-center justify-between gap-2">
        <Label className="text-xs">Upstream headers <span className="font-normal text-muted-foreground">(optional)</span></Label>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={disabled || rows.length >= MAX_UPSTREAM_HEADERS}
          onClick={() => onChange([...rows, { name: "", value: "" }])}
          data-testid="byok-add-upstream-header"
        >
          <Plus aria-hidden /> Add header
        </Button>
      </div>
      {rows.map((row, index) => (
        <div key={index} className="flex items-center gap-2">
          <Input
            aria-label={`Header ${index + 1} name`}
            value={row.name}
            placeholder="anthropic-workspace-id"
            spellCheck={false}
            disabled={disabled}
            onChange={(e) => update(index, { name: e.target.value })}
            className="font-mono text-xs"
          />
          <Input
            aria-label={`Header ${index + 1} value`}
            value={row.value}
            placeholder="wrkspc_…"
            spellCheck={false}
            disabled={disabled}
            onChange={(e) => update(index, { value: e.target.value })}
            className="font-mono text-xs"
          />
          <Button type="button" size="icon" variant="ghost" aria-label={`Remove header ${index + 1}`} disabled={disabled} onClick={() => onChange(rows.filter((_, i) => i !== index))}>
            <X aria-hidden />
          </Button>
        </div>
      ))}
      {error ? (
        <p className="text-xs text-destructive" role="alert">{error}</p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {hint ?? "Sent with this key, and only this key, on every request to the provider. For example, Anthropic asks some keys for anthropic-workspace-id."}
        </p>
      )}
    </div>
  );
}
