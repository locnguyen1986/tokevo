import { ApiError, fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const INVITES = `${TOKEVO_API_BASE_URL}v1/invites`;

export interface InvitePreview {
  email: string;
  role: "admin" | "billing_admin" | "member";
  organization_id: number;
  organization_name: string;
  expires_at?: string;
  teams: { id: number; name: string }[];
  unavailable_team_ids: number[];
  completed: boolean;
}

export interface InviteAcceptance {
  organization_id: number;
  role: string;
  user_id: number;
  unavailable_team_ids: number[];
  completed: boolean;
}

export const inviteService = {
  preview: async (token: string): Promise<InvitePreview> => {
    try {
      const resp = await fetchJsonWithAuth<{ data: InvitePreview }>(
        `${INVITES}/${encodeURIComponent(token)}`,
      );
      return resp.data;
    } catch (error) {
      if (error instanceof ApiError && error.status === 404) {
        throw new ApiError(404, "This invitation link is unavailable. It may have been revoked. Ask an organization administrator for a new invitation.", error.code);
      }
      throw error;
    }
  },

  accept: async (token: string): Promise<InviteAcceptance> => {
    const resp = await fetchJsonWithAuth<{ data: InviteAcceptance }>(
      `${INVITES}/${encodeURIComponent(token)}/accept`,
      { method: "POST" },
    );
    return resp.data;
  },
};
