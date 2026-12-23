import { describe, expect, it } from "vitest";
import {
  agentPrompt, defaultTool, envSnippet, isDemoModel, launchCommand, microPer1K, normalizeAddress, orderModels, parseEmails, parseModelIds,
  perPersonLimit, priceLines, providerProblem, requestCost, samePrice, suggestedModels, suggestedTeamName, toolWarning, typedPrice, usdPerMillion,
  type FoundModel, type PriceLine,
} from "./setup-model";

const line = (unit: string, amount_micro_usd: number): PriceLine => ({ unit, amount_micro_usd, currency: "USD" });
const price = (input: number, output: number, ...more: PriceLine[]) => [line("per_1k_prompt_tokens", input), line("per_1k_completion_tokens", output), ...more];
const found = (id: string, lines: PriceLine[] | null = price(1000, 2000)): FoundModel => ({ id, name: id, lines, priceSource: lines ? "provider" : "none" });

describe("prices", () => {
  it.each([["3", 3000], ["0.075", 75], ["$1.50", 1500], [".5", 500], ["0", 0], ["2.", 2000], ["0.0750", 75], ["100000", 100_000_000]])("reads %s dollars per 1M tokens exactly", (text, micro) => {
    expect(microPer1K(text)).toBe(micro);
  });
  it.each(["", ".", "-1", "1,5", "abc", "0.0001", "1e3", "100001", "NaN"])("refuses %j instead of rounding or guessing", (text) => {
    expect(microPer1K(text)).toBeNull();
  });
  it("shows a stored price the way it is typed", () => {
    expect([3000, 75, 1250, 0].map(usdPerMillion)).toEqual(["3.00", "0.075", "1.25", "0.00"]);
    for (const micro of [0, 1, 75, 999, 1000, 123_456]) expect(microPer1K(usdPerMillion(micro))).toBe(micro);
    expect(typedPrice(null)).toEqual({ input: "", output: "" });
  });
  it("keeps an unchanged suggestion as it is, cache prices included", () => {
    const known = price(3000, 15000, line("per_1k_cache_read_tokens", 300));
    expect(priceLines(known, 3000, 15000)).toBe(known);
  });
  it("moves cached-input prices with a changed input price", () => {
    const known = price(3000, 15000, line("per_1k_cache_read_tokens", 300), line("per_1k_cache_creation_tokens", 3750));
    expect(priceLines(known, 1500, 15000)).toEqual(price(1500, 15000, line("per_1k_cache_read_tokens", 150), line("per_1k_cache_creation_tokens", 1875)));
  });
  it("keeps the charges it does not show when a price changes", () => {
    const search = line("per_web_search", 10_000);
    const reasoning = line("per_1k_internal_reasoning_tokens", 7);
    const known = price(3000, 15000, line("per_1k_cache_read_tokens", 300), search, reasoning);
    expect(priceLines(known, 3000, 20000)).toEqual(expect.arrayContaining([...price(3000, 20000), line("per_1k_cache_read_tokens", 300), search, reasoning]));
    expect(priceLines(known, 0, 20000)).toEqual(price(0, 20000, search, reasoning));
  });
  it("never leaves cached input free when only the input price is known", () => {
    expect(priceLines(null, 1000, 2000)).toEqual(price(1000, 2000, line("per_1k_cache_read_tokens", 1000), line("per_1k_cache_creation_tokens", 1000)));
    expect(priceLines(null, 0, 0)).toEqual(price(0, 0));
  });
  it("compares prices without regard to line order", () => {
    expect(samePrice(price(1, 2), [...price(1, 2)].reverse())).toBe(true);
    expect(samePrice(price(1, 2), price(1, 3))).toBe(false);
    expect(samePrice(null, [])).toBe(true);
  });
  it("shows what a small request cost", () => {
    expect([0, "0.00501", "0.0000123", 0.0000001, 12.345, "x"].map(requestCost)).toEqual(["$0.00", "$0.00501", "$0.000012", "under $0.000001", "$12.35", "Not known yet"]);
  });
});

describe("providers", () => {
  it("accepts only a plain http address", () => {
    expect(normalizeAddress(" https://api.example.com/v1/ ")).toBe("https://api.example.com/v1");
    expect(normalizeAddress("http://192.168.1.20:11434/v1")).toBe("http://192.168.1.20:11434/v1");
    for (const bad of ["api.example.com", "ftp://x.io", "https://user:pw@x.io", "https://x.io/?key=1", "http://"]) expect(normalizeAddress(bad)).toBeNull();
  });
  it("splits typed model ids", () => expect(parseModelIds("a, b\nb;c  ")).toEqual(["a", "b", "c"]));
  it("ticks a few current models for coding, and every model of a short list", () => {
    const ids = ["anthropic/claude-sonnet-4", "anthropic/claude-sonnet-4.5", "anthropic/claude-opus-4.1", "openai/gpt-5", "openai/gpt-5-mini", "openai/text-embedding-3-large", "google/gemini-2.5-pro-preview"];
    const ticked = suggestedModels(ids.map((id) => found(id)));
    expect(ticked).toContain("anthropic/claude-sonnet-4.5");
    expect(ticked).not.toContain("anthropic/claude-sonnet-4");
    expect(ticked).not.toContain("openai/text-embedding-3-large");
    expect(ticked).not.toContain("google/gemini-2.5-pro-preview");
    expect(suggestedModels([found("qwen", null), found("nomic-embed-text", null)])).toEqual(["qwen"]);
  });
  it("lists ticked models first and unpriced ones after priced ones", () => {
    expect(orderModels([found("a", null), found("b"), found("z")], ["z"]).map((m) => m.id)).toEqual(["z", "b", "a"]);
  });
  it("explains provider errors", () => {
    expect(providerProblem("request failed with status 401: nope")).toMatch(/refused this key/);
    expect(providerProblem("status 404")).toMatch(/no model list/);
    expect(providerProblem("dial tcp: connection refused")).toMatch(/could not reach/);
    expect(providerProblem("Failed to preview provider models")).toMatch(/could not reach/);
    expect(providerProblem("Another provider is already named X.")).toBe("Another provider is already named X.");
  });
});

describe("tools", () => {
  it("starts on a tool that can use the models", () => {
    expect(defaultTool(["openai/gpt-5", "anthropic/claude-sonnet-4.5"])).toBe("claude");
    expect(defaultTool(["openai/gpt-5"])).toBe("codex");
    expect(defaultTool(["qwen3"])).toBe("opencode");
    for (const ids of [["claude-x"], ["gpt-5"], ["qwen3"]]) expect(toolWarning(defaultTool(ids), ids)).toBeNull();
    expect(toolWarning("claude", ["qwen3"])).toMatch(/OpenCode/);
  });
  it("quotes addresses for the shell", () => {
    const base = { tool: "claude", cli: "tokevo", webOrigin: "https://t.example", endpoint: "https://t.example/a'b" } as const;
    expect(launchCommand({ ...base, windows: false })).toContain("--api-url 'https://t.example/a'\\''b'");
    expect(launchCommand({ ...base, windows: true })).toContain("-ApiUrl 'https://t.example/a''b'");
  });
  it("points code and agents at this server", () => {
    expect(envSnippet("https://t.example", "k")).toBe("OPENAI_BASE_URL=https://t.example/v1\nOPENAI_API_KEY=k");
    expect(agentPrompt("https://t.example")).toContain("https://t.example/llms.txt");
    expect(isDemoModel("tokevo/usagestub-1")).toBe(true);
    expect(isDemoModel("gpt-5")).toBe(false);
  });
});

describe("people", () => {
  it("reads pasted addresses", () => {
    expect(parseEmails("Maya <Maya@x.io>, lee@x.io\nlee@x.io nope")).toEqual({ emails: ["maya@x.io", "lee@x.io"], rejected: ["nope"] });
  });
  it("suggests a team name from a company address only", () => {
    expect(["sam@acme-labs.com", "sam@acme.co.uk", "sam@gmail.com", "admin@localhost", null].map(suggestedTeamName)).toEqual(["Acme Labs", "Acme", "", "", ""]);
  });
  it("finds the monthly limit that covers every request of each person", () => {
    const policy = { scope_kind: "organization", organization_id: 5, allocation: "per_user", enabled: true, limit_usd: "50", window_kind: "calendar_month", enforcement_mode: "block" } as unknown as UsageLimitPolicy;
    expect(perPersonLimit([policy], 5)).toBe(policy);
    expect(perPersonLimit([policy], 6)).toBeUndefined();
    expect(perPersonLimit([{ ...policy, enabled: false }, { ...policy, model: "gpt-5" }], 5)).toBeUndefined();
    // Another period, a budget that only watches, or one that leaves requests out is not that limit.
    for (const other of [{ window_kind: "calendar_week" }, { window_kind: "rolling" }, { enforcement_mode: "observe" }, { exclude_org_key: true }]) {
      expect(perPersonLimit([{ ...policy, ...other } as UsageLimitPolicy], 5)).toBeUndefined();
    }
  });
});
