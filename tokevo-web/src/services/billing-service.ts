import { ApiError, fetchWithAuth } from "@tokevo/session/api-client";
import { billingKnownDisabled } from "@tokevo/session/deployment-store";

declare const TOKEVO_API_BASE_URL: string;
declare const TOKEVO_CHECKOUT_ORIGINS: string;

const API = TOKEVO_API_BASE_URL;
const BASE = `${API}v1/billing`;

export class BillingUnavailableError extends Error {
  constructor() {
    super("Billing is not available on this deployment.");
    this.name = "BillingUnavailableError";
  }
}

function assertBillingAvailable(): void {
  if (billingKnownDisabled()) throw new BillingUnavailableError();
}

class BillingRefusalError extends ApiError {
  billing?: BillingRefusalDetail;

  constructor(
    status: number,
    message: string,
    code: string,
    billing?: BillingRefusalDetail,
  ) {
    super(status, message, code);
    this.name = "BillingRefusalError";
    this.billing = billing;
  }
}

const ACTING_ORGANIZATION_HEADER = "X-Tokevo-Organization-Id";

export class BillingScopeError extends Error {
  readonly expectedOrgId: number;
  readonly status: number;
  readonly bodyParsed: boolean;
  readonly body: unknown;

  constructor(
    message: string,
    expectedOrgId: number,
    status: number,
    bodyParsed: boolean,
    body: unknown,
  ) {
    super(message);
    this.name = "BillingScopeError";
    this.expectedOrgId = expectedOrgId;
    this.status = status;
    this.bodyParsed = bodyParsed;
    this.body = body;
  }
}

export class BillingScopeMismatchError extends BillingScopeError {
  readonly assertedOrgId: number;

  constructor(
    expectedOrgId: number,
    assertedOrgId: number,
    status: number,
    bodyParsed: boolean,
    body: unknown,
  ) {
    super(
      `This answer is about organization ${assertedOrgId}, not the ` +
        `organization ${expectedOrgId} this screen is showing. Most likely the ` +
        "active organization was changed in another tab. Nothing here is safe " +
        "to act on — reload and try again.",
      expectedOrgId,
      status,
      bodyParsed,
      body,
    );
    this.name = "BillingScopeMismatchError";
    this.assertedOrgId = assertedOrgId;
  }
}

export class BillingScopeUnreadableError extends BillingScopeError {
  readonly rawValue: string;

  constructor(
    expectedOrgId: number,
    rawValue: string,
    status: number,
    bodyParsed: boolean,
    body: unknown,
  ) {
    super(
      "The billing service named the organization this answer belongs to in a " +
        "form this app cannot read, so it cannot confirm the answer is about " +
        "the organization on screen. Nothing here is safe to act on — reload, " +
        "and contact support if it persists.",
      expectedOrgId,
      status,
      bodyParsed,
      body,
    );
    this.name = "BillingScopeUnreadableError";
    this.rawValue = rawValue;
  }
}

interface BillingScopeAssertion {
  attributed: boolean;
  assertedOrgId?: number;
}

function assertActingOrganization(
  response: Response,
  expectedOrgId: number,
  status: number,
  bodyParsed: boolean,
  body: unknown,
): BillingScopeAssertion {
  const raw = response.headers?.get?.(ACTING_ORGANIZATION_HEADER);
  if (typeof raw !== "string") return { attributed: false };

  const trimmed = raw.trim();
  const asserted = /^\d+$/.test(trimmed) ? Number(trimmed) : Number.NaN;
  if (!Number.isSafeInteger(asserted)) {
    throw new BillingScopeUnreadableError(
      expectedOrgId,
      raw,
      status,
      bodyParsed,
      body,
    );
  }
  if (asserted !== expectedOrgId) {
    throw new BillingScopeMismatchError(
      expectedOrgId,
      asserted,
      status,
      bodyParsed,
      body,
    );
  }
  return { attributed: true, assertedOrgId: asserted };
}

async function request<T>(
  url: string,
  orgId: number,
  init?: RequestInit,
): Promise<{ body: T; scope: BillingScopeAssertion }> {
  assertBillingAvailable();
  const response = await fetchWithAuth(url, init ?? {});

  let body: unknown = null;
  let parseFailed = false;
  let parseError: unknown = null;
  if (response.status !== 204) {
    try {
      body = await response.json();
    } catch (err) {
      parseFailed = true;
      parseError = err;
    }
  }

  const scope = assertActingOrganization(
    response,
    orgId,
    response.status,
    !parseFailed,
    body,
  );
  if (!response.ok) throw refusalFrom(response.status, body);
  if (response.status === 204) return { body: undefined as T, scope };
  if (parseFailed) throw parseError;
  return { body: body as T, scope };
}

export function refusalFrom(status: number, body: unknown): BillingRefusalError {
  const generic = `Billing request failed (HTTP ${status})`;
  if (!body || typeof body !== "object") {
    return new BillingRefusalError(status, generic, "");
  }
  const raw = body as {
    error?: unknown;
    message?: string;
    billing?: BillingRefusalDetail;
  };

  if (raw.error && typeof raw.error === "object") {
    const nested = raw.error as {
      code?: string;
      message?: string;
      retryable?: boolean;
      retry_after_seconds?: number;
      balance_url?: string;
      top_up_url?: string;
    };
    return new BillingRefusalError(
      status,
      nested.message || nested.code || generic,
      nested.code ?? "",
      {
        code: nested.code ?? "",
        retryable:
          typeof nested.retryable === "boolean"
            ? nested.retryable
            : typeof nested.retry_after_seconds === "number",
        retry_after_seconds: nested.retry_after_seconds,
        balance_url: nested.balance_url,
        top_up_url: nested.top_up_url,
      },
    );
  }

  const code =
    typeof raw.error === "string" ? raw.error : (raw.billing?.code ?? "");
  return new BillingRefusalError(
    status,
    raw.message || code || generic,
    code,
    raw.billing,
  );
}

export const billingService = {
  getCredits: async (orgId: number): Promise<BillingCredits> =>
    (await request<BillingCredits>(`${BASE}/credits`, orgId)).body,

  getDepositQuote: async (orgId: number, amount: string, currency: string, clientOperationKey?: string): Promise<BillingQuoteReview> => {
    const query = new URLSearchParams({ amount, currency });
    if (clientOperationKey) query.set("client_operation_key", clientOperationKey);
    return (await request<BillingQuoteReview>(`${BASE}/deposit-quote?${query}`, orgId)).body;
  },

  createDeposit: async (
    orgId: number,
    payload: BillingDepositRequest,
    onScope?: (scope: BillingScopeAssertion) => void,
  ): Promise<BillingDepositCreated> => {
    const { body, scope } = await request<BillingDepositCreated>(
      `${BASE}/deposits`,
      orgId,
      {
        method: "POST",
        body: JSON.stringify(payload),
        headers: { "Idempotency-Key": payload.client_operation_key },
      },
    );
    onScope?.(scope);
    return body;
  },

  getReceipt: async (orgId: number, depositId: string): Promise<Blob> => {
    assertBillingAvailable();
    const response = await fetchWithAuth(`${BASE}/deposits/${encodeURIComponent(depositId)}/receipt`, { headers: { Accept: "text/html" } });
    assertActingOrganization(response, orgId, response.status, true, null);
    if (!response.ok) throw refusalFrom(response.status, await response.json().catch(() => null));
    if (!response.headers.get("Content-Type")?.includes("text/html")) throw new Error("The receipt response was not an HTML document.");
    return new Blob([await response.text()], { type: "text/html" });
  },

  getDeposit: async (orgId: number, depositId: string): Promise<BillingDeposit> =>
    (
      await request<BillingDeposit>(
        `${BASE}/deposits/${encodeURIComponent(depositId)}`,
        orgId,
      )
    ).body,

  listDeposits: async (
    orgId: number,
    page?: { limit?: number; before?: string; beforeId?: string },
  ): Promise<BillingDepositPage> => {
    const query = new URLSearchParams();
    if (page?.limit !== undefined) query.set("limit", String(page.limit));

    const before = page?.before?.trim() ?? "";
    const beforeId = page?.beforeId?.trim() ?? "";
    if ((before === "") !== (beforeId === "")) {
      throw new Error(
        "A deposit-history cursor is `before` and `before_id` together. Asking " +
          "with half of one would silently restart from the newest purchase and " +
          "repeat rows already shown.",
      );
    }
    if (before !== "") {
      query.set("before", before);
      query.set("before_id", beforeId);
    }

    const encoded = query.toString();
    const suffix = encoded ? `?${encoded}` : "";
    const { body } = await request<unknown>(`${BASE}/deposits${suffix}`, orgId);
    return parseDepositPage(body);
  },

  getConfig: async (orgId: number): Promise<BillingConfig> =>
    parseConfig((await request<unknown>(`${BASE}/config`, orgId)).body),

  listPaymentMethods: async (orgId: number): Promise<BillingPaymentMethod[]> =>
    parsePaymentMethods(
      (await request<unknown>(`${BASE}/payment-methods`, orgId)).body,
    ),

  createSetupIntent: async (
    orgId: number,
    payload: BillingSetupIntentRequest,
  ): Promise<BillingSetupIntentCreated> =>
    (
      await request<BillingSetupIntentCreated>(
        `${BASE}/payment-methods/setup-intents`,
        orgId,
        {
          method: "POST",
          body: JSON.stringify(payload),
          headers: { "Idempotency-Key": payload.client_operation_key },
        },
      )
    ).body,

  setDefaultPaymentMethod: async (
    orgId: number,
    paymentMethodId: string,
  ): Promise<void> => {
    await request<unknown>(
      `${BASE}/payment-methods/${encodeURIComponent(paymentMethodId)}/default`,
      orgId,
      { method: "PUT" },
    );
  },

  removePaymentMethod: async (
    orgId: number,
    paymentMethodId: string,
  ): Promise<void> => {
    await request<unknown>(
      `${BASE}/payment-methods/${encodeURIComponent(paymentMethodId)}`,
      orgId,
      { method: "DELETE" },
    );
  },

  getAutoTopup: async (orgId: number): Promise<BillingAutoTopup> =>
    parseAutoTopup((await request<unknown>(`${BASE}/auto-topup`, orgId)).body),

  putAutoTopup: async (
    orgId: number,
    payload: BillingAutoTopupUpdate,
  ): Promise<BillingAutoTopup> =>
    parseAutoTopup(
      (
        await request<unknown>(`${BASE}/auto-topup`, orgId, {
          method: "PUT",
          body: JSON.stringify(payload),
        })
      ).body,
    ),
};

function parseConfig(body: unknown): BillingConfig {
  const malformed = (why: string) =>
    new Error(`The billing configuration could not be read (${why}).`);
  if (!body || typeof body !== "object") throw malformed("not an object");
  const raw = body as Partial<Record<keyof BillingConfig, unknown>>;
  if (raw.card_entry !== "elements" && raw.card_entry !== "checkout") {
    throw malformed("unknown card entry mode");
  }
  if (
    raw.receipt_mode !== "provider" &&
    raw.receipt_mode !== "stripe" &&
    raw.receipt_mode !== "tokevo" &&
    raw.receipt_mode !== "both"
  ) {
    throw malformed("unknown receipt mode");
  }
  const key = typeof raw.publishable_key === "string" ? raw.publishable_key : "";
  const providers: Record<string, Record<string, unknown>> = {};
  if (raw.providers && typeof raw.providers === "object") {
    for (const [name, cfg] of Object.entries(raw.providers as Record<string, unknown>)) {
      if (cfg && typeof cfg === "object") providers[name] = cfg as Record<string, unknown>;
    }
  } else if (key.trim() !== "") {
    providers.stripe = { publishable_key: key };
  }
  const rawDefault = typeof raw.default_provider === "string" ? raw.default_provider : "";
  const publishesProviders = !!raw.providers && typeof raw.providers === "object";
  let defaultProvider: BillingConfig["default_provider"] = "";
  if (publishesProviders) {
    if (Object.keys(providers).length > 0) {
      if (!(rawDefault === "stripe" || rawDefault === "airwallex") || !providers[rawDefault]) {
        throw malformed("no configured default payment provider");
      }
      defaultProvider = rawDefault;
    }
  } else if (providers.stripe) {
    defaultProvider = "stripe";
  }
  if (providers.airwallex && !(providers.airwallex.env === "demo" || providers.airwallex.env === "prod")) {
    throw malformed("no environment for the airwallex payment provider");
  }
  if (raw.card_entry === "elements" && defaultProvider !== "") {
    const cfg = providers[defaultProvider] ?? {};
    const ready =
      defaultProvider === "stripe"
        ? typeof cfg.publishable_key === "string" && cfg.publishable_key.trim() !== ""
        : cfg.env === "demo" || cfg.env === "prod";
    if (!ready) throw malformed(`no client configuration for the ${defaultProvider} card form`);
  }
  return {
    card_entry: raw.card_entry,
    publishable_key: key,
    currency: typeof raw.currency === "string" ? raw.currency : "",
    receipt_mode: raw.receipt_mode,
    default_provider: defaultProvider,
    providers,
    ...(publishesProviders ? { takes_payments: Object.keys(providers).length > 0 } : {}),
  };
}

function parsePaymentMethods(body: unknown): BillingPaymentMethod[] {
  const malformed = (why: string) =>
    new Error(`The saved cards could not be read (${why}).`);
  if (!body || typeof body !== "object") throw malformed("not an object");
  const raw = (body as { payment_methods?: unknown }).payment_methods;
  if (!Array.isArray(raw)) throw malformed("no card array");
  for (const row of raw) {
    if (!row || typeof row !== "object") throw malformed("a row is not an object");
    const id = (row as { payment_method_id?: unknown }).payment_method_id;
    if (typeof id !== "string" || id === "") throw malformed("a card has no id");
  }
  return raw as BillingPaymentMethod[];
}

function parseAutoTopup(body: unknown): BillingAutoTopup {
  const malformed = (why: string) =>
    new Error(`The auto top-up rule could not be read (${why}).`);
  if (!body || typeof body !== "object") throw malformed("not an object");
  const raw = body as Partial<Record<keyof BillingAutoTopup, unknown>>;
  if (typeof raw.enabled !== "boolean") throw malformed("no enabled flag");
  if (typeof raw.threshold !== "string" || typeof raw.amount !== "string") {
    throw malformed("amounts are not decimal strings");
  }
  return body as BillingAutoTopup;
}

function parseDepositPage(body: unknown): BillingDepositPage {
  const malformed = (why: string) =>
    new Error(
      `The billing service's purchase list could not be read (${why}). This ` +
        "says nothing about whether the purchases exist.",
    );

  if (!body || typeof body !== "object") throw malformed("not an object");
  const raw = body as {
    deposits?: unknown;
    page_size?: unknown;
    next?: unknown;
  };
  if (!Array.isArray(raw.deposits)) throw malformed("no purchase array");
  for (const row of raw.deposits) {
    if (!row || typeof row !== "object") throw malformed("a row is not an object");
    const id = (row as { deposit_id?: unknown }).deposit_id;
    if (typeof id !== "string" || id === "") throw malformed("a row has no id");
  }

  if (!Number.isInteger(raw.page_size) || (raw.page_size as number) <= 0) {
    throw malformed("no page size");
  }

  let next: BillingDepositCursor | undefined;
  if (raw.next !== undefined && raw.next !== null) {
    if (typeof raw.next !== "object") throw malformed("a malformed cursor");
    const cursor = raw.next as { before?: unknown; before_id?: unknown };
    if (
      typeof cursor.before !== "string" ||
      cursor.before.trim() === "" ||
      typeof cursor.before_id !== "string" ||
      cursor.before_id.trim() === ""
    ) {
      throw malformed("half a cursor");
    }
    next = { before: cursor.before, before_id: cursor.before_id };
  }

  return {
    deposits: raw.deposits as BillingDeposit[],
    page_size: raw.page_size as number,
    next,
  };
}

const DEFAULT_CHECKOUT_ORIGINS_BY_PROVIDER: Record<BillingPaymentProvider, readonly string[]> = {
  stripe: ["https://checkout.stripe.com"],
  airwallex: [],
};
const DEFAULT_CHECKOUT_ORIGINS = Object.values(DEFAULT_CHECKOUT_ORIGINS_BY_PROVIDER).flat();

function configuredCheckoutOrigins(configured: string, provider?: BillingPaymentProvider): string[] {
  const entries = configured
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean)
    .map((entry) => {
      const eq = entry.indexOf("=");
      if (eq > 0 && isPaymentProviderName(entry.slice(0, eq))) {
        return { provider: entry.slice(0, eq) as BillingPaymentProvider, origin: entry.slice(eq + 1).trim() };
      }
      return { provider: undefined, origin: entry };
    })
    .filter((e) => e.origin.length > 0);
  if (!provider) return entries.map((e) => e.origin);
  return entries
    .filter((e) => e.provider === provider || (e.provider === undefined && provider !== "airwallex"))
    .map((e) => e.origin);
}

function isPaymentProviderName(s: string): s is BillingPaymentProvider {
  return s === "stripe" || s === "airwallex";
}

function allowedCheckoutOrigins(configured: string, provider?: BillingPaymentProvider): string[] {
  const list = configuredCheckoutOrigins(configured, provider);
  if (list.length > 0) return list;
  return provider ? [...DEFAULT_CHECKOUT_ORIGINS_BY_PROVIDER[provider]] : DEFAULT_CHECKOUT_ORIGINS;
}

function buildCheckoutOrigins(): string {
  return typeof TOKEVO_CHECKOUT_ORIGINS === "string" ? TOKEVO_CHECKOUT_ORIGINS : "";
}

function isLoopbackHost(hostname: string): boolean {
  const h = hostname.toLowerCase();
  return h === "localhost" || h === "127.0.0.1" || h === "[::1]" || h === "::1";
}

export function checkoutRedirectTarget(
  raw: string | undefined,
  configured: string = buildCheckoutOrigins(),
  provider?: BillingPaymentProvider,
): string | null {
  if (!raw) return null;
  let parsed: URL;
  try {
    parsed = new URL(raw);
  } catch {
    return null;
  }
  if (parsed.protocol === "http:") {
    if (!isLoopbackHost(parsed.hostname)) return null;
    if (!configuredCheckoutOrigins(configured, provider).includes(parsed.origin)) return null;
    return parsed.toString();
  }
  if (parsed.protocol !== "https:") return null;
  if (!allowedCheckoutOrigins(configured, provider).includes(parsed.origin)) return null;
  return parsed.toString();
}

export function canonicalAmount(raw: string): string {
  const trimmed = raw.trim();
  if (!/^\d+(\.\d+)?$/.test(trimmed)) return trimmed;
  const [intPart, fracPart = ""] = trimmed.split(".");
  const frac = fracPart.replace(/0+$/, "");
  const int = intPart.replace(/^0+(?=\d)/, "");
  return frac ? `${int}.${frac}` : int;
}

export function newClientOperationKey(): string {
  const c = globalThis.crypto;
  if (c && typeof c.randomUUID === "function") return c.randomUUID();
  return `op-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;
}
