import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const SETTING = `${TOKEVO_API_BASE_URL}v1/admin/config/CLI_COMMAND`;

export const cliCommandService = {
  save: async (name: string): Promise<string> => {
    const entry = await fetchJsonWithAuth<{ config_value?: string }>(SETTING, { method: "PATCH", body: JSON.stringify({ value: name }) });
    return entry.config_value ?? "";
  },
};
