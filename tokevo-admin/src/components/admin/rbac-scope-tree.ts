import type { ScopeKind } from "@/services/rbac-service";

export type Scope = {
  kind: ScopeKind;
  label: string;
  parent?: ScopeKind;
};

export const SCOPES: Scope[] = [
  { kind: "platform", label: "Platform" },
  { kind: "org", label: "Organization", parent: "platform" },
];

export const SCOPE_KINDS: ScopeKind[] = SCOPES.map((s) => s.kind);
