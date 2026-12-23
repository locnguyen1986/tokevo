import { create } from "zustand";

import { billingService, newClientOperationKey } from "@/services/billing-service";
import { useOrganizationStore } from "@/stores/organization-store";

function actingAs(orgId: number): boolean {
  const org = useOrganizationStore.getState();
  if (org.isSwitching) return false;
  return org.activeOrganizationId === orgId;
}

export class LastCardWithAutoTopup extends Error {
  readonly status = 409;
  readonly code = "last_card_auto_topup";

  constructor() {
    super(
      "Auto top-up is on and this is the only saved card, so it cannot be " +
        "removed. Turn auto top-up off, or add another card first.",
    );
    this.name = "LastCardWithAutoTopup";
  }
}

const openSetups = new Map<number, { opKey: string; created?: BillingSetupIntentCreated }>();

const CARD_POLL_ATTEMPTS = 10;
const CARD_POLL_INTERVAL_MS = 1_000;

interface BillingAccountState {
  config: BillingConfig | null;
  configLoaded: boolean;
  configLoading: boolean;
  configError: unknown;

  orgId: number | null;
  generation: number;

  cards: BillingPaymentMethod[];
  cardsLoaded: boolean;
  cardsLoading: boolean;
  cardsError: unknown;
  cardBusyId: string | null;
  cardActionError: unknown;
  cardActionKind: "remove" | "default" | null;

  autoTopup: BillingAutoTopup | null;
  autoTopupLoaded: boolean;
  autoTopupLoading: boolean;
  autoTopupError: unknown;
  autoTopupSaving: boolean;
  autoTopupSaveError: unknown;
  autoTopupSeq: number;

  fetchConfig: (orgId: number, force?: boolean) => Promise<BillingConfig | null>;
  loadCards: (orgId: number, force?: boolean) => Promise<BillingPaymentMethod[] | null>;
  beginSetup: (orgId: number) => Promise<BillingSetupIntentCreated>;
  awaitCard: (orgId: number, provider: BillingPaymentProvider, providerPaymentMethodId: string) => Promise<BillingPaymentMethod | null>;
  abandonSetup: (orgId: number) => void;
  setDefaultCard: (orgId: number, paymentMethodId: string) => Promise<void>;
  removeCard: (orgId: number, paymentMethodId: string) => Promise<void>;
  clearCardActionError: () => void;

  loadAutoTopup: (orgId: number, force?: boolean) => Promise<void>;
  saveAutoTopup: (orgId: number, update: BillingAutoTopupUpdate) => Promise<BillingAutoTopup>;
  clearAutoTopupSaveError: () => void;

  reset: () => void;
}

const emptyOrgSlice = (orgId: number, generation: number) => ({
  orgId,
  generation,
  cards: [],
  cardsLoaded: false,
  cardsLoading: false,
  cardsError: null,
  cardBusyId: null,
  cardActionError: null,
  cardActionKind: null,
  autoTopup: null,
  autoTopupLoaded: false,
  autoTopupLoading: false,
  autoTopupError: null,
  autoTopupSaving: false,
  autoTopupSaveError: null,
  autoTopupSeq: 0,
});

function wait(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export const useBillingAccountStore = create<BillingAccountState>((set, get) => {
  function adopt(orgId: number): boolean {
    if (!actingAs(orgId)) return false;
    const state = get();
    if (state.orgId !== orgId) {
      set(emptyOrgSlice(orgId, state.generation + 1));
    }
    return true;
  }

  function live(orgId: number, generation: number): boolean {
    const state = get();
    return state.orgId === orgId && state.generation === generation && actingAs(orgId);
  }

  return {
    config: null,
    configLoaded: false,
    configLoading: false,
    configError: null,
    ...emptyOrgSlice(0, 0),
    orgId: null,

    async fetchConfig(orgId, force = false) {
      const state = get();
      if (!force && state.configLoaded && state.config) return state.config;
      if (state.configLoading) return state.config;
      if (!actingAs(orgId)) return null;
      set({ configLoading: true, configError: null });
      try {
        const config = await billingService.getConfig(orgId);
        set({ config, configLoaded: true, configLoading: false });
        return config;
      } catch (err) {
        set({ configLoaded: true, configLoading: false, configError: err });
        return null;
      }
    },

    async loadCards(orgId, force = false) {
      if (!adopt(orgId)) return null;
      const state = get();
      if (!force && state.cardsLoaded && state.cardsError == null) return state.cards;
      if (state.cardsLoading && !force) return null;
      const gen = get().generation;
      set({ cardsLoading: true });
      try {
        const cards = await billingService.listPaymentMethods(orgId);
        if (!live(orgId, gen)) return null;
        set({ cards, cardsLoaded: true, cardsLoading: false, cardsError: null });
        return cards;
      } catch (err) {
        if (!live(orgId, gen)) return null;
        set({ cardsLoaded: true, cardsLoading: false, cardsError: err });
        return null;
      }
    },

    async beginSetup(orgId) {
      if (!actingAs(orgId)) {
        throw new Error(
          "The active organization changed, so the card was not started. Nothing was saved.",
        );
      }
      let open = openSetups.get(orgId);
      if (open?.created) return open.created;
      if (!open) {
        open = { opKey: newClientOperationKey() };
        openSetups.set(orgId, open);
      }
      const created = await billingService.createSetupIntent(orgId, {
        client_operation_key: open.opKey,
      });
      open.created = created;
      return created;
    },

    async awaitCard(orgId, provider, providerPaymentMethodId) {
      for (let attempt = 0; attempt < CARD_POLL_ATTEMPTS; attempt++) {
        const cards = await get().loadCards(orgId, true);
        const found = cards?.find((c) =>
          c.provider === provider && !!c.provider_payment_method_id && c.provider_payment_method_id === providerPaymentMethodId);
        if (found) {
          openSetups.delete(orgId);
          return found;
        }
        if (!actingAs(orgId)) return null;
        await wait(CARD_POLL_INTERVAL_MS);
      }
      return null;
    },

    abandonSetup(orgId) {
      openSetups.delete(orgId);
    },

    async setDefaultCard(orgId, paymentMethodId) {
      if (!adopt(orgId)) return;
      const gen = get().generation;
      set({ cardBusyId: paymentMethodId, cardActionError: null, cardActionKind: null });
      try {
        await billingService.setDefaultPaymentMethod(orgId, paymentMethodId);
        if (!live(orgId, gen)) return;
        await get().loadCards(orgId, true);
        await get().loadAutoTopup(orgId, true);
      } catch (err) {
        if (!live(orgId, gen)) return;
        set({ cardActionError: err, cardActionKind: "default" });
        throw err;
      } finally {
        if (live(orgId, gen)) set({ cardBusyId: null });
      }
    },

    async removeCard(orgId, paymentMethodId) {
      if (!adopt(orgId)) return;
      const state = get();
      if (
        state.autoTopup?.enabled &&
        state.cards.length === 1 &&
        state.cards[0]?.payment_method_id === paymentMethodId
      ) {
        const refusal = new LastCardWithAutoTopup();
        set({ cardActionError: refusal, cardActionKind: "remove" });
        throw refusal;
      }
      const gen = get().generation;
      set({ cardBusyId: paymentMethodId, cardActionError: null, cardActionKind: null });
      try {
        await billingService.removePaymentMethod(orgId, paymentMethodId);
        if (!live(orgId, gen)) return;
        await get().loadCards(orgId, true);
        await get().loadAutoTopup(orgId, true);
      } catch (err) {
        if (!live(orgId, gen)) return;
        set({ cardActionError: err, cardActionKind: "remove" });
        throw err;
      } finally {
        if (live(orgId, gen)) set({ cardBusyId: null });
      }
    },

    clearCardActionError() {
      set({ cardActionError: null, cardActionKind: null });
    },

    async loadAutoTopup(orgId, force = false) {
      if (!adopt(orgId)) return;
      const state = get();
      if (!force && state.autoTopupLoaded && state.autoTopupError == null) return;
      if (state.autoTopupLoading && !force) return;
      const gen = get().generation;
      const seq = get().autoTopupSeq;
      set({ autoTopupLoading: true });
      try {
        const rule = await billingService.getAutoTopup(orgId);
        if (!live(orgId, gen)) return;
        if (get().autoTopupSeq !== seq) {
          set({ autoTopupLoading: false });
          return;
        }
        set({
          autoTopup: rule,
          autoTopupLoaded: true,
          autoTopupLoading: false,
          autoTopupError: null,
        });
      } catch (err) {
        if (!live(orgId, gen)) return;
        set({ autoTopupLoaded: true, autoTopupLoading: false, autoTopupError: err });
      }
    },

    async saveAutoTopup(orgId, update) {
      if (!adopt(orgId)) {
        const refused = new Error(
          "The active organization changed, so auto top-up was not changed.",
        );
        set({ autoTopupSaveError: refused });
        throw refused;
      }
      const gen = get().generation;
      const seq = get().autoTopupSeq + 1;
      set({ autoTopupSaving: true, autoTopupSaveError: null, autoTopupSeq: seq });
      try {
        const rule = await billingService.putAutoTopup(orgId, update);
        if (live(orgId, gen)) {
          set({ autoTopup: rule, autoTopupLoaded: true, autoTopupError: null });
        }
        return rule;
      } catch (err) {
        if (live(orgId, gen)) set({ autoTopupSaveError: err });
        throw err;
      } finally {
        if (live(orgId, gen)) set({ autoTopupSaving: false });
      }
    },

    clearAutoTopupSaveError() {
      set({ autoTopupSaveError: null });
    },

    reset() {
      openSetups.clear();
      set((state) => ({
        config: null,
        configLoaded: false,
        configLoading: false,
        configError: null,
        ...emptyOrgSlice(0, state.generation + 1),
        orgId: null,
      }));
    },
  };
});
