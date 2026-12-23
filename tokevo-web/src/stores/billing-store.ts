import { create } from "zustand";

import {
  BillingScopeError,
  billingService,
  canonicalAmount,
  newClientOperationKey,
} from "@/services/billing-service";
import { useOrganizationStore } from "@/stores/organization-store";

const CACHE_TTL_MS = 15_000;

const LOCAL_DEPOSITS_PREFIX = "tokevo-billing-deposits";
const MAX_REMEMBERED_DEPOSITS = 25;

const DEPOSIT_PAGE_SIZE = 25;

function depositsKey(orgId: number): string {
  return `${LOCAL_DEPOSITS_PREFIX}:${orgId}`;
}

function intentKey(orgId: number, amount: string, currency: string): string {
  return `${orgId}|${canonicalAmount(amount)}|${currency.toUpperCase()}`;
}

interface DepositOptions {
  reviewedQuoteId?: string;
  mode?: BillingCardEntry;
  paymentMethodId?: string;
  savePaymentMethod?: boolean;
}

interface BillingState {
  orgId: number | null;
  generation: number;

  credits: BillingCredits | null;
  creditsLoaded: boolean;
  isLoading: boolean;
  creditsFresh: boolean;
  lastCheckedAt: number | null;
  lastError: unknown;

  rememberedDepositIds: string[];
  deposits: Record<string, BillingDeposit>;
  depositOrder: string[];
  depositsCursor: BillingDepositCursor | null;
  depositsListError: unknown;
  depositsListed: boolean;
  depositsPaging: boolean;
  depositsPagingError: unknown;
  unreadableDepositIds: string[];
  depositsLoading: boolean;
  depositsLoaded: boolean;

  isDepositing: boolean;
  depositError: unknown;
  pendingPurchase: PendingPurchase | null;
  pendingPurchaseUnsaved: boolean;
  unverifiedPurchase: UnverifiedBlock | null;

  fetchCredits: (orgId: number, force?: boolean) => Promise<boolean>;
  startDeposit: (
    orgId: number,
    amount: string,
    currency: string,
    options?: DepositOptions,
  ) => Promise<BillingDepositCreated>;
  loadDeposit: (
    orgId: number,
    depositId: string,
    force?: boolean,
  ) => Promise<void>;
  loadDeposits: (orgId: number, options?: { force?: boolean }) => Promise<void>;
  loadMoreDeposits: (orgId: number) => Promise<void>;
  loadRememberedDeposits: (
    orgId: number,
    options?: { force?: boolean },
  ) => Promise<void>;
  adoptDeposit: (
    orgId: number,
    depositId: string,
  ) => Promise<BillingDeposit | null>;
  rememberDeposit: (orgId: number, depositId: string) => void;
  forgetPendingPurchase: (orgId: number, opKey: string) => Promise<void>;
  acknowledgeUnverifiedPurchase: (depositId: string) => Promise<void>;
  reset: () => void;
}

function readRememberedIds(orgId: number | null): string[] {
  if (orgId === null || typeof window === "undefined") return [];
  try {
    const raw = window.localStorage.getItem(depositsKey(orgId));
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((v): v is string => typeof v === "string");
  } catch {
    return [];
  }
}

function writeRememberedIds(orgId: number, ids: string[]): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(depositsKey(orgId), JSON.stringify(ids));
  } catch {
  }
}

function rememberInStorage(orgId: number, depositId: string): string[] {
  const existing = readRememberedIds(orgId).filter((id) => id !== depositId);
  const ids = [depositId, ...existing].slice(0, MAX_REMEMBERED_DEPOSITS);
  writeRememberedIds(orgId, ids);
  return ids;
}

const outstandingKeys = new Map<string, string>();

const PENDING_PURCHASE_PREFIX = "tokevo-billing-pending";

interface PendingPurchase {
  intent: string;
  opKey: string;
  scopeUnverified?: boolean;
  depositId?: string;
  amount: string;
  currency: string;
  startedAt: string;
}

function pendingKey(orgId: number): string {
  return `${PENDING_PURCHASE_PREFIX}:${orgId}`;
}

function readPending(orgId: number | null): PendingPurchase | null {
  if (orgId === null || typeof window === "undefined") return null;
  try {
    const raw = window.localStorage.getItem(pendingKey(orgId));
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    const p = parsed as Partial<PendingPurchase>;
    if (typeof p.intent !== "string" || typeof p.opKey !== "string") {
      return null;
    }
    return {
      intent: p.intent,
      opKey: p.opKey,
      scopeUnverified: p.scopeUnverified === true,
      depositId: typeof p.depositId === "string" ? p.depositId : undefined,
      amount: typeof p.amount === "string" ? p.amount : "",
      currency: typeof p.currency === "string" ? p.currency : "",
      startedAt: typeof p.startedAt === "string" ? p.startedAt : "",
    };
  } catch {
    return null;
  }
}

function writePending(orgId: number, value: PendingPurchase | null): boolean {
  if (value !== null) memoryTombstones.delete(orgId);
  if (value === null) memoryPending.delete(orgId);
  else memoryPending.set(orgId, value);

  if (typeof window === "undefined") return false;
  try {
    if (value === null) window.localStorage.removeItem(pendingKey(orgId));
    else window.localStorage.setItem(pendingKey(orgId), JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

function clearStoredPending(orgId: number): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.removeItem(pendingKey(orgId));
  } catch {
  }
}

const memoryPending = new Map<number, PendingPurchase>();

const memoryTombstones = new Map<number, string>();

function currentPending(orgId: number | null): PendingPurchase | null {
  if (orgId === null) return null;
  const inMemory = memoryPending.get(orgId);
  const stored = readPending(orgId);

  if (stored) {
    const removedThis = memoryTombstones.get(orgId) === stored.opKey;
    if (inMemory && inMemory.opKey === stored.opKey) return inMemory;
    if (removedThis) return inMemory ?? null;
    return stored;
  }

  if (inMemory && memoryTombstones.get(orgId) !== inMemory.opKey) return inMemory;
  return null;
}

function pendingConflict(orgId: number | null): PendingPurchase | null {
  if (orgId === null) return null;
  const inMemory = memoryPending.get(orgId);
  const stored = readPending(orgId);
  if (!inMemory || !stored) return null;
  if (inMemory.opKey === stored.opKey) return null;
  return stored;
}

const UNVERIFIED_PURCHASE_KEY = "tokevo-billing-unverified";

interface UnverifiedBlock {
  depositId: string;
  orgId?: number;
  opKey?: string;
}

let memoryUnverified: UnverifiedBlock | null = null;

function storedUnverified(): UnverifiedBlock | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = window.localStorage.getItem(UNVERIFIED_PURCHASE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<UnverifiedBlock>;
    if (typeof parsed?.depositId !== "string") return null;
    return {
      depositId: parsed.depositId,
      orgId: typeof parsed.orgId === "number" ? parsed.orgId : undefined,
      opKey: typeof parsed.opKey === "string" ? parsed.opKey : undefined,
    };
  } catch {
    return null;
  }
}

function readUnverified(): UnverifiedBlock | null {
  return storedUnverified() ?? memoryUnverified;
}

function writeUnverified(value: UnverifiedBlock | null): boolean {
  memoryUnverified = value;
  if (typeof window === "undefined") return false;
  try {
    if (value === null) window.localStorage.removeItem(UNVERIFIED_PURCHASE_KEY);
    else {
      window.localStorage.setItem(UNVERIFIED_PURCHASE_KEY, JSON.stringify(value));
    }
    return true;
  } catch {
    return false;
  }
}

type LockManagerLike = {
  request: (name: string, fn: () => Promise<unknown>) => Promise<unknown>;
};

async function withPurchaseLock<T>(run: () => Promise<T>): Promise<T> {
  const locks = (globalThis as { navigator?: { locks?: unknown } }).navigator
    ?.locks as LockManagerLike | undefined;
  if (locks && typeof locks.request === "function") {
    return locks.request("tokevo-billing-purchase", run) as Promise<T>;
  }
  return run();
}

const TERMINAL_STATUSES = new Set([
  "credited",
  "partially_refunded",
  "refunded",
  "charged_back",
  "partially_charged_back",
  "failed",
  "cancelled",
  "closed",
]);

let inFlight: { intent: string; promise: Promise<BillingDepositCreated> } | null =
  null;

const depositReads = new Map<
  string,
  { seq: number; promise: Promise<BillingDeposit> }
>();

const REQUEST_TIMEOUT_MS = 20_000;

class RequestTimeout extends Error {
  constructor() {
    super("The billing service did not respond in time.");
    this.name = "RequestTimeout";
  }
}

export class PurchaseAlreadyOpen extends Error {
  readonly depositId?: string;

  constructor(depositId?: string) {
    super(
      depositId
        ? `A purchase (${depositId}) is already open in this browser and can ` +
          "still be paid. Resume it, or choose to start a separate purchase " +
          "before buying a different amount."
        : "A purchase attempt from this browser has not been confirmed yet. " +
          "Resume it, or choose to start a separate purchase before buying a " +
          "different amount.",
    );
    this.name = "PurchaseAlreadyOpen";
    this.depositId = depositId;
  }
}

export class PurchaseProtectionUnavailable extends Error {
  constructor() {
    super(
      "This browser cannot save a record of the purchase, so it cannot " +
        "guarantee that retrying would not charge you twice. Nothing has been " +
        "sent. Try a normal (non-private) window, or free up storage.",
    );
    this.name = "PurchaseProtectionUnavailable";
  }
}

export class UnverifiedPurchaseScope extends Error {
  readonly depositId: string;

  constructor(depositId: string) {
    super(
      depositId
        ? "The active organization changed while this purchase was being " +
          "started, so it was not opened. It may exist — quote purchase id " +
          `${depositId} to support rather than starting another one.`
        :
          "The organization this purchase was being started for could not be " +
          "confirmed, and the billing service's answer did not name the " +
          "purchase. It may exist. Contact support with the time of this " +
          "attempt rather than starting another one.",
    );
    this.name = "UnverifiedPurchaseScope";
    this.depositId = depositId;
  }
}

function withTimeout<T>(work: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout>;
  return Promise.race([
    work,
    new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new RequestTimeout()), REQUEST_TIMEOUT_MS);
    }),
  ]).finally(() => clearTimeout(timer)) as Promise<T>;
}

let readSequence = 0;
const appliedSequence = new Map<string, number>();

function claimApply(
  key: string,
  seq: number,
  incoming?: BillingDeposit,
  held?: BillingDeposit,
): boolean {
  const a = timestampOf(incoming);
  const b = timestampOf(held);
  if (a !== null && b !== null) {
    const order = compareTimestamps(a, b);
    if (order !== 0) {
      if (order < 0) return false;
      appliedSequence.set(key, Math.max(appliedSequence.get(key) ?? 0, seq));
      return true;
    }
  }
  if ((appliedSequence.get(key) ?? 0) > seq) return false;
  appliedSequence.set(key, seq);
  return true;
}

function timestampOf(deposit?: BillingDeposit): [number, string] | null {
  const raw = deposit?.updated_at;
  if (!raw) return null;
  const parsed = Date.parse(raw);
  if (Number.isNaN(parsed)) return null;
  const fraction = /\.(\d+)/.exec(raw)?.[1] ?? "";
  return [parsed, fraction.slice(3).padEnd(9, "0")];
}

function compareTimestamps(a: [number, string], b: [number, string]): number {
  if (a[0] !== b[0]) return a[0] < b[0] ? -1 : 1;
  if (a[1] === b[1]) return 0;
  return a[1] < b[1] ? -1 : 1;
}

interface DepositRead {
  seq: number;
  promise: Promise<BillingDeposit>;
}

function readDeposit(
  orgId: number,
  generation: number,
  depositId: string,
  force = false,
): DepositRead {
  const key = `${orgId}|${generation}|${depositId}`;
  if (force) depositReads.delete(key);
  const existing = depositReads.get(key);
  if (existing) return { seq: existing.seq, promise: existing.promise };
  const seq = ++readSequence;
  const promise: Promise<BillingDeposit> = withTimeout(
    billingService.getDeposit(orgId, depositId),
  ).finally(() => {
    if (depositReads.get(key)?.promise === promise) depositReads.delete(key);
  });
  const entry = { seq, promise };
  depositReads.set(key, entry);
  return entry;
}

function depositReadKey(orgId: number, generation: number, depositId: string) {
  return `${orgId}|${generation}|${depositId}`;
}

function actingAs(orgId: number): boolean {
  const org = useOrganizationStore.getState();
  if (org.isSwitching) return false;
  return org.activeOrganizationId === orgId;
}

let inFlightCredits: Promise<boolean> | null = null;

let depositBatchToken = 0;

let depositListToken = 0;

let depositPageToken = 0;

let inFlightDepositList: { key: string; promise: Promise<void> } | null = null;

const emptyForOrg = (orgId: number, generation: number) => ({
  orgId,
  generation,
  credits: null,
  creditsLoaded: false,
  creditsFresh: false,
  isLoading: false,
  lastCheckedAt: null,
  lastError: null,
  rememberedDepositIds: readRememberedIds(orgId),
  deposits: {},
  depositOrder: [],
  depositsCursor: null,
  depositsListError: null,
  depositsListed: false,
  depositsPaging: false,
  depositsPagingError: null,
  unreadableDepositIds: [],
  depositsLoading: false,
  depositsLoaded: false,
  isDepositing: false,
  depositError: null,
  pendingPurchase: currentPending(orgId),
  pendingPurchaseUnsaved: false,
  unverifiedPurchase: readUnverified(),
});

export const useBillingStore = create<BillingState>((set, get) => ({
  orgId: null,
  generation: 0,
  credits: null,
  creditsLoaded: false,
  creditsFresh: false,
  isLoading: false,
  lastCheckedAt: null,
  lastError: null,
  rememberedDepositIds: [],
  deposits: {},
  depositOrder: [],
  depositsCursor: null,
  depositsListError: null,
  depositsListed: false,
  depositsPaging: false,
  depositsPagingError: null,
  unreadableDepositIds: [],
  depositsLoading: false,
  depositsLoaded: false,
  isDepositing: false,
  depositError: null,
  pendingPurchase: null,
  pendingPurchaseUnsaved: false,
  unverifiedPurchase: readUnverified(),

  async fetchCredits(orgId, force = false) {
    if (!actingAs(orgId)) return false;
    const state = get();
    if (state.orgId !== orgId) {
      depositReads.clear();
      depositBatchToken++;
      set(emptyForOrg(orgId, state.generation + 1));
    } else if (state.isLoading) {
      if (!force) return false;
      if (inFlightCredits) await withTimeout(inFlightCredits).catch(() => {});
      if (get().orgId !== orgId || !actingAs(orgId)) return false;
      return get().fetchCredits(orgId, true);
    } else if (
      !force &&
      state.lastCheckedAt &&
      Date.now() - state.lastCheckedAt < CACHE_TTL_MS
    ) {
      return state.credits !== null && state.lastError == null;
    }
    const gen = get().generation;
    set({ isLoading: true, lastError: null });
    const run = (async (): Promise<boolean> => {
      try {
        const credits = await withTimeout(billingService.getCredits(orgId));
        if (!current(get(), orgId, gen)) return false;
        if (!actingAs(orgId)) {
          set({ isLoading: false });
          return false;
        }
        set({
          credits,
          creditsLoaded: true,
          creditsFresh: true,
          isLoading: false,
          lastCheckedAt: Date.now(),
        });
        return true;
      } catch (err) {
        if (!current(get(), orgId, gen)) return false;
        if (!actingAs(orgId)) {
          set({ isLoading: false });
          return false;
        }
        set({
          creditsLoaded: true,
          creditsFresh: false,
          isLoading: false,
          lastCheckedAt: Date.now(),
          lastError: err,
        });
        return false;
      }
    })();
    inFlightCredits = run;
    try {
      return await run;
    } finally {
      if (inFlightCredits === run) inFlightCredits = null;
    }
  },

  startDeposit(orgId, amount, currency, options) {
    if (!actingAs(orgId)) {
      return Promise.reject(
        new Error(
          "The active organization changed, so this purchase was not started. " +
            "Nothing has been charged.",
        ),
      );
    }
    const key = intentKey(orgId, amount, currency);

    if (inFlight && inFlight.intent === key) return inFlight.promise;
    if (inFlight) {
      return Promise.reject(
        new Error(
          "Another purchase is already being started. Wait for it to finish " +
            "before starting a different one.",
        ),
      );
    }

    const owns = () => get().orgId === orgId;
    if (owns()) set({ isDepositing: true, depositError: null });

    const promise = withPurchaseLock(async () => {
      try {
        return await runPurchase();
      } finally {
        inFlight = null;
        if (owns()) set({ isDepositing: false });
      }
    });
    inFlight = { intent: key, promise };
    return promise;

    async function runPurchase(): Promise<BillingDepositCreated> {
      if (!actingAs(orgId)) {
        throw new Error(
          "The active organization changed, so this purchase was not started. " +
            "Nothing has been charged.",
        );
      }

      const unverified = readUnverified();
      if (unverified) throw new UnverifiedPurchaseScope(unverified.depositId);

      const conflict = pendingConflict(orgId);
      if (conflict) throw new PurchaseAlreadyOpen(conflict.depositId);

      const open = currentPending(orgId);

      if (open?.scopeUnverified) {
        throw new UnverifiedPurchaseScope(open.depositId ?? "");
      }

      if (open && open.intent !== key) throw new PurchaseAlreadyOpen(open.depositId);

      const wireAmount = canonicalAmount(amount);
      let opKey = open ? open.opKey : outstandingKeys.get(key);
      let persisted = Boolean(open);
      if (!opKey) {
        opKey = newClientOperationKey();
        outstandingKeys.set(key, opKey);
        persisted = writePending(orgId, {
          intent: key,
          opKey,
          amount: wireAmount,
          currency,
          startedAt: new Date().toISOString(),
        });
        if (!persisted) {
          outstandingKeys.delete(key);
          memoryPending.delete(orgId);
          if (owns()) set({ pendingPurchase: null, pendingPurchaseUnsaved: true });
          throw new PurchaseProtectionUnavailable();
        }
      }

      const operationKey = opKey;

      const blockUnattributable = (depositId: string): never => {
        const blocked = writeUnverified({
          depositId,
          orgId,
          opKey: operationKey,
        });
        outstandingKeys.delete(key);
        if (blocked) {
          writePending(orgId, {
            intent: key,
            opKey: operationKey,
            depositId,
            amount: wireAmount,
            currency,
            startedAt: open?.startedAt || new Date().toISOString(),
            scopeUnverified: true,
          });
        } else {
          writePending(orgId, null);
          memoryTombstones.set(orgId, operationKey);
        }
        if (owns()) {
          set({
            pendingPurchase: currentPending(orgId),
            pendingPurchaseUnsaved: !blocked,
            unverifiedPurchase: readUnverified(),
          });
        }
        throw new UnverifiedPurchaseScope(depositId);
      };

      try {
        let attributed = false;
        let created: BillingDepositCreated;
        try {
          created = await withTimeout(
            billingService.createDeposit(
              orgId,
              {
                client_operation_key: opKey,
                amount: wireAmount,
                currency,
                mode: options?.mode,
                payment_method_id: options?.paymentMethodId,
                save_payment_method: options?.savePaymentMethod,
                reviewed_quote_id: options?.reviewedQuoteId,
              },
              (scope) => {
                attributed = scope.attributed;
              },
            ),
          );
        } catch (err) {
          if (err instanceof BillingScopeError) {
            if (!definitivelyNotCreated(err)) {
              blockUnattributable(depositIdOf(err.body));
            }
          }
          throw err;
        }

        if (!attributed && !actingAs(orgId)) {
          blockUnattributable(created.deposit_id);
        }

        outstandingKeys.delete(key);
        const pending: PendingPurchase = {
          intent: key,
          opKey,
          depositId: created.deposit_id,
          amount: wireAmount,
          currency,
          startedAt: open?.startedAt || new Date().toISOString(),
        };
        persisted = writePending(orgId, pending) || persisted;
        const ids = rememberInStorage(orgId, created.deposit_id);
        if (owns()) {
          set({
            rememberedDepositIds: ids,
            pendingPurchase: pending,
            pendingPurchaseUnsaved: !persisted,
          });
        }
        return created;
      } catch (err) {
        if (
          definitivelyNotCreated(err) &&
          !(err instanceof UnverifiedPurchaseScope)
        ) {
          outstandingKeys.delete(key);
          writePending(orgId, null);
        }
        if (owns()) {
          set({
            depositError: err,
            pendingPurchase: currentPending(orgId),
            pendingPurchaseUnsaved: !persisted,
          });
        }
        throw err;
      }
    }
  },

  async loadDeposit(orgId, depositId, force = false) {
    if (!actingAs(orgId)) return;
    const gen = get().generation;
    const readKey = depositReadKey(orgId, gen, depositId);
    const { seq, promise } = readDeposit(orgId, gen, depositId, force);
    try {
      const deposit = await promise;
      if (!current(get(), orgId, gen) || !actingAs(orgId)) return;
      if (!claimApply(readKey, seq, deposit, get().deposits[deposit.deposit_id])) {
        return;
      }
      set((state) => ({
        ...state,
        deposits: { ...state.deposits, [deposit.deposit_id]: deposit },
        unreadableDepositIds: state.unreadableDepositIds.filter((id) => id !== depositId),
      }));
      await settleTerminal(orgId, deposit, set, () => get().orgId === orgId);
    } catch (err) {
      if (!current(get(), orgId, gen) || !actingAs(orgId)) return;
      if (!claimApply(readKey, seq)) return;
      const status = (err as { status?: number } | null)?.status;
      if (status === 404) {
        const ids = get().rememberedDepositIds.filter((id) => id !== depositId);
        writeRememberedIds(orgId, ids);
        set((state) => ({
          ...state,
          rememberedDepositIds: ids,
          depositOrder: state.depositOrder.filter((id) => id !== depositId),
          unreadableDepositIds: state.unreadableDepositIds.filter(
            (id) => id !== depositId,
          ),
        }));
        return;
      }
      set((state) => ({
        ...state,
        unreadableDepositIds: state.unreadableDepositIds.includes(depositId)
          ? state.unreadableDepositIds
          : [...state.unreadableDepositIds, depositId],
      }));
    }
  },

  async adoptDeposit(orgId, depositId) {
    if (!actingAs(orgId)) return null;
    const gen = get().generation;
    const readKey = depositReadKey(orgId, gen, depositId);
    const { seq, promise } = readDeposit(orgId, gen, depositId);
    let deposit: BillingDeposit;
    try {
      deposit = await promise;
    } catch {
      return null;
    }
    if (!current(get(), orgId, gen) || !actingAs(orgId)) return null;
    const held = get().deposits[deposit.deposit_id];
    if (!claimApply(readKey, seq, deposit, held)) return held ?? deposit;
    const ids = rememberInStorage(orgId, deposit.deposit_id);
    set((state) => ({
      ...state,
      rememberedDepositIds: ids,
      deposits: { ...state.deposits, [deposit.deposit_id]: deposit },
      unreadableDepositIds: state.unreadableDepositIds.filter(
        (id) => id !== deposit.deposit_id,
      ),
    }));
    await settleTerminal(orgId, deposit, set, () => get().orgId === orgId);
    return deposit;
  },

  loadDeposits(orgId, options) {
    if (!actingAs(orgId)) {
      if (get().orgId === orgId) set({ depositsLoading: false });
      return Promise.resolve();
    }
    const gen = get().generation;
    if (!current(get(), orgId, gen)) return Promise.resolve();
    const held = get();
    if (!options?.force && held.depositsListed && held.depositsListError == null) {
      return Promise.resolve();
    }

    const flightKey = `${orgId}|${gen}`;
    if (!options?.force && inFlightDepositList?.key === flightKey) {
      return inFlightDepositList.promise;
    }

    const run = runList();
    const entry = { key: flightKey, promise: run };
    inFlightDepositList = entry;
    return run.finally(() => {
      if (inFlightDepositList === entry) inFlightDepositList = null;
    });

    async function runList(): Promise<void> {
    const token = ++depositListToken;
    const seq = ++readSequence;
    set({ depositsLoading: true });
    try {
      const page = await withTimeout(
        billingService.listDeposits(orgId, { limit: DEPOSIT_PAGE_SIZE }),
      );
      if (!current(get(), orgId, gen) || token !== depositListToken) return;
      if (!actingAs(orgId)) {
        set({ depositsLoading: false });
        return;
      }
      depositPageToken++;
      applyDepositPage(orgId, gen, seq, page, false, set, get);
      await settleListedTerminals(orgId, page, set, get);
      return;
    } catch (err) {
      if (!current(get(), orgId, gen) || token !== depositListToken) return;
      if (!actingAs(orgId)) {
        set({ depositsLoading: false });
        return;
      }
      depositPageToken++;
      set({
        depositsListError: err,
        depositsListed: true,
        depositsCursor: null,
        depositsPagingError: null,
        depositsPaging: false,
        depositsLoading: false,
      });
    }
    await get().loadRememberedDeposits(orgId, options);
    }
  },

  async loadMoreDeposits(orgId) {
    if (!actingAs(orgId)) return;
    const gen = get().generation;
    const state = get();
    if (!current(state, orgId, gen)) return;
    const cursor = state.depositsCursor;
    if (!cursor || state.depositsPaging || state.depositsLoading) return;

    const seq = ++readSequence;
    const pageToken = ++depositPageToken;
    set({ depositsPaging: true, depositsPagingError: null });
    try {
      const page = await withTimeout(
        billingService.listDeposits(orgId, {
          limit: DEPOSIT_PAGE_SIZE,
          before: cursor.before,
          beforeId: cursor.before_id,
        }),
      );
      if (pageToken !== depositPageToken) return;
      if (!current(get(), orgId, gen)) return;
      if (!actingAs(orgId)) {
        set({ depositsPaging: false });
        return;
      }
      applyDepositPage(orgId, gen, seq, page, true, set, get);
      await settleListedTerminals(orgId, page, set, get);
    } catch (err) {
      if (pageToken !== depositPageToken) return;
      if (!current(get(), orgId, gen)) return;
      set({ depositsPaging: false, depositsPagingError: err });
    }
  },

  async loadRememberedDeposits(orgId, options) {
    if (!actingAs(orgId)) {
      if (get().orgId === orgId) set({ depositsLoading: false });
      return;
    }
    const gen = get().generation;
    if (!current(get(), orgId, gen)) return;
    const token = ++depositBatchToken;
    const ids = get().rememberedDepositIds;
    if (ids.length === 0) {
      set({ depositsLoading: false, depositsLoaded: true, unreadableDepositIds: [] });
      return;
    }

    set((state) => ({
      ...state,
      depositsLoading: true,
      unreadableDepositIds: state.unreadableDepositIds.filter((id) =>
        ids.includes(id),
      ),
    }));
    for (const id of ids) {
      if (!current(get(), orgId, gen) || token !== depositBatchToken) return;
      if (!actingAs(orgId)) {
        set({ depositsLoading: false });
        return;
      }
      await get().loadDeposit(orgId, id, options?.force);
    }
    if (!current(get(), orgId, gen) || token !== depositBatchToken) return;
    set({ depositsLoading: false, depositsLoaded: true });
  },

  rememberDeposit(orgId, depositId) {
    const ids = rememberInStorage(orgId, depositId);
    if (get().orgId === orgId) set({ rememberedDepositIds: ids });
  },

  async forgetPendingPurchase(orgId, opKey) {
    await withPurchaseLock(async () => {
      const stored = readPending(orgId);
      const mem = memoryPending.get(orgId);
      const target =
        stored?.opKey === opKey ? stored : mem?.opKey === opKey ? mem : null;
      if (!target) return;

      outstandingKeys.delete(target.intent);
      memoryTombstones.set(orgId, opKey);

      if (stored?.opKey === opKey) clearStoredPending(orgId);
      if (mem?.opKey === opKey) memoryPending.delete(orgId);

      if (get().orgId === orgId) {
        set({
          pendingPurchase: currentPending(orgId),
          pendingPurchaseUnsaved: false,
        });
      }
    });
  },

  async acknowledgeUnverifiedPurchase(depositId) {
    await withPurchaseLock(async () => {
      const stored = storedUnverified();
      const blocked = stored ?? memoryUnverified;
      if (!blocked || blocked.depositId !== depositId) {
        if (!stored && memoryUnverified?.depositId === depositId) {
          memoryUnverified = null;
        }
        return;
      }
      const sourceOrg = blocked.orgId ?? get().orgId;
      let recordCleared = true;
      if (sourceOrg !== null && sourceOrg !== undefined && blocked.opKey) {
        const stored = readPending(sourceOrg);
        const mem = memoryPending.get(sourceOrg);
        const target =
          stored?.opKey === blocked.opKey
            ? stored
            : mem?.opKey === blocked.opKey
              ? mem
              : null;
        if (target) {
          outstandingKeys.delete(target.intent);
          memoryTombstones.set(sourceOrg, blocked.opKey);
          if (stored?.opKey === blocked.opKey) clearStoredPending(sourceOrg);
          if (mem?.opKey === blocked.opKey) memoryPending.delete(sourceOrg);
          recordCleared = readPending(sourceOrg)?.opKey !== blocked.opKey;
        }
        if (get().orgId === sourceOrg) {
          set({
            pendingPurchase: currentPending(sourceOrg),
            pendingPurchaseUnsaved: false,
          });
        }
      }

      if (!recordCleared) return;
      writeUnverified(null);
      set({ unverifiedPurchase: null });
    });
  },

  reset() {
    outstandingKeys.clear();
    memoryPending.clear();
    memoryTombstones.clear();
    memoryUnverified = null;
    inFlight = null;
    inFlightCredits = null;
    depositReads.clear();
    depositBatchToken++;
    depositListToken++;
    depositPageToken++;
    inFlightDepositList = null;
    set((state) => ({
      orgId: null,
      generation: state.generation + 1,
      credits: null,
      creditsLoaded: false,
      creditsFresh: false,
      isLoading: false,
      lastCheckedAt: null,
      lastError: null,
      rememberedDepositIds: [],
      deposits: {},
      depositOrder: [],
      depositsCursor: null,
      depositsListError: null,
      depositsListed: false,
      depositsPaging: false,
      depositsPagingError: null,
      unreadableDepositIds: [],
      depositsLoading: false,
      depositsLoaded: false,
      isDepositing: false,
      depositError: null,
      pendingPurchase: null,
      pendingPurchaseUnsaved: false,
      unverifiedPurchase: readUnverified(),
    }));
  },
}));

type BillingSet = (
  patch: Partial<BillingState> | ((state: BillingState) => Partial<BillingState>),
) => void;
type BillingGet = () => BillingState;

function applyDepositPage(
  orgId: number,
  generation: number,
  seq: number,
  page: BillingDepositPage,
  append: boolean,
  apply: BillingSet,
  read: BillingGet,
): void {
  const rows = Array.isArray(page?.deposits) ? page.deposits : [];
  const deposits = { ...read().deposits };
  const listed: string[] = [];
  for (const row of rows) {
    const id = row?.deposit_id;
    if (typeof id !== "string" || id === "") continue;
    listed.push(id);
    if (claimApply(depositReadKey(orgId, generation, id), seq, row, deposits[id])) {
      deposits[id] = row;
    }
  }
  const seen = new Set(listed);
  const previous = append ? read().depositOrder : [];
  const held = new Set(previous);
  const order = append
    ? [...previous, ...listed.filter((id) => !held.has(id))]
    : listed;

  apply((state) => ({
    ...state,
    deposits,
    depositOrder: order,
    depositsCursor: page?.next ?? null,
    depositsListError: null,
    depositsPagingError: null,
    depositsListed: true,
    depositsLoaded: true,
    depositsLoading: false,
    depositsPaging: false,
    unreadableDepositIds: state.unreadableDepositIds.filter((id) => !seen.has(id)),
  }));
}

async function settleListedTerminals(
  orgId: number,
  page: BillingDepositPage,
  apply: BillingSet,
  read: BillingGet,
): Promise<void> {
  const pending = currentPending(orgId);
  if (!pending?.depositId) return;
  const row = (page?.deposits ?? []).find(
    (d) => d?.deposit_id === pending.depositId,
  );
  if (!row) return;
  await settleTerminal(orgId, row, apply, () => read().orgId === orgId);
}

async function settleTerminal(
  orgId: number,
  deposit: BillingDeposit,
  apply: (patch: Partial<BillingState>) => void,
  owns: () => boolean,
): Promise<void> {
  if (!TERMINAL_STATUSES.has(deposit.status)) return;
  await withPurchaseLock(async () => {
    const pending = currentPending(orgId);
    if (!pending || pending.depositId !== deposit.deposit_id) return;

    const stored = readPending(orgId);
    if (stored && stored.opKey === pending.opKey) clearStoredPending(orgId);
    if (memoryPending.get(orgId)?.opKey === pending.opKey) {
      memoryPending.delete(orgId);
    }
    outstandingKeys.delete(pending.intent);
    memoryTombstones.set(orgId, pending.opKey);
    if (owns()) apply({ pendingPurchase: currentPending(orgId) });
  });
}

function definitivelyNotCreated(err: unknown): boolean {
  const status = (err as { status?: number } | null)?.status;
  return (
    status === 400 ||
    status === 401 ||
    status === 403 ||
    status === 404 ||
    status === 422
  );
}

function depositIdOf(body: unknown): string {
  if (!body || typeof body !== "object") return "";
  const id = (body as { deposit_id?: unknown }).deposit_id;
  return typeof id === "string" ? id : "";
}

function current(
  state: BillingState,
  orgId: number,
  generation: number,
): boolean {
  return state.orgId === orgId && state.generation === generation;
}
