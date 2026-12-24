import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const READ = `${TOKEVO_API_BASE_URL}v1/prompts`;
const WRITE = `${TOKEVO_API_BASE_URL}v1/admin/active-org/prompts`;

export interface Prompt {
  name: string;
  description?: string;
  live_version: number;
  latest_version: number;
  created_at: string;
  updated_at: string;
}

export interface PromptVersion {
  name: string;
  version: number;
  live: boolean;
  text: string;
  variables: string[];
  tag: string;
  note?: string;
  created_by?: string;
  created_at: string;
}

export interface PromptDraft {
  name: string;
  description: string;
  text: string;
}

export interface PromptHistory {
  prompt: Prompt;
  data: PromptVersion[];
}

const at = (base: string, name: string, rest = "") => `${base}/${encodeURIComponent(name)}${rest}`;

function send(url: string, method: "POST" | "PUT", body: unknown): Promise<Prompt> {
  return fetchJsonWithAuth<Prompt>(url, { method, body: JSON.stringify(body) });
}

export const promptService = {
  list: () => fetchJsonWithAuth<{ data: Prompt[] }>(READ).then((r) => r.data ?? []),
  history: (name: string) => fetchJsonWithAuth<PromptHistory>(at(READ, name, "/versions")),
  create: (draft: PromptDraft) => send(WRITE, "POST", draft),
  addVersion: (name: string, version: { text: string; note: string; live: boolean }) => send(at(WRITE, name, "/versions"), "POST", version),
  setLive: (name: string, version: number) => send(at(WRITE, name, "/live"), "PUT", { version }),
  remove: async (name: string): Promise<void> => {
    await fetchJsonWithAuth<void>(at(WRITE, name), { method: "DELETE" });
  },
};
