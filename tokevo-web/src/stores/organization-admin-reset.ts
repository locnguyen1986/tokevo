import { useBillingAccountStore } from "@/stores/billing-account-store";
import { useBillingStore } from "@/stores/billing-store";
import { useGuardrailStore } from "@/stores/guardrail-store";
import { useMcpActivityStore } from "@/stores/mcp-activity-store";
import { useMcpOrganizationStore } from "@/stores/mcp-organization-store";
import { useMcpStore } from "@/stores/mcp-store";
import { useOrgFeaturesStore } from "@/stores/org-features-store";
import { useOrganizationStore } from "@/stores/organization-store";
import { usePlatformRbacStore } from "@/stores/platform-rbac-store";
import { forgetBootstrap } from "@/lib/post-login";

export function resetIdentityScopedStores(): void {
  for (const store of [
    useMcpActivityStore,
    useMcpStore,
    useMcpOrganizationStore,
    useOrganizationStore,
    useOrgFeaturesStore,
    useBillingStore,
    useBillingAccountStore,
    useGuardrailStore,
    usePlatformRbacStore,
  ]) store.getState().reset();
  forgetBootstrap();
}
