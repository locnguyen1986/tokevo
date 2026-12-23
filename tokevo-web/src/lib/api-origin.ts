declare const TOKEVO_API_BASE_URL: string;

export function apiOrigin(): string {
  const page =
    typeof window !== "undefined" && window.location
      ? window.location.origin
      : "http://localhost";
  try {
    const url = new URL(TOKEVO_API_BASE_URL, page).toString();
    return url.endsWith("/") ? url : `${url}/`;
  } catch {
    return page.endsWith("/") ? page : `${page}/`;
  }
}

export function apiUrl(path: string): string {
  return apiOrigin() + path.replace(/^\/+/, "");
}
