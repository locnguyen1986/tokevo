import { test, expect } from '@playwright/test';
import { LARGE, call, complete, eventually, install, ok, type Json } from '../install';

const { owner, member } = install();
const OPS = '/v1/admin/billing/ops';
let subject = '';

const activation = (state: string) => ok('POST', `${OPS}/wallets/${encodeURIComponent(subject)}/activation`, owner.token, {
  state, effective_at: new Date(Date.now() - 60_000).toISOString(), reason: 'e2e', force: true,
});

test('an organization has a wallet, and nobody is charged yet', async () => {
  expect((await ok('GET', '/v1/auth-config', null)).billing_enabled).toBe(true);
  const credits = await eventually('the wallet exists', () => call('GET', '/v1/billing/credits', owner.token), (r) => r.status === 200);
  expect(credits.body.currency).toBe('USD');
  expect((await complete('chat/completions', LARGE, 'hello')).status).toBe(200);
  const { wallets } = await ok('GET', `${OPS}/wallets`, owner.token) as { wallets: Json[] };
  subject = wallets.find((w) => w.is_personal === false)?.billing_subject_id;
  expect(subject, JSON.stringify(wallets).slice(0, 600)).toBeTruthy();
});

test('only the platform sees and changes wallets', async () => {
  expect((await call('GET', `${OPS}/wallets`, member.token)).status).toBe(403);
  expect((await call('GET', `${OPS}/wallets`, null)).status).toBe(401);
  expect((await call('GET', '/v1/billing/credits', null)).status).toBe(401);
});

test('without credit an enforced organization is refused, and is served again when enforcement ends', async () => {
  test.setTimeout(240_000);
  await activation('ENFORCING');
  await activation('ENFORCED');
  const refused = await eventually('the empty wallet stops a paid model', () => complete('chat/completions', LARGE, 'hello'), (r) => r.status !== 200, 100, 3);
  expect(refused.status, refused.text).toBe(402);
  expect(refused.text).toContain('insufficient_credit');
  await activation('DISABLED');
  await eventually('the organization is served again', () => complete('chat/completions', LARGE, 'hello'), (r) => r.status === 200, 100, 3);
});
