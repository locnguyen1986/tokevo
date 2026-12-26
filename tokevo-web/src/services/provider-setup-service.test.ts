import { beforeEach, describe, expect, it, vi } from "vitest";

const call = vi.hoisted(() => vi.fn());
vi.mock("@tokevo/session/api-client", () => ({
  fetchJsonWithAuth: call,
  ApiError: class extends Error { status: number; constructor(status: number, text: string) { super(text); this.status = status; } },
}));
import { ApiError } from "@tokevo/session/api-client";
import { existingFor, findModels, findMoreModels, saveModels, type ProviderDraft } from "./provider-setup-service";

const price = (input: number, output: number) => [
  { unit: "per_1k_prompt_tokens", amount_micro_usd: input, currency: "USD" },
  { unit: "per_1k_completion_tokens", amount_micro_usd: output, currency: "USD" },
];
const draft: ProviderDraft = { vendor: "openai", name: "OpenAI", baseUrl: "https://api.openai.com/v1", apiKey: "k", headers: {}, modelIds: [] };

function server(options: { models: string[]; providers?: object[]; broken?: string; results?: Record<string, string> }) {
  const sent: string[] = [];
  const bodies: Record<string, unknown>[] = [];
  const live = new Map<string, object>();
  const providers = [...(options.providers ?? [])] as { id: string }[];
  call.mockImplementation(async (raw: string, init?: { method?: string; body?: string }) => {
    const path = new URL(raw, "http://x").pathname.replace(/^.*\/v1\/admin/, "");
    const method = init?.method ?? "GET";
    const body = init?.body ? JSON.parse(init.body) : {};
    if (method !== "GET") { sent.push(`${method} ${path}`); bodies.push(body); }
    if (path.endsWith("/check-models") || path.endsWith("/models/check")) {
      return { data: body.model_ids.map((id: string) => ({ model_id: id, result: options.results?.[id] ?? "ready", ...(options.results?.[id] ? { message: "no access" } : {}) })) };
    }
    if (path === "/providers" && method === "GET") return providers;
    if (path === "/providers") { providers.push({ id: "prov_1", internal_id: 4, ...body }); return { id: "prov_1" }; }
    if (path === "/models/manage/publish") {
      expect(body.provider_id).toBe(4);
      return { data: body.models.map(({ model_id, price: given }: { model_id: string; price: object }) => {
        if (!options.models.includes(model_id) || model_id === options.broken) return { model_id, error: "it did not work" };
        live.set(model_id, given);
        return { model_id, public_id: `openai/${model_id}` };
      }) };
    }
    return {};
  });
  return { sent, bodies, live };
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
    const mine = { id: "prov_1", internal_id: 4, name: "Mine", vendor: "custom", base_url: "http://mine/v1" };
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
  it("adds the provider, then prices and publishes the models, and reports progress", async () => {
    const { sent, live } = server({ models: ["a", "b", "c"] });
    const progress = vi.fn();
    await expect(saveModels({ draft }, [{ id: "a", lines: price(1, 2) }, { id: "c", lines: price(3, 4) }], progress)).resolves.toEqual({ saved: ["openai/a", "openai/c"], refused: [], unchecked: [] });
    expect([...live]).toEqual([["a", { lines: price(1, 2) }], ["c", { lines: price(3, 4) }]]);
    expect(sent).toEqual(["POST /providers/check-models", "POST /providers", "POST /models/manage/publish"]);
    expect(progress.mock.calls).toEqual([["testing", 0, 2], ["testing", 2, 2], ["saving", 0, 2], ["saving", 2, 2]]);
  });
  it("waits when the request limit is reached, and gives up after a minute", async () => {
    vi.useFakeTimers();
    try {
      const { live } = server({ models: ["a"] });
      const answer = call.getMockImplementation()!;
      let refusals = 2;
      call.mockImplementation(async (...args: unknown[]) => { if (refusals-- > 0) throw new ApiError(429, "Too many requests"); return answer(...args); });
      const saving = saveModels({ draft }, [{ id: "a", lines: price(1, 2) }], () => {});
      await vi.runAllTimersAsync();
      await expect(saving).resolves.toMatchObject({ saved: ["openai/a"] });
      expect(live.size).toBe(1);
      refusals = 100;
      const refused = expect(findMoreModels()).rejects.toThrow("Too many requests");
      await vi.runAllTimersAsync();
      await refused;
    } finally { vi.useRealTimers(); }
  });
  it("saves a long list in a few calls", async () => {
    const ids = Array.from({ length: 24 }, (_, n) => `m${n}`);
    const { sent, live } = server({ models: ids });
    await saveModels({ draft }, ids.map((id) => ({ id, lines: price(1, 2) })), () => {});
    expect(live.size).toBe(24);
    expect(sent).toHaveLength(10);
  });
  it("keeps the models that were saved when one was not", async () => {
    server({ models: ["a", "b"], broken: "b" });
    const both = [{ id: "a", lines: price(1, 2) }, { id: "b", lines: price(1, 2) }];
    await expect(saveModels({ draft }, both, () => {})).resolves.toMatchObject({ saved: ["openai/a"], refused: [{ id: "b", message: "it did not work" }] });
    await expect(saveModels({ draft }, [both[1]], () => {})).rejects.toThrow("could not be saved. it did not work");
  });
  it("numbers a name the page chose when it is taken", async () => {
    const { bodies } = server({ models: ["a"], providers: [{ id: "p", name: "mine:80", vendor: "custom", base_url: "http://mine:80/a" }] });
    await saveModels({ draft: { ...draft, vendor: "custom", name: "mine:80", autoName: true, baseUrl: "http://mine:80/b" } }, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(bodies[1]).toMatchObject({ name: "mine:80 (2)", base_url: "http://mine:80/b" });
  });
  it("keeps a connected provider's key when none is typed, and its other metadata", async () => {
    const { sent, bodies } = server({ models: ["a"], providers: [{ id: "prov_1", internal_id: 4, name: "Mine", vendor: "custom", base_url: "http://mine/v1", metadata: { region: "eu", manual_model_ids: "z" } }] });
    await saveModels({ draft: { ...draft, vendor: "custom", name: "x", baseUrl: "http://mine/v1", apiKey: "", modelIds: ["a"] } }, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(sent.slice(0, 3)).toEqual(["POST /providers/check-models", "PATCH /providers/prov_1", "POST /providers/prov_1/sync"]);
    expect(bodies[1]).toEqual({ metadata: { region: "eu", manual_model_ids: "z,a" } });
  });
  it("tests new models first, leaves refused ones out, and keeps those that could not be tested", async () => {
    const { sent, bodies, live } = server({ models: ["a", "b", "c", "d"], results: { b: "refused", c: "unknown" } });
    await expect(saveModels({ draft }, [
      { id: "a", lines: price(1, 2) }, { id: "b", lines: price(1, 2) }, { id: "c", lines: price(1, 2) }, { id: "d", lines: price(1, 2), inUse: true },
    ], () => {})).resolves.toEqual({ saved: ["openai/a", "openai/c", "openai/d"], refused: [{ id: "b", message: "no access" }], unchecked: ["c"] });
    expect(sent[0]).toBe("POST /providers/check-models");
    expect(bodies[0]).toMatchObject({ model_ids: ["a", "b", "c"], provider: { api_key: "k" } });
    expect([...live.keys()]).toEqual(["a", "c", "d"]);
  });
  it("saves nothing when no model answers", async () => {
    const { sent } = server({ models: ["a"], results: { a: "refused" } });
    await expect(saveModels({ draft }, [{ id: "a", lines: price(1, 2) }], () => {})).rejects.toThrow("None of these models answered. no access Nothing was saved.");
    expect(sent).toEqual(["POST /providers/check-models"]);
  });
  it("adds models to a connected provider with its saved key", async () => {
    const { sent, live } = server({ models: ["a"], providers: [{ id: "prov_1", internal_id: 4, name: "OpenAI", vendor: "openai", base_url: draft.baseUrl }] });
    await saveModels({ existing: { id: "prov_1", internal_id: 4, name: "OpenAI", vendor: "openai", base_url: draft.baseUrl } }, [{ id: "a", lines: price(1, 2) }], () => {});
    expect(sent.slice(0, 2)).toEqual(["POST /providers/prov_1/models/check", "POST /providers/prov_1/sync"]);
    expect(live.has("a")).toBe(true);
  });
});

describe("checking connected providers", () => {
  it("previews each with its saved key, skips the demo and the classifier, and names the ones that do not answer", async () => {
    const provider = (id: string, over = {}) => ({ id, name: id, vendor: "openai", base_url: "https://x/v1", active: true, ...over });
    call.mockImplementation(async (url: string) => {
      if (url.includes("/provider-models?")) return { data: [{ id: "1", provider_original_model_id: "a", active: true, pricing: { lines: price(5, 5) } }] };
      if (url.endsWith("/down/models/preview")) throw new Error("status 500");
      if (url.endsWith("/models/preview")) return { data: [{ provider_original_model_id: "a", recommended: true, pricing: { lines: price(9, 9) } }, { provider_original_model_id: "b", left_out: "older", pricing: { lines: [] } }] };
      return { data: [provider("up"), provider("down"), provider("off", { active: false }), provider("jev", { vendor: "jev" }), provider("demo", { base_url: "http://127.0.0.1:18876/v1" })] };
    });
    const { found, failed } = await findMoreModels();
    expect(failed).toEqual(["down"]);
    expect(found.map((entry) => entry.existing.id)).toEqual(["up"]);
    expect(found[0].models).toMatchObject([{ id: "a", priceSource: "current", lines: price(5, 5), listed: price(9, 9), recommended: true }, { id: "b", leftOut: "older" }]);
  });
});
