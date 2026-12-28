import { useEffect } from "react";
import { create } from "zustand";
import { billingEnabledOf, cliCommandOf, getAuthConfig } from "./auth-config";

interface DeploymentState {
  billingEnabled: boolean | null;
  billingProbeFailed: boolean;
  billingProbeFailures: number;
  cliCommand: string | null;
  loadCapabilities: () => Promise<void>;
}

let inflight: Promise<void> | null = null;

export const useDeploymentStore = create<DeploymentState>()((set, get) => ({
  billingEnabled: null,
  billingProbeFailed: false,
  billingProbeFailures: 0,
  cliCommand: null,
  loadCapabilities: () => {
    if (get().billingEnabled !== null) return Promise.resolve();
    if (inflight) return inflight;
    inflight = getAuthConfig()
      .then((cfg) => set({ billingEnabled: billingEnabledOf(cfg), cliCommand: cliCommandOf(cfg), billingProbeFailed: false }))
      .catch(() =>
        set((s) => ({ billingEnabled: null, billingProbeFailed: true, billingProbeFailures: s.billingProbeFailures + 1 })),
      )
      .finally(() => {
        inflight = null;
      });
    return inflight;
  },
}));

const BILLING_PROBE_RETRY_MS = 5_000;

export function billingKnownDisabled(): boolean {
  return useDeploymentStore.getState().billingEnabled === false;
}

export function useBillingAvailability(): boolean | null {
  const billingEnabled = useDeploymentStore((s) => s.billingEnabled);
  const failed = useDeploymentStore((s) => s.billingProbeFailed);
  const failures = useDeploymentStore((s) => s.billingProbeFailures);
  const load = useDeploymentStore((s) => s.loadCapabilities);
  useEffect(() => {
    if (billingEnabled !== null) return;
    if (!failed) {
      void load();
      return;
    }
    const timer = setTimeout(() => void load(), BILLING_PROBE_RETRY_MS);
    return () => clearTimeout(timer);
  }, [billingEnabled, failed, failures, load]);
  return billingEnabled;
}

export function useBillingProbeFailed(): boolean {
  return useDeploymentStore((s) => s.billingProbeFailed);
}

export function useBillingEnabled(): boolean {
  return useBillingAvailability() !== false;
}
