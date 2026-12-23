import type { OrganizationDomain } from "@/services/admin-service";

export function normalizeDomainInput(input: string): string {
  let value = input.trim().toLowerCase();
  const at = value.lastIndexOf("@");
  if (at >= 0) value = value.slice(at + 1);
  return value.replace(/^https?:\/\//, "").replace(/\/.*$/, "").replace(/\.$/, "");
}

type DomainBadge = { label: string; tone: "verified" | "pending" | "warning" };

export function domainBadge(domain: OrganizationDomain): DomainBadge {
  if (domain.status !== "verified") return { label: "Pending verification", tone: "pending" };
  if (domain.failing_since) return { label: "Record missing", tone: "warning" };
  if (domain.verification_method === "legacy") return { label: "Verified (legacy)", tone: "verified" };
  return { label: "Verified", tone: "verified" };
}

export function sortDomains(domains: OrganizationDomain[]): OrganizationDomain[] {
  return [...domains].sort((a, b) =>
    a.status === b.status ? a.domain.localeCompare(b.domain) : a.status === "verified" ? -1 : 1,
  );
}
