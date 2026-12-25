import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { test, expect, type Browser, type Page } from '@playwright/test';
import { staticRoutes } from '../routes';
import { BASE, CONSOLE, call, install, type Person } from './install';

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const { owner, member } = install();
const APPS = [
  { name: 'app', base: BASE, routes: staticRoutes(path.join(root, 'tokevo-web/src/routes'), [/^\/login$/, /^\/auth(\/|$)/, /^\/cli\/authorize$/]) },
  { name: 'console', base: CONSOLE, routes: staticRoutes(path.join(root, 'tokevo-admin/src/routes'), [/^\/login$/, /^\/auth(\/|$)/]) },
];

async function tryToSignIn(browser: Browser, base: string, person: Person): Promise<Page> {
  const context = await browser.newContext({ baseURL: base });
  const page = await context.newPage();
  await page.goto('/');
  await page.getByLabel(/email/i).first().fill(person.email);
  await page.locator('input[type=password]').first().fill(person.password);
  await page.locator('input[type=password]').first().press('Enter');
  return page;
}

async function signIn(browser: Browser, base: string, person: Person): Promise<Page> {
  const page = await tryToSignIn(browser, base, person);
  await expect(page.locator('input[type=password]')).toHaveCount(0, { timeout: 30_000 });
  return page;
}

for (const app of APPS) {
  test(`${app.name}: every page opens for the administrator`, async ({ browser }) => {
    test.setTimeout(600_000);
    expect(app.routes.length).toBeGreaterThan(10);
    const page = await signIn(browser, app.base, owner);
    const problems: string[] = [];
    let route = '';
    page.on('pageerror', (e) => problems.push(`${route}: ${String(e.message).slice(0, 200)}`));
    page.on('response', (r) => {
      if (r.status() >= 500 && r.status() !== 503) problems.push(`${route}: ${r.request().method()} ${new URL(r.url()).pathname} ${r.status()}`);
    });
    for (route of app.routes) {
      await page.goto(route);
      await page.waitForLoadState('networkidle', { timeout: 10_000 }).catch(() => {});
      if (/\/login/.test(page.url())) problems.push(`${route}: sent to sign in`);
      const text = (await page.locator('body').innerText()).trim();
      if (text.length < 40) problems.push(`${route}: empty page`);
      if (/something went wrong|unexpected error/i.test(text)) problems.push(`${route}: ${text.slice(0, 200)}`);
    }
    expect(problems).toEqual([]);
  });
}

test('a member sees the app but not the console', async ({ browser }) => {
  const page = await signIn(browser, BASE, member);
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.keyboard.press('Escape');
  await page.goto('/setup');
  await expect(page.getByRole('main')).toBeVisible();
  const refused = await tryToSignIn(browser, CONSOLE, member);
  await expect(refused.getByText(/platform administrator|not have access|no access|administrator access/i).first()).toBeVisible();
  await expect(refused.getByText('Organizations', { exact: true })).toHaveCount(0);
  expect((await call('GET', '/v1/admin/organizations', member.token)).status).toBe(403);
});
