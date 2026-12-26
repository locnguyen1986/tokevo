import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "@tokevo/ui";

import { AuthenticatorSettings } from "@/components/settings/authenticator-settings";

function SecurityRoute() {
  return (
    <div className="space-y-6">
      <PageHeader
        as="h1"
        title="Security"
        description="Confirm your password sign-in with a code from an authenticator app."
      />
      <AuthenticatorSettings />
    </div>
  );
}

export const Route = createFileRoute("/account/security")({
  component: SecurityRoute,
});
