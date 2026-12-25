import { createHmac } from 'node:crypto';
import { test, expect, type Browser } from '@playwright/test';
import { BASE, CONSOLE, call, eventually, install, ok, type Json } from './install';

const { owner } = install();
const PASSWORD = 'a long enough password';
const LOGIN = '/auth/password/login';
const FACTOR = '/auth/password/second-factor';

function codeAt(secret: string, stepsFromNow: number): string {
  const bits = [...secret].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('');
  const key = Buffer.from(bits.match(/.{8}/g)!.map((byte) => parseInt(byte, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + stepsFromNow));
  const mac = createHmac('sha1', key).update(counter).digest();
  const at = mac[mac.length - 1] & 15;
  return String((mac.readUInt32BE(at) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

async function newcomer(email: string): Promise<{ id: string; token: string }> {
  const { data } = await ok('POST', '/v1/admin/active-org/invites', owner.token, { email, role: 'member' });
  const session = await ok('POST', '/auth/password/invitation', null, { token: data.invite_token, name: 'Factor', password: PASSWORD });
  const { id } = await ok('GET', '/v1/me/identity', session.access_token);
  return { id: String(id), token: session.access_token };
}

async function enrol(token: string): Promise<{ secret: string; recovery: string[] }> {
  const { secret } = await ok('POST', `${FACTOR}/setup`, token, { password: PASSWORD });
  const { recovery_codes } = await ok('POST', `${FACTOR}/confirm`, token, { code: codeAt(secret, -1) });
  return { secret, recovery: recovery_codes };
}

const login = (email: string) => ok('POST', LOGIN, null, { email, password: PASSWORD }) as Promise<Json>;
const finish = (challenge: string, code: string) => call('POST', `${LOGIN}/second-factor`, null, { challenge, code });

async function passwordPage(browser: Browser, base: string, email: string) {
  const page = await (await browser.newContext({ baseURL: base })).newPage();
  await page.goto('/');
  await page.getByLabel(/email/i).first().fill(email);
  await page.locator('input[type=password]').first().fill(PASSWORD);
  await page.locator('input[type=password]').first().press('Enter');
  return page;
}

test('an authenticator confirms the password at sign-in, and each code works once', async ({ browser }) => {
  const email = 'factor@example.com';
  const { token } = await newcomer(email);
  expect(await ok('GET', FACTOR, token)).toMatchObject({ available: true, enabled: false, required: false });
  const { secret, recovery } = await enrol(token);
  expect(recovery).toHaveLength(10);

  const held = await login(email);
  expect(held).toMatchObject({ status: 'second_factor' });
  expect(held.access_token).toBeUndefined();
  expect((await call('GET', '/v1/me/identity', held.challenge)).status, 'a challenge is not a session').toBe(401);

  const code = codeAt(secret, 0);
  const signedIn = await finish(held.challenge, code);
  expect(signedIn.status, signedIn.text).toBe(200);
  expect((await call('GET', '/v1/me/identity', signedIn.body.access_token)).status).toBe(200);
  const replayed = await finish(held.challenge, code);
  expect([replayed.status, replayed.body.code]).toEqual([400, 'invalid_code']);

  const page = await passwordPage(browser, BASE, email);
  await page.getByLabel('Authenticator code').fill(recovery[0]);
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await expect(page.getByLabel('Authenticator code')).toHaveCount(0, { timeout: 30_000 });
  await page.goto('/account/security');
  await expect(page.getByText('You have 9 recovery codes left.')).toBeVisible();

  await ok('POST', `${FACTOR}/disable`, token, { password: PASSWORD, code: codeAt(secret, 1) });
  expect((await login(email)).access_token).toBeTruthy();
});

test('a platform administrator resets the authenticator of another person', async () => {
  const email = 'lost.phone@example.com';
  const { id, token } = await newcomer(email);
  await enrol(token);
  const path = `/v1/admin/users/${id}/second-factor`;
  expect((await call('DELETE', path, token)).status).toBe(403);
  expect((await call('DELETE', `/v1/admin/users/${owner.id}/second-factor`, owner.token)).status, 'not their own').toBe(400);
  expect((await ok('GET', `/v1/admin/users/${id}/sessions`, owner.token)).second_factor).toBe(true);
  expect(await ok('DELETE', path, owner.token)).toEqual({ reset: true });
  expect((await login(email)).access_token).toBeTruthy();
});

test('a required authenticator is set up at the next sign-in of an administrator', async ({ browser }) => {
  const email = 'second.admin@example.com';
  const { id } = await newcomer(email);
  const METHODS = '/v1/admin/sign-in-methods';
  await ok('POST', `/v1/admin/users/${id}/roles/admin`, owner.token);
  try {
    expect((await ok('PUT', METHODS, owner.token, { admin_second_factor: true })).admin_second_factor.enabled).toBe(true);
    await eventually('the setting applies', () => login(email), (answer) => answer.status === 'second_factor_setup', 40, 7);
    expect((await call('GET', METHODS, owner.token)).status, 'a session that exists continues').toBe(200);

    const page = await passwordPage(browser, CONSOLE, email);
    await page.getByRole('button', { name: 'Set up an authenticator' }).click();
    const secret = (await page.getByLabel('Authenticator key').innerText()).replace(/\s/g, '');
    await page.getByLabel('Authenticator code').fill(codeAt(secret, 0));
    await page.getByRole('button', { name: 'Turn on and sign in' }).click();
    await expect(page.getByRole('list', { name: 'Recovery codes' }).getByRole('listitem')).toHaveCount(10);
    await page.getByRole('button', { name: 'I saved my codes' }).click();
    await expect(page.getByText('Organizations', { exact: true }).first()).toBeVisible({ timeout: 30_000 });
    expect(await login(email)).toMatchObject({ status: 'second_factor' });
  } finally {
    await ok('PUT', METHODS, owner.token, { admin_second_factor: false });
    await ok('DELETE', `/v1/admin/users/${id}/roles/admin`, owner.token);
  }
});
