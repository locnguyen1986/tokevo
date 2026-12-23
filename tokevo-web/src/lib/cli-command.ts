import { apiOrigin } from "./api-origin";

const BAND_HOSTS: ReadonlyArray<readonly [hosts: readonly string[], command: string]> = [
  [["api-stag.example.com", "stag.example.com"], "tokevo-stag"],
  [["api-dev.example.com", "dev.example.com"], "tokevo-dev"],
];

const DEFAULT_CLI_COMMAND = "tokevo";

export function cliCommandName(origin: string = apiOrigin()): string {
  let host: string;
  try {
    host = new URL(origin).hostname.toLowerCase();
  } catch {
    return DEFAULT_CLI_COMMAND;
  }
  for (const [hosts, command] of BAND_HOSTS) {
    if (hosts.includes(host)) return command;
  }
  return DEFAULT_CLI_COMMAND;
}
