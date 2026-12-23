// The editable part of a model's catalog entry that the model form does not
// carry: architecture, accepted parameters, tags and notes.

export const INSTRUCT_TYPES = [
  "none",
  "airoboros",
  "alpaca",
  "alpaca-modif",
  "chatml",
  "claude",
  "code-llama",
  "gemma",
  "llama2",
  "llama3",
  "mistral",
  "nemotron",
  "neural",
  "openchat",
  "phi3",
  "rwkv",
  "vicuna",
  "zephyr",
  "deepseek-r1",
  "deepseek-v3.1",
  "qwq",
  "qwen3",
];

export const TOKENIZERS = [
  "Router",
  "Media",
  "Other",
  "GPT",
  "Claude",
  "Gemini",
  "Grok",
  "Cohere",
  "Nova",
  "Qwen",
  "Yi",
  "DeepSeek",
  "Mistral",
  "Llama2",
  "Llama3",
  "Llama4",
  "PaLM",
  "RWKV",
  "Qwen3",
];

export const PARAMETER_NAMES = [
  "temperature",
  "top_p",
  "top_k",
  "presence_penalty",
  "repetition_penalty",
  "frequency_penalty",
  "max_tokens",
  "logit_bias",
  "logprobs",
  "top_logprobs",
  "seed",
  "response_format",
  "structured_outputs",
  "stop",
  "tools",
  "tool_choice",
  "parallel_tool_calls",
  "include_reasoning",
  "reasoning",
  "web_search_options",
  "verbosity",
];

export const INPUT_MODALITIES = ["text", "image", "file", "audio", "video"];
export const OUTPUT_MODALITIES = ["text", "image", "embedding"];

export const DEFAULT_PARAMETERS = [
  "temperature",
  "top_p",
  "top_k",
  "presence_penalty",
  "repetition_penalty",
  "frequency_penalty",
];

export interface ClientDetailsDraft {
  experimental: boolean;
  tags: string;
  notes: string;
  instruct_type: string;
  tokenizer: string;
  modality: string;
  input_modalities: string[];
  output_modalities: string[];
  param_names: string[];
  defaults: Record<string, string>;
}

type Json = Record<string, unknown>;

const object = (value: unknown): Json => (value && typeof value === "object" && !Array.isArray(value) ? (value as Json) : {});
const strings = (value: unknown): string[] => (Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : []);
const string = (value: unknown): string => (typeof value === "string" ? value : "");

export function clientDetailsDraft(catalog: ModelCatalog): ClientDetailsDraft {
  const architecture = object(catalog.architecture);
  const parameters = object(catalog.supported_parameters);
  return {
    experimental: catalog.experimental === true,
    tags: (catalog.tags ?? []).join(", "),
    notes: catalog.notes ?? "",
    instruct_type: string(architecture.instruct_type),
    tokenizer: string(architecture.tokenizer),
    modality: string(architecture.modality),
    input_modalities: strings(architecture.input_modalities),
    output_modalities: strings(architecture.output_modalities),
    param_names: strings(parameters.names),
    defaults: Object.fromEntries(
      Object.entries(object(parameters.default)).filter(([, v]) => v !== null && v !== undefined).map(([k, v]) => [k, String(v)]),
    ),
  };
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

/** Only what the draft changes: a field left alone is not sent. */
export function clientDetailsPatch(
  catalog: ModelCatalog,
  draft: ClientDetailsDraft,
): { patch: Omit<Partial<ModelCatalog>, "active">; errors: string[] } {
  const before = clientDetailsDraft(catalog);
  const patch: Omit<Partial<ModelCatalog>, "active"> = {};
  const errors: string[] = [];

  if (draft.experimental !== before.experimental) patch.experimental = draft.experimental;
  if (draft.tags !== before.tags) patch.tags = draft.tags.split(",").map((t) => t.trim()).filter(Boolean);
  if (draft.notes !== before.notes) patch.notes = draft.notes;

  const architecture = (d: ClientDetailsDraft) => [d.instruct_type, d.tokenizer, d.modality, d.input_modalities, d.output_modalities];
  if (!same(architecture(draft), architecture(before))) {
    patch.architecture = {
      ...object(catalog.architecture),
      instruct_type: draft.instruct_type.trim() || undefined,
      tokenizer: draft.tokenizer.trim() || undefined,
      modality: draft.modality.trim() || undefined,
      input_modalities: draft.input_modalities.length > 0 ? draft.input_modalities : undefined,
      output_modalities: draft.output_modalities.length > 0 ? draft.output_modalities : undefined,
    };
  }

  if (!same([draft.param_names, draft.defaults], [before.param_names, before.defaults])) {
    const defaults: Json = { ...object(object(catalog.supported_parameters).default) };
    for (const [name, raw] of Object.entries(draft.defaults)) {
      if (raw === before.defaults[name]) continue;
      if (raw.trim() === "") {
        delete defaults[name];
        continue;
      }
      const value = Number(raw);
      if (Number.isFinite(value) && (name !== "top_k" || Number.isInteger(value))) defaults[name] = value;
      else errors.push(`${name} must be a ${name === "top_k" ? "whole number" : "number"}`);
    }
    patch.supported_parameters = {
      ...object(catalog.supported_parameters),
      names: draft.param_names,
      default: Object.keys(defaults).length > 0 ? defaults : undefined,
    };
  }
  return { patch, errors };
}
