import { quoteMcpShellArgument } from "@/lib/mcp-command";

export function mcpAddCommand(endpoint: string): string {
  return `claude mcp add --transport http tokevo ${quoteMcpShellArgument(endpoint)}`;
}
