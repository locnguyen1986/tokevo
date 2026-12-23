/**
 * The pages of this app under /auth/, where auth's own API also lives. The dev
 * server serves these itself and sends the rest to the gateway.
 */
export const AUTH_PAGES = ["callback", "cli-callback", "verify-email", "reset-password", "email-login"] as const;

export function isAuthPage(url: string | undefined): boolean {
  const path = (url ?? "").split(/[?#]/)[0].replace(/\/$/, "");
  return AUTH_PAGES.some((page) => path === `/auth/${page}`);
}
