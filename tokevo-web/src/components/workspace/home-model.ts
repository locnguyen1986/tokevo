type HomeRange = "7d" | "30d";
type HomeScope = "me" | "org";

export function homeScope(
  personal: boolean,
  canReadOrganization: boolean,
): HomeScope {
  return !personal && canReadOrganization ? "org" : "me";
}

export function investigationSearch(
  org: number,
  scope: HomeScope,
  range: HomeRange,
  extra: Record<string, string | number> = {},
) {
  return { ...extra, org, scope, range, metric: "cost", sort: "cost" };
}
