import type { OAuthTokenResponse } from "./types";

declare const TOKEVO_API_BASE_URL: string;

type PasswordAuthErrorCode =
  | "invalid_credentials"
  | "email_not_verified"
  | "account_setup_required"
  | "identity_provider_unavailable"
  | "invalid_link"
  | "invalid_email"
  | "invalid_name"
  | "weak_password"
  | "signup_disabled"
  | "account_exists"
  | "administrator_required"
  | "email_unavailable"
  | "password_login_disabled"
  | "rate_limited"
  | "invalid_request"
  | "second_factor_required"
  | "invalid_code"
  | "email_code_disabled"
  | "sso_required"
  | "sso_unavailable"
  | "network_error"
  | "internal_error";

export class PasswordAuthError extends Error {
  readonly code: PasswordAuthErrorCode;
  readonly status: number;

  constructor(code: PasswordAuthErrorCode, message: string, status: number) {
    super(message);
    this.name = "PasswordAuthError";
    this.code = code;
    this.status = status;
  }
}

export interface PasswordSession extends OAuthTokenResponse {
  refresh_expires_in?: number;
  scope?: string;
  status?: string;
  sessions_ended?: boolean;
}

const FALLBACK_MESSAGES: Partial<Record<PasswordAuthErrorCode, string>> = {
  network_error: "Could not reach Tokevo. Check your connection and try again.",
  internal_error: "Something went wrong. Try again.",
};

async function post<T>(path: string, body: unknown): Promise<{ status: number; data: T }> {
  let response: Response;
  try {
    response = await fetch(`${TOKEVO_API_BASE_URL}auth/${path}`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
      credentials: "omit",
    });
  } catch {
    throw new PasswordAuthError("network_error", FALLBACK_MESSAGES.network_error!, 0);
  }

  let data: unknown = null;
  try {
    data = await response.json();
  } catch {
    data = null;
  }

  if (!response.ok) {
    const record = (data ?? {}) as { code?: string; error?: string };
    const code = (record.code as PasswordAuthErrorCode | undefined) ??
      (response.status >= 500 ? "identity_provider_unavailable" : "internal_error");
    const message = record.error || FALLBACK_MESSAGES[code] || FALLBACK_MESSAGES.internal_error!;
    throw new PasswordAuthError(code, message, response.status);
  }
  return { status: response.status, data: data as T };
}

export async function passwordLogin(email: string, password: string): Promise<PasswordSession> {
  return (await post<PasswordSession>("password/login", { email, password })).data;
}

export interface InvitedAccount {
  email: string;
  account: "new" | "exists" | "ask_administrator";
}

export async function lookupInvitedAccount(token: string): Promise<InvitedAccount> {
  return (await post<InvitedAccount>("password/invitation/lookup", { token })).data;
}

export async function registerInvited(input: { token: string; name: string; password: string }): Promise<PasswordSession> {
  return (await post<PasswordSession>("password/invitation", input)).data;
}

export async function registerWithPassword(input: {
  email: string;
  password: string;
  name: string;
}): Promise<void> {
  await post("password/register", input);
}

export async function resendVerificationEmail(email: string): Promise<void> {
  await post("password/verify-email/resend", { email });
}

export async function requestPasswordReset(email: string): Promise<void> {
  await post("password/forgot", { email });
}

export async function verifyEmail(token: string, password: string): Promise<PasswordSession> {
  return (await post<PasswordSession>("password/verify-email", { token, password })).data;
}

interface ResetOutcome {
  session: PasswordSession | null;
  sessionsEnded: boolean;
}

export async function resetPassword(token: string, password: string): Promise<ResetOutcome> {
  const { data } = await post<PasswordSession>("password/reset", { token, password });
  return {
    session: data?.access_token ? data : null,
    sessionsEnded: data?.sessions_ended !== false,
  };
}

export function readLinkToken(hash: string = window.location.hash): string | null {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const token = params.get("token");
  return token && token.trim() ? token.trim() : null;
}

export const MIN_PASSWORD_LENGTH = 10;

interface EmailCodeChallenge {
  challenge_id: string;
  expires_in: number;
}

export async function startEmailCode(email: string): Promise<EmailCodeChallenge> {
  return (await post<EmailCodeChallenge>("email-code/start", { email })).data;
}

export async function verifyEmailCode(challengeId: string, code: string): Promise<PasswordSession> {
  return (await post<PasswordSession>("email-code/verify", { challenge_id: challengeId, code })).data;
}

export async function verifyEmailLink(challengeId: string, linkSecret: string): Promise<PasswordSession> {
  return (await post<PasswordSession>("email-code/verify", { challenge_id: challengeId, link_secret: linkSecret })).data;
}

export function readEmailLoginLink(hash: string = window.location.hash): { challengeId: string; secret: string } | null {
  const params = new URLSearchParams(hash.replace(/^#/, ""));
  const challengeId = params.get("c")?.trim();
  const secret = params.get("s")?.trim();
  return challengeId && secret ? { challengeId, secret } : null;
}

interface SSODiscovery {
  sso: boolean;
  provider?: string;
  display_name?: string;
  enforced?: boolean;
}

export async function discoverSSO(email: string): Promise<SSODiscovery> {
  return (await post<SSODiscovery>("sso/discover", { email })).data;
}
