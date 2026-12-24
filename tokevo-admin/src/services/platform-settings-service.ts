import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export const platformSettingsService = {
  list: async (): Promise<{ data: AdminConfigEntry[] }> => {
    return fetchJsonWithAuth<{ data: AdminConfigEntry[] }>(
      `${TOKEVO_API_BASE_URL}v1/admin/config`,
    );
  },

  update: async (key: string, value: string): Promise<AdminConfigEntry> => {
    return fetchJsonWithAuth<AdminConfigEntry>(
      `${TOKEVO_API_BASE_URL}v1/admin/config/${encodeURIComponent(key)}`,
      {
        method: "PATCH",
        body: JSON.stringify({ value }),
      },
    );
  },

  resetKey: async (key: string): Promise<AdminConfigEntry> => {
    return fetchJsonWithAuth<AdminConfigEntry>(
      `${TOKEVO_API_BASE_URL}v1/admin/config/${encodeURIComponent(key)}/override`,
      { method: "DELETE" },
    );
  },

  reloadFromEnv: async (): Promise<{ message: string }> => {
    return fetchJsonWithAuth<{ message: string }>(
      `${TOKEVO_API_BASE_URL}v1/admin/config/reload-env`,
      { method: "POST" },
    );
  },
};
