import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export interface CliLoginSessionInfo {
  user_code: string;
  client_name: string;
  installation_id?: string;
  organization_id?: number;
  default_team_id?: number;
  status: string;
  created_at: string;
  expires_at: string;
}

export async function lookupCliLoginSession(
  userCode: string,
): Promise<CliLoginSessionInfo> {
  const params = new URLSearchParams({ user_code: userCode });
  return fetchJsonWithAuth<CliLoginSessionInfo>(
    `${TOKEVO_API_BASE_URL}auth/cli/sessions/lookup?${params.toString()}`,
  );
}

export async function decideCliLoginSession(
  userCode: string,
  approve: boolean,
  organizationId?: number,
  replaceKeyId?: string,
  defaultTeamId?: number,
): Promise<{ status: string }> {
  return fetchJsonWithAuth<{ status: string }>(
    `${TOKEVO_API_BASE_URL}auth/cli/sessions/approve`,
    {
      method: "POST",
      body: JSON.stringify({ user_code: userCode, approve, organization_id: organizationId, replace_key_id: replaceKeyId, default_team_id: defaultTeamId }),
    },
  );
}
