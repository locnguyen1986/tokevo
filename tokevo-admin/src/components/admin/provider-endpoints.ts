// The addresses a provider form sends. The backend uses `endpoints` whenever it
// is present and reads `base_url` only without it, and a provider's API key goes
// to whatever address is stored, so an edit sends only what the operator changed.

export function parseEndpointsInput(input: string): Endpoint[] {
  if (!input.trim()) return [];
  try {
    const parsed = JSON.parse(input);
    return Array.isArray(parsed) ? parsed : [{ url: input }];
  } catch {
    return input
      .split(/[\n,]/)
      .map((url) => url.trim())
      .filter((url) => url)
      .map((url) => ({ url }));
  }
}

/** The Endpoints box text for a stored provider. */
export function endpointsText(provider: Pick<Provider, "endpoints">): string {
  return (provider.endpoints ?? []).map((e) => e.url).join("\n");
}

export type ProviderAddressUpdate =
  | { base_url?: string; endpoints?: Endpoint[]; error?: undefined }
  | { error: string };

/**
 * The address fields of a provider PATCH: nothing when neither box changed.
 * The Base URL is the first endpoint, so changing it alone keeps the others.
 */
export function providerAddressUpdate(
  provider: Pick<Provider, "base_url" | "endpoints">,
  form: { base_url: string; endpoints: string },
): ProviderAddressUpdate {
  const stored = provider.endpoints ?? [];
  const baseUrl = form.base_url.trim();
  const baseChanged = baseUrl !== (provider.base_url ?? "").trim();
  const endpointsChanged = form.endpoints.trim() !== endpointsText(provider).trim();

  if (endpointsChanged) {
    // The box lists only addresses; a line that is still there keeps its
    // weight and priority.
    const endpoints = parseEndpointsInput(form.endpoints).map(
      (e) => ({ ...stored.find((s) => s.url === e.url), ...e }),
    );
    if (endpoints.length > 0) {
      if (baseChanged && baseUrl && endpoints[0].url !== baseUrl) {
        return { error: "The Base URL is the first endpoint. Change one of the two, or make them match." };
      }
      return { endpoints };
    }
    // An emptied box means "use the Base URL".
    return baseUrl ? { base_url: baseUrl } : { error: "Enter a Base URL or at least one endpoint." };
  }

  if (!baseChanged) return {};
  if (!baseUrl) return { error: "Enter a Base URL." };
  if (stored.length > 1) {
    return { endpoints: [{ ...stored[0], url: baseUrl }, ...stored.slice(1)] };
  }
  return { base_url: baseUrl };
}
