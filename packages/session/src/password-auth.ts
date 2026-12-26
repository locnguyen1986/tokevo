import { fetchJsonWithAuth } from "./api-client";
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
  | "sign_in_expired"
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

export interface SecondFactorStep {
  status: "second_factor" | "second_factor_setup";
  challenge: string;
  expires_in: number;
}

export function isSecondFactorStep(answer: PasswordSession | SecondFactorStep): answer is SecondFactorStep {
  return answer.status === "second_factor" || answer.status === "second_factor_setup";
}

export async function passwordLogin(email: string, password: string): Promise<PasswordSession | SecondFactorStep> {
  return (await post<PasswordSession | SecondFactorStep>("password/login", { email, password })).data;
}

export async function completeSecondFactor(challenge: string, code: string): Promise<PasswordSession> {
  return (await post<PasswordSession>("password/login/second-factor", { challenge, code })).data;
}

export interface SecondFactorKey {
  secret: string;
  otpauth_uri: string;
}

export async function startRequiredSecondFactor(challenge: string): Promise<SecondFactorKey> {
  return (await post<SecondFactorKey>("password/login/second-factor/setup", { challenge })).data;
}

export async function confirmRequiredSecondFactor(
  challenge: string,
  code: string,
): Promise<{ recoveryCodes: string[]; session: PasswordSession | null }> {
  const { data } = await post<PasswordSession & { recovery_codes: string[] }>(
    "password/login/second-factor/confirm",
    { challenge, code },
  );
  const { recovery_codes, ...session } = data;
  return { recoveryCodes: recovery_codes, session: session.access_token ? session : null };
}

export interface SecondFactorStatus {
  available: boolean;
  enabled: boolean;
  required: boolean;
  recovery_codes_left: number;
  confirmed_at?: string | null;
}

const ownSecondFactor = <T>(path = "", body?: { password?: string; code?: string }) =>
  fetchJsonWithAuth<T>(
    `${TOKEVO_API_BASE_URL}auth/password/second-factor${path}`,
    body && { method: "POST", body: JSON.stringify(body) },
  );

export const secondFactor = {
  status: () => ownSecondFactor<SecondFactorStatus>(),
  setup: (password: string) => ownSecondFactor<SecondFactorKey>("/setup", { password }),
  confirm: async (code: string) =>
    (await ownSecondFactor<{ recovery_codes: string[] }>("/confirm", { code })).recovery_codes,
  newRecoveryCodes: async (password: string, code: string) =>
    (await ownSecondFactor<{ recovery_codes: string[] }>("/recovery-codes", { password, code })).recovery_codes,
  disable: async (password: string, code: string): Promise<void> => {
    await ownSecondFactor("/disable", { password, code });
  },
};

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
