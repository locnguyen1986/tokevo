import { formatInt } from "@tokevo/analytics";
import { Tok } from "@tokevo/ui";
import type { LatestRequest } from "./use-latest-request";
import { requestCost } from "./setup-model";

const FROM: Record<string, string> = { "claude-code": "Claude Code", claude_code: "Claude Code", codex: "Codex", opencode: "OpenCode" };

export function ReceiptPanel({ ready, name, latest }: { ready: boolean; name: string; latest: LatestRequest }) {
  const { request, failure } = latest;
  return (
    <div aria-live="polite" data-testid="setup-receipt" className="rounded-xl bg-primary p-6 text-primary-foreground">
      <Tok state={request ? "idle" : ready ? "watching" : "asleep"} level={0.5} body={false} cheer={Boolean(request)} className="mb-5 h-20 [--brand-lilac:currentColor] [--brand-mark:currentColor]" />
      {request ? (
        <div className="space-y-4">
          <h2 className="break-words text-2xl font-semibold leading-tight tracking-tight">{name} is connected</h2>
          <dl className="space-y-2 rounded-lg bg-card p-5 text-sm text-card-foreground">
            {[
              ["From", FROM[request.source]],
              ["Model", request.model],
              ["Input", `${formatInt(request.prompt_tokens + request.cache_read_tokens + request.cache_creation_tokens)} tokens`],
              ["Output", `${formatInt(request.completion_tokens)} tokens`],
            ].map(([key, value]) => value ? (
              <div key={key} className="flex justify-between gap-4"><dt className="text-muted-foreground">{key}</dt><dd className="break-all text-right tabular-nums">{value}</dd></div>
            ) : null)}
            <div className="flex items-baseline justify-between gap-4 border-t-2 border-dashed border-muted-foreground/40 pt-3">
              <dt className="font-semibold">Cost</dt><dd className="text-2xl font-bold tabular-nums">{requestCost(request.estimated_cost_usd)}</dd>
            </div>
          </dl>
          <p className="text-sm leading-relaxed">Every request gets a line like this, with who made it.</p>
        </div>
      ) : (
        <div className="flex flex-col gap-6">
          <svg viewBox="0 0 240 134" className="block w-full" aria-hidden="true">
            <rect x="4" y="42" width="66" height="46" rx="8" className="fill-foreground" />
            <path d="M18 58l8 7-8 7M32 73h14" className="fill-none stroke-background" strokeWidth="3" strokeLinecap="round" strokeLinejoin="round" />
            <path d="M78 65h84" stroke="currentColor" strokeWidth="3" strokeDasharray="2 9" strokeLinecap="round" />
            <path d="M170 10h62v104l-8-7-8 7-8-7-7 7-8-7-8 7-8-7-7 7z" className="fill-card" />
            <path d="M182 30h38M182 46h26M182 62h38M182 82h18" className="stroke-muted-foreground/40" strokeWidth="4" strokeLinecap="round" />
          </svg>
          <div className="space-y-2">
            <h2 className="text-2xl font-semibold leading-tight tracking-tight">{ready ? "Waiting for your first request" : "Add a model to start"}</h2>
            <p className="text-sm leading-relaxed">{ready ? "Run the command and it appears here on its own. No need to refresh." : "With a provider in place, your first request shows up here with what it cost."}</p>
          </div>
        </div>
      )}
      {failure ? (
        <p role="alert" className="mt-4 break-words rounded-lg bg-card p-4 text-sm leading-relaxed text-card-foreground">
          <strong>A request arrived but failed{failure.status ? ` (${failure.status})` : ""}.</strong> It asked for {failure.model}. Check that the provider’s key allows this model, then try again.
        </p>
      ) : null}
    </div>
  );
}
