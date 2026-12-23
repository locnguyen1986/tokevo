// The rules behind the setup page (/setup), kept free of React and network so
// they can be tested on their own.

export interface PriceLine {
  unit: string;
  amount_micro_usd: number;
  currency: string;
}

/** One model a provider answered with, before anything is saved. */
export interface FoundModel {
  id: string;
  name: string;
  /** The provider's price, or a suggestion to confirm. Null when unknown. */
  lines: PriceLine[] | null;
  priceSource: "current" | "provider" | "public_list" | "none";
}

export const INPUT_UNIT = "per_1k_prompt_tokens";
export const OUTPUT_UNIT = "per_1k_completion_tokens";
const CACHE_READ_UNIT = "per_1k_cache_read_tokens";
const CACHE_WRITE_UNIT = "per_1k_cache_creation_tokens";
const CACHE_UNITS = new Set([CACHE_READ_UNIT, CACHE_WRITE_UNIT, "per_1k_cache_creation_1h_tokens"]);

// ── Money ────────────────────────────────────────────────────────────────
// Prices are typed in USD per 1M tokens and stored in micro-USD per 1K, so one
// stored unit is $0.001 per 1M. The conversion is exact text to integer; a
// price that does not fit is refused, never rounded.

const MAX_USD_PER_MILLION = 100_000;

/** "3" or "0.075" (USD per 1M tokens) to micro-USD per 1K tokens, or null. */
export function microPer1K(usdPerMillion: string): number | null {
  const match = /^(\d{1,6})?(?:\.(\d*))?$/.exec(usdPerMillion.trim().replace(/^\$/, ""));
  if (!match || (!match[1] && !match[2])) return null;
  const fraction = (match[2] ?? "").replace(/0+$/, "");
  if (fraction.length > 3) return null;
  const whole = Number(match[1] ?? "0");
  if (whole > MAX_USD_PER_MILLION) return null;
  return whole * 1000 + Number(fraction.padEnd(3, "0") || "0");
}

/** Micro-USD per 1K tokens to USD per 1M tokens: 3000 is "3.00", 75 is "0.075". */
export function usdPerMillion(micro: number): string {
  const whole = Math.floor(micro / 1000);
  const fraction = String(micro % 1000).padStart(3, "0").replace(/0$/, "");
  return `${whole}.${fraction}`;
}

function amountOf(lines: PriceLine[] | null | undefined, unit: string): number | null {
  return lines?.find((line) => line.unit === unit)?.amount_micro_usd ?? null;
}

/** The input and output price as typed text, or empty when unknown. */
export function typedPrice(lines: PriceLine[] | null): { input: string; output: string } {
  const input = amountOf(lines, INPUT_UNIT);
  const output = amountOf(lines, OUTPUT_UNIT);
  return {
    input: input === null ? "" : usdPerMillion(input),
    output: output === null ? "" : usdPerMillion(output),
  };
}

/**
 * The lines to save for a typed price. An unchanged suggestion keeps all its
 * lines. A changed input price moves the cached-input prices by the same
 * ratio, and a model with no known cached-input price counts cached input at
 * the input price: without a line it would be counted as free, and coding
 * tools read most of their input from cache. Charges the page does not show
 * (per request, per search, images, audio) stay as they are.
 */
export function priceLines(known: PriceLine[] | null, input: number, output: number): PriceLine[] {
  const usd = (unit: string, amount: number): PriceLine => ({ unit, amount_micro_usd: amount, currency: "USD" });
  const wasInput = amountOf(known, INPUT_UNIT);
  if (wasInput === input && amountOf(known, OUTPUT_UNIT) === output && known) return known;
  const cache = (known ?? []).filter((line) => CACHE_UNITS.has(line.unit));
  const rest = (known ?? []).filter((line) => line.unit !== INPUT_UNIT && line.unit !== OUTPUT_UNIT && !CACHE_UNITS.has(line.unit));
  const lines = [usd(INPUT_UNIT, input), usd(OUTPUT_UNIT, output), ...rest];
  if (input === 0) return lines;
  if (cache.length > 0 && wasInput) {
    return [...lines, ...cache.map((line) => usd(line.unit, Math.max(1, Math.round((line.amount_micro_usd * input) / wasInput))))];
  }
  return [...lines, usd(CACHE_READ_UNIT, input), usd(CACHE_WRITE_UNIT, input)];
}

/** Whether two prices bill the same, whatever the order of their lines. */
export function samePrice(a: PriceLine[] | null | undefined, b: PriceLine[] | null | undefined): boolean {
  const key = (lines: PriceLine[] | null | undefined) =>
    (lines ?? []).map((line) => `${line.unit}=${line.amount_micro_usd}`).sort().join(",");
  return key(a) === key(b);
}

// ── Providers ────────────────────────────────────────────────────────────

interface ProviderPreset {
  id: string;
  label: string;
  vendor: string;
  baseUrl: string;
  /** Model ids this provider serves but does not list. */
  unlisted?: string;
}

export const EASY_SOURCES = [
  { id: "openrouter", sub: "One key, most vendors", note: "The quickest start: OpenRouter reports a price for each model, so there is nothing to type." },
  { id: "openai", sub: "Your OpenAI key", note: "OpenAI does not report prices. Tokevo suggests the public list price and you confirm it." },
  { id: "anthropic", sub: "Your Anthropic key", note: "Anthropic does not report prices. Tokevo suggests the public list price and you confirm it." },
  { id: "own", sub: "Ollama, vLLM, a gateway", note: "Any OpenAI-compatible address the Tokevo server can reach. If Tokevo runs in Docker, localhost means its container; use host.docker.internal or the machine’s address." },
] as const;
export type EasySource = (typeof EASY_SOURCES)[number]["id"];

export const PROVIDER_PRESETS: ProviderPreset[] = [
  { id: "openrouter", label: "OpenRouter", vendor: "openrouter", baseUrl: "https://openrouter.ai/api/v1" },
  { id: "openai", label: "OpenAI", vendor: "openai", baseUrl: "https://api.openai.com/v1" },
  { id: "anthropic", label: "Anthropic", vendor: "anthropic", baseUrl: "https://api.anthropic.com/v1" },
  { id: "google", label: "Google Gemini", vendor: "google", baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai" },
  { id: "mistral", label: "Mistral", vendor: "mistral", baseUrl: "https://api.mistral.ai/v1" },
  { id: "groq", label: "Groq", vendor: "groq", baseUrl: "https://api.groq.com/openai/v1" },
  { id: "deepseek", label: "DeepSeek", vendor: "custom", baseUrl: "https://api.deepseek.com/v1" },
  { id: "xai", label: "xAI", vendor: "custom", baseUrl: "https://api.x.ai/v1" },
  { id: "togetherai", label: "Together AI", vendor: "togetherai", baseUrl: "https://api.together.xyz/v1" },
  { id: "deepinfra", label: "DeepInfra", vendor: "deepinfra", baseUrl: "https://api.deepinfra.com/v1/openai" },
  { id: "perplexity", label: "Perplexity", vendor: "perplexity", baseUrl: "https://api.perplexity.ai", unlisted: "sonar, sonar-pro" },
  { id: "custom", label: "Something else", vendor: "custom", baseUrl: "" },
];

export function presetOf(id: string): ProviderPreset {
  return PROVIDER_PRESETS.find((preset) => preset.id === id) ?? PROVIDER_PRESETS[PROVIDER_PRESETS.length - 1];
}

/** An http(s) address without credentials, trailing slash or query; null when it is not one. */
export function normalizeAddress(raw: string): string | null {
  const text = raw.trim();
  if (!/^https?:\/\//i.test(text)) return null;
  try {
    const url = new URL(text);
    if (!url.hostname || url.username || url.password || url.search || url.hash) return null;
    return url.toString().replace(/\/+$/, "");
  } catch {
    return null;
  }
}

/** Model ids typed with commas, spaces or line breaks between them. */
export function parseModelIds(raw: string): string[] {
  return [...new Set(raw.split(/[\s,;]+/).filter(Boolean))];
}

// ── Which models to tick first ───────────────────────────────────────────

const NOT_FOR_CHAT = /embed|whisper|tts|audio|realtime|transcri|speech|image|dall-?e|imagen|veo|sora|moderation|rerank|guard|live|search/i;
const NOT_FIRST = /preview|beta|:free|:extended|:thinking|\d{8}$|\d{4}-\d{2}-\d{2}$|latest$|instruct|base$/i;
const FAMILIES = [
  /claude-?(?:[\d.-]*)sonnet|claude-sonnet/i, /claude-?(?:[\d.-]*)opus|claude-opus/i, /claude-?(?:[\d.-]*)haiku|claude-haiku/i,
  /gpt-[\d.]+-codex$/i, /gpt-[\d.]+$/i, /gpt-[\d.]+-mini$/i, /gemini-[\d.]+-pro$/i, /gemini-[\d.]+-flash$/i,
  /deepseek-(?:v[\d.]+|chat)$/i, /devstral|codestral|mistral-large/i, /qwen[\d.]*-?coder/i, /llama-[\d.]+-70b/i,
];
const MAX_SUGGESTED = 4;
const TICK_ALL_UP_TO = 4;

/**
 * The ids to tick when the list first appears: everything for a short list,
 * otherwise the newest priced model of a few families coding tools use.
 */
export function suggestedModels(models: FoundModel[]): string[] {
  const chat = models.filter((model) => !NOT_FOR_CHAT.test(model.id));
  if (chat.length <= TICK_ALL_UP_TO) return chat.map((model) => model.id);
  const usable = chat.filter((model) => model.lines && !NOT_FIRST.test(model.id));
  const newestFirst = (a: FoundModel, b: FoundModel) => b.id.localeCompare(a.id, "en", { numeric: true });
  const picked: string[] = [];
  for (const family of FAMILIES) {
    const best = usable.filter((model) => family.test(model.id) && !picked.includes(model.id)).sort(newestFirst)[0];
    if (best && picked.length < MAX_SUGGESTED) picked.push(best.id);
  }
  return picked.length > 0 ? picked : usable.slice(0, 3).map((model) => model.id);
}

/** Ticked first, then priced, then by name; chat models before the rest. */
export function orderModels(models: FoundModel[], ticked: string[]): FoundModel[] {
  const first = new Set(ticked);
  const rank = (model: FoundModel) => (first.has(model.id) ? 0 : NOT_FOR_CHAT.test(model.id) ? 3 : model.lines ? 1 : 2);
  return [...models].sort((a, b) => rank(a) - rank(b) || a.id.localeCompare(b.id, "en", { numeric: true }));
}

// ── Tools ────────────────────────────────────────────────────────────────

export type ToolId = "claude" | "codex" | "opencode" | "code" | "agent";

export const TOOLS: { id: ToolId; label: string }[] = [
  { id: "claude", label: "Claude Code" },
  { id: "codex", label: "Codex" },
  { id: "opencode", label: "OpenCode" },
  { id: "code", label: "Your own code" },
  { id: "agent", label: "Let an agent do it" },
];

const isClaude = (id: string) => /claude/i.test(id);
const isOpenAI = (id: string) => /(^|\/)(gpt-|o\d|codex)/i.test(id);

/** The tool that works with these models as they are. */
export function defaultTool(modelIds: string[]): ToolId {
  if (modelIds.some(isClaude)) return "claude";
  if (modelIds.some(isOpenAI)) return "codex";
  return "opencode";
}

/**
 * Tokevo forwards a tool's request in the tool's own API format, so a tool
 * needs a model whose provider speaks it. Null when the choice should work.
 */
export function toolWarning(tool: ToolId, modelIds: string[]): string | null {
  if (modelIds.length === 0) return null;
  if (tool === "claude" && !modelIds.some(isClaude)) {
    return "Claude Code speaks the Anthropic API, and none of your models is a Claude model. OpenCode works with any of them.";
  }
  if (tool === "codex" && !modelIds.some(isOpenAI)) {
    return "Codex speaks the OpenAI Responses API, and none of your models is an OpenAI model. OpenCode works with any of them.";
  }
  return null;
}

const quote = (text: string) => `'${text.replaceAll("'", "'\\''")}'`;

/** One paste that installs the CLI, signs in and opens the tool. */
export function launchCommand(input: { tool: "claude" | "codex" | "opencode"; cli: string; webOrigin: string; endpoint: string; windows: boolean }): string {
  if (input.windows) {
    const ps = (text: string) => `'${text.replaceAll("'", "''")}'`;
    return `& ([scriptblock]::Create((iwr -useb ${ps(`${input.webOrigin}/install.ps1`)}))) -ApiUrl ${ps(input.endpoint)}\n${input.cli} launch ${input.tool}`;
  }
  return `curl -fsSL ${quote(`${input.webOrigin}/install.sh`)} | bash -s -- --api-url ${quote(input.endpoint)} &&\nPATH="$HOME/.local/bin:$PATH" ${input.cli} launch ${input.tool}`;
}

export function agentPrompt(webOrigin: string): string {
  return `Connect this project to Tokevo.\nRead ${webOrigin}/llms.txt and follow it.\nAsk me before you change anything else.`;
}

export function envSnippet(endpoint: string, key: string): string {
  return `OPENAI_BASE_URL=${endpoint}/v1\nOPENAI_API_KEY=${key}`;
}

// ── People ───────────────────────────────────────────────────────────────

const EMAIL = /^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$/;

/** Emails out of pasted text, and what was left over. "Maya <maya@x.io>" works. */
export function parseEmails(raw: string): { emails: string[]; rejected: string[] } {
  const emails = new Set<string>();
  const rejected: string[] = [];
  for (const part of raw.split(/[,;\n\r\t]+/)) {
    const text = part.trim();
    if (!text) continue;
    const bracketed = /<([^<>]+)>/.exec(text);
    for (const word of bracketed ? [bracketed[1].trim()] : text.split(/\s+/)) {
      if (EMAIL.test(word)) emails.add(word.toLowerCase());
      else rejected.push(word);
    }
  }
  return { emails: [...emails], rejected };
}

const PUBLIC_MAIL = /^(gmail|googlemail|outlook|hotmail|live|yahoo|icloud|me|proton|protonmail|gmx|aol|mail|localhost|example|local)$/i;

/** "sam@acme-labs.com" suggests "Acme Labs"; a personal mailbox suggests nothing. */
export function suggestedTeamName(email: string | null | undefined): string {
  const host = (email ?? "").split("@")[1] ?? "";
  const labels = host.split(".");
  if (labels.length < 2) return "";
  const secondLevel = labels.length > 2 && /^(com?|org|net|ac|gov|edu)$/i.test(labels[labels.length - 2]);
  const name = labels[labels.length - (secondLevel ? 3 : 2)] ?? "";
  if (!name || PUBLIC_MAIL.test(name)) return "";
  return name.split("-").filter(Boolean).map((word) => word[0].toUpperCase() + word.slice(1)).join(" ");
}

/** The budget that stops each person's requests at a monthly amount, if there is one. */
export function perPersonLimit(policies: UsageLimitPolicy[], organizationId: number): UsageLimitPolicy | undefined {
  return policies.find(
    (policy) =>
      policy.scope_kind === "organization" &&
      Number(policy.organization_id ?? policy.scope_id) === organizationId &&
      policy.allocation === "per_user" &&
      policy.enabled &&
      policy.enforcement_mode === "block" &&
      policy.window_kind === "calendar_month" &&
      policy.limit_usd != null &&
      !policy.exclude_org_key &&
      !(policy.model_ids?.length || policy.model_patterns?.length || policy.provider || policy.model || policy.source),
  );
}

/** A provider error in words an administrator can act on. */
export function providerProblem(message: string): string {
  const status = /status (\d{3})/.exec(message)?.[1];
  if (status === "401" || status === "403") return "The provider refused this key. Check that it is complete, active and allowed to list models.";
  if (status === "404" || status === "405" || status === "501") {
    return "This address has no model list. Check that it ends where the API starts, usually /v1. If the provider cannot list its models, turn on Advanced and type the model IDs.";
  }
  if (status === "429") return "The provider is limiting requests for this key. Wait a moment and try again.";
  if (status) return `The provider answered with an error (${status}). Try again, or check its status page.`;
  // The server answers "Failed to preview…" without a cause when it got no HTTP answer.
  if (/^failed to preview|no such host|connection refused|dial tcp|timeout|deadline|i\/o|network|unreachable|TLS|certificate/i.test(message)) {
    return "Tokevo could not reach this address. Check it for typing errors. It must be reachable from the Tokevo server, not only from your computer.";
  }
  return message;
}

// ── Receipt ──────────────────────────────────────────────────────────────

/** The fixed-text model a demo install starts with. */
export function isDemoModel(id: string): boolean {
  return /(^|\/)usagestub/i.test(id);
}

/** A single request often costs less than a cent, so small amounts keep their digits. */
export function requestCost(usd: string | number): string {
  const amount = Number(usd);
  if (!Number.isFinite(amount)) return "Not known yet";
  if (amount === 0) return "$0.00";
  if (amount < 0.000001) return "under $0.000001";
  return `$${amount >= 1 ? amount.toFixed(2) : amount.toFixed(6).replace(/0{1,4}$/, "")}`;
}
