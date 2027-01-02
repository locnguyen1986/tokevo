import { Tok } from "@tokevo/ui";

export function RoutePending() {
  return (
    <div role="status" aria-live="polite" className="flex min-h-[40vh] flex-col items-center justify-center gap-3 p-6 text-sm text-muted-foreground">
      <Tok state="thinking" className="h-14" />
      Loading…
    </div>
  );
}
