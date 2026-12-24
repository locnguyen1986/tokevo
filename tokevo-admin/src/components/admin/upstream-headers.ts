// Upstream headers: extra request headers sent with a provider's own key on
// every upstream call (for example Anthropic's anthropic-workspace-id). The
// backend validates them (credentialsource.NormalizeUpstreamHeaders); this
// mirrors its rules so the form can say what is wrong before saving.

export interface UpstreamHeaderRow {
  name: string;
  value: string;
}

export const MAX_UPSTREAM_HEADERS = 16;

// Names Tokevo sets itself; mirrors reservedUpstreamHeaders in
// tokevo-services/services/core/internal/domain/routing/credentialsource/headers.go.
const RESERVED = new Set(
  [
    "authorization",
    "proxy-authorization",
    "x-api-key",
    "api-key",
    "x-goog-api-key",
    "cookie",
    "set-cookie",
    "host",
    "content-length",
    "content-type",
    "content-encoding",
    "accept-encoding",
    "transfer-encoding",
    "connection",
    "keep-alive",
    "proxy-connection",
    "proxy-authenticate",
    "te",
    "trailer",
    "upgrade",
    "expect",
    "forwarded",
    "x-forwarded-for",
    "x-forwarded-host",
    "x-forwarded-proto",
    "x-real-ip",
  ],
);
const RESERVED_PREFIXES = ["x-tokevo-", "x-principal-", "x-user-", "x-auth-"];
const TOKEN = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;
const VALUE = /^[\t\x20-\x7e]*$/;

export function rowsFromHeaders(headers?: Record<string, string> | null): UpstreamHeaderRow[] {
  return Object.entries(headers ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, value]) => ({ name, value }));
}

// headersFromRows drops rows left entirely blank (an added row never filled).
export function headersFromRows(rows: UpstreamHeaderRow[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const row of rows) {
    const name = row.name.trim();
    const value = row.value.trim();
    if (!name && !value) continue;
    out[name] = value;
  }
  return out;
}

// upstreamHeadersError is the first problem with the rows, or null.
export function upstreamHeadersError(rows: UpstreamHeaderRow[]): string | null {
  const seen = new Set<string>();
  let count = 0;
  for (const row of rows) {
    const name = row.name.trim();
    const value = row.value.trim();
    if (!name && !value) continue;
    count++;
    if (!name) return "Every upstream header needs a name.";
    if (!TOKEN.test(name)) return `"${name}" is not a valid header name.`;
    const lower = name.toLowerCase();
    if (RESERVED.has(lower) || RESERVED_PREFIXES.some((p) => lower.startsWith(p))) {
      return `"${name}" is set by Tokevo and cannot be configured.`;
    }
    if (seen.has(lower)) return `"${name}" is listed twice.`;
    seen.add(lower);
    if (!value) return `"${name}" needs a value.`;
    if (!VALUE.test(value)) return `"${name}" has characters a header cannot carry.`;
  }
  if (count > MAX_UPSTREAM_HEADERS) return `At most ${MAX_UPSTREAM_HEADERS} upstream headers are allowed.`;
  return null;
}
