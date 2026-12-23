/** Theme values, search parameters and route paths. */
export const THEME = {
  DARK: "dark",
  LIGHT: "light",
  SYSTEM: "system",
} as const;

export type ThemeValue = (typeof THEME)[keyof typeof THEME];

export const URL_PARAM = {
  MODAL: "modal",
  REDIRECT: "redirect",
} as const;

export const URL_PARAM_VALUE = {
  LOGIN: "login",
  INVITE_REQUEST: "invite-request",
  CLI: "cli",
} as const;

export const ROUTE = {
  AUTH_CLI_CALLBACK: "/auth/cli-callback",
} as const;
