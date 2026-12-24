import type { McpConfiguration, McpScope } from "@/services/mcp-service";
import type { UserOrganization } from "@/services/organization-service";

export const MCP_SCOPE_LABELS: Record<McpScope, string> = {
  "tokevo.usage.read": "Usage analytics — requests, tokens and usage cost",
  "tokevo.insights.read": "Insights — activity and coding sessions",
  "tokevo.insights.summaries.read": "Generated summaries — potentially sensitive content",
};

export function defaultMcpOrganization(organizations: readonly UserOrganization[], requested: number | null, activeId: number | null | undefined): number | null {
  if (requested !== null) return organizations.some((organization) => organization.id === requested) ? requested : null;
  return organizations.find((organization) => organization.is_personal)?.id
    ?? organizations.find((organization) => organization.id === activeId)?.id
    ?? organizations.find((organization) => organization.active)?.id
    ?? organizations[0]?.id
    ?? null;
}

export function initialMcpConsent(scope: string): McpScope[] {
  return scope.split(" ").filter((entry) => entry !== "tokevo.insights.summaries.read") as McpScope[];
}

export function toggleMcpConsent(consent: readonly McpScope[], scope: McpScope, checked: boolean): McpScope[] {
  if (checked) return consent.includes(scope) ? [...consent] : [...consent, scope];
  return consent.filter((entry) => entry !== scope && !(scope === "tokevo.insights.read" && entry === "tokevo.insights.summaries.read"));
}

interface McpRedirectTarget {
  host: string;
  loopback: boolean;
}

export function mcpRedirectTarget(redirectUri: string): McpRedirectTarget {
  const url = new URL(redirectUri);
  return { host: url.host, loopback: url.protocol === "http:" && ["127.0.0.1", "localhost", "[::1]"].includes(url.hostname) };
}

interface McpApproveInput {
  organizationName: string | null;
  configuration: McpConfiguration | null;
  configurationLoading: boolean;
  configurationError: string | null;
  consentValid: boolean;
  canAdminister: boolean | null;
}

export type McpApproveBlocker =
  | { kind: "organization"; message: string }
  | { kind: "loading"; message: string }
  | { kind: "unavailable"; message: string }
  | { kind: "unconfigured"; message: string }
  | { kind: "disabled"; message: string; canEnable: boolean }
  | { kind: "consent"; message: string };

export function mcpApproveBlocker(input: McpApproveInput): McpApproveBlocker | null {
  const name = input.organizationName;
  if (!name) return { kind: "organization", message: "Choose the organization this connection reads from." };
  if (input.configurationError) return { kind: "unavailable", message: `Could not check MCP for ${name}: ${input.configurationError}` };
  if (input.configurationLoading || !input.configuration) return { kind: "loading", message: `Checking whether MCP is on for ${name}…` };
  if (!input.configuration.configured) return { kind: "unconfigured", message: "MCP connections are not configured on this Tokevo deployment. Contact your Tokevo operator." };
  if (!input.configuration.enabled) {
    if (input.canAdminister === null) return { kind: "disabled", canEnable: false, message: `MCP is turned off for ${name}. Checking whether you can turn it on…` };
    return input.canAdminister
      ? { kind: "disabled", canEnable: true, message: `MCP is turned off for ${name}. As an administrator you can turn it on here; members can then connect their own clients.` }
      : { kind: "disabled", canEnable: false, message: `MCP is turned off for ${name}. Ask an organization administrator to turn it on in Organization settings → MCP, or choose another organization.` };
  }
  if (!input.consentValid) return { kind: "consent", message: "Select at least one data category to share." };
  return null;
}

export function mcpDecisionError(error: unknown): string {
  const message = error instanceof Error ? error.message : "";
  if (message === "invalid_request" || message === "invalid_grant") return "This connection request is no longer valid. Restart the connection from your client.";
  if (message === "access_denied") return "You are not a member of that organization any more. Choose another organization.";
  if (message === "temporarily_unavailable") return "Tokevo could not record your decision right now. Try again in a moment.";
  return message || "Tokevo could not record your decision. Try again.";
}
