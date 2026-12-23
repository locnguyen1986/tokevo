import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const ADMIN = `${TOKEVO_API_BASE_URL}v1/admin`;

export type ByokProviderKind = "anthropic" | "openai" | "google";

export const BYOK_PROVIDER_KINDS: ByokProviderKind[] = ["anthropic", "openai", "google"];

export type ByokPrecedence = "org_first" | "org_only" | "platform_first";

export type ByokCredentialStatus = "active" | "disabled" | "invalid";

export interface ByokSettings {
  byok_enabled: boolean;
  precedence: ByokPrecedence;
  fee_bps: number;
  allow_fallback: boolean;
  allowed_kinds: string[];
}

export interface ByokCredential {
  id: string;
  kind: string;
  alias: string;
  secret_hint: string;
  upstream_header_names: string[];
  status: ByokCredentialStatus | string;
  invalid_reason?: string | null;
  last_error_code?: string | null;
  last_error_at?: string | null;
  last_used_at?: string | null;
  pinned: boolean;
  sort_order: number;
  template_version?: string;
  account_label?: string | null;
  models_enabled: number;
  models_total: number;
  requests_7d: number;
  created_by_email?: string | null;
  created_at: string;
}

export interface ByokOrganizationDetail {
  settings: ByokSettings;
  credentials: ByokCredential[];
}

export interface ByokOrganizationRow {
  id: number;
  name: string;
  byok_enabled: boolean;
  keys: number;
  invalid_keys: number;
  requests_7d: number;
  internal_value_usd: string;
  fee_bps: number;
  fallback_usd: string;
}

export interface ByokOverviewKpis {
  orgs_enabled: number;
  orgs_total: number;
  requests_7d: number;
  fallback_usd: string;
  fee_revenue_usd?: string;
}

export interface ByokOverview {
  organizations: ByokOrganizationRow[];
  kpis: ByokOverviewKpis;
}

export interface ByokSettingsPatch {
  fee_bps?: number;
  allow_fallback?: boolean;
  allowed_kinds?: string[];
}

export function unwrapData<T>(raw: unknown): T {
  if (raw && typeof raw === "object" && "data" in raw) {
    const inner = (raw as { data: unknown }).data;
    if (inner && typeof inner === "object") return inner as T;
  }
  return raw as T;
}

function num(v: unknown): number {
  const n = typeof v === "number" ? v : Number(v);
  return Number.isFinite(n) ? n : 0;
}

function dec(v: unknown): string {
  if (typeof v === "string" && v.trim() !== "") return v;
  if (typeof v === "number" && Number.isFinite(v)) return String(v);
  return "0";
}

function parseSettings(raw: unknown): ByokSettings {
  const s = (raw ?? {}) as Partial<ByokSettings>;
  return {
    byok_enabled: s.byok_enabled === true,
    precedence: s.precedence ?? "org_first",
    fee_bps: num(s.fee_bps),
    allow_fallback: s.allow_fallback !== false,
    allowed_kinds: Array.isArray(s.allowed_kinds) ? s.allowed_kinds.map(String) : [],
  };
}

export function parseOrganizationDetail(raw: unknown): ByokOrganizationDetail {
  const body = unwrapData<Partial<{ settings: unknown; credentials: unknown }>>(raw) ?? {};
  const creds = Array.isArray(body.credentials) ? (body.credentials as Partial<ByokCredential>[]) : [];
  return {
    settings: parseSettings(body.settings),
    credentials: creds.map((c) => ({
      ...(c as ByokCredential),
      id: String(c.id ?? ""),
      kind: String(c.kind ?? ""),
      alias: String(c.alias ?? ""),
      secret_hint: String(c.secret_hint ?? ""),
      upstream_header_names: Array.isArray(c.upstream_header_names) ? c.upstream_header_names.map(String) : [],
      status: c.status ?? "active",
      pinned: c.pinned === true,
      sort_order: num(c.sort_order),
      models_enabled: num(c.models_enabled),
      models_total: num(c.models_total),
      requests_7d: num(c.requests_7d),
      created_at: String(c.created_at ?? ""),
    })),
  };
}

export function parseOverview(raw: unknown): ByokOverview {
  const body = unwrapData<Partial<{ organizations: unknown; kpis: unknown }>>(raw) ?? {};
  const rows = Array.isArray(body.organizations) ? (body.organizations as Partial<ByokOrganizationRow>[]) : [];
  const k = (body.kpis ?? {}) as Partial<ByokOverviewKpis>;
  return {
    organizations: rows.map((o) => ({
      id: num(o.id),
      name: String(o.name ?? ""),
      byok_enabled: o.byok_enabled === true,
      keys: num(o.keys),
      invalid_keys: num(o.invalid_keys),
      requests_7d: num(o.requests_7d),
      internal_value_usd: dec(o.internal_value_usd),
      fee_bps: num(o.fee_bps),
      fallback_usd: dec(o.fallback_usd),
    })),
    kpis: {
      orgs_enabled: num(k.orgs_enabled),
      orgs_total: num(k.orgs_total),
      requests_7d: num(k.requests_7d),
      fallback_usd: dec(k.fallback_usd),
      ...(k.fee_revenue_usd !== undefined && k.fee_revenue_usd !== null
        ? { fee_revenue_usd: dec(k.fee_revenue_usd) }
        : {}),
    },
  };
}

export const MAX_FEE_BPS = 10_000;

export function bpsToPercentInput(bps: number): string {
  if (!Number.isFinite(bps)) return "0";
  const whole = Math.trunc(bps / 100);
  const frac = Math.abs(Math.round(bps) % 100);
  if (frac === 0) return String(whole);
  return `${whole}.${String(frac).padStart(2, "0").replace(/0$/, "")}`;
}

export function formatFeeBps(bps: number): string {
  return `${bpsToPercentInput(bps)}%`;
}

export const byokAdminService = {
  overview: async (): Promise<ByokOverview> =>
    parseOverview(await fetchJsonWithAuth<unknown>(`${ADMIN}/byok/organizations`)),

  getOrganization: async (orgId: number): Promise<ByokOrganizationDetail> =>
    parseOrganizationDetail(await fetchJsonWithAuth<unknown>(`${ADMIN}/organizations/${orgId}/byok`)),

  updateOrganization: async (orgId: number, patch: ByokSettingsPatch): Promise<unknown> => {
    if (patch.fee_bps !== undefined) {
      if (!Number.isInteger(patch.fee_bps) || patch.fee_bps < 0 || patch.fee_bps > MAX_FEE_BPS) {
        throw new Error("The platform fee must be between 0% and 100%.");
      }
    }
    return fetchJsonWithAuth<unknown>(`${ADMIN}/organizations/${orgId}/byok`, {
      method: "PUT",
      body: JSON.stringify(patch),
    });
  },

  deleteCredential: async (orgId: number, credentialId: string): Promise<unknown> =>
    fetchJsonWithAuth<unknown>(`${ADMIN}/organizations/${orgId}/byok/credentials/${encodeURIComponent(credentialId)}`, {
      method: "DELETE",
    }),
};
