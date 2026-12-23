import { beforeEach, describe, expect, it, vi } from "vitest";

const getCredits = vi.fn();
const createDeposit = vi.fn();
const getDeposit = vi.fn();
const listDeposits = vi.fn();
const newClientOperationKey = vi.fn();
let attributed = false;
vi.mock("@/services/billing-service", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/services/billing-service")>()),
  billingService: {
    getCredits: (_orgId: number) => getCredits(),
    createDeposit: (
      _orgId: number,
      payload: unknown,
      onScope?: (scope: { attributed: boolean }) => void,
    ) => {
      onScope?.({ attributed });
      return createDeposit(payload);
    },
    getDeposit: (_orgId: number, id: string) => getDeposit(id),
    listDeposits: (_orgId: number, page?: unknown) => listDeposits(page),
  },
  newClientOperationKey: () => newClientOperationKey(),
}));

import { useOrganizationStore } from "./organization-store";
import {
  BillingScopeMismatchError,
  BillingScopeUnreadableError,
} from "@/services/billing-service";
import {
  PurchaseAlreadyOpen,
  PurchaseProtectionUnavailable,
  UnverifiedPurchaseScope,
  useBillingStore,
} from "./billing-store";

const ORG_A = 1;
const ORG_B = 2;

const store = new Map<string, string>();

function credits(over: Partial<BillingCredits> = {}): BillingCredits {
  return {
    ledger_balance: "100",
    available: "90",
    reserved: "10",
    outstanding_debt: "0",
    purchased_principal: "150",
    lifetime_settled_spend: "50",
    version: 7,
    as_of: "2026-08-29T10:00:00Z",
    ...over,
  };
}

let keySeq = 0;

function abandonCurrent(orgId: number) {
  const shown = useBillingStore.getState().pendingPurchase;
  let opKey = shown?.opKey;
  if (!opKey) {
    const raw = store.get(`tokevo-billing-pending:${orgId}`);
    if (raw) opKey = (JSON.parse(raw) as { opKey?: string }).opKey;
  }
  return useBillingStore.getState().forgetPendingPurchase(orgId, opKey ?? "");
}

async function flush() {
  for (let i = 0; i < 25; i++) await Promise.resolve();
}

function actAs(orgId: number | null, isSwitching = false) {
  useOrganizationStore.setState({ activeOrganizationId: orgId, isSwitching });
}

beforeEach(() => {
  getCredits.mockReset();
  createDeposit.mockReset();
  getDeposit.mockReset();
  listDeposits.mockReset();
  attributed = false;
  keySeq = 0;
  newClientOperationKey.mockReset().mockImplementation(() => `op-${++keySeq}`);
  store.clear();
  vi.stubGlobal("window", {
    localStorage: {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    },
  });
  useBillingStore.getState().reset();
  actAs(ORG_A);
});

describe("fetchCredits", () => {
  it("caches within the TTL and refetches on force", async () => {
    getCredits.mockResolvedValue(credits());

    await useBillingStore.getState().fetchCredits(ORG_A);
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(getCredits).toHaveBeenCalledTimes(1);

    await useBillingStore.getState().fetchCredits(ORG_A, true);
    expect(getCredits).toHaveBeenCalledTimes(2);
  });

  it("keeps the error WHOLE rather than flattening it to a message", async () => {
    const refusal = Object.assign(new Error("no credit"), {
      status: 402,
      code: "insufficient_credit",
      billing: { code: "insufficient_credit", retryable: false, top_up_url: "/x" },
    });
    getCredits.mockRejectedValue(refusal);

    await useBillingStore.getState().fetchCredits(ORG_A);
    const state = useBillingStore.getState();
    expect(state.lastError).toBe(refusal);
    expect(state.creditsLoaded).toBe(true);
  });

  it("SAYS whether the balance it leaves behind is fresh", async () => {
    getCredits.mockResolvedValueOnce(credits());
    expect(await useBillingStore.getState().fetchCredits(ORG_A)).toBe(true);

    getCredits.mockRejectedValueOnce(new Error("gateway down"));
    expect(await useBillingStore.getState().fetchCredits(ORG_A, true)).toBe(false);

    getCredits.mockRejectedValueOnce(
      Object.assign(new Error("frozen"), { status: 403 }),
    );
    expect(await useBillingStore.getState().fetchCredits(ORG_A, true)).toBe(false);
  });

  it("keeps the balance STALE while the retry is in flight", async () => {
    getCredits.mockResolvedValueOnce(credits());
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(useBillingStore.getState().creditsFresh).toBe(true);

    getCredits.mockRejectedValueOnce(new Error("gateway down"));
    await useBillingStore.getState().fetchCredits(ORG_A, true);
    expect(useBillingStore.getState().creditsFresh).toBe(false);

    let resolve: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValueOnce(new Promise<BillingCredits>((r) => (resolve = r)));
    const retry = useBillingStore.getState().fetchCredits(ORG_A, true);
    expect(useBillingStore.getState().lastError).toBeNull();
    expect(useBillingStore.getState().creditsFresh).toBe(false);

    resolve(credits({ available: "7" }));
    await retry;
    expect(useBillingStore.getState().creditsFresh).toBe(true);
  });

  it("keeps the last known balance when a refresh fails", async () => {
    getCredits.mockResolvedValueOnce(credits({ available: "90" }));
    await useBillingStore.getState().fetchCredits(ORG_A);

    getCredits.mockRejectedValueOnce(new Error("gateway down"));
    await useBillingStore.getState().fetchCredits(ORG_A, true);

    expect(useBillingStore.getState().credits?.available).toBe("90");
    expect(useBillingStore.getState().lastError).toBeTruthy();
  });

  it("does not DROP a forced read that arrives while one is in flight", async () => {
    let resolveFirst: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValueOnce(
      new Promise<BillingCredits>((r) => (resolveFirst = r)),
    );
    const first = useBillingStore.getState().fetchCredits(ORG_A);

    getCredits.mockResolvedValueOnce(credits({ available: "500" }));
    const forced = useBillingStore.getState().fetchCredits(ORG_A, true);

    resolveFirst(credits({ available: "0" }));
    await first;
    await forced;

    expect(getCredits).toHaveBeenCalledTimes(2);
    expect(useBillingStore.getState().credits?.available).toBe("500");
  });

  it("CHAINS the forced read rather than racing it", async () => {
    let firstStarted = false;
    let secondStartedWhileFirstRan = false;
    let resolveFirst: (v: BillingCredits) => void = () => {};
    getCredits.mockImplementationOnce(() => {
      firstStarted = true;
      return new Promise<BillingCredits>((r) => (resolveFirst = r));
    });
    getCredits.mockImplementationOnce(() => {
      if (firstStarted) secondStartedWhileFirstRan = true;
      return Promise.resolve(credits({ available: "500" }));
    });

    const first = useBillingStore.getState().fetchCredits(ORG_A);
    const forced = useBillingStore.getState().fetchCredits(ORG_A, true);
    expect(secondStartedWhileFirstRan).toBe(false);

    resolveFirst(credits({ available: "0" }));
    await first;
    await forced;
    expect(useBillingStore.getState().credits?.available).toBe("500");
  });

  it("does not stack concurrent reads", async () => {
    let resolve: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValue(new Promise<BillingCredits>((r) => (resolve = r)));

    const first = useBillingStore.getState().fetchCredits(ORG_A);
    await useBillingStore.getState().fetchCredits(ORG_A);
    resolve(credits());
    await first;

    expect(getCredits).toHaveBeenCalledTimes(1);
  });
});

describe("organization scoping", () => {
  it("drops everything when the active organization changes", async () => {
    getCredits.mockResolvedValueOnce(credits({ available: "90" }));
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(useBillingStore.getState().credits?.available).toBe("90");

    getCredits.mockResolvedValueOnce(credits({ available: "5" }));
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    expect(getCredits).toHaveBeenCalledTimes(2);
    expect(useBillingStore.getState().orgId).toBe(ORG_B);
    expect(useBillingStore.getState().credits?.available).toBe("5");
  });

  it("drops a read that lands after the organization changed", async () => {
    let resolveA: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValueOnce(
      new Promise<BillingCredits>((r) => (resolveA = r)),
    );
    const pendingA = useBillingStore.getState().fetchCredits(ORG_A);

    getCredits.mockResolvedValueOnce(credits({ available: "5" }));
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    resolveA(credits({ available: "999" }));
    await pendingA;

    expect(useBillingStore.getState().orgId).toBe(ORG_B);
    expect(useBillingStore.getState().credits?.available).toBe("5");
  });

  it("drops a FAILED read that lands after the organization changed", async () => {
    let rejectA: (e: unknown) => void = () => {};
    getCredits.mockReturnValueOnce(
      new Promise<BillingCredits>((_, rej) => (rejectA = rej)),
    );
    const pendingA = useBillingStore.getState().fetchCredits(ORG_A);

    getCredits.mockResolvedValueOnce(credits());
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    rejectA(new Error("org A refusal"));
    await pendingA;

    expect(useBillingStore.getState().lastError).toBeNull();
  });

  it("does not let an OLDER read of the same org overwrite a newer one", async () => {
    let resolveFirstA: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValueOnce(
      new Promise<BillingCredits>((r) => (resolveFirstA = r)),
    );
    const firstA = useBillingStore.getState().fetchCredits(ORG_A);

    getCredits.mockResolvedValueOnce(credits({ available: "0" }));
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    getCredits.mockResolvedValueOnce(credits({ available: "42" }));
    actAs(ORG_A);
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(useBillingStore.getState().credits?.available).toBe("42");

    resolveFirstA(credits({ available: "999" }));
    await firstA;

    expect(useBillingStore.getState().credits?.available).toBe("42");
  });

  it("keeps each organization's remembered purchases apart", () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_a");
    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_a"]));

    actAs(ORG_B);
    useBillingStore.setState({ orgId: ORG_B, rememberedDepositIds: [] });
    useBillingStore.getState().rememberDeposit(ORG_B, "dep_b");

    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_a"]));
    expect(store.get("tokevo-billing-deposits:2")).toBe(JSON.stringify(["dep_b"]));
  });

  it("does not let one organization's 404 delete another's record", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_a");

    actAs(ORG_B);
    useBillingStore.setState({ orgId: ORG_B, rememberedDepositIds: ["dep_a"] });
    getDeposit.mockRejectedValue(Object.assign(new Error("nope"), { status: 404 }));
    await useBillingStore.getState().loadDeposit(ORG_B, "dep_a");

    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_a"]));
  });
});

describe("startDeposit", () => {
  it("REUSES the key when a retry follows a failure", async () => {
    createDeposit.mockRejectedValueOnce(new Error("network"));
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toThrow();

    createDeposit.mockResolvedValueOnce({
      deposit_id: "dep_1",
      checkout_url: "https://checkout",
      replayed: true,
    });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    expect(createDeposit.mock.calls[0][0]).toMatchObject({ client_operation_key: "op-1" });
    expect(createDeposit.mock.calls[1][0]).toMatchObject({ client_operation_key: "op-1" });
    expect(newClientOperationKey).toHaveBeenCalledTimes(1);
  });

  it("REPLAYS an open session rather than starting a second payable one", async () => {
    createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    useBillingStore.getState().reset();
    actAs(ORG_A);
    getCredits.mockResolvedValue(credits());
    await useBillingStore.getState().fetchCredits(ORG_A);

    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[0]).toBe(keys[1]);
  });

  it("starts a NEW purchase once the open one is terminal", async () => {
    createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
    useBillingStore.setState({ orgId: ORG_A });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_1");

    getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
    await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[1]).not.toBe(keys[0]);
  });

  it("keeps the session open on a status that is NOT terminal", async () => {
    for (const status of ["pending", "paid_pending_credit"]) {
      useBillingStore.getState().reset();
      actAs(ORG_A);
      useBillingStore.setState({ orgId: ORG_A });
      createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
      await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

      getDeposit.mockResolvedValue({ deposit_id: "dep_1", status });
      await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
      expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_1");
    }
  });

  it("only an EXPLICIT act starts a separate purchase", async () => {
    createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
    useBillingStore.setState({ orgId: ORG_A });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    abandonCurrent(ORG_A);
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[1]).not.toBe(keys[0]);
  });

  it("mints a new key for a genuinely new intent", async () => {
    createDeposit.mockRejectedValue(new Error("network"));
    await expect(useBillingStore.getState().startDeposit(ORG_A, "25", "USD")).rejects.toThrow();
    abandonCurrent(ORG_A);
    await expect(useBillingStore.getState().startDeposit(ORG_A, "50", "USD")).rejects.toThrow();
    abandonCurrent(ORG_A);
    actAs(ORG_B);
    await expect(useBillingStore.getState().startDeposit(ORG_B, "50", "USD")).rejects.toThrow();
    actAs(ORG_A);

    const keys = createDeposit.mock.calls.map((c) => (c[0] as { client_operation_key: string }).client_operation_key);
    expect(new Set(keys).size).toBe(3);
  });

  it("treats equivalent spellings of an amount as ONE intent", async () => {
    createDeposit.mockRejectedValueOnce(new Error("network"));
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toThrow();

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, " 25.00 ", "usd");

    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[0]).toBe(keys[1]);
    expect(newClientOperationKey).toHaveBeenCalledTimes(1);
  });

  it("REFUSES a different amount while an attempt is unresolved", async () => {
    createDeposit.mockRejectedValue(new Error("network"));
    await expect(useBillingStore.getState().startDeposit(ORG_A, "25", "USD")).rejects.toThrow();
    expect(createDeposit).toHaveBeenCalledTimes(1);

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "50", "USD"),
    ).rejects.toBeInstanceOf(PurchaseAlreadyOpen);
    expect(createDeposit).toHaveBeenCalledTimes(1);

    await expect(useBillingStore.getState().startDeposit(ORG_A, "25", "USD")).rejects.toThrow();
    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[1]).toBe(keys[0]);
  });

  it("recovers the key of an UNCERTAIN attempt across a reload", async () => {
    createDeposit.mockRejectedValueOnce(new Error("network"));
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toThrow();

    useBillingStore.getState().reset();
    actAs(ORG_A);

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[1]).toBe(keys[0]);
  });

  it("tells the caller when the open purchase could NOT be written down", async () => {
    vi.stubGlobal("window", {
      localStorage: {
        getItem: () => null,
        setItem: () => {
          throw new Error("quota exceeded");
        },
        removeItem: () => {},
      },
    });
    useBillingStore.setState({ orgId: ORG_A });
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(PurchaseProtectionUnavailable);
    expect(createDeposit).not.toHaveBeenCalled();
    expect(useBillingStore.getState().pendingPurchaseUnsaved).toBe(true);
  });

  it("refuses to join a DIFFERENT intent onto the request in flight", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));

    const a = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    const other = useBillingStore.getState().startDeposit(ORG_A, "50", "USD");

    await expect(other).rejects.toThrow(/already being started/);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });
    await a;
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("gives up on a purchase POST that never settles, KEEPING the key", async () => {
    vi.useFakeTimers();
    try {
      createDeposit.mockReturnValueOnce(new Promise(() => {}));
      const hung = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
      const assertion = expect(hung).rejects.toThrow(/did not respond in time/);
      await vi.advanceTimersByTimeAsync(21_000);
      await assertion;
    } finally {
      vi.useRealTimers();
    }

    expect(useBillingStore.getState().isDepositing).toBe(false);

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    const keys = createDeposit.mock.calls.map(
      (c) => (c[0] as { client_operation_key: string }).client_operation_key,
    );
    expect(keys[1]).toBe(keys[0]);
  });

  it("BLOCKS a purchase whose organization could not be established, across a reload", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const attempt = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });
    await expect(attempt).rejects.toBeInstanceOf(UnverifiedPurchaseScope);

    useBillingStore.getState().reset();
    actAs(ORG_B);
    createDeposit.mockClear();

    await expect(
      useBillingStore.getState().startDeposit(ORG_B, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(createDeposit).not.toHaveBeenCalled();

    actAs(ORG_A);
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(createDeposit).not.toHaveBeenCalled();

    await abandonCurrent(ORG_A);
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);

    await useBillingStore.getState().acknowledgeUnverifiedPurchase("wrong_id");
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);

    await useBillingStore.getState().acknowledgeUnverifiedPurchase("dep_1");
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_2", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("prefers the record in MEMORY when storage holds an older one", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_1");

    vi.stubGlobal("window", {
      localStorage: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: () => {
          throw new Error("quota exceeded");
        },
        removeItem: (k: string) => void store.delete(k),
      },
    });

    abandonCurrent(ORG_A);
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "50", "USD"),
    ).rejects.toBeInstanceOf(PurchaseProtectionUnavailable);
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("does not let a TOMBSTONE hide a session another tab wrote", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    await abandonCurrent(ORG_A);
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    store.set(
      "tokevo-billing-pending:1",
      JSON.stringify({
        intent: "1|50|USD",
        opKey: "op-from-other-tab",
        depositId: "dep_other",
        amount: "50",
        currency: "USD",
        startedAt: "2026-08-29T10:00:00Z",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(PurchaseAlreadyOpen);
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("serialises the purchase transition through the browser's lock", async () => {
    const held: string[] = [];
    let releaseFirst: () => void = () => {};
    vi.stubGlobal("navigator", {
      locks: {
        request: async (name: string, fn: () => Promise<unknown>) => {
          held.push(name);
          return fn();
        },
      },
    });
    try {
      createDeposit.mockImplementation(
        () =>
          new Promise((r) => {
            releaseFirst = () =>
              r({ deposit_id: "dep_1", checkout_url: "https://c" });
          }),
      );
      useBillingStore.setState({ orgId: ORG_A });
      const first = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
      releaseFirst();
      await first;
      expect(held).toEqual(["tokevo-billing-purchase"]);

      await abandonCurrent(ORG_A);
      expect(held).toEqual([
        "tokevo-billing-purchase",
        "tokevo-billing-purchase",
      ]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("prefers ANOTHER TAB'S record over this tab's stale memory", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    store.set(
      "tokevo-billing-pending:1",
      JSON.stringify({
        intent: "1|50|USD",
        opKey: "op-from-other-tab",
        depositId: "dep_other",
        amount: "50",
        currency: "USD",
        startedAt: "2026-08-29T10:00:00Z",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(PurchaseAlreadyOpen);
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("does not let a STALE block id delete a newer one", async () => {
    store.set("tokevo-billing-unverified", JSON.stringify({ depositId: "dep_2" }));
    await useBillingStore.getState().acknowledgeUnverifiedPurchase("dep_1");
    expect(store.get("tokevo-billing-unverified")).toBe(
      JSON.stringify({ depositId: "dep_2" }),
    );

    useBillingStore.setState({ orgId: ORG_A });
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);

    await useBillingStore.getState().acknowledgeUnverifiedPurchase("dep_2");
    expect(store.get("tokevo-billing-unverified")).toBeUndefined();
  });

  it("does not let a terminal read ERASE another tab's newer session", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    const otherTab = JSON.stringify({
      intent: "1|50|USD",
      opKey: "op-from-other-tab",
      depositId: "dep_other",
      amount: "50",
      currency: "USD",
      startedAt: "2026-08-29T10:00:00Z",
    });
    store.set("tokevo-billing-pending:1", otherTab);

    getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
    await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");

    expect(store.get("tokevo-billing-pending:1")).toBe(otherTab);
  });

  it("abandons only the record the customer was SHOWN", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_mine", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    store.set(
      "tokevo-billing-pending:1",
      JSON.stringify({
        intent: "1|50|USD",
        opKey: "op-from-other-tab",
        depositId: "dep_other",
        amount: "50",
        currency: "USD",
        startedAt: "2026-08-29T10:00:00Z",
      }),
    );
    expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_mine");

    await abandonCurrent(ORG_A);
    expect(store.get("tokevo-billing-pending:1")).toContain("op-from-other-tab");
    expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_other");
  });

  it("settles the session UNDER THE LOCK, keyed to the record it closes", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    const otherTab = JSON.stringify({
      intent: "1|50|USD",
      opKey: "op-from-other-tab",
      depositId: "dep_other",
      amount: "50",
      currency: "USD",
      startedAt: "2026-08-29T10:00:00Z",
    });
    store.set("tokevo-billing-pending:1", otherTab);

    getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
    await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    await flush();

    expect(store.get("tokevo-billing-pending:1")).toBe(otherTab);
  });

  it("takes the LOCK before settling, so an interleaved write is seen", async () => {
    const taken: string[] = [];
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    vi.stubGlobal("navigator", {
      locks: {
        request: async (name: string, fn: () => Promise<unknown>) => {
          taken.push(name);
          await gate;
          return fn();
        },
      },
    });
    try {
      getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
      const settling = useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
      await flush();
      expect(taken).toEqual(["tokevo-billing-purchase"]);

      const otherTab = JSON.stringify({
        intent: "1|50|USD",
        opKey: "op-from-other-tab",
        depositId: "dep_other",
        amount: "50",
        currency: "USD",
        startedAt: "2026-08-29T10:00:00Z",
      });
      store.set("tokevo-billing-pending:1", otherTab);

      release();
      await settling;
      await flush();
      expect(store.get("tokevo-billing-pending:1")).toBe(otherTab);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("KEEPS the block when its record could not be removed", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });
    const attempt = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });
    await expect(attempt).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    actAs(ORG_A);

    vi.stubGlobal("window", {
      localStorage: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => void store.set(k, v),
        removeItem: () => {
          throw new Error("read only");
        },
      },
    });

    await useBillingStore.getState().acknowledgeUnverifiedPurchase("dep_1");
    expect(store.get("tokevo-billing-unverified")).toBeTruthy();
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
  });

  it("rechecks the acting organization INSIDE the lock", async () => {
    let release: () => void = () => {};
    const gate = new Promise<void>((r) => (release = r));
    vi.stubGlobal("navigator", {
      locks: {
        request: async (_name: string, fn: () => Promise<unknown>) => {
          await gate;
          return fn();
        },
      },
    });
    try {
      useBillingStore.setState({ orgId: ORG_A });
      const pending = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
      actAs(ORG_A, true);
      release();
      await expect(pending).rejects.toThrow(/active organization changed/);
      expect(createDeposit).not.toHaveBeenCalled();
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("releases the block from ANY organization, clearing its own record", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });
    const attempt = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });
    await expect(attempt).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(store.get("tokevo-billing-pending:1")).toBeTruthy();

    useBillingStore.getState().reset();
    actAs(ORG_B);
    useBillingStore.setState({ orgId: ORG_B });
    expect(useBillingStore.getState().unverifiedPurchase?.depositId).toBe("dep_1");

    await useBillingStore.getState().acknowledgeUnverifiedPurchase("dep_1");
    expect(store.get("tokevo-billing-unverified")).toBeUndefined();
    expect(store.get("tokevo-billing-pending:1")).toBeUndefined();

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_2", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_B, "25", "USD");
  });

  it("does NOT hold a key the backend DEFINITIVELY refused", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      Object.assign(new Error("amount below the minimum"), { status: 422 }),
    );
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "5", "USD"),
    ).rejects.toThrow();
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(createDeposit).toHaveBeenCalledTimes(2);
  });

  it("KEEPS the key when the failure proves nothing", async () => {
    for (const status of [500, 502, 503, 429, 409, undefined]) {
      useBillingStore.getState().reset();
      actAs(ORG_A);
      useBillingStore.setState({ orgId: ORG_A });
      createDeposit.mockRejectedValueOnce(
        Object.assign(new Error("no answer"), status ? { status } : {}),
      );
      await expect(
        useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
      ).rejects.toThrow();
      expect(useBillingStore.getState().pendingPurchase?.intent).toBeTruthy();
      expect(useBillingStore.getState().pendingPurchase?.depositId).toBeUndefined();
    }
  });

  it("does NOT issue a purchase while the tenant is being switched", async () => {
    actAs(ORG_A, true);
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toThrow(/active organization changed/);
    expect(createDeposit).not.toHaveBeenCalled();
  });

  it("does not read a balance for an organization the gateway has left", async () => {
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(getCredits).not.toHaveBeenCalled();
  });

  it("does not strand the screen on a spinner when a switch is abandoned", async () => {
    let resolve: (v: BillingCredits) => void = () => {};
    getCredits.mockReturnValue(new Promise<BillingCredits>((r) => (resolve = r)));

    const pending = useBillingStore.getState().fetchCredits(ORG_A);
    expect(useBillingStore.getState().isLoading).toBe(true);

    actAs(ORG_A, true);
    resolve(credits());
    expect(await pending).toBe(false);
    expect(useBillingStore.getState().isLoading).toBe(false);

    actAs(ORG_A, false);
    getCredits.mockResolvedValueOnce(credits({ available: "7" }));
    expect(await useBillingStore.getState().fetchCredits(ORG_A, true)).toBe(true);
    expect(useBillingStore.getState().credits?.available).toBe("7");
  });

  it("records the purchase under ITS OWN organization when the tab moved on", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const pending = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    useBillingStore.setState({ orgId: ORG_B, rememberedDepositIds: [] });
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });
    await pending;

    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_1"]));
    expect(store.get("tokevo-billing-deposits:2")).toBeUndefined();
    expect(useBillingStore.getState().rememberedDepositIds).toEqual([]);
  });

  it("refuses to guess the owner when a SWITCH overtook the purchase", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const pending = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });

    await expect(pending).rejects.toThrow(/dep_1/);
    await expect(pending).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(store.get("tokevo-billing-deposits:1")).toBeUndefined();
    expect(store.get("tokevo-billing-deposits:2")).toBeUndefined();
    expect(useBillingStore.getState().isDepositing).toBe(false);
  });

  it("single-flights concurrent submissions onto one request", async () => {
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));

    const a = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    const b = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });

    expect(await a).toBe(await b);
    expect(createDeposit).toHaveBeenCalledTimes(1);
  });

  it("remembers the purchase so it can be read back on return", async () => {
    createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
    useBillingStore.setState({ orgId: ORG_A });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");

    expect(useBillingStore.getState().rememberedDepositIds).toEqual(["dep_1"]);
    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_1"]));
  });

  it("does NOT record a deposit row before the customer has paid", async () => {
    createDeposit.mockResolvedValue({ deposit_id: "dep_1", checkout_url: "https://c" });
    useBillingStore.setState({ orgId: ORG_A });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(useBillingStore.getState().deposits).toEqual({});
  });

  it("keeps the refusal and rethrows so the caller does not redirect", async () => {
    const refusal = Object.assign(new Error("frozen"), {
      status: 403,
      code: "billing_frozen",
    });
    createDeposit.mockRejectedValue(refusal);
    useBillingStore.setState({ orgId: ORG_A });

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBe(refusal);
    expect(useBillingStore.getState().depositError).toBe(refusal);
    expect(useBillingStore.getState().isDepositing).toBe(false);
  });
});

describe("the gateway's tenant assertion", () => {
  it("does NOT raise UnverifiedPurchaseScope when the answer names this org", async () => {
    attributed = true;
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const attempt = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });

    await expect(attempt).resolves.toMatchObject({ deposit_id: "dep_1" });
    expect(useBillingStore.getState().unverifiedPurchase).toBeNull();
    expect(store.get("tokevo-billing-unverified")).toBeUndefined();
    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_1"]));
  });

  it("still blocks when the gateway said NOTHING about the tenant", async () => {
    attributed = false;
    let resolve: (v: unknown) => void = () => {};
    createDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const attempt = useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    actAs(ORG_A, true);
    resolve({ deposit_id: "dep_1", checkout_url: "https://c" });

    await expect(attempt).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(store.get("tokevo-billing-unverified")).toBeTruthy();
  });

  it("blocks the browser when the gateway names ANOTHER organization", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeMismatchError(ORG_A, ORG_B, 201, true, {
        deposit_id: "dep_stray",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(useBillingStore.getState().unverifiedPurchase?.depositId).toBe(
      "dep_stray",
    );
    expect(store.get("tokevo-billing-deposits:1")).toBeUndefined();
  });

  it("BLOCKS an indeterminate mismatch even with no id to name", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeMismatchError(ORG_A, ORG_B, 201, false, null),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(useBillingStore.getState().unverifiedPurchase?.depositId).toBe("");
    createDeposit.mockClear();
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(createDeposit).not.toHaveBeenCalled();
  });

  it("blocks on a 5xx mismatch too — nothing about it is settled", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeMismatchError(ORG_A, ORG_B, 503, true, {}),
    );
    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(useBillingStore.getState().unverifiedPurchase).not.toBeNull();
  });

  it("does NOT block when the status proves nothing was created", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeMismatchError(ORG_A, ORG_B, 422, true, {
        error: "amount_out_of_range",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(BillingScopeMismatchError);
    expect(useBillingStore.getState().unverifiedPurchase).toBeNull();
    expect(useBillingStore.getState().pendingPurchase).toBeNull();

    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_2", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "50", "USD");
    expect(createDeposit).toHaveBeenCalledTimes(2);
  });

  it("does not block a definitive refusal even when its body NAMES a deposit", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeMismatchError(ORG_A, ORG_B, 422, true, {
        deposit_id: "dep_referenced",
        error: "duplicate_operation_key",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(BillingScopeMismatchError);
    expect(useBillingStore.getState().unverifiedPurchase).toBeNull();
  });

  it("treats an UNREADABLE assertion exactly like a mismatch", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockRejectedValueOnce(
      new BillingScopeUnreadableError(ORG_A, "org_00ff", 201, true, {
        deposit_id: "dep_stray",
      }),
    );

    await expect(
      useBillingStore.getState().startDeposit(ORG_A, "25", "USD"),
    ).rejects.toBeInstanceOf(UnverifiedPurchaseScope);
    expect(useBillingStore.getState().unverifiedPurchase?.depositId).toBe(
      "dep_stray",
    );
  });
});

function depositRow(over: Partial<BillingDeposit> = {}): BillingDeposit {
  return {
    deposit_id: "dep_1",
    status: "credited",
    created_at: "2026-08-29T10:00:00Z",
    ...over,
  } as BillingDeposit;
}

describe("loadDeposits", () => {
  it("takes the ACCOUNT'S list as the history, not this browser's record", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_local");
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" }), depositRow({ deposit_id: "dep_8" })],
      page_size: 25,
    });

    await useBillingStore.getState().loadDeposits(ORG_A);

    const state = useBillingStore.getState();
    expect(state.depositOrder).toEqual(["dep_9", "dep_8"]);
    expect(state.depositsListError).toBeNull();
    expect(state.depositsLoaded).toBe(true);
    expect(getDeposit).not.toHaveBeenCalled();
  });

  it("keeps the SERVICE'S order, newest first, and does not re-sort it", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: ["dep_c", "dep_a", "dep_b"].map((id) => depositRow({ deposit_id: id })),
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(useBillingStore.getState().depositOrder).toEqual([
      "dep_c",
      "dep_a",
      "dep_b",
    ]);
  });

  it("does not re-list on every call, but a FORCED read does", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValue({ deposits: [], page_size: 25 });

    await useBillingStore.getState().loadDeposits(ORG_A);
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(listDeposits).toHaveBeenCalledTimes(1);

    await useBillingStore.getState().loadDeposits(ORG_A, { force: true });
    expect(listDeposits).toHaveBeenCalledTimes(2);
  });

  it("JOINS an ordinary call onto the list read in flight", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    let resolve: (v: unknown) => void = () => {};
    listDeposits.mockReturnValue(new Promise((r) => (resolve = r)));

    const first = useBillingStore.getState().loadDeposits(ORG_A);
    const second = useBillingStore.getState().loadDeposits(ORG_A);
    expect(listDeposits).toHaveBeenCalledTimes(1);

    resolve({ deposits: [depositRow({ deposit_id: "dep_1" })], page_size: 25 });
    await first;
    await second;
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_1"]);
  });

  it("lets a FORCED list read bypass one that hung", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockReturnValueOnce(new Promise(() => {}));
    void useBillingStore.getState().loadDeposits(ORG_A);
    expect(listDeposits).toHaveBeenCalledTimes(1);

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_1" })],
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A, { force: true });
    expect(listDeposits).toHaveBeenCalledTimes(2);
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_1"]);
  });

  it("retries a FAILED list without needing force", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockRejectedValueOnce(
      Object.assign(new Error("down"), { status: 503 }),
    );
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(useBillingStore.getState().depositsListError).toBeTruthy();

    listDeposits.mockResolvedValueOnce({ deposits: [], page_size: 25 });
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(listDeposits).toHaveBeenCalledTimes(2);
    expect(useBillingStore.getState().depositsListError).toBeNull();
  });

  it("falls back to the local record when the list CANNOT be read", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_local");
    listDeposits.mockRejectedValueOnce(
      Object.assign(new Error("down"), { status: 503 }),
    );
    getDeposit.mockResolvedValue({ deposit_id: "dep_local", status: "credited" });

    await useBillingStore.getState().loadDeposits(ORG_A);

    const state = useBillingStore.getState();
    expect(state.depositsListError).toBeTruthy();
    expect(state.depositOrder).toEqual([]);
    expect(state.deposits["dep_local"]?.status).toBe("credited");
    expect(getDeposit).toHaveBeenCalledWith("dep_local");
  });

  it("keeps the list error WHOLE so the screen can name the refusal", async () => {
    const refusal = Object.assign(new Error("frozen"), {
      status: 403,
      code: "billing_frozen",
      billing: { code: "billing_frozen", retryable: false },
    });
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockRejectedValueOnce(refusal);
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(useBillingStore.getState().depositsListError).toBe(refusal);
  });

  it("does not let an older list answer overwrite a NEWER single read", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    let resolveList: (v: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(new Promise((r) => (resolveList = r)));
    const listing = useBillingStore.getState().loadDeposits(ORG_A);

    getDeposit.mockResolvedValueOnce({
      deposit_id: "dep_1",
      status: "charged_back",
      updated_at: "2026-08-29T11:00:00Z",
    });
    await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");

    resolveList({
      deposits: [
        depositRow({
          deposit_id: "dep_1",
          status: "pending",
          updated_at: "2026-08-29T10:00:00Z",
        }),
      ],
      page_size: 25,
    });
    await listing;

    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_1"]);
  });

  it("clears the unreadable mark for ids the list answered for", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    getDeposit.mockRejectedValueOnce(Object.assign(new Error("down"), { status: 503 }));
    await useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual(["dep_1"]);

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_1" })],
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual([]);
  });

  it("closes an open session that the account's list shows as terminal", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    createDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", checkout_url: "https://c" });
    await useBillingStore.getState().startDeposit(ORG_A, "25", "USD");
    expect(useBillingStore.getState().pendingPurchase?.depositId).toBe("dep_1");

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_1", status: "credited" })],
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A);
    await flush();
    expect(useBillingStore.getState().pendingPurchase).toBeNull();
  });

  it("does not read a list for an organization the gateway has left", async () => {
    actAs(ORG_B);
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(listDeposits).not.toHaveBeenCalled();
  });

  it("drops a page that lands after the organization changed", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    let resolve: (v: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(new Promise((r) => (resolve = r)));
    const pending = useBillingStore.getState().loadDeposits(ORG_A);

    getCredits.mockResolvedValueOnce(credits());
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    resolve({ deposits: [depositRow({ deposit_id: "dep_a" })], page_size: 25 });
    await pending;

    expect(useBillingStore.getState().depositOrder).toEqual([]);
    expect(useBillingStore.getState().deposits).toEqual({});
  });
});

describe("loadMoreDeposits", () => {
  it("appends the next keyset page and carries the cursor forward", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);
    expect(useBillingStore.getState().depositsCursor).toEqual({
      before: "2026-08-29T10:00:00Z",
      before_id: "dep_9",
    });

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_8" })],
      page_size: 1,
    });
    await useBillingStore.getState().loadMoreDeposits(ORG_A);

    expect(listDeposits.mock.calls[1][0]).toMatchObject({
      before: "2026-08-29T10:00:00Z",
      beforeId: "dep_9",
    });
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_9", "dep_8"]);
    expect(useBillingStore.getState().depositsCursor).toBeNull();
  });

  it("asks for nothing when there is no cursor", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({ deposits: [], page_size: 25 });
    await useBillingStore.getState().loadDeposits(ORG_A);

    await useBillingStore.getState().loadMoreDeposits(ORG_A);
    expect(listDeposits).toHaveBeenCalledTimes(1);
  });

  it("KEEPS the pages already loaded when a further one fails", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);

    listDeposits.mockRejectedValueOnce(
      Object.assign(new Error("down"), { status: 503 }),
    );
    await useBillingStore.getState().loadMoreDeposits(ORG_A);

    const state = useBillingStore.getState();
    expect(state.depositOrder).toEqual(["dep_9"]);
    expect(state.depositsCursor).not.toBeNull();
    expect(state.depositsPaging).toBe(false);
    expect(state.depositsPagingError).toBeTruthy();
    expect(state.depositsListError).toBeNull();
  });

  it("clears the page failure once a page succeeds", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);

    listDeposits.mockRejectedValueOnce(new Error("down"));
    await useBillingStore.getState().loadMoreDeposits(ORG_A);
    expect(useBillingStore.getState().depositsPagingError).toBeTruthy();

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_8" })],
      page_size: 1,
    });
    await useBillingStore.getState().loadMoreDeposits(ORG_A);
    expect(useBillingStore.getState().depositsPagingError).toBeNull();
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_9", "dep_8"]);
  });

  it("drops a page-two FAILURE whose cursor is no longer the one held", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);

    let rejectPage2: (e: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(
      new Promise((_, rej) => (rejectPage2 = rej)),
    );
    const paging = useBillingStore.getState().loadMoreDeposits(ORG_A);

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_7" })],
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A, { force: true });

    rejectPage2(Object.assign(new Error("down"), { status: 503 }));
    await paging;

    expect(useBillingStore.getState().depositsPagingError).toBeNull();
    expect(useBillingStore.getState().depositOrder).toEqual(["dep_7"]);
  });

  it("does not let a SUPERSEDED page release the flag a newer one holds", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);

    let rejectA: (e: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(new Promise((_, rej) => (rejectA = rej)));
    const pageA = useBillingStore.getState().loadMoreDeposits(ORG_A);

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_8" })],
      page_size: 1,
      next: { before: "2026-08-29T09:00:00Z", before_id: "dep_8" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A, { force: true });
    expect(useBillingStore.getState().depositsPaging).toBe(false);

    let resolveB: (v: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(new Promise((r) => (resolveB = r)));
    const pageB = useBillingStore.getState().loadMoreDeposits(ORG_A);
    expect(useBillingStore.getState().depositsPaging).toBe(true);

    rejectA(Object.assign(new Error("down"), { status: 503 }));
    await pageA;
    expect(useBillingStore.getState().depositsPaging).toBe(true);
    expect(useBillingStore.getState().depositsPagingError).toBeNull();

    resolveB({ deposits: [depositRow({ deposit_id: "dep_7" })], page_size: 1 });
    await pageB;
    expect(useBillingStore.getState().depositsPaging).toBe(false);
    expect(useBillingStore.getState().depositOrder).toEqual([
      "dep_8",
      "dep_7",
    ]);
  });

  it("drops a page whose cursor is no longer the one held", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_9" })],
      page_size: 1,
      next: { before: "2026-08-29T10:00:00Z", before_id: "dep_9" },
    });
    await useBillingStore.getState().loadDeposits(ORG_A);

    let resolvePage2: (v: unknown) => void = () => {};
    listDeposits.mockReturnValueOnce(new Promise((r) => (resolvePage2 = r)));
    const paging = useBillingStore.getState().loadMoreDeposits(ORG_A);

    listDeposits.mockResolvedValueOnce({
      deposits: [depositRow({ deposit_id: "dep_7" })],
      page_size: 25,
    });
    await useBillingStore.getState().loadDeposits(ORG_A, { force: true });

    resolvePage2({ deposits: [depositRow({ deposit_id: "dep_8" })], page_size: 1 });
    await paging;

    expect(useBillingStore.getState().depositOrder).toEqual(["dep_7"]);
  });
});

describe("loadDeposit", () => {
  it("stores what it read", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
    await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("credited");
  });

  it("drops a remembered id the backend does not have", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_gone");
    getDeposit.mockRejectedValue(Object.assign(new Error("nope"), { status: 404 }));

    await useBillingStore.getState().loadDeposit(ORG_A, "dep_gone");
    expect(useBillingStore.getState().rememberedDepositIds).toEqual([]);
  });

  it("keeps a remembered id when the failure says nothing about existence", async () => {
    for (const status of [403, 503, 500]) {
      useBillingStore.getState().reset();
      useBillingStore.setState({ orgId: ORG_A });
      useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
      getDeposit.mockRejectedValue(Object.assign(new Error("no"), { status }));

      await useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
      expect(useBillingStore.getState().rememberedDepositIds).toEqual(["dep_1"]);
    }
  });
});

describe("adoptDeposit", () => {
  it("writes NOTHING when the id cannot be read under this organization", async () => {
    actAs(ORG_B);
    useBillingStore.setState({ orgId: ORG_B });
    getDeposit.mockRejectedValue(Object.assign(new Error("nope"), { status: 403 }));

    const adopted = await useBillingStore.getState().adoptDeposit(ORG_B, "dep_of_org_a");

    expect(adopted).toBeNull();
    expect(useBillingStore.getState().rememberedDepositIds).toEqual([]);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual([]);
    expect(store.get("tokevo-billing-deposits:2")).toBeUndefined();
  });

  it("files the purchase only once the scoped read confirms it", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    getDeposit.mockResolvedValue({ deposit_id: "dep_1", status: "credited" });

    const adopted = await useBillingStore.getState().adoptDeposit(ORG_A, "dep_1");

    expect(adopted?.status).toBe("credited");
    expect(useBillingStore.getState().rememberedDepositIds).toEqual(["dep_1"]);
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("credited");
    expect(store.get("tokevo-billing-deposits:1")).toBe(JSON.stringify(["dep_1"]));
  });

  it("does not file a purchase into an organization the user has left", async () => {
    let resolve: (v: unknown) => void = () => {};
    getDeposit.mockReturnValue(new Promise((r) => (resolve = r)));
    useBillingStore.setState({ orgId: ORG_A });

    const pending = useBillingStore.getState().adoptDeposit(ORG_A, "dep_1");
    getCredits.mockResolvedValueOnce(credits());
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    resolve({ deposit_id: "dep_1", status: "credited" });
    expect(await pending).toBeNull();
    expect(store.get("tokevo-billing-deposits:1")).toBeUndefined();
  });
});

describe("loadRememberedDeposits", () => {
  it("single-flights concurrent reads of the SAME deposit", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    let resolve: (v: unknown) => void = () => {};
    getDeposit.mockReturnValue(new Promise((r) => (resolve = r)));

    const a = useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    const b = useBillingStore.getState().adoptDeposit(ORG_A, "dep_1");
    expect(getDeposit).toHaveBeenCalledTimes(1);

    resolve({ deposit_id: "dep_1", status: "charged_back" });
    await a;
    await b;
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");
  });

  it("does not let a FORCED retry's older sibling overwrite it", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    let resolveStale: (v: unknown) => void = () => {};
    let resolveRetry: (v: unknown) => void = () => {};
    getDeposit
      .mockReturnValueOnce(new Promise((r) => (resolveStale = r)))
      .mockReturnValueOnce(new Promise((r) => (resolveRetry = r)));

    const stale = useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    const retry = useBillingStore.getState().loadDeposit(ORG_A, "dep_1", true);
    expect(getDeposit).toHaveBeenCalledTimes(2);

    resolveRetry({ deposit_id: "dep_1", status: "charged_back" });
    await retry;
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");

    resolveStale({ deposit_id: "dep_1", status: "pending" });
    await stale;
    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");
  });

  it("orders snapshots by the BACKEND'S timestamp, not by issue order", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    let resolveFirst: (v: unknown) => void = () => {};
    let resolveSecond: (v: unknown) => void = () => {};
    getDeposit
      .mockReturnValueOnce(new Promise((r) => (resolveFirst = r)))
      .mockReturnValueOnce(new Promise((r) => (resolveSecond = r)));

    const first = useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    const second = useBillingStore.getState().loadDeposit(ORG_A, "dep_1", true);

    resolveSecond({
      deposit_id: "dep_1",
      status: "pending",
      updated_at: "2026-08-29T10:00:00Z",
    });
    await second;

    resolveFirst({
      deposit_id: "dep_1",
      status: "charged_back",
      updated_at: "2026-08-29T11:00:00Z",
    });
    await first;

    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");
  });

  it("orders snapshots inside the SAME millisecond", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    let resolveFirst: (v: unknown) => void = () => {};
    let resolveSecond: (v: unknown) => void = () => {};
    getDeposit
      .mockReturnValueOnce(new Promise((r) => (resolveFirst = r)))
      .mockReturnValueOnce(new Promise((r) => (resolveSecond = r)));

    const first = useBillingStore.getState().loadDeposit(ORG_A, "dep_1");
    const second = useBillingStore.getState().loadDeposit(ORG_A, "dep_1", true);

    resolveSecond({
      deposit_id: "dep_1",
      status: "pending",
      updated_at: "2026-08-29T10:00:00.123001000Z",
    });
    await second;

    resolveFirst({
      deposit_id: "dep_1",
      status: "charged_back",
      updated_at: "2026-08-29T10:00:00.123002000Z",
    });
    await first;

    expect(useBillingStore.getState().deposits["dep_1"]?.status).toBe("charged_back");
  });

  it("keeps a stale mark until THAT id reads successfully", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    getDeposit.mockRejectedValueOnce(Object.assign(new Error("down"), { status: 503 }));
    await useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual(["dep_1"]);

    let resolve: (v: unknown) => void = () => {};
    getDeposit.mockReturnValueOnce(new Promise((r) => (resolve = r)));
    const retry = useBillingStore
      .getState()
      .loadRememberedDeposits(ORG_A, { force: true });
    expect(useBillingStore.getState().unreadableDepositIds).toEqual(["dep_1"]);

    resolve({ deposit_id: "dep_1", status: "credited" });
    await retry;
    expect(useBillingStore.getState().unreadableDepositIds).toEqual([]);
  });

  it("lets only the newest batch settle even when the ID LIST IS UNCHANGED", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");
    const ids = useBillingStore.getState().rememberedDepositIds;
    expect(ids).toEqual(["dep_2", "dep_1"]);

    const resolvers: Record<string, (v: unknown) => void> = {};
    getDeposit.mockImplementation(
      (id: string) => new Promise((r) => (resolvers[id] = r)),
    );

    const firstBatch = useBillingStore.getState().loadRememberedDeposits(ORG_A);
    const secondBatch = useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().rememberedDepositIds).toBe(ids);

    await flush();
    resolvers["dep_2"]({ deposit_id: "dep_2", status: "credited" });
    await firstBatch;
    await flush();
    expect(useBillingStore.getState().depositsLoaded).toBe(false);
    expect(useBillingStore.getState().depositsLoading).toBe(true);

    resolvers["dep_1"]({ deposit_id: "dep_1", status: "credited" });
    await secondBatch;
    expect(useBillingStore.getState().depositsLoaded).toBe(true);
    expect(useBillingStore.getState().depositsLoading).toBe(false);
  });

  it("reports loading until every read has settled", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");

    let resolveFirst: (v: unknown) => void = () => {};
    getDeposit
      .mockReturnValueOnce(new Promise((r) => (resolveFirst = r)))
      .mockResolvedValue({ deposit_id: "dep_1", status: "credited" });

    const pending = useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().depositsLoading).toBe(true);
    expect(useBillingStore.getState().depositsLoaded).toBe(false);

    resolveFirst({ deposit_id: "dep_2", status: "credited" });
    await pending;

    expect(useBillingStore.getState().depositsLoading).toBe(false);
    expect(useBillingStore.getState().depositsLoaded).toBe(true);
  });

  it("does NOT report a complete history when reads failed", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");
    getDeposit.mockRejectedValue(Object.assign(new Error("down"), { status: 503 }));

    await useBillingStore.getState().loadRememberedDeposits(ORG_A);

    const state = useBillingStore.getState();
    expect(state.depositsLoading).toBe(false);
    expect(state.unreadableDepositIds.sort()).toEqual(["dep_1", "dep_2"]);
    expect(state.rememberedDepositIds.sort()).toEqual(["dep_1", "dep_2"]);
  });

  it("clears the unreadable mark once an id reads successfully", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    getDeposit.mockRejectedValueOnce(Object.assign(new Error("down"), { status: 503 }));
    await useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual(["dep_1"]);

    getDeposit.mockResolvedValueOnce({ deposit_id: "dep_1", status: "credited" });
    await useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().unreadableDepositIds).toEqual([]);
  });

  it("lets only the NEWEST batch settle the loading flags", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");

    let resolveFirst: (v: unknown) => void = () => {};
    getDeposit.mockReturnValueOnce(new Promise((r) => (resolveFirst = r)));
    const firstBatch = useBillingStore.getState().loadRememberedDeposits(ORG_A);

    useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");
    let resolveSecond: (v: unknown) => void = () => {};
    getDeposit
      .mockReturnValueOnce(new Promise((r) => (resolveSecond = r)))
      .mockResolvedValue({ deposit_id: "dep_1", status: "credited" });
    const secondBatch = useBillingStore.getState().loadRememberedDeposits(ORG_A);

    resolveFirst({ deposit_id: "dep_1", status: "credited" });
    await firstBatch;
    expect(useBillingStore.getState().depositsLoaded).toBe(false);
    expect(useBillingStore.getState().depositsLoading).toBe(true);

    resolveSecond({ deposit_id: "dep_2", status: "credited" });
    await secondBatch;
    expect(useBillingStore.getState().depositsLoaded).toBe(true);
    expect(useBillingStore.getState().depositsLoading).toBe(false);
  });

  it("abandons a batch whose organization is no longer active", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_1");
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_2");

    let resolveFirst: (v: unknown) => void = () => {};
    getDeposit.mockReturnValueOnce(new Promise((r) => (resolveFirst = r)));
    const pending = useBillingStore.getState().loadRememberedDeposits(ORG_A);

    getCredits.mockResolvedValueOnce(credits());
    actAs(ORG_B);
    await useBillingStore.getState().fetchCredits(ORG_B);

    resolveFirst({ deposit_id: "dep_1", status: "credited" });
    await pending;

    expect(useBillingStore.getState().deposits).toEqual({});
    expect(getDeposit).toHaveBeenCalledTimes(1);
  });

  it("settles immediately when there is nothing remembered", async () => {
    useBillingStore.setState({ orgId: ORG_A });
    await useBillingStore.getState().loadRememberedDeposits(ORG_A);
    expect(useBillingStore.getState().depositsLoaded).toBe(true);
    expect(getDeposit).not.toHaveBeenCalled();
  });
});

describe("rememberDeposit", () => {
  it("is newest-first, de-duplicated and bounded", () => {
    useBillingStore.setState({ orgId: ORG_A });
    for (let i = 0; i < 30; i++) {
      useBillingStore.getState().rememberDeposit(ORG_A, `dep_${i}`);
    }
    useBillingStore.getState().rememberDeposit(ORG_A, "dep_5");

    const ids = useBillingStore.getState().rememberedDepositIds;
    expect(ids[0]).toBe("dep_5");
    expect(ids.length).toBeLessThanOrEqual(25);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("survives an unreadable local record", async () => {
    store.set("tokevo-billing-deposits:1", "not json");
    getCredits.mockResolvedValue(credits());
    await useBillingStore.getState().fetchCredits(ORG_A);
    expect(useBillingStore.getState().rememberedDepositIds).toEqual([]);
  });
});
