type Unit = PriceLine["unit"];

interface UnitInfo {
  label: string;
  scale: 3 | 6;
  basis: string;
}

const UNITS: Record<Unit, UnitInfo> = {
  per_1k_prompt_tokens: { label: "Input", scale: 3, basis: " / 1M" },
  per_1k_completion_tokens: { label: "Output", scale: 3, basis: " / 1M" },
  per_1k_cache_creation_tokens: { label: "Cache write", scale: 3, basis: " / 1M" },
  per_1k_cache_creation_1h_tokens: { label: "Cache write (1h)", scale: 3, basis: " / 1M" },
  per_1k_cache_read_tokens: { label: "Cache read", scale: 3, basis: " / 1M" },
  per_1k_audio_input_tokens: { label: "Audio input", scale: 3, basis: " / 1M" },
  per_1k_audio_output_tokens: { label: "Audio output", scale: 3, basis: " / 1M" },
  per_1k_audio_cache_read_tokens: { label: "Audio cache read", scale: 3, basis: " / 1M" },
  per_1k_image_input_tokens: { label: "Image input", scale: 3, basis: " / 1M" },
  per_1k_image_cache_read_tokens: { label: "Image cache read", scale: 3, basis: " / 1M" },
  per_1k_audio_input_seconds: { label: "Audio input seconds", scale: 3, basis: " / 1M s" },
  per_request: { label: "Per request", scale: 6, basis: "" },
  per_image: { label: "Per image", scale: 6, basis: "" },
  per_web_search: { label: "Per web search", scale: 6, basis: "" },
  per_internal_reasoning: { label: "Internal reasoning", scale: 6, basis: "" },
};

export const PRICE_UNITS: readonly Unit[] = Object.keys(UNITS) as Unit[];

export function unitLabel(unit: Unit): string {
  return UNITS[unit]?.label ?? unit;
}

export function unitBasis(unit: Unit): string {
  const info = UNITS[unit];
  if (!info) return "USD";
  if (info.scale === 6) return "USD each";
  return unit === "per_1k_audio_input_seconds" ? "USD / 1M seconds" : "USD / 1M tokens";
}

function scaleOf(unit: Unit): 3 | 6 {
  return UNITS[unit]?.scale ?? 3;
}

export function microToDisplay(unit: Unit, amount: number): string {
  const scale = scaleOf(unit);
  const digits = String(Math.trunc(Math.abs(amount))).padStart(scale + 1, "0");
  const whole = digits.slice(0, -scale);
  const fraction = digits.slice(-scale).replace(/0+$/, "").padEnd(2, "0");
  return `${amount < 0 ? "-" : ""}${whole}.${fraction}`;
}

export function displayToMicro(unit: Unit, text: string): number | null {
  const scale = scaleOf(unit);
  const match = /^(\d*)(?:\.(\d*))?$/.exec(text.trim());
  if (!match) return null;
  const whole = match[1] ?? "";
  const fraction = match[2] ?? "";
  if (whole === "" && fraction === "") return null;
  if (fraction.length > scale) return null;
  const value = Number(`${whole || "0"}${fraction.padEnd(scale, "0")}`);
  return Number.isSafeInteger(value) ? value : null;
}

function amountText(unit: Unit, amount: number): string {
  return `$${microToDisplay(unit, amount)}${UNITS[unit]?.basis ?? ""}`;
}

export function formatUnitPrice(l: PriceLine): string {
  return `${unitLabel(l.unit)} ${amountText(l.unit, l.amount_micro_usd)}`;
}

export function priceLines(p: CatalogPricing | null | undefined): PriceLine[] {
  return p?.lines ?? [];
}

export function summarisePrice(p: CatalogPricing | null | undefined): string {
  const lines = priceLines(p);
  if (lines.length === 0) return "Not priced";
  return lines.map(formatUnitPrice).join(" · ");
}

function unitAmounts(p: CatalogPricing | null | undefined): Map<Unit, number> {
  const out = new Map<Unit, number>();
  for (const l of priceLines(p)) {
    const prior = out.get(l.unit);
    if (prior === undefined || l.amount_micro_usd > prior) out.set(l.unit, l.amount_micro_usd);
  }
  return out;
}

export function pricesEqual(a: CatalogPricing | null | undefined, b: CatalogPricing | null | undefined): boolean {
  const x = unitAmounts(a);
  const y = unitAmounts(b);
  if (x.size !== y.size) return false;
  for (const [unit, amount] of x) {
    if (y.get(unit) !== amount) return false;
  }
  return true;
}

export interface PriceDraftRow {
  unit: Unit;
  amount: string;
}

export function priceDraftFromPricing(p: CatalogPricing | null | undefined): PriceDraftRow[] {
  return priceLines(p).map((l) => ({ unit: l.unit, amount: microToDisplay(l.unit, l.amount_micro_usd) }));
}

export function emptyPriceDraft(): PriceDraftRow[] {
  return [
    { unit: "per_1k_prompt_tokens", amount: "" },
    { unit: "per_1k_completion_tokens", amount: "" },
  ];
}

export function pricingFromDraft(rows: PriceDraftRow[]): { pricing: CatalogPricing; errors: string[] } {
  const errors: string[] = [];
  const lines: PriceLine[] = [];
  const seen = new Set<Unit>();
  if (rows.length === 0) errors.push("A price needs at least one line.");
  for (const row of rows) {
    if (seen.has(row.unit)) {
      errors.push(`${unitLabel(row.unit)} is listed twice.`);
      continue;
    }
    seen.add(row.unit);
    const amount = displayToMicro(row.unit, row.amount);
    if (amount === null) {
      errors.push(
        `${unitLabel(row.unit)}: enter a non-negative amount with at most ${scaleOf(row.unit)} decimal places.`,
      );
      continue;
    }
    lines.push({ unit: row.unit, amount_micro_usd: amount, currency: "USD" });
  }
  return { pricing: { lines }, errors };
}

export interface GoLiveInput {
  hasDefaultSell: boolean;
  offerings: CatalogOffering[];
}

export interface GoLiveState {
  ready: boolean;
  blocks: string[];
  warnings: string[];
}

export function goLiveState(input: GoLiveInput): GoLiveState {
  const blocks: string[] = [];
  const warnings: string[] = [];
  if (!input.hasDefaultSell) blocks.push("The model has no default sell price.");
  const eligible = input.offerings.filter((o) => o.eligible);
  if (eligible.length === 0) {
    blocks.push("No offering is eligible: an offering must be active, not paused and on an active provider.");
  }
  for (const o of eligible) {
    const name = `Offering ${o.id} (${o.upstream_model_id})`;
    if (o.sell.source === "none" || priceLines(o.sell.price).length === 0) {
      blocks.push(`${name} has no sell price.`);
      continue;
    }
    if (o.cost.source === "none") continue;
    const sell = unitAmounts(o.sell.price);
    const cost = unitAmounts(o.cost.price);
    for (const [unit, costAmount] of cost) {
      const sellAmount = sell.get(unit);
      if (sellAmount === undefined) {
        blocks.push(`${name} costs ${unitLabel(unit)}, which its sell price does not price.`);
      } else if (sellAmount < costAmount) {
        warnings.push(
          `${name} sells ${unitLabel(unit)} at ${amountText(unit, sellAmount)}, below its cost of ${amountText(unit, costAmount)}.`,
        );
      }
    }
  }
  return { ready: blocks.length === 0, blocks, warnings };
}

export function canTransition(from: CatalogLifecycle, to: CatalogLifecycle): boolean {
  return (
    (from === "draft" && to === "live") ||
    (from === "live" && to === "retired") ||
    (from === "retired" && to === "live")
  );
}

export interface LifecycleAction {
  to: CatalogLifecycle;
  label: string;
  description: string;
}

export function lifecycleActions(from: CatalogLifecycle): LifecycleAction[] {
  switch (from) {
    case "draft":
      return [
        {
          to: "live",
          label: "Go live",
          description: "Mark the model live: it is listed and served, and its public id is fixed from then on.",
        },
      ];
    case "live":
      return [
        {
          to: "retired",
          label: "Retire",
          description: "Stop listing and serving the model. Its prices and offerings are kept.",
        },
      ];
    case "retired":
      return [
        {
          to: "live",
          label: "Return to live",
          description: "List and serve the model again. The go-live checklist runs again first.",
        },
      ];
  }
}

export function moveOffering(ids: number[], index: number, direction: -1 | 1): number[] {
  const target = index + direction;
  if (index < 0 || index >= ids.length || target < 0 || target >= ids.length) return ids;
  const next = [...ids];
  [next[index], next[target]] = [next[target], next[index]];
  return next;
}

export function isPermutation(ids: number[], offerings: CatalogOffering[]): boolean {
  if (ids.length !== offerings.length) return false;
  const wanted = new Set(offerings.map((o) => o.id));
  const seen = new Set<number>();
  for (const id of ids) {
    if (!wanted.has(id) || seen.has(id)) return false;
    seen.add(id);
  }
  return true;
}

export function firstServing(ids: number[], offerings: CatalogOffering[]): CatalogOffering | null {
  const byId = new Map(offerings.map((o) => [o.id, o]));
  for (const id of ids) {
    const o = byId.get(id);
    if (o?.eligible) return o;
  }
  return null;
}

export interface OrderDifference {
  before: CatalogOffering | null;
  after: CatalogOffering | null;
  orderChanged: boolean;
  firstChanged: boolean;
  priceChanged: boolean;
}

export function orderDifference(offerings: CatalogOffering[], nextIds: number[]): OrderDifference {
  const current = offerings.map((o) => o.id);
  const before = firstServing(current, offerings);
  const after = firstServing(nextIds, offerings);
  return {
    before,
    after,
    orderChanged: current.length !== nextIds.length || current.some((id, i) => id !== nextIds[i]),
    firstChanged: (before?.id ?? null) !== (after?.id ?? null),
    priceChanged: !pricesEqual(before?.sell.price ?? null, after?.sell.price ?? null),
  };
}

export function previewHeadline(
  differenceUsd: string,
  unrated: readonly Unit[] | null | undefined,
): string {
  const partial = unrated && unrated.length > 0 ? ` (partial — excludes ${unrated.map(unitLabel).join(", ")})` : "";
  return `Last 30 days at the proposed price${partial}: ${signedUsd(differenceUsd)}`;
}

export function unratedUnitsNote(units: readonly Unit[] | null | undefined): string | null {
  if (!units || units.length === 0) return null;
  return `Not included: ${units.map(unitLabel).join(", ")} — the stored usage cannot price these.`;
}

export function previewExclusionNotes(preview: {
  voice_rows?: number | null;
  unrateable_rows?: number | null;
  unreported_rows?: number | null;
  unknown_dialect_rows?: number | null;
}): string[] {
  const notes: string[] = [];
  const voice = preview.voice_rows ?? 0;
  if (voice > 0) {
    notes.push(
      `${voice.toLocaleString()} voice ${voice === 1 ? "request" : "requests"} excluded: Realtime and speech token counts are not stored by class, so they cannot be re-rated.`,
    );
  }
  const unrateable = preview.unrateable_rows ?? 0;
  if (unrateable > 0) {
    notes.push(
      `${unrateable.toLocaleString()} ${unrateable === 1 ? "request" : "requests"} excluded: ${unrateable === 1 ? "its" : "their"} stored token counts cannot be re-rated.`,
    );
  }
  const unreported = preview.unreported_rows ?? 0;
  if (unreported > 0) {
    notes.push(
      `${unreported.toLocaleString()} ${unreported === 1 ? "request" : "requests"} excluded: the provider reported no usage, so settlement charged nothing for ${unreported === 1 ? "it" : "them"}.`,
    );
  }
  const unknown = preview.unknown_dialect_rows ?? 0;
  if (unknown > 0) {
    notes.push(
      `${unknown.toLocaleString()} ${unknown === 1 ? "request" : "requests"} excluded: ${unknown === 1 ? "its" : "their"} recorded source does not say which counts settlement charged.`,
    );
  }
  return notes;
}

export function previewRatedAny(preview: { requests: number }): boolean {
  return preview.requests > 0;
}

export function signedUsd(value: string): string {
  const v = value.trim();
  const negative = v.startsWith("-");
  const digits = v.replace(/^[+-]/, "");
  if (/^[0.]*$/.test(digits)) return `$${digits || "0"}`;
  return `${negative ? "−" : "+"}$${digits}`;
}

export const CAPABILITIES = [
  ["supports_images", "Vision"],
  ["supports_audio", "Audio"],
  ["supports_video", "Video"],
  ["supports_reasoning", "Reasoning"],
  ["supports_tools", "Tools"],
  ["supports_embeddings", "Embeddings"],
  ["supports_instruct", "Instruct"],
  ["supports_browser", "Browser"],
] as const;

type Capability = (typeof CAPABILITIES)[number][0];

export type AttributesDraft = {
  public_id: string;
  display_name: string;
  family: string;
  description: string;
  context_length: string;
  max_completion_tokens: string;
} & Record<Capability, boolean>;

export type AttributesValue = CatalogModelAttributes & { public_id?: string };

export function emptyAttributesDraft(): AttributesDraft {
  return {
    public_id: "",
    display_name: "",
    family: "",
    description: "",
    context_length: "",
    max_completion_tokens: "",
    supports_images: false,
    supports_audio: false,
    supports_video: false,
    supports_reasoning: false,
    supports_tools: false,
    supports_embeddings: false,
    supports_instruct: false,
    supports_browser: false,
  };
}

export function attributesDraftFromModel(m: CatalogModel): AttributesDraft {
  const draft: AttributesDraft = {
    ...emptyAttributesDraft(),
    public_id: m.public_id,
    display_name: m.display_name,
    family: m.family,
    description: m.description ?? "",
    context_length: m.context_length == null ? "" : String(m.context_length),
    max_completion_tokens: m.max_completion_tokens == null ? "" : String(m.max_completion_tokens),
  };
  for (const [key] of CAPABILITIES) draft[key] = m[key];
  return draft;
}

function wholeNumber(text: string): number | null | undefined {
  const t = text.trim();
  if (t === "") return undefined;
  return /^\d+$/.test(t) && Number.isSafeInteger(Number(t)) ? Number(t) : null;
}

export function attributesFromDraft(
  draft: AttributesDraft,
  original?: CatalogModel,
): { value: AttributesValue; errors: string[] } {
  const opened = original ? attributesDraftFromModel(original) : undefined;
  const sent = (key: keyof AttributesDraft) => !opened || draft[key] !== opened[key];
  const errors: string[] = [];
  const value: AttributesValue = {};

  if (sent("public_id")) {
    const publicId = draft.public_id.trim();
    if (publicId === "") errors.push("Enter a public id.");
    else if (/\s/.test(publicId)) errors.push("The public id cannot contain spaces.");
    else if (publicId.length > 64) errors.push("The public id is at most 64 characters.");
    value.public_id = publicId;
  }
  for (const key of ["display_name", "family", "description"] as const) {
    if (!sent(key)) continue;
    const blank = draft[key].trim() === "";
    value[key] = opened ? (blank ? "" : draft[key]) : blank ? undefined : draft[key].trim();
  }
  const numbers = [
    ["context_length", "Context length must be a whole number."],
    ["max_completion_tokens", "Max output tokens must be a whole number."],
  ] as const;
  for (const [key, message] of numbers) {
    if (!sent(key)) continue;
    const n = wholeNumber(draft[key]);
    if (n === null) errors.push(message);
    else if (n !== undefined) value[key] = n;
  }
  for (const [key] of CAPABILITIES) {
    if (sent(key)) value[key] = draft[key];
  }
  return { value, errors };
}

export function attributesConflicts(value: AttributesValue, opened: CatalogModel, live: CatalogModel): string[] {
  const was = attributesDraftFromModel(opened);
  const now = attributesDraftFromModel(live);
  return (Object.keys(value) as (keyof AttributesDraft)[]).filter((key) => was[key] !== now[key]);
}

export function errorText(err: unknown, fallback = "The request failed"): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export function seenCostVersions(row: CatalogDiscoveredModel): SeenCostVersions {
  return {
    seen_synced_cost_id: row.newest_synced_cost?.id ?? null,
    seen_effective_cost_id: row.effective_cost?.id ?? null,
  };
}

export function isConflictError(err: unknown): err is Error {
  return err instanceof Error && (err as Error & { status?: number }).status === 409;
}

export const STALE_SELL_VERSION_CODE = "5d0f8a3e-7c41-4b9e-a2d6-91e3f0b4c8a7";

export const PRICE_VERSION_CONFLICT_CODES: readonly string[] = [
  "b5233f11-55d8-4384-b14c-95fde5165a0a",
  "05a32215-c7d6-4779-bd9e-7cc835296a71",
  "2349ba10-6013-43b0-9813-25970005928f",
];

export const STALE_UPSTREAM_CODE = "e1c7a4f2-9b38-4d65-8a0e-3f52d6b9c871";

export function isStaleSellVersionError(err: unknown): boolean {
  if (!isConflictError(err)) return false;
  const code = (err as Error & { code?: string }).code ?? "";
  return (
    code === STALE_SELL_VERSION_CODE || code === STALE_UPSTREAM_CODE || PRICE_VERSION_CONFLICT_CODES.includes(code)
  );
}

export function overrideOpenVersionId(offering: Pick<CatalogOffering, "sell">): number {
  return offering.sell.source === "override" ? (offering.sell.version_id ?? 0) : 0;
}

export interface SellPriceTarget {
  current: CatalogPricing | null;
  openVersionId: number;
  upstreamModelId?: string;
}

export function defaultPriceTarget(history: Pick<CatalogSellPriceHistory, "default">): SellPriceTarget {
  const open = history.default.find((v) => v.open) ?? null;
  return { current: open?.price ?? null, openVersionId: open?.id ?? 0 };
}

export function overridePriceTarget(offering: Pick<CatalogOffering, "sell" | "upstream_model_id">): SellPriceTarget {
  return {
    current: offering.sell.price,
    openVersionId: overrideOpenVersionId(offering),
    upstreamModelId: offering.upstream_model_id,
  };
}

export type SellPriceReload =
  | { kind: "found"; target: SellPriceTarget; offering?: CatalogOffering }
  | { kind: "gone" };

export async function readSellPriceTarget(
  service: {
    getModel: (modelId: number) => Promise<CatalogModelDetail>;
    listSellPrices: (modelId: number) => Promise<CatalogSellPriceHistory>;
  },
  modelId: number,
  offeringId?: number,
): Promise<SellPriceReload> {
  try {
    if (offeringId === undefined) {
      return { kind: "found", target: defaultPriceTarget(await service.listSellPrices(modelId)) };
    }
    const found = (await service.getModel(modelId)).offerings.find((o) => o.id === offeringId);
    return found ? { kind: "found", target: overridePriceTarget(found), offering: found } : { kind: "gone" };
  } catch (err) {
    if ((err as { status?: number } | null)?.status === 404) return { kind: "gone" };
    throw err;
  }
}

export const STALE_OVERRIDE_NOTE =
  "Another administrator changed this override after you opened this dialog, so nothing was removed. The page now shows the current override: cancel, check it, then remove it again if you still mean to.";

export async function closeOverrideIfOpen(
  service: {
    closeSellOverride: (
      offeringId: number,
      data: { expected_open_version_id: number; reason: string },
    ) => Promise<CatalogOffering>;
  },
  offering: Pick<CatalogOffering, "id" | "sell">,
  reason: string,
): Promise<CatalogOffering> {
  try {
    return await service.closeSellOverride(offering.id, {
      expected_open_version_id: overrideOpenVersionId(offering),
      reason,
    });
  } catch (err) {
    if (isStaleSellVersionError(err)) throw Object.assign(new Error(STALE_OVERRIDE_NOTE), { stale: true });
    throw err;
  }
}

export function isStaleUpstreamError(err: unknown): boolean {
  return isConflictError(err) && (err as Error & { code?: string }).code === STALE_UPSTREAM_CODE;
}

export const STALE_OFFERING_NOTE =
  "This offering was remapped to another upstream model after you opened this dialog, so nothing changed. Cancel, check the offering as it is now, then confirm again if you still mean to.";

export async function updateOfferingIfUpstream(
  service: {
    updateOffering: (offeringId: number, data: UpdateCatalogOfferingRequest) => Promise<CatalogOffering>;
  },
  offering: { id: number; upstreamModelId: string },
  change: { active?: boolean; paused?: boolean },
  reason: string,
): Promise<CatalogOffering> {
  try {
    return await service.updateOffering(offering.id, {
      ...change,
      expected_upstream_model_id: offering.upstreamModelId,
      reason,
    });
  } catch (err) {
    if (isStaleUpstreamError(err)) throw Object.assign(new Error(STALE_OFFERING_NOTE), { stale: true });
    throw err;
  }
}

export function isStaleOverrideClose(err: unknown): boolean {
  return err instanceof Error && (err as Error & { stale?: boolean }).stale === true;
}

export type SellPriceSaveOutcome =
  | { kind: "saved" }
  | { kind: "stale"; upstream?: true }
  | { kind: "error"; message: string };

function staleOutcome(err: unknown): SellPriceSaveOutcome {
  return isStaleUpstreamError(err) ? { kind: "stale", upstream: true } : { kind: "stale" };
}

export const STALE_UPSTREAM_PRICE_NOTE =
  "This offering was remapped to another upstream model after you opened this editor, so nothing was saved. Reload, check the offering as it is now, then enter and preview the price again.";

export async function saveSellPrice(
  service: {
    appendSellPrice: (
      modelId: number,
      data: {
        offering_id?: number;
        price: CatalogPricing;
        reason: string;
        expected_open_version_id: number;
        expected_upstream_model_id?: string;
      },
    ) => Promise<unknown>;
  },
  modelId: number,
  draft: {
    offering_id?: number;
    price: CatalogPricing;
    reason: string;
    openVersionId: number;
    upstreamModelId?: string;
  },
): Promise<SellPriceSaveOutcome> {
  const { openVersionId, upstreamModelId, ...rest } = draft;
  const pinned = rest.offering_id !== undefined && upstreamModelId !== undefined;
  try {
    await service.appendSellPrice(modelId, {
      ...rest,
      expected_open_version_id: openVersionId,
      ...(pinned ? { expected_upstream_model_id: upstreamModelId } : {}),
    });
    return { kind: "saved" };
  } catch (err) {
    if (isStaleSellVersionError(err)) return staleOutcome(err);
    return { kind: "error", message: errorText(err) };
  }
}

export async function saveUnlinkedOfferingPrice(
  service: {
    setUnlinkedOfferingPrice: (
      offeringId: number,
      data: {
        expected_price: CatalogPricing;
        expected_upstream_model_id: string;
        price: CatalogPricing;
        reason: string;
      },
    ) => Promise<unknown>;
  },
  offeringId: number,
  draft: { opened: CatalogPricing; upstreamModelId: string; price: CatalogPricing; reason: string },
): Promise<SellPriceSaveOutcome> {
  try {
    await service.setUnlinkedOfferingPrice(offeringId, {
      expected_price: draft.opened,
      expected_upstream_model_id: draft.upstreamModelId,
      price: draft.price,
      reason: draft.reason,
    });
    return { kind: "saved" };
  } catch (err) {
    if (isStaleSellVersionError(err)) return staleOutcome(err);
    return { kind: "error", message: errorText(err) };
  }
}

export function isUnlinkedOffering(m: Pick<ProviderModel, "model_catalog_id" | "offering_id">): m is ProviderModel & {
  offering_id: number;
} {
  return !m.model_catalog_id && typeof m.offering_id === "number" && m.offering_id > 0;
}

export const STALE_SELL_PRICE_NOTE =
  "Another administrator saved a new sell price after you opened this editor, so nothing was saved. Reload the current price, then preview your change again before saving it.";

export interface LatestRequest {
  begin(): number;
  invalidate(): void;
  isCurrent(token: number): boolean;
}

export function createLatestRequest(): LatestRequest {
  let generation = 0;
  return {
    begin: () => ++generation,
    invalidate: () => {
      generation += 1;
    },
    isCurrent: (token) => token === generation,
  };
}

export function providerLabel(providerId: number, names: Readonly<Record<number, string>>): string {
  return names[providerId] ?? `Provider ${providerId}`;
}

export const COST_EDITS_DISABLED_REASON =
  "Costs can be edited on their own only when prices come from offerings (PRICE_SOURCE=offerings). In this deployment an offering's cost follows its sell price.";
