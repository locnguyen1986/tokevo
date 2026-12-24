import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

declare const TOKEVO_API_BASE_URL: string;

const BASE = `${TOKEVO_API_BASE_URL}v1/admin/traffic-policy`;

export const TRAFFIC_SCOPES = [
  "organization",
  "team",
  "user",
  "key",
  "account",
  "provider",
] as const;

export type TrafficScope = (typeof TRAFFIC_SCOPES)[number];

export interface TrafficLimit {
  concurrent: number;
  rpm: number;
  tpm: number;
}

export interface TrafficEnforcement {
  disable_cooldown: boolean;
  disable_concurrency: boolean;
  disable_rate: boolean;
}

export type TrafficPolicy = Record<TrafficScope, TrafficLimit> & {
  overrides?: Record<string, TrafficLimit>;
  enforce?: TrafficEnforcement;
};

export interface TrafficPolicyBounds {
  max_concurrent: number;
  max_rpm: number;
  max_tpm: number;
  max_overrides: number;
  min_cooldown_seconds: number;
  max_cooldown_seconds: number;
}

export interface TrafficPolicyResponse {
  policy: TrafficPolicy;
  default: TrafficPolicy;
  source: "admin" | "env";
  bounds: TrafficPolicyBounds;
  hot: boolean;
  cooldown_max_seconds: number;
  default_cooldown_max_seconds: number;
}

export const trafficPolicyService = {
  get: (): Promise<TrafficPolicyResponse> =>
    fetchJsonWithAuth<TrafficPolicyResponse>(BASE),

  update: async (
    policy: TrafficPolicy,
    cooldownMaxSeconds: number,
  ): Promise<TrafficPolicyResponse> => {
    const result = await fetchJsonWithAuth<TrafficPolicyResponse>(BASE, {
      method: "PUT",
      body: JSON.stringify({
        ...policy,
        cooldown_max_seconds: cooldownMaxSeconds,
      }),
    });
    notifyAdminWriteOccurred();
    return result;
  },

  reset: async (): Promise<TrafficPolicyResponse> => {
    const result = await fetchJsonWithAuth<TrafficPolicyResponse>(
      `${BASE}/override`,
      { method: "DELETE" },
    );
    notifyAdminWriteOccurred();
    return result;
  },
};
