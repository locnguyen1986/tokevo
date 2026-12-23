// Reads the signed-in person's permissions. Roles and grants are managed in
// the platform console.

import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

type ScopeKind = "platform" | "org";

export interface RBACAssignment {
  ID: number;
  PublicID: string;
  PrincipalKind: "user" | "api_key";
  PrincipalID: number;
  RoleID: number;
  RoleName: string;
  ScopeKind: ScopeKind;
  ScopeID: number | null;
  GrantedByUserID?: number | null;
  GrantedAt: string;
  ExpiresAt: string | null;
  Reason?: string | null;
}

export interface RBACSnapshot {
  user_id: number;
  is_api_key: boolean;
  assignments: RBACAssignment[];
  permissions: Record<string, Record<string, boolean>>;
  loaded_at: string;
  version: number;
}

interface APIResource<T> {
  data: T;
}

export const rbacService = {
  /** The caller's own permissions, in every scope. */
  myPermissions: (): Promise<RBACSnapshot> =>
    fetchJsonWithAuth<APIResource<RBACSnapshot>>(
      `${TOKEVO_API_BASE_URL}v1/me/permissions`,
    ).then((r) => r.data),
};
