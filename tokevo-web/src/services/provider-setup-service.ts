import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { INPUT_UNIT, OUTPUT_UNIT, samePrice, type FoundModel, type PriceLine } from "@/components/setup/setup-model";

// Adds a model provider with its prices from the customer app's setup page.
// These are platform administration calls (admin.models.manage): the page
// shows them only to a platform administrator and the gateway authorizes each
// one. The sequence is the one `tokevo admin provider add` runs
// (tokevo-cli/src/lite/admin.rs); every step can be repeated, so a failure in
// the middle is resolved by saving again.

declare const TOKEVO_API_BASE_URL: string;

const PROVIDERS = `${TOKEVO_API_BASE_URL}v1/admin/providers`;
const PROVIDER_MODELS = `${TOKEVO_API_BASE_URL}v1/admin/models/provider-models`;
const MANAGE = `${TOKEVO_API_BASE_URL}v1/admin/models/manage`;
const REASON = "Added from the setup page";
const MANUAL_MODEL_IDS = "manual_model_ids";

export interface ProviderDraft {
  vendor: string;
  name: string;
  /** The page chose the name, so a taken one gets a number instead of a refusal. */
  autoName?: boolean;
  baseUrl: string;
  apiKey: string;
  headers: Record<string, string>;
  /** Ids typed by hand, for a provider that does not list them. */
  modelIds: string[];
}

export interface ExistingProvider {
  id: string;
  internal_id?: number | string;
  name: string;
  vendor: string;
  base_url: string;
  metadata?: Record<string, string>;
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
}
interface OfferingRow {
  id: string;
  provider_id: string;
  provider_original_model_id: string;
  model_public_id: string;
  pricing?: Pricing;
  active?: boolean;
}
interface ManagedOffering {
  id: number;
  public_id: string;
  active: boolean;
  cost?: { price?: Pricing | null; source?: string } | null;
}
interface ManagedDetail {
  model: { id: number; public_id?: string; lifecycle?: string };
  offerings?: ManagedOffering[] | null;
}

function rows<T>(answer: unknown, key: string): T[] {
  if (Array.isArray(answer)) return answer as T[];
  const object = (answer ?? {}) as Record<string, unknown>;
  const list = object.data ?? object[key];
  return Array.isArray(list) ? (list as T[]) : [];
}

const get = (url: string) => fetchJsonWithAuth<unknown>(url);
const send = <T = unknown>(method: "POST" | "PATCH", url: string, body: unknown) =>
  fetchJsonWithAuth<T>(url, { method, body: JSON.stringify(body) });

const trimSlash = (url: string) => url.replace(/\/+$/, "");

/** Zero for both input and output in a provider's list means "not stated" as often as "free". */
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

/**
 * The provider a draft would update instead of adding another one: Tokevo
 * keeps one provider per named vendor, and one per address for the rest.
 * Throws when the draft contradicts it.
 */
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

/** Asks the provider what it serves. Nothing is saved. */
export async function findModels(draft: ProviderDraft): Promise<{ models: FoundModel[]; existing?: ExistingProvider }> {
  const existing = existingFor(draft, await listProviders());
  const answer = await send("POST", `${PROVIDERS}/preview-models`, body(draft, undefined));
  // A model already in use starts from the price it has, never from a fresh
  // suggestion: saving again must not change what people are charged.
  const inUse = new Map((existing ? await offerings(existing.id) : [])
    .filter((row) => row.active && row.pricing?.lines?.length)
    .map((row) => [row.provider_original_model_id, row.pricing?.lines ?? null]));
  const models = rows<PreviewRow>(answer, "models").map((row): FoundModel => {
    const id = row.provider_original_model_id;
    const current = inUse.get(id);
    const suggested = row.suggested === true;
    if (current) return { id, name: row.model_display_name || id, lines: current, priceSource: "current", suggested };
    const own = knownLines(row.pricing);
    const reference = own ? null : knownLines(row.reference_pricing);
    return {
      id,
      name: row.model_display_name || id,
      suggested,
      lines: own ?? reference,
      priceSource: own ? "provider" : !reference ? "none" : row.reference_pricing_source === "provider" ? "provider" : "public_list",
    };
  });
  return { models, existing };
}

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
    // An empty key keeps the stored one.
    ...(draft.apiKey ? { api_key: draft.apiKey } : {}),
    ...(Object.keys(draft.headers).length > 0 ? { upstream_headers: draft.headers } : {}),
    // The whole map is replaced, so the rest of it is sent back as it was.
    ...(draft.modelIds.length > 0 ? { metadata: { ...existing.metadata, [MANUAL_MODEL_IDS]: typed.join(",") } } : {}),
  };
  if (Object.keys(change).length > 0) await send("PATCH", `${PROVIDERS}/${encodeURIComponent(existing.id)}`, change);
  await send("POST", `${PROVIDERS}/${encodeURIComponent(existing.id)}/sync`, { auto_enable_new_models: true, selected_model_ids: selected });
  return existing.id;
}

const PAGE = 100;

/** Every offering of a provider: the list answers 20 rows unless asked for more. */
async function offerings(providerId: string): Promise<OfferingRow[]> {
  const all: OfferingRow[] = [];
  for (;;) {
    const query = new URLSearchParams({ provider_id: providerId, order: "asc", limit: String(PAGE), offset: String(all.length) });
    const page = rows<OfferingRow>(await get(`${PROVIDER_MODELS}?${query}`), "data");
    all.push(...page);
    if (page.length < PAGE) return all;
  }
}

const detailOf = (modelId: number) => fetchJsonWithAuth<ManagedDetail>(`${MANAGE}/models/${modelId}`);
const search = async (publicId: string) =>
  rows<{ id: number; public_id?: string }>(await get(`${MANAGE}/models?${new URLSearchParams({ q: publicId })}`), "models");

/**
 * An install that syncs into the Discovery inbox serves nothing new until it
 * is published: put each chosen model without an offering into the catalog,
 * switched off. priceAndEnable then prices it and makes it live.
 */
async function publishDiscovered(providerId: string, choices: ModelChoice[]): Promise<void> {
  const known = new Set((await offerings(providerId)).map((row) => row.provider_original_model_id));
  const missing = choices.filter((choice) => !known.has(choice.id));
  if (missing.length === 0) return;
  const internalId = (await listProviders()).find((provider) => provider.id === providerId)?.internal_id;
  const inbox = rows<{ id: number; upstream_model_id: string; suggested_model_public_id?: string }>(
    await get(`${MANAGE}/discovery?${new URLSearchParams({ view: "new", provider_id: String(internalId ?? "") })}`), "data");
  for (const choice of missing) {
    const found = inbox.find((row) => row.upstream_model_id === choice.id);
    if (!found) throw new Error(`Tokevo did not find ${choice.id} in the provider’s list any more. Go back and find models again.`);
    const publicId = found.suggested_model_public_id || choice.id;
    const model = (await search(publicId)).find((row) => row.public_id === publicId)
      ?? await send<{ id: number }>("POST", `${MANAGE}/models`, { public_id: publicId, discovered_model_id: found.id, default_price: { lines: choice.lines }, reason: REASON });
    await send("POST", `${MANAGE}/models/${model.id}/offerings`, { discovered_model_id: found.id, active: false, reason: REASON });
  }
}

async function priceAndEnable(row: OfferingRow, lines: PriceLine[]): Promise<void> {
  let target: { model: ManagedDetail["model"]; offering: ManagedOffering } | undefined;
  for (const candidate of await search(row.model_public_id)) {
    const detail = await detailOf(candidate.id);
    const offering = detail.offerings?.find((item) => item.public_id === row.id);
    if (offering) {
      target = { model: detail.model, offering };
      break;
    }
  }
  if (!target) throw new Error(`${row.model_public_id} is not in the model catalog yet. Save again to finish.`);
  const { model, offering } = target;
  const before = row.pricing?.lines;
  const changed = !samePrice(before, lines);
  if (changed) {
    await send("POST", `${MANAGE}/models/${model.id}/prices`, { offering_id: offering.id, price: { lines }, reason: REASON });
  }
  // What the provider charges is the same price, unless the provider reported
  // its own cost or an administrator set one. Read after pricing: on an
  // install without versioned prices the cost follows the price.
  const cost = (await detailOf(model.id)).offerings?.find((item) => item.id === offering.id)?.cost;
  const uncosted = !cost?.price && !offering.active;
  const follows = changed && cost?.source !== "synced" && Boolean(before?.length) && samePrice(cost?.price?.lines, before);
  if (uncosted || follows) {
    await send("POST", `${MANAGE}/offerings/${offering.id}/costs`, { price: { lines }, reason: REASON });
  }
  if (!offering.active) await send("PATCH", `${MANAGE}/offerings/${offering.id}`, { active: true, reason: REASON });
  if (model.lifecycle && model.lifecycle !== "live") {
    await send("POST", `${MANAGE}/models/${model.id}/lifecycle`, { to: "live", reason: REASON });
  }
}

/** Saves the provider, prices the chosen models and switches them on. Returns their public ids. */
export async function saveModels(draft: ProviderDraft, choices: ModelChoice[], onProgress: (done: number) => void): Promise<string[]> {
  const providerId = await saveProvider(draft, choices.map((choice) => choice.id));
  await publishDiscovered(providerId, choices);
  const saved = await offerings(providerId);
  let done = 0;
  for (const choice of choices) {
    const row = saved.find((candidate) => candidate.provider_original_model_id === choice.id);
    if (!row) throw new Error(`${choice.id} is not in the model catalog yet. Save again to finish.`);
    await priceAndEnable(row, choice.lines);
    onProgress(++done);
  }
  // A price that did not take would be reported at an invented rate.
  const after = await offerings(providerId);
  return choices.map((choice) => {
    const row = after.find((candidate) => candidate.provider_original_model_id === choice.id);
    if (!row || !samePrice(row.pricing?.lines, choice.lines)) throw new Error(`${choice.id} did not take its price. Set it in the platform console under Models.`);
    return row.model_public_id;
  });
}
