export type SearchRecord = Record<string, string | number>;

export function validateSearchRecord(search: Record<string, unknown>): SearchRecord {
  const out: SearchRecord = {};
  for (const [k, v] of Object.entries(search)) {
    if (typeof v === "string" && v.trim() !== "") out[k] = v;
    else if (typeof v === "number" && Number.isFinite(v)) out[k] = v;
  }
  return out;
}

export function tidySearch(search: Record<string, string>): SearchRecord {
  const out: SearchRecord = {};
  for (const [k, v] of Object.entries(search)) {
    if (v === "") continue;
    out[k] = /^\d+$/.test(v) ? Number(v) : v;
  }
  return out;
}

export function searchAsStrings(search: SearchRecord): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(search)) out[k] = String(v);
  return out;
}

export function parseIdList(raw: string | undefined): number[] {
  if (!raw) return [];
  const seen = new Set<number>();
  for (const part of raw.split(",")) {
    const n = Number(part);
    if (Number.isInteger(n) && n > 0) seen.add(n);
  }
  return [...seen];
}

export function formatIdList(ids: Iterable<number>): string {
  return [...ids].join(",");
}
