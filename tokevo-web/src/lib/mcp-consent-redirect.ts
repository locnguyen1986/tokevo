import { URL_PARAM } from "@/constants";

export function mcpConsentRedirect(searchStr: string | undefined): string | null {
  const search = searchStr ?? "";
  if (!new URLSearchParams(search).has("client_id")) return null;
  return `/mcp/authorize${search.startsWith("?") ? search : `?${search}`}`;
}

export function loginReturnTarget(href: string): string {
  const url = new URL(href);
  if (url.pathname.replace(/\/+$/, "") === "/mcp/authorize") return url.pathname + url.search;
  const redirectParam = url.searchParams.get(URL_PARAM.REDIRECT);
  if (redirectParam && redirectParam.startsWith("/")) return redirectParam;
  return url.pathname + url.search;
}
