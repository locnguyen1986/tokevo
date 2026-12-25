import { fetchJsonWithAuth } from "@tokevo/session/api-client";
import { notifyAdminWriteOccurred } from "@/stores/admin-store";

declare const TOKEVO_API_BASE_URL: string;

const BASE = `${TOKEVO_API_BASE_URL}v1/admin/sign-in-methods`;

export type SignInMethodId = "google" | "microsoft" | "password" | "email_code" | "self_signup" | "admin_second_factor";

export interface SignInMethod {
  id: SignInMethodId;
  label: string;
  kind: "identity_provider" | "tokevo";
  enabled: boolean;
  available: boolean;
  reason?: string;
  source: "console" | "env";
  default_enabled: boolean;
  note?: string;
}

export interface SignInMethodsResponse {
  methods: SignInMethod[];
  self_signup: SignInMethod;
  admin_second_factor: SignInMethod;
  auth_reachable: boolean;
  hot: boolean;
}

export type SignInMethodsPatch = Partial<Record<SignInMethodId, boolean>>;

export const signInMethodsService = {
  get: () => fetchJsonWithAuth<SignInMethodsResponse>(BASE),

  async update(patch: SignInMethodsPatch): Promise<SignInMethodsResponse> {
    const result = await fetchJsonWithAuth<SignInMethodsResponse>(BASE, {
      method: "PUT",
      body: JSON.stringify(patch),
    });
    notifyAdminWriteOccurred();
    return result;
  },

  async reset(): Promise<SignInMethodsResponse> {
    const result = await fetchJsonWithAuth<SignInMethodsResponse>(`${BASE}/override`, {
      method: "DELETE",
    });
    notifyAdminWriteOccurred();
    return result;
  },
};
