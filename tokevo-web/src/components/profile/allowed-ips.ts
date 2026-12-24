export const MAX_ALLOWED_IPS = 20;

export function parseAllowedIps(text: string): string[] {
  return [...new Set(text.split(/[\s,;]+/).filter(Boolean))];
}

export function describeAllowedIps(allowed: string[] | undefined): string {
  if (!allowed?.length) return "Any address";
  if (allowed.length <= 3) return allowed.join(", ");
  return `${allowed.slice(0, 2).join(", ")} and ${allowed.length - 2} more`;
}
