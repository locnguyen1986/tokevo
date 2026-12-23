import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchWithAuth = vi.fn();
vi.mock("@tokevo/session/api-client", async () => {
  const actual = await vi.importActual<typeof import("@tokevo/session/api-client")>(
    "@tokevo/session/api-client",
  );
  return {
    ...actual,
    fetchWithAuth: (...args: unknown[]) => fetchWithAuth(...args),
  };
});

import {
  BillingScopeMismatchError,
  BillingScopeUnreadableError,
  billingService,
  canonicalAmount,
  checkoutRedirectTarget,
  newClientOperationKey,
  refusalFrom,
} from "./billing-service";

declare const TOKEVO_API_BASE_URL: string;
const BASE = `${TOKEVO_API_BASE_URL}v1/billing`;

const ORG = 7;

function jsonResponse(
  status: number,
  body: unknown,
  headers?: Record<string, string>,
): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
    headers: headers
      ? {
          get: (name: string) =>
            headers[Object.keys(headers).find(
              (k) => k.toLowerCase() === name.toLowerCase(),
            ) ?? ""] ?? null,
        }
      : undefined,
  } as unknown as Response;
}

function actingOrg(orgId: number | string): Record<string, string> {
  return { "X-Tokevo-Organization-Id": String(orgId) };
}

beforeEach(() => {
  fetchWithAuth.mockReset();
});

describe("billingService", () => {
  it("reads the wallet from the gateway-routed billing path", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { available: "1" }));
    await billingService.getCredits(ORG);
    expect(fetchWithAuth).toHaveBeenCalledWith(`${BASE}/credits`, {});
  });

  it("sends the client operation key in the body AND as the header", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(201, { deposit_id: "dep_1", checkout_url: "https://x" }),
    );
    await billingService.createDeposit(ORG, {
      client_operation_key: "op-1",
      amount: "25",
      currency: "USD",
    });

    const [url, init] = fetchWithAuth.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`${BASE}/deposits`);
    expect(init.method).toBe("POST");
    expect(JSON.parse(init.body as string)).toEqual({
      client_operation_key: "op-1",
      amount: "25",
      currency: "USD",
    });
    expect((init.headers as Record<string, string>)["Idempotency-Key"]).toBe("op-1");
  });

  it("never puts the organization on the wire", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }),
    );
    await billingService.getCredits(ORG);
    await billingService.listDeposits(ORG, { limit: 25 });
    for (const [url, init] of fetchWithAuth.mock.calls as [string, RequestInit][]) {
      expect(url).not.toContain(String(ORG));
      expect(String(init.body ?? "")).not.toContain(String(ORG));
    }
  });

  it("escapes a deposit id rather than interpolating it raw", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { deposit_id: "x" }));
    await billingService.getDeposit(ORG, "dep/../../admin");
    const [url] = fetchWithAuth.mock.calls[0] as [string];
    expect(url).toBe(`${BASE}/${encodeURIComponent("dep/../../admin")}`.replace(
      `${BASE}/`,
      `${BASE}/deposits/`,
    ));
    expect(url).not.toContain("../");
  });

  it("every endpoint is prefixed with the gateway base (never relative)", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, {}));
    await billingService.getCredits(ORG);
    const url = fetchWithAuth.mock.calls[0][0] as string;
    expect(url.startsWith(TOKEVO_API_BASE_URL)).toBe(true);
    expect(url).not.toMatch(/^v1\//);
  });
});

describe("the acting-organization assertion", () => {
  it("throws when the gateway names a DIFFERENT organization", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { available: "500" }, actingOrg(12)),
    );
    await expect(billingService.getCredits(ORG)).rejects.toBeInstanceOf(
      BillingScopeMismatchError,
    );
    await expect(billingService.getCredits(ORG)).rejects.toMatchObject({
      expectedOrgId: ORG,
      assertedOrgId: 12,
    });
  });

  it("does NOT treat an absent header as a mismatch", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { available: "1" }));
    await expect(billingService.getCredits(ORG)).resolves.toEqual({
      available: "1",
    });
  });

  it("FAILS CLOSED on a header that is present but unreadable", async () => {
    for (const value of ["", "  ", "org_00ff", "12.5", "-1", "9007199254740993"]) {
      fetchWithAuth.mockResolvedValue(
        jsonResponse(200, { available: "1" }, actingOrg(value)),
      );
      await expect(billingService.getCredits(ORG)).rejects.toBeInstanceOf(
        BillingScopeUnreadableError,
      );
    }
  });

  it("carries the status and whether the body parsed", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(422, { error: "amount_out_of_range" }, actingOrg(12)),
    );
    const refused = await billingService.getCredits(ORG).catch((e: unknown) => e);
    expect(refused).toMatchObject({ status: 422, bodyParsed: true });

    fetchWithAuth.mockResolvedValue({
      ok: true,
      status: 201,
      json: async () => {
        throw new SyntaxError("Unexpected end of JSON input");
      },
      headers: { get: () => "12" },
    } as unknown as Response);
    const truncated = await billingService
      .createDeposit(ORG, {
        client_operation_key: "op-1",
        amount: "25",
        currency: "USD",
      })
      .catch((e: unknown) => e);
    expect(truncated).toMatchObject({ status: 201, bodyParsed: false });
  });

  it("accepts the matching organization and reports it as attributed", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(201, { deposit_id: "dep_1" }, actingOrg(ORG)),
    );
    const seen: unknown[] = [];
    await billingService.createDeposit(
      ORG,
      { client_operation_key: "op-1", amount: "25", currency: "USD" },
      (scope) => seen.push(scope),
    );
    expect(seen).toEqual([{ attributed: true, assertedOrgId: ORG }]);
  });

  it("reports NOT attributed when the header is absent", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(201, { deposit_id: "dep_1" }));
    const seen: unknown[] = [];
    await billingService.createDeposit(
      ORG,
      { client_operation_key: "op-1", amount: "25", currency: "USD" },
      (scope) => seen.push(scope),
    );
    expect(seen).toEqual([{ attributed: false }]);
  });

  it("checks the tenant BEFORE raising the refusal, and carries the body", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(402, { deposit_id: "dep_stray", error: "insufficient_credit" }, actingOrg(12)),
    );
    const err = await billingService
      .createDeposit(ORG, {
        client_operation_key: "op-1",
        amount: "25",
        currency: "USD",
      })
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(BillingScopeMismatchError);
    expect((err as BillingScopeMismatchError).body).toMatchObject({
      deposit_id: "dep_stray",
    });
  });

  it("is checked on every method on this surface", async () => {
    const calls: (() => Promise<unknown>)[] = [
      () => billingService.getCredits(ORG),
      () => billingService.getDeposit(ORG, "dep_1"),
      () => billingService.listDeposits(ORG),
      () =>
        billingService.createDeposit(ORG, {
          client_operation_key: "op-1",
          amount: "25",
          currency: "USD",
        }),
    ];
    for (const call of calls) {
      fetchWithAuth.mockResolvedValue(jsonResponse(200, {}, actingOrg(12)));
      await expect(call()).rejects.toBeInstanceOf(BillingScopeMismatchError);
    }
  });
});

describe("listDeposits", () => {
  it("asks for the caller's own list, with no tenant parameter", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }),
    );
    await billingService.listDeposits(ORG, { limit: 25 });
    const [url] = fetchWithAuth.mock.calls[0] as [string];
    expect(url).toBe(`${BASE}/deposits?limit=25`);
  });

  it("REFUSES half a cursor rather than dropping it", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }),
    );
    await expect(
      billingService.listDeposits(ORG, { before: "2026-08-29T10:00:00Z" }),
    ).rejects.toThrow(/cursor/i);
    await expect(
      billingService.listDeposits(ORG, { beforeId: "dep_1" }),
    ).rejects.toThrow(/cursor/i);
    await expect(
      billingService.listDeposits(ORG, { before: "2026-08-29T10:00:00Z", beforeId: "  " }),
    ).rejects.toThrow(/cursor/i);
    expect(fetchWithAuth).not.toHaveBeenCalled();

    await billingService.listDeposits(ORG, {
      before: "2026-08-29T10:00:00Z",
      beforeId: "dep_1",
    });
    const url = fetchWithAuth.mock.calls[0][0] as string;
    expect(url).toContain("before=2026-08-29T10%3A00%3A00Z");
    expect(url).toContain("before_id=dep_1");
  });

  it("REFUSES a page it cannot trust rather than reporting an empty history", async () => {
    for (const bad of [
      null,
      "not json at all",
      {},
      { deposits: null, page_size: 25 },
      { deposits: [{ status: "credited" }], page_size: 25 },
      { deposits: [] },
      { deposits: [], page_size: "25" },
      { deposits: [], page_size: 0 },
      { deposits: [], page_size: 25, next: { before: "2026-08-29T10:00:00Z" } },
      { deposits: [], page_size: 25, next: { before_id: "dep_1" } },
      { deposits: [], page_size: 25, next: { before: "", before_id: "dep_1" } },
      { deposits: [], page_size: 25, next: { before: "  ", before_id: "dep_1" } },
    ]) {
      fetchWithAuth.mockResolvedValue(jsonResponse(200, bad));
      await expect(billingService.listDeposits(ORG)).rejects.toThrow(
        /could not be read/i,
      );
    }
  });

  it("accepts a genuinely empty page as an empty page", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }),
    );
    await expect(billingService.listDeposits(ORG)).resolves.toEqual({
      deposits: [],
      page_size: 25,
      next: undefined,
    });
  });

  it("asks for nothing at all when given nothing", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }),
    );
    await billingService.listDeposits(ORG);
    expect(fetchWithAuth.mock.calls[0][0]).toBe(`${BASE}/deposits`);
  });

  it("returns the page whole, cursor included", async () => {
    const page = {
      deposits: [{ deposit_id: "dep_2" }, { deposit_id: "dep_1" }],
      page_size: 2,
      next: { before: "2026-08-29T09:00:00Z", before_id: "dep_1" },
    };
    fetchWithAuth.mockResolvedValue(jsonResponse(200, page));
    await expect(billingService.listDeposits(ORG)).resolves.toEqual(page);
  });

  it("checks the tenant on the list too", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(200, { deposits: [], page_size: 25 }, actingOrg(12)),
    );
    await expect(billingService.listDeposits(ORG)).rejects.toBeInstanceOf(
      BillingScopeMismatchError,
    );
  });
});

describe("getConfig payment capability", () => {
  const base = { card_entry: "checkout", publishable_key: "", currency: "USD", receipt_mode: "tokevo" };

  it("reports no payments only when the service publishes an EMPTY providers map", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { ...base, default_provider: "", providers: {} }, actingOrg(ORG)));
    const config = await billingService.getConfig(ORG);
    expect(config.takes_payments).toBe(false);
    expect(config.default_provider).toBe("");
  });

  it("reports payments when a provider is published", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { ...base, default_provider: "stripe", providers: { stripe: { publishable_key: "" } } }));
    expect((await billingService.getConfig(ORG)).takes_payments).toBe(true);
  });

  it("does not guess for a service that predates the providers map", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, base));
    expect((await billingService.getConfig(ORG)).takes_payments).toBeUndefined();
  });
});

describe("refusalFrom", () => {
  it("flattens core's envelope, keeping the code and the top-up pointer", () => {
    const err = refusalFrom(402, {
      error: "insufficient_credit",
      message: "Insufficient credit for this request. Add funds and retry.",
      billing: {
        code: "insufficient_credit",
        retryable: false,
        balance_url: "/v1/billing/credits",
        top_up_url: "/v1/billing/deposits",
      },
    });
    expect(err.status).toBe(402);
    expect(err.code).toBe("insufficient_credit");
    expect(err.message).toContain("Add funds and retry");
    expect(err.billing?.top_up_url).toBe("/v1/billing/deposits");
  });

  it("keeps the pointer and the explicit retryability of the NESTED envelope", () => {
    const err = refusalFrom(402, {
      error: {
        code: "insufficient_credit",
        message: "Not enough credit.",
        retryable: false,
        balance_url: "/v1/billing/credits",
        top_up_url: "/v1/billing/deposits",
      },
    });
    expect(err.code).toBe("insufficient_credit");
    expect(err.billing?.top_up_url).toBe("/v1/billing/deposits");
    expect(err.billing?.balance_url).toBe("/v1/billing/credits");
    expect(err.billing?.retryable).toBe(false);
  });

  it("prefers the nested envelope's own word on retryability", () => {
    const stated = refusalFrom(402, {
      error: { code: "insufficient_credit", retryable: false, retry_after_seconds: 30 },
    });
    expect(stated.billing?.retryable).toBe(false);

    const inferred = refusalFrom(503, {
      error: { code: "billing_unavailable", retry_after_seconds: 5 },
    });
    expect(inferred.billing?.retryable).toBe(true);
  });

  it("flattens the billing service's NESTED envelope too", () => {
    const err = refusalFrom(503, {
      error: {
        code: "billing_unavailable",
        message: "the wallet is not provisioned",
        retry_after_seconds: 5,
      },
    });
    expect(err.code).toBe("billing_unavailable");
    expect(err.message).toBe("the wallet is not provisioned");
    expect(err.billing?.retryable).toBe(true);
    expect(err.billing?.retry_after_seconds).toBe(5);
  });

  it("does not claim retryability the service did not offer", () => {
    const err = refusalFrom(409, { error: { code: "binding_immutable" } });
    expect(err.billing?.retryable).toBe(false);
  });

  it("survives a body that is not JSON at all", () => {
    const err = refusalFrom(502, null);
    expect(err.status).toBe(502);
    expect(err.code).toBe("");
    expect(err.message).toContain("502");
  });

  it("throws the refusal rather than a bare Error", async () => {
    fetchWithAuth.mockResolvedValue(
      jsonResponse(402, {
        error: "insufficient_credit",
        message: "no credit",
        billing: { code: "insufficient_credit", retryable: false },
      }),
    );
    await expect(billingService.getCredits(ORG)).rejects.toMatchObject({
      status: 402,
      code: "insufficient_credit",
    });
  });
});

describe("checkoutRedirectTarget", () => {
  it("scopes the default allow-list to the provider that produced the URL", () => {
    expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", "", "stripe")).toBe(
      "https://checkout.stripe.com/c/pay/cs_1",
    );
    expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", "", "airwallex")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", "", "airwallex")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", "https://checkout.airwallex.com", "airwallex")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", "airwallex=https://checkout.airwallex.com", "airwallex")).toBe(
      "https://checkout.airwallex.com/pay/int_1",
    );
    expect(checkoutRedirectTarget("https://checkout.example.com/c/pay/cs_1", "https://checkout.example.com", "stripe")).toBe(
      "https://checkout.example.com/c/pay/cs_1",
    );
    const both = "stripe=https://checkout.stripe.com,airwallex=https://checkout.airwallex.com";
    expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", both, "airwallex")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", both, "stripe")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", both, "airwallex")).toBe("https://checkout.airwallex.com/pay/int_1");
    expect(checkoutRedirectTarget("http://localhost:12112/pay/int_1", "airwallex=http://localhost:12112", "airwallex")).toBe("http://localhost:12112/pay/int_1");
    expect(checkoutRedirectTarget("http://localhost:12112/pay/int_1", "http://localhost:12112", "airwallex")).toBeNull();
    expect(checkoutRedirectTarget("https://checkout.airwallex.com/pay/int_1", both)).toBe("https://checkout.airwallex.com/pay/int_1");
  });

  it("accepts an https checkout URL", () => {
    expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_test_123")).toBe(
      "https://checkout.stripe.com/c/pay/cs_test_123",
    );
  });

  it("refuses anything that is not https", () => {
    for (const bad of [
      "javascript:alert(document.cookie)",
      "data:text/html,<script>alert(1)</script>",
      "http://checkout.example.com/pay",
      "//evil.example.com/pay",
      "/relative/path",
      "not a url",
      "",
      undefined,
    ]) {
      expect(checkoutRedirectTarget(bad as string | undefined)).toBeNull();
    }
  });

  it("refuses an https URL on an origin that is not the configured provider", () => {
    for (const bad of [
      "https://checkout.stripe.com.evil.example/pay",
      "https://evil.example/checkout.stripe.com",
      "https://checkout.stripe.com:8443/pay",
      "https://stripe.com/c/pay/cs_test_123",
    ]) {
      expect(checkoutRedirectTarget(bad)).toBeNull();
    }
  });
});

describe("canonicalAmount", () => {
  it("collapses the spellings of one purchase to a single intent", () => {
    for (const spelling of ["25", "25.0", "25.00", " 25.000 ", "025.00"]) {
      expect(canonicalAmount(spelling)).toBe("25");
    }
    expect(canonicalAmount("25.50")).toBe("25.5");
    expect(canonicalAmount("0.05")).toBe("0.05");
    expect(canonicalAmount("0")).toBe("0");
  });

  it("leaves a value it does not recognise ALONE rather than mangling it", () => {
    for (const raw of ["", "abc", "-5", "1e3", "25,00"]) {
      expect(canonicalAmount(raw)).toBe(raw.trim());
    }
  });

  it("never parses, so a long decimal keeps every digit", () => {
    expect(canonicalAmount("12345678901234567890.123456789012")).toBe(
      "12345678901234567890.123456789012",
    );
  });
});

describe("newClientOperationKey", () => {
  it("mints a distinct key each time it is called", () => {
    const keys = new Set(Array.from({ length: 32 }, () => newClientOperationKey()));
    expect(keys.size).toBe(32);
  });

  it("works without crypto.randomUUID", () => {
    vi.stubGlobal("crypto", {});
    try {
      expect(newClientOperationKey()).toMatch(/^op-/);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe("checkoutRedirectTarget — the loopback http: exception", () => {
  const LOOPBACK = "http://localhost:12111/pay/cs_test_1";

  it("still refuses every http: target with an EMPTY (production default) allow-list", () => {
    for (const bad of [LOOPBACK, "http://127.0.0.1:12111/pay/x", "http://checkout.stripe.com/x"]) {
      expect(checkoutRedirectTarget(bad, "")).toBeNull();
    }
    expect(checkoutRedirectTarget("https://checkout.stripe.com/c/pay/cs_1", "")).toBe(
      "https://checkout.stripe.com/c/pay/cs_1",
    );
  });

  it("refuses http: when the allow-list names only the real provider", () => {
    expect(checkoutRedirectTarget(LOOPBACK, "https://checkout.stripe.com")).toBeNull();
  });

  it("accepts the loopback origin that is explicitly allow-listed", () => {
    expect(checkoutRedirectTarget(LOOPBACK, "http://localhost:12111")).toBe(LOOPBACK);
    expect(
      checkoutRedirectTarget("http://127.0.0.1:12111/pay/x", "https://checkout.stripe.com, http://127.0.0.1:12111"),
    ).toBe("http://127.0.0.1:12111/pay/x");
    expect(checkoutRedirectTarget("http://localhost:3001/pay/x", "http://localhost:12111")).toBeNull();
  });

  it("refuses a NON-loopback http: origin even when it is allow-listed", () => {
    for (const [bad, list] of [
      ["http://192.168.1.10:12111/pay/x", "http://192.168.1.10:12111"],
      ["http://fakestripe:12111/pay/x", "http://fakestripe:12111"],
      ["http://checkout.stripe.com/pay/x", "http://checkout.stripe.com"],
      ["http://localhost.evil.example/pay/x", "http://localhost.evil.example"],
    ]) {
      expect(checkoutRedirectTarget(bad, list)).toBeNull();
    }
  });

  it("keeps the scheme rule for everything that is neither http nor https", () => {
    expect(checkoutRedirectTarget("javascript:alert(1)", "http://localhost:12111")).toBeNull();
    expect(checkoutRedirectTarget("data:text/html,x", "http://localhost:12111")).toBeNull();
  });
});


describe("purchase quote review", () => {
  it("reads an exact server quote without creating a purchase, retaining the recovery key", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { review_id: "review", quote: { gross: "26.380000000000" } }, actingOrg(ORG)));
    const result = await billingService.getDepositQuote(ORG, "25.00", "USD", "op /1");
    const [url, init] = fetchWithAuth.mock.calls[0] as [string, RequestInit];
    expect(new URL(url, "http://localhost").searchParams.get("client_operation_key")).toBe("op /1");
    expect(url).toContain("/deposit-quote?");
    expect(init.method).toBeUndefined();
    expect(result.quote.gross).toBe("26.380000000000");
  });
  it("refuses a quote asserted for another organization", async () => {
    fetchWithAuth.mockResolvedValue(jsonResponse(200, { review_id: "wrong" }, actingOrg(ORG + 1)));
    await expect(billingService.getDepositQuote(ORG, "25", "USD")).rejects.toBeInstanceOf(BillingScopeMismatchError);
  });
});


describe("authenticated receipt downloads", () => {
  it("retrieves HTML from the canonical authenticated endpoint", async () => {
    fetchWithAuth.mockResolvedValue(new Response("<!doctype html><title>Receipt</title>", { headers: { ...actingOrg(ORG), "Content-Type": "text/html" } }));
    const blob = await billingService.getReceipt(ORG, "receipt-id");
    expect(await blob.text()).toContain("<title>Receipt</title>");
    expect(fetchWithAuth).toHaveBeenCalledWith(`${BASE}/deposits/receipt-id/receipt`, { headers: { Accept: "text/html" } });
  });
  it("does not return receipt content asserted for another organization", async () => {
    fetchWithAuth.mockResolvedValue(new Response("foreign receipt", { headers: { ...actingOrg(ORG + 1), "Content-Type": "text/html" } }));
    await expect(billingService.getReceipt(ORG, "receipt-id")).rejects.toBeInstanceOf(BillingScopeMismatchError);
  });
  it("refuses a successful non-document response instead of downloading it", async () => {
    fetchWithAuth.mockResolvedValue(new Response("{}", { headers: { ...actingOrg(ORG), "Content-Type": "application/json" } }));
    await expect(billingService.getReceipt(ORG, "receipt-id")).rejects.toThrow("HTML document");
  });
});
