import { fetchWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

declare const TOKEVO_API_BASE_URL: string;

const API = TOKEVO_API_BASE_URL;
const ADMIN = `${API}v1/admin/active-org`;
const CREDENTIALS = `${ADMIN}/provider-credentials`;
const PRICES = `${ADMIN}/model-prices`;

export type ProviderKind = "anthropic" | "openai" | (string & {});
export type CredentialStatus = "active" | "disabled" | "invalid";
export type Precedence = "org_first" | "org_only" | "platform_first";
export type ModelAccess = "verified" | "denied" | "unlisted" | "unknown";
export type PriceSource = "list" | "discount" | "custom";
export type ClaudeTier = "opus" | "sonnet" | "haiku";
export type CredentialSource = "tokevo" | "org_key" | "org_key_fallback";

export interface ByokPrice {
  input_per_m: string;
  output_per_m: string;
  cache_write_per_m: string;
  cache_read_per_m: string;
}

export interface ByokSettings {
  byok_enabled: boolean;
  precedence: Precedence;
  fee_bps: number;
  allow_fallback: boolean;
  allowed_kinds: string[];
}

export interface ProviderCredential {
  id: string;
  kind: ProviderKind;
  alias: string;
  secret_hint: string;
  status: CredentialStatus;
  invalid_reason: string | null;
  last_error_code: string | null;
  last_error_at: string | null;
  last_used_at: string | null;
  pinned: boolean;
  sort_order: number;
  template_version: string;
  account_label: string | null;
  models_enabled: number;
  models_total: number;
  requests_7d: number;
  created_by_email: string | null;
  created_at: string;
  upstream_headers?: Record<string, string>;
  upstream_header_names?: string[];
}

export interface CredentialModel {
  model_public_id: string;
  upstream_model_id: string;
  enabled: boolean;
  access: ModelAccess;
  access_detail: string | null;
  verified_at: string | null;
  requests_7d: number;
  list_price: ByokPrice | null;
}

export interface CredentialEvent {
  at: string;
  kind: string;
  detail: string;
  actor_email: string | null;
}

export interface TemplateOffer {
  model_public_id: string;
  upstream_model_id: string;
  recommended: boolean;
}

export interface CredentialDetail extends ProviderCredential {
  models: CredentialModel[];
  events: CredentialEvent[];
  new_template_models: TemplateOffer[];
  rotated_at: string | null;
  key_fingerprint: string;
}

export interface CredentialKpis {
  window_days: number;
  requests_total: number;
  requests_via_keys: number;
  internal_cost_usd: string;
  list_value_usd: string;
  charged_usd: string;
  fallback_requests: number;
  fallback_charged_usd: string;
}

export interface CredentialList {
  settings: ByokSettings;
  credentials: ProviderCredential[];
  kpis: CredentialKpis;
}

export interface ProposedModel {
  model_public_id: string;
  upstream_model_id: string;
  access: ModelAccess;
  access_detail: string | null;
  recommended: boolean;
  claude_tier?: ClaudeTier;
  list_price: ByokPrice | null;
}

export interface ClientDefaults {
  opus?: string;
  sonnet?: string;
  haiku?: string;
  one_m_alias?: string;
  codex?: string;
}

export interface ProbeResult {
  ok: boolean;
  latency_ms: number;
  reason: string | null;
  account_label: string | null;
}

export interface DiscoverResult {
  probe: ProbeResult;
  template_version: string;
  models: ProposedModel[];
  client_defaults: ClientDefaults;
}

export interface ModelMapping {
  model_public_id: string;
  upstream_model_id: string;
  enabled: boolean;
}

interface CreateCredentialInput {
  kind: ProviderKind;
  alias: string;
  api_key: string;
  pinned?: boolean;
  sort_order?: number;
  models?: ModelMapping[];
  upstream_headers?: Record<string, string>;
}

interface UpdateCredentialInput {
  alias?: string;
  status?: "active" | "disabled";
  pinned?: boolean;
  sort_order?: number;
  upstream_headers?: Record<string, string>;
}

interface TestResult {
  ok: boolean;
  latency_ms: number;
  reason: string | null;
}

export interface ByokTemplate {
  kind: ProviderKind;
  version?: string;
  endpoint?: string;
  dialects?: string[];
  models?: { catalog_id: string; upstream: string; recommended?: boolean; claude_tier?: ClaudeTier }[];
}

export interface ServedBy {
  credential_id: string;
  alias: string;
  kind: ProviderKind;
}

export interface ModelPriceRow {
  model_public_id: string;
  served_by: ServedBy[];
  list: ByokPrice | null;
  price: ByokPrice | null;
  source: PriceSource;
  discount_bps: number | null;
  version: string | null;
  effective_from: string | null;
  updated_by_email: string | null;
}

interface ModelPriceKpis {
  models: number;
  custom: number;
  discounted: number;
  internal_cost_usd: string;
  list_value_usd: string;
}

interface ModelPriceList {
  models: ModelPriceRow[];
  kpis: ModelPriceKpis;
}

export interface PricePreviewQuery {
  model: string;
  source: "discount" | "custom";
  discount_bps?: number;
  input_per_m?: string;
  output_per_m?: string;
  cache_write_per_m?: string;
  cache_read_per_m?: string;
}

interface PricePreview {
  requests_7d: number;
  list_value_usd: string;
  at_price_usd: string;
  price: ByokPrice;
}

type SetPriceInput =
  | { model_public_id: string; source: "discount"; discount_bps: number }
  | ({ model_public_id: string; source: "custom" } & ByokPrice);

export interface ByokUsage {
  window: { from: string; to: string; days: number };
  totals: {
    usage_cost_usd: string;
    tokevo_usd: string;
    via_keys_cost_usd: string;
    via_keys_list_value_usd: string;
    charged_usd: string;
    requests_total: number;
    requests_via_keys: number;
    fallback_requests: number;
    fallback_usd: string;
  };
  by_source: {
    source: CredentialSource;
    credential_id?: string;
    alias?: string;
    requests: number;
    usage_cost_usd: string;
    charged_usd: string;
  }[];
  daily: { date: string; tokevo_usd: string; org_key_usd: string; fallback_usd: string }[];
  top_models: {
    model: string;
    served_by: "org_key" | "tokevo" | "mixed";
    requests: number;
    list_value_usd: string;
    usage_cost_usd: string;
    charged_usd: string;
  }[];
  by_member: { user_id: string; email: string; name?: string; principal_kind?: "agent"; requests: number; via_key_requests: number; usage_cost_usd: string }[];
}

export interface MemberProviderModel {
  model_public_id: string;
  alias: string;
  kind: ProviderKind;
  status: CredentialStatus;
  price: ByokPrice | null;
  claude_tier?: ClaudeTier;
  codex_default?: boolean;
  falls_back?: boolean;
}

export interface BudgetSplit {
  policy_id: number;
  window_start: string;
  window_end: string;
  used_cost_usd: string;
  org_key_cost_usd: string;
  tokevo_cost_usd: string;
}

interface MemberProviderModels {
  byok_enabled: boolean;
  precedence: Precedence;
  models: MemberProviderModel[];
}

export class ByokError extends Error {
  status: number;
  code: string;

  constructor(status: number, message: string, code = "") {
    super(message);
    this.name = "ByokError";
    this.status = status;
    this.code = code;
  }
}

export function isByokDisabled(err: unknown): boolean {
  return err instanceof ByokError && err.code === "byok_disabled";
}

export function isForbidden(err: unknown): boolean {
  return err instanceof ByokError && err.status === 403;
}

async function errorFrom(response: Response): Promise<ByokError> {
  let code = "";
  let message = "";
  try {
    const body = (await response.json()) as {
      code?: unknown;
      error?: unknown;
      message?: unknown;
    };
    if (typeof body.code === "string") code = body.code;
    if (typeof body.message === "string") message = body.message;
    if (!message && typeof body.error === "string") message = body.error;
    if (!message && body.error && typeof body.error === "object") {
      const inner = body.error as { message?: unknown; type?: unknown };
      if (typeof inner.message === "string") message = inner.message;
      if (!code && typeof inner.type === "string") code = inner.type;
    }
    if (!code && typeof body.error === "string" && /^[a-z0-9_]+$/.test(body.error)) code = body.error;
  } catch {
  }
  if (!message) {
    message =
      code === "byok_disabled"
        ? "Bring your own key is not enabled for this organization."
        : response.status === 403
          ? "You do not have permission to do this."
          : `Request failed (${response.status})`;
  }
  return new ByokError(response.status, message, code);
}

function unwrapData<T>(body: unknown): T {
  if (body && typeof body === "object" && !Array.isArray(body) && "data" in body) {
    return (body as { data: T }).data;
  }
  return body as T;
}

async function request<T>(
  url: string,
  init: { method?: string; body?: unknown } = {},
): Promise<T> {
  const response = await fetchWithAuth(url, {
    method: init.method ?? "GET",
    ...(init.body !== undefined ? { body: JSON.stringify(init.body) } : {}),
  });
  if (!response.ok) throw await errorFrom(response);
  if (response.status === 204) return undefined as T;
  const text = await response.text();
  return unwrapData<T>(text ? JSON.parse(text) : undefined);
}

async function write<T>(url: string, method: string, body?: unknown): Promise<T> {
  const result = await request<T>(url, { method, body });
  notifyAdminWriteOccurred();
  return result;
}

const credentialUrl = (id: string) => `${CREDENTIALS}/${encodeURIComponent(id)}`;

export const byokService = {
  listCredentials: async (): Promise<CredentialList> => {
    const res = await request<CredentialList>(CREDENTIALS);
    return { ...res, credentials: res.credentials ?? [] };
  },
  discover: (kind: ProviderKind, apiKey: string, upstreamHeaders?: Record<string, string>) =>
    request<DiscoverResult>(`${CREDENTIALS}/discover`, {
      method: "POST",
      body: { kind, api_key: apiKey, upstream_headers: upstreamHeaders },
    }).then((res) => ({ ...res, models: res.models ?? [], client_defaults: res.client_defaults ?? {} })),
  createCredential: (input: CreateCredentialInput) =>
    write<CredentialDetail>(CREDENTIALS, "POST", input),
  getCredential: async (id: string): Promise<CredentialDetail> => {
    const res = await request<CredentialDetail>(credentialUrl(id));
    return { ...res, models: res.models ?? [], events: res.events ?? [], new_template_models: res.new_template_models ?? [], rotated_at: res.rotated_at ?? null, key_fingerprint: res.key_fingerprint ?? "" };
  },
  updateCredential: (id: string, input: UpdateCredentialInput) =>
    write<CredentialDetail>(credentialUrl(id), "PATCH", input),
  rotateCredential: (id: string, apiKey: string) =>
    write<CredentialDetail>(`${credentialUrl(id)}/rotate`, "POST", { api_key: apiKey }),
  testCredential: (id: string) =>
    request<TestResult>(`${credentialUrl(id)}/test`, { method: "POST" }),
  setCredentialModels: (id: string, models: ModelMapping[]) =>
    write<CredentialDetail | undefined>(`${credentialUrl(id)}/models`, "PUT", { models }),
  deleteCredential: (id: string) => write<void>(credentialUrl(id), "DELETE"),
  getSettings: () => request<ByokSettings>(`${CREDENTIALS}/settings`),
  setPrecedence: (precedence: Precedence) =>
    write<ByokSettings>(`${CREDENTIALS}/settings`, "PUT", { precedence }),
  listTemplates: async (): Promise<ByokTemplate[]> => {
    const res = await request<{ templates?: ByokTemplate[] }>(`${ADMIN}/byok-templates`);
    return res.templates ?? [];
  },

  listModelPrices: async (): Promise<ModelPriceList> => {
    const res = await request<ModelPriceList>(PRICES);
    return { ...res, models: res.models ?? [] };
  },
  previewPrice: (query: PricePreviewQuery) => {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== "") params.set(k, String(v));
    }
    return request<PricePreview>(`${PRICES}/preview?${params.toString()}`);
  },
  setModelPrice: (input: SetPriceInput) => write<unknown>(PRICES, "PUT", input),
  revertModelPrice: (model: string) =>
    write<void>(`${PRICES}?${new URLSearchParams({ model }).toString()}`, "DELETE"),
  bulkDiscount: (discountBps: number, kind?: ProviderKind) =>
    write<unknown>(`${PRICES}/bulk-discount`, "POST", {
      ...(kind ? { kind } : {}),
      discount_bps: discountBps,
    }),

  getUsage: async (days: number): Promise<ByokUsage> => {
    const res = await request<ByokUsage>(`${ADMIN}/byok/usage?days=${encodeURIComponent(String(days))}`);
    return {
      ...res,
      by_source: res.by_source ?? [],
      daily: res.daily ?? [],
      top_models: res.top_models ?? [],
      by_member: res.by_member ?? [],
    };
  },

  budgetUsage: async (): Promise<BudgetSplit[]> => {
    const res = await request<{ budgets?: BudgetSplit[] }>(`${ADMIN}/byok/budget-usage`);
    return res.budgets ?? [];
  },
  memberModels: async (): Promise<MemberProviderModels> => {
    const res = await request<MemberProviderModels>(`${API}v1/me/org-provider-models`);
    return { ...res, models: res.models ?? [] };
  },
};
