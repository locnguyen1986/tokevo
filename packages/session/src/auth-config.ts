declare const TOKEVO_API_BASE_URL: string;

export type LoginMethod = "password" | "email_code" | "google" | "microsoft";

export type IdentityProvider = Exclude<LoginMethod, "password" | "email_code">;

interface AuthConfig {
  auth_mode: "oauth" | "preview_local";
  auth_url: string;
  auth_realm: string;
  auth_client_id: string;
  oauth_redirect_uri: string;
  login_methods?: LoginMethod[];
  google_direct?: boolean;
  self_signup?: boolean;
  billing_enabled?: boolean;
  cli_command?: string;
}

export function billingEnabledOf(cfg: Pick<AuthConfig, "billing_enabled"> | null | undefined): boolean {
  return cfg?.billing_enabled !== false;
}

export function cliCommandOf(cfg: Pick<AuthConfig, "cli_command"> | null | undefined): string | null {
  const name = cfg?.cli_command;
  return typeof name === "string" && name !== "tokevo" && /^[a-z][a-z0-9-]{0,22}[a-z0-9]$/.test(name) ? name : null;
}

const KNOWN_LOGIN_METHODS: readonly LoginMethod[] = ["password", "email_code", "google", "microsoft"];

export function loginMethodsOf(cfg: Pick<AuthConfig, "login_methods"> | null | undefined): LoginMethod[] {
  const raw = cfg?.login_methods;
  if (!Array.isArray(raw)) return ["google"];
  return Array.from(new Set(raw.filter((m): m is LoginMethod => KNOWN_LOGIN_METHODS.includes(m))));
}

interface SignInMethodsState {
  password: boolean;
  email_code: boolean;
  google_direct?: boolean;
  self_signup: boolean;
}

export function mergeLoginMethods(
  coreMethods: unknown,
  signIn: SignInMethodsState | null,
): LoginMethod[] {
  const providers = Array.isArray(coreMethods)
    ? coreMethods.filter((m): m is IdentityProvider => m === "google" || m === "microsoft")
    : (["google"] as IdentityProvider[]);
  const out: LoginMethod[] = [];
  if (signIn?.password) out.push("password");
  if (signIn?.email_code) out.push("email_code");
  if (signIn?.google_direct) out.push("google");
  return Array.from(new Set([...out, ...providers]));
}

export function identityProvidersOf(methods: LoginMethod[]): IdentityProvider[] {
  return methods.filter((m): m is IdentityProvider => m === "google" || m === "microsoft");
}

let cached: AuthConfig | null = null;
let inflight: Promise<AuthConfig> | null = null;

const AUTH_CONFIG_TIMEOUT_MS = 10_000;

async function fetchSignInMethods(): Promise<SignInMethodsState | null> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), AUTH_CONFIG_TIMEOUT_MS);
  try {
    const res = await fetch(`${TOKEVO_API_BASE_URL}auth/signin-methods`, { signal: controller.signal });
    if (!res.ok) return null;
    const body = (await res.json()) as Partial<SignInMethodsState>;
    return {
      password: body.password === true,
      email_code: body.email_code === true,
      ...(body.google_direct === true && { google_direct: true }),
      self_signup: body.self_signup === true,
    };
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

let passwordEmailCached: boolean | null = null;
let passwordEmailInflight: Promise<boolean | null> | null = null;

export function getPasswordEmail(): Promise<boolean | null> {
  if (passwordEmailCached !== null) return Promise.resolve(passwordEmailCached);
  if (passwordEmailInflight) return passwordEmailInflight;
  passwordEmailInflight = fetchPasswordEmail()
    .then((v) => {
      if (v !== null) passwordEmailCached = v;
      return v;
    })
    .finally(() => {
      passwordEmailInflight = null;
    });
  return passwordEmailInflight;
}

export function resetPasswordEmailCache(): void {
  passwordEmailCached = null;
  passwordEmailInflight = null;
}

async function fetchPasswordEmail(): Promise<boolean | null> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), AUTH_CONFIG_TIMEOUT_MS);
  try {
    const res = await fetch(`${TOKEVO_API_BASE_URL}auth/password/capabilities`, { signal: controller.signal });
    if (!res.ok) {
      void res.body?.cancel();
      return res.status === 404 || res.status === 405 ? true : null;
    }
    const body = (await res.json()) as { email?: unknown };
    return typeof body.email === "boolean" ? body.email : null;
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

export async function getAuthConfig(): Promise<AuthConfig> {
  if (cached) return cached;
  if (inflight) return inflight;

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), AUTH_CONFIG_TIMEOUT_MS);

  const signInPromise = fetchSignInMethods();
  inflight = fetch(`${TOKEVO_API_BASE_URL}v1/auth-config`, {
    signal: controller.signal,
  })
    .catch((err: unknown) => {
      if (err instanceof DOMException && err.name === "AbortError") {
        throw new Error(
          `Auth config request timed out after ${AUTH_CONFIG_TIMEOUT_MS}ms`,
        );
      }
      throw err;
    })
    .then(async (res) => {
      if (!res.ok) {
        throw new Error(`Failed to fetch auth config: ${res.status}`);
      }
      const data: AuthConfig = await res.json();
      const signIn = await signInPromise;
      data.login_methods = mergeLoginMethods(data.login_methods, signIn);
      if (signIn?.google_direct) data.google_direct = true;
      data.self_signup = signIn?.self_signup ?? false;
      const localRedirectUri = import.meta.env.VITE_OAUTH_REDIRECT_URI;
      if (localRedirectUri) {
        data.oauth_redirect_uri = localRedirectUri;
      }
      cached = data;
      return data;
    })
    .finally(() => {
      clearTimeout(timer);
      inflight = null;
    });

  return inflight;
}
