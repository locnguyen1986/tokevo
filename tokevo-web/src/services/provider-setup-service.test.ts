import { beforeEach, describe, expect, it, vi } from "vitest";

const call = vi.hoisted(() => vi.fn());
vi.mock("@tokevo/session/api-client", () => ({ fetchJsonWithAuth: call }));
import { existingFor, findModels, saveModels, type ProviderDraft } from "./provider-setup-service";

const price = (input: number, output: number) => [
  { unit: "per_1k_prompt_tokens", amount_micro_usd: input, currency: "USD" },
  { unit: "per_1k_completion_tokens", amount_micro_usd: output, currency: "USD" },
];
const draft: ProviderDraft = { vendor: "openai", name: "OpenAI", baseUrl: "https://api.openai.com/v1", apiKey: "k", headers: {}, modelIds: [] };

/** The parts of the admin API the service uses, with the list's real default page of 20. */
function server(options: { models: string[]; providers?: object[]; inbox?: boolean; reject?: string }) {
  const sent: string[] = [];
  const bodies: Record<string, unknown>[] = [];
  const rows = options.models.map((id, n) => ({
    id: `pm_${n}`, provider_id: "prov_1", provider_original_model_id: id, model_public_id: `openai/${id}`, pricing: { lines: [] as object[] }, active: false, lifecycle: "draft", n,
  }));
  const published = new Set<number>(options.inbox ? [] : rows.map((row) => row.n));
  const providers = [...(options.providers ?? [])] as { id: string }[];
  call.mockImplementation(async (raw: string, init?: { method?: string; body?: string }) => {
    const url = new URL(raw, "http://x");
    const path = url.pathname.replace(/^.*\/v1\/admin/, "");
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(init.body) : {};
    if (method !== "GET") { sent.push(`${method} ${path}`); bodies.push(body); }
    if (options.reject === `${method} ${path}`) throw new Error("status 500");
    if (path === "/providers" && method === "GET") return { data: providers };
    if (path === "/providers") { providers.push({ id: "prov_1", internal_id: 4, ...body }); return { id: "prov_1" }; }
    if (path === "/models/provider-models") {
      const offset = Number(url.searchParams.get("offset") ?? 0);
      return { data: rows.filter((row) => published.has(row.n)).slice(offset, offset + Number(url.searchParams.get("limit") ?? 20)) };
    }
    if (path === "/models/manage/discovery") return { data: rows.map((row) => ({ id: row.n, upstream_model_id: row.provider_original_model_id, suggested_model_public_id: row.model_public_id })) };
    if (path === "/models/manage/models" && method === "POST") return { id: body.discovered_model_id };
    if (path === "/models/manage/models") return { data: rows.filter((row) => published.has(row.n) && row.model_public_id.includes(url.searchParams.get("q")!)).map((row) => ({ id: row.n, public_id: row.model_public_id })) };
    const model = /^\/models\/manage\/models\/(\d+)(?:\/(\w+))?$/.exec(path);
    if (model) {
      const row = rows[Number(model[1])];
      if (model[2] === "offerings") published.add(row.n);
      if (model[2] === "prices") row.pricing = body.price;
      if (model[2] === "lifecycle") row.lifecycle = body.to;
      return { model: { id: row.n, lifecycle: row.lifecycle }, offerings: [{ id: row.n, public_id: row.id, active: row.active, cost: null }] };
    }
    const offering = /^\/models\/manage\/offerings\/(\d+)$/.exec(path);
    if (offering) rows[Number(offering[1])].active = body.active;
    return {};
  });
  return { sent, bodies, rows };
}
beforeEach(() => { call.mockReset(); });

describe("finding models", () => {
  it("tells a provider's price from a suggestion and from none", async () => {
    call.mockImplementation(async (url: string) => (url.endsWith("preview-models") ? { data: [
      { provider_original_model_id: "own", pricing: { lines: price(1, 2) } },
      { provider_original_model_id: "listed", pricing: { lines: price(0, 0) }, reference_pricing: { lines: price(3, 4) }, reference_pricing_source: "public_list" },
      { provider_original_model_id: "unknown", pricing: { lines: [] } },
    ] } : { data: [] }));
    const { models } = await findModels(draft);
    expect(models.map((model) => [model.id, model.priceSource, model.lines?.[0].amount_micro_usd ?? null])).toEqual([["own", "provider", 1], ["listed", "public_list", 3], ["unknown", "none", null]]);
  });
  it("starts a model already in use from its current price", async () => {
    const mine = { id: "prov_1", name: "Mine", vendor: "custom", base_url: "http://mine/v1" };
    call.mockImplementation(async (url: string) => {
      if (url.endsWith("preview-models")) return { data: [{ provider_original_model_id: "a", pricing: { lines: price(9, 9) } }, { provider_original_model_id: "b", pricing: { lines: price(7, 7) } }] };
      if (url.includes("/provider-models?")) return { data: [
        { id: "1", provider_original_model_id: "a", active: true, pricing: { lines: price(400, 1600) } },
        { id: "2", provider_original_model_id: "b", active: false, pricing: { lines: price(5, 5) } },
      ] };
      return { data: [mine] };
    });
    const { models } = await findModels({ ...draft, vendor: "custom", baseUrl: "http://mine/v1" });
    expect(models.map((model) => [model.priceSource, model.lines])).toEqual([["current", price(400, 1600)], ["provider", price(7, 7)]]);
  });
  it("updates a connected provider, and refuses a second address or a taken name", () => {
    const openai = { id: "p", name: "OpenAI", vendor: "openai", base_url: "https://api.openai.com/v1/" };
    expect(existingFor(draft, [openai])).toBe(openai);
    expect(() => existingFor({ ...draft, baseUrl: "https://eu.example/v1" }, [openai])).toThrow(/already set up/);
    expect(() => existingFor({ vendor: "custom", name: "OpenAI", baseUrl: "https://eu.example/v1" }, [openai])).toThrow(/already named/);
  });
});

describe("saving models", () => {
  it("adds the provider, prices each model before it goes live, and reports progress", async () => {
    const { sent, rows } = server({ models: ["a", "b", "c"] });
    const progress = vi.fn();
    await expect(saveModels(draft, [{ id: "a", lines: price(1, 2) }, { id: "c", lines: price(3, 4) }], progress)).resolves.toEqual(["openai/a", "openai/c"]);
    expect(rows.map((row) => row.active)).toEqual([true, false, true]);
    expect(rows.map((row) => row.lifecycle)).toEqual(["live", "draft", "live"]);
    expect(sent.indexOf("POST /models/manage/models/0/prices")).toBeLessThan(sent.indexOf("PATCH /models/manage/offerings/0"));
    expect(progress.mock.calls).toEqual([[1], [2]]);
  });
  it("finds a model beyond the first page of a long list", async () => {
    const { rows } = server({ models: Array.from({ length: 130 }, (_, n) => `m${n}x`) });
    await saveModels(draft, [{ id: "m125x", lines: price(1, 2) }], () => {});
    expect(rows[125].active).toBe(true);
  });
  it("numbers a name the page chose when it is taken", async () => {
    const { bodies } = server({ models: ["a"], providers: [{ id: "p", name: "mine:80", vendor: "custom", base_url: "http://mine:80/a" }] });
    await saveModels({ ...draft, vendor: "custom", name: "mine:80", autoName: true, baseUrl: "http://mine:80/b" }, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(bodies[0]).toMatchObject({ name: "mine:80 (2)", base_url: "http://mine:80/b" });
  });
  it("publishes models an install keeps in the Discovery inbox", async () => {
    const { rows } = server({ models: ["a"], inbox: true });
    await saveModels(draft, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(rows[0]).toMatchObject({ active: true, lifecycle: "live", pricing: { lines: price(1, 2) } });
  });
  it("keeps a connected provider's key when none is typed, and its other metadata", async () => {
    const { sent, bodies } = server({ models: ["a"], providers: [{ id: "prov_1", name: "Mine", vendor: "custom", base_url: "http://mine/v1", metadata: { region: "eu", manual_model_ids: "z" } }] });
    await saveModels({ ...draft, vendor: "custom", name: "x", baseUrl: "http://mine/v1", apiKey: "", modelIds: ["a"] }, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(sent.slice(0, 2)).toEqual(["PATCH /providers/prov_1", "POST /providers/prov_1/sync"]);
    expect(bodies[0]).toEqual({ metadata: { region: "eu", manual_model_ids: "z,a" } });
  });
  it("can be repeated after a failure in the middle", async () => {
    const first = server({ models: ["a"], reject: "PATCH /models/manage/offerings/0" });
    await expect(saveModels(draft, [{ id: "a", lines: price(1, 2) }], () => {})).rejects.toThrow("status 500");
    expect(first.rows[0].active).toBe(false);
    const again = server({ models: ["a"], providers: [{ id: "prov_1", name: "OpenAI", vendor: "openai", base_url: draft.baseUrl }] });
    await saveModels(draft, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(again.sent).not.toContain("POST /providers");
    expect(again.rows[0].active).toBe(true);
  });
});
