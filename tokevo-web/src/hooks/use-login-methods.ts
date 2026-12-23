import type { IdentityProvider, LoginMethod } from "@/services/auth-config-service";

/**
 * The single identity provider a sign-in button can jump straight to, or null
 * when the visitor has a choice to make (several providers, or the password
 * form) and should see the sign-in dialog instead.
 */
export function soleIdentityProvider(methods: LoginMethod[] | null): IdentityProvider | null {
  if (!methods || methods.length !== 1) return null;
  const only = methods[0];
  return only === "google" || only === "microsoft" ? only : null;
}
