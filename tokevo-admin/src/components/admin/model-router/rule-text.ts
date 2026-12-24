import type { ModelRouterRule, ModelRouterRuleWhen } from "@/services/model-router-service";

export const RULE_MODE_LABEL: Record<ModelRouterRule["mode"], string> = {
  shadow: "Shadow: record only",
  canary: "Canary: part of the traffic",
  on: "On: every match",
};

export const API_LABEL: Record<string, string> = {
  chat: "Chat Completions",
  messages: "Messages",
  responses: "Responses",
};

export function ruleCondition(when: ModelRouterRuleWhen, teams: { id: number; name: string }[]): string {
  const any = (values: string[]) => values.join(" or ");
  const parts: string[] = [];
  if (when.team) parts.push(`team ${any(when.team.map((id) => teams.find((t) => t.id === id)?.name ?? String(id)))}`);
  if (when.tag) parts.push(`tag ${any(when.tag)}`);
  if (when.api) parts.push(any(when.api.map((a) => API_LABEL[a] ?? a)));
  if (when.tools !== undefined) parts.push(when.tools ? "with tools" : "without tools");
  if (when.min_input_tokens) parts.push(`at least ${when.min_input_tokens} input tokens`);
  if (when.max_input_tokens) parts.push(`at most ${when.max_input_tokens} input tokens`);
  if (when.tier) parts.push(`difficulty ${any(when.tier)}`);
  if (when.task) parts.push(`work ${any(when.task)}`);
  return parts.length > 0 ? parts.join(", ") : "every request";
}
