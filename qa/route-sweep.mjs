import { chromium } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { staticRoutes } from './routes.ts';

const SESSION = process.env.SESSION_TOKEN || '';
const KEY = process.env.E2E_API_KEY || '';
if (!SESSION && !KEY) {
  console.error('set SESSION_TOKEN (preferred) or E2E_API_KEY');
  process.exit(2);
}
const WEB = process.env.WEB_URL || 'https://dev.example.com';
const ADMIN = process.env.ADMIN_URL || 'https://admin-dev.example.com';
const OUT = process.env.OUT_DIR || path.resolve('sweep-out');
const USER = {
  id: process.env.E2E_USER_ID || '0',
  name: process.env.E2E_USER_NAME || 'QA sweep',
  email: process.env.E2E_USER_EMAIL || 'qa@example.com',
  pro: true,
};
fs.mkdirSync(OUT, { recursive: true });

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const CEREMONIES = [/^\/auth(\/|$)/, /^\/cli\/authorize$/];
const WEB_ROUTES = staticRoutes(path.join(ROOT, 'tokevo-web/src/routes'), CEREMONIES);
const ADMIN_ROUTES = staticRoutes(path.join(ROOT, 'tokevo-admin/src/routes'), CEREMONIES);
if (!WEB_ROUTES.length || !ADMIN_ROUTES.length) {
  console.error('no routes found; the sweep needs the tokevo-web and tokevo-admin sources beside qa/');
  process.exit(2);
}

const session = {
  state: {
    user: USER,
    isAuthenticated: true, accessToken: SESSION || KEY, refreshToken: null,
    isImpersonating: false, originalAdmin: null,
  },
  version: 0,
};

const results = [];

async function sweep(label, origin, routes) {
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, ignoreHTTPSErrors: false });
  await ctx.addInitScript(s => window.localStorage.setItem('auth-storage', JSON.stringify(s)), session);
  const page = await ctx.newPage();

  for (const route of routes) {
    const consoleErrors = [];
    const netFails = [];
    const onC = m => { if (m.type() === 'error') consoleErrors.push(m.text().slice(0, 220)); };
    const onR = r => { const s = r.status(); if (s >= 400) netFails.push(`${s} ${r.request().method()} ${r.url().replace(/^https?:\/\/[^/]+/, '').replace(/\?.*$/, '')}`.slice(0, 200)); };
    page.on('console', onC); page.on('response', onR);

    const rec = { app: label, route, status: null, finalUrl: null, consoleErrors, netFails, error: null, shot: null };
    try {
      const resp = await page.goto(origin + route, { waitUntil: 'domcontentloaded', timeout: 45000 });
      rec.status = resp ? resp.status() : null;
      await page.waitForTimeout(3500);
      rec.finalUrl = page.url().replace(origin, '') || '/';
      const name = `${label}${route === '/' ? '_root' : route.replace(/\//g, '_')}.png`;
      const file = path.join(OUT, name);
      await page.screenshot({ path: file, fullPage: true });
      rec.shot = name;
      const body = await page.locator('body').innerText().catch(() => '');
      if (/something went wrong|unexpected error|failed to load|404|not found/i.test(body)) {
        rec.pageText = body.replace(/\s+/g, ' ').slice(0, 300);
      }
      const bannerHit = /cannot view|needs the [a-z.]+ permission|not authorized|access denied|forbidden|don't have permission|do not have permission/i.exec(body);
      if (bannerHit) rec.banner = body.slice(Math.max(0, bannerHit.index - 60), bannerHit.index + 160).replace(/\s+/g, ' ');
    } catch (e) {
      rec.error = String(e).slice(0, 250);
    }
    page.off('console', onC); page.off('response', onR);
    results.push(rec);
    const flag = rec.error ? 'ERR' : rec.banner ? 'BANNER' : (rec.finalUrl === '/login' && route !== '/login') ? 'AUTH' : (netFails.length || consoleErrors.length) ? 'warn' : 'ok';
    rec.flag = flag;
    console.log(`[${label}] ${route.padEnd(42)} http=${String(rec.status).padEnd(4)} final=${String(rec.finalUrl).padEnd(30)} ${flag} net=${netFails.length} con=${consoleErrors.length}`);
    authStreak = flag === 'AUTH' ? authStreak + 1 : 0;
    if (authStreak >= 3) {
      console.log(`[${label}] session appears to have expired (3 consecutive redirects to /login); stopping this sweep — mint a fresh SESSION_TOKEN and rerun`);
      results.push({ app: label, route: '*', flag: 'SESSION_EXPIRED', error: 'session expired mid-sweep' });
      break;
    }
  }
  await browser.close();
}
let authStreak = 0;

try {
  await sweep('web', WEB, WEB_ROUTES);
  try { await sweep('admin', ADMIN, ADMIN_ROUTES); } catch (e) { console.log('admin sweep failed:', String(e).slice(0, 200)); }
} finally {
  fs.writeFileSync(path.join(OUT, 'results.json'), JSON.stringify(results, null, 2));
  console.log('\nDONE. screenshots + results.json in', OUT);
}
const flagged = results.filter(r => ['ERR', 'BANNER', 'AUTH', 'SESSION_EXPIRED'].includes(r.flag));
if (process.env.SWEEP_STRICT && flagged.length) {
  console.error(`${flagged.length} flagged route(s):`, flagged.map(r => `${r.app}${r.route}=${r.flag}`).join(' '));
  process.exit(1);
}
