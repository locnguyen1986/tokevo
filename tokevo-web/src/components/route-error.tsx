import { Button } from "@tokevo/ui";

/** What a route shows when its access check, its code or its page failed to load. */
export function RouteError() {
  return (
    <main role="alert" className="mx-auto flex min-h-[60vh] max-w-lg flex-col items-start justify-center gap-4 p-6">
      <h1 className="text-xl font-semibold">This page could not be loaded</h1>
      <p className="text-sm text-muted-foreground">Something failed on the way. Nothing about your access has changed. Try again, and check your connection if it keeps failing.</p>
      <Button size="sm" onClick={() => window.location.reload()}>Try again</Button>
    </main>
  );
}
