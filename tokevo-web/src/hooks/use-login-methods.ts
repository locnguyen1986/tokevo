import type { IdentityProvider, LoginMethod } from "@tokevo/session/auth-config";

export function soleIdentityProvider(methods: LoginMethod[] | null): IdentityProvider | null {
  if (!methods || methods.length !== 1) return null;
  const only = methods[0];
  return only === "google" || only === "microsoft" ? only : null;
}
