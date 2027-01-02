import { Link } from "@tanstack/react-router";
import { Button, Tok } from "@tokevo/ui";

export function NotFoundPage() {
  return (
    <main className="mx-auto flex min-h-[60vh] max-w-lg flex-col items-start justify-center gap-4 p-6">
      <Tok state="asleep" className="h-28" />
      <h1 className="text-xl font-semibold">This page does not exist</h1>
      <p className="text-sm text-muted-foreground">
        The address may be out of date. Platform operations moved to the administration console. An organization's members are under People, its usage under Analytics, and its budgets, billing and settings under Organization. Your profile and API keys are under Account.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button asChild size="sm">
          <Link to="/">Home</Link>
        </Button>
        <Button asChild size="sm" variant="outline">
          <Link to="/account">Account</Link>
        </Button>
        <Button asChild size="sm" variant="outline">
          <Link to="/analytics">Analytics</Link>
        </Button>
      </div>
    </main>
  );
}
