import { create } from "zustand";
import {
  organizationService,
  type UserOrganization,
} from "@/services/organization-service";
import { ApiError } from "@tokevo/session/api-client";


const PENDING_MEMBERSHIP_RETRY_DELAYS_MS = [2000, 2000, 4000, 6000];
let identityGeneration = 0;
let pendingOrganizations: Promise<void> | null = null;

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function isPendingMembershipError(err: unknown): boolean {
  return err instanceof ApiError && err.status === 403;
}

interface SwitchOrganizationOptions {
  retryOnPendingMembership?: boolean;
  returnTo?: string;
}

interface OrganizationState {
  organizations: UserOrganization[];
  workspaceOnly: boolean;
  activeOrganizationId: number | null;
  organizationsLoaded: boolean;
  isLoading: boolean;
  isSwitching: boolean;
  lastError: string | null;
  fetchOrganizations: (force?: boolean, signal?: AbortSignal) => Promise<void>;
  adoptOrganizations: (organizations: UserOrganization[]) => void;
  switchOrganization: (
    organizationId: number,
    options?: SwitchOrganizationOptions,
  ) => Promise<void>;
  reset: () => void;
}

export function resolveActiveOrganization(
  organizations: UserOrganization[],
  activeOrganizationId: number | null,
): UserOrganization | undefined {
  return (
    organizations.find((o) => o.active) ??
    organizations.find((o) => o.id === activeOrganizationId) ??
    organizations[0]
  );
}

function loadedState(organizations: UserOrganization[]) {
  const activeOrganizationId =
    organizations.find((o) => o.active)?.id ?? organizations[0]?.id ?? null;
  return {
    organizations,
    activeOrganizationId,
    organizationsLoaded: true,
    isLoading: false,
    lastError: null,
  };
}

export const useOrganizationStore = create<OrganizationState>((set, get) => ({
  organizations: [],
  workspaceOnly: false,
  activeOrganizationId: null,
  organizationsLoaded: false,
  isLoading: false,
  isSwitching: false,
  lastError: null,

  async fetchOrganizations(force = false, signal?: AbortSignal) {
    if (pendingOrganizations) return pendingOrganizations;
    if (!force && get().organizationsLoaded) return;
    const generation = identityGeneration;
    set({ isLoading: true, lastError: null });
    const request = (async () => {
    try {
      const resp = await organizationService.listMine(signal);
      if (generation !== identityGeneration) return;
      set({ ...loadedState(resp.data ?? []), workspaceOnly: resp.workspace_only === true });
    } catch (err) {
      if (generation !== identityGeneration) return;
      set({
        isLoading: false,
        lastError: err instanceof Error ? err.message : String(err),
      });
    }
    })();
    pendingOrganizations = request;
    try { await request; } finally {
      if (pendingOrganizations === request) pendingOrganizations = null;
    }
  },

  adoptOrganizations(organizations) {
    set(loadedState(organizations));
  },

  async switchOrganization(organizationId, options = {}) {
    if (organizationId === get().activeOrganizationId || get().isSwitching) return;
    set({ isSwitching: true, lastError: null });
    const generation = identityGeneration;
    const retryDelays = options.retryOnPendingMembership
      ? PENDING_MEMBERSHIP_RETRY_DELAYS_MS
      : [];
    for (let attempt = 0; ; attempt++) {
      if (attempt < retryDelays.length) {
        await wait(retryDelays[attempt]);
      }
      try {
        if (generation !== identityGeneration) return;
        await organizationService.setActive(organizationId);
        if (generation !== identityGeneration) return;
        const returnTo = options.returnTo;
        window.location.assign(returnTo?.startsWith("/") && !returnTo.startsWith("//") ? returnTo : "/");
        return;
      } catch (err) {
        if (generation !== identityGeneration) return;
        if (isPendingMembershipError(err) && attempt + 1 < retryDelays.length) {
          continue;
        }
        set({
          isSwitching: false,
          lastError: err instanceof Error ? err.message : String(err),
        });
        throw err;
      }
    }
  },

  reset() {
    identityGeneration += 1;
    pendingOrganizations = null;
    set({
      organizations: [],
      workspaceOnly: false,
      activeOrganizationId: null,
      organizationsLoaded: false,
      isLoading: false,
      isSwitching: false,
      lastError: null,
    });
  },
}));
