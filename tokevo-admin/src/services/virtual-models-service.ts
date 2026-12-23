import { fetchJsonWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

// Virtual models (ADR-0005): a model id that names an ordered chain of catalog
// models. A Messages request naming it is served by the first candidate that
// accepts it, falling back down the chain before anything reaches the client.

export interface VirtualModel {
  id: string;
  display_name: string;
  description: string;
  enabled: boolean;
  candidates: string[];
  fallback_on: number[];
  max_attempts: number;
  created_at: string;
  updated_at: string;
}

export interface VirtualModelInput {
  id?: string;
  display_name: string;
  description: string;
  enabled: boolean;
  candidates: string[];
  fallback_on: number[];
  /** 0 means every candidate. */
  max_attempts: number;
}

const BASE = () => `${TOKEVO_API_BASE_URL}v1/admin/models/virtual`;
// The id contains a slash and is matched by a wildcard: each segment is
// encoded, the slashes are kept.
const itemUrl = (id: string) => `${BASE()}/${id.split("/").map(encodeURIComponent).join("/")}`;

export const virtualModelsService = {
  list: async (): Promise<VirtualModel[]> => {
    const res = await fetchJsonWithAuth<{ data?: VirtualModel[] }>(BASE());
    return res.data ?? [];
  },
  create: (input: VirtualModelInput) =>
    fetchJsonWithAuth<VirtualModel>(BASE(), { method: "POST", body: JSON.stringify(input) }),
  update: (id: string, input: VirtualModelInput) =>
    fetchJsonWithAuth<VirtualModel>(itemUrl(id), { method: "PUT", body: JSON.stringify(input) }),
  remove: (id: string) => fetchJsonWithAuth<void>(itemUrl(id), { method: "DELETE" }),
};
