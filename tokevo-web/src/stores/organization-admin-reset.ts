// Drops every cache that belongs to the signed-in person.
//
// Signing in, signing out, impersonation and a session taken over from another
// tab change who the caller IS without a page load. A store left alone would
// show the next person the previous one's organizations, permissions, balance,
// cards or policies.
//
// It lives in its own module because the auth store cannot import the
// organization store directly — the organization service reads the access
// token from the auth store, so the dependency would be circular.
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
  // The remembered post-login bootstrap belongs to the previous identity.
  forgetBootstrap();
}
