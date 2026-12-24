import type { BreakdownRow } from "@tokevo/analytics";

export interface VersionUsage {
  requests: number;
  cost: number;
}

export function promptNameFrom(raw: string): string {
  return raw
    .toLowerCase()
    .replace(/[^a-z0-9._-]+/g, "-")
    .replace(/^[^a-z0-9]+/, "")
    .slice(0, 48);
}

export function variablesOf(text: string): string[] {
  return [...new Set([...text.matchAll(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g)].map((m) => m[1]))];
}

export function usageByVersion(rows: BreakdownRow[], name: string): Map<number, VersionUsage> {
  const prefix = `prompt:${name}@`;
  const out = new Map<number, VersionUsage>();
  for (const row of rows) {
    const version = row.key.startsWith(prefix) ? Number(row.key.slice(prefix.length)) : 0;
    if (Number.isInteger(version) && version > 0) out.set(version, { requests: row.request_count, cost: Number(row.estimated_cost_usd) });
  }
  return out;
}

export type DiffLine = { kind: "same" | "added" | "removed"; text: string };

const MAX_DIFF_LINES = 1000;

export function diffLines(before: string, after: string): DiffLine[] | null {
  const a = before.split("\n");
  const b = after.split("\n");
  if (a.length > MAX_DIFF_LINES || b.length > MAX_DIFF_LINES) return null;
  const common = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      common[i][j] = a[i] === b[j] ? common[i + 1][j + 1] + 1 : Math.max(common[i + 1][j], common[i][j + 1]);
    }
  }
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      out.push({ kind: "same", text: a[i] });
      i++;
      j++;
    } else if (i < a.length && (j === b.length || common[i + 1][j] >= common[i][j + 1])) {
      out.push({ kind: "removed", text: a[i++] });
    } else {
      out.push({ kind: "added", text: b[j++] });
    }
  }
  return out;
}

export function fetchExample(promptsUrl: string, name: string): string {
  return `curl ${promptsUrl}/${name} \\
  -H "Authorization: Bearer $TOKEVO_API_KEY"`;
}
