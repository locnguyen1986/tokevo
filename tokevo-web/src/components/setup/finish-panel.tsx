import type { InsightsSetup, ModelGroup } from "@/services/provider-setup-service";
import { count } from "./setup-ui";

export interface SetupOutcome {
  saved: string[];
  refused: { id: string; message: string }[];
  unchecked: string[];
  groups: ModelGroup[];
  insights: InsightsSetup | null;
  problems: string[];
}

export function outcomeLines(outcome: SetupOutcome): { label: string; text: string }[] {
  const lines = [{ label: "Models", text: `${count(outcome.saved.length)} saved with a price` }];
  if (outcome.unchecked.length > 0) lines.push({ label: "Not tested", text: `${outcome.unchecked.join(", ")}: busy or slow just now, and still added` });
  for (const { id, message } of outcome.refused) lines.push({ label: "Left out", text: `${id}: ${message || "the provider refused it"}` });
  for (const group of outcome.groups) {
    if (group.change !== "not_possible") lines.push({ label: group.id, text: group.models.join(", then ") + (group.change === "kept" ? " (kept as it was)" : "") });
    else if (group.id !== "tokevo/auto") lines.push({ label: group.id, text: `Not set up. ${group.reason ?? ""}` });
  }
  const { insights } = outcome;
  if (insights) {
    lines.push({ label: "Insights", text: `On${insights.summaries ? ", with prompt summaries" : ""}` });
    lines.push({ label: "Insights writer", text: insights.writer || (insights.writer_change === "kept" ? "The server’s own" : insights.reason ?? "None") });
  }
  return lines;
}

export function FinishPanel({ outcome }: { outcome: SetupOutcome }) {
  return (
    <div role="status" data-testid="setup-outcome" className="space-y-4 rounded-xl border bg-card p-5 text-sm">
      <h3 className="text-base font-semibold">Your models are set up</h3>
      <dl className="space-y-2">
        {outcomeLines(outcome).map((line, n) => (
          <div key={`${n} ${line.label}`} className="grid gap-x-4 sm:grid-cols-[9rem_minmax(0,1fr)]">
            <dt className="text-muted-foreground">{line.label}</dt><dd className="break-words">{line.text}</dd>
          </div>
        ))}
      </dl>
      {outcome.problems.map((problem) => <p key={problem} className="text-destructive">{problem}</p>)}
    </div>
  );
}
