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

export function endpointsText(provider: Pick<Provider, "endpoints">): string {
  return (provider.endpoints ?? []).map((e) => e.url).join("\n");
}

export type ProviderAddressUpdate =
  | { base_url?: string; endpoints?: Endpoint[]; error?: undefined }
  | { error: string };

export function providerAddressUpdate(
  provider: Pick<Provider, "base_url" | "endpoints">,
  form: { base_url: string; endpoints: string },
): ProviderAddressUpdate {
  const stored = provider.endpoints ?? [];
  const baseUrl = form.base_url.trim();
  const baseChanged = baseUrl !== (provider.base_url ?? "").trim();
  const endpointsChanged = form.endpoints.trim() !== endpointsText(provider).trim();

  if (endpointsChanged) {
    const endpoints = parseEndpointsInput(form.endpoints).map(
      (e) => ({ ...stored.find((s) => s.url === e.url), ...e }),
    );
    if (endpoints.length > 0) {
      if (baseChanged && baseUrl && endpoints[0].url !== baseUrl) {
        return { error: "The Base URL is the first endpoint. Change one of the two, or make them match." };
      }
      return { endpoints };
    }
    return baseUrl ? { base_url: baseUrl } : { error: "Enter a Base URL or at least one endpoint." };
  }

  if (!baseChanged) return {};
  if (!baseUrl) return { error: "Enter a Base URL." };
  if (stored.length > 1) {
    return { endpoints: [{ ...stored[0], url: baseUrl }, ...stored.slice(1)] };
  }
  return { base_url: baseUrl };
}
