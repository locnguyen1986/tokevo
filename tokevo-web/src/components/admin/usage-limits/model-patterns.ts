export function patternsFor(id: string): string[] {
  const slash = id.indexOf("/");
  if (slash <= 0) return [];
  const vendor = id.slice(0, slash);
  const segments = id.slice(slash + 1).split("-");
  const out: string[] = [];
  for (let k = segments.length - 1; k >= 1; k--) {
    if (/^\d/.test(segments[k - 1] ?? "")) continue;
    out.push(`${vendor}/${segments.slice(0, k).join("-")}-*`);
  }
  out.push(`${vendor}/*`);
  return [...new Set(out)];
}

export function patternMatches(pattern: string, id: string): boolean {
  return id.toLowerCase().startsWith(pattern.replace(/\*$/, "").toLowerCase());
}
