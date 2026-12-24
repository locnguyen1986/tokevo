export const AGENT_TYPE_OPTIONS: { value: AgentType; label: string; hint: string }[] = [
  { value: "claude_code", label: "Claude Code", hint: "Anthropic's coding agent" },
  { value: "codex", label: "Codex", hint: "OpenAI's coding agent" },
  { value: "opencode", label: "OpenCode", hint: "The open-source coding agent" },
  { value: "custom", label: "Custom…", hint: "Name your own agent, for example Support assistant" },
];

export const AGENT_LABEL_MAX = 60;

export function agentTypeLabel(type: string | undefined | null): string {
  switch (type) {
    case "claude_code":
      return "Claude Code";
    case "codex":
      return "Codex";
    case "opencode":
      return "OpenCode";
    case "custom":
      return "Custom agent";
    default:
      return "Unassigned";
  }
}

export function agentAssignmentLabel(key: Pick<ApiKey, "agent_type" | "agent_label">): string {
  if (!key.agent_type) return "Unassigned";
  if (key.agent_type === "custom") return key.agent_label?.trim() || "Custom agent";
  return agentTypeLabel(key.agent_type);
}

export function agentClassificationSupported(key: Pick<ApiKey, "agent_revision">): boolean {
  return typeof key.agent_revision === "number";
}

export function agentAssignmentEditable(key: ApiKey, status: string): boolean {
  return agentClassificationSupported(key) && status !== "revoked" && key.kind !== "management" && !key.unbound;
}
