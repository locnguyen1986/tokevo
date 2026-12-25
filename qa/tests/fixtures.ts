import { randomBytes } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { request, test, type APIRequestContext, type Page } from '@playwright/test';

export const BASE_URL = (
  process.env.QA_BASE_URL ??
  process.env.PLAYWRIGHT_BASE_URL ??
  'http://localhost:3001'
).replace(/\/+$/, '');

function deriveApiOrigin(web: string): string {
  const u = new URL(web);
  if (isLocalTarget(web)) return `${u.protocol}//localhost:8080`;
  const m = /^([a-z0-9-]+)\.example\.com$/.exec(u.hostname);
  if (m) return `${u.protocol}//api-${m[1]}.example.com`;
  throw new Error(`cannot derive the gateway origin from ${web}; set E2E_API_URL`);
}

export const API_URL = (process.env.E2E_API_URL ?? deriveApiOrigin(BASE_URL)).replace(/\/+$/, '');

export function isLocalTarget(url: string): boolean {
  const host = new URL(url).hostname;
  return host === 'localhost' || host.endsWith('.localhost') || host.startsWith('127.') || host === '[::1]';
}

export type Role = 'owner' | 'member';
export const ROLES: Role[] = ['owner', 'member'];

export type AuthMode = 'preview' | 'password' | 'api_key';

export function forcedAuthMode(): AuthMode | null {
  const v = process.env.E2E_AUTH_MODE?.trim();
  if (!v) return null;
  if (v === 'preview' || v === 'password' || v === 'api_key') return v;
  throw new Error(`E2E_AUTH_MODE must be preview, password or api_key (got "${v}")`);
}

export const RUN_ID = `${Date.now().toString(36)}${randomBytes(2).toString('hex')}`;

const AUTH_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '.auth');

export function authFile(role: Role): string {
  return path.join(AUTH_DIR, `${role}.json`);
}

export function stateFile(): string {
  return path.join(AUTH_DIR, 'suite.json');
}

export function ensureAuthDir(): void {
  mkdirSync(AUTH_DIR, { recursive: true });
}

export interface Persona {
  email: string;
  userId: string;
  authMethod: string;
  orgRole: string;
}

export interface SuiteState {
  mode: AuthMode;
  deploymentAuth: 'oauth' | 'preview_local';
  roles: Role[];
  org: { publicId: string; id: number; name: string };
  personas: Partial<Record<Role, Persona>>;
}

export function loadState(): SuiteState {
  const p = stateFile();
  if (!existsSync(p)) {
    throw new Error(`no suite state at ${p}: the setup project (tests/seed.spec.ts) must run first`);
  }
  return JSON.parse(readFileSync(p, 'utf8')) as SuiteState;
}

export function credentialVar(name: string): string {
  const scope = process.env.E2E_CREDENTIAL_SCOPE?.trim();
  if (!scope) return name;
  if (!/^[A-Z][A-Z0-9]*$/.test(scope)) throw new Error(`E2E_CREDENTIAL_SCOPE must be upper-case letters and digits (got "${scope}")`);
  if (!name.startsWith('E2E_')) throw new Error(`not a credential variable: ${name}`);
  return `E2E_${scope}_${name.slice('E2E_'.length)}`;
}

export function credential(name: string): string | null {
  const v = process.env[credentialVar(name)];
  return v && v.trim() ? v.trim() : null;
}

export function passwordCredentials(role: Role): { email: string; password: string } | null {
  const prefix = role === 'owner' ? 'E2E_USER' : 'E2E_MEMBER';
  const email = credential(`${prefix}_EMAIL`);
  const password = credential(`${prefix}_PASSWORD`);
  return email && password ? { email, password } : null;
}

export function apiKeyCredential(role: Role): string | null {
  return role === 'owner' ? credential('E2E_MANAGEMENT_KEY') || credential('E2E_API_KEY') : credential('E2E_MEMBER_API_KEY');
}

export interface SpaSession {
  user: { id: string; name: string; email: string; avatar?: string; pro: boolean };
  accessToken: string;
  refreshToken: string | null;
}

export async function seedSpaSession(page: Page, session: SpaSession): Promise<void> {
  await page.addInitScript(
    ({ session }) => {
      window.localStorage.setItem(
        'auth-storage',
        JSON.stringify({
          state: {
            user: session.user,
            isAuthenticated: true,
            accessToken: session.accessToken,
            refreshToken: session.refreshToken,
            isImpersonating: false,
            originalAdmin: null,
          },
          version: 0,
        }),
      );
    },
    { session },
  );
}

export function decodeJwt(token: string): Record<string, unknown> {
  const parts = token.split('.');
  if (parts.length !== 3) throw new Error('not a JWT');
  return JSON.parse(Buffer.from(parts[1].replace(/-/g, '+').replace(/_/g, '/'), 'base64').toString('utf8')) as Record<
    string,
    unknown
  >;
}

export async function idpReachable(authUrl: string, realm: string): Promise<boolean> {
  try {
    const r = await fetch(`${authUrl.replace(/\/+$/, '')}/realms/${realm}/.well-known/openid-configuration`, {
      signal: AbortSignal.timeout(8_000),
    });
    return r.ok;
  } catch {
    return false;
  }
}

export async function loginWithPassword(page: Page, email: string, password: string): Promise<void> {
  await page.route(/\/protocol\/openid-connect\/auth(\?|$)/, async (route) => {
    const target = new URL(route.request().url());
    target.searchParams.delete('kc_idp_hint');
    target.searchParams.delete('prompt');
    await route.continue({ url: target.toString() });
  });
  await page.goto('/login');
  await page.getByRole('button', { name: /continue with google/i }).click();
  const user = page.locator('#username, input[name="username"], input[name="email"]').first();
  await user.waitFor({ timeout: 30_000 });
  await user.fill(email);
  await page.locator('#password, input[name="password"]').first().fill(password);
  await page.locator('#kc-login, button[type="submit"]').first().click();
  const origin = new URL(BASE_URL).origin;
  await page.waitForURL(
    (url) => url.origin === origin && !url.pathname.startsWith('/login') && !url.pathname.startsWith('/auth/'),
    { timeout: 60_000 },
  );
  await waitForSpaToken(page);
}

export async function waitForSpaToken(page: Page): Promise<void> {
  await page.waitForFunction(
    () => {
      const raw = window.localStorage.getItem('auth-storage');
      if (!raw) return false;
      const state = (JSON.parse(raw) as { state?: { accessToken?: string | null } }).state;
      return Boolean(state?.accessToken);
    },
    undefined,
    { timeout: 30_000 },
  );
}

function readSpaStore(role: Role): { accessToken?: string | null } {
  const state = JSON.parse(readFileSync(authFile(role), 'utf8')) as {
    origins?: { origin: string; localStorage: { name: string; value: string }[] }[];
  };
  for (const o of state.origins ?? []) {
    const item = o.localStorage.find((e) => e.name === 'auth-storage');
    if (item) return (JSON.parse(item.value) as { state: { accessToken?: string | null } }).state;
  }
  return {};
}

function bearerFor(role: Role): string {
  const token = readSpaStore(role).accessToken;
  if (!token) throw new Error(`no session for ${role}: the setup project did not sign this role in`);
  return token;
}

function apiHeaders(role: Role): Record<string, string> {
  return { Authorization: `Bearer ${bearerFor(role)}` };
}

export async function apiFor(role: Role): Promise<APIRequestContext> {
  return request.newContext({
    baseURL: API_URL,
    extraHTTPHeaders: { ...apiHeaders(role), accept: 'application/json' },
    ignoreHTTPSErrors: isLocalTarget(API_URL),
  });
}

export async function anonymousApi(): Promise<APIRequestContext> {
  return request.newContext({
    baseURL: API_URL,
    extraHTTPHeaders: { accept: 'application/json' },
    ignoreHTTPSErrors: isLocalTarget(API_URL),
  });
}

export async function apiWithBearer(token: string): Promise<APIRequestContext> {
  return request.newContext({
    baseURL: API_URL,
    extraHTTPHeaders: { Authorization: `Bearer ${token}`, accept: 'application/json' },
    ignoreHTTPSErrors: isLocalTarget(API_URL),
  });
}

export function watchServerErrors(page: Page): { errors: string[]; settle: () => Promise<string[]> } {
  const api = new URL(API_URL).host;
  const errors: string[] = [];
  const pending: Promise<void>[] = [];
  page.on('response', (res) => {
    let host = '';
    try {
      host = new URL(res.url()).host;
    } catch {
      return;
    }
    if (host !== api || res.status() < 500) return;
    const line = `${res.status()} ${res.request().method()} ${res.url()}`;
    errors.push(line);
    if (res.status() !== 503) return;
    pending.push(
      res
        .json()
        .then((body: { code?: string; error?: string }) => {
          const reason = configuredOff(body);
          if (!reason) return;
          errors.splice(errors.indexOf(line), 1);
          try {
            test.info().annotations.push({ type: 'configured off', description: `${line}: ${reason}` });
          } catch {
          }
        })
        .catch(() => {}),
    );
  });
  return {
    errors,
    settle: async () => {
      await Promise.all(pending);
      return errors;
    },
  };
}

const CONFIGURED_OFF: Record<string, string[]> = {
  summaries_unavailable: ['prompt summaries are not configured', 'no summary model is selected for this organization'],
};

function configuredOff(body: { code?: string; error?: string }): string | null {
  const prefixes = body.code ? CONFIGURED_OFF[body.code] : undefined;
  if (!prefixes || !body.error) return null;
  return prefixes.some((prefix) => body.error!.startsWith(prefix)) ? `${body.code}: ${body.error}` : null;
}

export interface Identity {
  id: string;
  email: string;
  name?: string;
  auth_method: string;
  api_key_id?: string;
  active_organization_id?: number;
  organization_id?: number;
  is_admin?: boolean;
}

export interface OrgMembership {
  id: number;
  public_id: string;
  name: string;
  role: string;
  active: boolean;
}

export interface ApiKeyRecord {
  id: string;
  name: string;
  status: string;
  key?: string;
  revoked_at?: string;
  organization_id?: number;
}
