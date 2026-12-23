import { type AnalyticsSource, createHttpAnalyticsSource } from "@tokevo/analytics";

import { fetchJsonWithAuth, fetchWithAuth } from "@tokevo/session/api-client";

declare const TOKEVO_API_BASE_URL: string;

const VALUE_DOCS =
  "https://github.com/locnguyen1986/tokevo/blob/main/tokevo-services/docs/reference/value-outcomes.md";
async function fetchBlobWithAuth(url: string, init?: RequestInit): Promise<Blob> {
  const res = await fetchWithAuth(url, { ...init });
  if (!res.ok) {
    throw new Error(`Export failed (${res.status})`);
  }
  return res.blob();
}

export function platformAnalyticsSource(identity: { userId: string | number }): AnalyticsSource {
  return createHttpAnalyticsSource({
    key: `platform:u${identity.userId}`,
    title: "Platform",
    description: "Every organization on this deployment.",
    base: `${TOKEVO_API_BASE_URL}v1/admin/analytics`,
    fetchJson: fetchJsonWithAuth,
    valueDocsHref: VALUE_DOCS,
    fetchBlob: fetchBlobWithAuth,
    dimensions: ["workload_class", "tag", "organization", "model", "provider"],
    filterKeys: ["organizationId", "model", "provider", "tag"],
    supportsRequests: false,
    supportsCostToServe: true,
  });
}
