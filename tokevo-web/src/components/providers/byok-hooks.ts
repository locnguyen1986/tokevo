import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "@tokevo/ui";
import { formatInt } from "@tokevo/analytics";

import { byokService, type ProviderCredential } from "@/services/byok-service";

import { ORG_FEATURE_BYOK, orgFeatureOn, useOrgFeatures, useOrgFeaturesStore } from "@/stores/org-features-store";
import { resolveActiveOrganization, useOrganizationStore } from "@/stores/organization-store";
import { PlatformPermissions, useOrgPermission, usePlatformRbacStore } from "@/stores/platform-rbac-store";

export function useByokAccess() {
  const organizations = useOrganizationStore((s) => s.organizations);
  const activeOrganizationId = useOrganizationStore((s) => s.activeOrganizationId);
  const activeOrg = resolveActiveOrganization(organizations, activeOrganizationId);
  const orgId = activeOrg?.id;
  const features = useOrgFeatures(orgId);
  const loadFeatures = useOrgFeaturesStore((s) => s.load);
  useEffect(() => {
    if (orgId) void loadFeatures(orgId);
  }, [orgId, loadFeatures]);
  const canManageKeys = useOrgPermission(PlatformPermissions.OrgProvidersManage, orgId);
  const canManagePrices = useOrgPermission(PlatformPermissions.OrgModels, orgId);
  const isOrgAdmin = useOrgPermission(PlatformPermissions.OrgAdmin, orgId);
  const canViewBilling = useOrgPermission(PlatformPermissions.OrgBillingView, orgId);
  const rbacChecked = usePlatformRbacStore((s) => s.lastCheckedAt !== null);
  const rbacError = usePlatformRbacStore((s) => s.lastError);
  const loadPlatformAccess = usePlatformRbacStore((s) => s.loadPlatformAccess);
  return {
    orgId,
    orgName: activeOrg?.name,
    enabled: orgFeatureOn(features.features, ORG_FEATURE_BYOK),
    featuresKnown: features.features !== undefined,
    featuresError: features.error,
    reloadFeatures: features.reload,
    canManageKeys,
    canManagePrices,
    canViewUsage: isOrgAdmin || canViewBilling,
    rbacReady: rbacChecked && rbacError === null,
    rbacError,
    retryRbac: () => void loadPlatformAccess(true),
  };
}

interface LoadState<T> {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reload: () => void;
}

export function useByokLoad<T>(key: string | null, load: () => Promise<T>): LoadState<T> {
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });
  const [nonce, setNonce] = useState(0);
  const [state, setState] = useState<{ key: string | null; nonce: number; data?: T; error?: unknown }>({ key: null, nonce: -1 });
  useEffect(() => {
    if (key === null) return;
    let cancelled = false;
    loadRef.current().then(
      (data) => {
        if (!cancelled) setState({ key, nonce, data });
      },
      (error: unknown) => {
        if (!cancelled) setState((prev) => ({ key, nonce, error, data: prev.key === key ? prev.data : undefined }));
      },
    );
    return () => {
      cancelled = true;
    };
  }, [key, nonce]);
  const reload = useCallback(() => setNonce((n) => n + 1), []);
  const current = state.key === key && key !== null;
  return {
    data: current ? state.data : undefined,
    error: current && state.nonce === nonce ? state.error : undefined,
    loading: key !== null && (!current || state.nonce !== nonce),
    reload,
  };
}

export function errorMessage(err: unknown, fallback = "Something went wrong."): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export async function runKeyTest(credential: Pick<ProviderCredential, "id" | "alias">, onDone?: () => void) {
  try {
    const result = await byokService.testCredential(credential.id);
    if (result.ok) toast.success(`${credential.alias}: key works · ${formatInt(result.latency_ms)} ms`);
    else toast.error(`${credential.alias}: ${result.reason || "the provider rejected the key"}`);
  } catch (err) {
    toast.error(errorMessage(err, "The key could not be tested."));
  } finally {
    onDone?.();
  }
}

export function useByokUsage(orgId: number | null | undefined, days: number, enabled = true) {
  return useByokLoad(enabled && orgId ? `byok-usage:${orgId}:${days}` : null, () => byokService.getUsage(days));
}
