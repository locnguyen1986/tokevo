import { ApiError, fetchJsonWithAuth } from "@tokevo/session/api-client";
import { INPUT_UNIT, OUTPUT_UNIT, type FoundModel, type PriceLine } from "@/components/setup/setup-model";

declare const TOKEVO_API_BASE_URL: string;

const PROVIDERS = `${TOKEVO_API_BASE_URL}v1/admin/providers`;
const PROVIDER_MODELS = `${TOKEVO_API_BASE_URL}v1/admin/models/provider-models`;
const MANAGE = `${TOKEVO_API_BASE_URL}v1/admin/models/manage`;
const REASON = "Added from the setup page";
const MANUAL_MODEL_IDS = "manual_model_ids";

export interface ProviderDraft {
  vendor: string;
  name: string;
  autoName?: boolean;
  baseUrl: string;
  apiKey: string;
  headers: Record<string, string>;
  modelIds: string[];
}

export interface ExistingProvider {
  id: string;
  internal_id?: number | string;
  name: string;
  vendor: string;
  base_url: string;
  metadata?: Record<string, string>;
  active?: boolean;
  category?: string;
}

export type ProviderSource = { draft: ProviderDraft; existing?: ExistingProvider } | { draft?: undefined; existing: ExistingProvider };

export interface SaveResult {
  saved: string[];
  refused: { id: string; message: string }[];
  unchecked: string[];
}

export interface ModelGroup {
  id: string;
  change: "added" | "kept" | "not_possible";
  models: string[];
  reason?: string;
}

export interface InsightsSetup {
  writer: string;
  writer_change: "added" | "kept" | "not_possible";
  reason?: string;
  insights: boolean;
  summaries: boolean;
}

interface ModelChoice {
  id: string;
  lines: PriceLine[];
}

interface Pricing {
  lines?: PriceLine[] | null;
}
interface PreviewRow {
  provider_original_model_id: string;
  model_display_name?: string;
  pricing?: Pricing;
  reference_pricing?: Pricing;
  reference_pricing_source?: string;
  suggested?: boolean;
  recommended?: boolean;
  left_out?: string;
}
interface OfferingRow {
  id: string;
  provider_id: string;
  provider_original_model_id: string;
  model_public_id: string;
  pricing?: Pricing;
  active?: boolean;
}
function rows<T>(answer: unknown, key: string): T[] {
  if (Array.isArray(answer)) return answer as T[];
  const object = (answer ?? {}) as Record<string, unknown>;
  const list = object.data ?? object[key];
  return Array.isArray(list) ? (list as T[]) : [];
}

const LIMIT_WAITS_MS = [2_000, 4_000, 8_000, 16_000, 30_000];

async function request<T>(url: string, init?: { method: string; body: string }): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await fetchJsonWithAuth<T>(url, init);
    } catch (error) {
      if (!(error instanceof ApiError) || error.status !== 429 || attempt === LIMIT_WAITS_MS.length) throw error;
      await new Promise((resolve) => setTimeout(resolve, LIMIT_WAITS_MS[attempt]));
    }
  }
}

const get = (url: string) => request<unknown>(url);
const send = <T = unknown>(method: "POST" | "PATCH", url: string, body: unknown) =>
  request<T>(url, { method, body: JSON.stringify(body) });

const trimSlash = (url: string) => url.replace(/\/+$/, "");

function knownLines(pricing: Pricing | undefined): PriceLine[] | null {
  const lines = pricing?.lines ?? [];
  const amount = (unit: string) => lines.find((line) => line.unit === unit)?.amount_micro_usd;
  const input = amount(INPUT_UNIT);
  const output = amount(OUTPUT_UNIT);
  return input === undefined || output === undefined || (input === 0 && output === 0) ? null : lines;
}

async function listProviders(): Promise<ExistingProvider[]> {
  return rows<ExistingProvider>(await get(PROVIDERS), "providers");
}

export function existingFor(draft: Pick<ProviderDraft, "vendor" | "name" | "autoName" | "baseUrl">, providers: ExistingProvider[]): ExistingProvider | undefined {
  const sameAddress = (provider: ExistingProvider) => trimSlash(provider.base_url ?? "") === trimSlash(draft.baseUrl);
  if (draft.vendor !== "custom") {
    const provider = providers.find((candidate) => candidate.vendor?.toLowerCase() === draft.vendor);
    if (provider && !sameAddress(provider)) {
      throw new Error(`${provider.name} is already set up with the address ${provider.base_url}. To add a second one, turn on Advanced and choose “Something else”.`);
    }
    return provider;
  }
  const provider = providers.find((candidate) => candidate.vendor?.toLowerCase() === "custom" && sameAddress(candidate));
  if (!provider && !draft.autoName && providers.some((candidate) => candidate.name === draft.name)) {
    throw new Error(`Another provider is already named ${draft.name}. Choose a different name.`);
  }
  return provider;
}

function freeName(draft: ProviderDraft, providers: ExistingProvider[]): string {
  const taken = new Set(providers.map((provider) => provider.name));
  let name = draft.name;
  for (let n = 2; draft.autoName && taken.has(name); n++) name = `${draft.name} (${n})`;
  return name;
}

function body(draft: ProviderDraft, selected: string[] | undefined) {
  return {
    name: draft.name,
    vendor: draft.vendor,
    base_url: draft.baseUrl,
    api_key: draft.apiKey,
    active: true,
    category: "llm",
    auto_enable_new_models: true,
    ...(selected ? { selected_model_ids: selected } : {}),
    ...(Object.keys(draft.headers).length > 0 ? { upstream_headers: draft.headers } : {}),
    ...(draft.modelIds.length > 0 ? { metadata: { [MANUAL_MODEL_IDS]: draft.modelIds.join(",") } } : {}),
  };
}

async function describe(answer: unknown, existing: ExistingProvider | undefined): Promise<FoundModel[]> {
  const inUse = new Map((existing ? await offerings(existing.id) : [])
    .filter((row) => row.active && row.pricing?.lines?.length)
    .map((row) => [row.provider_original_model_id, row.pricing?.lines ?? null]));
  return rows<PreviewRow>(answer, "models").map((row): FoundModel => {
    const id = row.provider_original_model_id;
    const own = knownLines(row.pricing);
    const listed = own ?? knownLines(row.reference_pricing);
    const about = { id, name: row.model_display_name || id, suggested: row.suggested === true, recommended: row.recommended === true, leftOut: row.left_out };
    const current = inUse.get(id);
    if (current) return { ...about, lines: current, priceSource: "current", listed };
    return { ...about, lines: listed, priceSource: own ? "provider" : !listed ? "none" : row.reference_pricing_source === "provider" ? "provider" : "public_list" };
  });
}

export async function findModels(draft: ProviderDraft): Promise<{ models: FoundModel[]; existing?: ExistingProvider }> {
  const existing = existingFor(draft, await listProviders());
  const answer = await send("POST", `${PROVIDERS}/preview-models`, body(draft, undefined));
  return { models: await describe(answer, existing), existing };
}

export async function findMoreModels(): Promise<{ found: { existing: ExistingProvider; models: FoundModel[] }[]; failed: string[] }> {
  const providers = (await listProviders()).filter((provider) =>
    provider.active !== false && (provider.category ?? "llm") === "llm" && provider.vendor !== "jev" && Boolean(provider.base_url) && !/:18876\//.test(provider.base_url));
  const failed: string[] = [];
  const found = await Promise.all(providers.map(async (existing) => {
    try {
      return { existing, models: await describe(await send("POST", `${PROVIDERS}/${encodeURIComponent(existing.id)}/models/preview`, {}), existing) };
    } catch {
      failed.push(existing.name);
      return null;
    }
  }));
  return { found: found.filter((entry) => entry !== null), failed };
}

const CHECKED_AT_ONCE = 6;
const SAVED_AT_ONCE = 10;

async function checkModels(source: ProviderSource, ids: string[], onProgress: (done: number) => void): Promise<Map<string, { result: string; message?: string }>> {
  const url = source.draft ? `${PROVIDERS}/check-models` : `${PROVIDERS}/${encodeURIComponent(source.existing.id)}/models/check`;
  const results = new Map<string, { result: string; message?: string }>();
  for (let start = 0; start < ids.length; start += CHECKED_AT_ONCE) {
    const model_ids = ids.slice(start, start + CHECKED_AT_ONCE);
    const answer = await send("POST", url, { model_ids, ...(source.draft ? { provider: body(source.draft, undefined) } : {}) });
    for (const row of rows<{ model_id: string; result: string; message?: string }>(answer, "data")) results.set(row.model_id, row);
    onProgress(start + model_ids.length);
  }
  return results;
}

export async function setUpRouting(): Promise<ModelGroup[]> {
  return rows<ModelGroup>(await send("POST", `${TOKEVO_API_BASE_URL}v1/admin/models/routing-setup`, {}), "groups");
}

export const setUpInsights = (organizationId: number, summaries: boolean) =>
  send<InsightsSetup>("POST", `${TOKEVO_API_BASE_URL}v1/admin/organizations/${organizationId}/insights-setup`, { summaries });

async function saveProvider(draft: ProviderDraft, selected: string[]): Promise<string> {
  const providers = await listProviders();
  const existing = existingFor(draft, providers);
  if (!existing) {
    const created = await send<{ id?: string; data?: { id?: string } }>("POST", PROVIDERS, body({ ...draft, name: freeName(draft, providers) }, selected));
    const id = created.id ?? created.data?.id;
    if (!id) throw new Error("The provider was saved, but the server did not return its id. Save again to finish.");
    return id;
  }
  const typed = [...new Set([...(existing.metadata?.[MANUAL_MODEL_IDS] ?? "").split(",").filter(Boolean), ...draft.modelIds])];
  const change = {
    ...(draft.apiKey ? { api_key: draft.apiKey } : {}),
    ...(Object.keys(draft.headers).length > 0 ? { upstream_headers: draft.headers } : {}),
    ...(draft.modelIds.length > 0 ? { metadata: { ...existing.metadata, [MANUAL_MODEL_IDS]: typed.join(",") } } : {}),
  };
  if (Object.keys(change).length > 0) await send("PATCH", `${PROVIDERS}/${encodeURIComponent(existing.id)}`, change);
  await send("POST", `${PROVIDERS}/${encodeURIComponent(existing.id)}/sync`, { auto_enable_new_models: true, selected_model_ids: selected });
  return existing.id;
}

const PAGE = 100;

async function offerings(providerId: string): Promise<OfferingRow[]> {
  const all: OfferingRow[] = [];
  for (;;) {
    const query = new URLSearchParams({ provider_id: providerId, order: "asc", limit: String(PAGE), offset: String(all.length) });
    const page = rows<OfferingRow>(await get(`${PROVIDER_MODELS}?${query}`), "data");
    all.push(...page);
    if (page.length < PAGE) return all;
  }
}

async function publish(providerId: string, choices: ModelChoice[]): Promise<{ model_id: string; public_id?: string; error?: string }[]> {
  const internalId = (await listProviders()).find((provider) => provider.id === providerId)?.internal_id;
  const models = choices.map((choice) => ({ model_id: choice.id, price: { lines: choice.lines } }));
  return rows(await send("POST", `${MANAGE}/publish`, { provider_id: internalId, models, reason: REASON }), "data");
}

async function connect(source: ProviderSource, selected: string[]): Promise<string> {
  if (source.draft) return saveProvider(source.draft, selected);
  await send("POST", `${PROVIDERS}/${encodeURIComponent(source.existing.id)}/sync`, { auto_enable_new_models: true, selected_model_ids: selected });
  return source.existing.id;
}

export async function saveModels(
  source: ProviderSource,
  chosen: (ModelChoice & { inUse?: boolean })[],
  onProgress: (stage: "testing" | "saving", done: number, total: number) => void,
): Promise<SaveResult> {
  const untested = chosen.filter((choice) => !choice.inUse).map((choice) => choice.id);
  onProgress("testing", 0, untested.length);
  const checks = await checkModels(source, untested, (done) => onProgress("testing", done, untested.length));
  const choices = chosen.filter((choice) => checks.get(choice.id)?.result !== "refused");
  const refused = untested.filter((id) => checks.get(id)?.result === "refused").map((id) => ({ id, message: checks.get(id)?.message ?? "" }));
  const unchecked = untested.filter((id) => checks.get(id)?.result === "unknown");
  if (choices.length === 0) {
    throw new Error(`None of these models answered. ${refused[0]?.message ?? ""} Nothing was saved.`.replace(/ {2}/g, " "));
  }
  onProgress("saving", 0, choices.length);
  const providerId = await connect(source, choices.map((choice) => choice.id));
  const saved: string[] = [];
  for (let start = 0; start < choices.length; start += SAVED_AT_ONCE) {
    for (const row of await publish(providerId, choices.slice(start, start + SAVED_AT_ONCE))) {
      if (row.public_id) saved.push(row.public_id);
      else refused.push({ id: row.model_id, message: row.error ?? "" });
    }
    onProgress("saving", Math.min(start + SAVED_AT_ONCE, choices.length), choices.length);
  }
  if (saved.length === 0) throw new Error(`The models could not be saved. ${refused[0]?.message ?? ""}`);
  return { saved, refused, unchecked };
}
