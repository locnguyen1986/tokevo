import { Input, Label, Switch } from "@tokevo/ui";

import { parseFailureFields, type FailureFields } from "./policy-fields";

const FIELDS = [
  { key: "failures", label: "Failed steps in a row", hint: "2 to 20" },
  { key: "turns", label: "Turns per conversation", hint: "At most; 0 is no limit" },
  { key: "share", label: "Share of spend (%)", hint: "Of the last 24 hours; 0 is no limit" },
] as const;

interface ToolFailuresProps {
  fields: FailureFields;
  onChange: (fields: FailureFields) => void;
}

export function ToolFailures({ fields, onChange }: ToolFailuresProps) {
  return (
    <div className="space-y-3 rounded-md border p-3" data-testid="router-tool-failures">
      <div className="flex items-center justify-between gap-3">
        <div>
          <Label htmlFor="router-tool-failures" className="font-medium">
            Escalate when tools keep failing
          </Label>
          <p className="text-xs text-muted-foreground">
            An agent whose tool calls fail again and again is stuck: move the rest of the turn one tier up. The next turn
            starts from its own tier.
          </p>
        </div>
        <Switch id="router-tool-failures" checked={fields.on} onCheckedChange={(on) => onChange({ ...fields, on })} />
      </div>
      {fields.on && (
        <>
          <div className="grid gap-3 sm:grid-cols-3">
            {FIELDS.map(({ key, label, hint }) => (
              <div key={key} className="space-y-1.5">
                <Label htmlFor={`router-tool-failures-${key}`}>{label}</Label>
                <Input
                  id={`router-tool-failures-${key}`}
                  type="number"
                  min="0"
                  value={fields[key]}
                  onChange={(e) => onChange({ ...fields, [key]: e.target.value })}
                />
                <p className="text-xs text-muted-foreground">{hint}</p>
              </div>
            ))}
          </div>
          {parseFailureFields(fields) === undefined && (
            <p className="text-xs text-destructive" role="alert">
              Enter 2 to 20 steps, 0 to 100 turns and 0 to 100 percent.
            </p>
          )}
        </>
      )}
    </div>
  );
}
