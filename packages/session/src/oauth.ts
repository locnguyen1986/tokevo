import { getAuthConfig, type IdentityProvider } from "./auth-config";
import { sessionConfig } from "./config";
import { isInternalPath } from "./redirects";
import { REFRESH_TIMEOUT_MS } from "./refresh-lock";
import type { OAuthTokenResponse, User } from "./types";

declare const TOKEVO_API_BASE_URL: string;

function generateRandomString(length: number): string {
  const charset =
    "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-._~";
  const randomValues = new Uint8Array(length);
  crypto.getRandomValues(randomValues);
  return Array.from(randomValues)
    .map((val) => charset[val % charset.length])
    .join("");
}

async function sha256(plain: string): Promise<ArrayBuffer> {
  const encoder = new TextEncoder();
  const data = encoder.encode(plain);
  return crypto.subtle.digest("SHA-256", data);
}

function base64URLEncode(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer);
  let binary = "";
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=/g, "");
}

async function generatePKCE() {
  const codeVerifier = generateRandomString(128);
  const hashed = await sha256(codeVerifier);
  const codeChallenge = base64URLEncode(hashed);
  return { codeVerifier, codeChallenge };
}

function generateState(): string {
  return generateRandomString(32);
}

type OAuthFlow = {
  codeVerifier: string;
  redirectUrl?: string;
  directGoogle?: boolean;
  createdAt: number;
};

export const OAUTH_STATE_KEY = "oauth_state";
const RETIRED_KEYS = [OAUTH_STATE_KEY, "oauth_code_verifier", "oauth_redirect_url"];
const oauthFlowTTL = 10 * 60 * 1000;
const oauthStatePattern = /^[A-Za-z0-9._~-]{32}$/;

export function storeOAuthState(data: {
  state: string;
  codeVerifier: string;
  redirectUrl?: string;
  directGoogle?: boolean;
}) {
  if (!oauthStatePattern.test(data.state)) {
    throw new Error("Invalid OAuth state");
  }
  const redirectUrl = isInternalPath(data.redirectUrl) ? data.redirectUrl : undefined;
  sessionStorage.setItem(
    `${OAUTH_STATE_KEY}:${data.state}`,
    JSON.stringify({
      codeVerifier: data.codeVerifier,
      redirectUrl,
      createdAt: Date.now(),
      ...(data.directGoogle && { directGoogle: true }),
    } satisfies OAuthFlow),
  );
  for (const key of RETIRED_KEYS) localStorage.removeItem(key);
}

export function retrieveOAuthState(state: string): {
  codeVerifier: string;
  redirectUrl?: string;
  directGoogle?: boolean;
} | null {
  if (!oauthStatePattern.test(state)) return null;
  try {
    const key = `${OAUTH_STATE_KEY}:${state}`;
    const stored = sessionStorage.getItem(key);
    if (!stored) return null;
    sessionStorage.removeItem(key);
    const flow: unknown = JSON.parse(stored);
    if (!flow || typeof flow !== "object") return null;
    const { codeVerifier, redirectUrl, createdAt, directGoogle } = flow as Partial<OAuthFlow>;
    if (
      typeof codeVerifier !== "string" ||
      !/^[A-Za-z0-9._~-]{43,128}$/.test(codeVerifier) ||
      typeof createdAt !== "number" ||
      !Number.isFinite(createdAt) ||
      createdAt > Date.now() ||
      Date.now() - createdAt >= oauthFlowTTL ||
      (redirectUrl !== undefined && typeof redirectUrl !== "string") ||
      (directGoogle !== undefined && typeof directGoogle !== "boolean")
    ) return null;
    return { codeVerifier, redirectUrl, ...(directGoogle && { directGoogle: true }) };
  } catch {
    return null;
  }
}

export async function buildIdpAuthUrl(
  provider: IdentityProvider | string | null,
  redirectUrl?: string,
  loginHint?: string,
): Promise<string> {
  const cfg = await getAuthConfig();
  const { codeVerifier, codeChallenge } = await generatePKCE();
  const state = generateState();

  if (provider === "google" && cfg.google_direct && !loginHint) {
    const response = await postGoogle("start", { state, code_challenge: codeChallenge });
    if (!response.ok) throw new Error("Google sign-in could not start.");
    const { authorization_url } = await response.json() as { authorization_url: string };
    const url = new URL(authorization_url);
    if (url.origin !== "https://accounts.google.com" || url.pathname !== "/o/oauth2/v2/auth") {
      throw new Error("Invalid Google sign-in redirect.");
    }
    storeOAuthState({ state, codeVerifier, redirectUrl, directGoogle: true });
    return url.href;
  }
  storeOAuthState({ state, codeVerifier, redirectUrl });

  const authEndpoint = `${cfg.auth_url}/realms/${cfg.auth_realm}/protocol/openid-connect/auth`;

  const params = new URLSearchParams({
    client_id: cfg.auth_client_id,
    redirect_uri: sessionConfig().callbackUri?.() ?? cfg.oauth_redirect_uri,
    response_type: "code",
    scope: "openid profile email",
    state,
    code_challenge: codeChallenge,
    code_challenge_method: "S256",
  });
  if (provider) {
    params.set("kc_idp_hint", provider);
  }
  if (provider === "google" || provider === "microsoft") {
    params.set("prompt", "select_account");
  }
  if (loginHint) {
    params.set("login_hint", loginHint);
  }

  return `${authEndpoint}?${params.toString()}`;
}

type OIDCTokenGrant =
  | { grant_type: "authorization_code"; code: string; code_verifier: string; redirect_uri?: string }
  | { grant_type: "refresh_token"; refresh_token: string };

export class TokenRefreshError extends Error {
  readonly status: number;

  constructor(status: number) {
    super(`Token refresh failed (${status})`);
    this.name = "TokenRefreshError";
    this.status = status;
  }

  get refused(): boolean {
    return this.status === 400 || this.status === 401 || this.status === 403;
  }
}

function postOIDCTokenGrant(grant: OIDCTokenGrant, signal?: AbortSignal): Promise<Response> {
  return fetch(`${TOKEVO_API_BASE_URL}v1/auth/oidc/token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify(grant),
    signal,
  });
}

function postGoogle(action: "start" | "token" | "link", body: Record<string, string>) {
  return fetch(`${TOKEVO_API_BASE_URL}auth/google/${action}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "include",
    body: JSON.stringify(body),
  });
}

export async function exchangeGoogleCode(
  code: string,
  state: string,
  codeVerifier: string,
): Promise<{ tokens: OAuthTokenResponse } | { linkEmail: string }> {
  const response = await postGoogle("token", { code, state, code_verifier: codeVerifier });
  if (response.status === 409) {
    const body = await response.json() as { code?: unknown; email?: unknown };
    if (body.code === "google_link_required" && typeof body.email === "string") {
      return { linkEmail: body.email };
    }
  }
  if (!response.ok) throw new Error("Google sign-in could not be verified.");
  return { tokens: await response.json() as OAuthTokenResponse };
}

export class GoogleLinkError extends Error {
  readonly codeRequired: boolean;

  constructor(message: string, codeRequired = false) {
    super(message);
    this.codeRequired = codeRequired;
  }
}

export async function linkGoogleAccount(password: string, code?: string): Promise<OAuthTokenResponse> {
  const response = await postGoogle("link", { password, ...(code ? { code } : {}) });
  if (!response.ok) {
    const details = await response.json().catch(() => null) as { code?: unknown } | null;
    switch (details?.code) {
      case "google_link_expired":
        throw new GoogleLinkError("This Google sign-in has expired. Return to sign-in and start again.");
      case "invalid_credentials":
        throw new GoogleLinkError("That Tokevo password was rejected. Check your password and try again.");
      case "invalid_code":
        throw new GoogleLinkError("That code was not accepted. Enter the current code from your authenticator, or a recovery code.", true);
      case "rate_limited":
        throw new GoogleLinkError("Too many attempts. Wait a minute and try again.");
      default:
        throw new GoogleLinkError("Your Google account could not be linked. Return to sign-in and start again.");
    }
  }
  const answer = await response.json() as OAuthTokenResponse & { status?: string };
  if (answer.status === "second_factor") {
    throw new GoogleLinkError("Enter the code from your authenticator, or a recovery code.", true);
  }
  if (answer.status === "second_factor_setup") {
    throw new GoogleLinkError("Set up an authenticator first: return to sign-in and use your password.");
  }
  return answer;
}

export async function exchangeCodeForTokens(
  code: string,
  codeVerifier: string,
): Promise<OAuthTokenResponse> {
  const response = await postOIDCTokenGrant({
    grant_type: "authorization_code",
    code,
    code_verifier: codeVerifier,
    redirect_uri: sessionConfig().callbackUri?.(),
  });
  if (!response.ok) throw new Error(`Token exchange failed (${response.status})`);
  return response.json();
}

export async function refreshKeycloakToken(
  refreshToken: string,
): Promise<OAuthTokenResponse> {
  const response = await postOIDCTokenGrant(
    { grant_type: "refresh_token", refresh_token: refreshToken },
    AbortSignal.timeout(REFRESH_TIMEOUT_MS),
  );
  if (!response.ok) throw new TokenRefreshError(response.status);
  return response.json();
}

export async function refreshLocalToken(
  refreshToken: string,
): Promise<OAuthTokenResponse> {
  const response = await fetch(`${TOKEVO_API_BASE_URL}auth/refresh-token`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    body: JSON.stringify({ refresh_token: refreshToken }),
    credentials: "include",
    signal: AbortSignal.timeout(REFRESH_TIMEOUT_MS),
  });
  if (!response.ok) throw new TokenRefreshError(response.status);
  return response.json();
}

export async function previewLogin(): Promise<OAuthTokenResponse> {
  const response = await fetch(`${TOKEVO_API_BASE_URL}auth/preview-login`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
    },
    credentials: "include",
  });

  if (!response.ok) {
    throw new Error(`Preview login failed (${response.status})`);
  }

  return response.json();
}

export function isSelfIssuedSession(accessToken: string | null | undefined): boolean | null {
  if (!accessToken) return null;
  try {
    const header = JSON.parse(atob(accessToken.split(".")[0].replace(/-/g, "+").replace(/_/g, "/"))) as { alg?: unknown };
    if (typeof header.alg !== "string") return null;
    return header.alg.startsWith("HS");
  } catch {
    return null;
  }
}

export function decodeJWT(token: string): Record<string, unknown> {
  try {
    const parts = token.split(".");
    if (parts.length !== 3) {
      throw new Error("Invalid JWT format");
    }

    const payload = parts[1];
    const binaryString = atob(payload.replace(/-/g, "+").replace(/_/g, "/"));
    const bytes = new Uint8Array(binaryString.length);
    for (let i = 0; i < binaryString.length; i++) {
      bytes[i] = binaryString.charCodeAt(i);
    }
    const decoder = new TextDecoder("utf-8");
    const decoded = decoder.decode(bytes);
    return JSON.parse(decoded);
  } catch {
    throw new Error("Failed to decode JWT token");
  }
}

export function extractUserFromTokens(
  tokens: OAuthTokenResponse,
): User & { accessToken: string; refreshToken: string } {
  const claims = decodeJWT(tokens.access_token);

  return {
    id: (claims.sub as string) || "",
    name:
      (claims.name as string) || (claims.preferred_username as string) || "",
    email: (claims.email as string) || "",
    avatar: (claims.picture as string) || undefined,
    pro: false,
    accessToken: tokens.access_token,
    refreshToken: tokens.refresh_token,
  };
}
