import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export type AgentStatus = "active" | "disabled";

export type AgentCaptureMode = "inherit" | "metadata_only" | "off";

export interface ManagedAgent {
  id: string;
  name: string;
  description: string;
  team_id?: number;
  status: AgentStatus;
  revision: number;
  active_keys: number;
  last_used_at?: string;
  created_at: string;
  updated_at: string;
  disabled_at?: string;
  created_by: { name?: string; left_organization: boolean };
  principal_user_id: number;
  can_manage: boolean;
  capture_mode?: AgentCaptureMode;
}

export type AgentKeyStatus = "active" | "disabled" | "expired" | "revoked";

export interface AgentKey {
  id: string;
  name: string;
  prefix: string;
  suffix: string;
  kind: string;
  status: AgentKeyStatus;
  created_at: string;
  expires_at: string;
  last_used_at?: string;
  revoked_at?: string;
  allowed_ips?: string[];
}

export interface AgentEvent {
  occurred_at: string;
  action: string;
  actor_id?: number;
  actor_name?: string;
  detail?: Record<string, unknown>;
}

export interface ListAgentsResponse {
  organization_id: number;
  can_manage: boolean;
  can_manage_org_agents: boolean;
  manageable_team_ids: number[];
  agents: ManagedAgent[];
}

interface CreateAgentRequest {
  name: string;
  description?: string;
  team_id?: number;
  capture_mode?: AgentCaptureMode;
  first_key?: { name: string; expires_in_days: number };
}

export interface CreatedAgent {
  agent: ManagedAgent;
  key?: AgentKey;
  secret?: string;
}

interface UpdateAgentRequest {
  expected_revision: number;
  name?: string;
  description?: string;
  capture_mode?: AgentCaptureMode;
}

const BASE = () => `${TOKEVO_API_BASE_URL}auth/service-accounts`;
const one = (id: string) => `${BASE()}/${encodeURIComponent(id)}`;

export const agentService = {
  list: (): Promise<ListAgentsResponse> => fetchJsonWithAuth<ListAgentsResponse>(BASE()),

  get: (id: string): Promise<{ agent: ManagedAgent; can_manage: boolean }> =>
    fetchJsonWithAuth<{ agent: ManagedAgent; can_manage: boolean }>(one(id)),

  create: (body: CreateAgentRequest): Promise<CreatedAgent> =>
    fetchJsonWithAuth<CreatedAgent>(BASE(), { method: "POST", body: JSON.stringify(body) }),

  update: async (id: string, body: UpdateAgentRequest): Promise<ManagedAgent> =>
    (await fetchJsonWithAuth<{ agent: ManagedAgent }>(one(id), { method: "PATCH", body: JSON.stringify(body) })).agent,

  setDisabled: async (id: string, disabled: boolean): Promise<ManagedAgent> =>
    (await fetchJsonWithAuth<{ agent: ManagedAgent }>(`${one(id)}/${disabled ? "disable" : "enable"}`, { method: "POST" })).agent,

  remove: async (id: string): Promise<void> => {
    await fetchJsonWithAuth<void>(one(id), { method: "DELETE" });
  },

  listKeys: async (id: string): Promise<{ keys: AgentKey[]; callerIp?: string }> => {
    const answer = await fetchJsonWithAuth<{ keys: AgentKey[]; caller_ip?: string }>(`${one(id)}/keys`);
    return { keys: answer.keys ?? [], callerIp: answer.caller_ip };
  },

  setKeyAllowedIps: async (id: string, keyId: string, allowed: string[]): Promise<void> => {
    await fetchJsonWithAuth<{ key: AgentKey }>(`${one(id)}/keys/${encodeURIComponent(keyId)}`, { method: "PATCH", body: JSON.stringify({ allowed_ips: allowed }) });
  },

  createKey: (id: string, body: { name: string; expires_in_days: number }): Promise<{ key: AgentKey; secret: string }> =>
    fetchJsonWithAuth<{ key: AgentKey; secret: string }>(`${one(id)}/keys`, { method: "POST", body: JSON.stringify(body) }),

  revokeKey: async (id: string, keyId: string): Promise<void> => {
    await fetchJsonWithAuth<void>(`${one(id)}/keys/${encodeURIComponent(keyId)}`, { method: "DELETE" });
  },

  activity: async (id: string): Promise<AgentEvent[]> =>
    (await fetchJsonWithAuth<{ events: AgentEvent[] }>(`${one(id)}/activity`)).events ?? [],
};
