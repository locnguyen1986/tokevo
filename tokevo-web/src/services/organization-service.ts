import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

export interface UserOrganization {
  id: number;
  public_id: string;
  name: string;
  slug?: string;
  role?: string;
  active: boolean;
  is_personal?: boolean;
}

export interface PersonalOrgBootstrap {
  state: "pending" | "active" | "failed" | "unavailable";
  organization_id?: number;
}

export interface LoginBootstrap {
  onboarding_eligible?: boolean;
  personal_org?: PersonalOrgBootstrap;
}

interface CreatedOrganization {
  id: number;
  public_id: string;
  name: string;
  slug: string;
}

const ME_ORGANIZATIONS = `${TOKEVO_API_BASE_URL}v1/me/organizations`;
const ME_ACTIVE_ORGANIZATION = `${TOKEVO_API_BASE_URL}v1/me/active-organization`;
const ORGANIZATIONS = `${TOKEVO_API_BASE_URL}v1/organizations`;
const ORGANIZATION_LIST_TIMEOUT_MS = 10_000;

function organizationListSignal(signal?: AbortSignal): AbortSignal {
  return AbortSignal.any([AbortSignal.timeout(ORGANIZATION_LIST_TIMEOUT_MS), ...(signal ? [signal] : [])]);
}

export type OrganizationList = { data: UserOrganization[]; workspace_only?: boolean };

export const organizationService = {
  listMine: async (signal?: AbortSignal): Promise<OrganizationList> =>
    fetchJsonWithAuth<OrganizationList>(ME_ORGANIZATIONS, { signal: organizationListSignal(signal) }),

  setActive: async (
    organizationId: number,
  ): Promise<{ active_organization_id: number }> =>
    fetchJsonWithAuth<{ active_organization_id: number }>(
      ME_ACTIVE_ORGANIZATION,
      {
        method: "PUT",
        body: JSON.stringify({ organization_id: organizationId }),
      },
    ),

  create: async (
    name: string,
    template?: "full_workspace" | "api_only",
  ): Promise<CreatedOrganization> => {
    const resp = await fetchJsonWithAuth<{ data: CreatedOrganization }>(
      ORGANIZATIONS,
      {
        method: "POST",
        body: JSON.stringify({ name, template }),
      },
    );
    return resp.data;
  },
};
