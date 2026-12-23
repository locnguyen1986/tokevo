import type { ReactNode } from "react";
import { Button, PageHeader } from "@tokevo/ui";
import { useBillingAvailability, useBillingProbeFailed, useDeploymentStore } from "@tokevo/session/deployment-store";

export function BillingNotAvailable() {
  return (
    <div className="space-y-4" data-testid="billing-not-available">
      <PageHeader
        title="Billing is not available"
        description="This deployment does not include the billing service, so there are no wallets, deposits, refunds or fee schedules to operate. Usage is still metered and priced; see Usage analytics."
      />
    </div>
  );
}

export function BillingGate({ children }: { children: ReactNode }) {
  const billing = useBillingAvailability();
  const probeFailed = useBillingProbeFailed();
  const retry = useDeploymentStore((s) => s.loadCapabilities);
  if (billing === null && probeFailed) {
    return (
      <div role="alert" className="space-y-2 text-sm" data-testid="billing-probe-failed">
        <p className="text-muted-foreground">
          Could not confirm whether this deployment includes billing. Retrying shortly.
        </p>
        <Button type="button" variant="outline" size="sm" onClick={() => void retry()}>
          Retry now
        </Button>
      </div>
    );
  }
  if (billing === null) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Loading…
      </p>
    );
  }
  if (!billing) return <BillingNotAvailable />;
  return <>{children}</>;
}

export function withBillingGate(Page: () => ReactNode): () => ReactNode {
  function GatedBillingPage() {
    return (
      <BillingGate>
        <Page />
      </BillingGate>
    );
  }
  return GatedBillingPage;
}
