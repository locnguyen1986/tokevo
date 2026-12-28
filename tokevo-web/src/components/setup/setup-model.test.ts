import { describe, expect, it } from "vitest";
import {
  agentPrompt, defaultTool, envSnippet, isDemoModel, installCommand, launchCommand, leftOutSummary, microPer1K, normalizeAddress, orderModels, parseEmails, parseModelIds,
  perPersonLimit, presetOfKey, priceChange, priceLines, providerProblem, requestCost, samePrice, startingModels, suggestedTeamName, toolWarning, typedPrice, usdPerMillion,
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
  it("recognises a provider only from a key that names it", () => {
    const id = (key: string) => presetOfKey(key)?.id ?? null;
    expect(["sk-or-v1-x", "sk-proj-x", " sk-svcacct-x ", ["sk-abc", "def"].join("T3BlbkFJ"), "sk-ant-api03-x", "AIzaSyx", "gsk_x", "xai-x", "tgp_v1_x", "pplx-x"].map(id))
      .toEqual(["openrouter", "openai", "openai", "openai", "anthropic", "google", "groq", "xai", "togetherai", "perplexity"]);
    expect(["sk-0123456789abcdef0123456789abcdef", "0123456789", "", "my-sk-ant-x"].map(id)).toEqual([null, null, null, null]);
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
    const base = { tool: "claude", cli: "tokevo", commandName: null, webOrigin: "https://t.example", endpoint: "https://t.example/a'b" } as const;
    expect(launchCommand({ ...base, windows: false })).toContain("--api-url 'https://t.example/a'\\''b'");
    expect(launchCommand({ ...base, windows: true })).toContain("-ApiUrl 'https://t.example/a''b'");
  });
  it("installs a deployment's own name and then uses it", () => {
    const base = { tool: "codex", cli: "acme", commandName: "acme", webOrigin: "https://t.example", endpoint: "https://t.example" } as const;
    expect(launchCommand({ ...base, windows: false })).toBe(
      `curl -fsSL 'https://t.example/install.sh' | bash -s -- --api-url 'https://t.example' --command-name 'acme' &&\nPATH="$HOME/.local/bin:$PATH" acme launch codex`);
    expect(launchCommand({ ...base, windows: true })).toBe(
      "& ([scriptblock]::Create((iwr -useb 'https://t.example/install.ps1'))) -ApiUrl 'https://t.example' -CommandName 'acme'\nacme launch codex");
    expect(installCommand({ webOrigin: "https://t.example", commandName: null, windows: false })).toBe("curl -fsSL 'https://t.example/install.sh' | bash");
    expect(installCommand({ webOrigin: "https://t.example", commandName: null, windows: true })).toBe("iwr -useb 'https://t.example/install.ps1' | iex");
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
    for (const other of [{ window_kind: "calendar_week" }, { window_kind: "rolling" }, { enforcement_mode: "observe" }, { exclude_org_key: true }]) {
      expect(perPersonLimit([{ ...policy, ...other } as UsageLimitPolicy], 5)).toBeUndefined();
    }
  });
});

describe("checking every model", () => {
  const models: FoundModel[] = [
    { ...found("ready"), recommended: true, suggested: true },
    { ...found("ready-2"), recommended: true },
    { ...found("unpriced", null), recommended: true, leftOut: "no_price" },
    { ...found("dated"), leftOut: "variant" },
    { ...found("used"), priceSource: "current", leftOut: "older" },
  ];
  it("ticks what is recommended with a price, and everything in use", () => {
    expect(startingModels(models)).toEqual(["used", "ready", "ready-2"]);
    expect(startingModels(models, { free: true })).toEqual(["used", "ready", "ready-2", "unpriced"]);
    expect(startingModels(models, { typed: ["dated"] })).toEqual(["used", "dated"]);
  });
  it("falls back to a few suggestions when no price is known", () => {
    expect(startingModels([{ ...found("a", null), recommended: true, suggested: true }, { ...found("b", null), recommended: true }])).toEqual(["a"]);
  });
  it("says why the others are left out", () => {
    expect(leftOutSummary(models)).toBe("Left out: 1 has no known price, 1 is a preview or a dated copy.");
    expect(leftOutSummary([found("a")])).toBe("");
  });
  it("offers a listed price only for a model in use whose price moved", () => {
    expect(priceChange({ ...found("a"), priceSource: "current", listed: price(1500, 2000) })).toEqual({ input: "1.50", output: "2.00" });
    expect(priceChange({ ...found("a"), priceSource: "current", listed: price(1000, 2000) })).toBeNull();
    expect(priceChange({ ...found("a"), listed: price(1500, 2000) })).toBeNull();
  });
});
