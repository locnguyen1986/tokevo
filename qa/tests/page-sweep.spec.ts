import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test, expect } from '@playwright/test';
import { staticRoutes } from '../routes';
import { API_URL, BASE_URL, apiFor, authFile, credentialVar, loadState, watchServerErrors } from './fixtures';

const ROUTES_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..', 'tokevo-web', 'src', 'routes');

const EXCLUDED = [/^\/login$/, /^\/auth(\/|$)/, /^\/invites(\/|$)/, /^\/cli\/authorize$/];

const ROUTES = staticRoutes(ROUTES_DIR, EXCLUDED);

async function accountLoginOnly(paths: string[]): Promise<string[]> {
  if (!paths.length) return [];
  const api = await apiFor('owner');
  const out: string[] = [];
  try {
    for (const p of paths) {
      const r = await api.get(p);
      if (r.status() === 401 && /account login required/i.test(await r.text())) out.push(`GET ${p}`);
    }
  } finally {
    await api.dispose();
  }
  return out;
}

async function managementOnly(paths: string[]): Promise<string[]> {
  if (!paths.length) return [];
  const api = await apiFor('owner');
  const out: string[] = [];
  try {
    for (const p of paths) {
      const r = await api.get(p);
      if (r.status() !== 403) continue;
      const body = await r.text();
      if (/inference_key_on_management_route/.test(body) || /inference api keys cannot invoke/i.test(body) || /management key or a signed-in session/i.test(body)) {
        out.push(`GET ${p}`);
      }
    }
  } finally {
    await api.dispose();
  }
  return out;
}

test.describe('Page sweep', () => {
  test('the route list was found', () => {
    expect(ROUTES.length, `no routes under ${ROUTES_DIR}; the sweep needs the tokevo-web sources beside qa/`).toBeGreaterThan(10);
    test.info().annotations.push({ type: 'routes', description: `${ROUTES.length}: ${ROUTES.join(' ')}` });
  });

  for (const route of ROUTES) {
    test(`${route} renders`, async ({ browser }) => {
      const context = await browser.newContext({ storageState: authFile('owner') });
      const page = await context.newPage();
      const pageErrors: string[] = [];
      page.on('pageerror', (e) => pageErrors.push(String(e.message ?? e).slice(0, 300)));
      const net = watchServerErrors(page);
      const unauthorized = new Set<string>();
      const forbidden = new Set<string>();
      page.on('response', (r) => {
        if (r.request().method() !== 'GET' || new URL(r.url()).host !== new URL(API_URL).host) return;
        if (r.status() === 401) unauthorized.add(new URL(r.url()).pathname);
        if (r.status() === 403) forbidden.add(new URL(r.url()).pathname);
      });
      try {
        const res = await page.goto(route);
        expect(res?.status() ?? 0, `${route}: the shell is served`).toBeLessThan(400);
        await page.waitForLoadState('networkidle', { timeout: 20_000 }).catch(() => {});
        const landed = new URL(page.url());
        if (landed.pathname.startsWith('/login') && loadState().mode === 'api_key') {
          const refused = await accountLoginOnly([...unauthorized]);
          test.skip(
            refused.length > 0,
            `${route} needs a person's account login, which an API-key principal is not (refused: ${refused.join(', ')}); ` +
              `run with ${credentialVar('E2E_SESSION_TOKEN')} or a password login to sweep it`,
          );
        }
        expect(landed.origin, `${route}: stays on the web app`).toBe(new URL(BASE_URL).origin);
        expect(landed.pathname, `${route}: the owner session is honoured, not bounced to sign-in`).not.toMatch(/^\/login/);
        if (landed.pathname !== route) test.info().annotations.push({ type: 'redirect', description: `${route} → ${landed.pathname}` });
        if (loadState().mode === 'api_key') {
          const management = await managementOnly([...forbidden]);
          if (management.length > 0) {
            test.info().annotations.push({
              type: 'not covered (needs a human session)',
              description: `${route}: inference-key auth cannot reach ${management.join(', ')}`,
            });
          }
        }
        await expect(page.getByText(/^Something went wrong!?$/), `${route}: the router's error screen`).toHaveCount(0);
        expect(pageErrors, `${route}: uncaught exceptions in the page`).toEqual([]);
        expect(await net.settle(), `${route}: server errors behind the page`).toEqual([]);
      } finally {
        await context.close();
      }
    });
  }
});
