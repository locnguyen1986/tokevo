import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export interface ConnectedComputer {
  id: string;
  name: string;
  organization_id: number;
  user_id: number;
  models: string[];
  base_url: string;
  online: boolean;
  created_at: string;
  last_seen_at: string;
}

const BASE = () => `${TOKEVO_API_BASE_URL}v1/admin/models/computers`;

export const computersService = {
  list: async (): Promise<ConnectedComputer[]> => {
    const res = await fetchJsonWithAuth<{ data?: ConnectedComputer[] }>(BASE());
    return res.data ?? [];
  },
  remove: (id: string) => fetchJsonWithAuth<void>(`${BASE()}/${encodeURIComponent(id)}`, { method: "DELETE" }),
};
