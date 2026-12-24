export const AUTH_PAGES = ["callback", "cli-callback", "verify-email", "reset-password", "email-login"] as const;

export function isAuthPage(url: string | undefined): boolean {
  const path = (url ?? "").split(/[?#]/)[0].replace(/\/$/, "");
  return AUTH_PAGES.some((page) => path === `/auth/${page}`);
}
