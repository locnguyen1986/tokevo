import type { ScopeKind } from "@/services/rbac-service";

export type Scope = {
  kind: ScopeKind;
  label: string;
  parent?: ScopeKind;
};

// Roles are granted for the whole platform or inside one organization.
// Everything else (models, usage limits, members) is a resource inside an
// organization, not a scope.
export const SCOPES: Scope[] = [
  { kind: "platform", label: "Platform" },
  { kind: "org", label: "Organization", parent: "platform" },
];

export const SCOPE_KINDS: ScopeKind[] = SCOPES.map((s) => s.kind);
