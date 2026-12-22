import { Plus, Trash2 } from "lucide-react";
import { Button, Input } from "@tokevo/ui";
import {
  MAX_UPSTREAM_HEADERS,
  upstreamHeadersError,
  type UpstreamHeaderRow,
} from "./upstream-headers";

interface UpstreamHeadersEditorProps {
  rows: UpstreamHeaderRow[];
  onChange: (rows: UpstreamHeaderRow[]) => void;
  disabled?: boolean;
}

// UpstreamHeadersEditor edits a provider's extra upstream headers as
// name/value rows. Values are configuration, not secrets: they are shown.
export function UpstreamHeadersEditor({ rows, onChange, disabled }: UpstreamHeadersEditorProps) {
  const error = upstreamHeadersError(rows);
  const update = (index: number, patch: Partial<UpstreamHeaderRow>) =>
    onChange(rows.map((row, i) => (i === index ? { ...row, ...patch } : row)));

  return (
    <div className="grid gap-2">
      <div className="flex items-center justify-between">
        <label className="text-sm font-medium">Upstream headers</label>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={disabled || rows.length >= MAX_UPSTREAM_HEADERS}
          onClick={() => onChange([...rows, { name: "", value: "" }])}
        >
          <Plus className="mr-1 h-3.5 w-3.5" />
          Add header
        </Button>
      </div>
      {rows.map((row, index) => (
        <div key={index} className="flex items-center gap-2">
          <Input
            aria-label={`Header ${index + 1} name`}
            value={row.name}
            onChange={(e) => update(index, { name: e.target.value })}
            placeholder="anthropic-workspace-id"
            className="font-mono text-xs"
            disabled={disabled}
          />
          <Input
            aria-label={`Header ${index + 1} value`}
            value={row.value}
            onChange={(e) => update(index, { value: e.target.value })}
            placeholder="wrkspc_..."
            className="font-mono text-xs"
            disabled={disabled}
          />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={`Remove header ${index + 1}`}
            disabled={disabled}
            onClick={() => onChange(rows.filter((_, i) => i !== index))}
          >
            <Trash2 className="h-4 w-4" />
          </Button>
        </div>
      ))}
      {error ? (
        <p className="text-xs text-destructive">{error}</p>
      ) : (
        <p className="text-xs text-muted-foreground">
          Sent with this provider's own key on every request, and replace a caller's header of the
          same name. Not sent with pooled accounts or organizations' own keys. Not for secrets: the
          key and auth headers are set by Tokevo.
        </p>
      )}
    </div>
  );
}
